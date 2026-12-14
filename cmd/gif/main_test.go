package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/KunjShah95/gif/internal/config"
	"github.com/KunjShah95/gif/internal/guard"
	"github.com/KunjShah95/gif/internal/llm"
	"github.com/KunjShah95/gif/internal/project"
	"github.com/KunjShah95/gif/internal/store"
)

func TestLoadResumeRejectsPathTraversal(t *testing.T) {
	for _, id := range []string{"../..", `..\..\x`, "a/b"} {
		if _, _, err := loadResume(t.TempDir(), id); err == nil {
			t.Errorf("loadResume(%q) accepted a path-traversal id", id)
		}
	}
}

func TestMCPHTTPListenDefaultsToLoopback(t *testing.T) {
	t.Setenv("GIF_MCP_HTTP_TOKEN", "")
	addr, token, err := mcpHTTPListen(":8765")
	if err != nil {
		t.Fatal(err)
	}
	if addr != "127.0.0.1:8765" || token != "" {
		t.Fatalf("addr=%q token=%q", addr, token)
	}
	if _, _, err := mcpHTTPListen("0.0.0.0:8765"); err == nil {
		t.Fatal("public bind without a token should be refused")
	}
	t.Setenv("GIF_MCP_HTTP_TOKEN", "s3cret")
	if _, token, err := mcpHTTPListen("0.0.0.0:8765"); err != nil || token != "s3cret" {
		t.Fatalf("public bind with token: token=%q err=%v", token, err)
	}
}

// Permanent end-to-end harness test: scripted fake LLM fixes the buggy
// demo repo through policy-gated tools, checker (go test ./...) verifies.
func TestEvalDemoFixadd(t *testing.T) {
	ok, turns, status, err := evalOne("demo-fixadd", "../../evals/tasks/demo-fixadd", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatalf("demo-fixadd failed: status=%s turns=%d", status, turns)
	}
}

// A policy Ask decision must go through the interactive approver when one is
// wired (TUI), and a denial must never execute the tool.
func TestGatedUsesApprovalCallback(t *testing.T) {
	root := t.TempDir()
	st, err := store.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	runID, err := st.NewRun("approval test")
	if err != nil {
		t.Fatal(err)
	}
	pol := guard.Policy{Root: root}
	call := llm.ToolCall{Name: "run_command", Args: json.RawMessage(`{"command":"curl https://example.com"}`)}

	var asked bool
	executed := false
	exec := func(context.Context, llm.ToolCall) (string, error) {
		executed = true
		return "executed", nil
	}

	// Approve: callback is asked and the tool runs.
	fn := gated(runID, st, pol, root, false, func(tool, reason, args string) bool {
		asked = true
		if tool != "run_command" || reason == "" {
			t.Errorf("approver got tool=%q reason=%q", tool, reason)
		}
		return true
	}, nil, exec)
	out, err := fn(context.Background(), call)
	if err != nil || !asked || !executed || out != "executed" {
		t.Fatalf("approve path: out=%q err=%v asked=%v executed=%v", out, err, asked, executed)
	}

	// Deny: callback is asked, the tool must not run.
	asked, executed = false, false
	fn = gated(runID, st, pol, root, false, func(string, string, string) bool {
		asked = true
		return false
	}, nil, exec)
	out, err = fn(context.Background(), call)
	if err != nil || !asked || executed {
		t.Fatalf("deny path: out=%q err=%v asked=%v executed=%v", out, err, asked, executed)
	}
	if !strings.Contains(out, "denied") {
		t.Fatalf("denial should be reported to the model, got %q", out)
	}
}

func TestContainsID(t *testing.T) {
	if !containsID("a, b ,c", "b") || containsID("a,b", "c") || containsID("", "a") {
		t.Fatal("containsID mismatch")
	}
}

func TestDoctorProfileReportTrustModel(t *testing.T) {
	p := config.Config{Provider: "ollama", Model: "m", MaxTurns: 5, Checker: "make test", MCPServers: []config.MCPServer{{Name: "x", Command: "y"}}, Approve: true}
	applied, ignored := profileReport(p, false)
	if strings.Join(applied, ",") != "provider,model,max_turns" {
		t.Fatalf("harmless fields must apply without trust: %v", applied)
	}
	if len(ignored) != 3 || !strings.Contains(strings.Join(ignored, "|"), "checker — untrusted") || !strings.Contains(strings.Join(ignored, "|"), "mcp_servers") {
		t.Fatalf("%v", ignored)
	}
	applied, ignored = profileReport(p, true)
	if len(ignored) != 0 || len(applied) != 6 {
		t.Fatalf("trusted: %v %v", applied, ignored)
	}
}

func TestGateHonoursPersistedRules(t *testing.T) {
	root := t.TempDir()
	st, _ := store.Open(root)
	runID, _ := st.NewRun("perm")
	ps := &project.PermSet{}
	_ = ps.Add("allow", "run_command(curl https://api.example.com*)")
	_ = ps.Add("deny", "run_command(make deploy*)")
	pol := guard.Policy{Root: root, Rules: ps.Decide}
	asked := 0
	exec := func(context.Context, llm.ToolCall) (string, error) { return "ran", nil }
	fn := gated(runID, st, pol, root, false, func(string, string, string) bool { asked++; return false }, nil, exec)
	call := func(c string) string {
		b, _ := json.Marshal(map[string]string{"command": c})
		out, _ := fn(context.Background(), llm.ToolCall{Name: "run_command", Args: b})
		return out
	}
	if call("make deploy prod") == "ran" {
		t.Fatal("deny rule must block")
	}
	if got := call("curl https://api.example.com/v1"); got != "ran" || asked != 0 {
		t.Fatalf("an allow rule must pre-approve an Ask without prompting: %q asked=%d", got, asked)
	}
}

func TestPermissionsExplainCommand(t *testing.T) {
	root := t.TempDir()
	ps := &project.PermSet{}
	if err := ps.Add("allow", "run_command(go test*)"); err != nil {
		t.Fatal(err)
	}
	h := permissionsHandler(ps, root)
	out, err := h("explain run_command go test ./...")
	if err != nil || !strings.Contains(out, "allow") || !strings.Contains(out, "run_command(go test*)") {
		t.Fatalf("explain: %q err=%v", out, err)
	}
	out, err = h("explain write_file docs/a.md")
	if err != nil || !strings.Contains(out, "no matching rule") {
		t.Fatalf("explain no-match: %q err=%v", out, err)
	}
	if _, err := h("explain run_command"); err == nil {
		t.Fatal("explain without args must error")
	}
}

func TestSandboxRefusesHTTPMCP(t *testing.T) {
	root := t.TempDir()
	st, _ := store.Open(root)
	runID, _ := st.NewRun("sbx-http")
	cfg := runConfig{root: root, st: st, runID: runID, policy: guard.Policy{Root: root}, maxTurns: 3, sandbox: true,
		mcpServers: []config.MCPServer{{Name: "remote", URL: "http://127.0.0.1:9/mcp"}}}
	_, err := runAgent(context.Background(), cfg, &llm.Fake{}, "task")
	if err == nil || !strings.Contains(err.Error(), "-sandbox") || !strings.Contains(err.Error(), "HTTP MCP") {
		t.Fatalf("sandbox + HTTP MCP must be refused: %v", err)
	}
	cfg2 := runConfig{root: root, st: st, runID: runID, policy: guard.Policy{Root: root}, maxTurns: 3, sandbox: true, useMCP: true, mcpHTTP: "http://127.0.0.1:9/mcp"}
	_, err = runAgent(context.Background(), cfg2, &llm.Fake{}, "task")
	if err == nil || !strings.Contains(err.Error(), "-mcp-http") {
		t.Fatalf("sandbox + -mcp-http must be refused: %v", err)
	}
}
