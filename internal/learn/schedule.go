package learn

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

type schedState struct {
	LastRun string `json:"last_run"`
}

func schedPath(ws string) string { return filepath.Join(improveDir(ws), "schedule.json") }
func lockPath(ws string) string  { return filepath.Join(improveDir(ws), "lock") }

// Due reports whether at least `every` has passed since the last completed
// improvement run (never run = due).
func Due(ws string, every time.Duration, now time.Time) bool {
	var s schedState
	data, err := os.ReadFile(schedPath(ws))
	if err != nil || json.Unmarshal(data, &s) != nil {
		return true
	}
	t, err := time.Parse(time.RFC3339, s.LastRun)
	return err != nil || now.Sub(t) >= every
}

// MarkRun records a completed run.
func MarkRun(ws string, now time.Time) {
	_ = os.MkdirAll(improveDir(ws), 0o755)
	b, _ := json.Marshal(schedState{LastRun: now.UTC().Format(time.RFC3339)})
	_ = os.WriteFile(schedPath(ws), b, 0o644)
}

// NextRun is when the next run becomes due (zero when due now or never run).
func NextRun(ws string, every time.Duration) time.Time {
	var s schedState
	data, err := os.ReadFile(schedPath(ws))
	if err != nil || json.Unmarshal(data, &s) != nil {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339, s.LastRun)
	if err != nil {
		return time.Time{}
	}
	return t.Add(every)
}

// Lock prevents two improvement runs from racing on the same workspace
// (cron + a manual run). A lock older than maxAge is considered stale.
func Lock(ws string, maxAge time.Duration) (unlock func(), err error) {
	_ = os.MkdirAll(improveDir(ws), 0o755)
	p := lockPath(ws)
	if fi, serr := os.Stat(p); serr == nil && time.Since(fi.ModTime()) > maxAge {
		_ = os.Remove(p)
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, fmt.Errorf("another improvement run is in progress (%s)", p)
	}
	_, _ = f.WriteString(strconv.Itoa(os.Getpid()))
	_ = f.Close()
	return func() { _ = os.Remove(p) }, nil
}
