// Package store persists runs as append-only JSONL under <ws>/.gif/runs/<id>/.
// v1 deliberately uses JSONL instead of SQLite: zero dependencies, and the
// transcript is human-readable in a viva. (SQLite schema in doc 04 is the
// Phase-7 migration target; the event shape already matches it.)
package store

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type Store struct {
	Root string // <ws>/.gif/runs
	mu   sync.Mutex
	seq  map[string]int
	// RetentionKeep, when >0, caps retained runs: NewRun prunes older runs
	// beyond the newest RetentionKeep (issue #76). Set from
	// GIF_RUN_RETENTION_KEEP by Open; 0 disables retention.
	RetentionKeep int
	// Tap, if set, observes every recorded event (e.g. to mirror policy,
	// checker and checkpoint events into the TUI). Called after the write.
	Tap func(kind string, payload map[string]any)
	// TapRun is like Tap but also receives the run id, so a UI running several
	// sessions at once can route each event to the session that owns the run.
	TapRun func(runID, kind string, payload map[string]any)
}

func Open(ws string) (*Store, error) {
	root := filepath.Join(ws, ".gif", "runs")
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	// Run transcripts and checkpoint copies can hold file contents (and
	// secrets) and get large: keep them out of `git add .` without touching
	// the user's own .gitignore. Only runs/ is ignored, so anything else
	// under .gif (skills, memory) stays committable.
	ignore := filepath.Join(root, ".gitignore")
	if _, err := os.Stat(ignore); os.IsNotExist(err) {
		_ = os.WriteFile(ignore, []byte("# GIF run transcripts and checkpoints: local only\n*\n"), 0o644)
	}
	s := &Store{Root: root, seq: map[string]int{}}
	if v := strings.TrimSpace(os.Getenv("GIF_RUN_RETENTION_KEEP")); v != "" {
		if n, err := parseRetentionKeep(v); err == nil && n > 0 {
			s.RetentionKeep = n
		}
	}
	return s, nil
}

func parseRetentionKeep(v string) (int, error) {
	n := 0
	for _, r := range v {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("invalid retention keep %q", v)
		}
		n = n*10 + int(r-'0')
	}
	return n, nil
}

func newRunID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return time.Now().Format("20060102-150405") + "-" + hex.EncodeToString(b)
}

func (s *Store) NewRun(task string) (string, error) {
	id := newRunID()
	dir := filepath.Join(s.Root, id)
	if err := os.MkdirAll(filepath.Join(dir, "checkpoints"), 0o755); err != nil {
		return "", err
	}
	meta := map[string]any{"run_id": id, "task": task, "started_at": time.Now().UTC().Format(time.RFC3339)}
	data, _ := json.Marshal(meta)
	if err := os.WriteFile(filepath.Join(dir, "meta.json"), data, 0o644); err != nil {
		return "", err
	}
	if s.RetentionKeep > 0 {
		// Best-effort retention cap (issue #76): never fail a run start
		// because pruning old runs failed.
		_, _ = s.PruneRuns(PruneOptions{Keep: s.RetentionKeep, Apply: true})
	}
	return id, nil
}

func (s *Store) RunDir(runID string) string { return filepath.Join(s.Root, runID) }

// ValidRunID reports whether id is a safe run identifier. Run ids come from
// users (-resume, /resume, restore -run), so they must not be able to escape
// the runs directory via path separators or "..".
func ValidRunID(id string) bool {
	if id == "" || len(id) > 128 || strings.Contains(id, "..") {
		return false
	}
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '-', r == '_', r == '.':
		default:
			return false
		}
	}
	return true
}

// RunInfo is one row of `gif sessions`.
type RunInfo struct {
	ID        string `json:"id"`
	Task      string `json:"task"`
	StartedAt string `json:"started_at"`
	Status    string `json:"status"`
	Turns     int    `json:"turns"`
	// ForkedFrom is the parent run id for forks/clones (pi session-tree
	// parity, #89); empty for original runs.
	ForkedFrom string `json:"forked_from,omitempty"`
}

// ListRuns scans <ws>/.gif/runs and returns runs newest first.
func (s *Store) ListRuns() ([]RunInfo, error) {
	entries, err := os.ReadDir(s.Root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []RunInfo
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		info := RunInfo{ID: e.Name()}
		if data, err := os.ReadFile(filepath.Join(s.Root, e.Name(), "meta.json")); err == nil {
			var meta struct {
				Task       string `json:"task"`
				StartedAt  string `json:"started_at"`
				ForkedFrom string `json:"forked_from"`
			}
			_ = json.Unmarshal(data, &meta)
			info.Task, info.StartedAt, info.ForkedFrom = meta.Task, meta.StartedAt, meta.ForkedFrom
		}
		info.Status = "unfinished"
		if st, ok := s.readStatusCache(e.Name()); ok {
			info.Status, info.Turns = st.Status, st.Turns
		} else if evs, err := s.ReadEvents(e.Name()); err == nil {
			for _, ev := range evs {
				// serve-api records its terminal event as api_finished
				// (same {status, turns} payload); both count as finished
				// here, or API runs list as unfinished forever.
				if ev.Kind == "finished" || ev.Kind == "api_finished" {
					info.Status, _ = ev.Payload["status"].(string)
					if n, ok := ev.Payload["turns"].(float64); ok {
						info.Turns = int(n)
					}
					if info.Status == "" {
						info.Status = "done"
					}
				}
			}
			if info.Status != "unfinished" {
				_ = s.writeStatusCache(e.Name(), info.Status, info.Turns)
			}
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].StartedAt == out[j].StartedAt {
			return out[i].ID > out[j].ID
		}
		return out[i].StartedAt > out[j].StartedAt
	})
	return out, nil
}

// Event is one decoded transcript line.
type Event struct {
	Kind    string         `json:"kind"`
	Payload map[string]any `json:"payload"`
}

// ReadEvents decodes events.jsonl for a run (oldest first). It returns nil
// for a run with no transcript yet.
func (s *Store) ReadEvents(runID string) ([]Event, error) {
	f, err := os.Open(filepath.Join(s.RunDir(runID), "events.jsonl"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	var out []Event
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for sc.Scan() {
		var ev Event
		if err := json.Unmarshal(sc.Bytes(), &ev); err != nil {
			continue // skip a torn final line
		}
		out = append(out, ev)
	}
	return out, sc.Err()
}

func (s *Store) CheckpointDir(runID string, seq int) string {
	return filepath.Join(s.RunDir(runID), "checkpoints", fmt.Sprintf("%03d", seq))
}

func (s *Store) appendLocked(runID, file string, ev map[string]any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq[runID+file]++
	ev["seq"] = s.seq[runID+file]
	ev["ts"] = time.Now().UTC().Format(time.RFC3339Nano)
	data, err := json.Marshal(redactValue(ev))
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(s.RunDir(runID), file), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(data, '\n'))
	return err
}

// Event records a transcript event (llm/tool/heal/system...).
func (s *Store) Event(runID, kind string, payload map[string]any) error {
	ev := map[string]any{"kind": kind, "payload": payload}
	err := s.appendLocked(runID, "events.jsonl", ev)
	if err == nil && (kind == "finished" || kind == "api_finished") {
		status, _ := payload["status"].(string)
		if status == "" {
			status = "done"
		}
		turns := 0
		switch n := payload["turns"].(type) {
		case int:
			turns = n
		case float64:
			turns = int(n)
		}
		_ = s.writeStatusCache(runID, status, turns)
	}
	if s.Tap != nil {
		s.Tap(kind, payload)
	}
	if s.TapRun != nil {
		s.TapRun(runID, kind, payload)
	}
	return err
}

// Audit records a policy decision. Secret redaction happens in guard/tools
// (args here are already the redacted summary passed by the caller).
func (s *Store) Audit(runID, tool, decision, reason string) error {
	return s.appendLocked(runID, "audit.jsonl", map[string]any{
		"tool": tool, "decision": decision, "reason": reason,
	})
}

// AuditEntry is one recorded policy decision.
type AuditEntry struct {
	Tool     string `json:"tool"`
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}

// ReadAudit decodes audit.jsonl for a run (oldest first).
func (s *Store) ReadAudit(runID string) ([]AuditEntry, error) {
	f, err := os.Open(filepath.Join(s.RunDir(runID), "audit.jsonl"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	var out []AuditEntry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for sc.Scan() {
		var e AuditEntry
		if json.Unmarshal(sc.Bytes(), &e) == nil {
			out = append(out, e)
		}
	}
	return out, sc.Err()
}

// runStatusCache is a cheap per-run status cache (issue #76) so ListRuns
// does not re-parse every events.jsonl on every listing. It is written when
// a run finishes (and lazily for pre-cache runs); a missing or corrupt cache
// simply falls back to scanning the transcript.
type runStatusCache struct {
	Status string `json:"status"`
	Turns  int    `json:"turns"`
}

func (s *Store) statusCachePath(runID string) string {
	return filepath.Join(s.RunDir(runID), "status.json")
}

func (s *Store) readStatusCache(runID string) (runStatusCache, bool) {
	data, err := os.ReadFile(s.statusCachePath(runID))
	if err != nil {
		return runStatusCache{}, false
	}
	var c runStatusCache
	if json.Unmarshal(data, &c) != nil || c.Status == "" {
		return runStatusCache{}, false
	}
	return c, true
}

func (s *Store) writeStatusCache(runID, status string, turns int) error {
	data, err := json.Marshal(runStatusCache{Status: status, Turns: turns})
	if err != nil {
		return err
	}
	return os.WriteFile(s.statusCachePath(runID), data, 0o644)
}

// PruneOptions selects run-retention candidates (issue #76). Keep wins over
// OlderThan when both are set. Active run ids are never candidates.
type PruneOptions struct {
	Keep      int           // >=0: retain this many newest runs (-1 = unset)
	OlderThan time.Duration // >0: candidates started before now-OlderThan
	Apply     bool          // false = dry-run (list only)
	Active    map[string]bool
	Now       time.Time // tests may pin the clock
}

// PruneRuns returns the ids selected for removal (newest first, as ListRuns
// orders them) and, when Apply is set, deletes those run directories.
// Dry-run by default: nothing is removed unless Apply is true.
func (s *Store) PruneRuns(opts PruneOptions) ([]string, error) {
	if opts.Keep < 0 && opts.OlderThan <= 0 {
		return nil, fmt.Errorf("prune needs -keep N or -older-than D")
	}
	runs, err := s.ListRuns()
	if err != nil {
		return nil, err
	}
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	var candidates []string
	if opts.Keep >= 0 {
		kept := 0
		for _, r := range runs {
			if opts.Active[r.ID] {
				continue // live runs are always retained and do not consume keep slots
			}
			if kept < opts.Keep {
				kept++
				continue
			}
			candidates = append(candidates, r.ID)
		}
	} else {
		cutoff := now.Add(-opts.OlderThan)
		for _, r := range runs {
			if opts.Active[r.ID] {
				continue
			}
			started, ok := s.runStarted(r)
			if ok && started.Before(cutoff) {
				candidates = append(candidates, r.ID)
			}
		}
	}
	if !opts.Apply {
		return candidates, nil
	}
	for _, id := range candidates {
		if !ValidRunID(id) {
			continue
		}
		if err := os.RemoveAll(s.RunDir(id)); err != nil {
			return candidates, err
		}
	}
	return candidates, nil
}

func (s *Store) runStarted(r RunInfo) (time.Time, bool) {
	if t, err := time.Parse(time.RFC3339, r.StartedAt); err == nil {
		return t, true
	}
	if fi, err := os.Stat(s.RunDir(r.ID)); err == nil {
		return fi.ModTime(), true
	}
	return time.Time{}, false
}
