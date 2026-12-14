package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// JudgeInput is one frozen judge file (doc 34): a test file or a
// checker-referenced script whose bytes decide the verdict. Hashing the
// judge inputs at run start lets the end-of-run check prove whether the
// actor edited its own judge.
type JudgeInput struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

// Contract is the per-run definition of done (doc 34), written to
// contract.json in the run dir before the agent acts. The harness defines
// done here (goal, done_when, constraints, budgets, frozen judge inputs);
// the agent loop proves it against the checker.
type Contract struct {
	Goal           string       `json:"goal"`
	DoneWhen       []string     `json:"done_when"`
	Checker        string       `json:"checker,omitempty"`
	CheckerMode    string       `json:"checker_mode"` // "external" | "model-claim"
	Constraints    []string     `json:"constraints,omitempty"`
	MaxTurns       int          `json:"max_turns,omitempty"`
	MaxUSD         float64      `json:"max_usd,omitempty"`
	JudgeInputs    []JudgeInput `json:"judge_inputs,omitempty"`
	JudgeTruncated bool         `json:"judge_truncated,omitempty"`
	CreatedAt      string       `json:"created_at"`
}

// WriteContract persists c as contract.json in the run dir.
func (s *Store) WriteContract(runID string, c Contract) error {
	if c.CreatedAt == "" {
		c.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(s.RunDir(runID), "contract.json"), append(data, '\n'), 0o644)
}

// ReadContract loads contract.json; ok=false when absent or unreadable.
func (s *Store) ReadContract(runID string) (Contract, bool) {
	data, err := os.ReadFile(filepath.Join(s.RunDir(runID), "contract.json"))
	if err != nil {
		return Contract{}, false
	}
	var c Contract
	if json.Unmarshal(data, &c) != nil {
		return Contract{}, false
	}
	return c, true
}

// WriteProgress renders PROGRESS.md in the run dir from the contract and
// the recorded events (doc 34): goal, done_when, status, tools used and
// the distinct checker failures (dead ends). It is derived by the harness
// from the transcript, never written as model prose, so the next session
// inherits real state instead of a summary of a chat.
func (s *Store) WriteProgress(runID, status, note string) error {
	c, hasContract := s.ReadContract(runID)
	goal := c.Goal
	if goal == "" {
		if data, err := os.ReadFile(filepath.Join(s.RunDir(runID), "meta.json")); err == nil {
			var meta struct {
				Task string `json:"task"`
			}
			_ = json.Unmarshal(data, &meta)
			goal = meta.Task
		}
	}
	evs, _ := s.ReadEvents(runID)
	turns := 0
	tools := map[string]bool{}
	var deadEnds []string
	seenEnd := map[string]bool{}
	heals := 0
	var judgeChanged []string
	for _, ev := range evs {
		switch ev.Kind {
		case "llm":
			turns++
		case "tool":
			if name, _ := ev.Payload["tool"].(string); name != "" {
				tools[name] = true
			}
		case "checker_fail":
			detail, _ := ev.Payload["detail"].(string)
			line := firstLine(detail)
			if line != "" && !seenEnd[line] {
				seenEnd[line] = true
				deadEnds = append(deadEnds, line)
			}
		case "heal":
			heals++
		case "judge_changed":
			if files, ok := ev.Payload["files"].([]any); ok {
				for _, f := range files {
					if str, ok := f.(string); ok {
						judgeChanged = append(judgeChanged, str)
					}
				}
			}
		}
	}
	toolList := make([]string, 0, len(tools))
	for name := range tools {
		toolList = append(toolList, name)
	}
	sort.Strings(toolList)

	var b strings.Builder
	fmt.Fprintf(&b, "# Run progress %s\n\n", runID)
	fmt.Fprintf(&b, "goal: %s\n", goal)
	if hasContract {
		b.WriteString("done_when:\n")
		for _, dw := range c.DoneWhen {
			fmt.Fprintf(&b, "- %s\n", dw)
		}
		if c.Checker != "" {
			fmt.Fprintf(&b, "checker: %s (%s)\n", c.Checker, c.CheckerMode)
		} else {
			fmt.Fprintf(&b, "checker_mode: %s\n", c.CheckerMode)
		}
		fmt.Fprintf(&b, "budgets: max_turns=%d max_usd=%g\n", c.MaxTurns, c.MaxUSD)
		fmt.Fprintf(&b, "judge_inputs_frozen: %d%s\n", len(c.JudgeInputs), map[bool]string{true: " (truncated)", false: ""}[c.JudgeTruncated])
	}
	fmt.Fprintf(&b, "status: %s (model turns: %d, heal events: %d)\n", status, turns, heals)
	if s := strings.TrimSpace(note); s != "" {
		fmt.Fprintf(&b, "note: %s\n", s)
	}
	if len(toolList) > 0 {
		fmt.Fprintf(&b, "tools_used: %s\n", strings.Join(toolList, ", "))
	}
	b.WriteString("dead_ends (distinct checker failures):\n")
	if len(deadEnds) == 0 {
		b.WriteString("- none recorded\n")
	}
	for _, d := range deadEnds {
		fmt.Fprintf(&b, "- %s\n", d)
	}
	if len(judgeChanged) > 0 {
		fmt.Fprintf(&b, "judge_inputs_changed: %s\n", strings.Join(judgeChanged, ", "))
	}
	return os.WriteFile(filepath.Join(s.RunDir(runID), "PROGRESS.md"), []byte(b.String()), 0o644)
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimSpace(s)
	if len(s) > 160 {
		s = s[:160] + "...[truncated]"
	}
	return s
}
