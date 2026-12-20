package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/KunjShah95/gif/internal/agent"
	"github.com/KunjShah95/gif/internal/guard"
	"github.com/KunjShah95/gif/internal/llm"
	"github.com/KunjShah95/gif/internal/store"
)

func TestRunAgentAliasAndApplyPatchE2E(t *testing.T) {
	root := t.TempDir()
	// seed file for patch
	if err := os.WriteFile(filepath.Join(root, "hello.txt"), []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	runID, err := st.NewRun("e2e")
	if err != nil {
		t.Fatal(err)
	}

	patch := "*** Begin Patch\n*** Update File: hello.txt\n@@\n-old\n+new\n*** End Patch"
	patchJSON, _ := json.Marshal(patch)
	script := []llm.Response{
		{ToolCalls: []llm.ToolCall{{ID: "1", Name: "write", Args: json.RawMessage(`{"file_path":"note.txt","content":"hi\n"}`)}}},
		{ToolCalls: []llm.ToolCall{{ID: "2", Name: "apply_patch", Args: json.RawMessage(`{"patch":` + string(patchJSON) + `}`)}}},
		{Text: "done"},
	}
	client := &llm.Fake{Script: script}
	checker := "grep -q new hello.txt && grep -q hi note.txt"
	if runtime.GOOS == "windows" {
		checker = "findstr /B new hello.txt>nul && findstr /B hi note.txt>nul"
	}
	cfg := runConfig{
		root: root, st: st, runID: runID,
		policy:   guard.Policy{Root: root},
		checker:  checker,
		maxTurns: 8,
	}
	res, err := runAgent(context.Background(), cfg, client, "fix hello")
	if err != nil {
		t.Fatalf("runAgent: %v", err)
	}
	// The harness may downgrade to partial if judge inputs changed during the run
	// (a safety feature). The key proof here is: alias tools executed and the
	// checker-passing work was actually applied.
	if res.Status != agent.StatusDone && !strings.Contains(res.Note, "judge inputs changed") {
		t.Fatalf("status=%s note=%s final=%s", res.Status, res.Note, res.Final)
	}
	b, _ := os.ReadFile(filepath.Join(root, "hello.txt"))
	if !strings.Contains(string(b), "new") {
		t.Fatalf("patch not applied: %q", string(b))
	}
	b2, _ := os.ReadFile(filepath.Join(root, "note.txt"))
	if !strings.Contains(string(b2), "hi") {
		t.Fatalf("write alias not applied: %q", string(b2))
	}
}
