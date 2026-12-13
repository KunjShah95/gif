package heal

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestSnapshotRestoreGitBacked(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	ws := t.TempDir()
	runGit(t, ws, "init")
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(ws, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.txt", "v1")
	write("b.txt", "keep me")
	write(".gitignore", "build/\n")
	write("build/out.bin", "artifact")
	write(".gif/state.json", `{"local":true}`)

	snap := filepath.Join(t.TempDir(), "snap")
	if err := Snapshot(ws, snap); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(snap, gitTreeMarker)); err != nil {
		t.Fatalf("expected a git-backed checkpoint marker: %v", err)
	}

	// Mutate the workspace after the checkpoint.
	write("a.txt", "v2")
	_ = os.Remove(filepath.Join(ws, "b.txt"))
	write("c.txt", "new file")
	write("build/out.bin", "changed artifact")
	write(".gif/state.json", `{"local":"changed"}`)

	if err := Restore(ws, snap); err != nil {
		t.Fatal(err)
	}
	read := func(rel string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(ws, rel))
		if err != nil {
			t.Fatalf("%s: %v", rel, err)
		}
		return string(b)
	}
	if got := read("a.txt"); got != "v1" {
		t.Fatalf("a.txt = %q, want v1", got)
	}
	if got := read("b.txt"); got != "keep me" {
		t.Fatalf("b.txt = %q (deleted file not restored)", got)
	}
	if _, err := os.Stat(filepath.Join(ws, "c.txt")); !os.IsNotExist(err) {
		t.Fatalf("c.txt should be removed by restore, stat err=%v", err)
	}
	if got := read("build/out.bin"); got != "artifact" {
		t.Fatalf("ignored file = %q, want artifact", got)
	}
	if got := read(".gif/state.json"); got != `{"local":"changed"}` {
		t.Fatalf(".gif must never be rolled back, got %q", got)
	}
	// The user's real index was not touched: no staged entries from us.
	cmd := exec.Command("git", "-C", ws, "diff", "--cached", "--name-only")
	if out, _ := cmd.Output(); len(out) != 0 {
		t.Fatalf("real index was modified: %q", out)
	}
}

func gitRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	ws := t.TempDir()
	runGit(t, ws, "init")
	return ws
}

func writeFile(t *testing.T, root, rel, body string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func gitSnapshot(t *testing.T, ws string) string {
	t.Helper()
	snap := filepath.Join(t.TempDir(), "snap")
	if err := Snapshot(ws, snap); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(snap, gitTreeMarker)); err != nil {
		t.Fatalf("expected a git-backed checkpoint: %v", err)
	}
	return snap
}

// Non-ASCII / spaced paths must survive restore: git C-quotes them without -z.
func TestRestoreGitKeepsNonASCIIPaths(t *testing.T) {
	ws := gitRepo(t)
	writeFile(t, ws, "café.go", "v1")
	writeFile(t, ws, "with space.txt", "space")
	snap := gitSnapshot(t, ws)

	writeFile(t, ws, "café.go", "v2")
	if err := os.Remove(filepath.Join(ws, "with space.txt")); err != nil {
		t.Fatal(err)
	}
	if err := Restore(ws, snap); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(ws, "café.go")); string(b) != "v1" {
		t.Fatalf("café.go = %q", b)
	}
	if _, err := os.Stat(filepath.Join(ws, "with space.txt")); err != nil {
		t.Fatalf("spaced file not restored: %v", err)
	}
}

// A path that changed type (file <-> directory) must still be restored.
func TestRestoreGitHandlesTypeChanges(t *testing.T) {
	ws := gitRepo(t)
	writeFile(t, ws, "x", "file-in-snapshot")
	writeFile(t, ws, "d/inner.txt", "nested")
	snap := gitSnapshot(t, ws)

	// x was a file, now a directory; d was a directory, now a file.
	if err := os.Remove(filepath.Join(ws, "x")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, ws, "x/y.txt", "now a dir")
	if err := os.RemoveAll(filepath.Join(ws, "d")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, ws, "d", "now a file")

	if err := Restore(ws, snap); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(ws, "x")); string(b) != "file-in-snapshot" {
		t.Fatalf("x = %q (want the snapshot file)", b)
	}
	if b, _ := os.ReadFile(filepath.Join(ws, "d", "inner.txt")); string(b) != "nested" {
		t.Fatalf("d/inner.txt = %q", b)
	}
}

// A nested repository cannot be represented by a single tree: snapshot must
// fall back to the copy format, and restore must not delete it.
func TestSnapshotNestedRepoFallsBackToCopy(t *testing.T) {
	ws := gitRepo(t)
	writeFile(t, ws, "top.txt", "top")
	nested := filepath.Join(ws, "third_party", "lib")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, nested, "init")
	writeFile(t, nested, "inner.txt", "inner")

	snap := filepath.Join(t.TempDir(), "snap")
	if err := Snapshot(ws, snap); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(snap, gitTreeMarker)); !os.IsNotExist(err) {
		t.Fatalf("nested repo must fall back to copy, marker err=%v", err)
	}
	if err := Restore(ws, snap); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(nested, "inner.txt")); err != nil {
		t.Fatalf("nested repo file was deleted by restore: %v", err)
	}
}

// The checkpoint objects are pinned by a ref, so git gc cannot prune them.
func TestCheckpointSurvivesGitGC(t *testing.T) {
	ws := gitRepo(t)
	writeFile(t, ws, "a.txt", "v1")
	snap := gitSnapshot(t, ws)
	runGit(t, ws, "gc", "--prune=now", "--quiet")
	if err := Restore(ws, snap); err != nil {
		t.Fatalf("restore after gc: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(ws, "a.txt")); string(b) != "v1" {
		t.Fatalf("a.txt = %q", b)
	}
}

func TestCopySnapshotSkipsDependencyDirsAndRestoreLeavesThemAlone(t *testing.T) {
	ws := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(ws, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("main.go", "v1")
	write(".venv/lib/big.bin", "huge")
	write("__pycache__/x.pyc", "cache")
	snap := filepath.Join(t.TempDir(), "snap")
	if err := Snapshot(ws, snap); err != nil {
		t.Fatal(err)
	}
	for _, skipped := range []string{".venv", "__pycache__"} {
		if _, err := os.Stat(filepath.Join(snap, skipped)); !os.IsNotExist(err) {
			t.Fatalf("%s must not be snapshotted (stat err=%v)", skipped, err)
		}
	}
	write("main.go", "v2-broken")
	write("new.go", "agent added")
	write(".venv/lib/later.bin", "installed after snapshot")
	if err := Restore(ws, snap); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(ws, "main.go")); string(b) != "v1" {
		t.Fatalf("main.go not rolled back: %q", b)
	}
	if _, err := os.Stat(filepath.Join(ws, "new.go")); !os.IsNotExist(err) {
		t.Fatal("agent-added file should be removed by restore")
	}
	if _, err := os.Stat(filepath.Join(ws, ".venv", "lib", "later.bin")); err != nil {
		t.Fatal("restore must not delete files inside excluded dependency dirs")
	}
}

func TestSnapshotNonGitFallsBackToCopy(t *testing.T) {
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "x.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	snap := filepath.Join(t.TempDir(), "snap")
	if err := Snapshot(ws, snap); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(snap, gitTreeMarker)); !os.IsNotExist(err) {
		t.Fatalf("non-git workspace must not use a git marker, stat err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(snap, "x.txt")); err != nil {
		t.Fatalf("copy fallback missing x.txt: %v", err)
	}
}
