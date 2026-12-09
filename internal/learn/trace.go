package learn

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Trace is a compact digest of one run transcript.
type Trace struct {
	RunID       string
	Task        string
	Status      string // done|partial|failed (checker verdict wins)
	Turns       int
	ToolCalls   int
	ToolErrors  int
	Heals       int
	CheckerFail int
	Steps       []string // "tool(args) -> result", truncated
	SkillsUsed  []string
	Final       string
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

// ReadTrace digests <ws>/.gif/runs/<runID>/events.jsonl.
func ReadTrace(ws, runID string) (Trace, error) {
	t := Trace{RunID: runID}
	f, err := os.Open(filepath.Join(ws, ".gif", "runs", runID, "events.jsonl"))
	if err != nil {
		return t, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 4<<20)
	seen := map[string]bool{}
	for sc.Scan() {
		var ev struct {
			Kind    string         `json:"kind"`
			Payload map[string]any `json:"payload"`
		}
		if json.Unmarshal(sc.Bytes(), &ev) != nil {
			continue
		}
		p := ev.Payload
		switch ev.Kind {
		case "system":
			t.Task = fmt.Sprint(p["task"])
		case "llm":
			if tx, _ := p["text"].(string); strings.TrimSpace(tx) != "" {
				t.Final = tx
			}
			if n, ok := p["turn"].(float64); ok && int(n) > t.Turns {
				t.Turns = int(n)
			}
		case "tool":
			t.ToolCalls++
			name := fmt.Sprint(p["tool"])
			res := fmt.Sprint(p["result"])
			if strings.Contains(res, "tool error") || strings.HasPrefix(res, "error") {
				t.ToolErrors++
			}
			if name == "skill_view" {
				var a struct {
					Name string `json:"name"`
				}
				_ = json.Unmarshal([]byte(fmt.Sprint(p["args"])), &a)
				if a.Name != "" && !seen[a.Name] {
					seen[a.Name] = true
					t.SkillsUsed = append(t.SkillsUsed, a.Name)
				}
			}
			if len(t.Steps) < 40 {
				t.Steps = append(t.Steps, fmt.Sprintf("%s(%s) -> %s", name, clip(fmt.Sprint(p["args"]), 90), clip(res, 110)))
			}
		case "heal":
			t.Heals++
		case "checker_fail":
			t.CheckerFail++
		case "checker_pass":
			t.Status = "done"
		case "finished":
			if s, ok := p["status"].(string); ok && t.Status != "done" {
				t.Status = s
			}
		case "eval_verdict":
			if pass, ok := p["pass"].(bool); ok {
				if pass {
					t.Status = "done"
				} else {
					t.Status = "failed"
				}
			}
		}
	}
	return t, sc.Err()
}

// TrackSkills credits/debits every skill the run loaded with skill_view,
// using the authoritative verdict. Closes the loop: skills that keep failing
// are flagged NeedsWork and become the first targets of reflection.
func TrackSkills(ws, runID string) error { return TrackSkillsStatus(ws, runID, "") }

// TrackSkillsStatus is TrackSkills with an explicit verdict ("done" = pass)
// for callers that finish before the transcript's own verdict is written.
func TrackSkillsStatus(ws, runID, status string) error {
	t, err := ReadTrace(ws, runID)
	if err != nil {
		return nil
	}
	if status == "" {
		status = t.Status
	}
	if status == "" {
		return nil
	}
	for _, name := range t.SkillsUsed {
		_ = RecordUse(ws, name, status == "done")
	}
	return nil
}

// SearchHit is one past run matching a session search.
type SearchHit struct {
	RunID  string
	Task   string
	Status string
	Score  int
	Note   string
}

// SearchSessions ranks past runs by keyword overlap with query (task text,
// tool calls and results) — Hermes-style cross-session recall, fully local.
func SearchSessions(ws, query string, limit int) []SearchHit {
	if limit <= 0 {
		limit = 5
	}
	toks := words(query)
	if len(toks) == 0 {
		return nil
	}
	entries, _ := os.ReadDir(filepath.Join(ws, ".gif", "runs"))
	var hits []SearchHit
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		t, err := ReadTrace(ws, e.Name())
		if err != nil || t.Task == "" {
			continue
		}
		hay := strings.ToLower(t.Task + " " + strings.Join(t.Steps, " ") + " " + t.Final)
		score := 0
		for tok := range toks {
			if strings.Contains(hay, tok) {
				score++
			}
			if strings.Contains(strings.ToLower(t.Task), tok) {
				score++ // task match counts double
			}
		}
		if score == 0 {
			continue
		}
		note := clip(t.Final, 160)
		hits = append(hits, SearchHit{RunID: t.RunID, Task: clip(t.Task, 120), Status: t.Status, Score: score, Note: note})
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].RunID > hits[j].RunID
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits
}
