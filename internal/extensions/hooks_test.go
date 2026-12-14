package extensions

import (
	"context"
	"encoding/json"
	"testing"
)

func TestToolCallHooksBlockAndAllow(t *testing.T) {
	path := writeExt(t, `
gif.onToolCall(({name}) => {
  if (name === "read_file") return {block: true, reason: "reads are off"};
  if (name === "write_file") return "no writes via hook";
  return undefined;
});
gif.registerTool({name: "ok_tool", execute: () => "ran"});
`)
	stub := &stubCaller{}
	ext, err := LoadFile(path, Options{Tools: []ToolDef{{Name: "echo"}}})
	if err != nil {
		t.Fatal(err)
	}
	ext.SetCaller(stub.call)

	reason, err := ext.RunToolCallHooks(context.Background(), "read_file", json.RawMessage(`{"path":"a.go"}`))
	if err != nil || reason != "reads are off" {
		t.Fatalf("object block = %q err=%v", reason, err)
	}
	reason, err = ext.RunToolCallHooks(context.Background(), "write_file", json.RawMessage(`{}`))
	if err != nil || reason != "no writes via hook" {
		t.Fatalf("string block = %q err=%v", reason, err)
	}
	reason, err = ext.RunToolCallHooks(context.Background(), "ok_tool", nil)
	if err != nil || reason != "" {
		t.Fatalf("allow path = %q err=%v", reason, err)
	}
}

func TestSessionStartHookRuns(t *testing.T) {
	path := writeExt(t, `
gif.onSessionStart(({workspace}) => { gif.tools.echo({ws: workspace}); });
gif.registerTool({name: "ok_tool", execute: () => "ran"});
`)
	stub := &stubCaller{}
	ext, err := LoadFile(path, Options{Tools: []ToolDef{{Name: "echo"}}})
	if err != nil {
		t.Fatal(err)
	}
	ext.SetCaller(stub.call)
	if err := ext.SessionStart(context.Background(), "/some/ws"); err != nil {
		t.Fatal(err)
	}
	if len(stub.calls) != 1 {
		t.Fatalf("session.start bridge calls = %v, want 1", stub.calls)
	}
}

func TestToolCallHookThrowPropagates(t *testing.T) {
	path := writeExt(t, `gif.onToolCall(() => { throw new Error("hook boom"); });`)
	ext, err := LoadFile(path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = ext.RunToolCallHooks(context.Background(), "read_file", nil)
	if err == nil {
		t.Fatal("throwing hook must return an error")
	}
}
