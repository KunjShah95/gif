package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/KunjShah95/gif/internal/guard"
	"github.com/KunjShah95/gif/internal/heal"
	"github.com/KunjShah95/gif/internal/llm"
	"github.com/KunjShah95/gif/internal/store"
)

// gif replay <run-id> (issue #79, docs/09): zero-cost re-execution of a
// recorded run. The recorded LLM responses are extracted from
// .gif/runs/<id>/events.jsonl and fed through the scripted Fake-client seam
// (internal/llm/fake.go); the agent loop then re-runs in a DISPOSABLE copy
// of the workspace. No provider calls, no network, and the origin workspace
// is never written. Status, turns and the tool-call sequence are diffed
// against the original; any divergence exits non-zero, which makes replay
// a free regression test for loop changes.
//
// Known fidelity limits (reported, not hidden): the disposable copy starts
// from the workspace's CURRENT state (the pre-run snapshot is not stored
// per-run), approvals are non-interactive, and llm_error turns have no
// recorded response to replay.

type replayOutcome struct {
	Status string
	Turns  int
	Tools  []string
}

func cmdReplay(args []string) error {
	fs := flag.NewFlagSet("replay", flag.ExitOnError)
	ws := fs.String("workspace", ".", "workspace root")
	sandboxOn := fs.Bool("sandbox", false, "run replayed shell tools sandboxed")
	_ = fs.Parse(args)
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: gif replay [-workspace DIR] <run-id>")
	}
	root, err := absRoot(*ws)
	if err != nil {
		return err
	}
	report, divergences, err := runReplay(root, fs.Arg(0), *sandboxOn)
	if err != nil {
		return err
	}
	fmt.Print(report)
	if len(divergences) > 0 {
		return fmt.Errorf("replay diverged from run %s (%d divergence(s))", fs.Arg(0), len(divergences))
	}
	return nil
}

// runReplay re-executes one recorded run offline in a disposable copy and
// returns a human-readable report plus the list of divergences (empty =
// faithful replay).
func runReplay(root, runID string, sandboxOn bool) (string, []string, error) {
	if !store.ValidRunID(runID) {
		return "", nil, fmt.Errorf("invalid run id %q (list ids with: gif sessions)", runID)
	}
	st, err := store.Open(root)
	if err != nil {
		return "", nil, err
	}
	if _, err := os.Stat(st.RunDir(runID)); err != nil {
		return "", nil, fmt.Errorf("no such run %q under %s (try: gif sessions)", runID, filepath.Join(root, ".gif", "runs"))
	}
	task := ""
	if data, err := os.ReadFile(filepath.Join(st.RunDir(runID), "meta.json")); err == nil {
		var meta struct {
			Task string `json:"task"`
		}
		_ = json.Unmarshal(data, &meta)
		task = meta.Task
	}
	events, err := st.ReadEvents(runID)
	if err != nil {
		return "", nil, err
	}
	script, orig, checker := replayScriptFromEvents(events)
	if len(script) == 0 {
		return "", nil, fmt.Errorf("run %s has no recorded llm responses to replay", runID)
	}
	if task == "" {
		task = "replayed task"
	}

	// Disposable copy: CopyTree excludes .git/.gif, and every write the
	// replayed loop makes lands in tmp (issue #79: never the origin).
	tmp, err := os.MkdirTemp("", "gif-replay-"+runID+"-*")
	if err != nil {
		return "", nil, err
	}
	defer os.RemoveAll(tmp)
	if err := heal.CopyTree(root, tmp, nil); err != nil {
		return "", nil, fmt.Errorf("replay copy: %w", err)
	}
	tmpRoot, _ := absRoot(tmp)
	tmpSt, err := store.Open(tmpRoot)
	if err != nil {
		return "", nil, err
	}
	replayRunID, err := tmpSt.NewRun(task)
	if err != nil {
		return "", nil, err
	}
	maxTurns := len(script)
	if maxTurns < 1 {
		maxTurns = 1
	}
	cfg := runConfig{
		root: tmpRoot, st: tmpSt, runID: replayRunID,
		policy:   guard.Policy{Root: tmpRoot},
		checker:  checker,
		maxTurns: maxTurns,
		noLearn:  true,
		sandbox:  sandboxOn,
	}
	res, rerr := runAgent(context.Background(), cfg, &llm.Fake{Script: script}, task)
	replayed := replayOutcome{Status: string(res.Status), Turns: res.Turns}
	if rerr != nil {
		replayed.Status = "failed"
	}
	if evs, err := tmpSt.ReadEvents(replayRunID); err == nil {
		for _, ev := range evs {
			if ev.Kind == "tool" {
				name, _ := ev.Payload["tool"].(string)
				replayed.Tools = append(replayed.Tools, name)
			}
		}
	}
	divergences := diffReplayOutcome(orig, replayed)
	var b strings.Builder
	fmt.Fprintf(&b, "replay %s in disposable copy (offline, scripted client)\n", runID)
	fmt.Fprintf(&b, "  original: status=%s turns=%d tools=%v\n", orig.Status, orig.Turns, orig.Tools)
	fmt.Fprintf(&b, "  replayed: status=%s turns=%d tools=%v\n", replayed.Status, replayed.Turns, replayed.Tools)
	if len(divergences) == 0 {
		b.WriteString("  match: replay is faithful\n")
	} else {
		for _, d := range divergences {
			fmt.Fprintf(&b, "  DIVERGENCE: %s\n", d)
		}
	}
	return b.String(), divergences, nil
}

// replayScriptFromEvents reconstructs the recorded LLM responses: each llm
// event becomes one Response whose tool calls are the tool events that
// followed it (name + recorded args), in order. It also returns the
// original outcome (finished status/turns + tool sequence) and the checker
// command recorded by the verifier, when any.
func replayScriptFromEvents(events []store.Event) ([]llm.Response, replayOutcome, string) {
	var script []llm.Response
	var orig replayOutcome
	checker := ""
	for i, ev := range events {
		switch ev.Kind {
		case "checker":
			if c, _ := ev.Payload["command"].(string); c != "" && checker == "" {
				checker = c
			}
		case "finished", "api_finished":
			if s, _ := ev.Payload["status"].(string); s != "" {
				orig.Status = s
			}
			if n, ok := ev.Payload["turns"].(float64); ok {
				orig.Turns = int(n)
			}
		case "tool":
			name, _ := ev.Payload["tool"].(string)
			orig.Tools = append(orig.Tools, name)
		case "llm":
			text, _ := ev.Payload["text"].(string)
			resp := llm.Response{Text: text}
			// Following tool events belong to this response, until the
			// next llm event. Names come from the tool events themselves
			// (the llm payload only records names, no args).
			want := -1
			if names, ok := ev.Payload["tool_calls"].([]any); ok {
				want = len(names)
			}
			for j := i + 1; j < len(events) && events[j].Kind != "llm"; j++ {
				if events[j].Kind != "tool" {
					continue
				}
				if want >= 0 && len(resp.ToolCalls) >= want {
					break
				}
				name, _ := events[j].Payload["tool"].(string)
				args := "{}"
				if a, _ := events[j].Payload["args"].(string); strings.TrimSpace(a) != "" && json.Valid([]byte(a)) {
					args = a
				}
				resp.ToolCalls = append(resp.ToolCalls, llm.ToolCall{Name: name, Args: json.RawMessage(args)})
			}
			script = append(script, resp)
		}
	}
	if orig.Turns == 0 {
		orig.Turns = len(script)
	}
	if orig.Status == "" {
		orig.Status = "unknown"
	}
	return script, orig, checker
}

// diffReplayOutcome compares the recorded outcome with the replayed one.
func diffReplayOutcome(orig, replayed replayOutcome) []string {
	var out []string
	if orig.Status != replayed.Status {
		out = append(out, fmt.Sprintf("status: original %q, replayed %q", orig.Status, replayed.Status))
	}
	if orig.Turns != replayed.Turns {
		out = append(out, fmt.Sprintf("turns: original %d, replayed %d", orig.Turns, replayed.Turns))
	}
	if strings.Join(orig.Tools, ",") != strings.Join(replayed.Tools, ",") {
		out = append(out, fmt.Sprintf("tool sequence: original %v, replayed %v", orig.Tools, replayed.Tools))
	}
	return out
}
