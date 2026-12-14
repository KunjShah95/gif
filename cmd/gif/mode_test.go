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
)

// Agent modes end to end through runAgent: readonly/plan deny the write at
// the policy gate (file never created), build is unaffected, and an
// unknown mode is a hard error before any model call.
func TestRunAgentModesGateWrites(t *testing.T) {
	writeScript := func() *llm.Fake {
		return &llm.Fake{Script: []llm.Response{
			{ToolCalls: []llm.ToolCall{{
				Name: "write_file",
				Args: json.RawMessage(`{"path":"x.txt","content":"hi"}`),
			}}},
			{Text: "done"},
		}}
	}
	run := func(t *testing.T, mode string) (root string, err error) {
		t.Helper()
		root = t.TempDir()
		st, err := store.Open(root)
		if err != nil {
			t.Fatal(err)
		}
		runID, err := st.NewRun("mode test")
		if err != nil {
			t.Fatal(err)
		}
		cfg := runConfig{root: root, st: st, runID: runID, policy: guard.Policy{Root: root},
			maxTurns: 5, agentMode: mode}
		_, err = runAgent(context.Background(), cfg, writeScript(), "write x.txt")
		return root, err
	}

	for _, mode := range []string{"readonly", "plan"} {
		root, err := run(t, mode)
		if err != nil {
			t.Fatalf("mode %s: %v", mode, err)
		}
		if _, serr := os.Stat(filepath.Join(root, "x.txt")); !os.IsNotExist(serr) {
			t.Fatalf("mode %s: x.txt must not be created (stat err=%v)", mode, serr)
		}
	}

	root, err := run(t, "build")
	if err != nil {
		t.Fatalf("mode build: %v", err)
	}
	if data, rerr := os.ReadFile(filepath.Join(root, "x.txt")); rerr != nil || string(data) != "hi" {
		t.Fatalf("mode build: x.txt = %q err=%v", data, rerr)
	}

	if _, err := run(t, "yolo"); err == nil || !strings.Contains(err.Error(), "unknown agent mode") {
		t.Fatalf("unknown mode must error, got %v", err)
	}
}
