package learn

import (
	"bufio"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/KunjShah95/gif/internal/heal"
)

// MineOptions controls card mining from real run traces.
type MineOptions struct {
	Out            string // output dir (default <ws>/.gif/mined-cards; never tracked by git)
	Limit          int    // max cards emitted per pass (default 5)
	MinRepeat      int    // a pattern/goal must recur in this many runs before it becomes a card (default 2)
	MaxFiles       int    // skip checkpoints bigger than this many files (default 2000)
	IncludePassing bool   // also mine passing runs into pass-to-pass regression cards
}

// MinedCard is one golden card distilled from real usage.
type MinedCard struct {
	ID         string
	Pattern    string
	Goal       string
	Checker    string
	Path       string   // card dir (repo/, task.yaml)
	SourceRuns []string // distinct runs that showed this pattern
	Files      int
	Regression bool // a run that passed: the card must keep passing
}

type minedSample struct {
	runID   string
	goal    string
	checker string
	pattern string
	ckpt    string
	passed  bool
}

// MineCards turns recurring failures from the user's own runs into golden
// eval cards, so the improvement loop grows with real usage instead of a
// fixed bundled suite. A pattern seen in fewer than MinRepeat runs is
// ignored: one bad run is not a lesson (same rule as sleep consolidation).
func MineCards(ws string, opt MineOptions) ([]MinedCard, error) {
	if opt.Out == "" {
		opt.Out = filepath.Join(ws, ".gif", "mined-cards")
	}
	if opt.Limit <= 0 {
		opt.Limit = 5
	}
	if opt.MinRepeat <= 0 {
		opt.MinRepeat = 2
	}
	if opt.MaxFiles <= 0 {
		opt.MaxFiles = 2000
	}
	runsRoot := filepath.Join(ws, ".gif", "runs")
	entries, err := os.ReadDir(runsRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	// Newest first: a recent problem is the one worth reproducing.
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() > entries[j].Name() })

	byKey := map[string][]minedSample{}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		s, ok := mineRun(runsRoot, e.Name())
		if !ok {
			continue
		}
		if s.passed && !opt.IncludePassing {
			continue
		}
		key := s.pattern
		if s.passed {
			// Pass-to-pass cards group by the task itself: the same goal
			// passing repeatedly is what makes it a trustworthy regression.
			key = "pass\x00" + s.goal + "\x00" + s.checker
		}
		byKey[key] = append(byKey[key], s)
	}

	type group struct {
		label      string
		regression bool
		runs       []minedSample
	}
	var groups []group
	for _, runs := range byKey {
		if len(runs) < opt.MinRepeat {
			continue
		}
		g := group{runs: runs, label: runs[0].pattern}
		if runs[0].passed {
			g.regression, g.label = true, "passing regression"
		}
		groups = append(groups, g)
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].regression != groups[j].regression {
			return !groups[i].regression // failures first: they are the gaps
		}
		if len(groups[i].runs) != len(groups[j].runs) {
			return len(groups[i].runs) > len(groups[j].runs)
		}
		return groups[i].label < groups[j].label
	})

	var out []MinedCard
	for _, g := range groups {
		if len(out) >= opt.Limit {
			break
		}
		s := g.runs[0]
		id := cardID(s.pattern, s.goal, s.checker)
		dir := filepath.Join(opt.Out, id)
		if _, err := os.Stat(filepath.Join(dir, "task.yaml")); err == nil {
			continue // already mined: the suite keeps its regressions
		}
		files, ferr := countFiles(s.ckpt)
		if ferr != nil || files > opt.MaxFiles {
			continue
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return out, err
		}
		if err := heal.CopyTree(s.ckpt, filepath.Join(dir, "repo"), nil); err != nil {
			return out, err
		}
		var runs []string
		for _, r := range g.runs {
			runs = append(runs, r.runID)
		}
		card := MinedCard{ID: id, Pattern: g.label, Goal: s.goal, Checker: s.checker, Path: dir, SourceRuns: runs, Files: files, Regression: g.regression}
		if err := os.WriteFile(filepath.Join(dir, "task.yaml"), []byte(cardYAML(card, s.runID)), 0o644); err != nil {
			return out, err
		}
		out = append(out, card)
	}
	return out, nil
}

// mineRun extracts one reproducible sample (a failure or a pass) from a run.
func mineRun(runsRoot, runID string) (minedSample, bool) {
	s := minedSample{runID: runID}
	base := filepath.Join(runsRoot, runID)
	if data, err := os.ReadFile(filepath.Join(base, "meta.json")); err == nil {
		var m struct {
			Task string `json:"task"`
		}
		if json.Unmarshal(data, &m) == nil {
			s.goal = strings.TrimSpace(m.Task)
		}
	}
	if s.goal == "" {
		return s, false
	}
	f, err := os.Open(filepath.Join(base, "events.jsonl"))
	if err != nil {
		return s, false
	}
	defer f.Close()
	passed, sawChecker, lastFail := false, false, ""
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
		p := ev.Payload
		switch ev.Kind {
		case "checker":
			if s.checker == "" {
				s.checker = fmt.Sprint(p["command"])
			}
			if pass, ok := p["pass"].(bool); ok {
				sawChecker, passed = true, pass
				if !pass {
					lastFail = fmt.Sprint(p["output"])
				}
			}
		case "checker_fail":
			sawChecker, passed = true, false
			lastFail = fmt.Sprint(p["detail"])
		}
	}
	if !sawChecker || s.checker == "" {
		return s, false
	}
	s.passed = passed
	if !passed {
		if strings.TrimSpace(lastFail) == "" {
			return s, false
		}
		s.pattern = heal.PatternOf(lastFail)
	} else {
		s.pattern = "passing regression"
	}
	// Pick the earliest checkpoint: the state before the agent's first edit
	// is the fair starting point for reproducing the task.
	if seqs, err := checkpointSeqs(base); err == nil && len(seqs) > 0 {
		s.ckpt = filepath.Join(base, "checkpoints", fmt.Sprintf("%03d", seqs[0]))
	} else {
		return s, false
	}
	return s, true
}

func checkpointSeqs(runDir string) ([]int, error) {
	ents, err := os.ReadDir(filepath.Join(runDir, "checkpoints"))
	if err != nil {
		return nil, err
	}
	var out []int
	for _, e := range ents {
		var n int
		if e.IsDir() {
			if _, err := fmt.Sscanf(e.Name(), "%d", &n); err == nil {
				out = append(out, n)
			}
		}
	}
	sort.Ints(out)
	return out, nil
}

func countFiles(dir string) (int, error) {
	n := 0
	err := filepath.Walk(dir, func(_ string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			n++
		}
		return nil
	})
	return n, err
}

func cardID(pattern, goal, checker string) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(goal + "\x00" + checker))
	return "mined-" + slug(pattern) + "-" + fmt.Sprintf("%08x", h.Sum64())
}

func slug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 40 {
		out = out[:40]
	}
	if out == "" {
		out = "failure"
	}
	return out
}

// yamlValue flattens a value to one line the repo's simple task.yaml parser
// reads back unchanged.
func yamlValue(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	return strings.Trim(s, `"'`)
}

func cardYAML(c MinedCard, runID string) string {
	kind := "failure"
	if c.Regression {
		kind = "regression"
	}
	return fmt.Sprintf("goal: %s\nchecker: %s\nmax_turns: 15\nsplit: dev\nmined_kind: %s\nmined_from: %s\nmined_pattern: %s\n",
		yamlValue(c.Goal), yamlValue(c.Checker), kind, runID, yamlValue(c.Pattern))
}
