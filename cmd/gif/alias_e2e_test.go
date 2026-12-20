package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KunjShah95/gif/internal/guard"
	"github.com/KunjShah95/gif/internal/llm"
	"github.com/KunjShah95/gif/internal/store"
	"github.com/KunjShah95/gif/internal/tools"
)

func TestGatedNormalizesAliasAndRuns(t *testing.T) {
	root := t.TempDir()
	st, err := store.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	runID, err := st.NewRun("alias")
	if err != nil {
		t.Fatal(err)
	}
	reg := tools.NewRegistry(root)
	pol := guard.Policy{Root: root}
	fn := gated(runID, st, pol, root, false, nil, nil, func(ctx context.Context, call llm.ToolCall) (string, error) {
		return reg.Call(ctx, call)
	})
	// "write" + file_path alias should be accepted by guard (after normalization) and execute.
	out, err := fn(context.Background(), llm.ToolCall{Name: "write", Args: json.RawMessage(`{"file_path":"a.txt","content":"hello"}`)})
	if err != nil {
		t.Fatalf("write alias: %v out=%s", err, out)
	}
	// "bash" alias should be accepted and run.
	out, err = fn(context.Background(), llm.ToolCall{Name: "bash", Args: json.RawMessage(`{"command":"echo hi"}`)})
	if err != nil {
		t.Fatalf("bash alias: %v out=%s", err, out)
	}
	if !strings.Contains(strings.ToLower(out), "hi") {
		t.Fatalf("bash output: %q", out)
	}
	// "read" alias
	out, err = fn(context.Background(), llm.ToolCall{Name: "read", Args: json.RawMessage(`{"file_path":"a.txt"}`)})
	if err != nil || !strings.Contains(out, "hello") {
		t.Fatalf("read alias: %v out=%q", err, out)
	}
}

func TestGatedApplyPatch(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "f.txt"), []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	runID, err := st.NewRun("patch")
	if err != nil {
		t.Fatal(err)
	}
	reg := tools.NewRegistry(root)
	pol := guard.Policy{Root: root}
	fn := gated(runID, st, pol, root, false, nil, nil, func(ctx context.Context, call llm.ToolCall) (string, error) {
		return reg.Call(ctx, call)
	})
	patch := "*** Begin Patch\n*** Update File: f.txt\n@@\n-old\n+new\n*** End Patch"
	b, _ := json.Marshal(patch)
	out, err := fn(context.Background(), llm.ToolCall{Name: "apply_patch", Args: json.RawMessage(`{"patch":` + string(b) + `}`)})
	if err != nil {
		t.Fatalf("apply_patch: %v out=%s", err, out)
	}
	got, _ := os.ReadFile(filepath.Join(root, "f.txt"))
	if !strings.Contains(string(got), "new") {
		t.Fatalf("patch not applied: %q", string(got))
	}
}
