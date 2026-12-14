package extensions

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeExt(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "ext.js")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

type stubCaller struct {
	calls []string
}

func (s *stubCaller) call(_ context.Context, name string, args json.RawMessage) (string, error) {
	s.calls = append(s.calls, name+" "+string(args))
	return "pong", nil
}

func TestRegisterAndExecuteSyncAndAsync(t *testing.T) {
	path := writeExt(t, `
gif.extension({name: "math"});
gif.registerTool({name: "double", description: "double n", parameters: {type: "object", properties: {n: {type: "number"}}, required: ["n"]},
  execute: (args) => String(args.n * 2)});
gif.registerTool({name: "ask", description: "ask native echo",
  execute: async (args) => { const r = gif.tools.echo({text: args.msg}); return "got:" + r; }});
`)
	stub := &stubCaller{}
	ext, err := LoadFile(path, Options{
		Tools:   []ToolDef{{Name: "echo", Description: "echo", Parameters: json.RawMessage(`{"type":"object"}`)}},
		Timeout: 10 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if ext.Name != "math" {
		t.Fatalf("extension name = %q, want math", ext.Name)
	}
	if len(ext.Tools()) != 2 || ext.Tools()[0].Name != "double" {
		t.Fatalf("tools = %+v", ext.Tools())
	}
	ext.SetCaller(stub.call)

	out, err := ext.Execute(context.Background(), "double", json.RawMessage(`{"n":21}`))
	if err != nil || out != "42" {
		t.Fatalf("double = %q err=%v, want 42", out, err)
	}
	out, err = ext.Execute(context.Background(), "ask", json.RawMessage(`{"msg":"hi"}`))
	if err != nil || out != "got:pong" {
		t.Fatalf("async bridge = %q err=%v, want got:pong", out, err)
	}
	if len(stub.calls) != 1 || !strings.Contains(stub.calls[0], "echo") {
		t.Fatalf("bridge calls = %v", stub.calls)
	}
}

func TestExtensionErrors(t *testing.T) {
	bad := writeExt(t, `gif.registerTool({name: "x"});`)
	if _, err := LoadFile(bad, Options{}); err == nil {
		t.Fatal("missing execute must fail load")
	}
	dup := writeExt(t, `
gif.registerTool({name: "x", execute: () => "1"});
gif.registerTool({name: "x", execute: () => "2"});
`)
	if _, err := LoadFile(dup, Options{}); err == nil {
		t.Fatal("duplicate tool must fail load")
	}
	path := writeExt(t, `gif.registerTool({name: "boom", execute: () => { throw new Error("kapow"); }});`)
	ext, err := LoadFile(path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = ext.Execute(context.Background(), "boom", nil)
	if err == nil || !strings.Contains(err.Error(), "kapow") {
		t.Fatalf("throw must propagate: %v", err)
	}
	if _, err := ext.Execute(context.Background(), "nope", nil); err == nil {
		t.Fatal("unknown tool must error")
	}
}

func TestExtensionExecuteTimeoutInterrupts(t *testing.T) {
	path := writeExt(t, `gif.registerTool({name: "spin", execute: () => { while (true) {} }});`)
	ext, err := LoadFile(path, Options{Timeout: 200 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err = ext.Execute(context.Background(), "spin", nil)
	if err == nil {
		t.Fatal("infinite loop must be interrupted")
	}
	if time.Since(start) > 10*time.Second {
		t.Fatalf("interrupt took too long: %v", time.Since(start))
	}
}

func TestLoadFilesWarningsAndDiscoverTrust(t *testing.T) {
	good := writeExt(t, `gif.registerTool({name: "ok", execute: () => "ok"});`)
	bad := writeExt(t, `this is not javascript(`)
	exts, warnings := LoadFiles([]string{bad, good}, Options{})
	if len(exts) != 1 || len(warnings) != 1 {
		t.Fatalf("exts=%d warnings=%v, want 1/1", len(exts), warnings)
	}

	root, home := t.TempDir(), t.TempDir()
	for _, d := range []string{filepath.Join(home, ".gif", "extensions"), filepath.Join(root, ".gif", "extensions")} {
		_ = os.MkdirAll(d, 0o755)
		_ = os.WriteFile(filepath.Join(d, "a.js"), []byte(""), 0o644)
	}
	if got := Discover(root, home, false); len(got) != 1 {
		t.Fatalf("untrusted discover must skip workspace extensions: %v", got)
	}
	if got := Discover(root, home, true); len(got) != 2 {
		t.Fatalf("trusted discover must include both dirs: %v", got)
	}
}
