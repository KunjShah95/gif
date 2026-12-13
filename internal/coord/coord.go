// Package coord is the attention layer from the MiniMax Code report (§4): a
// coordinator model delegates work to isolated task sessions instead of
// carrying every sub-conversation in its own context. Each task runs with a
// fresh history, so the coordinator only sees a bounded <task-report>; a
// small ledger keeps all tasks visible; a FIFO queue bounds concurrency;
// state is persisted so a restart recovers without losing or double-
// delivering reports.
package coord

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type Status string

const (
	Queued      Status = "queued"
	Running     Status = "running"
	Done        Status = "done"
	Partial     Status = "partial" // stopped by a budget (turns/USD); reason in Error/report, retryable
	Failed      Status = "failed"
	Cancelled   Status = "cancelled"
	Interrupted Status = "interrupted" // process died mid-run; can be re-queued
)

func (s Status) Terminal() bool {
	return s == Done || s == Partial || s == Failed || s == Cancelled || s == Interrupted
}

// Task is one delegated unit of work.
type Task struct {
	ID         string    `json:"id"`
	Title      string    `json:"title"`
	Brief      string    `json:"brief"`
	Agent      string    `json:"agent,omitempty"` // named subagent definition, if any
	Status     Status    `json:"status"`
	Report     string    `json:"report,omitempty"`
	Error      string    `json:"error,omitempty"`
	Delivered  bool      `json:"delivered"` // watermark: the coordinator has seen the report
	Reviewed   bool      `json:"reviewed,omitempty"`
	Isolate    bool      `json:"isolate,omitempty"` // ran in its own git worktree
	Patch      string    `json:"patch,omitempty"`   // the worktree's changes, for task_apply
	Files      []string  `json:"files,omitempty"`   // files the patch touches
	Applied    bool      `json:"applied,omitempty"`
	RunID      string    `json:"run_id,omitempty"`      // transcript run the attempts append to (.gif/runs/<id>)
	Worktree   string    `json:"worktree,omitempty"`    // isolated worktree dir, kept while a killed attempt may resume in it
	MaxTurns   int       `json:"max_turns,omitempty"`   // per-task turn budget, cumulative across retries (0 = coordinator default)
	MaxUSD     float64   `json:"max_usd,omitempty"`     // per-task USD budget, cumulative across retries (0 = coordinator default/off)
	SpentTurns int       `json:"spent_turns,omitempty"` // turns spent across all attempts
	SpentUSD   float64   `json:"spent_usd,omitempty"`   // estimated USD spent across all attempts
	Attempts   int       `json:"attempts,omitempty"`    // how many times the task has started
	Progress   Progress  `json:"progress,omitempty"`
	Created    time.Time `json:"created"`
	Finished   time.Time `json:"finished,omitempty"`
}

// Progress is a running task's live state, shown in the ledger.
type Progress struct {
	Turn     int    `json:"turn,omitempty"`
	LastTool string `json:"last_tool,omitempty"`
	Checker  string `json:"checker,omitempty"` // "", "passing", "failing"
}

// Budget is a per-task spending cap. A zero field means "no per-task limit"
// (the coordinator's own defaults apply for that attempt).
type Budget struct {
	MaxTurns int
	MaxUSD   float64
}

func (b Budget) validate() error {
	if b.MaxTurns < 0 || b.MaxUSD < 0 {
		return fmt.Errorf("task budgets must be >= 0 (got max_turns=%d max_usd=%.4f)", b.MaxTurns, b.MaxUSD)
	}
	return nil
}

// ErrPartial marks a task that stopped early on a budget (or similar ceiling)
// with its work so far intact: the task ends `partial`, not `failed`, and the
// reason is recorded. Build one with NewPartial.
var ErrPartial = errors.New("task partial")

type partialError struct{ reason string }

func (e *partialError) Error() string   { return e.reason }
func (e *partialError) Is(t error) bool { return t == ErrPartial }
func NewPartial(reason string) error {
	if strings.TrimSpace(reason) == "" {
		reason = "partial handoff (budget exhausted)"
	}
	return &partialError{reason: reason}
}

// PartialReason extracts the reason from an error built by NewPartial.
func PartialReason(err error) (string, bool) {
	var pe *partialError
	if errors.As(err, &pe) {
		return pe.reason, true
	}
	return "", false
}

// Runner executes a brief in a fresh session and returns its final report.
type Runner func(ctx context.Context, t Task) (string, error)

const (
	MaxQueued       = 20
	DefaultParallel = 3
	reportHead      = 1800
	reportTail      = 900
)

// Manager owns the task table.
type Manager struct {
	mu       sync.Mutex
	path     string
	tasks    []*Task
	next     int
	parallel int
	run      Runner
	cancels  map[string]context.CancelFunc
	inbox    map[string][]string
	wg       sync.WaitGroup
	ctx      context.Context
}

// New loads persisted state (if path != "") and recovers: tasks that were
// running when the process died become `interrupted`, never silently lost.
func New(ctx context.Context, path string, parallel int, run Runner) (*Manager, error) {
	if parallel <= 0 {
		parallel = DefaultParallel
	}
	m := &Manager{path: path, parallel: parallel, run: run, cancels: map[string]context.CancelFunc{}, inbox: map[string][]string{}, ctx: ctx}
	if path != "" {
		if data, err := os.ReadFile(path); err == nil {
			if err := json.Unmarshal(data, &m.tasks); err != nil {
				return nil, fmt.Errorf("coord state %s: %w", path, err)
			}
			for _, t := range m.tasks {
				if t.Status == Running || t.Status == Queued {
					t.Status = Interrupted
					t.Error = "interrupted by restart; re-queue with task_retry"
					t.Finished = time.Now()
				}
				var n int
				fmt.Sscanf(t.ID, "t%d", &n)
				if n > m.next {
					m.next = n
				}
			}
		}
	}
	return m, nil
}

func (m *Manager) saveLocked() {
	if m.path == "" {
		return
	}
	data, _ := json.MarshalIndent(m.tasks, "", " ")
	_ = os.MkdirAll(filepath.Dir(m.path), 0o755)
	tmp := m.path + ".tmp"
	if os.WriteFile(tmp, data, 0o644) == nil {
		_ = os.Rename(tmp, m.path)
	}
}

func (m *Manager) countLocked(s Status) int {
	n := 0
	for _, t := range m.tasks {
		if t.Status == s {
			n++
		}
	}
	return n
}

// Create enqueues a task. It fails when 20 tasks are already waiting.
func (m *Manager) Create(title, brief string) (Task, error) { return m.CreateAgent(title, brief, "") }

// CreateAgent is Create for a named subagent.
func (m *Manager) CreateAgent(title, brief, agent string) (Task, error) {
	return m.CreateOpts(title, brief, agent, false)
}

// CreateOpts is the full constructor; isolate runs the task in its own git
// worktree (see SetPatch / ApplyMark).
func (m *Manager) CreateOpts(title, brief, agent string, isolate bool) (Task, error) {
	return m.CreateBudget(title, brief, agent, isolate, Budget{})
}

// CreateBudget is CreateOpts with a per-task budget (max_turns / max_usd).
// Budgets are cumulative across retries unless a retry supplies a new limit.
func (m *Manager) CreateBudget(title, brief, agent string, isolate bool, b Budget) (Task, error) {
	if err := b.validate(); err != nil {
		return Task{}, err
	}
	if strings.TrimSpace(brief) == "" {
		return Task{}, fmt.Errorf("task needs a brief: a self-contained description (the task session cannot see your conversation)")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.countLocked(Queued) >= MaxQueued {
		return Task{}, fmt.Errorf("queue is full (%d waiting); wait for tasks to finish or cancel some", MaxQueued)
	}
	m.next++
	if title == "" {
		title = firstWords(brief, 8)
	}
	t := &Task{ID: fmt.Sprintf("t%d", m.next), Title: title, Brief: brief, Agent: agent, Isolate: isolate, MaxTurns: b.MaxTurns, MaxUSD: b.MaxUSD, Status: Queued, Created: time.Now()}
	m.tasks = append(m.tasks, t)
	m.saveLocked()
	m.pumpLocked()
	return *t, nil
}

func firstWords(s string, n int) string {
	f := strings.Fields(s)
	if len(f) > n {
		f = f[:n]
	}
	return strings.Join(f, " ")
}

// pumpLocked starts queued tasks (FIFO) up to the concurrency limit.
func (m *Manager) pumpLocked() {
	for _, t := range m.tasks {
		if m.countLocked(Running) >= m.parallel {
			return
		}
		if t.Status != Queued {
			continue
		}
		t.Status = Running
		t.Attempts++
		ctx, cancel := context.WithCancel(m.ctx)
		m.cancels[t.ID] = cancel
		m.wg.Add(1)
		snap := *t
		go func() {
			defer m.wg.Done()
			rep, err := m.run(ctx, snap)
			m.mu.Lock()
			defer m.mu.Unlock()
			delete(m.cancels, snap.ID)
			cur := m.byIDLocked(snap.ID)
			if cur == nil || cur.Status == Cancelled {
				return
			}
			cur.Finished = time.Now()
			cur.Report = rep
			if reason, ok := PartialReason(err); ok {
				cur.Status, cur.Error = Partial, reason
			} else if err != nil {
				cur.Status, cur.Error = Failed, err.Error()
			} else {
				cur.Status = Done
			}
			m.saveLocked()
			m.pumpLocked()
		}()
	}
	m.saveLocked()
}

func (m *Manager) byIDLocked(id string) *Task {
	for _, t := range m.tasks {
		if t.ID == id {
			return t
		}
	}
	return nil
}

// Get returns a snapshot of one task.
func (m *Manager) Get(id string) (Task, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t := m.byIDLocked(id); t != nil {
		return *t, true
	}
	return Task{}, false
}

// List returns all tasks in creation order.
func (m *Manager) List() []Task {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Task, len(m.tasks))
	for i, t := range m.tasks {
		out[i] = *t
	}
	return out
}

// Cancel stops a queued or running task (selective interruption: other
// tasks are untouched).
func (m *Manager) Cancel(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.byIDLocked(id)
	if t == nil {
		return fmt.Errorf("no task %s", id)
	}
	if t.Status.Terminal() {
		return fmt.Errorf("task %s already %s", id, t.Status)
	}
	if c := m.cancels[id]; c != nil {
		c()
	}
	t.Status, t.Finished = Cancelled, time.Now()
	m.saveLocked()
	m.pumpLocked()
	return nil
}

// Retry re-queues a failed/interrupted/cancelled/partial task. The retry
// resumes from the task's saved transcript and keeps its cumulative spend.
func (m *Manager) Retry(id string) error { return m.RetryWithBudget(id, Budget{}) }

// RetryWithBudget is Retry with new limits: a supplied (non-zero) limit
// replaces the old one and resets that budget's spent counter, i.e. it is a
// fresh allowance. Fields left zero keep their limit and cumulative spend.
func (m *Manager) RetryWithBudget(id string, b Budget) error {
	if err := b.validate(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.byIDLocked(id)
	if t == nil {
		return fmt.Errorf("no task %s", id)
	}
	if !t.Status.Terminal() || t.Status == Done {
		return fmt.Errorf("task %s is %s; only failed, cancelled, interrupted or partial tasks can be retried", id, t.Status)
	}
	t.Status, t.Error, t.Report, t.Delivered = Queued, "", "", false
	if b.MaxTurns > 0 {
		t.MaxTurns, t.SpentTurns = b.MaxTurns, 0
	}
	if b.MaxUSD > 0 {
		t.MaxUSD, t.SpentUSD = b.MaxUSD, 0
	}
	m.pumpLocked()
	return nil
}

// Wait blocks until the task is terminal, or ctx ends.
func (m *Manager) Wait(ctx context.Context, id string) (Task, error) {
	for {
		t, ok := m.Get(id)
		if !ok {
			return Task{}, fmt.Errorf("no task %s", id)
		}
		if t.Status.Terminal() {
			return t, nil
		}
		select {
		case <-ctx.Done():
			return t, ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// Drain waits for all running goroutines (tests, shutdown).
func (m *Manager) Drain() { m.wg.Wait() }

// Pending returns finished-but-undelivered tasks and marks them delivered:
// reports are handed to the coordinator exactly once, even across restarts.
func (m *Manager) Pending() []Task {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Task
	for _, t := range m.tasks {
		if t.Status.Terminal() && !t.Delivered {
			t.Delivered = true
			out = append(out, *t)
		}
	}
	if len(out) > 0 {
		m.saveLocked()
	}
	return out
}

// FormatReport renders the bounded <task-report> the coordinator sees.
// Long reports keep their head and tail (the conclusion is usually at the end).
func FormatReport(t Task) string {
	body := t.Report
	switch {
	case t.Status == Partial && t.Error != "":
		body = strings.TrimSpace("partial: " + t.Error + "\n" + body)
	case t.Error != "":
		body = strings.TrimSpace(body + "\nerror: " + t.Error)
	}
	if s := budgetText(t); s != "" {
		body = strings.TrimSpace(body + "\n" + s)
	}
	if len(body) > reportHead+reportTail {
		body = body[:reportHead] + fmt.Sprintf("\n…[%d chars omitted]…\n", len(body)-reportHead-reportTail) + body[len(body)-reportTail:]
	}
	return fmt.Sprintf("<task-report id=%q title=%q status=%q>\n%s\n</task-report>", t.ID, t.Title, t.Status, strings.TrimSpace(body))
}

// MergeReports renders several finished tasks as one block, so N completions
// cost the coordinator one turn rather than N.
func MergeReports(ts []Task) string {
	parts := make([]string, len(ts))
	for i, t := range ts {
		parts[i] = FormatReport(t)
	}
	return strings.Join(parts, "\n")
}

// Ledger is a compact index of every task (≤ ~500 tokens): the coordinator
// keeps global awareness without holding any task's transcript.
func (m *Manager) Ledger() string {
	ts := m.List()
	if len(ts) == 0 {
		return ""
	}
	sort.SliceStable(ts, func(i, j int) bool { return ts[i].Created.Before(ts[j].Created) })
	var b strings.Builder
	b.WriteString("Task ledger:\n")
	for _, t := range ts {
		meta := budgetText(t)
		if meta != "" {
			meta = " \u00b7 " + meta
		}
		line := fmt.Sprintf("- %s [%s%s%s] %s\n", t.ID, t.Status, progressText(t), meta, truncate(t.Title, 70))
		if b.Len()+len(line) > 2000 {
			b.WriteString("- …older tasks omitted (use task_list)\n")
			break
		}
		b.WriteString(line)
	}
	return strings.TrimRight(b.String(), "\n")
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// PatchFiles lists the paths a unified git diff touches.
func PatchFiles(patch string) []string {
	seen := map[string]bool{}
	var out []string
	for _, ln := range strings.Split(patch, "\n") {
		if !strings.HasPrefix(ln, "diff --git ") {
			continue
		}
		// diff --git a/x b/x
		f := strings.Fields(ln)
		if len(f) < 4 {
			continue
		}
		p := strings.TrimPrefix(f[len(f)-1], "b/")
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// SetPatch records an isolated task's patch and returns warnings for every
// other isolated task whose patch touches the same files (their patches will
// conflict when both are applied).
func (m *Manager) SetPatch(id, patch string) (files []string, warnings []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.byIDLocked(id)
	if t == nil {
		return nil, nil
	}
	t.Patch = patch
	t.Files = PatchFiles(patch)
	mine := map[string]bool{}
	for _, f := range t.Files {
		mine[f] = true
	}
	for _, o := range m.tasks {
		if o.ID == id || !o.Isolate || o.Status == Cancelled || o.Status == Failed {
			continue
		}
		var shared []string
		for _, f := range o.Files {
			if mine[f] {
				shared = append(shared, f)
			}
		}
		if len(shared) > 0 {
			warnings = append(warnings, fmt.Sprintf("%s also changes %s", o.ID, strings.Join(shared, ", ")))
		}
	}
	m.saveLocked()
	return t.Files, warnings
}

// MarkApplied records that a task's patch landed in the workspace.
func (m *Manager) MarkApplied(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t := m.byIDLocked(id); t != nil {
		t.Applied = true
		m.saveLocked()
	}
}

// LinkRun records the transcript run a task's attempts append to and persists
// it immediately, so a process killed mid-task leaves the ledger pointing at
// the resumable transcript.
func (m *Manager) LinkRun(id, runID string) {
	if runID == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if t := m.byIDLocked(id); t != nil {
		t.RunID = runID
		m.saveLocked()
	}
}

// SetWorktree records (or clears, with "") an isolated task's worktree dir
// and persists it before the agent runs in it.
func (m *Manager) SetWorktree(id, dir string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t := m.byIDLocked(id); t != nil {
		t.Worktree = dir
		m.saveLocked()
	}
}

// AddUsage adds one attempt's turn/cost spend to the task's cumulative totals
// and persists them (called per model turn, so a kill loses at most the turn
// in flight).
func (m *Manager) AddUsage(id string, turns int, usd float64) {
	if turns < 0 {
		turns = 0
	}
	if usd < 0 {
		usd = 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if t := m.byIDLocked(id); t != nil {
		t.SpentTurns += turns
		t.SpentUSD += usd
		m.saveLocked()
	}
}

// BudgetSummary is a coordinator-visible total: turns/USD spent across all
// tasks, plus the sum of any per-task caps that are set.
func (m *Manager) BudgetSummary() string {
	var spentUSD, capUSD float64
	var spentTurns, capTurns int
	for _, t := range m.List() {
		spentTurns += t.SpentTurns
		spentUSD += t.SpentUSD
		capTurns += t.MaxTurns
		capUSD += t.MaxUSD
	}
	s := fmt.Sprintf("budget: %d turn(s), $%.4f spent in total", spentTurns, spentUSD)
	if capTurns > 0 {
		s += fmt.Sprintf("; per-task turn caps sum to %d", capTurns)
	}
	if capUSD > 0 {
		s += fmt.Sprintf("; per-task USD caps sum to $%.4f", capUSD)
	}
	return s
}

// UpdateProgress mutates a task's live progress (not persisted until the next save).
func (m *Manager) UpdateProgress(id string, fn func(*Progress)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t := m.byIDLocked(id); t != nil {
		fn(&t.Progress)
	}
}

// Message queues a steering message for a running task; the task session
// reads it before its next model call. Other tasks are untouched.
func (m *Manager) Message(id, text string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.byIDLocked(id)
	switch {
	case t == nil:
		return fmt.Errorf("no task %s", id)
	case strings.TrimSpace(text) == "":
		return fmt.Errorf("message is empty")
	case t.Status != Running && t.Status != Queued:
		return fmt.Errorf("task %s is %s; only queued or running tasks can be steered (use task_retry to start it again)", id, t.Status)
	}
	m.inbox[id] = append(m.inbox[id], text)
	return nil
}

// TakeMessages drains a task's steering queue.
func (m *Manager) TakeMessages(id string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := m.inbox[id]
	delete(m.inbox, id)
	return out
}

// budgetText is the compact coordinator-visible spend/transcript summary for
// one task: spent/limit turns and USD, the linked transcript run id and the
// attempt count. Empty when the task has spent nothing and links nowhere.
func budgetText(t Task) string {
	var segs []string
	if t.MaxTurns > 0 || t.SpentTurns > 0 {
		lim := "\u221e"
		if t.MaxTurns > 0 {
			lim = fmt.Sprint(t.MaxTurns)
		}
		segs = append(segs, fmt.Sprintf("%d/%s turns", t.SpentTurns, lim))
	}
	if t.MaxUSD > 0 || t.SpentUSD > 0 {
		lim := "\u221e"
		if t.MaxUSD > 0 {
			lim = fmt.Sprintf("$%.4f", t.MaxUSD)
		}
		segs = append(segs, fmt.Sprintf("$%.4f/%s", t.SpentUSD, lim))
	}
	if len(segs) > 0 {
		segs = []string{"budget " + strings.Join(segs, ", ")}
	}
	if t.RunID != "" {
		segs = append(segs, "run "+t.RunID)
	}
	if t.Attempts > 0 {
		segs = append(segs, fmt.Sprintf("attempt %d", t.Attempts))
	}
	return strings.Join(segs, " \u00b7 ")
}

func progressText(t Task) string {
	if t.Status != Running || t.Progress.Turn == 0 {
		return ""
	}
	out := fmt.Sprintf(" turn %d", t.Progress.Turn)
	if t.Progress.LastTool != "" {
		out += ", last " + t.Progress.LastTool
	}
	if t.Progress.Checker != "" {
		out += ", checks " + t.Progress.Checker
	}
	return out
}
