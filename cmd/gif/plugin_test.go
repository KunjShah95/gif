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
