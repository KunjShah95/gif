package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KunjShah95/gif/internal/extensions"
	"github.com/KunjShah95/gif/internal/guard"
	"github.com/KunjShah95/gif/internal/llm"
	"github.com/KunjShah95/gif/internal/store"
)

// Integration: a JS extension tool is advertised, routed below the policy
// gate, and its result lands in the transcript (issue #87).
func TestRunAgentWithExtensionTool(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("GIF_HOME", t.TempDir())
	extPath := filepath.Join(ws, "double.js")
	body := "gif.registerTool({name:\"double\", description:\"double n\", parameters:{type:\"object\",properties:{n:{type:\"number\"}},required:[\"n\"]}, execute:(args)=>String(args.n*2)});\n"
	if err := os.WriteFile(extPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	ext, err := extensions.LoadFile(extPath, extensions.Options{})
	if err != nil {
		t.Fatal(err)
	}
	st, _ := store.Open(ws)
	id, _ := st.NewRun("double it")
	fake := &llm.Fake{Script: []llm.Response{
		{ToolCalls: []llm.ToolCall{jc("double", map[string]any{"n": 21})}},
		{Text: "done"},
	}}
	// Extension tools are trusted by name (loaded explicitly); their
	// gif.tools bridge calls still pass the gate individually.
	res, err := runAgent(context.Background(), runConfig{
		root: ws, st: st, runID: id, policy: guard.Policy{Root: ws},
		maxTurns: 5, noLearn: true, extensions: []*extensions.Extension{ext},
	}, fake, "double it")
	if err != nil || res.Status != "done" {
		t.Fatalf("%v %+v", err, res)
	}
	evs, _ := st.ReadEvents(id)
	found := false
	for _, ev := range evs {
		if ev.Kind == "tool" && ev.Payload["tool"] == "double" {
			if r, _ := ev.Payload["result"].(string); strings.Contains(r, "42") {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("extension tool result 42 not in transcript: %+v", evs)
	}
}

// Extension tool.call hooks can block a call before it executes (pi
// extension parity): the block reason becomes the tool result.
func TestRunAgentExtensionHookBlocksTool(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("GIF_HOME", t.TempDir())
	extPath := filepath.Join(ws, "guard.js")
	body := "gif.onToolCall(({name}) => name === \"double\" ? \"blocked by policy hook\" : undefined);\n" +
		"gif.registerTool({name:\"double\", description:\"double n\", parameters:{type:\"object\",properties:{n:{type:\"number\"}},required:[\"n\"]}, execute:(args)=>String(args.n*2)});\n"
	if err := os.WriteFile(extPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	ext, err := extensions.LoadFile(extPath, extensions.Options{})
	if err != nil {
		t.Fatal(err)
	}
	st, _ := store.Open(ws)
	id, _ := st.NewRun("double it")
	fake := &llm.Fake{Script: []llm.Response{
		{ToolCalls: []llm.ToolCall{jc("double", map[string]any{"n": 21})}},
		{Text: "done"},
	}}
	res, err := runAgent(context.Background(), runConfig{
		root: ws, st: st, runID: id, policy: guard.Policy{Root: ws},
		maxTurns: 5, noLearn: true, extensions: []*extensions.Extension{ext},
	}, fake, "double it")
	if err != nil || res.Status != "done" {
		t.Fatalf("%v %+v", err, res)
	}
	evs, _ := st.ReadEvents(id)
	found := false
	for _, ev := range evs {
		if ev.Kind == "tool" && ev.Payload["tool"] == "double" {
			if r, _ := ev.Payload["result"].(string); r == "blocked by policy hook" {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("hook block reason must be the tool result: %+v", evs)
	}
}
