package heal

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Lesson is one consolidated memory from sleep-time replay (doc 06 §3).
type Lesson struct {
	Pattern   string   `json:"pattern"`
	Lesson    string   `json:"lesson"`
	Evidence  string   `json:"evidence,omitempty"`
	SourceRun string   `json:"source_run,omitempty"`
	Uses      int      `json:"uses"`
	Successes int      `json:"successes,omitempty"` // runs that used this lesson and passed the checker
	Failures  int      `json:"failures,omitempty"`  // runs that used it and still failed
	LastSeen  string   `json:"last_seen,omitempty"`
	Sources   []string `json:"sources,omitempty"` // runs that contributed evidence; keeps Uses honest across repeated sleeps
}

// maxSources bounds the run ledger per lesson so lessons.json stays small.
const maxSources = 200

// Score is the lesson's net track record (successes − failures).
func (l Lesson) Score() int { return l.Successes - l.Failures }

func lessonsPath(ws string) string { return filepath.Join(ws, ".gif", "lessons.json") }

// LoadLessons reads .gif/lessons.json (missing file = no lessons yet).
func LoadLessons(ws string) ([]Lesson, error) {
	data, err := os.ReadFile(lessonsPath(ws))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []Lesson
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("lessons.json: %w", err)
	}
	return out, nil
}

func lessonLess(a, b Lesson) bool {
	if a.Score() != b.Score() {
		return a.Score() > b.Score()
	}
	if a.Uses != b.Uses {
		return a.Uses > b.Uses
	}
	return a.Pattern < b.Pattern
}

func SaveLessons(ws string, lessons []Lesson) error {
	sort.Slice(lessons, func(i, j int) bool { return lessonLess(lessons[i], lessons[j]) })
	if len(lessons) > 100 {
		lessons = lessons[:100]
	}
	if err := os.MkdirAll(filepath.Join(ws, ".gif"), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(lessons, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(lessonsPath(ws), data, 0o644)
}

type SleepReport struct {
	RunsScanned  int
	Events       int
	Added        int
	Reinforced   int
	Pruned       int
	TotalLessons int
	Lines        []string
}

type rawEvent struct {
	Kind    string         `json:"kind"`
	Payload map[string]any `json:"payload"`
}

// candidate is one pattern's evidence from a single consolidation pass:
// the latest lesson text plus every run that produced it.
type candidate struct {
	lesson Lesson
	runs   map[string]bool
}

func containsString(xs []string, want string) bool {
	for _, x := range xs {
		if x == want {
			return true
		}
	}
	return false
}

// trimSources keeps the run ledger bounded. Run IDs are timestamp-sorted,
// so dropping from the front discards the oldest evidence.
func trimSources(l *Lesson) {
	sort.Strings(l.Sources)
	if len(l.Sources) <= maxSources {
		return
	}
	l.Sources = l.Sources[len(l.Sources)-maxSources:]
}

func classifyText(patternHints string) (pattern, lesson string) {
	t := strings.ToLower(patternHints)
	first := ""
	for _, ln := range strings.Split(patternHints, "\n") {
		s := strings.TrimSpace(ln)
		// Skip go-test package headers and empty summaries: they make
		// useless one-off patterns ("# pkg", "<nil>") instead of lessons.
		if s == "" || s == "<nil>" || s == "FAIL" || strings.HasPrefix(s, "# ") || strings.HasPrefix(s, "ok  ") {
			continue
		}
		first = s
		break
	}
	if first == "" {
		first = "unknown failure"
	}
	switch {
	case strings.Contains(t, "timed out") || strings.Contains(t, "timeout"):
		return "timeout", "Commands time out: narrow the scope — run targeted tests (go test ./pkg/... or -run <Name>) and split long commands."
	case strings.Contains(t, "undefined:") || strings.Contains(t, "cannot find") || strings.Contains(t, "no required module"):
		return "missing-symbol compile errors", "Compiler errors name missing symbols/imports: search/read for the real definitions first, fix the named error, then re-run the checker."
	case strings.Contains(t, "no such file") || strings.Contains(t, "does not exist") || strings.Contains(t, "enoent"):
		return "wrong-path tool errors", "Tool errors usually mean a wrong path: list_dir/search before reading or writing a guessed path."
	case strings.Contains(t, "--- fail") || strings.Contains(t, "fail:") || strings.Contains(t, "FAIL"):
		return "test failures", "Reproduce with the exact failing test first (go test -run <Name> -v), read its output, patch one root cause at a time."
	default:
		if len(first) > 90 {
			first = first[:90]
		}
		return "checker failure: " + first, "Checker failed (" + first + "): read the output, fix the root cause, re-run the checker."
	}
}

// PatternOf classifies a failure message into a stable lesson pattern, so
// callers outside this package can group failures the same way sleep does.
func PatternOf(msg string) string {
	p, _ := classifyText(msg)
	return p
}

// Consolidate replays all run traces under <ws>/.gif/runs, extracts lessons,
// merges them into lessons.json (deduped by pattern, uses counted), prunes
// beyond the cap, saves, and returns a human-readable report. This is the
// sleep-time healing cycle of doc 06 §3 — offline, reversible, inspectable.
func Consolidate(ws string) (SleepReport, error) {
	rep := SleepReport{}
	existing, err := LoadLessons(ws)
	if err != nil {
		return rep, err
	}
	byPattern := map[string]*Lesson{}
	for i := range existing {
		byPattern[existing[i].Pattern] = &existing[i]
	}
	before := len(byPattern)

	runsRoot := filepath.Join(ws, ".gif", "runs")
	entries, _ := os.ReadDir(runsRoot)
	now := time.Now().UTC().Format(time.RFC3339)
	extracted := map[string]*candidate{} // pattern -> evidence + distinct runs
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		rep.RunsScanned++
		f, err := os.Open(filepath.Join(runsRoot, e.Name(), "events.jsonl"))
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1024*1024), 4*1024*1024)
		for sc.Scan() {
			var ev rawEvent
			if json.Unmarshal(sc.Bytes(), &ev) != nil {
				continue
			}
			rep.Events++
			p := ev.Payload
			add := func(pattern, lesson, evidence string) {
				c := extracted[pattern]
				if c == nil {
					c = &candidate{runs: map[string]bool{}}
					extracted[pattern] = c
				}
				c.lesson = Lesson{Pattern: pattern, Lesson: lesson, Evidence: evidence, SourceRun: e.Name(), LastSeen: now}
				c.runs[e.Name()] = true
			}
			switch ev.Kind {
			case "checker_fail":
				pattern, lesson := classifyText(fmt.Sprint(p["detail"]))
				add(pattern, lesson, truncate(fmt.Sprint(p["detail"]), 200))
			case "checker":
				if p["pass"] == false {
					pattern, lesson := classifyText(fmt.Sprint(p["output"]))
					add(pattern, lesson, truncate(fmt.Sprint(p["output"]), 200))
				}
			case "tool":
				res := fmt.Sprint(p["result"])
				if strings.Contains(res, "tool error") || strings.Contains(res, "no such file") {
					pattern, lesson := classifyText(res)
					add(pattern, lesson, truncate(res, 200))
				}
			case "heal":
				if p["action"] == "loop_blocked_set" || p["action"] == "loop_blocked" {
					add("repeated identical tool call loop", "Stop re-calling the same tool with identical args; if blocked, switch tool or write the fix from what you already read.", fmt.Sprint(p["tool"]))
				}
			case "policy":
				if p["decision"] == "deny" || p["decision"] == "ask" {
					add("policy-denied actions", "Policy denied/needs approval (outside workspace, secret, or destructive): stay inside the workspace or choose a safer tool; do not retry the denied call unchanged.", fmt.Sprint(p["reason"]))
				}
			}
		}
		_ = f.Close()
	}
	for pattern, cand := range extracted {
		if old, ok := byPattern[pattern]; ok {
			old.LastSeen = now
			old.Evidence = cand.lesson.Evidence
			// Count evidence once per distinct run: re-running sleep over the
			// same traces must not inflate Uses (and with it the prune bar).
			if len(old.Sources) == 0 && old.Uses > 0 {
				// Legacy entry from before the run ledger: adopt these runs
				// without double-counting the Uses it already has.
				for run := range cand.runs {
					old.Sources = append(old.Sources, run)
				}
				sort.Strings(old.Sources)
			} else {
				newRuns := 0
				for run := range cand.runs {
					if !containsString(old.Sources, run) {
						old.Sources = append(old.Sources, run)
						newRuns++
					}
				}
				if newRuns > 0 {
					old.Uses += newRuns
					rep.Reinforced++
				}
				trimSources(old)
			}
		} else {
			l := cand.lesson
			for run := range cand.runs {
				l.Sources = append(l.Sources, run)
			}
			sort.Strings(l.Sources)
			l.Uses = len(l.Sources)
			byPattern[pattern] = &l
			rep.Added++
		}
	}
	// Decay: drop established lessons whose outcomes are net-negative.
	for pattern, l := range byPattern {
		if l.Uses >= 3 && l.Failures > l.Successes {
			delete(byPattern, pattern)
			rep.Pruned++
		}
	}
	var all []Lesson
	for _, l := range byPattern {
		all = append(all, *l)
	}
	sort.Slice(all, func(i, j int) bool { return lessonLess(all[i], all[j]) })
	if len(all) > 100 {
		rep.Pruned += len(all) - 100
		all = all[:100]
	}
	rep.TotalLessons = len(all)
	if err := SaveLessons(ws, all); err != nil {
		return rep, err
	}
	rep.Lines = append(rep.Lines,
		fmt.Sprintf("sleep: scanned %d runs / %d events", rep.RunsScanned, rep.Events),
		fmt.Sprintf("lessons: +%d new, %d reinforced, %d pruned, %d total (was %d)", rep.Added, rep.Reinforced, rep.Pruned, len(all), before),
	)
	for _, l := range all {
		if l.Uses >= 1 {
			suffix := fmt.Sprintf("(used ×%d)", l.Uses)
			if l.Successes+l.Failures > 0 {
				suffix = fmt.Sprintf("(used ×%d ✓%d ✗%d)", l.Uses, l.Successes, l.Failures)
			}
			rep.Lines = append(rep.Lines, fmt.Sprintf("  • [%s] %s %s", l.Pattern, l.Lesson, suffix))
		}
	}
	return rep, nil
}

// RelevantLessons returns the top-n lessons whose text overlaps the task.
func RelevantLessons(ws, task string, n int) []Lesson {
	lessons, err := LoadLessons(ws)
	if err != nil || len(lessons) == 0 {
		return nil
	}
	toks := tokenizeWords(task)
	type scored struct {
		l     Lesson
		score int
	}
	var ss []scored
	for _, l := range lessons {
		if l.Failures > l.Successes {
			continue // net-negative track record: stop injecting it
		}
		text := strings.ToLower(l.Pattern + " " + l.Lesson)
		score := 0
		for tok := range toks {
			if strings.Contains(text, tok) {
				score++
			}
		}
		if score > 0 {
			ss = append(ss, scored{l, score})
		}
	}
	sort.Slice(ss, func(i, j int) bool {
		if ss[i].score != ss[j].score {
			return ss[i].score > ss[j].score
		}
		if ss[i].l.Score() != ss[j].l.Score() {
			return ss[i].l.Score() > ss[j].l.Score()
		}
		return ss[i].l.Uses > ss[j].l.Uses
	})
	if len(ss) > n {
		ss = ss[:n]
	}
	var out []Lesson
	for _, s := range ss {
		out = append(out, s.l)
	}
	return out
}

// ContextText formats relevant lessons for injection into a run's system prompt.
func ContextText(ws, task string) string {
	rel := RelevantLessons(ws, task, 5)
	if len(rel) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Lessons from previous runs (sleep consolidation — apply where relevant):")
	for _, l := range rel {
		suffix := fmt.Sprintf("(used ×%d)", l.Uses)
		if l.Successes+l.Failures > 0 {
			suffix = fmt.Sprintf("(used ×%d ✓%d ✗%d)", l.Uses, l.Successes, l.Failures)
		}
		fmt.Fprintf(&b, "\n- [%s] %s %s", l.Pattern, l.Lesson, suffix)
	}
	return b.String()
}

func tokenizeWords(s string) map[string]bool {
	out := map[string]bool{}
	for _, f := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	}) {
		if len(f) > 2 {
			out[f] = true
		}
	}
	return out
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}
