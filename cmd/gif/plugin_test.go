package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/KunjShah95/gif/internal/config"
	"github.com/KunjShah95/gif/internal/guard"
	"github.com/KunjShah95/gif/internal/llm"
	"github.com/KunjShah95/gif/internal/mcp"
	"github.com/KunjShah95/gif/internal/plugins"
	"github.com/KunjShah95/gif/internal/store"
	"github.com/KunjShah95/gif/internal/tools"
)

// An MCP server declared in gif.yaml is connected, its tools merged under a
// collision-safe name, routed, policy-allowed and checkpointed before writes.
func TestPluginMCPServerFromConfig(t *testing.T) {
	ws := t.TempDir()
	mcpSrv := &mcp.Server{
		Reg:    tools.NewRegistry(ws),
		Policy: guard.Policy{Root: ws},
	}
	hs := httptest.NewServer(mcp.NewHTTPHandler(mcpSrv))
	defer hs.Close()

	st, err := store.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	runID, err := st.NewRun("plugin test")
	if err != nil {
		t.Fatal(err)
	}
	client := &llm.Fake{Script: []llm.Response{
		{
			Text: "writing via the plugin",
			ToolCalls: []llm.ToolCall{{
				Name: "plug__write_file",
				Args: json.RawMessage(`{"path":"plugin.txt","content":"via plugin"}`),
			}},
		},
		{Text: "done"},
	}}
	approved := 0
	cfg := runConfig{
		root: ws, st: st, runID: runID,
		policy:     guard.Policy{Root: ws},
		maxTurns:   5,
		approveFn:  func(tool, reason, args string) bool { approved++; return true },
		mcpServers: []config.MCPServer{{Name: "plug", URL: hs.URL}},
	}
	res, err := runAgent(context.Background(), cfg, client, "use the plugin")
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "done" {
		t.Fatalf("status = %s note = %s", res.Status, res.Note)
	}
	data, err := os.ReadFile(filepath.Join(ws, "plugin.txt"))
	if err != nil {
		events, _ := st.ReadEvents(runID)
		for _, ev := range events {
			t.Logf("%s %v", ev.Kind, ev.Payload)
		}
		entries, _ := os.ReadDir(ws)
		for _, e := range entries {
			t.Logf("ws entry: %s", e.Name())
		}
		t.Fatalf("plugin tool did not write the file: %v", err)
	}
	if string(data) != "via plugin" {
		t.Fatalf("file = %q", data)
	}
	// A mutating plugin tool must go through the approval path.
	if approved == 0 {
		t.Fatal("mutating plugin tool ran without asking for approval")
	}
	// A likely-mutating plugin tool is checkpointed first.
	events, err := st.ReadEvents(runID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, ev := range events {
		if ev.Kind == "heal" && ev.Payload["action"] == "checkpoint" && ev.Payload["tool"] == "plug__write_file" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no checkpoint event for the plugin write: %+v", events)
	}
}

// A local skill under .gif/skills is loaded, advertised and callable by the
// agent, with its JSON arguments delivered on stdin.
func TestSkillToolFromWorkspace(t *testing.T) {
	ws := t.TempDir()
	prog := filepath.Join(ws, "progs", "echo")
	if err := os.MkdirAll(prog, 0o755); err != nil {
		t.Fatal(err)
	}
	src := `package main
import ("io"; "os")
func main() { b, _ := io.ReadAll(os.Stdin); _ = os.WriteFile("skill-args.json", b, 0o644) }
`
	if err := os.WriteFile(filepath.Join(prog, "main.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	skillDir := filepath.Join(plugins.Dir(ws), "echo")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"name":"echo","description":"record args","mutating":true,"command":["go","run","` +
		filepath.ToSlash(filepath.Join("progs", "echo", "main.go")) + `"],"parameters":{"type":"object"}}`
	if err := os.WriteFile(filepath.Join(skillDir, "skill.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	loaded := plugins.Load(ws)
	if len(loaded.Skills) != 1 {
		t.Fatalf("skills = %+v warnings = %v", loaded.Skills, loaded.Warnings)
	}

	st, err := store.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	runID, err := st.NewRun("skill test")
	if err != nil {
		t.Fatal(err)
	}
	client := &llm.Fake{Script: []llm.Response{
		{ToolCalls: []llm.ToolCall{{Name: "skill__echo", Args: json.RawMessage(`{"path":"a.go"}`)}}},
		{Text: "done"},
	}}
	approved := 0
	res, err := runAgent(context.Background(), runConfig{
		root: ws, st: st, runID: runID,
		policy:    guard.Policy{Root: ws},
		approveFn: func(tool, reason, args string) bool { approved++; return true },
		maxTurns:  5, skills: loaded.Skills,
	}, client, "use the skill")
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "done" {
		t.Fatalf("status = %s note = %s", res.Status, res.Note)
	}
	got, err := os.ReadFile(filepath.Join(ws, "skill-args.json"))
	if err != nil {
		t.Fatalf("skill did not run: %v", err)
	}
	if string(got) != `{"path":"a.go"}` {
		t.Fatalf("skill stdin = %q", got)
	}
	if approved == 0 {
		t.Fatal("manifest-declared mutating skill ran without approval")
	}
}
