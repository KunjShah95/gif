package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/KunjShah95/gif/internal/worktree"
)

// worktreeSessions gives live TUI sessions their own isolated git worktrees,
// so parallel sessions never overwrite each other's files. Each session's
// runs execute (tools, checker, policy) inside its worktree; closing the
// session saves its changes as a patch under <workspace>/.gif/exports and
// removes the worktree.
type worktreeSessions struct {
	root  string
	mu    sync.Mutex
	trees map[string]*worktree.Tree
}

func newWorktreeSessions(root string) *worktreeSessions {
	return &worktreeSessions{root: root, trees: map[string]*worktree.Tree{}}
}

// create makes the worktree for a session and returns its directory.
func (w *worktreeSessions) create(sess string) (string, error) {
	t, err := worktree.Create(w.root)
	if err != nil {
		return "", err
	}
	w.mu.Lock()
	w.trees[sess] = t
	w.mu.Unlock()
	return t.Dir, nil
}

// rootFor is the directory a session's runs use: its worktree, or the shared
// workspace root when it has none.
func (w *worktreeSessions) rootFor(sess string) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if t, ok := w.trees[sess]; ok {
		return t.Dir
	}
	return w.root
}

// closeSession saves the session's diff (if any) and removes its worktree.
// It returns the patch path, or "" when the session changed nothing.
func (w *worktreeSessions) closeSession(sess string) (string, error) {
	w.mu.Lock()
	t, ok := w.trees[sess]
	delete(w.trees, sess)
	w.mu.Unlock()
	if !ok {
		return "", nil
	}
	diff, derr := t.Diff()
	patch := ""
	if derr == nil && strings.TrimSpace(diff) != "" {
		dir := filepath.Join(w.root, ".gif", "exports")
		if err := os.MkdirAll(dir, 0o755); err == nil {
			patch = filepath.Join(dir, fmt.Sprintf("%s-%s.patch", sess, time.Now().Format("20060102-150405")))
			if err := os.WriteFile(patch, []byte(diff+"\n"), 0o644); err != nil {
				patch = ""
				derr = err
			}
		}
	}
	rerr := t.Remove()
	switch {
	case derr != nil:
		return patch, derr
	case rerr != nil:
		return patch, rerr
	}
	return patch, nil
}
