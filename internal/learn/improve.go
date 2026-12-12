package learn

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Score summarises one evaluation pass.
type Score struct {
	Passed int `json:"passed"`
	Total  int `json:"total"`
	Turns  int `json:"turns"`
	Tokens int `json:"tokens"`
}

func (s Score) cost() float64 { return float64(s.Turns) + float64(s.Tokens)/1000 }

// Better reports whether s strictly improves on o: more passes, or the same
// passes at least 5% cheaper. Ties are NOT improvements (no churn).
func (s Score) Better(o Score) bool {
	if s.Passed != o.Passed {
		return s.Passed > o.Passed
	}
	return o.cost() > 0 && s.cost() < o.cost()*0.95
}

func (s Score) String() string {
	return fmt.Sprintf("%d/%d pass, %d turns, %d tok", s.Passed, s.Total, s.Turns, s.Tokens)
}

// Failure is one failing eval task, shown to the proposer.
type Failure struct{ ID, Note string }

// Entry is one journalled improvement attempt.
type Entry struct {
	Round       int      `json:"round"`
	MetaVersion int      `json:"meta_version"`
	Notes       string   `json:"notes,omitempty"`
	Applied     []string `json:"applied,omitempty"`
	Refused     []string `json:"refused,omitempty"`
	Before      Score    `json:"before"`
	After       Score    `json:"after"`
	Accepted    bool     `json:"accepted"`
	Reason      string   `json:"reason"`
	Time        string   `json:"time"`
}

// ProposeInput is what the proposer (an LLM in production) sees.
type ProposeInput struct {
	Round    int
	Meta     string
	Failures []Failure
	Journal  []Entry
	Needs    string // usage-mined brief of recurring real problems (see MineNeeds)
}

// Improver is the gated, recursive self-improvement loop. Level 1: propose
// edits to skills/memory/playbook, keep them only if the eval suite confirms
// an improvement, otherwise roll back. Level 2 (recursion): when proposals
// keep being rejected, the proposer's own instructions (meta prompt) are
// rewritten from the journal; a rewrite that performs worse than its
// predecessor is reverted.
type Improver struct {
	WS      string
	Eval    func(ctx context.Context) (Score, []Failure, error)
	Propose func(ctx context.Context, in ProposeInput) (Proposal, error)
	Evolve  func(ctx context.Context, meta string, journal []Entry) (string, error) // nil = no meta evolution
	// Review, when set, sees a unified diff of each proposal BEFORE it is
	// applied; returning false declines it (nothing is changed or evaluated).
	Review      func(ctx context.Context, diff string) bool
	Rounds      int
	EvolveAfter int // consecutive rejections before the meta prompt is rewritten (default 2)
	// Confirm re-evaluates a marginal gain (a single extra pass) before
	// accepting it, so a flaky task cannot drive a permanent self-edit.
	Confirm bool
	// Beam is how many candidate proposals are tried per round; the best
	// scoring one is kept and the rest are rolled back (default 1).
	Beam int
	// ExploreEvery, when > 0, branches from an archived earlier state every
	// Nth round instead of hill-climbing from the best one (default 0 = off).
	ExploreEvery int
	Out          io.Writer
}

// DefaultMeta is the proposer's starting instruction set.
const DefaultMeta = `You improve a coding agent by editing its skills, memory and playbook so it solves the failing tasks faster and more reliably.
Prefer small, general, verifiable edits: patch a skill that misled the agent, add one skill for a repeated procedure, tighten one playbook rule.
Do not overfit to task ids or paste task-specific answers. Never include secrets.`

type metaVersion struct {
	Text     string `json:"text"`
	Tried    int    `json:"tried"`
	Accepted int    `json:"accepted"`
}

type metaState struct {
	Current  int           `json:"current"`
	Versions []metaVersion `json:"versions"`
}

func improveDir(ws string) string { return filepath.Join(ws, ".gif", "improve") }

func loadMeta(ws string) metaState {
	var m metaState
	if data, err := os.ReadFile(filepath.Join(improveDir(ws), "meta.json")); err == nil {
		_ = json.Unmarshal(data, &m)
	}
	if len(m.Versions) == 0 {
		m = metaState{Versions: []metaVersion{{Text: DefaultMeta}}}
	}
	if m.Current < 0 || m.Current >= len(m.Versions) {
		m.Current = 0
	}
	return m
}

func saveMeta(ws string, m metaState) {
	_ = os.MkdirAll(improveDir(ws), 0o755)
	if data, err := json.MarshalIndent(m, "", "  "); err == nil {
		_ = os.WriteFile(filepath.Join(improveDir(ws), "meta.json"), data, 0o644)
	}
}

func (v metaVersion) rate() float64 {
	if v.Tried == 0 {
		return 0
	}
	return float64(v.Accepted) / float64(v.Tried)
}

// ReadJournal returns all journalled attempts, oldest first.
func ReadJournal(ws string) []Entry {
	data, err := os.ReadFile(filepath.Join(improveDir(ws), "journal.jsonl"))
	if err != nil {
		return nil
	}
	var out []Entry
	for _, ln := range strings.Split(string(data), "\n") {
		var e Entry
		if strings.TrimSpace(ln) != "" && json.Unmarshal([]byte(ln), &e) == nil {
			out = append(out, e)
		}
	}
	return out
}

func appendJournal(ws string, e Entry) {
	_ = os.MkdirAll(improveDir(ws), 0o755)
	f, err := os.OpenFile(filepath.Join(improveDir(ws), "journal.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	b, _ := json.Marshal(e)
	_, _ = f.Write(append(b, '\n'))
}

// trackedFiles are the single-file stores the improver may change.
func trackedFiles(ws string) []string {
	root := filepath.Join(ws, ".gif")
	return []string{filepath.Join(root, "memory.md"), filepath.Join(root, "playbook.md"), MemoryFile(ws, "user")}
}

// snapshot captures skills (with history), memory.md, playbook.md and the
// user memory file, and returns a function that restores them exactly
// (files that did not exist are removed again).
func snapshot(ws string) func() error {
	files := map[string][]byte{}
	root := filepath.Join(ws, ".gif")
	_ = filepath.WalkDir(filepath.Join(root, "skills"), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if b, e := os.ReadFile(p); e == nil {
				files[p] = b
			}
		}
		return nil
	})
	for _, f := range trackedFiles(ws) {
		if b, err := os.ReadFile(f); err == nil {
			files[f] = b
		}
	}
	return func() error {
		_ = os.RemoveAll(filepath.Join(root, "skills"))
		for _, f := range trackedFiles(ws) {
			_ = os.Remove(f)
		}
		for p, b := range files {
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(p, b, 0o644); err != nil {
				return err
			}
		}
		return nil
	}
}

func (im *Improver) logf(format string, a ...any) {
	if im.Out != nil {
		fmt.Fprintf(im.Out, format+"\n", a...)
	}
}

// Run executes the loop and returns this session's journal entries.
func (im *Improver) Run(ctx context.Context) ([]Entry, error) {
	if im.Eval == nil || im.Propose == nil {
		return nil, fmt.Errorf("improver needs Eval and Propose")
	}
	if im.Rounds <= 0 {
		im.Rounds = 3
	}
	if im.EvolveAfter <= 0 {
		im.EvolveAfter = 2
	}
	meta := loadMeta(im.WS)
	base, fails, err := im.Eval(ctx)
	if err != nil {
		return nil, fmt.Errorf("baseline eval: %w", err)
	}
	im.logf("baseline: %s", base)
	var arc *stateArchive
	if im.ExploreEvery > 0 {
		arc, err = newArchive(im.WS)
		if err != nil {
			return nil, err
		}
		if err := arc.seed(im.WS, base, fails); err != nil {
			return nil, err
		}
		// Whatever path the search takes, the workspace ends on the best
		// state ever seen.
		defer func() {
			if arc.best >= 0 {
				_ = arc.load(im.WS, arc.best)
			}
		}()
	}
	var session []Entry
	consec, explores := 0, 0
	for r := 1; r <= im.Rounds; r++ {
		if ctx.Err() != nil {
			return session, ctx.Err()
		}
		if base.Total > 0 && base.Passed == base.Total && len(fails) == 0 && r > 1 {
			im.logf("all tasks pass; further gains must come from cost — continuing")
		}
		// roundBase is what this round must beat: the global best normally,
		// or the archived parent on an exploration round.
		roundBase, roundFails := base, fails
		parentID := -1
		if arc != nil {
			parentID = arc.items[arc.best].ID
			if r%im.ExploreEvery == 0 && len(arc.items) > 1 {
				p := nextParent(arc, explores)
				explores++
				if p != parentID {
					if err := arc.load(im.WS, p); err != nil {
						return session, err
					}
					roundBase, roundFails = arc.items[p].Score, arc.items[p].Failures
					parentID = p
					im.logf("round %d: branching from archive #%d (%s) instead of best #%d (%s)", r, p, roundBase, arc.best, base)
				}
			}
		}
		mv := meta.Current
		e := Entry{Round: len(ReadJournal(im.WS)) + 1, MetaVersion: mv, Before: roundBase, Time: time.Now().UTC().Format(time.RFC3339)}
		restore := snapshot(im.WS)
		// One attempt = propose → apply → evaluate → confirm. Attempts always
		// start from the round's opening state, so Beam can explore several
		// candidates without them contaminating each other.
		type attempt struct {
			e     Entry
			prop  Proposal
			after Score
			fails []Failure
			keep  bool
		}
		runAttempt := func() attempt {
			a := attempt{e: Entry{Round: e.Round, MetaVersion: mv, Before: roundBase, Time: e.Time}}
			prop, perr := im.Propose(ctx, ProposeInput{Round: r, Meta: meta.Versions[mv].Text, Failures: roundFails, Journal: ReadJournal(im.WS)})
			switch {
			case perr != nil:
				a.e.Reason = "proposer error: " + perr.Error()
			case prop.Empty():
				a.e.Reason, a.e.Notes = "no proposal", prop.Notes
			case !im.approved(ctx, prop):
				a.e.Notes, a.e.Reason = prop.Notes, "declined at review"
			default:
				a.e.Notes = prop.Notes
				a.e.Applied, a.e.Refused = Apply(im.WS, prop)
				if len(a.e.Applied) == 0 {
					a.e.Reason = "nothing applied"
				} else {
					a.prop = prop
				}
			}
			if a.e.Reason != "" {
				return a
			}
			after, f2, eerr := im.Eval(ctx)
			if eerr != nil {
				a.e.Reason = "eval error: " + eerr.Error()
				return a
			}
			a.e.After = after
			// A one-task gain is indistinguishable from a flaky task:
			// ask for a second opinion before making it permanent.
			if after.Better(roundBase) && im.Confirm && marginalGain(roundBase, after) {
				confirm, f3, cerr := im.Eval(ctx)
				switch {
				case cerr != nil:
					a.e.Reason = "confirm eval error: " + cerr.Error()
					return a
				case !confirm.Better(roundBase):
					a.e.After = confirm
					a.e.Reason = fmt.Sprintf("unstable gain (%s then %s vs %s)", after, confirm, roundBase)
					return a
				default:
					after, f2 = confirm, f3
					a.e.After = confirm
				}
			}
			if after.Better(roundBase) {
				a.keep, a.after, a.fails = true, after, f2
				a.e.Accepted, a.e.Reason = true, "improved: "+after.String()
			} else {
				a.e.Reason = fmt.Sprintf("no improvement (%s vs %s)", after, roundBase)
			}
			return a
		}
		beam := im.Beam
		if beam <= 0 {
			beam = 1
		}
		var best attempt
		var seen []string
		for i := 0; i < beam; i++ {
			if i > 0 {
				if err := restore(); err != nil {
					return session, fmt.Errorf("rollback failed: %w", err)
				}
			}
			a := runAttempt()
			if a.keep {
				seen = append(seen, a.after.String())
				if !best.keep || a.after.Better(best.after) {
					best = a
				}
			} else if a.e.Reason != "" {
				seen = append(seen, a.e.Reason)
			}
			e = a.e
		}
		// Return to the round's opening state, then re-apply the winner so
		// the kept edit is the only surviving change.
		if err := restore(); err != nil {
			return session, fmt.Errorf("rollback failed: %w", err)
		}
		if best.keep {
			e = best.e
			applied, refused := Apply(im.WS, best.prop)
			if len(applied) == 0 {
				e.Accepted, e.Reason = false, "winner could not be re-applied; rolled back"
			} else {
				e.Applied, e.Refused = applied, refused
				if arc != nil {
					if _, aerr := arc.add(im.WS, parentID, r, best.after, best.fails); aerr != nil {
						return session, aerr
					}
				} else {
					base, fails = best.after, best.fails
				}
			}
		} else if beam > 1 {
			e.Reason = fmt.Sprintf("no improvement in %d candidate(s): %s", beam, strings.Join(seen, "; "))
		}
		meta.Versions[mv].Tried++
		if e.Accepted {
			meta.Versions[mv].Accepted++
			consec = 0
		} else {
			consec++
		}
		appendJournal(im.WS, e)
		session = append(session, e)
		verdict := "REJECTED (rolled back)"
		if e.Accepted {
			verdict = "ACCEPTED"
		}
		im.logf("round %d [meta v%d]: %s — %s", r, mv, verdict, e.Reason)

		// Continue from the best state ever seen, whichever branch produced it.
		if arc != nil {
			if err := arc.load(im.WS, arc.best); err != nil {
				return session, err
			}
			base, fails = arc.items[arc.best].Score, arc.items[arc.best].Failures
		}

		// Recursion: judge the current meta prompt, then maybe rewrite it.
		if mv > 0 && meta.Versions[mv].Tried >= 2 && meta.Versions[mv].rate() < meta.Versions[mv-1].rate() {
			meta.Current = mv - 1
			im.logf("meta v%d underperforms v%d — reverted", mv, mv-1)
			consec = 0
		} else if im.Evolve != nil && consec >= im.EvolveAfter {
			text, eerr := im.Evolve(ctx, meta.Versions[meta.Current].Text, ReadJournal(im.WS))
			if eerr == nil && strings.TrimSpace(text) != "" && ValidateText(text) == nil && len(text) <= 3000 {
				meta.Versions = append(meta.Versions, metaVersion{Text: strings.TrimSpace(text)})
				meta.Current = len(meta.Versions) - 1
				im.logf("rewrote the improver's own instructions → meta v%d", meta.Current)
			}
			consec = 0
		}
		saveMeta(im.WS, meta)
	}
	return session, nil
}

// marginalGain reports a gain small enough to be one flaky task rather than a
// real improvement: a single extra pass.
func marginalGain(before, after Score) bool {
	return after.Passed-before.Passed == 1
}

// approved shows the proposal's diff to Review (if any).
func (im *Improver) approved(ctx context.Context, p Proposal) bool {
	if im.Review == nil {
		return true
	}
	d, _, _ := PreviewDiff(im.WS, p)
	return im.Review(ctx, d)
}
