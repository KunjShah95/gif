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

// Package coord is the attention layer: a coordinator delegates work to isolated
// task sessions instead of carrying every sub-conversation in its own context.
// Each task runs with fresh history, so the coordinator only sees a bounded
// <task-report>. State is persisted so a restart recovers without losing or
// double-delivering reports.
//
// The design scales from a single coordinator + a few workers to a small swarm
// (10-100 task units) by combining: configurable concurrency/queue limits, a
// task graph (dependencies/groups), and a typed mailbox (direct/team/broadcast)
// so agents can coordinate without dumping full transcripts into each other.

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

	// Graph / coordination metadata (optional; zero value preserves old behavior).
	ParentID  string   `json:"parent_id,omitempty"` // who spawned this task ("" = root/coordinator)
	Group     string   `json:"group,omitempty"`     // team/group label for routing and limits
	DependsOn []string `json:"depends_on,omitempty"`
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

// Limits bounds the coordinator. Zero values fall back to defaults.
type Limits struct {
	MaxParallel       int     // max running tasks globally
	MaxQueued         int     // max queued (not running) tasks
	MaxParallelPerGrp int     // max running tasks per group (0 = no per-group cap)
	MaxFanout         int     // max active children per parent (0 = no cap)
	MaxDepth          int     // max delegation depth (0 = no cap; 1 means root can spawn, children cannot)
	GlobalMaxUSD      float64 // total USD across all tasks (0 = off)
	GlobalMaxTurns    int     // total turns across all tasks (0 = off)
	MaxInbox          int     // max undelivered messages per recipient (0 = default)
	MaxBroadcast      int     // max recipients for a broadcast (0 = default)
}

const (
	DefaultMaxParallel  = 3
	DefaultMaxQueued    = 20
	DefaultMaxInbox     = 200
	DefaultMaxBroadcast = 200
)

func DefaultLimits() Limits {
	return Limits{MaxParallel: DefaultMaxParallel, MaxQueued: DefaultMaxQueued, MaxInbox: DefaultMaxInbox, MaxBroadcast: DefaultMaxBroadcast}
}

func (l Limits) withDefaults() Limits {
	d := DefaultLimits()
	if l.MaxParallel <= 0 {
		l.MaxParallel = d.MaxParallel
	}
	if l.MaxQueued <= 0 {
		l.MaxQueued = d.MaxQueued
	}
	if l.MaxInbox <= 0 {
		l.MaxInbox = d.MaxInbox
	}
	if l.MaxBroadcast <= 0 {
		l.MaxBroadcast = d.MaxBroadcast
	}
	return l
}

// Message is a typed coordination message between agents (or coordinator/root).
// It is persisted so restarts don't silently drop steering/state.
type Message struct {
	ID      string    `json:"id"`
	From    string    `json:"from,omitempty"`  // task ID or "coordinator"/"root"
	To      string    `json:"to"`              // task ID, "all", or "group:<name>"
	Topic   string    `json:"topic,omitempty"` // e.g. steer, info, question, answer, claim, artifact
	Kind    string    `json:"kind,omitempty"`  // direct|broadcast|request|reply
	ReplyTo string    `json:"reply_to,omitempty"`
	Body    string    `json:"body"`
	Created time.Time `json:"created"`
}

// Claim is an advisory ownership lock on a path/prefix to reduce write conflicts.
type Claim struct {
	ID      string    `json:"id"`
	TaskID  string    `json:"task_id,omitempty"`
	Owner   string    `json:"owner,omitempty"` // freeform (agent/task/group)
	Path    string    `json:"path"`            // file path or prefix
	Group   string    `json:"group,omitempty"`
	Created time.Time `json:"created"`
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
	MaxQueued       = 20 // kept for backward compat; prefer Limits.MaxQueued
	DefaultParallel = 3  // kept for backward compat; prefer Limits.MaxParallel
	reportHead      = 1800
	reportTail      = 900
)

// Manager owns the task table.
type Manager struct {
	mu        sync.Mutex
	path      string
	tasks     []*Task
	next      int
	nextMsg   int
	nextClaim int
	limits    Limits
	run       Runner
	cancels   map[string]context.CancelFunc
	inbox     map[string][]string // compat: flattened steering text per task
	messages  []Message           // typed message log (persisted)
	claims    []Claim
	mergeMu   sync.Mutex // serializes patch-apply operations (merge queue)
	wg        sync.WaitGroup
	ctx       context.Context
}

type persistedState struct {
	Tasks     []*Task   `json:"tasks"`
	Messages  []Message `json:"messages,omitempty"`
	Claims    []Claim   `json:"claims,omitempty"`
	Next      int       `json:"next,omitempty"`
	NextMsg   int       `json:"next_msg,omitempty"`
	NextClaim int       `json:"next_claim,omitempty"`
}

// New loads persisted state (if path != "") and recovers: tasks that were
// running when the process died become `interrupted`, never silently lost.
func New(ctx context.Context, path string, parallel int, run Runner) (*Manager, error) {
	l := DefaultLimits()
	if parallel > 0 {
		l.MaxParallel = parallel
	}
	return NewWithLimits(ctx, path, l, run)
}

// NewWithLimits is New with explicit scaling limits.
func NewWithLimits(ctx context.Context, path string, limits Limits, run Runner) (*Manager, error) {
	limits = limits.withDefaults()
	m := &Manager{path: path, limits: limits, run: run, cancels: map[string]context.CancelFunc{}, inbox: map[string][]string{}, ctx: ctx}
	if path != "" {
		if data, err := os.ReadFile(path); err == nil && len(data) > 0 {
			// Backward compat: old state was a bare []*Task array.
			var tasks []*Task
			if err := json.Unmarshal(data, &tasks); err == nil {
				m.tasks = tasks
			} else {
				var st persistedState
				if err := json.Unmarshal(data, &st); err != nil {
					return nil, fmt.Errorf("coord state %s: %w", path, err)
				}
				m.tasks = st.Tasks
				m.messages = st.Messages
				m.claims = st.Claims
				m.next = st.Next
				m.nextMsg = st.NextMsg
				m.nextClaim = st.NextClaim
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
			for _, msg := range m.messages {
				var n int
				fmt.Sscanf(msg.ID, "m%d", &n)
				if n > m.nextMsg {
					m.nextMsg = n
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
	st := persistedState{Tasks: m.tasks, Messages: m.messages, Claims: m.claims, Next: m.next, NextMsg: m.nextMsg, NextClaim: m.nextClaim}
	data, _ := json.MarshalIndent(st, "", " ")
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

func (m *Manager) countRunningInGroupLocked(group string) int {
	if group == "" {
		return 0
	}
	n := 0
	for _, t := range m.tasks {
		if t.Status == Running && t.Group == group {
			n++
		}
	}
	return n
}

func (m *Manager) activeChildrenLocked(parentID string) int {
	n := 0
	for _, t := range m.tasks {
		if t.ParentID == parentID && (t.Status == Queued || t.Status == Running) {
			n++
		}
	}
	return n
}

func (m *Manager) depsSatisfiedLocked(t *Task) (ready bool, blockReason string) {
	if len(t.DependsOn) == 0 {
		return true, ""
	}
	for _, dep := range t.DependsOn {
		d := m.byIDLocked(dep)
		if d == nil {
			return false, fmt.Sprintf("dependency %s not found", dep)
		}
		switch d.Status {
		case Done:
			continue
		case Failed, Cancelled, Interrupted, Partial:
			return false, fmt.Sprintf("dependency %s is %s", dep, d.Status)
		default: // queued/running
			return false, ""
		}
	}
	return true, ""
}

// Create enqueues a task. It fails when the queue is full.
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
	return m.CreateSpec(TaskSpec{Title: title, Brief: brief, Agent: agent, Isolate: isolate, Budget: b})
}

// TaskSpec describes a task to create.
type TaskSpec struct {
	Title     string
	Brief     string
	Agent     string
	Isolate   bool
	Budget    Budget
	ParentID  string
	Group     string
	DependsOn []string
}

// CreateSpec enqueues a task with full coordination metadata.
func (m *Manager) CreateSpec(spec TaskSpec) (Task, error) {
	if err := spec.Budget.validate(); err != nil {
		return Task{}, err
	}
	if strings.TrimSpace(spec.Brief) == "" {
		return Task{}, fmt.Errorf("task needs a brief: a self-contained description (the task session cannot see your conversation)")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.countLocked(Queued) >= m.limits.MaxQueued {
		return Task{}, fmt.Errorf("queue is full (%d waiting); wait for tasks to finish or cancel some", m.limits.MaxQueued)
	}
	if spec.ParentID != "" && m.byIDLocked(spec.ParentID) == nil {
		return Task{}, fmt.Errorf("parent task %s not found", spec.ParentID)
	}
	if m.limits.MaxFanout > 0 && spec.ParentID != "" && m.activeChildrenLocked(spec.ParentID) >= m.limits.MaxFanout {
		return Task{}, fmt.Errorf("parent %s already has %d active children (max_fanout=%d)", spec.ParentID, m.activeChildrenLocked(spec.ParentID), m.limits.MaxFanout)
	}
	if m.limits.MaxDepth > 0 && spec.ParentID != "" {
		depth := m.depthLocked(spec.ParentID) + 1
		if depth > m.limits.MaxDepth {
			return Task{}, fmt.Errorf("delegation depth %d exceeds max_depth=%d", depth, m.limits.MaxDepth)
		}
	}
	// Validate deps exist.
	for _, dep := range spec.DependsOn {
		if m.byIDLocked(dep) == nil {
			return Task{}, fmt.Errorf("dependency %s not found", dep)
		}
	}
	m.next++
	title := spec.Title
	if title == "" {
		title = firstWords(spec.Brief, 8)
	}
	t := &Task{
		ID: spec.nextID(m.next), Title: title, Brief: spec.Brief, Agent: spec.Agent, Isolate: spec.Isolate,
		MaxTurns: spec.Budget.MaxTurns, MaxUSD: spec.Budget.MaxUSD, Status: Queued, Created: time.Now(),
		ParentID: spec.ParentID, Group: spec.Group, DependsOn: append([]string(nil), spec.DependsOn...),
	}
	// keep deterministic IDs as tN (spec.nextID just returns tN today)
	_ = spec
	t.ID = fmt.Sprintf("t%d", m.next)
	m.tasks = append(m.tasks, t)
	m.saveLocked()
	m.pumpLocked()
	return *t, nil
}

func (TaskSpec) nextID(n int) string { return fmt.Sprintf("t%d", n) }

func (m *Manager) depthLocked(id string) int {
	depth := 0
	for id != "" {
		t := m.byIDLocked(id)
		if t == nil || t.ParentID == "" {
			break
		}
		depth++
		id = t.ParentID
		if depth > 1000 {
			break
		}
	}
	return depth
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
		if m.countLocked(Running) >= m.limits.MaxParallel {
			return
		}
		if t.Status != Queued {
			continue
		}
		ready, blockReason := m.depsSatisfiedLocked(t)
		if !ready {
			if blockReason != "" {
				// Dependency can never be satisfied: fail fast with an explicit reason.
				t.Status, t.Error, t.Finished = Failed, blockReason, time.Now()
				m.saveLocked()
			}
			continue
		}
		if m.limits.MaxParallelPerGrp > 0 && t.Group != "" && m.countRunningInGroupLocked(t.Group) >= m.limits.MaxParallelPerGrp {
			continue
		}
		// Global budget guard: if already exhausted, fail queued tasks deterministically.
		if m.limits.GlobalMaxTurns > 0 && m.totalSpentTurnsLocked() >= m.limits.GlobalMaxTurns {
			t.Status, t.Error, t.Finished = Failed, fmt.Sprintf("global turn budget exhausted (%d/%d)", m.totalSpentTurnsLocked(), m.limits.GlobalMaxTurns), time.Now()
			m.saveLocked()
			continue
		}
		if m.limits.GlobalMaxUSD > 0 && m.totalSpentUSDLocked() >= m.limits.GlobalMaxUSD {
			t.Status, t.Error, t.Finished = Failed, fmt.Sprintf("global USD budget exhausted ($%.4f/$%.4f)", m.totalSpentUSDLocked(), m.limits.GlobalMaxUSD), time.Now()
			m.saveLocked()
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
				m.pumpLocked()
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
		body = body[:reportHead] + fmt.Sprintf("\n...[omitted %d chars]...\n", len(body)-reportHead-reportTail) + body[len(body)-reportTail:]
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

// Ledger is a compact index of every task: the coordinator keeps global
// awareness without holding any task's transcript.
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
		if t.Group != "" {
			if meta != "" {
				meta += " · "
			}
			meta += "group " + t.Group
		}
		if len(t.DependsOn) > 0 {
			if meta != "" {
				meta += " · "
			}
			meta += "deps " + strings.Join(t.DependsOn, ",")
		}
		if meta != "" {
			meta = " · " + meta
		}
		line := fmt.Sprintf("- %s [%s%s%s] %s\n", t.ID, t.Status, progressText(t), meta, truncate(t.Title, 70))
		if b.Len()+len(line) > 2000 {
			b.WriteString("- ...older tasks omitted (use task_list/task_summary)\n")
			break
		}
		b.WriteString(line)
	}
	return strings.TrimRight(b.String(), "\n")
}

// Summary is a compact, scale-friendly view for large swarms.
func (m *Manager) Summary() string {
	ts := m.List()
	if len(ts) == 0 {
		return "no tasks"
	}
	counts := map[Status]int{}
	groups := map[string]map[Status]int{}
	blocked := 0
	for _, t := range ts {
		counts[t.Status]++
		g := t.Group
		if g == "" {
			g = "(ungrouped)"
		}
		if groups[g] == nil {
			groups[g] = map[Status]int{}
		}
		groups[g][t.Status]++
		if t.Status == Queued && len(t.DependsOn) > 0 {
			blocked++
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "tasks: %d total (queued=%d running=%d done=%d partial=%d failed=%d cancelled=%d interrupted=%d)",
		len(ts), counts[Queued], counts[Running], counts[Done], counts[Partial], counts[Failed], counts[Cancelled], counts[Interrupted])
	if blocked > 0 {
		fmt.Fprintf(&b, " · %d queued with deps", blocked)
	}
	b.WriteString("\n" + m.BudgetSummary())
	if len(groups) > 1 || (len(groups) == 1 && groups["(ungrouped)"] == nil) {
		b.WriteString("\nby group:")
		keys := make([]string, 0, len(groups))
		for k := range groups {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, g := range keys {
			c := groups[g]
			fmt.Fprintf(&b, "\n- %s: queued=%d running=%d done=%d partial=%d failed=%d", g, c[Queued], c[Running], c[Done], c[Partial], c[Failed])
		}
	}
	return b.String()
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "�?�"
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

func (m *Manager) totalSpentTurnsLocked() int {
	n := 0
	for _, t := range m.tasks {
		n += t.SpentTurns
	}
	return n
}

func (m *Manager) totalSpentUSDLocked() float64 {
	var n float64
	for _, t := range m.tasks {
		n += t.SpentUSD
	}
	return n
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
	m.mu.Lock()
	lim := m.limits
	m.mu.Unlock()
	if lim.GlobalMaxTurns > 0 {
		s += fmt.Sprintf("; global turn cap %d", lim.GlobalMaxTurns)
	}
	if lim.GlobalMaxUSD > 0 {
		s += fmt.Sprintf("; global USD cap $%.4f", lim.GlobalMaxUSD)
	}
	s += fmt.Sprintf("; limits parallel=%d queue=%d", lim.MaxParallel, lim.MaxQueued)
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
// (Compat wrapper around SendMessage.)
func (m *Manager) Message(id, text string) error {
	_, err := m.SendMessage(Message{From: "coordinator", To: id, Topic: "steer", Kind: "direct", Body: text})
	return err
}

// SendMessage delivers a typed message. Supported targets: a task ID, "group:<name>",
// or "all". Broadcasts are fanned out to matching queued/running tasks as inbox
// entries (and recorded once in the message log).
func (m *Manager) SendMessage(msg Message) (Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	msg.Body = strings.TrimSpace(msg.Body)
	if msg.Body == "" {
		return Message{}, fmt.Errorf("message is empty")
	}
	if msg.From == "" {
		msg.From = "coordinator"
	}
	if msg.Topic == "" {
		msg.Topic = "info"
	}
	if msg.Kind == "" {
		if strings.HasPrefix(msg.To, "group:") || msg.To == "all" {
			msg.Kind = "broadcast"
		} else {
			msg.Kind = "direct"
		}
	}
	targets, err := m.resolveTargetsLocked(msg.To)
	if err != nil {
		return Message{}, err
	}
	if len(targets) == 0 {
		return Message{}, fmt.Errorf("no recipients for %s", msg.To)
	}
	if len(targets) > m.limits.MaxBroadcast {
		return Message{}, fmt.Errorf("broadcast to %d recipients exceeds max_broadcast=%d; narrow the target", len(targets), m.limits.MaxBroadcast)
	}
	m.nextMsg++
	msg.ID = fmt.Sprintf("m%d", m.nextMsg)
	msg.Created = time.Now()
	m.messages = append(m.messages, msg)
	// cap message log (keep last 2000)
	if len(m.messages) > 2000 {
		m.messages = append([]Message(nil), m.messages[len(m.messages)-2000:]...)
	}
	text := formatInboxMessage(msg)
	for _, id := range targets {
		// keep only the latest MaxInbox messages per recipient
		q := append(m.inbox[id], text)
		if len(q) > m.limits.MaxInbox {
			q = append([]string(nil), q[len(q)-m.limits.MaxInbox:]...)
		}
		m.inbox[id] = q
	}
	m.saveLocked()
	return msg, nil
}

func (m *Manager) resolveTargetsLocked(to string) ([]string, error) {
	to = strings.TrimSpace(to)
	if to == "" {
		return nil, fmt.Errorf("message target is required")
	}
	if to == "all" {
		var out []string
		for _, t := range m.tasks {
			if t.Status == Queued || t.Status == Running {
				out = append(out, t.ID)
			}
		}
		sort.Strings(out)
		return out, nil
	}
	if strings.HasPrefix(to, "group:") {
		group := strings.TrimPrefix(to, "group:")
		var out []string
		for _, t := range m.tasks {
			if t.Group == group && (t.Status == Queued || t.Status == Running) {
				out = append(out, t.ID)
			}
		}
		sort.Strings(out)
		if len(out) == 0 {
			return nil, fmt.Errorf("no queued/running tasks in group %q", group)
		}
		return out, nil
	}
	t := m.byIDLocked(to)
	if t == nil {
		return nil, fmt.Errorf("no task %s", to)
	}
	if t.Status != Running && t.Status != Queued {
		return nil, fmt.Errorf("task %s is %s; only queued or running tasks can be messaged (use task_retry to start it again)", to, t.Status)
	}
	return []string{to}, nil
}

func formatInboxMessage(msg Message) string {
	prefix := fmt.Sprintf("[%s from %s", msg.Topic, msg.From)
	if msg.Kind != "" && msg.Kind != "direct" {
		prefix += " " + msg.Kind
	}
	if msg.ReplyTo != "" {
		prefix += " reply_to=" + msg.ReplyTo
	}
	prefix += "] "
	return prefix + msg.Body
}

// TakeMessages drains a task's steering queue.
func (m *Manager) TakeMessages(id string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := m.inbox[id]
	delete(m.inbox, id)
	return out
}

// InboxLen returns the number of queued messages for a task.
func (m *Manager) InboxLen(id string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.inbox[id])
}

// Messages returns a copy of the message log (optionally filtered).
// Limits returns the manager limits.
func (m *Manager) Limits() Limits {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.limits
}

func (m *Manager) Messages(to string, limit int) []Message {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Message
	for _, msg := range m.messages {
		if to != "" && msg.To != to {
			continue
		}
		out = append(out, msg)
	}
	if limit > 0 && len(out) > limit {
		out = append([]Message(nil), out[len(out)-limit:]...)
	}
	return out
}

func normalizeClaimPath(p string) string {
	p = strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
	p = strings.TrimPrefix(p, "./")
	return strings.Trim(p, "/")
}

func pathsOverlap(a, b string) bool {
	a, b = normalizeClaimPath(a), normalizeClaimPath(b)
	if a == "" || b == "" {
		return false
	}
	return a == b || strings.HasPrefix(a+"/", b+"/") || strings.HasPrefix(b+"/", a+"/")
}

// ClaimPaths records advisory ownership claims for paths/prefixes. It returns conflicts with existing claims.
func (m *Manager) ClaimPaths(taskID, owner, group string, paths []string) ([]Claim, []string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if owner == "" {
		owner = taskID
	}
	var conflicts []string
	var added []Claim
	for _, p := range paths {
		p = normalizeClaimPath(p)
		if p == "" {
			continue
		}
		for _, c := range m.claims {
			if c.Owner == owner || (taskID != "" && c.TaskID == taskID) {
				continue
			}
			if pathsOverlap(c.Path, p) {
				conflicts = append(conflicts, fmt.Sprintf("%s claimed by %s (%s)", p, c.Owner, c.Path))
			}
		}
		dup := false
		for _, c := range m.claims {
			if c.Path == p && (c.Owner == owner || c.TaskID == taskID) {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		m.nextClaim++
		cl := Claim{ID: fmt.Sprintf("c%d", m.nextClaim), TaskID: taskID, Owner: owner, Group: group, Path: p, Created: time.Now()}
		m.claims = append(m.claims, cl)
		added = append(added, cl)
	}
	if len(added) > 0 {
		m.saveLocked()
	}
	return added, conflicts, nil
}

// ReleaseClaims removes claims by owner or task ID.
func (m *Manager) ReleaseClaims(ownerOrTask string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	kept := m.claims[:0]
	for _, c := range m.claims {
		if c.Owner == ownerOrTask || c.TaskID == ownerOrTask || c.ID == ownerOrTask {
			n++
			continue
		}
		kept = append(kept, c)
	}
	m.claims = kept
	if n > 0 {
		m.saveLocked()
	}
	return n
}

// Claims returns a copy of active claims.
func (m *Manager) Claims() []Claim {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Claim, len(m.claims))
	copy(out, m.claims)
	return out
}

// ClaimConflicts returns conflicts for paths against existing claims (excluding owner/task).
func (m *Manager) ClaimConflicts(taskID, owner string, paths []string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var conflicts []string
	for _, p := range paths {
		p = normalizeClaimPath(p)
		for _, c := range m.claims {
			if c.Owner == owner || (taskID != "" && c.TaskID == taskID) {
				continue
			}
			if pathsOverlap(c.Path, p) {
				conflicts = append(conflicts, fmt.Sprintf("%s conflicts with %s (%s)", p, c.Owner, c.Path))
			}
		}
	}
	sort.Strings(conflicts)
	return conflicts
}

// PatchConflicts returns other unapplied isolated tasks whose patches overlap files in task id.
func (m *Manager) PatchConflicts(id string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.byIDLocked(id)
	if t == nil {
		return nil
	}
	mine := map[string]bool{}
	for _, f := range t.Files {
		mine[f] = true
	}
	var out []string
	for _, o := range m.tasks {
		if o.ID == id || !o.Isolate || o.Patch == "" || o.Applied || o.Status == Cancelled || o.Status == Failed {
			continue
		}
		var shared []string
		for _, f := range o.Files {
			if mine[f] {
				shared = append(shared, f)
			}
		}
		if len(shared) > 0 {
			out = append(out, fmt.Sprintf("%s (%s) overlaps on %s", o.ID, o.Status, strings.Join(shared, ", ")))
		}
	}
	sort.Strings(out)
	return out
}

// BeginMerge serializes patch application across concurrent tasks.
func (m *Manager) BeginMerge() func() {
	m.mergeMu.Lock()
	return func() { m.mergeMu.Unlock() }
}

func budgetText(t Task) string {
	var segs []string
	if t.MaxTurns > 0 || t.SpentTurns > 0 {
		lim := "∞"
		if t.MaxTurns > 0 {
			lim = fmt.Sprint(t.MaxTurns)
		}
		segs = append(segs, fmt.Sprintf("%d/%s turns", t.SpentTurns, lim))
	}
	if t.MaxUSD > 0 || t.SpentUSD > 0 {
		lim := "∞"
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
	return strings.Join(segs, " · ")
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
