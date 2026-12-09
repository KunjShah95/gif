package worktree

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitRun(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestCreateDiffRemove(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	repo := t.TempDir()
	gitRun(t, repo, "init")
	gitRun(t, repo, "config", "user.email", "test@example.com")
	gitRun(t, repo, "config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, repo, "add", ".")
	gitRun(t, repo, "commit", "-m", "init")

	tr, err := Create(repo)
	if err != nil {
		t.Fatal(err)
	}
	if tr.Dir == repo {
		t.Fatal("worktree dir must differ from the repo")
	}
	if err := os.WriteFile(filepath.Join(tr.Dir, "a.txt"), []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tr.Dir, "new.txt"), []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	diff, err := tr.Diff()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(diff, "-one") || !strings.Contains(diff, "+two") || !strings.Contains(diff, "new.txt") {
		t.Fatalf("diff missing changes:\n%s", diff)
	}
	if err := tr.Remove(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(tr.Dir); !os.IsNotExist(err) {
		t.Fatalf("worktree dir still exists: %v", err)
	}
	// The main checkout was never touched.
	data, _ := os.ReadFile(filepath.Join(repo, "a.txt"))
	if string(data) != "one\n" {
		t.Fatalf("main workspace changed: %q", data)
	}
	out, _ := exec.Command("git", "-C", repo, "worktree", "list").Output()
	if n := len(strings.Split(strings.TrimSpace(string(out)), "\n")); n != 1 {
		t.Fatalf("worktree list = %q", out)
	}
}

// Outputs the task writes into ignored paths must still reach the patch.
func TestDiffIncludesIgnoredOutputs(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	repo := t.TempDir()
	gitRun(t, repo, "init")
	gitRun(t, repo, "config", "user.email", "test@example.com")
	gitRun(t, repo, "config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(repo, ".gitignore"), []byte("build/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, repo, "add", ".")
	gitRun(t, repo, "commit", "-m", "init")

	tr, err := Create(repo)
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Remove()
	if err := os.MkdirAll(filepath.Join(tr.Dir, "build"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tr.Dir, "build", "out.bin"), []byte("artifact"), 0o644); err != nil {
		t.Fatal(err)
	}
	diff, err := tr.Diff()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(diff, "build/out.bin") {
		t.Fatalf("ignored output missing from the patch:\n%s", diff)
	}
}

// The delegate must see uncommitted and untracked workspace files.
func TestCreateCarriesDirtyState(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	repo := t.TempDir()
	gitRun(t, repo, "init")
	gitRun(t, repo, "config", "user.email", "test@example.com")
	gitRun(t, repo, "config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, repo, "add", ".")
	gitRun(t, repo, "commit", "-m", "init")
	// Dirty tracked change + untracked file.
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "u.txt"), []byte("untracked\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	tr, err := Create(repo)
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Remove()
	if b, _ := os.ReadFile(filepath.Join(tr.Dir, "a.txt")); strings.TrimSpace(string(b)) != "two" {
		t.Fatalf("uncommitted change not carried: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(tr.Dir, "u.txt")); string(b) != "untracked\n" {
		t.Fatalf("untracked file not carried: %q", b)
	}
}

func TestCreateNotGit(t *testing.T) {
	if _, err := Create(t.TempDir()); !errors.Is(err, ErrNotGit) {
		t.Fatalf("err = %v, want ErrNotGit", err)
	}
}

func TestCreateNeedsCommit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	repo := t.TempDir()
	gitRun(t, repo, "init")
	if _, err := Create(repo); err == nil {
		t.Fatal("expected an error for a repo with no commits")
	}
}

func TestGifDirIsNeverCopiedOrDiffed(t *testing.T) {
	repo := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("init", "-q")
	run("config", "user.email", "t@t")
	run("config", "user.name", "t")
	run("add", "-A")
	run("commit", "-q", "-m", "init")
	if err := os.MkdirAll(filepath.Join(repo, ".gif", "runs", "r1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".gif", "runs", "r1", "events.jsonl"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tr, err := Create(repo)
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Remove()
	if _, err := os.Stat(filepath.Join(tr.Dir, ".gif")); err == nil {
		t.Fatal(".gif must not be copied into the worktree")
	}
	if d, err := tr.Diff(); err != nil || strings.TrimSpace(d) != "" {
		t.Fatalf("an untouched worktree must have an empty diff, got %q (%v)", d, err)
	}
}
