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
	return &Store{Root: root, seq: map[string]int{}}, nil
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
				Task      string `json:"task"`
				StartedAt string `json:"started_at"`
			}
			_ = json.Unmarshal(data, &meta)
			info.Task, info.StartedAt = meta.Task, meta.StartedAt
		}
		info.Status = "unfinished"
		if evs, err := s.ReadEvents(e.Name()); err == nil {
			for _, ev := range evs {
				if ev.Kind == "finished" {
					info.Status, _ = ev.Payload["status"].(string)
					if n, ok := ev.Payload["turns"].(float64); ok {
						info.Turns = int(n)
					}
					if info.Status == "" {
						info.Status = "done"
					}
				}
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
