package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitInit(t *testing.T, dir string) {
	t.Helper()
	for _, args := range [][]string{
		{"init", "-q"}, {"config", "user.email", "t@t"}, {"config", "user.name", "t"},
		{"add", "-A"}, {"commit", "-q", "-m", "init"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
}

func TestWorktreeSessionsIsolateAndSavePatch(t *testing.T) {
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitInit(t, repo)

	ws := newWorktreeSessions(repo)
	if got := ws.rootFor("s1"); got != repo {
		t.Fatalf("a session without a worktree uses the shared root, got %q", got)
	}
	dir, err := ws.create("s2")
	if err != nil {
		t.Fatal(err)
	}
	if dir == repo || ws.rootFor("s2") != dir {
		t.Fatalf("s2 must run in its own dir: %q vs %q", dir, repo)
	}
	// An edit in the worktree must not touch the shared workspace.
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(repo, "a.txt")); string(data) != "one\n" {
		t.Fatalf("shared workspace was modified: %q", data)
	}
	patch, err := ws.closeSession("s2")
	if err != nil || patch == "" {
		t.Fatalf("close: patch=%q err=%v", patch, err)
	}
	body, _ := os.ReadFile(patch)
	if !strings.Contains(string(body), "+two") {
		t.Fatalf("patch should contain the session's change:\n%s", body)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Fatal("worktree dir should be removed on close")
	}
	if ws.rootFor("s2") != repo {
		t.Fatal("a closed session falls back to the shared root")
	}
	// A session with no changes saves no patch.
	d2, err := ws.create("s3")
	if err != nil || d2 == "" {
		t.Fatal(err)
	}
	if p, err := ws.closeSession("s3"); err != nil || p != "" {
		t.Fatalf("unchanged session: patch=%q err=%v", p, err)
	}
	if p, err := ws.closeSession("nope"); p != "" || err != nil {
		t.Fatal("unknown session is a no-op")
	}
}

func TestWorktreeSessionsNeedGit(t *testing.T) {
	ws := newWorktreeSessions(t.TempDir())
	if _, err := ws.create("s2"); err == nil {
		t.Fatal("a non-git workspace must be refused")
	}
}
