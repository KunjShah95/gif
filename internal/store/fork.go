package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ForkRun copies a run into a new run id (pi parity: /fork and /clone).
// upToSeq > 0 truncates events/audit at that sequence number — the fork
// point — producing a branch you can resume and diverge from without
// touching the original. upToSeq == 0 is a full clone (status cache and
// delegated.patch included). Checkpoints are copied verbatim; git-tree
// markers reference the same repo object store, so restore still works
// in the fork. The origin run is never modified.
func (s *Store) ForkRun(runID string, upToSeq int) (string, error) {
	if !ValidRunID(runID) {
		return "", fmt.Errorf("invalid run id %q", runID)
	}
	src := s.RunDir(runID)
	if _, err := os.Stat(src); err != nil {
		return "", fmt.Errorf("no such run %q", runID)
	}
	newID := newRunID()
	dst := s.RunDir(newID)
	if err := os.MkdirAll(filepath.Join(dst, "checkpoints"), 0o755); err != nil {
		return "", err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	meta := map[string]any{"run_id": newID, "task": "", "started_at": now}
	if data, err := os.ReadFile(filepath.Join(src, "meta.json")); err == nil {
		var orig map[string]any
		if json.Unmarshal(data, &orig) == nil {
			for k, v := range orig {
				meta[k] = v
			}
			meta["run_id"] = newID
			meta["started_at"] = now
		}
	}
	meta["forked_from"] = runID
	if upToSeq > 0 {
		meta["forked_at_seq"] = upToSeq
	}
	data, _ := json.Marshal(meta)
	if err := os.WriteFile(filepath.Join(dst, "meta.json"), data, 0o644); err != nil {
		return "", err
	}
	for _, f := range []string{"events.jsonl", "audit.jsonl"} {
		if err := copyTruncatedJSONL(filepath.Join(src, f), filepath.Join(dst, f), upToSeq); err != nil {
			return "", err
		}
	}
	if err := copyDirTree(filepath.Join(src, "checkpoints"), filepath.Join(dst, "checkpoints")); err != nil {
		return "", err
	}
	if upToSeq == 0 {
		for _, f := range []string{"status.json", "delegated.patch"} {
			if d, err := os.ReadFile(filepath.Join(src, f)); err == nil {
				_ = os.WriteFile(filepath.Join(dst, f), d, 0o644)
			}
		}
	}
	return newID, nil
}

func copyTruncatedJSONL(src, dst string, upToSeq int) error {
	data, err := os.ReadFile(src)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var kept []string
	for _, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if upToSeq > 0 {
			var probe struct {
				Seq *int `json:"seq"`
			}
			if json.Unmarshal([]byte(line), &probe) == nil && probe.Seq != nil && *probe.Seq > upToSeq {
				continue
			}
		}
		kept = append(kept, line)
	}
	content := ""
	if len(kept) > 0 {
		content = strings.Join(kept, "\n") + "\n"
	}
	return os.WriteFile(dst, []byte(content), 0o644)
}

func copyDirTree(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if !info.IsDir() {
		return nil
	}
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		rel, rerr := filepath.Rel(src, path)
		if rerr != nil {
			return nil
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, data, info.Mode().Perm())
	})
}
