package main

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/KunjShah95/gif/internal/guard"
	"github.com/KunjShah95/gif/internal/llm"
	"github.com/KunjShah95/gif/internal/store"
)

// routeModel answers by inspecting the request: coordinator vs task session.
type routeModel struct {
	mu         sync.Mutex
	reqs       []llm.Request
	turn       int
	coordCalls []llm.ToolCall
}

func (m *routeModel) Complete(_ context.Context, req llm.Request) (llm.Response, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reqs = append(m.reqs, req)
	isTask := strings.Contains(req.System, "task session delegated by a coordinator")
	if isTask {
		return llm.Response{Text: "sub-report: found the answer 42"}, nil
	}
	if m.turn < len(m.coordCalls) {
		c := m.coordCalls[m.turn]
		m.turn++
		return llm.Response{ToolCalls: []llm.ToolCall{c}}, nil
	}
	return llm.Response{Text: "coordinator done"}, nil
}

func jc(name string, v any) llm.ToolCall {
	b, _ := json.Marshal(v)
	return llm.ToolCall{Name: name, Args: b}
}

func runCoord(t *testing.T, async bool, calls ...llm.ToolCall) (*routeModel, agentResult) {
	ws := t.TempDir()
	t.Setenv("GIF_HOME", t.TempDir())
	st, _ := store.Open(ws)
	id, _ := st.NewRun("coord")
	m := &routeModel{coordCalls: calls}
	res, err := runAgent(context.Background(), runConfig{root: ws, st: st, runID: id, policy: guard.Policy{Root: ws}, maxTurns: 10, coordAsync: async, noLearn: true}, m, "orchestrate")
	if err != nil {
		t.Fatal(err)
	}
	return m, agentResult{res.Status == "done", res.Final}
}

type agentResult struct {
	ok    bool
	final string
}

func TestTaskToolRunsIsolatedSession(t *testing.T) {
	m, res := runCoord(t, false, jc("task", map[string]any{"brief": "find the answer", "title": "answer"}))
	if !res.ok {
		t.Fatalf("%+v", res)
	}
	var task, coordTurn2 *llm.Request
	for i := range m.reqs {
		if strings.Contains(m.reqs[i].System, "task session delegated") {
			task = &m.reqs[i]
		}
	}
	if task == nil {
		t.Fatal("no task session ran")
	}
	for _, sc := range task.Tools {
		if coordToolNames[sc.Name] {
			t.Fatalf("task sessions must not be able to delegate (%s)", sc.Name)
		}
	}
	if len(task.Messages) != 1 || !strings.Contains(task.Messages[0].Content, "find the answer") {
		t.Fatalf("task session must start fresh with only its brief: %+v", task.Messages)
	}
	// the coordinator's next request carries the bounded report as a tool result
	for i := range m.reqs {
		if !strings.Contains(m.reqs[i].System, "task session delegated") {
			coordTurn2 = &m.reqs[i]
		}
	}
	last := coordTurn2.Messages[len(coordTurn2.Messages)-1].Content
	if !strings.Contains(last, "<task-report") || !strings.Contains(last, "found the answer 42") {
		t.Fatalf("report not delivered: %q", last)
	}
}

func TestAsyncTasksLedgerReviewAndCancel(t *testing.T) {
	m, res := runCoord(t, true,
		jc("task_create", map[string]any{"brief": "job one", "title": "one"}),
		jc("task_report", map[string]any{"id": "t1", "wait_seconds": 5}),
		jc("task_review", map[string]any{"id": "t1"}),
		jc("task_report", map[string]any{"id": "t2", "wait_seconds": 5}),
		jc("task_list", map[string]any{}),
		jc("task_cancel", map[string]any{"id": "t1"}),
	)
	if !res.ok {
		t.Fatalf("%+v", res)
	}
	var sawSchemas bool
	for _, sc := range m.reqs[0].Tools {
		if sc.Name == "task_review" {
			sawSchemas = true
		}
	}
	if !sawSchemas {
		t.Fatal("async tools must be advertised with -coord")
	}
	var all []string
	for _, r := range m.reqs {
		for _, msg := range r.Messages {
			all = append(all, msg.Content)
		}
	}
	joined := strings.Join(all, "\n")
	for _, want := range []string{`<task-report id="t1"`, "review started as t2", `<task-report id="t2"`, "Task ledger:", "already done"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q", want)
		}
	}
	// the reviewer's brief embeds the claimed report and forbids trusting it
	found := false
	for _, r := range m.reqs {
		if len(r.Messages) > 0 && strings.Contains(r.Messages[0].Content, "Independently review") {
			found = true
		}
	}
	if !found {
		t.Fatal("reviewer session did not start")
	}
}
