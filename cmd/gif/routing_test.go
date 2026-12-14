package main

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/KunjShah95/gif/internal/agent"
	"github.com/KunjShah95/gif/internal/guard"
	"github.com/KunjShah95/gif/internal/llm"
	"github.com/KunjShah95/gif/internal/store"
)

// recClient is a route-recording client (issue #82): it logs every request
// and answers from a fixed script (last response repeats).
type recClient struct {
	mu     sync.Mutex
	reqs   []llm.Request
	script []llm.Response
}

func (c *recClient) Complete(_ context.Context, req llm.Request) (llm.Response, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reqs = append(c.reqs, req)
	i := len(c.reqs) - 1
	if i >= len(c.script) {
		i = len(c.script) - 1
	}
	return c.script[i], nil
}

func (c *recClient) calls() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.reqs)
}

func TestPlannerRoleRoutingUsesPlannerClient(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("GIF_HOME", t.TempDir())
	st, _ := store.Open(ws)
	main := &recClient{script: []llm.Response{{Text: "step done"}}}
	planner := &recClient{script: []llm.Response{{Text: `["step one"]`}}}
	cfg := runConfig{root: ws, st: st, policy: guard.Policy{Root: ws}, maxTurns: 3, noLearn: true, plannerClient: planner}
	out, err := agent.RunPlan(context.Background(), plannerClientFor(cfg, main), "big task", func(ctx context.Context, brief string, idx int) (agent.Result, error) {
		id, serr := st.NewRun(brief)
		if serr != nil {
			return agent.Result{}, serr
		}
		c2 := cfg
		c2.runID = id
		return runAgent(ctx, c2, main, brief)
	}, nil)
	if err != nil || out.Status != agent.StatusDone {
		t.Fatalf("plan: %v %+v", err, out)
	}
	if planner.calls() != 1 {
		t.Fatalf("planner client must take exactly the planning call, got %d", planner.calls())
	}
	if !strings.Contains(planner.reqs[0].System, "planning agent") {
		t.Fatalf("planner request misrouted: %q", planner.reqs[0].System)
	}
	if main.calls() != 1 {
		t.Fatalf("main client must take the coding step call, got %d", main.calls())
	}
	// Unset role falls back to the main client identically to before.
	if got := plannerClientFor(runConfig{}, main); got != llm.Client(main) {
		t.Fatal("unset planner role must fall back to the main client")
	}
}

func TestReflectRoleRoutingUsesReflectClient(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("GIF_HOME", t.TempDir())
	st, _ := store.Open(ws)
	runID, _ := st.NewRun("read then answer")
	main := &recClient{script: []llm.Response{
		{ToolCalls: []llm.ToolCall{jc("read_file", map[string]any{"path": "missing.txt"})}},
		{Text: "tried"},
		{Text: "giving up"},
	}}
	reflect := &recClient{script: []llm.Response{{Text: `{"memory":[],"skills":[],"notes":"nothing to learn"}`}}}
	res, err := runAgent(context.Background(), runConfig{
		root: ws, st: st, runID: runID, policy: guard.Policy{Root: ws},
		maxTurns: 3, checker: "false", reflectClient: reflect,
	}, main, "read then answer")
	if err != nil {
		t.Fatal(err)
	}
	_ = res
	if main.calls() != 3 {
		t.Fatalf("coding calls must hit the main client, got %d", main.calls())
	}
	if reflect.calls() != 1 {
		t.Fatalf("reflection must hit the reflect client exactly once, got %d", reflect.calls())
	}
	if !strings.Contains(reflect.reqs[0].System, "reflection step") {
		t.Fatalf("reflect request misrouted: %q", reflect.reqs[0].System)
	}
	for _, r := range main.reqs {
		if strings.Contains(r.System, "reflection step") {
			t.Fatal("reflection must not run on the main (coding) client when a reflect role is set")
		}
	}
}
