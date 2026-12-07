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

func call(t *testing.T, r Registry, name, args string) string {
	t.Helper()
	out, err := r.Call(context.Background(), llm.ToolCall{Name: name, Args: json.RawMessage(args)})
	if err != nil {
		t.Fatalf("%s: %v (out=%s)", name, err, out)
	}
	return out
}

func TestWriteReadSearch(t *testing.T) {
	r := Registry{Root: t.TempDir()}
	call(t, r, "write_file", `{"path":"sub/hello.txt","content":"hello gif\nsecond line"}`)
	if got := call(t, r, "read_file", `{"path":"sub/hello.txt"}`); !strings.Contains(got, "hello gif") {
		t.Fatalf("read got %q", got)
	}
	if got := call(t, r, "search", `{"query":"second"}`); !strings.Contains(got, "hello.txt:2") {
		t.Fatalf("search got %q", got)
	}
	if got := call(t, r, "list_dir", `{"path":"."}`); !strings.Contains(got, "sub/") {
		t.Fatalf("list got %q", got)
	}
}

func TestEditFile(t *testing.T) {
	r := NewRegistry(t.TempDir())
	call(t, r, "write_file", `{"path":"a.go","content":"x := 1\ny := 1\n"}`)
	got := call(t, r, "edit_file", `{"path":"a.go","old":"x := 1","new":"x := 2"}`) // unique: ok
	if !strings.Contains(got, "1 replacement") {
		t.Fatalf("edit result: %q", got)
	}
	if body := call(t, r, "read_file", `{"path":"a.go"}`); !strings.Contains(body, "x := 2") || !strings.Contains(body, "y := 1") {
		t.Fatalf("after edit:\n%s", body)
	}
	// Ambiguous old string (":=" occurs twice) without replace_all must error.
	if _, err := r.Call(context.Background(), llm.ToolCall{Name: "edit_file",
		Args: json.RawMessage(`{"path":"a.go","old":":=","new":"="}`)}); err == nil {
		t.Fatal("expected ambiguity error")
	}
	// Missing old string must error.
	if _, err := r.Call(context.Background(), llm.ToolCall{Name: "edit_file",
		Args: json.RawMessage(`{"path":"a.go","old":"nope","new":"x"}`)}); err == nil {
		t.Fatal("expected not-found error")
	}
	// replace_all works.
	call(t, r, "edit_file", `{"path":"a.go","old":":=","new":"=","replace_all":true}`)
	if body := call(t, r, "read_file", `{"path":"a.go"}`); strings.Contains(body, ":=") || !strings.Contains(body, "x = 2") {
		t.Fatalf("replace_all result wrong:\n%s", body)
	}
}

func TestCodeContext(t *testing.T) {
	r := NewRegistry(t.TempDir())
	call(t, r, "write_file", `{"path":"calc.go","content":"package x\nfunc Add(a, b int) int { return a + b }\n"}`)
	got := call(t, r, "code_context", `{"query":"Add sum function"}`)
	if !strings.Contains(got, "calc.go") || !strings.Contains(got, "func Add") {
		t.Fatalf("code_context got:\n%s", got)
	}
}

func TestRunCommandOutputRedacted(t *testing.T) {
	r := Registry{Root: t.TempDir()}
	out := call(t, r, "run_command", `{"command":"echo API_KEY=supersecret99"}`)
	if strings.Contains(out, "supersecret99") {
		t.Fatalf("secret leaked from run_command output: %q", out)
	}
	if !strings.Contains(out, "***redacted***") {
		t.Fatalf("expected redaction marker, got: %q", out)
	}
}

func TestRunCommandOutputRedactsCompoundNames(t *testing.T) {
	// The keyword need not be the final segment before '='.
	r := Registry{Root: t.TempDir()}
	out := call(t, r, "run_command", `{"command":"echo AWS_SECRET_ACCESS_KEY=wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"}`)
	if strings.Contains(out, "wJalrXUtnFEMI") {
		t.Fatalf("AWS secret leaked from run_command output: %q", out)
	}
	if !strings.Contains(out, "AWS_SECRET_ACCESS_KEY=") || !strings.Contains(out, "***redacted***") {
		t.Fatalf("expected name preserved with redacted value, got: %q", out)
	}
}

func TestSearchSkipsSecretFiles(t *testing.T) {
	root := t.TempDir()
	r := Registry{Root: root}
	// Write secret files directly: write_file correctly refuses them, but a
	// pre-existing repo may already contain them.
	secrets := map[string]string{
		".env":                                "API_TOKEN=leaked-secret-marker\n",
		".env.production":                     "API_TOKEN=leaked-secret-marker\n",
		"id_rsa":                              "leaked-secret-marker\n",
		filepath.Join("nested", "server.pem"): "leaked-secret-marker\n",
	}
	for name, body := range secrets {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got := call(t, r, "write_file", `{"path":"app.go","content":"// leaked-secret-marker is only a normal comment\npackage app\n"}`); !strings.Contains(got, "wrote") {
		t.Fatalf("write_file: %q", got)
	}

	got := call(t, r, "search", `{"query":"leaked-secret-marker"}`)
	if !strings.Contains(got, "app.go:1") {
		t.Fatalf("normal file should still match, got:\n%s", got)
	}
	for _, secret := range []string{".env:", ".env.production:", "id_rsa:", "server.pem:"} {
		if strings.Contains(got, secret) {
			t.Fatalf("search leaked secret file %q:\n%s", secret, got)
		}
	}
}

func TestEscapeRejected(t *testing.T) {
	r := Registry{Root: t.TempDir()}
	if _, err := r.Call(context.Background(), llm.ToolCall{
		Name: "write_file", Args: json.RawMessage(`{"path":"../evil.txt","content":"x"}`),
	}); err == nil {
		t.Fatal("want escape error")
	}
}

func TestRunCommandAndUnknownTool(t *testing.T) {
	r := Registry{Root: t.TempDir()}
	if got := call(t, r, "run_command", `{"command":"echo gif-ok"}`); !strings.Contains(got, "gif-ok") {
		t.Fatalf("run_command got %q", got)
	}
	if _, err := r.Call(context.Background(), llm.ToolCall{Name: "does_not_exist", Args: json.RawMessage(`{}`)}); err == nil {
		t.Fatal("unknown tool should error")
	}
}

func TestReadMissingFile(t *testing.T) {
	r := Registry{Root: t.TempDir()}
	if _, err := r.Call(context.Background(), llm.ToolCall{Name: "read_file", Args: json.RawMessage(`{"path":"nope.txt"}`)}); err == nil {
		t.Fatal("reading a missing file should error")
	}
}
