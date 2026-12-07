package heal

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// TrackOutcome scores the lessons injected into a finished run: each loaded
// lesson whose "[pattern]" appears in the run's system_append gets +1 success
// when the run passed, +1 failure otherwise. This closes the self-learning
// loop: lessons that lead to passes are reinforced, net-negative ones decay
// out of ContextText injection (see RelevantLessons/Consolidate).
//
// Matching is done against known lesson patterns with strings.Contains rather
// than a bracket regex, because patterns can themselves contain brackets
// (e.g. a checker line "got [1 2] want [2 3]").
func TrackOutcome(ws, runID string) error {
	path := filepath.Join(ws, ".gif", "runs", runID, "events.jsonl")
	f, err := os.Open(path)
	if err != nil {
		return nil // no transcript: nothing to score (not an error)
	}
	defer f.Close()
	systemAppend := ""
	status := ""
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1024*1024), 4*1024*1024)
	for sc.Scan() {
		var ev struct {
			Kind    string         `json:"kind"`
			Payload map[string]any `json:"payload"`
		}
		if json.Unmarshal(sc.Bytes(), &ev) != nil {
			continue
		}
		switch ev.Kind {
		case "system":
			if app, ok := ev.Payload["system_append"].(string); ok {
				systemAppend = app
			}
		case "finished":
			if s, ok := ev.Payload["status"].(string); ok {
				status = s
			}
		case "eval_verdict":
			// The checker verdict is authoritative over the agent's status.
			if pass, ok := ev.Payload["pass"].(bool); ok {
				if pass {
					status = "done"
				} else {
					status = "failed"
				}
			}
		}
	}
	if systemAppend == "" || status == "" {
		return nil
	}
	lessons, err := LoadLessons(ws)
	if err != nil {
		return err
	}
	changed := false
	for i := range lessons {
		if !strings.Contains(systemAppend, "["+lessons[i].Pattern+"]") {
			continue
		}
		if status == "done" {
			lessons[i].Successes++
		} else {
			lessons[i].Failures++
		}
		changed = true
	}
	if !changed {
		return nil
	}
	return SaveLessons(ws, lessons)
}
