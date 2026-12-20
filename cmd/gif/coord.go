package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/KunjShah95/gif/internal/agent"
	"github.com/KunjShah95/gif/internal/coord"
	"github.com/KunjShah95/gif/internal/learn"
	"github.com/KunjShah95/gif/internal/llm"
	"github.com/KunjShah95/gif/internal/project"
	"github.com/KunjShah95/gif/internal/worktree"
)

var coordToolNames = map[string]bool{"task": true, "fan_out": true, "task_create": true, "task_list": true, "task_report": true,
	"task_cancel": true, "task_retry": true, "task_review": true, "task_apply": true, "task_message": true,
	"msg_send": true, "msg_inbox": true, "task_summary": true,
	"task_claim": true, "task_claims": true, "task_release_claims": true, "task_conflicts": true}

func objSchema(props string, required ...string) json.RawMessage {
	req, _ := json.Marshal(required)
	return json.RawMessage(`{"type":"object","properties":{` + props + `},"required":` + string(req) + `}`)
}

func coordSchemas(async bool, agents []project.Agent) []llm.ToolSchema {
	agentProp, agentDesc := "", ""
	if len(agents) > 0 {
		var names []string
		for _, a := range agents {
			names = append(names, `"`+a.Name+`"`)
		}
		agentProp = `,"agent":{"type":"string","enum":[` + strings.Join(names, ",") + `],"description":"named subagent (own prompt, tool scope, model); omit for a general task"}`
		agentDesc = " Named subagents are available: pass agent to use one."
	}
	isoProp := `,"isolate":{"type":"boolean","description":"run in its own git worktree so parallel tasks cannot clobber each other; its changes come back as a patch you merge with task_apply"}`
	budgetProp := `,"max_turns":{"type":"integer","description":"per-task turn budget; cumulative across retries (omit/0 = coordinator default). Exceeding it ends the task partial, not failed"},"max_usd":{"type":"number","description":"per-task USD budget; cumulative across retries (omit/0 = coordinator default)"}`
	graphProp := `,"group":{"type":"string","description":"team/group label for routing and reporting"},"depends_on":{"type":"array","items":{"type":"string"},"description":"task IDs that must finish (done) before this task starts"},"parent_id":{"type":"string","description":"parent task ID (for hierarchical orchestration)"}`
	s := []llm.ToolSchema{{
		Name: "task",
		Description: "Delegate a self-contained subtask to an isolated sub-agent and wait for its report. The sub-agent starts with a fresh context (it cannot see this conversation), so the brief must contain everything it needs. " +
			"Use it for broad exploration, independent investigations or work whose transcript you do not need in your own context." + agentDesc,
		Parameters: objSchema(`"brief":{"type":"string","description":"complete instructions + expected report format"},"title":{"type":"string"}`+agentProp+isoProp+budgetProp+graphProp, "brief"),
	}, {
		Name:        "fan_out",
		Description: "Run the same brief over N inputs in parallel (bounded by task queue/limits) and return the merged reports in INPUT order. Use brief_template with a {} placeholder per input. For mutating work pass isolate:true so parallel sessions cannot clobber each other." + agentDesc,
		Parameters:  objSchema(`"brief_template":{"type":"string"},"brief":{"type":"string"},"inputs":{"type":"array","items":{"type":"string"}},"title":{"type":"string"},"wait_seconds":{"type":"integer","description":"optional overall wait budget for the whole fan-out; on timeout siblings are cancelled and finished reports are returned merged with failure notes"}`+agentProp+isoProp+budgetProp+graphProp, "inputs"),
	}}
	if !async {
		return s
	}
	return append(s,
		llm.ToolSchema{Name: "task_create", Description: "Start a task session in the background (FIFO queue, bounded by limits) and return its id immediately. Continue working; check with task_list / task_report.",
			Parameters: objSchema(`"brief":{"type":"string"},"title":{"type":"string"}`+agentProp+isoProp+budgetProp+graphProp, "brief")},
		llm.ToolSchema{Name: "task_list", Description: "Show the task ledger (id, status, title) and any finished reports not yet delivered.", Parameters: objSchema(``)},
		llm.ToolSchema{Name: "task_summary", Description: "Show a compact swarm summary (counts by status/group, budget, limits) for large numbers of tasks.", Parameters: objSchema(``)},
		llm.ToolSchema{Name: "task_report", Description: "Get a task's report (waits up to wait_seconds if it is still running).",
			Parameters: objSchema(`"id":{"type":"string"},"wait_seconds":{"type":"integer"}`, "id")},
		llm.ToolSchema{Name: "task_cancel", Description: "Cancel one queued or running task; others are untouched.", Parameters: objSchema(`"id":{"type":"string"}`, "id")},
		llm.ToolSchema{Name: "task_retry", Description: "Re-queue a failed, cancelled, interrupted or partial task; it resumes from its saved transcript with its prior context. Pass max_turns/max_usd for a fresh allowance (resets that budget's spent counter); omit to keep the cumulative budget.", Parameters: objSchema(`"id":{"type":"string"},"max_turns":{"type":"integer"},"max_usd":{"type":"number"}`, "id")},
		llm.ToolSchema{Name: "task_apply", Description: "Merge a finished isolated task's patch into the workspace. It is checked first; on a conflict nothing is changed. Fails if other unapplied isolated patches overlap unless force=true.",
			Parameters: objSchema(`"id":{"type":"string"},"force":{"type":"boolean"}`, "id")},
		llm.ToolSchema{Name: "task_message", Description: "Send a steering message to ONE queued or running task (e.g. correct its approach or narrow its scope); it reads it before its next step. Other tasks are untouched.",
			Parameters: objSchema(`"id":{"type":"string"},"message":{"type":"string"}`, "id", "message")},
		llm.ToolSchema{Name: "msg_send", Description: "Send a typed message to a task, a group (group:<name>), or all queued/running tasks. Use for peer/coordination messages; prefer targeted messages over broadcast. Messages are delivered into the recipient's next-turn inbox.",
			Parameters: objSchema(`"to":{"type":"string","description":"task id, group:<name>, or all"},"message":{"type":"string"},"topic":{"type":"string","description":"e.g. steer, info, question, answer, claim, artifact"},"kind":{"type":"string","description":"direct|broadcast|request|reply"},"from":{"type":"string","description":"sender id (default coordinator)"}`, "to", "message")},
		llm.ToolSchema{Name: "msg_inbox", Description: "Read recent coordination messages (optionally filtered by target).", Parameters: objSchema(`"to":{"type":"string"},"limit":{"type":"integer"}`)},
		llm.ToolSchema{Name: "task_claim", Description: "Claim file paths/prefixes for a task/owner to reduce write conflicts (advisory lock). Returns conflicts with existing claims.", Parameters: objSchema(`"owner":{"type":"string","description":"owner id/name (defaults to task id)"},"task_id":{"type":"string"},"group":{"type":"string"},"paths":{"type":"array","items":{"type":"string"}}`, "paths")},
		llm.ToolSchema{Name: "task_claims", Description: "List active path claims (advisory ownership locks).", Parameters: objSchema(``)},
		llm.ToolSchema{Name: "task_release_claims", Description: "Release claims by owner, task id, or claim id.", Parameters: objSchema(`"owner":{"type":"string"}`, "owner")},
		llm.ToolSchema{Name: "task_conflicts", Description: "Show unapplied patch overlaps and claim conflicts for a task.", Parameters: objSchema(`"id":{"type":"string"}`, "id")},
		llm.ToolSchema{Name: "task_review", Description: "Dispatch an independent reviewer for a finished task: a fresh session checks the claimed work against the workspace and answers PASS or FAIL. You decide whether the task is closed.",
			Parameters: objSchema(`"id":{"type":"string"}`, "id")},
	)
}

// attachCoord adds the delegation tools to a run: `task` (synchronous
// sub-agent) always, and the async task_* family when async is true. Task
// sessions are plain runAgent calls with fresh history, depth+1 (so they
// cannot delegate further) and the ledger in their system prompt.
func attachCoord(ctx context.Context, cfg runConfig, client llm.Client, async bool, base agent.ToolFunc) ([]llm.ToolSchema, agent.ToolFunc, string, *coord.Manager, error) {
	return attachCoordWithManager(ctx, cfg, client, async, base, nil)
}

func attachCoordWithManager(ctx context.Context, cfg runConfig, client llm.Client, async bool, base agent.ToolFunc, existing *coord.Manager) ([]llm.ToolSchema, agent.ToolFunc, string, *coord.Manager, error) {
	home, _ := os.UserHomeDir()
	agents, awarns := project.LoadAgents(cfg.root, home)
	for _, w := range awarns {
		fmt.Fprintln(os.Stderr, "[agents]", w)
	}
	worker := client
	if cfg.workerClient != nil {
		worker = cfg.workerClient
	}
	var mgr *coord.Manager
	runner := func(rctx context.Context, t coord.Task) (string, error) {
		c := cfg
		// Per-task budget: the remaining allowance is the limit minus what
		// earlier attempts already spent (spend is cumulative and persisted
		// per turn). A retry carrying a new limit reset the counter, so its
		// allowance is fresh.
		if t.MaxTurns > 0 {
			rem := t.MaxTurns - t.SpentTurns
			if rem <= 0 {
				return "", coord.NewPartial(fmt.Sprintf("turn budget already spent (%d/%d turns); retry with a larger max_turns to continue", t.SpentTurns, t.MaxTurns))
			}
			if c.maxTurns <= 0 || rem < c.maxTurns {
				c.maxTurns = rem
			}
		}
		if t.MaxUSD > 0 {
			rem := t.MaxUSD - t.SpentUSD
			if rem <= 0 {
				return "", coord.NewPartial(fmt.Sprintf("USD budget already spent ($%.4f/$%.4f); retry with a larger max_usd to continue", t.SpentUSD, t.MaxUSD))
			}
			if c.maxUSD <= 0 || rem < c.maxUSD {
				c.maxUSD = rem
			}
		}
		// Resume: a task that already has a run reuses it, so the transcript
		// spans attempts and history can be rebuilt from it.
		runID := t.RunID
		var hist []llm.Message
		resumed := false
		if runID != "" {
			if h, _, herr := loadResume(cfg.root, runID); herr == nil && len(h) > 0 {
				hist, resumed = h, true
			}
		}
		if !resumed {
			id, err := cfg.st.NewRun(t.Brief)
			if err != nil {
				return "", err
			}
			runID = id
		}
		// Link the task to its transcript before the agent starts, so a
		// process killed mid-task still leaves a resumable ledger entry.
		mgr.LinkRun(t.ID, runID)
		if cfg.telCollector != nil {
			// One trace tree for coordinator + subagents (issue #70).
			cfg.telCollector.LinkChildRun(runID, cfg.runID)
		}
		c.runID, c.depth, c.history, c.images = runID, cfg.depth+1, hist, nil
		c.coordMgr = mgr
		parentHook := cfg.eventHook
		c.inbox = func() []string { return mgr.TakeMessages(t.ID) }
		c.eventHook = func(kind string, p map[string]any) {
			changed := true
			switch kind {
			case "llm":
				n, _ := p["turn"].(int)
				mgr.UpdateProgress(t.ID, func(pr *coord.Progress) { pr.Turn = n })
				cost, _ := p["cost_usd"].(float64)
				mgr.AddUsage(t.ID, 1, cost)
			case "tool":
				name, _ := p["tool"].(string)
				mgr.UpdateProgress(t.ID, func(pr *coord.Progress) { pr.LastTool = name })
				changed = false // surfaced with the next turn/checker event; avoids a line per call
			case "checker_pass", "checker":
				pass := kind == "checker_pass" || p["pass"] == true
				mgr.UpdateProgress(t.ID, func(pr *coord.Progress) {
					pr.Checker = map[bool]string{true: "passing", false: "failing"}[pass]
				})
			case "checker_fail":
				mgr.UpdateProgress(t.ID, func(pr *coord.Progress) { pr.Checker = "failing" })
			default:
				changed = false
			}
			if changed && parentHook != nil {
				cur, _ := mgr.Get(t.ID)
				parentHook("task_progress", map[string]any{"id": t.ID, "title": t.Title, "turn": cur.Progress.Turn, "last_tool": cur.Progress.LastTool, "checker": cur.Progress.Checker})
			}
		}
		c.systemAppend = strings.TrimSpace(cfg.systemAppend + "\n\nYou are a task session delegated by a coordinator. Do exactly the brief, then finish with a concise report: what you did, what you found, files touched, anything unresolved.\n" + mgr.Ledger())
		c.prompt = false
		wk := worker
		var tree *worktree.Tree
		note := ""
		if t.Isolate {
			switch {
			case t.Worktree != "" && reusableWorktree(t.Worktree):
				// The previous attempt was killed before its patch was
				// captured, so its worktree (and edits) is still on disk.
				tree = &worktree.Tree{Repo: cfg.root, Dir: t.Worktree}
				defer tree.Remove()
				c.root = tree.Dir
				c.policy.Root = tree.Dir
				c.systemAppend += "\n\nYou are working in an isolated copy of the repository; your changes are returned to the coordinator as a patch. This is the same isolated workspace your previous attempt used and your earlier edits are still there; check git status/diff before redoing anything."
			default:
				tr, terr := worktree.Create(cfg.root)
				switch {
				case terr == nil:
					tree = tr
					defer tree.Remove()
					mgr.SetWorktree(t.ID, tr.Dir)
					c.root = tree.Dir
					c.policy.Root = tree.Dir
					c.systemAppend += "\n\nYou are working in an isolated copy of the repository; your changes are returned to the coordinator as a patch."
					switch {
					case t.Patch != "" && applyPatchToDir(tree.Dir, t.Patch) == nil:
						c.systemAppend += "\n\nYour previous attempt's changes were restored into this fresh worktree from its saved patch; verify them with git status/diff."
					case t.Patch != "":
						c.systemAppend += "\n\nThis is a fresh isolated workspace: your previous attempt's saved patch did not apply cleanly, so its edits are NOT present. Use the history above for what was done and re-check the files."
					case resumed:
						c.systemAppend += "\n\nThis is a fresh isolated workspace: the previous attempt's workspace is gone and no patch was saved, so its edits are NOT present. Use the history above for what was done, and verify the current files before continuing."
					}
				default:
					note = "\n[isolation unavailable: " + terr.Error() + "; the task ran in the shared workspace]"
				}
			}
		}
		if def, ok := project.FindAgent(agents, t.Agent); ok {
			// Named subagent: its own prompt, tool scope (enforced by the gate
			// AND by hiding other tools), model and turn budget.
			c.systemAppend += "\n\n## Subagent: " + def.Name + "\n" + def.Prompt
			// Preloaded learned skills (issue #47): full bodies go into the
			// prompt up front instead of progressive disclosure. An unknown
			// skill fails the task loudly rather than running unprepared.
			for _, skName := range def.Skills {
				sk, serr := learn.LoadSkill(cfg.learnWS(), skName)
				if serr != nil {
					mgr.SetWorktree(t.ID, "")
					return "", fmt.Errorf("subagent %s: preload skill %q: %w", def.Name, skName, serr)
				}
				c.systemAppend += "\n\n## Skill: " + sk.Name + "\n" + sk.Body
			}
			if def.Memory {
				c.memScope = "agent:" + def.Name
				// Agent memory lives in the real workspace even when the
				// task runs in a throwaway worktree (which has no .gif/).
				c.learnRoot = cfg.learnWS()
			}
			if def.MaxTurns > 0 && def.MaxTurns < c.maxTurns {
				c.maxTurns = def.MaxTurns
			}
			if len(def.Tools) > 0 {
				c.rules = project.Rules{Allow: def.Tools, Deny: cfg.rules.Deny}
			}
			if def.Mode != "" {
				// The definition's agent mode overrides the parent
				// run's posture for this subagent only.
				c.agentMode = def.Mode
			}
			if def.Model != "" && cfg.clientFor != nil {
				if mc, merr := cfg.clientFor(def.Model); merr == nil {
					wk = mc
				} else {
					mgr.SetWorktree(t.ID, "")
					return "", fmt.Errorf("subagent %s: model %q: %w", def.Name, def.Model, merr)
				}
			}
		}
		runBrief := t.Brief
		if resumed {
			runBrief = "Continue this task; you were interrupted and are resuming from your earlier work in the history above. Do not redo finished steps: verify the workspace state first.\n\nOriginal brief:\n" + t.Brief
		}
		// Typed handoff (doc 34): propagate the contract to the worker node
		// instead of relying on the brief's free text to carry done_when.
		if checker := effectiveChecker(c.root, cfg.checker); checker != "" && !strings.Contains(strings.ToLower(runBrief), "done_when") {
			runBrief += fmt.Sprintf("\n\nContract:\n- goal: %s\n- done_when: checker `%s` exits 0\n- your final report must include: checker evidence, files touched, anything unresolved", t.Title, checker)
		}
		res, err := runAgent(rctx, c, wk, runBrief)
		_ = cfg.st.Event(runID, "finished", map[string]any{"status": string(res.Status), "turns": res.Turns, "note": res.Note})
		out := res.Final
		if err == nil && res.Status == agent.StatusPartial {
			// Budget/ceiling stop with work intact: the task ends partial
			// with the reason in its report, not failed.
			err = coord.NewPartial(res.Note)
		} else {
			if out == "" {
				out = res.Note
			}
			if err == nil && res.Status != agent.StatusDone {
				err = fmt.Errorf("task ended %s: %s", res.Status, res.Note)
			}
		}
		if tree != nil {
			patch, derr := tree.Diff()
			if derr != nil {
				return out, fmt.Errorf("capture isolated changes: %w", derr)
			}
			// The patch (or its absence) is now in the ledger; clear the
			// worktree pointer so a later retry restores from the patch
			// instead of pointing at the directory removed on return.
			mgr.SetWorktree(t.ID, "")
			if patch != "" {
				files, warns := mgr.SetPatch(t.ID, patch)
				out += "\n[isolated: " + fmt.Sprint(len(files)) + " file(s) changed: " + strings.Join(files, ", ") + "; merge with task_apply " + t.ID + "]"
				for _, w := range warns {
					out += "\n[overlap warning: " + w + " — applying both will conflict; apply one, then re-run or merge by hand]"
				}
				if strings.Contains(patch, "[diff truncated]") {
					out += "\n[patch exceeded the size cap and cannot be applied automatically]"
				}
			} else {
				out += "\n[isolated: no files changed]"
			}
		}
		return out + note, err
	}

	var err error
	if existing != nil {
		mgr = existing
	} else {
		statePath := ""
		if async {
			statePath = filepath.Join(cfg.root, ".gif", "coord", "tasks.json")
		}
		limits := coord.DefaultLimits()
		limits.MaxParallel = coord.DefaultParallel
		if v := strings.TrimSpace(os.Getenv("GIF_COORD_MAX_PARALLEL")); v != "" {
			fmt.Sscanf(v, "%d", &limits.MaxParallel)
		}
		if v := strings.TrimSpace(os.Getenv("GIF_COORD_MAX_QUEUED")); v != "" {
			fmt.Sscanf(v, "%d", &limits.MaxQueued)
		}
		if v := strings.TrimSpace(os.Getenv("GIF_COORD_MAX_PARALLEL_PER_GROUP")); v != "" {
			fmt.Sscanf(v, "%d", &limits.MaxParallelPerGrp)
		}
		if v := strings.TrimSpace(os.Getenv("GIF_COORD_MAX_FANOUT")); v != "" {
			fmt.Sscanf(v, "%d", &limits.MaxFanout)
		}
		if v := strings.TrimSpace(os.Getenv("GIF_COORD_MAX_DEPTH")); v != "" {
			fmt.Sscanf(v, "%d", &limits.MaxDepth)
		}
		if v := strings.TrimSpace(os.Getenv("GIF_COORD_MAX_INBOX")); v != "" {
			fmt.Sscanf(v, "%d", &limits.MaxInbox)
		}
		if v := strings.TrimSpace(os.Getenv("GIF_COORD_MAX_BROADCAST")); v != "" {
			fmt.Sscanf(v, "%d", &limits.MaxBroadcast)
		}
		if v := strings.TrimSpace(os.Getenv("GIF_COORD_GLOBAL_MAX_TURNS")); v != "" {
			fmt.Sscanf(v, "%d", &limits.GlobalMaxTurns)
		}
		if v := strings.TrimSpace(os.Getenv("GIF_COORD_GLOBAL_MAX_USD")); v != "" {
			fmt.Sscanf(v, "%f", &limits.GlobalMaxUSD)
		}
		mgr, err = coord.NewWithLimits(ctx, statePath, limits, runner)
		if err != nil {
			return nil, base, "", nil, err
		}
	}
	extra := ""
	if len(agents) > 0 {
		var b strings.Builder
		b.WriteString("Subagents you can delegate to with the task tool (agent: name):\n")
		for _, a := range agents {
			b.WriteString("- " + a.Name + ": " + a.Description + "\n")
		}
		extra = strings.TrimSpace(b.String())
	}
	if p := mgr.Pending(); len(p) > 0 {
		if extra != "" {
			extra += "\n\n"
		}
		extra += "Task reports finished while you were away (delivered once):\n" + coord.MergeReports(p)
	}
	exec := func(c context.Context, call llm.ToolCall) (string, error) {
		if !coordToolNames[call.Name] {
			return base(c, call)
		}
		var a struct {
			Brief, Title, ID, Agent string
			BriefTemplate           string   `json:"brief_template"`
			Inputs                  []string `json:"inputs"`
			Isolate                 bool
			Message                 string
			WaitSeconds             int      `json:"wait_seconds"`
			MaxTurns                *int     `json:"max_turns"`
			MaxUSD                  *float64 `json:"max_usd"`
			Group                   string   `json:"group"`
			DependsOn               []string `json:"depends_on"`
			ParentID                string   `json:"parent_id"`
			To                      string   `json:"to"`
			Topic                   string   `json:"topic"`
			Kind                    string   `json:"kind"`
			From                    string   `json:"from"`
			Limit                   int      `json:"limit"`
			Owner                   string   `json:"owner"`
			TaskID                  string   `json:"task_id"`
			Paths                   []string `json:"paths"`
			Force                   bool     `json:"force"`
		}
		_ = json.Unmarshal(call.Args, &a)
		budget := coord.Budget{}
		if a.MaxTurns != nil {
			budget.MaxTurns = *a.MaxTurns
		}
		if a.MaxUSD != nil {
			budget.MaxUSD = *a.MaxUSD
		}
		if budget.MaxTurns < 0 || budget.MaxUSD < 0 {
			return "", fmt.Errorf("max_turns and max_usd must be >= 0")
		}
		spec := coord.TaskSpec{Title: a.Title, Brief: a.Brief, Agent: a.Agent, Isolate: a.Isolate, Budget: budget, Group: a.Group, DependsOn: a.DependsOn, ParentID: a.ParentID}
		switch call.Name {
		case "task":
			if a.Agent != "" {
				if _, ok := project.FindAgent(agents, a.Agent); !ok {
					return "", fmt.Errorf("unknown subagent %q", a.Agent)
				}
			}
			t, err := mgr.CreateSpec(spec)
			if err != nil {
				return "", err
			}
			done, err := mgr.Wait(c, t.ID)
			if err != nil {
				_ = mgr.Cancel(t.ID)
				return "", err
			}
			return coord.FormatReport(done), nil
		case "fan_out":
			if a.Agent != "" {
				if _, ok := project.FindAgent(agents, a.Agent); !ok {
					return "", fmt.Errorf("unknown subagent %q", a.Agent)
				}
			}
			template := a.BriefTemplate
			if template == "" {
				template = a.Brief
			}
			if template == "" {
				return "", fmt.Errorf("fan_out needs brief_template (with a {} placeholder) or brief")
			}
			if len(a.Inputs) == 0 {
				return "", fmt.Errorf("fan_out needs at least one input")
			}
			queued := 0
			for _, t := range mgr.List() {
				if t.Status == coord.Queued {
					queued++
				}
			}
			maxQueued := mgr.Limits().MaxQueued
			if len(a.Inputs) > maxQueued-queued {
				return "", fmt.Errorf("fan_out of %d exceeds the queue (max %d queued, %d already queued)", len(a.Inputs), maxQueued, queued)
			}
			baseTitle := a.Title
			if baseTitle == "" {
				baseTitle = "fan_out"
			}
			var ids []string
			for i, in := range a.Inputs {
				brief := strings.ReplaceAll(template, "{}", in)
				if !strings.Contains(template, "{}") {
					brief = template + "\n\nInput:\n" + in
				}
				title := fmt.Sprintf("%s [%d/%d]", baseTitle, i+1, len(a.Inputs))
				child := spec
				child.Title = title
				child.Brief = brief
				t, err := mgr.CreateSpec(child)
				if err != nil {
					return "", err
				}
				ids = append(ids, t.ID)
			}
			// Wait in INPUT order: the merged report follows the caller's
			// list, not completion order (parallelism is bounded by the
			// queue's pump, at most DefaultParallel running).
			//
			// Failure semantics (issue #69): on any wait failure (context
			// cancelled, or the optional wait_seconds budget expiring)
			// cancel EVERY fan_out task -- never just the one being waited
			// on, which would orphan its siblings -- then return whatever
			// finished, merged in input order with per-input failure
			// notes, instead of discarding successful work.
			wctx := c
			if a.WaitSeconds > 0 {
				var cancel context.CancelFunc
				wctx, cancel = context.WithTimeout(c, secs(a.WaitSeconds))
				defer cancel()
			}
			results := make([]coord.Task, len(ids))
			var waitErr error
			for i, id := range ids {
				task, err := mgr.Wait(wctx, id)
				if err != nil {
					waitErr = err
					for _, oid := range ids {
						_ = mgr.Cancel(oid)
					}
					for j, oid := range ids {
						if j < i {
							continue // already collected above
						}
						if gt, ok := mgr.Get(oid); ok {
							results[j] = gt
						} else {
							results[j] = coord.Task{ID: oid, Title: baseTitle, Status: coord.Failed, Error: err.Error()}
						}
						if j == i && results[j].Error == "" {
							results[j].Error = fmt.Sprintf("fan_out waiting on %s: %v", oid, err)
						}
					}
					break
				}
				results[i] = task
			}
			merged := coord.MergeReports(results)
			if waitErr != nil {
				merged += fmt.Sprintf("\n<fan_out note> waiting failed (%v): all fan_out tasks were cancelled where still running; finished reports above are preserved in input order.</fan_out note>", waitErr)
			}
			return merged, nil
		case "task_create":
			if a.Agent != "" {
				if _, ok := project.FindAgent(agents, a.Agent); !ok {
					return "", fmt.Errorf("unknown subagent %q", a.Agent)
				}
			}
			t, err := mgr.CreateSpec(spec)
			if err != nil {
				return "", err
			}
			msg := fmt.Sprintf("started %s (%s). Continue; use task_report to collect it.", t.ID, t.Status)
			if t.Group != "" {
				msg += fmt.Sprintf(" group=%s.", t.Group)
			}
			if len(t.DependsOn) > 0 {
				msg += fmt.Sprintf(" depends_on=%s.", strings.Join(t.DependsOn, ","))
			}
			if budget.MaxTurns > 0 {
				msg += fmt.Sprintf(" max_turns=%d.", budget.MaxTurns)
			}
			if budget.MaxUSD > 0 {
				msg += fmt.Sprintf(" max_usd=$%.4f.", budget.MaxUSD)
			}
			return msg, nil
		case "task_list":
			out := mgr.Ledger()
			if out == "" {
				out = "no tasks"
			}
			out += "\n" + mgr.BudgetSummary()
			if p := mgr.Pending(); len(p) > 0 {
				out += "\n" + coord.MergeReports(p)
			}
			return out, nil
		case "task_summary":
			out := mgr.Summary()
			if p := mgr.Pending(); len(p) > 0 {
				out += "\n" + coord.MergeReports(p)
			}
			return out, nil
		case "task_report":
			wctx := c
			if a.WaitSeconds > 0 {
				var cancel context.CancelFunc
				wctx, cancel = context.WithTimeout(c, secs(a.WaitSeconds))
				defer cancel()
			}
			t, _ := mgr.Get(a.ID)
			if a.WaitSeconds > 0 && !t.Status.Terminal() {
				t, _ = mgr.Wait(wctx, a.ID)
			}
			if t.ID == "" {
				return "", fmt.Errorf("no task %s", a.ID)
			}
			if !t.Status.Terminal() {
				return fmt.Sprintf("%s is %s", t.ID, t.Status), nil
			}
			return coord.FormatReport(t), nil
		case "task_cancel":
			if err := mgr.Cancel(a.ID); err != nil {
				return "", err
			}
			return "cancelled " + a.ID, nil
		case "task_retry":
			if err := mgr.RetryWithBudget(a.ID, budget); err != nil {
				return "", err
			}
			msg := "re-queued " + a.ID + "; it resumes from its saved transcript"
			if budget.MaxTurns > 0 || budget.MaxUSD > 0 {
				msg += " with a fresh budget allowance"
			}
			return msg + ".", nil
		case "task_message":
			if err := mgr.Message(a.ID, a.Message); err != nil {
				return "", err
			}
			return "queued message for " + a.ID + "; it reads it before its next step", nil
		case "msg_send":
			msg, err := mgr.SendMessage(coord.Message{From: a.From, To: a.To, Topic: a.Topic, Kind: a.Kind, Body: a.Message})
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("sent %s to %s (%s)", msg.ID, msg.To, msg.Topic), nil
		case "msg_inbox":
			msgs := mgr.Messages(a.To, a.Limit)
			if len(msgs) == 0 {
				return "no messages", nil
			}
			var b strings.Builder
			for _, msg := range msgs {
				fmt.Fprintf(&b, "[%s] %s -> %s (%s): %s\n", msg.ID, msg.From, msg.To, msg.Topic, msg.Body)
			}
			return strings.TrimSpace(b.String()), nil
		case "task_claim":
			owner := a.Owner
			if owner == "" {
				owner = a.TaskID
			}
			if owner == "" {
				owner = "coordinator"
			}
			added, conflicts, err := mgr.ClaimPaths(a.TaskID, owner, a.Group, a.Paths)
			if err != nil {
				return "", err
			}
			var out strings.Builder
			fmt.Fprintf(&out, "claimed %d path(s) for %s", len(added), owner)
			for _, c := range conflicts {
				fmt.Fprintf(&out, "\nconflict: %s", c)
			}
			return out.String(), nil
		case "task_claims":
			claims := mgr.Claims()
			if len(claims) == 0 {
				return "no claims", nil
			}
			var out strings.Builder
			for _, c := range claims {
				fmt.Fprintf(&out, "%s owner=%s task=%s path=%s group=%s\n", c.ID, c.Owner, c.TaskID, c.Path, c.Group)
			}
			return strings.TrimSpace(out.String()), nil
		case "task_release_claims":
			owner := a.Owner
			if owner == "" {
				owner = a.TaskID
			}
			if owner == "" {
				owner = a.ID
			}
			if owner == "" {
				return "", fmt.Errorf("owner, task_id, or id required")
			}
			n := mgr.ReleaseClaims(owner)
			return fmt.Sprintf("released %d claim(s) for %s", n, owner), nil
		case "task_apply":
			return applyTaskPatch(mgr, cfg.root, a.ID, a.Force)
		case "task_conflicts":
			overlaps := mgr.PatchConflicts(a.ID)
			t, _ := mgr.Get(a.ID)
			claimConf := mgr.ClaimConflicts(a.ID, a.ID, t.Files)
			if len(overlaps) == 0 && len(claimConf) == 0 {
				return "no conflicts", nil
			}
			var b strings.Builder
			for _, o := range overlaps {
				fmt.Fprintf(&b, "patch overlap: %s\n", o)
			}
			for _, c := range claimConf {
				fmt.Fprintf(&b, "claim conflict: %s\n", c)
			}
			return strings.TrimSpace(b.String()), nil
		case "task_review":
			t, ok := mgr.Get(a.ID)
			if !ok || (t.Status != coord.Done && t.Status != coord.Partial) {
				return "", fmt.Errorf("task %s is not finished", a.ID)
			}
			rev, err := mgr.Create("review "+t.ID, "Independently review the work claimed below. Do NOT trust the report: inspect the workspace (read files, run tests, git diff) and verify each claim. Do not modify files. Answer on the first line with PASS or FAIL, then give evidence.\n\nOriginal brief:\n"+t.Brief+"\n\nClaimed report:\n"+t.Report)
			if err != nil {
				return "", err
			}
			return "review started as " + rev.ID + "; read it with task_report. You decide whether " + t.ID + " is closed.", nil
		}
		return "", fmt.Errorf("unknown task tool %s", call.Name)
	}
	return coordSchemas(async, agents), exec, extra, mgr, nil
}

// reusableWorktree reports whether a recorded isolated worktree still exists
// and is a git work tree. Only directories under the OS temp dir qualify (that
// is where worktree.Create puts them), so a stale or corrupt ledger entry can
// never steer a task into an arbitrary directory.
func reusableWorktree(dir string) bool {
	tmp, err := filepath.Abs(os.TempDir())
	if err != nil {
		return false
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(tmp, abs)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	if _, err := os.Stat(filepath.Join(abs, ".git")); err != nil {
		return false
	}
	return worktree.IsRepo(abs)
}

// applyPatchToDir applies a saved task patch inside dir (best effort).
func applyPatchToDir(dir, patch string) error {
	cmd := exec.Command("git", "-C", dir, "apply", "--whitespace=nowarn", "-")
	cmd.Stdin = strings.NewReader(patch + "\n")
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git apply: %v: %s", err, strings.TrimSpace(out.String()))
	}
	return nil
}

func secs(n int) time.Duration {
	if n > 600 {
		n = 600
	}
	return time.Duration(n) * time.Second
}

// applyTaskPatch merges an isolated task's patch into the workspace. The patch
// is checked first; on any conflict nothing is modified.
func applyTaskPatch(mgr *coord.Manager, root, id string, force bool) (string, error) {
	unlock := mgr.BeginMerge()
	defer unlock()
	t, ok := mgr.Get(id)
	if !ok {
		return "", fmt.Errorf("no task %s", id)
	}
	switch {
	case t.Status != coord.Done && t.Status != coord.Partial:
		return "", fmt.Errorf("task %s is %s, not done", id, t.Status)
	case !t.Isolate:
		return "", fmt.Errorf("task %s was not isolated; its edits are already in the workspace", id)
	case t.Applied:
		return "", fmt.Errorf("task %s was already applied", id)
	case t.Patch == "":
		return "task " + id + " changed no files; nothing to apply", nil
	case strings.Contains(t.Patch, "[diff truncated]"):
		return "", fmt.Errorf("task %s's patch exceeded the size cap; merge it by hand", id)
	}
	overlaps := mgr.PatchConflicts(id)
	if len(overlaps) > 0 && !force {
		return "", fmt.Errorf("task %s overlaps with other unapplied patch(es): %s (apply in order or pass force=true)", id, strings.Join(overlaps, "; "))
	}
	conflicts := mgr.ClaimConflicts(t.ID, t.ID, t.Files)
	note := ""
	for _, o := range overlaps {
		note += "\n[patch overlap] " + o
	}
	for _, c := range conflicts {
		note += "\n[claim conflict] " + c
	}
	run := func(args ...string) (string, error) {
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		cmd.Stdin = strings.NewReader(t.Patch + "\n")
		var out bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &out
		err := cmd.Run()
		return strings.TrimSpace(out.String()), err
	}
	if out, err := run("apply", "--check", "--whitespace=nowarn", "-"); err != nil {
		return "", fmt.Errorf("conflict: task %s does not apply cleanly (workspace unchanged). Files: %s\n%s", id, strings.Join(t.Files, ", "), out)
	}
	if out, err := run("apply", "--whitespace=nowarn", "-"); err != nil {
		return "", fmt.Errorf("apply %s: %v: %s", id, err, out)
	}
	mgr.MarkApplied(id)
	return fmt.Sprintf("applied %s: %d file(s): %s%s", id, len(t.Files), strings.Join(t.Files, ", "), note), nil
}
