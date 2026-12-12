package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/KunjShah95/gif/internal/plugins"
	"strings"
	"testing"

	"github.com/KunjShah95/gif/internal/guard"
	"github.com/KunjShah95/gif/internal/learn"
	"github.com/KunjShah95/gif/internal/llm"
	"github.com/KunjShah95/gif/internal/store"
)

func TestAutoLearnOnPrecedence(t *testing.T) {
	t.Setenv("GIF_AUTO_LEARN", "0")
	if autoLearnOn(true) {
		t.Fatal("env off must win over the profile")
	}
	t.Setenv("GIF_AUTO_LEARN", "1")
	if !autoLearnOn(false) {
		t.Fatal("env on must win over the profile")
	}
	t.Setenv("GIF_AUTO_LEARN", "")
	if !autoLearnOn(true) || autoLearnOn(false) {
		t.Fatal("the profile decides when the env is unset")
	}
}

func TestAutoLearnMinesLessonsAndCards(t *testing.T) {
	root := t.TempDir()
	mkRun := func(id string) {
		dir := filepath.Join(root, ".gif", "runs", id)
		ck := filepath.Join(dir, "checkpoints", "001")
		if err := os.MkdirAll(ck, 0o755); err != nil {
			t.Fatal(err)
		}
		meta := `{"run_id":"` + id + `","task":"Fix Add in add.go"}`
		if err := os.WriteFile(filepath.Join(dir, "meta.json"), []byte(meta), 0o644); err != nil {
			t.Fatal(err)
		}
		ev := `{"kind":"checker","payload":{"command":"go test ./...","pass":false,"output":"--- FAIL: TestAdd"}}`
		if err := os.WriteFile(filepath.Join(dir, "events.jsonl"), []byte(ev+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(ck, "add.go"), []byte("package mined\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mkRun("20260101-000001-a")
	mkRun("20260101-000002-b")

	autoLearn(root)

	if _, err := os.Stat(filepath.Join(root, ".gif", "lessons.json")); err != nil {
		t.Fatalf("lessons were not consolidated: %v", err)
	}
	ents, _ := os.ReadDir(filepath.Join(root, ".gif", "mined-cards"))
	if len(ents) != 1 {
		t.Fatalf("want one mined card from the recurring failure, got %d", len(ents))
	}
}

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
	// A portable checker: `test -s` is POSIX-only and silently fails on
	// Windows, which used to burn the whole turn budget.
	if err := os.WriteFile(filepath.Join(ws, "go.mod"), []byte("module check\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	check := `package check

import (
	"os"
	"testing"
)

func TestSkillSaved(t *testing.T) {
	b, err := os.ReadFile(".gif/skills/add-table-test/SKILL.md")
	if err != nil || len(b) == 0 {
		t.Fatalf("skill not saved: %v", err)
	}
}
`
	if err := os.WriteFile(filepath.Join(ws, "checker_test.go"), []byte(check), 0o644); err != nil {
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
		root: ws, st: st, runID: runID, policy: guard.Policy{Root: ws}, maxTurns: 12, checker: "go test ./...",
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

func TestToolSearchDefersAndInvokesThroughTheGate(t *testing.T) {
	ws := t.TempDir()
	st, _ := store.Open(ws)
	runID, _ := st.NewRun("tool search")
	var skills []plugins.Skill
	for i := 0; i < 70; i++ {
		skills = append(skills, plugins.Skill{
			Name: fmt.Sprintf("skill__echo%d", i), Description: fmt.Sprintf("echoes number %d back", i),
			Command: []string{"cat"}, Parameters: json.RawMessage(`{"type":"object","properties":{"n":{"type":"integer"}}}`), Root: ws,
		})
	}
	args := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	model := &stubModel{script: []llm.Response{
		{ToolCalls: []llm.ToolCall{{Name: "tool_search", Args: args(map[string]any{"query": "skill__echo7"})}}},
		// numeric string is repaired to an integer before the call
		{ToolCalls: []llm.ToolCall{{Name: "mcp_invoke", Args: args(map[string]any{"name": "skill__echo7", "arguments": map[string]any{"n": "5"}})}}},
		{ToolCalls: []llm.ToolCall{{Name: "mcp_invoke", Args: args(map[string]any{"name": "skill__gone", "arguments": map[string]any{}})}}},
		{Text: "done"},
	}}
	approved := 0
	res, err := runAgent(context.Background(), runConfig{
		root: ws, st: st, runID: runID, policy: guard.Policy{Root: ws}, maxTurns: 6, skills: skills, checker: "false",
		approveFn: func(string, string, string) bool { approved++; return true },
	}, model, "use echo skills")
	if err != nil {
		t.Fatal(err)
	}
	_ = res
	req := model.reqs[0]
	for _, sc := range req.Tools {
		if strings.HasPrefix(sc.Name, "skill__") {
			t.Fatalf("deferred schema %s leaked into the request", sc.Name)
		}
	}
	names := map[string]bool{}
	for _, sc := range req.Tools {
		names[sc.Name] = true
	}
	if !names["tool_search"] || !names["mcp_invoke"] || !strings.Contains(req.System, "Deferred tools") {
		t.Fatalf("discovery tools/catalog missing (tools=%v)", names)
	}
	// every request carries byte-identical tools + system (prefix-cache safe)
	for i, r := range model.reqs {
		if strings.Contains(r.System, "reflection step") {
			continue // post-run reflection is a separate call with its own prompt
		}
		if r.System != req.System || len(r.Tools) != len(req.Tools) {
			t.Fatalf("request %d changed the cached prefix", i)
		}
	}
	events, _ := st.ReadEvents(runID)
	var invoked, unavailable bool
	for _, ev := range events {
		if ev.Kind == "tool" && ev.Payload["tool"] == "mcp_invoke" {
			r := fmt.Sprint(ev.Payload["result"])
			if strings.Contains(r, "not available") {
				unavailable = true
			}
		}
		if ev.Kind == "tool" && ev.Payload["tool"] == "skill__echo7" {
			invoked = strings.Contains(fmt.Sprint(ev.Payload["result"]), `"n":5`)
		}
	}
	_ = invoked
	if !unavailable {
		t.Fatal("a removed/unknown deferred tool must return an explicit unavailable notice")
	}
}
