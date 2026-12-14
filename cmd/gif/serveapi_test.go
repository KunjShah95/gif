package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KunjShah95/gif/internal/agent"
	"github.com/KunjShah95/gif/internal/llm"
	"github.com/KunjShah95/gif/internal/project"
	"github.com/KunjShah95/gif/internal/store"
)

const testToken = "test-token-0123456789abcdef"

// fakeRunner emits a couple of transcript events, then waits for release (or
// cancellation) so tests can observe the "running" state.
type fakeRunner struct {
	st      *store.Store
	release chan struct{}
	seen    chan apiRunRequest
}

func (f *fakeRunner) run(ctx context.Context, runID string, req apiRunRequest) (agent.Result, error) {
	if f.seen != nil {
		f.seen <- req
	}
	_ = f.st.Event(runID, "llm", map[string]any{"turn": 1, "text": "working"})
	if req.Task == "slow" { // only cancellation ends this run
		<-ctx.Done()
		return agent.Result{Status: agent.StatusPartial, Turns: 1, Note: "cancelled"}, nil
	}
	select {
	case <-f.release:
	case <-ctx.Done():
		return agent.Result{Status: agent.StatusPartial, Turns: 1, Note: "cancelled"}, nil
	}
	_ = f.st.Event(runID, "finished", map[string]any{"status": "done", "turns": 2})
	return agent.Result{Status: agent.StatusDone, Turns: 2, Final: "all fixed"}, nil
}

func newTestAPI(t *testing.T, maxConc int) (*apiServer, *fakeRunner, *httptest.Server) {
	t.Helper()
	t.Setenv("GIF_CONFIG_DIR", t.TempDir())
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fr := &fakeRunner{st: st, release: make(chan struct{}), seen: make(chan apiRunRequest, 4)}
	api := newAPIServer(t.TempDir(), st, testToken, nil, maxConc, fr.run)
	// Register the allowed Host before the server starts serving, so the
	// handler goroutines never race with a write to the map.
	// Cleanups run last-in-first-out: close the server, then cancel and drain
	// live runs, and only then let t.TempDir be removed.
	t.Cleanup(api.Shutdown)
	srv := httptest.NewUnstartedServer(api.Handler())
	api.hosts[strings.ToLower(srv.Listener.Addr().String())] = true
	srv.Start()
	t.Cleanup(srv.Close)
	return api, fr, srv
}

func call(t *testing.T, srv *httptest.Server, method, path, body string, hdr map[string]string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+testToken)
	for k, v := range hdr {
		if v == "" {
			req.Header.Del(k)
		} else {
			req.Header.Set(k, v)
		}
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestAPIAuthHostOriginGuards(t *testing.T) {
	_, _, srv := newTestAPI(t, 1)
	if c, _ := call(t, srv, "GET", "/api/health", "", nil); c != 200 {
		t.Fatalf("valid request: %d", c)
	}
	cases := map[string]struct {
		hdr  map[string]string
		want int
	}{
		"no token":           {map[string]string{"Authorization": ""}, 401},
		"wrong token":        {map[string]string{"Authorization": "Bearer nope-nope-nope-nope"}, 401},
		"token without type": {map[string]string{"Authorization": testToken}, 401},
		"evil Host header":   {map[string]string{"Host": "evil.example"}, 403}, // DNS rebinding
		"browser Origin":     {map[string]string{"Origin": "http://evil.example"}, 403},
	}
	for name, c := range cases {
		req, _ := http.NewRequest("GET", srv.URL+"/api/health", nil)
		req.Header.Set("Authorization", "Bearer "+testToken)
		for k, v := range c.hdr {
			if k == "Host" {
				req.Host = v
			} else if v == "" {
				req.Header.Del(k)
			} else {
				req.Header.Set(k, v)
			}
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != c.want {
			t.Errorf("%s: got %d want %d", name, resp.StatusCode, c.want)
		}
	}
}

func TestAPICreateRunValidation(t *testing.T) {
	_, _, srv := newTestAPI(t, 1)
	bad := map[string]struct {
		body string
		want int
	}{
		"empty task":        {`{"task":"  "}`, 400},
		"unknown field":     {`{"task":"x","workspace":"C:\\Windows"}`, 400}, // callers cannot pick a path
		"base_url smuggled": {`{"task":"x","base_url":"https://evil.example"}`, 400},
		"not json":          {`{`, 400},
		"checker disabled":  {`{"task":"x","checker":"calc.exe"}`, 403},
		"turns too high":    {`{"task":"x","max_turns":1000}`, 400},
		"negative budget":   {`{"task":"x","max_usd":-1}`, 400},
		"unknown provider":  {`{"task":"x","provider":"nope-nope"}`, 400},
		"unknown mode":      {`{"task":"x","mode":"yolo"}`, 400},
	}
	for name, c := range bad {
		if code, body := call(t, srv, "POST", "/api/runs", c.body, nil); code != c.want {
			t.Errorf("%s: got %d want %d (%s)", name, code, c.want, body)
		}
	}
	huge := `{"task":"` + strings.Repeat("a", 2<<20) + `"}`
	if code, _ := call(t, srv, "POST", "/api/runs", huge, nil); code != 400 && code != 413 {
		t.Errorf("oversized body must be rejected, got %d", code)
	}
}

func TestAPIRunModeReachesRunner(t *testing.T) {
	_, fr, srv := newTestAPI(t, 1)
	code, body := call(t, srv, "POST", "/api/runs", `{"task":"review","mode":"readonly"}`, nil)
	if code != 202 {
		t.Fatalf("create: %d %s", code, body)
	}
	if got := <-fr.seen; got.Mode != "readonly" {
		t.Fatalf("runner got mode %q, want readonly (%+v)", got.Mode, got)
	}
}

func TestAPIRunLifecycleSSEAndCancel(t *testing.T) {
	_, fr, srv := newTestAPI(t, 2)
	code, body := call(t, srv, "POST", "/api/runs", `{"task":"fix it","provider":"ollama","model":"m"}`, nil)
	if code != 202 {
		t.Fatalf("create: %d %s", code, body)
	}
	var started struct{ ID, Status string }
	_ = json.Unmarshal([]byte(body), &started)
	if started.ID == "" || started.Status != "running" {
		t.Fatalf("started=%+v", started)
	}
	if got := <-fr.seen; got.Provider != "ollama" || got.Model != "m" || got.Task != "fix it" {
		t.Fatalf("runner got %+v", got)
	}
	if _, b := call(t, srv, "GET", "/api/runs/"+started.ID, "", nil); !strings.Contains(b, `"status":"running"`) {
		t.Fatalf("expected running: %s", b)
	}

	// SSE: read until the run finishes, releasing it mid-stream
	req, _ := http.NewRequest("GET", srv.URL+"/api/runs/"+started.ID+"/events", nil)
	req.Header.Set("Authorization", "Bearer "+testToken)
	req.Header.Set("Accept", "text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content-type=%q", ct)
	}
	go func() { time.Sleep(300 * time.Millisecond); close(fr.release) }()
	var kinds []string
	sc := bufio.NewScanner(resp.Body)
	deadline := time.After(10 * time.Second)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for sc.Scan() {
			if k, ok := strings.CutPrefix(sc.Text(), "event: "); ok {
				kinds = append(kinds, k)
			}
		}
	}()
	select {
	case <-done:
	case <-deadline:
		t.Fatal("SSE stream did not end")
	}
	joined := strings.Join(kinds, ",")
	if !strings.Contains(joined, "llm") || !strings.Contains(joined, "finished") || !strings.HasSuffix(joined, "end") {
		t.Fatalf("event kinds=%s", joined)
	}
	// finished run reports its result; JSON events honour ?after=
	time.Sleep(100 * time.Millisecond)
	_, b := call(t, srv, "GET", "/api/runs/"+started.ID, "", nil)
	if !strings.Contains(b, "all fixed") || strings.Contains(b, `"status":"running"`) || !strings.Contains(b, `"turns":2`) {
		t.Fatalf("finished run: %s", b)
	}
	_, all := call(t, srv, "GET", "/api/runs/"+started.ID+"/events", "", nil)
	_, tail := call(t, srv, "GET", "/api/runs/"+started.ID+"/events?after=1", "", nil)
	var a1, a2 []map[string]any
	_ = json.Unmarshal([]byte(all), &a1)
	_ = json.Unmarshal([]byte(tail), &a2)
	if len(a1) < 2 || len(a2) != len(a1)-1 {
		t.Fatalf("after= not honoured: %d vs %d", len(a1), len(a2))
	}

	// cancel a second run
	_, b = call(t, srv, "POST", "/api/runs", `{"task":"slow"}`, nil)
	var second struct{ ID string }
	_ = json.Unmarshal([]byte(b), &second)
	<-fr.seen
	if c, _ := call(t, srv, "POST", "/api/runs/"+second.ID+"/cancel", "", nil); c != 202 {
		t.Fatalf("cancel: %d", c)
	}
	if c, _ := call(t, srv, "POST", "/api/runs/"+second.ID+"/cancel", "", nil); c != 404 && c != 202 {
		t.Fatalf("second cancel: %d", c)
	}
}

func TestAPIConcurrencyLimitAndRunIDValidation(t *testing.T) {
	_, fr, srv := newTestAPI(t, 1)
	if c, _ := call(t, srv, "POST", "/api/runs", `{"task":"a"}`, nil); c != 202 {
		t.Fatalf("first: %d", c)
	}
	<-fr.seen
	if c, b := call(t, srv, "POST", "/api/runs", `{"task":"b"}`, nil); c != 429 {
		t.Fatalf("second run must be refused while at the cap: %d %s", c, b)
	}
	close(fr.release)
	for _, id := range []string{"..", "../../etc/passwd", "x y", "a%2Fb"} {
		if c, _ := call(t, srv, "GET", "/api/runs/"+id+"/events", "", nil); c == 200 {
			t.Errorf("run id %q must not be accepted", id)
		}
	}
	if c, _ := call(t, srv, "GET", "/api/runs/20250101-000000-deadbeef", "", nil); c != 404 {
		t.Errorf("unknown valid id: %d", c)
	}
}

func TestAPIProvidersNeverLeakKeys(t *testing.T) {
	_, _, srv := newTestAPI(t, 1)
	t.Setenv("OPENAI_API_KEY", "sk-super-secret-value-123")
	t.Setenv("GIF_LLM_API_KEY", "")
	code, body := call(t, srv, "GET", "/api/providers", "", nil)
	if code != 200 || strings.Contains(body, "sk-super-secret-value-123") {
		t.Fatalf("code=%d leaked=%v", code, strings.Contains(body, "sk-super"))
	}
	if !strings.Contains(body, "env OPENAI_API_KEY") {
		t.Fatalf("key source missing: %s", body)
	}
}

func TestOpenAPISpecDescribesEveryRoute(t *testing.T) {
	_, _, srv := newTestAPI(t, 1)
	code, body := call(t, srv, "GET", "/openapi.json", "", nil)
	if code != 200 {
		t.Fatal(code)
	}
	var spec struct {
		OpenAPI string                           `json:"openapi"`
		Paths   map[string]map[string]any        `json:"paths"`
		Comp    struct{ Schemas map[string]any } `json:"components"`
	}
	if err := json.Unmarshal([]byte(body), &spec); err != nil || !strings.HasPrefix(spec.OpenAPI, "3.1") {
		t.Fatalf("not an OpenAPI 3.1 doc: %v %q", err, spec.OpenAPI)
	}
	want := map[string][]string{
		"/api/health": {"get"}, "/api/providers": {"get"}, "/api/models": {"get"},
		"/api/runs": {"get", "post"}, "/api/runs/{id}": {"get"},
		"/api/runs/{id}/events": {"get"}, "/api/runs/{id}/cancel": {"post"},
	}
	for path, methods := range want {
		for _, m := range methods {
			if spec.Paths[path][m] == nil {
				t.Errorf("spec is missing %s %s", strings.ToUpper(m), path)
			}
		}
	}
	for _, s := range []string{"RunRequest", "RunInfo", "Event", "Error"} {
		if spec.Comp.Schemas[s] == nil {
			t.Errorf("schema %s missing", s)
		}
	}
}

func apiWriteFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAPIListRunsLimitAndStatusFilter(t *testing.T) {
	api, _, srv := newTestAPI(t, 2)
	ids := make([]string, 0, 3)
	for i, st := range []string{"done", "partial", "done"} {
		id, err := api.st.NewRun("task")
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
		_ = api.st.Event(id, "finished", map[string]any{"status": st, "turns": i})
	}
	_, b := call(t, srv, "GET", "/api/runs?limit=2", "", nil)
	var limited []map[string]any
	_ = json.Unmarshal([]byte(b), &limited)
	if len(limited) != 2 {
		t.Fatalf("limit=2 returned %d runs: %s", len(limited), b)
	}
	_, b = call(t, srv, "GET", "/api/runs?status=done", "", nil)
	var done []map[string]any
	_ = json.Unmarshal([]byte(b), &done)
	if len(done) != 2 {
		t.Fatalf("status=done returned %d runs: %s", len(done), b)
	}
	if c, _ := call(t, srv, "GET", "/api/runs?limit=-1", "", nil); c != 400 {
		t.Fatalf("invalid limit must be 400, got %d", c)
	}
	_, b = call(t, srv, "GET", "/api/runs?status=done&limit=1", "", nil)
	var one []map[string]any
	_ = json.Unmarshal([]byte(b), &one)
	if len(one) != 1 {
		t.Fatalf("status+limit must compose, got %d", len(one))
	}
}

func TestAPIGetRunIncludesDelegatedPatch(t *testing.T) {
	api, _, srv := newTestAPI(t, 1)
	id, _ := api.st.NewRun("isolated task")
	dir := api.st.RunDir(id)
	patch := "diff --git a/new.txt b/new.txt\n+hello\n"
	if err := os.WriteFile(filepath.Join(dir, "delegated.patch"), []byte(patch), 0o644); err != nil {
		t.Fatal(err)
	}
	_, b := call(t, srv, "GET", "/api/runs/"+id, "", nil)
	if !strings.Contains(b, "delegated.patch") || !strings.Contains(b, "new.txt") {
		t.Fatalf("get-run must surface the patch artifact: %s", b)
	}
}

// Issue #73: a persisted allow rule fast-paths a destructive-pattern
// command in an API run (no tty approval exists in serve-api).
func TestAPIRunnerPersistedAllowRuleFastPathsDestructive(t *testing.T) {
	ws := t.TempDir()
	home := t.TempDir()
	apiWriteFile(t, filepath.Join(home, ".gif", "settings.json"), `{"permissions":{"allow":["run_command(rm *)"]}}`)
	perms := project.LoadPermissions(ws, home, false)
	st, _ := store.Open(ws)
	runID, _ := st.NewRun("cleanup")
	fake := &llm.Fake{Script: []llm.Response{
		{ToolCalls: []llm.ToolCall{jc("run_command", map[string]any{"command": "rm -rf definitely-not-present-xyz"})}},
		{Text: "done"},
	}}
	runner := buildAPIRunner(apiRunnerConfig{
		root: ws, st: st, maxTurns: 5, isolate: false, perms: perms,
		clientFactory: func(string, string) (llm.Client, error) { return fake, nil },
	})
	res, err := runner(context.Background(), runID, apiRunRequest{Task: "cleanup"})
	if err != nil || res.Status != agent.StatusDone {
		t.Fatalf("runner: %v %+v", err, res)
	}
	evs, _ := st.ReadEvents(runID)
	var toolResult string
	for _, ev := range evs {
		if ev.Kind == "tool" {
			toolResult, _ = ev.Payload["result"].(string)
		}
	}
	if strings.Contains(toolResult, "policy denied") || strings.Contains(toolResult, "needs approval") {
		t.Fatalf("persisted allow rule must fast-path the destructive-pattern command, got: %s", toolResult)
	}
}

// Issue #73: a sandboxed API run must not write outside the workspace.
func TestAPIRunnerSandboxBlocksOutsideWrite(t *testing.T) {
	ws := t.TempDir()
	st, _ := store.Open(ws)
	runID, _ := st.NewRun("escape")
	fake := &llm.Fake{Script: []llm.Response{
		{ToolCalls: []llm.ToolCall{jc("run_command", map[string]any{"command": "echo pwned > ../outside-api.txt"})}},
		{Text: "done"},
	}}
	runner := buildAPIRunner(apiRunnerConfig{
		root: ws, st: st, maxTurns: 5, isolate: false, sandbox: true,
		clientFactory: func(string, string) (llm.Client, error) { return fake, nil },
	})
	_, _ = runner(context.Background(), runID, apiRunRequest{Task: "escape"})
	outside := filepath.Join(filepath.Dir(ws), "outside-api.txt")
	if _, err := os.Stat(outside); !os.IsNotExist(err) {
		t.Fatalf("sandboxed API run wrote outside the workspace (err=%v)", err)
	}
}

// Issue #73: an isolated API run returns its edits as delegated.patch
// instead of deleting the worktree and throwing them away.
func TestAPIRunnerIsolatedRunReturnsPatch(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	ws := t.TempDir()
	gitRun := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", ws}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	gitRun("init")
	gitRun("config", "user.email", "test@example.com")
	gitRun("config", "user.name", "Test")
	apiWriteFile(t, filepath.Join(ws, "seed.txt"), "seed\n")
	gitRun("add", ".")
	gitRun("commit", "-m", "seed")

	st, _ := store.Open(ws)
	runID, _ := st.NewRun("add file")
	fake := &llm.Fake{Script: []llm.Response{
		{ToolCalls: []llm.ToolCall{jc("write_file", map[string]any{"path": "new-api-file.txt", "content": "from api\n"})}},
		{Text: "done"},
	}}
	runner := buildAPIRunner(apiRunnerConfig{
		root: ws, st: st, maxTurns: 5, isolate: true,
		clientFactory: func(string, string) (llm.Client, error) { return fake, nil },
	})
	res, err := runner(context.Background(), runID, apiRunRequest{Task: "add file"})
	if err != nil || res.Status != agent.StatusDone {
		t.Fatalf("runner: %v %+v", err, res)
	}
	patch, err := os.ReadFile(filepath.Join(st.RunDir(runID), "delegated.patch"))
	if err != nil {
		t.Fatalf("isolated run must save delegated.patch: %v", err)
	}
	if !strings.Contains(string(patch), "new-api-file.txt") {
		t.Fatalf("patch must contain the edit:\n%s", patch)
	}
	if _, err := os.Stat(filepath.Join(ws, "new-api-file.txt")); !os.IsNotExist(err) {
		t.Fatalf("isolated edit must not land in the shared workspace (err=%v)", err)
	}
}
