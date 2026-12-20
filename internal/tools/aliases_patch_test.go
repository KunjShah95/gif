package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KunjShah95/gif/internal/llm"
)

func callTool(t *testing.T, r Registry, name, args string) (string, error) {
	t.Helper()
	return r.Call(context.Background(), llm.ToolCall{Name: name, Args: json.RawMessage(args)})
}

func TestToolAliases(t *testing.T) {
	r := NewRegistry(t.TempDir())
	// write alias
	if _, err := callTool(t, r, "write", `{"file_path":"a.txt","content":"hello"}`); err != nil {
		t.Fatalf("write alias: %v", err)
	}
	// read alias with file_path
	out, err := callTool(t, r, "read", `{"file_path":"a.txt"}`)
	if err != nil || !strings.Contains(out, "hello") {
		t.Fatalf("read alias: out=%q err=%v", out, err)
	}
	// edit alias with Claude-style args
	out, err = callTool(t, r, "edit", `{"file_path":"a.txt","old_string":"hello","new_string":"world"}`)
	if err != nil || !strings.Contains(out, "1 replacement") {
		t.Fatalf("edit alias: out=%q err=%v", out, err)
	}
	out, _ = callTool(t, r, "read_file", `{"path":"a.txt"}`)
	if !strings.Contains(out, "world") {
		t.Fatalf("edit alias content: %q", out)
	}
	// grep alias
	out, err = callTool(t, r, "grep", `{"pattern":"world"}`)
	if err != nil || !strings.Contains(out, "a.txt") {
		t.Fatalf("grep alias: out=%q err=%v", out, err)
	}
	// glob alias
	out, err = callTool(t, r, "glob", `{"pattern":"*.txt"}`)
	if err != nil || !strings.Contains(out, "a.txt") {
		t.Fatalf("glob alias: out=%q err=%v", out, err)
	}
	// ls alias
	out, err = callTool(t, r, "ls", `{"path":"."}`)
	if err != nil || !strings.Contains(out, "a.txt") {
		t.Fatalf("ls alias: out=%q err=%v", out, err)
	}
	// bash alias
	out, err = callTool(t, r, "bash", `{"command":"echo hi"}`)
	if err != nil || !strings.Contains(strings.ToLower(out), "hi") {
		t.Fatalf("bash alias: out=%q err=%v", out, err)
	}
}

func TestApplyPatchUpdateAddDelete(t *testing.T) {
	root := t.TempDir()
	r := NewRegistry(root)
	if err := os.WriteFile(filepath.Join(root, "hello.txt"), []byte("one\nold\ntwo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	patch := "*** Begin Patch\n*** Update File: hello.txt\n@@\n one\n-old\n+new\n two\n*** End Patch"
	out, err := callTool(t, r, "apply_patch", `{"patch":`+jsonQuote(patch)+`}`)
	if err != nil {
		t.Fatalf("apply_patch update: %v out=%s", err, out)
	}
	b, _ := os.ReadFile(filepath.Join(root, "hello.txt"))
	if !strings.Contains(string(b), "new") || strings.Contains(string(b), "old") {
		t.Fatalf("update not applied: %q", string(b))
	}
	// Add
	patch2 := "*** Begin Patch\n*** Add File: sub/new.txt\n+alpha\n+beta\n*** End Patch"
	if _, err := callTool(t, r, "apply_patch", `{"patch":`+jsonQuote(patch2)+`}`); err != nil {
		t.Fatalf("apply_patch add: %v", err)
	}
	b, _ = os.ReadFile(filepath.Join(root, "sub", "new.txt"))
	if !strings.Contains(string(b), "alpha") || !strings.Contains(string(b), "beta") {
		t.Fatalf("add wrong: %q", string(b))
	}
	// Delete
	patch3 := "*** Begin Patch\n*** Delete File: hello.txt\n*** End Patch"
	if _, err := callTool(t, r, "apply_patch", `{"patch":`+jsonQuote(patch3)+`}`); err != nil {
		t.Fatalf("apply_patch delete: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "hello.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected deleted, stat err=%v", err)
	}
}

func jsonQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
