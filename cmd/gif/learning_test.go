package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/KunjShah95/gif/internal/guard"
	"github.com/KunjShah95/gif/internal/learn"
	"github.com/KunjShah95/gif/internal/llm"
	"github.com/KunjShah95/gif/internal/store"
)

// stubModel is a real-looking (non-Fake) client: the learning loop is off
// for *llm.Fake by design, so this exercises the real path.
type stubModel struct {
	script []llm.Response
	i      int
	reqs   []llm.Request
}

func (s *stubModel) Complete(_ context.Context, req llm.Request) (llm.Response, error) {
	s.reqs = append(s.reqs, req)
	r := s.script[min(s.i, len(s.script)-1)]
	s.i++
	return r, nil
}

func TestLearningLoopEndToEnd(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("GIF_HOME", t.TempDir())
	st, err := store.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	runID, err := st.NewRun("learning e2e")
	if err != nil {
		t.Fatal(err)
	}
	if err := learn.CreateSkill(ws, learn.Skill{Name: "fix-go-tests", Description: "fix failing go tests", Body: "1. run go test"}); err != nil {
		t.Fatal(err)
	}
	args := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	call := func(name string, v any) llm.Response {
		return llm.Response{ToolCalls: []llm.ToolCall{{Name: name, Args: args(v)}}}
	}
	// 7 tool calls make the run non-trivial; the checker only passes once the
	// agent has written its skill, so the run ends right after that call.
	model := &stubModel{script: []llm.Response{
		call("skill_view", map[string]any{"name": "fix-go-tests"}),
		call("skill_list", map[string]any{}), call("skill_list", map[string]any{}),
		call("skill_list", map[string]any{"x": 1}), call("skill_list", map[string]any{"x": 2}),
		call("memory", map[string]any{"action": "add", "text": "project uses table tests"}),
		call("skill_manage", map[string]any{"action": "create", "name": "add-table-test", "description": "add a table driven test", "body": "1. copy pattern"}),
		{Text: `{"memory":[{"action":"add","scope":"project","text":"run go vet before tests"}],"skills":[],"notes":"x"}`}, // reflection
	}}
	res, err := runAgent(context.Background(), runConfig{
		root: ws, st: st, runID: runID, policy: guard.Policy{Root: ws}, maxTurns: 12, checker: "test -s .gif/skills/add-table-test/SKILL.md",
	}, model, "fix the failing tests in the calculator")
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "done" {
		t.Fatalf("status=%s note=%s", res.Status, res.Note)
	}
	// 1. the agent saved a skill + memory with the tools
	if _, err := learn.LoadSkill(ws, "add-table-test"); err != nil {
		t.Fatalf("skill not created by the agent: %v", err)
	}
	mem := strings.Join(learn.ReadMemory(ws, "project"), "|")
	if !strings.Contains(mem, "table tests") {
		t.Fatalf("memory tool not applied: %q", mem)
	}
	// 2. the system prompt carried the skill index, not the skill body
	sys := model.reqs[0].System
	if !strings.Contains(sys, "fix-go-tests") || strings.Contains(sys, "1. run go test") {
		t.Fatalf("system prompt should index (not inline) relevant skills:\n%s", sys)
	}
	// 3. the used skill was credited after the verified run
	s, _ := learn.LoadSkill(ws, "fix-go-tests")
	if s.Uses != 1 || s.Successes != 1 {
		t.Fatalf("skill outcome not tracked: %+v", s)
	}
	// 4. post-run reflection saved one more memory entry
	if !strings.Contains(strings.Join(learn.ReadMemory(ws, "project"), "|"), "go vet") {
		t.Fatalf("reflection not applied: %v", learn.ReadMemory(ws, "project"))
	}
}

func TestLearningOffForFakeAndEnv(t *testing.T) {
	if learningOn(runConfig{}, &llm.Fake{}) {
		t.Fatal("scripted clients must not enable learning")
	}
	t.Setenv("GIF_LEARN", "off")
	if learningOn(runConfig{}, &stubModel{}) {
		t.Fatal("GIF_LEARN=off must disable")
	}
}
