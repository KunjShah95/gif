package learn

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/KunjShah95/gif/internal/heal"
)

// Needs is a usage-derived picture of what the user actually hits, mined
// locally from run traces, sleep lessons and stored user memory. It is fed to
// the self-improvement proposer so proposals target recurring real problems
// instead of only the bundled golden suite.
//
// It deliberately carries counts and stable pattern names, never raw task
// text: the brief may travel to a model provider.
type Needs struct {
	Runs     int
	Events   int
	Patterns map[string]int // failure pattern -> occurrences
	Tools    map[string]int // tool name -> errored calls
	Lessons  int
	NetNeg   []string // lessons whose track record is net-negative
	TopUsed  []string // most-reinforced lessons
	Memory   []string // stored user-scope preferences
}

// maxNeedsRuns bounds how many (newest) run traces are mined.
const maxNeedsRuns = 100

// MineNeeds scans <ws>/.gif/runs for failure patterns and tool errors,
// <ws>/.gif/lessons.json for the sleep-lesson track record, and the stored
// memory for stated user preferences. Missing state is not an error: a fresh
// workspace yields an empty Needs.
func MineNeeds(ws string) Needs {
	n := Needs{Patterns: map[string]int{}, Tools: map[string]int{}}
	runsRoot := filepath.Join(ws, ".gif", "runs")
	entries, _ := os.ReadDir(runsRoot)
	if len(entries) > maxNeedsRuns {
		entries = entries[len(entries)-maxNeedsRuns:]
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		f, err := os.Open(filepath.Join(runsRoot, e.Name(), "events.jsonl"))
		if err != nil {
			continue
		}
		n.Runs++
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
			n.Events++
			p := ev.Payload
			switch ev.Kind {
			case "checker_fail":
				n.Patterns[heal.PatternOf(fmt.Sprint(p["detail"]))]++
			case "checker":
				if ok, _ := p["pass"].(bool); !ok && p["pass"] != nil {
					n.Patterns[heal.PatternOf(fmt.Sprint(p["output"]))]++
				}
			case "tool":
				res := fmt.Sprint(p["result"])
				if strings.Contains(res, "tool error") || strings.Contains(res, "no such file") {
					n.Patterns[heal.PatternOf(res)]++
					n.Tools[fmt.Sprint(p["tool"])]++
				}
			case "policy":
				if d := fmt.Sprint(p["decision"]); d == "deny" || d == "ask" {
					n.Patterns["policy-denied actions"]++
				}
			case "heal":
				if a := fmt.Sprint(p["action"]); a == "loop_blocked" || a == "loop_blocked_set" {
					n.Patterns["repeated identical tool call loop"]++
				}
			}
		}
		_ = f.Close()
	}
	if lessons, err := heal.LoadLessons(ws); err == nil {
		n.Lessons = len(lessons)
		sort.Slice(lessons, func(i, j int) bool { return lessons[i].Uses > lessons[j].Uses })
		for _, l := range lessons {
			if len(n.TopUsed) < 5 && l.Uses > 0 {
				n.TopUsed = append(n.TopUsed, fmt.Sprintf("%s (×%d ✓%d ✗%d)", l.Pattern, l.Uses, l.Successes, l.Failures))
			}
			if l.Failures > l.Successes && len(n.NetNeg) < 3 {
				n.NetNeg = append(n.NetNeg, l.Pattern)
			}
		}
	}
	if mem := ReadMemory(ws, "user"); len(mem) > 5 {
		n.Memory = mem[:5]
	} else {
		n.Memory = mem
	}
	return n
}

// Brief renders Needs for a proposer prompt, bounded and empty-safe.
func (n Needs) Brief() string {
	if n.Runs == 0 && n.Lessons == 0 && len(n.Memory) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Real usage (mined locally from %d runs / %d events):\n", n.Runs, n.Events)
	if pats := topCounts(n.Patterns, 6); len(pats) > 0 {
		b.WriteString("- recurring failure patterns: " + strings.Join(pats, "; ") + "\n")
	} else {
		b.WriteString("- recurring failure patterns: (none recorded)\n")
	}
	if tools := topCounts(n.Tools, 5); len(tools) > 0 {
		b.WriteString("- tools that errored: " + strings.Join(tools, "; ") + "\n")
	}
	fmt.Fprintf(&b, "- sleep lessons stored: %d", n.Lessons)
	if len(n.TopUsed) > 0 {
		b.WriteString(" · most reinforced: " + strings.Join(n.TopUsed, "; "))
	}
	b.WriteString("\n")
	if len(n.NetNeg) > 0 {
		b.WriteString("- lessons with a net-negative track record (do not rely on): " + strings.Join(n.NetNeg, "; ") + "\n")
	}
	if len(n.Memory) > 0 {
		b.WriteString("- stated user preferences: " + strings.Join(n.Memory, "; ") + "\n")
	}
	return b.String()
}

// topCounts renders "name ×k" for the k most frequent entries.
func topCounts(m map[string]int, k int) []string {
	type kv struct {
		k string
		v int
	}
	var all []kv
	for key, v := range m {
		if v > 0 {
			all = append(all, kv{key, v})
		}
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].v != all[j].v {
			return all[i].v > all[j].v
		}
		return all[i].k < all[j].k
	})
	if len(all) > k {
		all = all[:k]
	}
	out := make([]string, len(all))
	for i, x := range all {
		out[i] = fmt.Sprintf("%s ×%d", x.k, x.v)
	}
	return out
}
