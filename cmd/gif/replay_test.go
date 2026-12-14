package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KunjShah95/gif/internal/guard"
	"github.com/KunjShah95/gif/internal/llm"
	"github.com/KunjShah95/gif/internal/store"
)

// recordScriptedRun runs a tiny scripted task through the real loop and
// records it exactly like `gif run` would (transcript + finished event).
func recordScriptedRun(t *testing.T, ws string) string {
	t.Helper()
	t.Setenv("GIF_HOME", t.TempDir())
	st, err := store.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	runID, err := st.NewRun("write greeting")
	if err != nil {
		t.Fatal(err)
	}
	fake := &llm.Fake{Script: []llm.Response{
		{ToolCalls: []llm.ToolCall{jc("write_file", map[string]any{"path": "hello.txt", "content": "recorded greeting\n"})}},
		{Text: "done"},
	}}
	res, err := runAgent(context.Background(), runConfig{
		root: ws, st: st, runID: runID, policy: guard.Policy{Root: ws}, maxTurns: 10, noLearn: true,
	}, fake, "write greeting")
	if err != nil || res.Status != "done" {
		t.Fatalf("record run: %v %+v", err, res)
	}
	_ = st.Event(runID, "finished", map[string]any{"status": string(res.Status), "turns": res.Turns})
	return runID
}

func TestReplayScriptedRunMatchesAndLeavesOriginAlone(t *testing.T) {
	ws := t.TempDir()
	runID := recordScriptedRun(t, ws)

	// Tamper with the origin AFTER recording: replay must not overwrite it
	// (it re-executes in a disposable copy).
	if err := os.WriteFile(filepath.Join(ws, "hello.txt"), []byte("tampered after\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	report, divergences, err := runReplay(ws, runID, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(divergences) != 0 {
		t.Fatalf("faithful replay must have no divergences, got %v\n%s", divergences, report)
	}
	if !strings.Contains(report, "match") {
		t.Fatalf("report must say match:\n%s", report)
	}
	got, _ := os.ReadFile(filepath.Join(ws, "hello.txt"))
	if string(got) != "tampered after\n" {
		t.Fatalf("replay wrote the origin workspace: %q", got)
	}
}

func TestReplayDetectsDivergence(t *testing.T) {
	ws := t.TempDir()
	runID := recordScriptedRun(t, ws)
	// Simulate a loop change: the recorded outcome no longer matches what
	// re-execution produces (finished status tampered to partial).
	st, _ := store.Open(ws)
	eventsPath := filepath.Join(st.RunDir(runID), "events.jsonl")
	data, err := os.ReadFile(eventsPath)
	if err != nil {
		t.Fatal(err)
	}
	tampered := strings.Replace(string(data), `"status":"done"`, `"status":"partial"`, 1)
	if tampered == string(data) {
		t.Fatalf("tamper did not apply:\n%s", data)
	}
	if err := os.WriteFile(eventsPath, []byte(tampered), 0o644); err != nil {
		t.Fatal(err)
	}
	_, divergences, err := runReplay(ws, runID, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(divergences) == 0 {
		t.Fatal("replay must report divergence when the outcome changed")
	}
	joined := strings.Join(divergences, "; ")
	if !strings.Contains(joined, "status") {
		t.Fatalf("divergence must name the status drift: %s", joined)
	}
}

func TestReplayScriptFromEventsAlignsToolArgs(t *testing.T) {
	events := []store.Event{
		{Kind: "llm", Payload: map[string]any{"text": "writing", "tool_calls": []any{"write_file"}}},
		{Kind: "tool", Payload: map[string]any{"tool": "write_file", "args": `{"path":"a.txt","content":"hi"}`, "result": "ok"}},
		{Kind: "llm", Payload: map[string]any{"text": "done", "tool_calls": []any{}}},
		{Kind: "checker", Payload: map[string]any{"command": "go test ./...", "pass": true}},
		{Kind: "finished", Payload: map[string]any{"status": "done", "turns": float64(2)}},
	}
	script, orig, checker := replayScriptFromEvents(events)
	if len(script) != 2 {
		t.Fatalf("script = %+v", script)
	}
	if len(script[0].ToolCalls) != 1 || script[0].ToolCalls[0].Name != "write_file" {
		t.Fatalf("first response tool calls = %+v", script[0].ToolCalls)
	}
	if !strings.Contains(string(script[0].ToolCalls[0].Args), "a.txt") {
		t.Fatalf("recorded args must survive: %s", script[0].ToolCalls[0].Args)
	}
	if orig.Status != "done" || orig.Turns != 2 || len(orig.Tools) != 1 {
		t.Fatalf("orig outcome = %+v", orig)
	}
	if checker != "go test ./..." {
		t.Fatalf("checker = %q", checker)
	}
}

func TestReplayRejectsBadRunID(t *testing.T) {
	if _, _, err := runReplay(t.TempDir(), "../escape", false); err == nil {
		t.Fatal("traversal run id must be rejected")
	}
	if err := cmdReplay([]string{"-workspace", t.TempDir()}); err == nil {
		t.Fatal("missing run id must be a usage error")
	}
}
