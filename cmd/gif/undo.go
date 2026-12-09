package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/KunjShah95/gif/internal/heal"
)

// sessionControl holds per-session undo/redo history and run cancellation for
// the TUI. Undo restores the workspace to the checkpoint GIF took before the
// session's last run first changed anything; before restoring it snapshots
// the current state so redo can put the changes back.
type sessionControl struct {
	root    string
	rootFor func(sess string) string

	mu      sync.Mutex
	runs    map[string][]string    // session -> run ids that took checkpoints, oldest first
	redo    map[string][]redoEntry // session -> undone states, newest last
	cancels map[string]context.CancelFunc
}

type redoEntry struct {
	runID string
	snap  string // snapshot of the workspace as it was before the undo
}

func newSessionControl(root string, rootFor func(string) string) *sessionControl {
	return &sessionControl{
		root: root, rootFor: rootFor,
		runs: map[string][]string{}, redo: map[string][]redoEntry{},
		cancels: map[string]context.CancelFunc{},
	}
}

// startRun registers a run so it can be interrupted; the returned func must
// be called when the run ends.
func (c *sessionControl) startRun(sess string, cancel context.CancelFunc) func() {
	c.mu.Lock()
	c.cancels[sess] = cancel
	c.mu.Unlock()
	return func() {
		c.mu.Lock()
		delete(c.cancels, sess)
		c.mu.Unlock()
	}
}

// interrupt cancels the session's running run. It reports whether one was running.
func (c *sessionControl) interrupt(sess string) bool {
	c.mu.Lock()
	cancel := c.cancels[sess]
	c.mu.Unlock()
	if cancel == nil {
		return false
	}
	cancel()
	return true
}

// finishRun records a finished run as undoable when it took any checkpoint,
// and clears the session's redo stack (new work invalidates redo).
func (c *sessionControl) finishRun(sess, runID string) {
	if _, err := os.Stat(c.checkpoint(runID)); err != nil {
		return
	}
	c.mu.Lock()
	c.runs[sess] = append(c.runs[sess], runID)
	c.redo[sess] = nil
	c.mu.Unlock()
}

func (c *sessionControl) checkpoint(runID string) string {
	return filepath.Join(c.root, ".gif", "runs", runID, "checkpoints", "001")
}

// undo reverts the session's most recent run that changed files.
func (c *sessionControl) undo(sess string) (string, error) {
	c.mu.Lock()
	stack := c.runs[sess]
	if len(stack) == 0 {
		c.mu.Unlock()
		return "", fmt.Errorf("nothing to undo in this session")
	}
	runID := stack[len(stack)-1]
	c.runs[sess] = stack[:len(stack)-1]
	c.mu.Unlock()

	ws := c.rootFor(sess)
	snap := filepath.Join(c.root, ".gif", "undo", fmt.Sprintf("%s-%d", runID, time.Now().UnixNano()))
	if err := heal.Snapshot(ws, snap); err != nil {
		c.pushRun(sess, runID)
		return "", fmt.Errorf("could not snapshot before undo: %w", err)
	}
	if err := heal.Restore(ws, c.checkpoint(runID)); err != nil {
		c.pushRun(sess, runID)
		return "", err
	}
	c.mu.Lock()
	c.redo[sess] = append(c.redo[sess], redoEntry{runID: runID, snap: snap})
	c.mu.Unlock()
	return runID, nil
}

// redo re-applies the most recently undone run.
func (c *sessionControl) redoLast(sess string) (string, error) {
	c.mu.Lock()
	stack := c.redo[sess]
	if len(stack) == 0 {
		c.mu.Unlock()
		return "", fmt.Errorf("nothing to redo in this session")
	}
	e := stack[len(stack)-1]
	c.redo[sess] = stack[:len(stack)-1]
	c.mu.Unlock()
	if err := heal.Restore(c.rootFor(sess), e.snap); err != nil {
		c.mu.Lock()
		c.redo[sess] = append(c.redo[sess], e)
		c.mu.Unlock()
		return "", err
	}
	c.pushRun(sess, e.runID)
	return e.runID, nil
}

func (c *sessionControl) pushRun(sess, runID string) {
	c.mu.Lock()
	c.runs[sess] = append(c.runs[sess], runID)
	c.mu.Unlock()
}

// healSnapshot is a seam for tests.
var healSnapshot = heal.Snapshot
