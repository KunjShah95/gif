// Package worktree gives each delegated agent its own git worktree, so
// parallel A2A tasks cannot clobber each other's files. The worktree is a
// detached checkout of HEAD under the OS temp dir; changes are captured as a
// diff and the worktree is removed afterwards.
package worktree

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// ErrNotGit means the workspace is not a git work tree (caller can fall back
// to running in the shared workspace).
var ErrNotGit = errors.New("workspace is not a git work tree")

// Tree is one isolated checkout.
type Tree struct {
	Repo string // original repository
	Dir  string // isolated working directory
}

func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return strings.TrimSpace(out.String()), nil
}

// IsRepo reports whether dir is inside a git work tree.
func IsRepo(dir string) bool {
	out, err := git(dir, "rev-parse", "--is-inside-work-tree")
	return err == nil && out == "true"
}

// Create adds a detached worktree of HEAD. It needs at least one commit.
func Create(repo string) (*Tree, error) {
	if !IsRepo(repo) {
		return nil, ErrNotGit
	}
	if _, err := git(repo, "rev-parse", "--verify", "HEAD"); err != nil {
		return nil, fmt.Errorf("worktree isolation needs at least one commit: %w", err)
	}
	base, err := os.MkdirTemp("", "gif-worktree-*")
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(base, "wt")
	if _, err := git(repo, "worktree", "add", "--detach", dir, "HEAD"); err != nil {
		_ = os.RemoveAll(base)
		return nil, err
	}
	// The delegate must see the same inputs it would without isolation:
	// replay the workspace's uncommitted diff and copy untracked files.
	if err := copyDirtyState(repo, dir); err != nil {
		_, _ = git(repo, "worktree", "remove", "--force", dir)
		_ = os.RemoveAll(base)
		return nil, err
	}
	return &Tree{Repo: repo, Dir: dir}, nil
}

// copyDirtyState replays uncommitted tracked changes and untracked
// (non-ignored) files from repo into the worktree dir.
func copyDirtyState(repo, dir string) error {
	diff, err := git(repo, "diff", "HEAD", "--binary")
	if err != nil {
		return err
	}
	if strings.TrimSpace(diff) != "" {
		cmd := exec.Command("git", "-C", dir, "apply", "--whitespace=nowarn", "-")
		cmd.Stdin = strings.NewReader(diff + "\n")
		if out, aerr := cmd.CombinedOutput(); aerr != nil {
			return fmt.Errorf("copy uncommitted changes into worktree: %v: %s", aerr, strings.TrimSpace(string(out)))
		}
	}
	untracked, err := git(repo, "ls-files", "--others", "--exclude-standard")
	if err != nil {
		return err
	}
	for _, rel := range strings.Split(untracked, "\n") {
		rel = strings.TrimSpace(rel)
		// GIF's own run stores and exports are never task input or output.
		if rel == "" || rel == ".gif" || strings.HasPrefix(rel, ".gif/") {
			continue
		}
		src := filepath.Join(repo, filepath.FromSlash(rel))
		dst := filepath.Join(dir, filepath.FromSlash(rel))
		if err := copyFile(src, dst); err != nil {
			return fmt.Errorf("copy untracked %s: %w", rel, err)
		}
	}
	return nil
}

func copyFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if info, err := os.Stat(src); err == nil {
		mode = info.Mode().Perm()
	}
	return os.WriteFile(dst, data, mode)
}

// Diff returns the worktree's changes (tracked, untracked and ignored files
// created by the task), capped. The worktree starts as a clean checkout, so
// -f only picks up outputs the task itself produced.
func (t *Tree) Diff() (string, error) {
	if _, err := git(t.Dir, "add", "-A", "-f", "--", ".", ":(exclude).git", ":(exclude).gif"); err != nil {
		return "", err
	}
	out, err := git(t.Dir, "diff", "--cached", "--binary", "--no-color")
	if err != nil {
		return "", err
	}
	const maxDiff = 200_000
	if len(out) > maxDiff {
		out = out[:maxDiff] + "\n...[diff truncated]"
	}
	return out, nil
}

// Remove deletes the worktree and its temporary parent directory.
func (t *Tree) Remove() error {
	_, err := git(t.Repo, "worktree", "remove", "--force", t.Dir)
	_ = os.RemoveAll(filepath.Dir(t.Dir))
	_, _ = git(t.Repo, "worktree", "prune")
	return err
}
