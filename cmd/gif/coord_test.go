package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/KunjShah95/gif/internal/coord"
	"github.com/KunjShah95/gif/internal/guard"
	"github.com/KunjShah95/gif/internal/learn"
	"github.com/KunjShah95/gif/internal/llm"
	"github.com/KunjShah95/gif/internal/project"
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
		if sc.Name == "task" || sc.Name == "task_create" {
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

func TestNamedSubagentScopesToolsPromptAndModel(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("GIF_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	agentDir := filepath.Join(ws, ".gif", "agents")
	_ = os.MkdirAll(agentDir, 0o755)
	_ = os.WriteFile(filepath.Join(agentDir, "reviewer.md"), []byte("---\nname: reviewer\ndescription: Reviews diffs for bugs\ntools: read_file, list_dir\nmodel: cheap-model\nmax_turns: 3\n---\nYou are a meticulous reviewer. Never edit files."), 0o644)
	_ = os.WriteFile(filepath.Join(agentDir, "broken.md"), []byte("---\nname: broken\n---\nno description"), 0o644)

	st, _ := store.Open(ws)
	id, _ := st.NewRun("agents")
	coordinator := &routeModel{coordCalls: []llm.ToolCall{jc("task", map[string]any{"brief": "review the diff", "agent": "reviewer"})}}
	cheap := &routeModel{}
	var builtFor []string
	res, err := runAgent(context.Background(), runConfig{
		root: ws, st: st, runID: id, policy: guard.Policy{Root: ws}, maxTurns: 10, noLearn: true,
		clientFor: func(m string) (llm.Client, error) { builtFor = append(builtFor, m); return cheap, nil },
	}, coordinator, "orchestrate")
	if err != nil || res.Status != "done" {
		t.Fatalf("%v %+v", err, res)
	}
	if len(builtFor) != 1 || builtFor[0] != "cheap-model" {
		t.Fatalf("subagent must run on its own model: %v", builtFor)
	}
	if len(cheap.reqs) == 0 {
		t.Fatal("subagent ran on the wrong client")
	}
	sub := cheap.reqs[0]
	if !strings.Contains(sub.System, "meticulous reviewer") || !strings.Contains(sub.System, "task session delegated") {
		t.Fatalf("subagent prompt missing:\n%s", sub.System)
	}
	var names []string
	for _, sc := range sub.Tools {
		if sc.Name != "run_code" { // run_code's inner calls are bound by the same scope
			names = append(names, sc.Name)
		}
	}
	nameSet := map[string]bool{}
	for _, n := range names {
		nameSet[n] = true
	}
	for _, want := range []string{"list_dir", "read_file"} {
		if !nameSet[want] {
			t.Fatalf("missing scoped tool %s: %v", want, names)
		}
	}
	for _, banned := range []string{"task", "task_create", "edit_file", "write_file", "run_command", "run_tests", "apply_patch"} {
		if nameSet[banned] {
			t.Fatalf("out-of-scope tool exposed: %s (%v)", banned, names)
		}
	}
	// the coordinator advertises the agent (enum) and its description; the broken file was skipped
	c0 := coordinator.reqs[0]
	if !strings.Contains(c0.System, "reviewer: Reviews diffs for bugs") || strings.Contains(c0.System, "broken") {
		t.Fatalf("catalog wrong:\n%s", c0.System)
	}
	var taskSchema string
	for _, sc := range c0.Tools {
		if sc.Name == "task" {
			taskSchema = string(sc.Parameters)
		}
	}
	if !strings.Contains(taskSchema, `"enum":["reviewer"]`) {
		t.Fatalf("task schema must expose the agent enum: %s", taskSchema)
	}
	// run_code advertises only in-scope tools to the subagent
	for _, sc := range sub.Tools {
		if sc.Name == "run_code" && strings.Contains(sc.Description, "tools.run_command") {
			t.Fatal("run_code must not advertise out-of-scope tools")
		}
	}
}

func TestToolScopeIsEnforcedByTheGateNotJustHidden(t *testing.T) {
	ws := t.TempDir()
	st, _ := store.Open(ws)
	id, _ := st.NewRun("scope")
	cfg := runConfig{root: ws, st: st, runID: id, rules: project.Rules{Allow: []string{"read_file"}}}
	ran := false
	fn := hooked(cfg, t.TempDir(), func(context.Context, llm.ToolCall) (string, error) { ran = true; return "ok", nil })
	out, _ := fn(context.Background(), jc("run_command", map[string]any{"command": "ls"}))
	if ran || !strings.Contains(out, "not in --allow-tools") {
		t.Fatalf("a hidden tool proposed anyway must still be refused: ran=%v %q", ran, out)
	}
}

// editModel makes each isolated task write its own file (named in the brief).
type editModel struct {
	coordCalls []llm.ToolCall
	turn       int
	mu         sync.Mutex
	last       []llm.Message
}

func (m *editModel) Complete(_ context.Context, req llm.Request) (llm.Response, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if strings.Contains(req.System, "task session delegated by a coordinator") {
		// brief is the first user message: "write FILE with CONTENT"
		var brief string
		for _, msg := range req.Messages {
			if msg.Role == "user" {
				brief = msg.Content
				break
			}
		}
		done := false
		for _, msg := range req.Messages {
			if msg.Role == "tool" {
				done = true
			}
		}
		if done {
			return llm.Response{Text: "wrote it"}, nil
		}
		f := strings.Fields(brief)
		return llm.Response{ToolCalls: []llm.ToolCall{jc("write_file", map[string]any{"path": f[0], "content": f[1] + "\n"})}}, nil
	}
	m.last = req.Messages
	if m.turn < len(m.coordCalls) {
		c := m.coordCalls[m.turn]
		m.turn++
		return llm.Response{ToolCalls: []llm.ToolCall{c}}, nil
	}
	return llm.Response{Text: "coordinator done"}, nil
}

func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return string(out)
}

func TestIsolatedTasksMergeCleanlyAndConflictsAreReported(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("GIF_HOME", t.TempDir())
	gitRun(t, ws, "init", "-q")
	_ = os.WriteFile(filepath.Join(ws, "README.md"), []byte("hi\n"), 0o644)
	gitRun(t, ws, "add", ".")
	gitRun(t, ws, "commit", "-qm", "init")

	st, _ := store.Open(ws)
	id, _ := st.NewRun("iso")
	mk := func(brief string) llm.ToolCall {
		return jc("task_create", map[string]any{"brief": brief, "isolate": true})
	}
	coordinator := &editModel{coordCalls: []llm.ToolCall{
		mk("a.txt AAA"), mk("b.txt BBB"), mk("a.txt CCC"),
		jc("task_report", map[string]any{"id": "t1", "wait_seconds": 30}),
		jc("task_report", map[string]any{"id": "t2", "wait_seconds": 30}),
		jc("task_report", map[string]any{"id": "t3", "wait_seconds": 30}),
		jc("task_apply", map[string]any{"id": "t2"}),
		jc("task_apply", map[string]any{"id": "t1", "force": true}),
		jc("task_apply", map[string]any{"id": "t3"}),
	}}
	res, err := runAgent(context.Background(), runConfig{
		root: ws, st: st, runID: id, policy: guard.Policy{Root: ws}, maxTurns: 30, noLearn: true, coordAsync: true,
	}, coordinator, "orchestrate")
	if err != nil || res.Status != "done" {
		t.Fatalf("%v %+v", err, res)
	}
	var events []string
	for _, msg := range coordinator.last {
		if msg.Role == "tool" {
			events = append(events, msg.Content)
		}
	}
	a, _ := os.ReadFile(filepath.Join(ws, "a.txt"))
	b, _ := os.ReadFile(filepath.Join(ws, "b.txt"))
	// git may check files out with CRLF on Windows (core.autocrlf)
	a, b = []byte(strings.ReplaceAll(string(a), "\r\n", "\n")), []byte(strings.ReplaceAll(string(b), "\r\n", "\n"))
	if string(a) != "AAA\n" || string(b) != "BBB\n" {
		t.Fatalf("t1 and t2 must merge cleanly: a=%q b=%q\n%s", a, b, strings.Join(events, "\n"))
	}
	all := strings.Join(events, "\n")
	if !strings.Contains(all, "overlap warning") {
		t.Fatalf("overlapping tasks must warn the coordinator:\n%s", all)
	}
	if !strings.Contains(all, "conflict") && !strings.Contains(all, "overlap") {
		t.Fatalf("t3 must report a conflict/overlap instead of clobbering:\n%s", all)
	}
	if a2, _ := os.ReadFile(filepath.Join(ws, "a.txt")); strings.ReplaceAll(string(a2), "\r\n", "\n") != "AAA\n" {
		t.Fatalf("conflicting patch clobbered the workspace: %q", a2)
	}
}

func TestIsolateFallsBackOutsideGit(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("GIF_HOME", t.TempDir())
	st, _ := store.Open(ws)
	id, _ := st.NewRun("iso")
	coordinator := &editModel{coordCalls: []llm.ToolCall{
		jc("task", map[string]any{"brief": "a.txt AAA", "isolate": true}),
	}}
	res, err := runAgent(context.Background(), runConfig{
		root: ws, st: st, runID: id, policy: guard.Policy{Root: ws}, maxTurns: 10, noLearn: true,
	}, coordinator, "orchestrate")
	if err != nil || res.Status != "done" {
		t.Fatalf("%v %+v", err, res)
	}
	if a, _ := os.ReadFile(filepath.Join(ws, "a.txt")); string(a) != "AAA\n" {
		t.Fatalf("fallback must run in the shared workspace: %q", a)
	}
}

// steerModel: a task session that keeps working until the coordinator
// steers it; the coordinator inspects progress, messages one task, then
// reads both reports.
type steerModel struct {
	mu    sync.Mutex
	calls []llm.ToolCall
	turn  int
	last  []llm.Message
}

func (m *steerModel) Complete(_ context.Context, req llm.Request) (llm.Response, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if strings.Contains(req.System, "task session delegated by a coordinator") {
		time.Sleep(20 * time.Millisecond)
		for _, msg := range req.Messages {
			if msg.Role == "user" && strings.Contains(msg.Content, "Message from the coordinator") {
				if strings.Contains(req.Messages[0].Content, "slow") {
					return llm.Response{Text: "steered: " + msg.Content}, nil
				}
			}
		}
		if strings.Contains(req.Messages[0].Content, "fast") {
			return llm.Response{Text: "fast done"}, nil
		}
		return llm.Response{ToolCalls: []llm.ToolCall{jc("read_file", map[string]any{"path": fmt.Sprintf("nope%d.txt", len(req.Messages))})}}, nil
	}
	m.last = req.Messages
	if m.turn < len(m.calls) {
		c := m.calls[m.turn]
		m.turn++
		return llm.Response{ToolCalls: []llm.ToolCall{c}}, nil
	}
	return llm.Response{Text: "coordinator done"}, nil
}

func TestProgressInLedgerAndSelectiveSteering(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("GIF_HOME", t.TempDir())
	st, _ := store.Open(ws)
	id, _ := st.NewRun("steer")
	coordinator := &steerModel{calls: []llm.ToolCall{
		jc("task_create", map[string]any{"brief": "slow worker"}),
		jc("task_create", map[string]any{"brief": "fast worker"}),
		jc("task_report", map[string]any{"id": "t2", "wait_seconds": 30}),
		jc("task_report", map[string]any{"id": "t1", "wait_seconds": 1}), // gives the slow task time to make progress
		jc("task_list", map[string]any{}),
		jc("task_message", map[string]any{"id": "t1", "message": "stop exploring and report now"}),
		jc("task_message", map[string]any{"id": "t2", "message": "too late"}),
		jc("task_report", map[string]any{"id": "t1", "wait_seconds": 30}),
	}}
	var progress []string
	var mu sync.Mutex
	res, err := runAgent(context.Background(), runConfig{
		root: ws, st: st, runID: id, policy: guard.Policy{Root: ws}, maxTurns: 100, noLearn: true, coordAsync: true,
		eventHook: func(kind string, p map[string]any) {
			if kind == "task_progress" {
				mu.Lock()
				progress = append(progress, fmt.Sprint(p["id"]))
				mu.Unlock()
			}
		},
	}, coordinator, "orchestrate")
	if err != nil || res.Status != "done" {
		t.Fatalf("%v %+v", err, res)
	}
	var tool []string
	for _, msg := range coordinator.last {
		if msg.Role == "tool" {
			tool = append(tool, msg.Content)
		}
	}
	all := strings.Join(tool, "\n")
	if !strings.Contains(all, "t1 [running turn") {
		t.Fatalf("ledger must show live progress for the running task:\n%s", all)
	}
	if !strings.Contains(all, "steered: Message from the coordinator") || !strings.Contains(all, "stop exploring") {
		t.Fatalf("steering message must reach the running task:\n%s", all)
	}
	if !strings.Contains(all, "t2 is done") && !strings.Contains(all, "only queued or running") {
		t.Fatalf("steering a finished task must be refused:\n%s", all)
	}
	if !strings.Contains(all, "fast done") {
		t.Fatalf("t2 should have finished untouched:\n%s", all)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(progress) == 0 {
		t.Fatal("no task_progress events reached the UI hook")
	}
}

func ledgerTasks(t *testing.T, ws string) []coord.Task {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(ws, ".gif", "coord", "tasks.json"))
	if err != nil {
		t.Fatal(err)
	}
	var ts []coord.Task
	if err := json.Unmarshal(data, &ts); err == nil {
		return ts
	}
	var st struct {
		Tasks []coord.Task `json:"Tasks"`
	}
	if err := json.Unmarshal(data, &st); err != nil {
		t.Fatal(err)
	}
	return st.Tasks
}

// crashResumeModel simulates a process killed mid-task: the first attempt
// writes a file, then blocks forever on its next turn. A later attempt (new
// coordinator, same workspace) must resume from the saved transcript.
type crashResumeModel struct {
	mu       sync.Mutex
	calls    []llm.ToolCall
	turn     int
	last     []llm.Message
	taskReqs int

	started chan struct{}
	release chan struct{}
	once    sync.Once

	isolate          bool
	killed           bool
	sawHistory       bool
	sawArgs          bool
	sawWorktreeReuse bool
}

func (m *crashResumeModel) seen() (hist, args, reuse bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sawHistory, m.sawArgs, m.sawWorktreeReuse
}

func (m *crashResumeModel) Complete(_ context.Context, req llm.Request) (llm.Response, error) {
	if strings.Contains(req.System, "task session delegated by a coordinator") {
		m.mu.Lock()
		m.taskReqs++
		killed := m.killed
		m.mu.Unlock()
		hasTool := false
		for _, msg := range req.Messages {
			if msg.Role == "tool" {
				hasTool = true
			}
		}
		if !killed {
			if !hasTool {
				return llm.Response{ToolCalls: []llm.ToolCall{jc("write_file", map[string]any{"path": "a.txt", "content": "AAA\n"})}}, nil
			}
			m.mu.Lock()
			m.killed = true
			m.mu.Unlock()
			m.once.Do(func() { close(m.started) })
			<-m.release // the "killed process": this goroutine never comes back
			return llm.Response{Text: "unblocked"}, nil
		}
		hist, args := false, false
		for _, msg := range req.Messages {
			if strings.Contains(msg.Content, "AAA") {
				hist = true
			}
			if strings.Contains(msg.Content, `"a.txt"`) {
				args = true
			}
		}
		m.mu.Lock()
		m.sawHistory, m.sawArgs = hist, args
		if strings.Contains(req.System, "same isolated workspace") {
			m.sawWorktreeReuse = true
		}
		m.mu.Unlock()
		if m.isolate {
			readDone := false
			for _, msg := range req.Messages {
				if msg.Role == "tool" && strings.TrimSpace(msg.Content) == "AAA" {
					readDone = true
				}
			}
			if !readDone {
				return llm.Response{ToolCalls: []llm.ToolCall{jc("read_file", map[string]any{"path": "a.txt"})}}, nil
			}
			return llm.Response{Text: "resumed with edits intact"}, nil
		}
		return llm.Response{Text: "resumed and finished"}, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.last = req.Messages
	if m.turn < len(m.calls) {
		c := m.calls[m.turn]
		m.turn++
		return llm.Response{ToolCalls: []llm.ToolCall{c}}, nil
	}
	return llm.Response{Text: "coordinator done"}, nil
}

func (m *crashResumeModel) resetCoord(calls []llm.ToolCall) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls, m.turn = calls, 0
}

// runPhase1 starts a coordinator that creates one task; the task writes a
// file then blocks mid-work. Returns once the block is reached.
func runPhase1(t *testing.T, ws string, model *crashResumeModel, create map[string]any) string {
	t.Helper()
	model.resetCoord([]llm.ToolCall{jc("task_create", create)})
	st, _ := store.Open(ws)
	id, _ := st.NewRun("coord phase1")
	res, err := runAgent(context.Background(), runConfig{root: ws, st: st, runID: id, policy: guard.Policy{Root: ws}, maxTurns: 10, coordAsync: true, noLearn: true}, model, "orchestrate")
	if err != nil || res.Status != "done" {
		t.Fatalf("phase1 coordinator: %v %+v", err, res)
	}
	select {
	case <-model.started:
	case <-time.After(15 * time.Second):
		t.Fatal("first attempt never reached the blocked turn")
	}
	ts := ledgerTasks(t, ws)
	if len(ts) != 1 || ts[0].RunID == "" {
		t.Fatalf("run id must be linked in the ledger before the agent runs: %+v", ts)
	}
	return ts[0].RunID
}

func runPhase2(t *testing.T, ws string, model *crashResumeModel, calls []llm.ToolCall) string {
	t.Helper()
	model.resetCoord(calls)
	st, _ := store.Open(ws)
	id, _ := st.NewRun("coord phase2")
	res, err := runAgent(context.Background(), runConfig{root: ws, st: st, runID: id, policy: guard.Policy{Root: ws}, maxTurns: 10, coordAsync: true, noLearn: true}, model, "orchestrate")
	if err != nil || res.Status != "done" {
		t.Fatalf("phase2 coordinator: %v %+v", err, res)
	}
	var tool []string
	for _, msg := range model.last {
		if msg.Role == "tool" {
			tool = append(tool, msg.Content)
		}
	}
	return strings.Join(tool, "\n")
}

func TestTaskRetryResumesAfterRestart(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("GIF_HOME", t.TempDir())
	model := &crashResumeModel{started: make(chan struct{}), release: make(chan struct{})}
	runID := runPhase1(t, ws, model, map[string]any{"brief": "write a.txt with AAA", "title": "writer"})

	got := runPhase2(t, ws, model, []llm.ToolCall{
		jc("task_retry", map[string]any{"id": "t1"}),
		jc("task_report", map[string]any{"id": "t1", "wait_seconds": 15}),
	})
	if !strings.Contains(got, "resumed and finished") {
		t.Fatalf("retried task must finish from its prior context:\n%s", got)
	}
	if !strings.Contains(got, "run "+runID) {
		t.Fatalf("report must link the transcript run:\n%s", got)
	}
	if hist, args, _ := model.seen(); !hist || !args {
		t.Fatalf("resumed attempt must see prior history including tool arguments (hist=%v args=%v)", hist, args)
	}
	ts := ledgerTasks(t, ws)
	if len(ts) != 1 || ts[0].Status != coord.Done || ts[0].RunID != runID || ts[0].Attempts != 2 {
		t.Fatalf("ledger after resume: %+v", ts)
	}
}

func TestIsolatedRetryReusesWorktreeAfterRestart(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("GIF_HOME", t.TempDir())
	gitRun(t, ws, "init", "-q")
	_ = os.WriteFile(filepath.Join(ws, "README.md"), []byte("hi\n"), 0o644)
	gitRun(t, ws, "add", ".")
	gitRun(t, ws, "commit", "-qm", "init")

	model := &crashResumeModel{started: make(chan struct{}), release: make(chan struct{}), isolate: true}
	runPhase1(t, ws, model, map[string]any{"brief": "write a.txt with AAA", "isolate": true})

	got := runPhase2(t, ws, model, []llm.ToolCall{
		jc("task_retry", map[string]any{"id": "t1"}),
		jc("task_report", map[string]any{"id": "t1", "wait_seconds": 15}),
		jc("task_apply", map[string]any{"id": "t1"}),
	})
	if !strings.Contains(got, "resumed with edits intact") {
		t.Fatalf("resumed isolated attempt must find its earlier edits:\n%s", got)
	}
	if _, _, reuse := model.seen(); !reuse {
		t.Fatal("resumed isolated attempt must reuse the surviving worktree")
	}
	a, _ := os.ReadFile(filepath.Join(ws, "a.txt"))
	if got := strings.ReplaceAll(string(a), "\r\n", "\n"); got != "AAA\n" {
		t.Fatalf("resumed patch must apply in the workspace: %q\n%s", got, got)
	}
}

// loopModel's task sessions always call a tool and report $0.60/turn of
// usage, so per-task turn/USD budgets trip quickly.
type loopModel struct {
	mu    sync.Mutex
	calls []llm.ToolCall
	turn  int
	last  []llm.Message
}

func (m *loopModel) Complete(_ context.Context, req llm.Request) (llm.Response, error) {
	if strings.Contains(req.System, "task session delegated by a coordinator") {
		return llm.Response{
			ToolCalls: []llm.ToolCall{jc("read_file", map[string]any{"path": "x.txt"})},
			Usage:     llm.Usage{CostUSD: 0.6, Known: true},
		}, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.last = req.Messages
	if m.turn < len(m.calls) {
		c := m.calls[m.turn]
		m.turn++
		return llm.Response{ToolCalls: []llm.ToolCall{c}}, nil
	}
	return llm.Response{Text: "coordinator done"}, nil
}

func TestTaskBudgetsEndPartial(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("GIF_HOME", t.TempDir())
	st, _ := store.Open(ws)
	id, _ := st.NewRun("budgets")
	model := &loopModel{calls: []llm.ToolCall{
		jc("task_create", map[string]any{"brief": "loop by turns", "max_turns": 1}),
		jc("task_create", map[string]any{"brief": "loop by cost", "max_usd": 1.0}),
		jc("task_report", map[string]any{"id": "t1", "wait_seconds": 15}),
		jc("task_report", map[string]any{"id": "t2", "wait_seconds": 15}),
		jc("task_list", map[string]any{}),
	}}
	res, err := runAgent(context.Background(), runConfig{root: ws, st: st, runID: id, policy: guard.Policy{Root: ws}, maxTurns: 20, coordAsync: true, noLearn: true}, model, "orchestrate")
	if err != nil || res.Status != "done" {
		t.Fatalf("%v %+v", err, res)
	}
	var tool []string
	for _, msg := range model.last {
		if msg.Role == "tool" {
			tool = append(tool, msg.Content)
		}
	}
	all := strings.Join(tool, "\n")
	for _, want := range []string{
		`<task-report id="t1"`, `status="partial"`, "turn budget exhausted", "budget 1/1 turns",
		`<task-report id="t2"`, "cost budget exceeded", "spent in total",
	} {
		if !strings.Contains(all, want) {
			t.Fatalf("missing %q in coordinator view:\n%s", want, all)
		}
	}
	ts := ledgerTasks(t, ws)
	if len(ts) != 2 || ts[0].Status != coord.Partial || ts[0].MaxTurns != 1 || ts[0].SpentTurns != 1 ||
		ts[1].Status != coord.Partial || ts[1].MaxUSD != 1.0 {
		t.Fatalf("ledger budgets/status wrong: %+v", ts)
	}
}

func TestLoadResumeKeepsToolArgsAndFlagsDanglingCall(t *testing.T) {
	ws := t.TempDir()
	st, _ := store.Open(ws)
	id, _ := st.NewRun("orig task")
	_ = st.Event(id, "llm", map[string]any{"turn": 1, "text": "working", "tool_calls": []string{"write_file"}})
	_ = st.Event(id, "tool", map[string]any{"turn": 1, "tool": "write_file", "args": `{"path":"a.txt","content":"AAA"}`, "result": "ok"})
	_ = st.Event(id, "llm", map[string]any{"turn": 2, "text": "", "tool_calls": []string{"run_command"}})

	hist, task, err := loadResume(ws, id)
	if err != nil {
		t.Fatal(err)
	}
	if task != "orig task" {
		t.Fatalf("task=%q", task)
	}
	joined := ""
	for _, m := range hist {
		joined += m.Content + "\n"
	}
	if !strings.Contains(joined, `write_file({"path":"a.txt"`) {
		t.Fatalf("tool arguments must survive resume:\n%s", joined)
	}
	last := hist[len(hist)-1]
	if !strings.Contains(last.Content, "interrupted after requesting tool call(s) run_command") ||
		!strings.Contains(last.Content, "Check the current state") {
		t.Fatalf("dangling tool call must be flagged before repeating it: %q", last.Content)
	}
}

// --- issue #47: skill preload, isolated memory, fan_out ---

func writeAgentFile(t *testing.T, ws, name, body string) {
	t.Helper()
	dir := filepath.Join(ws, ".gif", "agents")
	_ = os.MkdirAll(dir, 0o755)
	if err := os.WriteFile(filepath.Join(dir, name+".md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func allMessages(m *struct {
	mu   sync.Mutex
	reqs []llm.Request
}) {
}

func TestSubagentPreloadsSkills(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("GIF_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	if err := learn.CreateSkill(ws, learn.Skill{Name: "fix-go-tests", Description: "Fix failing Go tests", Body: "SKILLBODY: rerun go test -run RECHECK after each fix."}); err != nil {
		t.Fatal(err)
	}
	writeAgentFile(t, ws, "fixer", "---\nname: fixer\ndescription: Fixes failing tests\ntools: read_file, run_command\nskills: fix-go-tests\n---\nYou fix tests.")
	writeAgentFile(t, ws, "broken-skill", "---\nname: broken-skill\ndescription: Needs a missing skill\ntools: read_file\nskills: missing-skill\n---\nYou need a skill.")

	st, _ := store.Open(ws)
	id, _ := st.NewRun("preload")
	coord := &routeModel{coordCalls: []llm.ToolCall{
		jc("task", map[string]any{"brief": "fix it", "agent": "fixer"}),
		jc("task", map[string]any{"brief": "do it", "agent": "broken-skill"}),
	}}
	if _, err := runAgent(context.Background(), runConfig{root: ws, st: st, runID: id, policy: guard.Policy{Root: ws}, maxTurns: 10, noLearn: true}, coord, "orchestrate"); err != nil {
		t.Fatal(err)
	}
	var taskSys, coordSys string
	var all []string
	for _, r := range coord.reqs {
		all = append(all, r.System)
		for _, msg := range r.Messages {
			all = append(all, msg.Content)
		}
		if strings.Contains(r.System, "task session delegated") && strings.Contains(r.System, "## Subagent: fixer") {
			taskSys = r.System
		}
		if !strings.Contains(r.System, "task session delegated") {
			coordSys += r.System
		}
	}
	if !strings.Contains(taskSys, "SKILLBODY: rerun go test -run RECHECK") {
		t.Fatalf("preloaded skill body missing from subagent prompt:\n%s", taskSys)
	}
	if strings.Contains(coordSys, "SKILLBODY") {
		t.Fatal("skill body must be preloaded only into the subagent, not the coordinator")
	}
	if joined := strings.Join(all, "\n"); !strings.Contains(joined, "missing-skill") {
		t.Fatalf("unknown preload skill must fail the task loudly:\n%s", joined)
	}
}

// memModel: coordinator turns delegate via coordCalls; task sessions first
// write a fact to memory, then finish. Memory file per agent is the point.
type memModel struct {
	mu       sync.Mutex
	reqs     []llm.Request
	coordQ   []llm.ToolCall
	subTurns map[string]int
	turn     int
}

func (m *memModel) Complete(_ context.Context, req llm.Request) (llm.Response, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reqs = append(m.reqs, req)
	if strings.Contains(req.System, "task session delegated") {
		agent := "beta"
		if strings.Contains(req.System, "## Subagent: alpha") {
			agent = "alpha"
		}
		if m.subTurns == nil {
			m.subTurns = map[string]int{}
		}
		n := m.subTurns[agent]
		m.subTurns[agent]++
		if n == 0 {
			return llm.Response{ToolCalls: []llm.ToolCall{jc("memory", map[string]any{"action": "add", "scope": "project", "text": agent + "-secret-fact"})}}, nil
		}
		return llm.Response{Text: "done " + agent}, nil
	}
	if m.turn < len(m.coordQ) {
		c := m.coordQ[m.turn]
		m.turn++
		return llm.Response{ToolCalls: []llm.ToolCall{c}}, nil
	}
	return llm.Response{Text: "coordinator done"}, nil
}

func TestSubagentMemoryIsolation(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("GIF_HOME", t.TempDir())
	writeAgentFile(t, ws, "alpha", "---\nname: alpha\ndescription: Agent alpha\ntools: memory, read_file\nmemory: isolated\n---\nYou are alpha.")
	writeAgentFile(t, ws, "beta", "---\nname: beta\ndescription: Agent beta\ntools: memory, read_file\nmemory: isolated\n---\nYou are beta.")

	run := func(calls ...llm.ToolCall) *memModel {
		st, _ := store.Open(ws)
		id, _ := st.NewRun("mem")
		m := &memModel{coordQ: calls}
		// learning must be ON (default) so the memory tool exists; client is
		// not a *llm.Fake so learningOn allows it.
		res, err := runAgent(context.Background(), runConfig{root: ws, st: st, runID: id, policy: guard.Policy{Root: ws}, maxTurns: 10}, m, "orchestrate")
		if err != nil || res.Status != "done" {
			t.Fatalf("%v %+v", err, res)
		}
		return m
	}
	run(
		jc("task", map[string]any{"brief": "remember alpha fact", "agent": "alpha"}),
		jc("task", map[string]any{"brief": "remember beta fact", "agent": "beta"}),
	)

	alphaFile, err := os.ReadFile(filepath.Join(ws, ".gif", "memory", "alpha.md"))
	if err != nil || !strings.Contains(string(alphaFile), "alpha-secret-fact") {
		t.Fatalf("alpha memory file: %q err=%v", alphaFile, err)
	}
	betaFile, err := os.ReadFile(filepath.Join(ws, ".gif", "memory", "beta.md"))
	if err != nil || !strings.Contains(string(betaFile), "beta-secret-fact") {
		t.Fatalf("beta memory file: %q err=%v", betaFile, err)
	}
	if strings.Contains(string(alphaFile), "beta-secret-fact") || strings.Contains(string(betaFile), "alpha-secret-fact") {
		t.Fatalf("agent memories must be isolated:\nalpha=%s\nbeta=%s", alphaFile, betaFile)
	}
	if shared, _ := os.ReadFile(filepath.Join(ws, ".gif", "memory.md")); strings.Contains(string(shared), "secret-fact") {
		t.Fatalf("isolated memory leaked into shared project memory: %s", shared)
	}

	// A fresh alpha session sees its own fact injected, never beta's.
	m2 := run(jc("task", map[string]any{"brief": "recall", "agent": "alpha"}))
	var subSys string
	for _, r := range m2.reqs {
		if strings.Contains(r.System, "task session delegated") && strings.Contains(r.System, "## Subagent: alpha") {
			subSys = r.System
			break
		}
	}
	if !strings.Contains(subSys, "alpha-secret-fact") {
		t.Fatalf("alpha prompt should inject its isolated memory:\n%s", subSys)
	}
	if strings.Contains(subSys, "beta-secret-fact") {
		t.Fatalf("alpha prompt must not contain beta memory:\n%s", subSys)
	}
}

// fanModel sleeps inversely to input position so completion order differs
// from input order; fan_out must still merge in input order.
type fanModel struct {
	mu      sync.Mutex
	reqs    []llm.Request
	coordQ  []llm.ToolCall
	turn    int
	conc    int64
	maxConc int64
}

func (m *fanModel) Complete(_ context.Context, req llm.Request) (llm.Response, error) {
	m.mu.Lock()
	m.reqs = append(m.reqs, req)
	m.mu.Unlock()
	if strings.Contains(req.System, "task session delegated") {
		brief := ""
		if len(req.Messages) > 0 {
			brief = req.Messages[0].Content
		}
		words := []string{"one", "two", "three", "four", "five"}
		input := ""
		for i, w := range words {
			if strings.Contains(brief, "input-"+w) {
				input = w
				_ = i
				break
			}
		}
		c := atomic.AddInt64(&m.conc, 1)
		for {
			old := atomic.LoadInt64(&m.maxConc)
			if c <= old || atomic.CompareAndSwapInt64(&m.maxConc, old, c) {
				break
			}
		}
		idx := 0
		for i, w := range words {
			if w == input {
				idx = i
			}
		}
		time.Sleep(time.Duration(250-idx*40) * time.Millisecond) // first input finishes LAST
		atomic.AddInt64(&m.conc, -1)
		return llm.Response{Text: "output-" + input}, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.turn < len(m.coordQ) {
		call := m.coordQ[m.turn]
		m.turn++
		return llm.Response{ToolCalls: []llm.ToolCall{call}}, nil
	}
	return llm.Response{Text: "coordinator done"}, nil
}

func TestFanOutMergesInInputOrderBounded(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("GIF_HOME", t.TempDir())
	writeAgentFile(t, ws, "worker", "---\nname: worker\ndescription: Worker\ndesign: x\ntools: read_file\nmodel: fan-model\n---\nYou are a worker.")
	st, _ := store.Open(ws)
	id, _ := st.NewRun("fan")
	fm := &fanModel{coordQ: []llm.ToolCall{jc("fan_out", map[string]any{
		"brief_template": "Report on input-{}",
		"inputs":         []string{"one", "two", "three", "four", "five"},
		"agent":          "worker",
		"title":          "fan",
	})}}
	res, err := runAgent(context.Background(), runConfig{
		root: ws, st: st, runID: id, policy: guard.Policy{Root: ws}, maxTurns: 10, noLearn: true,
		clientFor: func(string) (llm.Client, error) { return fm, nil },
	}, fm, "orchestrate")
	if err != nil || res.Status != "done" {
		t.Fatalf("%v %+v", err, res)
	}
	var joined string
	for _, r := range fm.reqs {
		if strings.Contains(r.System, "task session delegated") {
			continue
		}
		for _, msg := range r.Messages {
			joined += msg.Content + "\n"
		}
	}
	prev := -1
	for _, w := range []string{"output-one", "output-two", "output-three", "output-four", "output-five"} {
		i := strings.Index(joined, w)
		if i < 0 {
			t.Fatalf("merged report missing %s:\n%s", w, joined)
		}
		if i < prev {
			t.Fatalf("merged report out of input order at %s:\n%s", w, joined)
		}
		prev = i
	}
	if got := atomic.LoadInt64(&fm.maxConc); got > 3 {
		t.Fatalf("fan_out concurrency %d exceeds the queue bound of 3", got)
	} else if got < 2 {
		t.Fatalf("fan_out should run in parallel (max concurrency %d)", got)
	}
	// brief_template {} substitution reached every subagent
	var briefs string
	for _, r := range fm.reqs {
		if strings.Contains(r.System, "task session delegated") && len(r.Messages) > 0 {
			briefs += r.Messages[0].Content + "\n"
		}
	}
	for _, w := range []string{"input-one", "input-five"} {
		if !strings.Contains(briefs, w) {
			t.Fatalf("template substitution missing %s:\n%s", w, briefs)
		}
	}
}

// fanFailModel: input-one finishes fast; every other subagent blocks until
// its task context is cancelled (issue #69 test rig).
type fanFailModel struct {
	mu     sync.Mutex
	reqs   []llm.Request
	coordQ []llm.ToolCall
	turn   int
}

func (m *fanFailModel) Complete(ctx context.Context, req llm.Request) (llm.Response, error) {
	m.mu.Lock()
	m.reqs = append(m.reqs, req)
	m.mu.Unlock()
	if strings.Contains(req.System, "task session delegated") {
		brief := ""
		if len(req.Messages) > 0 {
			brief = req.Messages[0].Content
		}
		if strings.Contains(brief, "input-one") {
			return llm.Response{Text: "output-one"}, nil
		}
		select {
		case <-ctx.Done():
			return llm.Response{}, ctx.Err()
		case <-time.After(30 * time.Second):
			return llm.Response{Text: "output-late"}, nil
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.turn < len(m.coordQ) {
		call := m.coordQ[m.turn]
		m.turn++
		return llm.Response{ToolCalls: []llm.ToolCall{call}}, nil
	}
	return llm.Response{Text: "coordinator done"}, nil
}

func TestFanOutWaitTimeoutCancelsSiblingsAndKeepsFinished(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("GIF_HOME", t.TempDir())
	st, _ := store.Open(ws)
	id, _ := st.NewRun("fan-fail")
	fm := &fanFailModel{coordQ: []llm.ToolCall{jc("fan_out", map[string]any{
		"brief_template": "Report on input-{}",
		"inputs":         []string{"one", "two", "three"},
		"title":          "fan",
		"wait_seconds":   5, // generous under full-suite load; siblings block on ctx regardless
	})}}
	res, err := runAgent(context.Background(), runConfig{
		root: ws, st: st, runID: id, policy: guard.Policy{Root: ws}, maxTurns: 10, noLearn: true,
	}, fm, "orchestrate")
	if err != nil || res.Status != "done" {
		t.Fatalf("%v %+v", err, res)
	}
	var joined string
	for _, r := range fm.reqs {
		if strings.Contains(r.System, "task session delegated") {
			continue
		}
		for _, msg := range r.Messages {
			joined += msg.Content + "\n"
		}
	}
	if !strings.Contains(joined, "output-one") {
		t.Fatalf("finished sibling report must survive a fan_out wait failure:\n%s", joined)
	}
	if !strings.Contains(joined, "fan_out note") {
		t.Fatalf("merged report must carry a fan_out failure note:\n%s", joined)
	}
	if strings.Contains(joined, "output-late") {
		t.Fatalf("cancelled siblings must not produce late output:\n%s", joined)
	}
	// Cancelled sibling goroutines may still be writing their final
	// events; let them settle so TempDir cleanup does not race them.
	time.Sleep(2 * time.Second)
}
