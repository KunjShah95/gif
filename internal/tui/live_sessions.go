package tui

import (
	"context"
	"fmt"
	"github.com/KunjShah95/gif/internal/usage"
	"os"
	"os/exec"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// Concurrent live sessions. The Model's run fields always describe the
// foreground session; every other live session keeps its own snapshot in
// liveSess.state. Events from the harness arrive wrapped in SessionEventMsg
// carrying the session id: foreground events apply directly, background
// events are applied by swapping that session's snapshot in for the duration
// of one Update and swapping back out. Each session therefore has its own
// transcript, changes, counters, plan, queue and run, and runs in parallel.

// SessionEventMsg routes a harness message (EventMsg, DoneMsg, ApprovalMsg)
// to the live session that produced it.
type SessionEventMsg struct {
	Session string
	Msg     tea.Msg
}

// sessState is the per-session slice of Model.
type sessState struct {
	transcript   ScrollBox
	changes      ScrollBox
	running      bool
	turns        int
	maxTurns     int
	shownTurn    int
	tokensIn     int
	lastCtxIn    int
	usage        usage.Totals
	tokensOut    int
	toolCount    int
	checkpoints  int
	changeCount  int
	checksPass   int
	checksFail   int
	status       string
	task         string
	started      time.Time
	lastEvent    time.Time
	finished     time.Time
	cancel       context.CancelFunc
	final        string
	planSteps    []string
	planCurrent  int
	changedFiles []string
	diffAdd      int
	diffDel      int
	stream       string
	pendingQ     []string
	sessionNo    int
}

type liveSess struct {
	id     string
	name   string    // user-chosen label (/rename); empty = show the id
	root   string    // isolated git worktree dir; "" = the shared workspace
	state  sessState // valid only while the session is in the background
	unread bool      // finished in the background since you last looked
}

func (m *Model) captureState() sessState {
	return sessState{
		transcript: m.transcript, changes: m.changes, running: m.running, turns: m.turns,
		maxTurns: m.maxTurns, shownTurn: m.shownTurn, tokensIn: m.tokensIn, lastCtxIn: m.lastCtxIn, usage: m.usage,
		tokensOut: m.tokensOut, toolCount: m.toolCount, checkpoints: m.checkpoints,
		changeCount: m.changeCount, checksPass: m.checksPass, checksFail: m.checksFail,
		status: m.status, task: m.task, started: m.started, lastEvent: m.lastEvent,
		finished: m.finished, cancel: m.cancel, final: m.final, planSteps: m.planSteps,
		planCurrent: m.planCurrent, changedFiles: m.changedFiles, diffAdd: m.diffAdd,
		diffDel: m.diffDel, stream: m.stream, pendingQ: m.pendingQ, sessionNo: m.sessionNo,
	}
}

func (m *Model) applyState(s sessState) {
	m.transcript, m.changes, m.running, m.turns = s.transcript, s.changes, s.running, s.turns
	m.maxTurns, m.shownTurn, m.tokensIn, m.lastCtxIn = s.maxTurns, s.shownTurn, s.tokensIn, s.lastCtxIn
	m.usage = s.usage
	m.tokensOut, m.toolCount, m.checkpoints = s.tokensOut, s.toolCount, s.checkpoints
	m.changeCount, m.checksPass, m.checksFail = s.changeCount, s.checksPass, s.checksFail
	m.status, m.task, m.started, m.lastEvent = s.status, s.task, s.started, s.lastEvent
	m.finished, m.cancel, m.final, m.planSteps = s.finished, s.cancel, s.final, s.planSteps
	m.planCurrent, m.changedFiles, m.diffAdd, m.diffDel = s.planCurrent, s.changedFiles, s.diffAdd, s.diffDel
	m.stream, m.pendingQ, m.sessionNo = s.stream, s.pendingQ, s.sessionNo
}

func freshSessState(now time.Time) sessState {
	return sessState{
		transcript: NewScrollBox(true), changes: NewScrollBox(true),
		status: "idle", started: now, lastEvent: now, finished: now,
	}
}

// ensureLive makes sure session s1 exists (the screen's original session).
func (m *Model) ensureLive() {
	if len(m.live) == 0 {
		m.live = []*liveSess{{id: "s1"}}
		m.cur = 0
	}
}

func (m *Model) curSessID() string {
	m.ensureLive()
	return m.live[m.cur].id
}

func (m *Model) liveIndex(id string) int {
	for i, s := range m.live {
		if s.id == id {
			return i
		}
	}
	return -1
}

// switchLive brings live session i to the foreground.
func (m *Model) switchLive(i int) {
	m.ensureLive()
	if i < 0 || i >= len(m.live) {
		return
	}
	if i != m.cur {
		m.live[m.cur].state = m.captureState()
		m.applyState(m.live[i].state)
		m.cur = i
	}
	m.live[i].unread = false
	m.sessTab = 0
	m.tabs.Index = tabTranscript
	m.layout()
}

// newLiveSession opens another live session beside the current one.
func (m *Model) newLiveSession() tea.Cmd { return m.openLiveSession(false) }

// openLiveSession adds a live session; isolated=true gives it its own git
// worktree (via the hook set with EnableWorktrees) so parallel sessions
// cannot overwrite each other's files.
func (m *Model) openLiveSession(isolated bool) tea.Cmd {
	m.ensureLive()
	if len(m.live) >= 8 {
		return m.showToast("at most 8 live sessions", true)
	}
	n := len(m.live) + 1
	for m.liveIndex(fmt.Sprintf("s%d", n)) >= 0 {
		n++
	}
	id := fmt.Sprintf("s%d", n)
	root := ""
	if isolated {
		if m.wtCreate == nil {
			return m.showToast("worktree isolation needs a git repository with at least one commit", true)
		}
		dir, err := m.wtCreate(id)
		if err != nil {
			return m.showToast("worktree: "+truncate(err.Error(), 90), true)
		}
		root = dir
	}
	s := &liveSess{id: id, root: root, state: freshSessState(time.Now())}
	m.live = append(m.live, s)
	m.switchLive(len(m.live) - 1)
	m.focus = focusPrompt
	msg := "new session " + s.id + " (runs in parallel with the others)"
	if root != "" {
		msg = "new session " + s.id + " in its own git worktree"
	}
	return tea.Batch(m.prompt.Focus(), m.showToast(msg, false))
}

// closeLiveSession closes the foreground live session. The last one cannot be
// closed; a running session is cancelled first.
func (m *Model) closeLiveSession() tea.Cmd {
	m.ensureLive()
	if len(m.live) <= 1 {
		return m.showToast("cannot close the only live session", true)
	}
	if m.running && m.cancel != nil {
		m.cancel()
	}
	i := m.cur
	closedMsg := "closed session"
	if gone := m.live[i]; gone.root != "" && m.wtClose != nil {
		patch, err := m.wtClose(gone.id)
		switch {
		case err != nil:
			closedMsg = "closed " + gone.id + "; worktree cleanup: " + truncate(err.Error(), 70)
		case patch != "":
			closedMsg = "closed " + gone.id + "; its changes were saved to " + patch
		default:
			closedMsg = "closed " + gone.id + " (no changes in its worktree)"
		}
	}
	m.live = append(m.live[:i], m.live[i+1:]...)
	next := i
	if next >= len(m.live) {
		next = len(m.live) - 1
	}
	m.cur = next
	m.applyState(m.live[next].state)
	m.live[next].unread = false
	m.layout()
	return m.showToast(closedMsg, false)
}

// routeSessionMsg applies a harness message to the session that produced it.
func (m Model) routeSessionMsg(msg SessionEventMsg) (tea.Model, tea.Cmd) {
	m.ensureLive()
	idx := m.liveIndex(msg.Session)
	if msg.Session == "" || idx == m.cur {
		return m.Update(msg.Msg)
	}
	if idx < 0 {
		return m, nil // the session was closed while its run was finishing
	}
	// Background session: swap its snapshot in, apply, swap back out.
	fg := m.captureState()
	fgIdx := m.cur
	m.applyState(m.live[idx].state)
	m.cur = idx
	mm, cmd := m.Update(msg.Msg)
	m2 := mm.(Model)
	m2.live[idx].state = m2.captureState()
	if _, done := msg.Msg.(DoneMsg); done {
		m2.live[idx].unread = true
	}
	m2.applyState(fg)
	m2.cur = fgIdx
	return m2, cmd
}

// submitter returns the submit function bound to the foreground session.
func (m *Model) submitter() func(task string, images []string, plan bool) {
	if m.submitSess == nil {
		return m.submitFn
	}
	sess, fn := m.curSessID(), m.submitSess
	return func(task string, images []string, plan bool) { fn(sess, task, images, plan) }
}

// EnableSessions switches the screen to multi-session mode: submit and resume
// receive the id of the session they belong to.
func (m *Model) EnableSessions(submit func(sess, task string, images []string, plan bool), resume func(sess, id string) error) {
	m.submitSess = submit
	m.resumeSess = resume
	m.ensureLive()
}

// liveTabsView renders the live-session part of the tab rail.
func (m Model) liveTabsView() []string {
	var parts []string
	for i, s := range m.live {
		running, task := s.state.running, s.state.task
		if i == m.cur {
			running, task = m.running, m.task
		}
		icon := "●"
		if running {
			icon = "◐"
		} else if s.unread {
			icon = "✓"
		}
		label := s.id
		if s.name != "" {
			label = s.name
		}
		if s.root != "" {
			label = "⎇ " + label
		}
		if t := strings.TrimSpace(task); t != "" {
			label += " " + truncate(t, 16)
		}
		active := m.sessTab == 0 && i == m.cur
		text := " " + icon + " " + label + " "
		if active {
			parts = append(parts, lipgloss.NewStyle().Background(theme.SelBg).Foreground(theme.SelFg).Bold(true).Render(text))
		} else if s.unread {
			parts = append(parts, fg(theme.Success).Render(text))
		} else {
			parts = append(parts, fg(theme.Muted).Render(text))
		}
	}
	return parts
}

// resume loads a past run as conversation context for the foreground session.
func (m *Model) resume(id string) error {
	if m.resumeSess != nil {
		return m.resumeSess(m.curSessID(), id)
	}
	if m.resumeFn == nil {
		return fmt.Errorf("no run store in this screen")
	}
	return m.resumeFn(id)
}

// EnableWorktrees wires per-session git worktrees: create returns the
// isolated directory for a session id; close removes it and returns the path
// of a saved patch with the session's changes ("" when it changed nothing).
func (m *Model) EnableWorktrees(create func(sess string) (string, error), closeFn func(sess string) (string, error)) {
	m.wtCreate, m.wtClose = create, closeFn
}

// openWorkspacesDialog lists every live session with the directory it works
// in, its state and how many files it has changed.
func (m *Model) openWorkspacesDialog() {
	m.ensureLive()
	base := m.workspace
	if m.cmdState != nil && m.cmdState.Workspace != "" {
		base = m.cmdState.Workspace
	}
	var lines []string
	for i, s := range m.live {
		running, files, task := s.state.running, len(s.state.changedFiles), s.state.task
		if i == m.cur {
			running, files, task = m.running, len(m.changedFiles), m.task
		}
		state := "idle"
		if running {
			state = "running"
		} else if s.unread {
			state = "finished"
		}
		where := orDash(base) + "  (shared workspace)"
		if s.root != "" {
			where = s.root + "  (isolated git worktree)"
		}
		mark := " "
		if i == m.cur {
			mark = "▸"
		}
		lines = append(lines,
			fg(theme.Accent).Render(mark+" "+s.id)+fg(theme.Muted).Render(fmt.Sprintf("  %s · %d changed file(s)", state, files)),
			fg(theme.Text).Render("    "+where))
		if strings.TrimSpace(task) != "" {
			lines = append(lines, fg(theme.Faint).Render("    task: "+truncate(task, 70)))
		}
	}
	if len(m.live) == 1 {
		lines = append(lines, "", fg(theme.Faint).Render("ctrl+x n: another parallel session · ctrl+x v: one in its own git worktree"))
	}
	m.dlg = &textDialog{title: "Workspaces", lines: lines}
}

// --- External editor for the prompt ---

type editorDoneMsg struct {
	text string
	err  error
}

// editPromptCmd opens $VISUAL/$EDITOR on the prompt text and loads the saved
// result back into the prompt.
func (m *Model) editPromptCmd() tea.Cmd {
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		return m.showToast("set $EDITOR (or $VISUAL) to edit the prompt externally", true)
	}
	f, err := os.CreateTemp("", "gif-prompt-*.md")
	if err != nil {
		return m.showToast("editor: "+truncate(err.Error(), 80), true)
	}
	path := f.Name()
	_, _ = f.WriteString(m.prompt.Value())
	_ = f.Close()
	parts := strings.Fields(editor)
	c := exec.Command(parts[0], append(parts[1:], path)...)
	return tea.ExecProcess(c, func(err error) tea.Msg {
		defer os.Remove(path)
		if err != nil {
			return editorDoneMsg{err: err}
		}
		data, rerr := os.ReadFile(path)
		return editorDoneMsg{text: strings.TrimRight(string(data), "\r\n"), err: rerr}
	})
}

// EnableControl wires undo/redo of a session's last file-changing run and
// interruption of a running one. Each hook receives the session id.
func (m *Model) EnableControl(undo, redo func(sess string) (string, error), interrupt func(sess string) bool) {
	m.undoFn, m.redoFn, m.interruptFn = undo, redo, interrupt
}

// undoCmd / redoCmd run the hook and report through a toast and the
// transcript, so the change is visible where the work happened.
func (m *Model) undoCmd() tea.Cmd { return m.undoRedo("undo", m.undoFn) }
func (m *Model) redoCmd() tea.Cmd { return m.undoRedo("redo", m.redoFn) }

func (m *Model) undoRedo(what string, fn func(string) (string, error)) tea.Cmd {
	if fn == nil {
		return m.showToast(what+" is not available in this mode", true)
	}
	if m.running {
		return m.showToast("wait for the running task (or press esc twice to interrupt) before "+what, true)
	}
	runID, err := fn(m.curSessID())
	if err != nil {
		return m.showToast(truncate(err.Error(), 90), true)
	}
	verb := "reverted the file changes of"
	if what == "redo" {
		verb = "re-applied the file changes of"
	}
	m.transcript.Append(fg(theme.Accent).Render("↶ " + verb + " run " + runID))
	return m.showToast(what+": run "+runID, false)
}

// interruptRun is the double-esc handler: the first press arms, the second
// within two seconds cancels the foreground session's running task.
func (m *Model) interruptRun() tea.Cmd {
	if !m.running || m.interruptFn == nil {
		return nil
	}
	if time.Since(m.escAt) > 2*time.Second {
		m.escAt = time.Now()
		return m.showToast("press esc again to interrupt this task", false)
	}
	m.escAt = time.Time{}
	if m.interruptFn(m.curSessID()) {
		m.transcript.Append(fg(theme.Warn).Render("■ interrupt requested"))
		return m.showToast("interrupting…", false)
	}
	return m.showToast("nothing to interrupt", true)
}

// renameLiveSession sets the foreground session's tab label.
func (m *Model) renameLiveSession(name string) tea.Cmd {
	m.ensureLive()
	name = strings.TrimSpace(name)
	if len([]rune(name)) > 24 {
		name = string([]rune(name)[:24])
	}
	m.live[m.cur].name = name
	if name == "" {
		return m.showToast("session name cleared", false)
	}
	return m.showToast("session renamed: "+name, false)
}

// EnableFork wires the harness side of /fork: copy session from's
// conversation history to session to.
func (m *Model) EnableFork(fn func(from, to string) error) { m.forkFn = fn }

// forkLiveSession opens a new live session that starts as a copy of the
// foreground one: same transcript, changes, plan and conversation history,
// but idle and with its own future. Use it to try a different approach
// without losing the current thread.
func (m *Model) forkLiveSession() tea.Cmd {
	m.ensureLive()
	if m.running {
		return m.showToast("wait for the running task to finish before forking", true)
	}
	if len(m.live) >= 8 {
		return m.showToast("at most 8 live sessions", true)
	}
	from := m.curSessID()
	n := len(m.live) + 1
	for m.liveIndex(fmt.Sprintf("s%d", n)) >= 0 {
		n++
	}
	id := fmt.Sprintf("s%d", n)
	if m.forkFn != nil {
		if err := m.forkFn(from, id); err != nil {
			return m.showToast("fork: "+truncate(err.Error(), 90), true)
		}
	}
	st := m.captureState()
	st.transcript, st.changes = st.transcript.Clone(), st.changes.Clone()
	st.running, st.cancel, st.pendingQ, st.stream = false, nil, nil, ""
	st.planSteps = append([]string(nil), st.planSteps...)
	st.changedFiles = append([]string(nil), st.changedFiles...)
	name := m.live[m.cur].name
	if name == "" {
		name = from
	}
	s := &liveSess{id: id, name: name + " ⑂", state: st}
	m.live = append(m.live, s)
	m.switchLive(len(m.live) - 1)
	m.transcript.Append(fg(theme.Accent).Render("⑂ forked from " + from + ": continue here without touching the original"))
	m.focus = focusPrompt
	return tea.Batch(m.prompt.Focus(), m.showToast("forked "+from+" → "+id, false))
}
