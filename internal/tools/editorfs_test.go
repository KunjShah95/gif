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

// bufferFS serves unsaved editor buffers: disk content differs.
type bufferFS struct{ buffers map[string]string }

func (b bufferFS) ReadTextFile(_ context.Context, abs string) (string, error) {
	if s, ok := b.buffers[abs]; ok {
		return s, nil
	}
	data, err := os.ReadFile(abs)
	return string(data), err
}

// Issue #68: search and code_context must consult the editor (FSRead), so
// an unsaved-buffer-only string is found.
func TestSearchAndCodeContextSeeEditorBuffers(t *testing.T) {
	root := t.TempDir()
	abs := filepath.Join(root, "a.go")
	if err := os.WriteFile(abs, []byte("package demo\nfunc Add() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	reg := Registry{Root: root, FSRead: bufferFS{buffers: map[string]string{
		abs: "package demo\nfunc Add() {} // buffersneedle-only\n",
	}}}

	out, err := reg.Call(context.Background(), toolCall("search", map[string]any{"query": "buffersneedle-only"}))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "buffersneedle-only") {
		t.Fatalf("search must find unsaved-buffer-only text, got:\n%s", out)
	}

	out, err = reg.Call(context.Background(), toolCall("code_context", map[string]any{"query": "buffersneedle"}))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "buffersneedle") {
		t.Fatalf("code_context must surface unsaved-buffer text, got:\n%s", out)
	}
}

func toolCall(name string, args map[string]any) llm.ToolCall {
	b, _ := json.Marshal(args)
	return llm.ToolCall{Name: name, Args: b}
}
