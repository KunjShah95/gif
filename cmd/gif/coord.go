package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/KunjShah95/gif/internal/agent"
	"github.com/KunjShah95/gif/internal/coord"
	"github.com/KunjShah95/gif/internal/llm"
	"github.com/KunjShah95/gif/internal/project"
)

var coordToolNames = map[string]bool{"task": true, "task_create": true, "task_list": true, "task_report": true,
	"task_cancel": true, "task_retry": true, "task_review": true}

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
	s := []llm.ToolSchema{{
		Name: "task",
		Description: "Delegate a self-contained subtask to an isolated sub-agent and wait for its report. The sub-agent starts with a fresh context (it cannot see this conversation), so the brief must contain everything it needs. " +
			"Use it for broad exploration, independent investigations or work whose transcript you do not need in your own context." + agentDesc,
		Parameters: objSchema(`"brief":{"type":"string","description":"complete instructions + expected report format"},"title":{"type":"string"}`+agentProp, "brief"),
	}}
	if !async {
		return s
	}
	return append(s,
		llm.ToolSchema{Name: "task_create", Description: "Start a task session in the background (FIFO queue, ≤3 run at once, ≤20 queued) and return its id immediately. Continue working; check with task_list / task_report.",
			Parameters: objSchema(`"brief":{"type":"string"},"title":{"type":"string"}`+agentProp, "brief")},
		llm.ToolSchema{Name: "task_list", Description: "Show the task ledger (id, status, title) and any finished reports not yet delivered.", Parameters: objSchema(``)},
		llm.ToolSchema{Name: "task_report", Description: "Get a task's report (waits up to wait_seconds if it is still running).",
			Parameters: objSchema(`"id":{"type":"string"},"wait_seconds":{"type":"integer"}`, "id")},
		llm.ToolSchema{Name: "task_cancel", Description: "Cancel one queued or running task; others are untouched.", Parameters: objSchema(`"id":{"type":"string"}`, "id")},
		llm.ToolSchema{Name: "task_retry", Description: "Re-queue a failed, cancelled or interrupted task.", Parameters: objSchema(`"id":{"type":"string"}`, "id")},
		llm.ToolSchema{Name: "task_review", Description: "Dispatch an independent reviewer for a finished task: a fresh session checks the claimed work against the workspace and answers PASS or FAIL. You decide whether the task is closed.",
			Parameters: objSchema(`"id":{"type":"string"}`, "id")},
	)
}

// attachCoord adds the delegation tools to a run: `task` (synchronous
// sub-agent) always, and the async task_* family when async is true. Task
// sessions are plain runAgent calls with fresh history, depth+1 (so they
// cannot delegate further) and the ledger in their system prompt.
func attachCoord(ctx context.Context, cfg runConfig, client llm.Client, async bool, base agent.ToolFunc) ([]llm.ToolSchema, agent.ToolFunc, string, error) {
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
		id, err := cfg.st.NewRun(t.Brief)
		if err != nil {
			return "", err
		}
		c := cfg
		c.runID, c.depth, c.history, c.images = id, cfg.depth+1, nil, nil
		c.eventHook = func(string, map[string]any) {}
		c.systemAppend = strings.TrimSpace(cfg.systemAppend + "\n\nYou are a task session delegated by a coordinator. Do exactly the brief, then finish with a concise report: what you did, what you found, files touched, anything unresolved.\n" + mgr.Ledger())
		c.prompt = false
		wk := worker
		if def, ok := project.FindAgent(agents, t.Agent); ok {
			// Named subagent: its own prompt, tool scope (enforced by the gate
			// AND by hiding other tools), model and turn budget.
			c.systemAppend += "\n\n## Subagent: " + def.Name + "\n" + def.Prompt
			if def.MaxTurns > 0 && def.MaxTurns < c.maxTurns {
				c.maxTurns = def.MaxTurns
			}
			if len(def.Tools) > 0 {
				c.rules = project.Rules{Allow: def.Tools, Deny: cfg.rules.Deny}
			}
			if def.Model != "" && cfg.clientFor != nil {
				if mc, merr := cfg.clientFor(def.Model); merr == nil {
					wk = mc
				} else {
					return "", fmt.Errorf("subagent %s: model %q: %w", def.Name, def.Model, merr)
				}
			}
		}
		res, err := runAgent(rctx, c, wk, t.Brief)
		_ = cfg.st.Event(id, "finished", map[string]any{"status": string(res.Status), "turns": res.Turns, "note": res.Note})
		out := res.Final
		if out == "" {
			out = res.Note
		}
		if err == nil && res.Status != agent.StatusDone {
			err = fmt.Errorf("task ended %s: %s", res.Status, res.Note)
		}
		return out, err
	}
	var err error
	statePath := ""
	if async {
		statePath = filepath.Join(cfg.root, ".gif", "coord", "tasks.json")
	}
	mgr, err = coord.New(ctx, statePath, coord.DefaultParallel, runner)
	if err != nil {
		return nil, base, "", err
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
			WaitSeconds             int `json:"wait_seconds"`
		}
		_ = json.Unmarshal(call.Args, &a)
		switch call.Name {
		case "task":
			if a.Agent != "" {
				if _, ok := project.FindAgent(agents, a.Agent); !ok {
					return "", fmt.Errorf("unknown subagent %q", a.Agent)
				}
			}
			t, err := mgr.CreateAgent(a.Title, a.Brief, a.Agent)
			if err != nil {
				return "", err
			}
			done, err := mgr.Wait(c, t.ID)
			if err != nil {
				_ = mgr.Cancel(t.ID)
				return "", err
			}
			return coord.FormatReport(done), nil
		case "task_create":
			if a.Agent != "" {
				if _, ok := project.FindAgent(agents, a.Agent); !ok {
					return "", fmt.Errorf("unknown subagent %q", a.Agent)
				}
			}
			t, err := mgr.CreateAgent(a.Title, a.Brief, a.Agent)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("started %s (%s). Continue; use task_report to collect it.", t.ID, t.Status), nil
		case "task_list":
			out := mgr.Ledger()
			if out == "" {
				out = "no tasks"
			}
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
			if err := mgr.Retry(a.ID); err != nil {
				return "", err
			}
			return "re-queued " + a.ID, nil
		case "task_review":
			t, ok := mgr.Get(a.ID)
			if !ok || t.Status != coord.Done {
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
	return coordSchemas(async, agents), exec, extra, nil
}

func secs(n int) time.Duration {
	if n > 600 {
		n = 600
	}
	return time.Duration(n) * time.Second
}
