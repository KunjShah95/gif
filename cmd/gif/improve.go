package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/KunjShah95/gif/internal/learn"
	"github.com/KunjShah95/gif/internal/llm"
	"github.com/KunjShah95/gif/internal/store"
)

const improveUsage = `gif improve — gated recursive self-improvement

  gif improve -real [-provider P -model M] [-rounds 3] [-tasks evals/tasks] [-only T01,T02] [-evolve]
              [-dry-run | -confirm]        preview each proposal as a diff first
              [-if-due 24h | -every 24h]   run on a schedule (cron-friendly / long-running)
              [-schedule-help]             print cron / systemd / Task Scheduler setup

Each round: run the golden tasks, let the model propose edits to the agent's
skills / memory / playbook from the failures, re-run the tasks, and KEEP the
edits only if the score improved (otherwise roll back). With -evolve, when
proposals keep being rejected the improver rewrites its own instructions
(meta prompt); a rewrite that does worse than its predecessor is reverted.
State: .gif/skills, .gif/memory.md, .gif/playbook.md, .gif/improve/journal.jsonl`

func cmdImprove(args []string) error {
	fs := flag.NewFlagSet("improve", flag.ExitOnError)
	tasksDir := fs.String("tasks", "evals/tasks", "directory of golden tasks")
	rounds := fs.Int("rounds", 3, "improvement rounds")
	provider := fs.String("provider", "", "provider (or GIF_PROVIDER)")
	model := fs.String("model", "", "model (or GIF_LLM_MODEL)")
	fakeE := fs.Bool("fake", false, "smoke-test the loop with the fake client (no real improvement)")
	realE := fs.Bool("real", false, "run tasks and proposals with a real model")
	only := fs.String("only", "", "comma list of task ids")
	evolve := fs.Bool("evolve", true, "let the improver rewrite its own instructions after repeated rejections")
	maxUSD := fs.Float64("max-usd", maxUSDBudget(), "max estimated USD per task (0 = off)")
	dryRun := fs.Bool("dry-run", false, "show the diff of the first proposal and stop: nothing is applied or evaluated")
	confirm := fs.Bool("confirm", false, "show each proposal's diff and ask before applying it")
	ifDue := fs.Duration("if-due", 0, "run only if the last run was at least this long ago (for cron), e.g. 24h")
	every := fs.Duration("every", 0, "stay running and improve every DURATION (e.g. 24h)")
	schedHelp := fs.Bool("schedule-help", false, "print how to schedule gif improve and exit")
	fs.Usage = func() { fmt.Println(improveUsage) }
	_ = fs.Parse(args)
	if *schedHelp {
		fmt.Println(scheduleHelp())
		return nil
	}
	if *dryRun {
		*rounds = 1
	}
	if !*realE && !*fakeE {
		fmt.Println(improveUsage)
		return fmt.Errorf("pass -real (needs a model) or -fake (smoke test)")
	}
	entries, err := os.ReadDir(*tasksDir)
	if err != nil {
		return err
	}
	var ids []string
	for _, e := range entries {
		if e.IsDir() && (*only == "" || containsID(*only, e.Name())) {
			ids = append(ids, e.Name())
		}
	}
	sort.Strings(ids)
	if len(ids) == 0 {
		return fmt.Errorf("no tasks under %s", *tasksDir)
	}
	origin, _ := absRoot(".")
	st, err := store.Open(origin)
	if err != nil {
		return err
	}
	client, err := buildClient(*provider, *model, *fakeE, "", "")
	if err != nil {
		return err
	}
	eopts := evalOptions{realEval: *realE, fake: *fakeE, provider: *provider, model: *model,
		ablate: map[string]bool{}, maxUSD: *maxUSD, originRoot: origin, st: st, client: client}

	evalFn := func(ctx context.Context) (learn.Score, []learn.Failure, error) {
		var sc learn.Score
		var fails []learn.Failure
		for _, id := range ids {
			r := evalOneFull(id, filepath.Join(*tasksDir, id), eopts)
			sc.Total++
			sc.Turns += r.Turns
			sc.Tokens += r.TokensIn + r.TokensOut
			if r.Pass {
				sc.Passed++
				continue
			}
			note := fmt.Sprintf("status=%s turns=%d %s", r.Status, r.Turns, r.Err)
			if t, terr := learn.ReadTrace(origin, r.RunID); terr == nil {
				if n := len(t.Steps); n > 6 {
					t.Steps = t.Steps[n-6:]
				}
				note += "\nlast steps: " + strings.Join(t.Steps, " | ")
			}
			fails = append(fails, learn.Failure{ID: id, Note: note})
		}
		return sc, fails, ctx.Err()
	}
	ask := func(ctx context.Context, system, user string) (string, error) {
		resp, err := client.Complete(ctx, llm.Request{System: system, Messages: []llm.Message{{Role: "user", Content: user}}})
		return resp.Text, err
	}
	proposeFn := func(ctx context.Context, in learn.ProposeInput) (learn.Proposal, error) {
		txt, err := ask(ctx, in.Meta+`

Reply with ONLY a JSON object:
{"memory":[{"action":"add|replace|remove","scope":"project|user","text":"","match":""}],
 "skills":[{"action":"create|patch|edit|delete","name":"kebab-case","description":"","body":"","find":"","replace":""}],
 "playbook":"full replacement text or empty to keep","notes":"what and why, one sentence"}`,
			proposeBrief(origin, in))
		if err != nil {
			return learn.Proposal{}, err
		}
		return learn.ParseProposal(txt)
	}
	var evolveFn func(context.Context, string, []learn.Entry) (string, error)
	if *evolve {
		evolveFn = func(ctx context.Context, meta string, j []learn.Entry) (string, error) {
			return ask(ctx, "You rewrite the instruction prompt of a self-improvement proposer. Reply with ONLY the new instructions (max 1500 chars): keep what produced accepted changes, drop what produced rejected ones, never include secrets.",
				"Current instructions:\n"+meta+"\n\nRecent attempts:\n"+journalBrief(j, 10))
		}
	}
	review := func(ctx context.Context, diff string) bool {
		fmt.Println("proposed changes:\n" + indent(diff))
		if *dryRun {
			return false
		}
		fmt.Print("apply and evaluate this change? [y/N] ")
		var ans string
		_, _ = fmt.Scanln(&ans)
		return strings.HasPrefix(strings.ToLower(ans), "y")
	}
	once := func() error {
		unlock, lerr := learn.Lock(origin, 3*time.Hour)
		if lerr != nil {
			return lerr
		}
		defer unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
		defer cancel()
		im := &learn.Improver{WS: origin, Eval: evalFn, Propose: proposeFn, Evolve: evolveFn, Rounds: *rounds, Out: os.Stdout}
		if *dryRun || *confirm {
			im.Review = review
		}
		session, err := im.Run(ctx)
		acc := 0
		for _, e := range session {
			if e.Accepted {
				acc++
			}
		}
		if !*dryRun {
			if rep, cerr := learn.Curate(origin, false); cerr == nil {
				for _, l := range rep.Retired {
					fmt.Println("curator retired", l)
				}
			}
			learn.MarkRun(origin, time.Now())
		}
		fmt.Printf("improve: %d/%d rounds accepted · journal: %s\n", acc, len(session), filepath.Join(origin, ".gif", "improve", "journal.jsonl"))
		return err
	}
	if *ifDue > 0 && !learn.Due(origin, *ifDue, time.Now()) {
		fmt.Printf("improve: not due yet (next run after %s)\n", learn.NextRun(origin, *ifDue).Format(time.RFC3339))
		return nil
	}
	if *every <= 0 {
		return once()
	}
	// Long-running scheduler: improve now if due, then every interval.
	sig, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	for {
		if learn.Due(origin, *every, time.Now()) {
			if err := once(); err != nil {
				fmt.Fprintln(os.Stderr, "improve:", err)
			}
		}
		wait := time.Until(learn.NextRun(origin, *every))
		if wait < time.Minute {
			wait = time.Minute
		}
		fmt.Printf("improve: sleeping until %s\n", time.Now().Add(wait).Format(time.RFC3339))
		select {
		case <-sig.Done():
			return nil
		case <-time.After(wait):
		}
	}
}

func indent(s string) string {
	return "  " + strings.ReplaceAll(strings.TrimRight(s, "\n"), "\n", "\n  ")
}

// scheduleHelp prints ready-to-use scheduler snippets. GIF never installs
// them itself: a recurring job that spends model tokens is your decision.
func scheduleHelp() string {
	return `Scheduling gif improve (opt-in; each run spends model tokens)

Safe by design: runs are gated (changes kept only if the evals improve),
locked (no two at once) and journalled in .gif/improve/journal.jsonl.
Use -if-due so an over-eager scheduler cannot run it more than needed.

cron (daily at 03:17):
  17 3 * * *  cd /path/to/repo && gif improve -real -provider P -model M -if-due 24h -max-usd 0.50 >> .gif/improve/cron.log 2>&1

systemd user timer (~/.config/systemd/user/gif-improve.{service,timer}):
  [Service] ExecStart=/usr/local/bin/gif improve -real -provider P -model M -if-due 24h
            WorkingDirectory=/path/to/repo
  [Timer]   OnCalendar=daily   Persistent=true

Windows Task Scheduler:
  schtasks /Create /SC DAILY /ST 03:17 /TN gif-improve /TR "cmd /c cd /d C:\\repo && gif improve -real -provider P -model M -if-due 24h"

Or keep one process alive:  gif improve -real -every 24h

Preview first:  gif improve -real -dry-run   (diff only, nothing applied)
Approve each:   gif improve -real -confirm`
}

func journalBrief(j []learn.Entry, n int) string {
	if len(j) > n {
		j = j[len(j)-n:]
	}
	var b strings.Builder
	for _, e := range j {
		v := "REJECTED"
		if e.Accepted {
			v = "ACCEPTED"
		}
		fmt.Fprintf(&b, "- %s: %s — %s (applied: %s)\n", v, e.Notes, e.Reason, strings.Join(e.Applied, "; "))
	}
	if b.Len() == 0 {
		return "(none yet)"
	}
	return b.String()
}

func proposeBrief(ws string, in learn.ProposeInput) string {
	var b strings.Builder
	b.WriteString("Failing golden tasks:\n")
	if len(in.Failures) == 0 {
		b.WriteString("(none — look for ways to cut turns/tokens)\n")
	}
	for _, f := range in.Failures {
		fmt.Fprintf(&b, "- %s: %s\n", f.ID, f.Note)
	}
	b.WriteString("\nCurrent playbook:\n" + orNone(learn.ReadPlaybook(ws)) + "\n")
	b.WriteString("\nCurrent memory:\n- " + orNone(strings.Join(learn.ReadMemory(ws, "project"), "\n- ")) + "\n")
	b.WriteString("\nCurrent skills:\n")
	for _, s := range learn.ListSkills(ws) {
		body := s.Body
		if len(body) > 600 {
			body = body[:600] + "…"
		}
		fmt.Fprintf(&b, "--- %s (v%d, ✓%d ✗%d): %s\n%s\n", s.Name, s.Version, s.Successes, s.Failures, s.Description, body)
	}
	b.WriteString("\nPrevious attempts (do not repeat rejected ideas):\n" + journalBrief(in.Journal, 8))
	return b.String()
}

func orNone(s string) string {
	if strings.TrimSpace(s) == "" {
		return "(none)"
	}
	return s
}

// cmdSkills lists and manages agent-authored skills.
func cmdSkills(args []string) error {
	root, _ := absRoot(".")
	if len(args) == 0 || args[0] == "list" {
		sk := learn.ListSkills(root)
		if len(sk) == 0 {
			fmt.Println("no skills yet — the agent saves them with skill_manage after non-trivial runs")
			return nil
		}
		for _, s := range sk {
			flag := ""
			if s.NeedsWork() {
				flag = "  ⚠ needs work"
			}
			fmt.Printf("%-28s v%d  used %d ✓%d ✗%d  %s%s\n", s.Name, s.Version, s.Uses, s.Successes, s.Failures, s.Description, flag)
		}
		return nil
	}
	if len(args) < 2 && args[0] != "curate" && args[0] != "export" {
		return fmt.Errorf("usage: gif skills [list | view NAME | rm NAME | rollback NAME | curate [-dry] | export [-o FILE] [NAME...] | import FILE [-overwrite]]")
	}
	switch args[0] {
	case "view":
		s, err := learn.LoadSkill(root, args[1])
		if err != nil {
			return err
		}
		fmt.Printf("# %s (v%d)\n%s\n\n%s\n", s.Name, s.Version, s.Description, s.Body)
	case "export":
		var out string
		var names []string
		for i := 1; i < len(args); i++ {
			if args[i] == "-o" && i+1 < len(args) {
				out = args[i+1]
				i++
			} else {
				names = append(names, args[i])
			}
		}
		data, err := learn.Export(root, names)
		if err != nil {
			return err
		}
		if out == "" {
			fmt.Println(string(data))
			return nil
		}
		if err := os.WriteFile(out, data, 0o644); err != nil {
			return err
		}
		fmt.Printf("exported to %s\n", out)
	case "import":
		overwrite := false
		var file string
		for _, a := range args[1:] {
			if a == "-overwrite" {
				overwrite = true
			} else {
				file = a
			}
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		res, err := learn.Import(root, data, overwrite)
		if err != nil {
			return err
		}
		fmt.Printf("imported %d · updated %d · skipped %d (exist; use -overwrite) · refused %d\n", len(res.Imported), len(res.Updated), len(res.Skipped), len(res.Refused))
		for _, r := range res.Refused {
			fmt.Println("  refused", r)
		}
	case "curate":
		rep, err := learn.Curate(root, len(args) > 1 && args[1] == "-dry")
		for _, l := range rep.Retired {
			fmt.Println("retired", l)
		}
		if len(rep.Retired) == 0 {
			fmt.Println("skills are lean: nothing to retire")
		}
		return err
	case "rm", "delete":
		return learn.DeleteSkill(root, args[1])
	case "rollback":
		return learn.RollbackSkill(root, args[1])
	default:
		return fmt.Errorf("unknown skills subcommand %q", args[0])
	}
	return nil
}
