package tools

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/KunjShah95/gif/internal/llm"
)

func writeParityFile(t *testing.T, root, rel, body string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFindToolGlob(t *testing.T) {
	root := t.TempDir()
	writeParityFile(t, root, "a.go", "package x\n")
	writeParityFile(t, root, "sub/b_test.go", "package x\n")
	writeParityFile(t, root, "sub/c.txt", "hi\n")
	r := Registry{Root: root}

	got := call(t, r, "find", `{"pattern":"**/*.go"}`)
	if !strings.Contains(got, "a.go") || !strings.Contains(got, "b_test.go") || strings.Contains(got, "c.txt") {
		t.Fatalf("**/*.go = %q", got)
	}
	got = call(t, r, "find", `{"pattern":"*test*.go"}`)
	if !strings.Contains(got, "b_test.go") || strings.Contains(got, "a.go") {
		t.Fatalf("basename glob = %q", got)
	}
	got = call(t, r, "find", `{"pattern":"*.txt","path":"sub"}`)
	if !strings.Contains(got, "c.txt") {
		t.Fatalf("subdir find = %q", got)
	}
}

func TestSearchRegexAndLiteralFallback(t *testing.T) {
	root := t.TempDir()
	writeParityFile(t, root, "a.go", "package x\nfunc Add(a int) int { return a }\nvar arr[0] = 1\n")
	r := Registry{Root: root}

	got := call(t, r, "search", `{"query":"func \\w+\\(.*\\)"}`)
	if !strings.Contains(got, "func Add") {
		t.Fatalf("regex search = %q", got)
	}
	got = call(t, r, "grep", `{"query":"return a"}`)
	if !strings.Contains(got, "a.go:2") {
		t.Fatalf("grep alias = %q", got)
	}
	// Invalid regex falls back to literal substring.
	got = call(t, r, "search", `{"query":"arr[0]"}`)
	// "arr[0]" is a VALID regex (char class) matching "arr0", not the literal;
	// use a truly invalid pattern for the fallback assertion instead.
	if strings.Contains(got, "a.go:") {
		t.Fatalf("valid-regex char class should not literal-match: %q", got)
	}
	got = call(t, r, "search", `{"query":"arr[0"}`)
	if !strings.Contains(got, "arr[0]") {
		t.Fatalf("invalid regex must fall back to literal: %q", got)
	}
}

func TestEditFuzzyIndentAndCRLF(t *testing.T) {
	root := t.TempDir()
	writeParityFile(t, root, "f.go", "package x\n\nfunc F() {\n\t\treturn 1\n}\n")
	r := Registry{Root: root}
	// Old string supplied with different (space) indentation than the file.
	got := call(t, r, "edit_file", `{"path":"f.go","old":"    return 1","new":"    return 42"}`)
	if !strings.Contains(got, "edited") {
		t.Fatalf("indent-fuzzy edit failed: %q", got)
	}
	data, _ := os.ReadFile(filepath.Join(root, "f.go"))
	if !strings.Contains(string(data), "return 42") {
		t.Fatalf("edit not applied: %q", data)
	}

	writeParityFile(t, root, "crlf.txt", "line1\r\nline2\r\n")
	got = call(t, r, "edit_file", `{"path":"crlf.txt","old":"line1\nline2","new":"one\ntwo"}`)
	if !strings.Contains(got, "edited") {
		t.Fatalf("CRLF-fuzzy edit failed: %q", got)
	}
	data, _ = os.ReadFile(filepath.Join(root, "crlf.txt"))
	if !strings.Contains(string(data), "one\r\ntwo") {
		t.Fatalf("CRLF endings must be preserved: %q", data)
	}
}

func TestEditAmbiguousStillErrors(t *testing.T) {
	root := t.TempDir()
	writeParityFile(t, root, "dup.txt", "same\nsame\n")
	r := Registry{Root: root}
	_, err := r.Call(context.Background(), toolCallRaw("edit_file", `{"path":"dup.txt","old":"same","new":"diff"}`))
	if err == nil {
		t.Fatal("ambiguous edit without replace_all must error")
	}
	data, _ := os.ReadFile(filepath.Join(root, "dup.txt"))
	if string(data) != "same\nsame\n" {
		t.Fatalf("file must be unchanged on ambiguous edit: %q", data)
	}
}

func toolCallRaw(name, args string) llm.ToolCall {
	return llm.ToolCall{Name: name, Args: []byte(args)}
}

func TestRunShellSpillsFullOutput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell loop")
	}
	dir := t.TempDir()
	out, err := RunShell(context.Background(), dir, "i=0; while [ $i -lt 5000 ]; do printf '0123456789'; i=$((i+1)); done", 60*1000000000)
	_ = err
	m := regexp.MustCompile(`full output \((\d+) bytes\) saved to ([^\s\]]+)`).FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("spill notice missing in output:\n%.300s", out)
	}
	full, rerr := os.ReadFile(m[2])
	if rerr != nil {
		t.Fatalf("spill file unreadable: %v", rerr)
	}
	if len(full) != 50000 {
		t.Fatalf("spill file = %d bytes, want 50000", len(full))
	}
}
