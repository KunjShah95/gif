package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSessionControlUndoRedo(t *testing.T) {
	repo := t.TempDir()
	file := filepath.Join(repo, "a.txt")
	if err := os.WriteFile(file, []byte("v0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitInit(t, repo)
	ctl := newSessionControl(repo, func(string) string { return repo })

	if _, err := ctl.undo("s1"); err == nil {
		t.Fatal("nothing to undo yet")
	}
	// Simulate a run: checkpoint 001 holds the state before the run changed things.
	runID := "20260101-000000-aaaaaaaa"
	cp := ctl.checkpoint(runID)
	if err := os.MkdirAll(cp, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := healSnapshot(repo, cp); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctl.finishRun("s1", runID)

	got, err := ctl.undo("s1")
	if err != nil || got != runID {
		t.Fatalf("undo: %q %v", got, err)
	}
	if b, _ := os.ReadFile(file); strings.ReplaceAll(string(b), "\r\n", "\n") != "v0\n" {
		t.Fatalf("undo should restore v0, got %q", b)
	}
	if _, err := ctl.redoLast("s1"); err != nil {
		t.Fatalf("redo: %v", err)
	}
	if b, _ := os.ReadFile(file); strings.ReplaceAll(string(b), "\r\n", "\n") != "v1\n" {
		t.Fatalf("redo should bring back v1, got %q", b)
	}
	// A new run invalidates redo.
	if _, err := ctl.undo("s1"); err != nil {
		t.Fatal(err)
	}
	ctl.finishRun("s1", runID) // run took checkpoints again
	if _, err := ctl.redoLast("s1"); err == nil {
		t.Fatal("new work must clear the redo stack")
	}
	// Sessions are independent.
	if _, err := ctl.undo("s2"); err == nil {
		t.Fatal("s2 has nothing to undo")
	}
}

func TestSessionControlInterrupt(t *testing.T) {
	ctl := newSessionControl(t.TempDir(), func(string) string { return "" })
	if ctl.interrupt("s1") {
		t.Fatal("nothing is running")
	}
	ctx, cancel := context.WithCancel(context.Background())
	end := ctl.startRun("s1", cancel)
	if !ctl.interrupt("s1") || ctx.Err() == nil {
		t.Fatal("interrupt should cancel the running run")
	}
	end()
	if ctl.interrupt("s1") {
		t.Fatal("a finished run cannot be interrupted")
	}
}
