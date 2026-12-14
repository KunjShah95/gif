package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/KunjShah95/gif/internal/llm"
)

// ParseSteps extracts a step list from a planner response: a JSON array of
// strings if present, else a bullet/numbered list. Falls back to [task].
func ParseSteps(text, task string) []string {
	if i, j := strings.Index(text, "["), strings.LastIndex(text, "]"); i >= 0 && j > i {
		var steps []string
		if json.Unmarshal([]byte(text[i:j+1]), &steps) == nil {
			if out := cleanSteps(steps); len(out) > 0 {
				return out
			}
		}
	}
	var lines []string
	structured := false
	for _, ln := range strings.Split(text, "\n") {
		s := strings.TrimSpace(ln)
		if strings.HasPrefix(s, "-") || strings.HasPrefix(s, "*") {
			structured = true
		}
		s = strings.TrimSpace(strings.TrimPrefix(s, "-"))
		s = strings.TrimSpace(strings.TrimPrefix(s, "*"))
		// strip leading "1." numbering
		if idx := strings.Index(s, ". "); idx > 0 && idx <= 3 {
			head := s[:idx]
			isNum := true
			for _, r := range head {
				if r < '0' || r > '9' {
					isNum = false
				}
			}
			if isNum {
				structured = true
				s = strings.TrimSpace(s[idx+2:])
			}
		}
		if s != "" && !strings.HasPrefix(s, "```") {
			lines = append(lines, s)
		}
	}
	// Only a structured (bulleted/numbered or multi-line) reply counts as a
	// plan; a single prose line falls back to executing the task itself.
	if structured || len(lines) > 1 {
		if out := cleanSteps(lines); len(out) > 0 {
			return out
		}
	}
	return []string{task}
}

func cleanSteps(in []string) []string {
	var out []string
	for _, s := range in {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	if len(out) > 8 {
		out = out[:8]
	}
	return out
}

type PlanResult struct {
	Steps       []string
	Results     []Result
	Status      Status
	TotalTurns  int
	Final       string
	CompletedAt int // steps completed (done)
}

// StepExec executes one brief step (a worker run) and returns its result.
type StepExec func(ctx context.Context, step string, idx int) (Result, error)

// PlanOptions tunes RunPlan (issue #77). MaxReplans bounds in-flight
// re-planning: when a step fails, the planner is asked for a revised
// remaining plan instead of stopping at the first non-done step.
type PlanOptions struct {
	MaxReplans int
}

// RunPlan is plan-and-execute orchestration (doc 05) with no re-planning:
// execution stops at the first non-done step.
func RunPlan(ctx context.Context, planner llm.Client, task string, exec StepExec, onEvent func(kind string, payload map[string]any)) (PlanResult, error) {
	return RunPlanOpts(ctx, planner, task, exec, PlanOptions{}, onEvent)
}

// RunPlanOpts is RunPlan with options. With MaxReplans > 0 a failed step
// triggers a bounded re-plan of the REMAINING work (failed step included
// as context, never silently dropped): the planner sees the overall task,
// completed steps, the failure and the remaining steps, and returns a
// revised remaining plan. Total executions stay bounded.
func RunPlanOpts(ctx context.Context, planner llm.Client, task string, exec StepExec, opts PlanOptions, onEvent func(kind string, payload map[string]any)) (PlanResult, error) {
	emit := func(kind string, p map[string]any) {
		if onEvent != nil {
			onEvent(kind, p)
		}
	}
	resp, err := planner.Complete(ctx, llm.Request{
		System:   "You are a planning agent. Reply with ONLY a JSON array of short imperative steps (strings), no prose, no markdown fences.",
		Messages: []llm.Message{{Role: "user", Content: "Task: " + task + "\nBreak it into at most 5 concrete steps that a coding worker with file/shell tools can execute sequentially."}},
	})
	if err != nil {
		return PlanResult{Status: StatusPartial}, fmt.Errorf("planner: %w", err)
	}
	steps := ParseSteps(resp.Text, task)
	emit("plan", map[string]any{"steps": steps, "task": task})
	out := PlanResult{Steps: steps, Status: StatusDone}
	if opts.MaxReplans > 0 {
		return runPlanReplanning(ctx, planner, task, steps, exec, opts, emit, out)
	}
	for i, step := range steps {
		emit("step", map[string]any{"index": i, "step": step})
		res, err := exec(ctx, fmt.Sprintf("Overall task: %s\n\nYour step %d of %d: %s", task, i+1, len(steps), step), i)
		if err != nil {
			out.Status = StatusPartial
			out.Final = fmt.Sprintf("step %d (%q) failed: %v — remaining steps skipped", i+1, step, err)
			out.Results = append(out.Results, Result{Status: StatusPartial, Note: err.Error()})
			return out, nil
		}
		out.Results = append(out.Results, res)
		out.TotalTurns += res.Turns
		if res.Status != StatusDone {
			out.Status = StatusPartial
			out.Final = fmt.Sprintf("step %d (%q) ended %s: %s — remaining steps skipped", i+1, step, res.Status, res.Note)
			return out, nil
		}
		out.CompletedAt++
		out.Final = res.Final
	}
	return out, nil
}

// runPlanReplanning executes the queue with bounded re-planning (L4,
// issue #77): a failed step asks the planner for a revised remaining
// plan (bounded by opts.MaxReplans and a hard execution cap) instead of
// returning an immediate partial where budget allows continuing.
func runPlanReplanning(ctx context.Context, planner llm.Client, task string, steps []string, exec StepExec, opts PlanOptions, emit func(kind string, payload map[string]any), out PlanResult) (PlanResult, error) {
	pending := append([]string{}, steps...)
	var completed []string
	replans := 0
	maxExecs := len(steps) + 3*opts.MaxReplans + 2
	execs := 0
	for len(pending) > 0 {
		if execs >= maxExecs {
			out.Status = StatusPartial
			out.Final = fmt.Sprintf("plan execution cap reached; remaining steps skipped: %v", pending)
			return out, nil
		}
		step := pending[0]
		pending = pending[1:]
		emit("step", map[string]any{"index": execs, "step": step})
		res, err := exec(ctx, fmt.Sprintf("Overall task: %s\n\nYour step %d: %s", task, execs+1, step), execs)
		execs++
		out.TotalTurns += res.Turns
		if err == nil && res.Status == StatusDone {
			out.CompletedAt++
			completed = append(completed, step)
			out.Final = res.Final
			out.Results = append(out.Results, res)
			continue
		}
		// Failed step (or exec error): record it, then re-plan if allowed.
		failNote := res.Note
		if err != nil {
			failNote = err.Error()
		}
		out.Results = append(out.Results, Result{Status: StatusPartial, Note: failNote})
		if replans >= opts.MaxReplans {
			out.Status = StatusPartial
			out.Final = fmt.Sprintf("step %q ended %s: %s ? remaining steps skipped: %v", step, res.Status, failNote, pending)
			return out, nil
		}
		replans++
		resp, perr := planner.Complete(ctx, llm.Request{
			System:   "You are a planning agent. Reply with ONLY a JSON array of short imperative steps (strings), no prose, no markdown fences.",
			Messages: []llm.Message{{Role: "user", Content: fmt.Sprintf("Overall task: %s\nCompleted steps: %v\nFailed step: %s (outcome: %s)\nRemaining planned steps: %v\nThe failed step did not complete. Produce a REVISED remaining plan (different approach where needed, at most 5 steps) starting from the failed work.", task, completed, step, failNote, pending)}},
		})
		if perr != nil {
			out.Status = StatusPartial
			out.Final = fmt.Sprintf("step %q failed (%s) and re-planning failed: %v ? remaining steps skipped: %v", step, failNote, perr, pending)
			return out, nil
		}
		revised := ParseSteps(resp.Text, task)
		emit("plan_replan", map[string]any{"attempt": replans, "failed": step, "note": failNote, "revised": revised})
		pending = revised
	}
	out.Status = StatusDone
	return out, nil
}
