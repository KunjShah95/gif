// Package tui is GIF's terminal UI, built on the Bubble Tea framework
// (the stack behind OpenCode's Go TUI and Charm's Crush): Bubble Tea for
// the Model-View-Update loop, Bubbles for textarea/spinner, Lipgloss styling.
//
// GIF is a Go binary, so instead of embedding OpenTUI's Zig renderer it
// re-implements OpenTUI's component set and interaction model
// (opentui.com/docs) natively in this package:
//
//	Box        box.go        borders, title/bottomTitle + alignment, focus color
//	ScrollBox  scrollbox.go  stickyScroll bottom, pause/resume, scrollbar
//	Select     selectbox.go  name+description, j/k, shift fast-step, filter
//	TabSelect  selectbox.go  [ ] / ←→ tabs with underline + scroll arrows
//	Diff       diff.go       line-number gutter, added/removed backgrounds
//	Code       code.go       syntax highlighting + LineNumber gutter
//	Markdown   markdown.go   headings, emphasis, lists, tables, code blocks
//	ASCIIFont  asciifont.go  block-font banner
//	Console    console.go    debug console overlay (` / F12 toggle)
//
// Focus follows OpenTUI: one focused component at a time, Tab cycles it
// explicitly (OpenTUI has no automatic traversal), global keys run first.
package tui

import (
	"context"
	"fmt"
	"github.com/KunjShah95/gif/internal/usage"
	"os"
	"strconv"
	"strings"
	"time"

	"path/filepath"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/KunjShah95/gif/internal/audio"
	"github.com/KunjShah95/gif/internal/commands"
	"github.com/KunjShah95/gif/internal/llm"
)

// EventMsg is one agent-loop event rendered as a transcript entry.
type EventMsg struct {
	Kind       string
	Text       string
	Diff       string // unified patch carried by a tool result, if any
	Code       string // file content read/written by a tool, if any
	Path       string // file path for Code
	Filetype   string // syntax for Code ("" = unstyled)
	Turn       int
	MaxTurns   int      // turn budget (system event)
	Checkpoint bool     // a checkpoint was saved
	StepIdx    int      // plan step index (step events)
	Steps      []string // plan steps (plan events)
	File       string   // file written by write_file (changed-files panels)
	TokensIn   int
	TokensOut  int
	Delta      bool           // a streamed fragment: update the previous entry, don't append
	ShellDelta bool           // a live shell-output chunk: accumulate in the shell entry
	LLM        map[string]any // raw payload of a finished llm turn (usage accounting)
	// Foldable blocks (run_code traces, task progress): Summary is the
	// collapsed one-liner, Detail the expanded body. Text stays the summary
	// for the log/console.
	Fold      bool
	Collapsed bool
	Summary   string
	Detail    string
	// FoldID, when set, is the block's stable identity: later events with
	// the same FoldID update the block in place instead of appending a new
	// one (task_progress: one live row per task, not one per turn).
	FoldID string
}

// DoneMsg ends the run (status done|partial|error). The screen stays open
// so the outcome can be reviewed; q / esc / enter then exits.
type DoneMsg struct {
	Status string
	Turns  int
	Final  string
	Note   string
}

// ApprovalMsg asks the session screen to approve a policy-Ask tool call.
// The agent goroutine blocks on Reply until the user answers (or the run
// context is cancelled). Reply is buffered by the sender.
type ApprovalMsg struct {
	Tool   string
	Reason string
	Args   string
	Reply  chan<- bool
	// Rule is a reusable allow rule for this call ("" = none); Always
	// persists it when the user presses "a".
	Rule   string
	Always func(rule string) error
	// Remember, when set, allows Rule for this session only (the "s" key,
	// issue #46): in-memory, never written to settings.json.
	Remember func(rule string) error
}

// approvalState is the pending dialog rendered above the transcript.
type approvalState struct {
	tool, reason, args string
	reply              chan<- bool
	rule               string
	always             func(rule string) error
	remember           func(rule string) error
}

// colorizeDiff renders diff-ish text: full Diff renderer when it contains a
// hunk, otherwise +/- line coloring.
func colorizeDiff(text string) string {
	if IsUnifiedDiff(text) {
		return RenderDiff(text, 0)
	}
	return text
}

const (
	tabTranscript = iota
	tabChanges
	tabSession
)

const (
	focusContent = iota
	focusTabs
	focusPrompt
)

// Model is the live run screen: header bar, TabSelect (Transcript /
// Changes / Session), a bordered sticky ScrollBox, an adaptive Session
// sidebar on wide terminals, a status bar, and the console overlay.
type Model struct {
	spin        spinner.Model
	tabs        TabSelect
	transcript  ScrollBox
	changes     ScrollBox
	console     Console
	focus       int
	width       int
	height      int
	running     bool
	turns       int
	maxTurns    int
	shownTurn   int
	tokensIn    int
	usage       usage.Totals // τ / cache / cost ledger of this session
	lastCtxIn   int          // prompt tokens of the most recent LLM turn ≈ live context size
	tokensOut   int
	toolCount   int
	checkpoints int
	changeCount int
	checksPass  int
	checksFail  int
	status      string
	provider    string
	model       string
	task        string
	started     time.Time
	lastEvent   time.Time
	finished    time.Time
	cancel      context.CancelFunc
	extraImages []string
	final       string
	// Session panels: plan TODO + changed files (GIF sidebar/todo inspo)
	planSteps    []string
	planCurrent  int
	changedFiles []string
	workspace    string // for the footer cwd chip (GIF-style status bar)
	diffAdd      int
	diffDel      int
	// Session-screen picker dialog + help overlay + prompt mentions
	pickMode          bool
	pickKind          string // "model" | "provider"
	permsAddKind      string // pending rule kind while composing a new rule in the prompt (issue #72)
	lastSuggestedRule string // last approval-suggested rule, prefilled by the panel add flow
	pickLbl           string
	picker            Select
	showHelp          bool
	conn              *connectState // /connect masked API-key dialog
	dlg               *textDialog   // status / MCP dialog
	diffV             *diffViewer   // full-screen diff viewer
	sessTabs          []sessTab     // reopened past sessions (GIF session tabs)
	sessTab           int           // 0 = live session, i>0 = sessTabs[i-1]
	placeholderIdx    int
	leader            bool // ctrl+x pressed: the next key is a chord (GIF leader)
	sideHidden        bool // ctrl+x b toggles the sidebar
	sessionNo         int
	mentionUses       map[string]int
	mentionIdx        int
	foldSeq           int    // ids for foldable transcript blocks
	stream            string // accumulated text of the in-flight streamed reply
	shellStream       string // accumulated live shell output (display tail only)
	shellOpen         bool   // shellStream currently owns the last transcript entry
	approval          *approvalState
	approvalQ         []*approvalState // further approvals waiting behind the visible one
	live              []*liveSess      // concurrent live sessions (live_sessions.go)
	cur               int              // index into live of the foreground session
	submitSess        func(sess, task string, images []string, plan bool)
	resumeSess        func(sess, id string) error
	wtCreate          func(sess string) (string, error)
	wtClose           func(sess string) (string, error)
	forkFn            func(from, to string) error
	undoFn, redoFn    func(sess string) (string, error)
	interruptFn       func(sess string) bool
	escAt             time.Time
	// Persistent session prompt (session_prompt.go)
	prompt      textarea.Model
	submitFn    func(task string, images []string, plan bool)
	resumeFn    func(id string) error
	autoTask    string
	cmdState    *commands.State
	tts         audio.Client
	stt         audio.Client
	rec         *audio.Recorder
	recording   bool
	attachments []string
	history     []string
	histIdx     int
	histShown   string
	pendingQ    []string // queued prompts while a run is active
	stagedFiles []string // files staged in the prompt (sent with next task)
	// Spotlight palette (ctrl+k): unified search over commands/files/models/sessions
	spotMode   bool
	spotQuery  string
	spotIdx    int
	spotModels []string
	// search (/ or ctrl+f) and transient toasts
	searching bool
	query     string
	matches   []int
	matchIdx  int
	toast     string
	toastErr  bool
}

func NewRun(cancel context.CancelFunc) Model {
	return NewRunWithInfo(cancel, "", "", "")
}

func NewRunWithInfo(cancel context.CancelFunc, provider, model, task string) Model {
	captureStdLog()
	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = fg(theme.Accent)
	now := time.Now()
	m := Model{
		spin:   s,
		prompt: newSessionPrompt(),
		tabs: NewTabSelect([]Option{
			{Name: "Transcript", Desc: "agent turns, tools, checker"},
			{Name: "Changes", Desc: "diffs and file writes"},
			{Name: "Session", Desc: "provider, model, counters"},
		}),
		transcript: NewScrollBox(true),
		changes:    NewScrollBox(true),
		console:    NewConsole(),
		running:    true,
		status:     "running",
		provider:   provider,
		model:      model,
		task:       task,
		started:    now,
		lastEvent:  now,
		cancel:     cancel,
	}
	if task != "" {
		m.autoTask = task
		m.transcript.AppendRender(func(w int) string {
			return userMsgStyle.Width(w).Render("❯ " + task)
		})
	}
	Logf(LevelInfo, "run started provider=%s model=%s", provider, model)
	m.layout()
	return m
}

// ExtraImages returns images dropped/pasted during the run (next-run use).
func (m Model) ExtraImages() []string { return m.extraImages }

// Init starts the spinner and enables mouse reporting (wheel scroll, tab
// clicks); hold Shift while dragging to select text in most terminals.
func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.spin.Tick, tea.EnableMouseCellMotion}
	if m.submitFn != nil {
		cmds = append(cmds, placeholderTick())
	}
	if m.focus == focusPrompt {
		cmds = append(cmds, m.prompt.Focus())
	}
	if m.autoTask != "" && m.submitFn != nil {
		task, fn := m.autoTask, m.submitter()
		if m.cmdState != nil {
			commands.PublishSelection(m.cmdState.Provider, m.cmdState.Model)
		}
		imgs := append([]string{}, m.attachments...)
		plan := m.cmdState != nil && m.cmdState.Plan
		cmds = append(cmds, func() tea.Msg {
			fn(task, imgs, plan)
			return nil
		})
	}
	return tea.Batch(cmds...)
}

// sidebarWidth: hidden below 110 columns, else ~¼ of the width (34–44).
func (m Model) sidebarWidth() int {
	if m.width < 110 || m.sideHidden {
		return 0
	}
	return max(34, min(44, m.width/4))
}

func (m Model) dims() (w, h int) {
	w, h = m.width, m.height
	if w == 0 {
		w = 80
	}
	if h == 0 {
		h = 24
	}
	return w, h
}

// layout sizes the ScrollBoxes to the content Box interior.
func (m *Model) layout() {
	w, h := m.dims()
	mainW := w - m.sidebarWidth()
	boxH := max(3, h-2-m.tabs.Height()-m.promptBoxH()-m.railH())
	m.transcript.SetSize(mainW-2, boxH-2)
	m.changes.SetSize(mainW-2, boxH-2)
	for i := range m.sessTabs {
		m.sessTabs[i].box.SetSize(mainW-2, boxH-2)
	}
	m.prompt.SetWidth(max(10, mainW-6))
}

func (m *Model) activeBox() *ScrollBox {
	if m.tabs.Index == tabChanges {
		return &m.changes
	}
	if m.sessTab > 0 && m.sessTab <= len(m.sessTabs) {
		return &m.sessTabs[m.sessTab-1].box
	}
	return &m.transcript
}

// boxTopRow is the screen row of the content Box's top border (header, rail,
// session tabs, tab strip).
func (m Model) boxTopRow() int {
	top := 1 + m.railH()
	if len(m.sessTabs) > 0 || len(m.live) > 1 {
		top++
	}
	return top + m.tabs.Height()
}

// foldRowAt maps a mouse position to a content row of the active box, for
// click-to-toggle on foldable blocks.
func (m Model) foldRowAt(x, y, mainW int) (int, bool) {
	if m.tabs.Index == tabSession || x < 1 || x >= mainW-1 {
		return 0, false
	}
	sb := m.activeBox()
	row := y - m.boxTopRow() - 1
	if row < 0 || row >= sb.height {
		return 0, false
	}
	return sb.Offset() + row, true
}

func (m Model) elapsed() time.Duration {
	end := time.Now()
	if !m.finished.IsZero() {
		end = m.finished
	}
	return end.Sub(m.started)
}

func fmtDur(d time.Duration) string {
	s := int(d.Seconds())
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// contextLimit is the compaction budget the harness uses (GIF_CONTEXT_TOKENS,
// default 100k); 0 disables the percentage display.
func contextLimit() int {
	if v := os.Getenv("GIF_CONTEXT_TOKENS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			return n
		}
	}
	return 100000
}

// ctxChip renders the GIF-sidebar-style "12.3k · 12%" context usage, or
// "" before the first LLM turn.
func ctxChip(lastIn, limit int) string {
	if lastIn <= 0 {
		return ""
	}
	if limit <= 0 {
		return fmtTokens(lastIn)
	}
	return fmt.Sprintf("%s · %d%%", fmtTokens(lastIn), lastIn*100/limit)
}

func fmtTokens(n int) string {
	if n >= 1000 {
		return fmt.Sprintf("%.1fk", float64(n)/1000)
	}
	return fmt.Sprint(n)
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case placeholderTickMsg:
		m.placeholderIdx++
		if m.submitFn != nil && m.sessionNo == 0 {
			m.prompt.Placeholder = homePlaceholders[m.placeholderIdx%len(homePlaceholders)]
		}
		return m, placeholderTick()
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.layout()
		return m, nil
	case spinner.TickMsg:
		if !m.running {
			return m, nil
		}
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd
	case EventMsg:
		m.onEvent(msg)
		return m, nil
	case SessionEventMsg:
		return m.routeSessionMsg(msg)
	case shellBangMsg:
		out := msg.out
		if msg.err != nil {
			out += "\n" + msg.err.Error()
		}
		m.transcript.Append(fg(theme.Muted).Render("$ " + msg.cmd + "\n" + truncate(out, 4000)))
		if msg.silent {
			return m, nil
		}
		task := fmt.Sprintf("User ran this shell command in the workspace (output follows; act on it if relevant):\n$ %s\n%s", msg.cmd, out)
		return m, m.startSubmit(task)
	case editorDoneMsg:
		if msg.err != nil {
			return m, m.showToast("editor: "+truncate(msg.err.Error(), 80), true)
		}
		m.prompt.SetValue(msg.text)
		m.syncPromptHeight()
		m.focus = focusPrompt
		return m, m.prompt.Focus()
	case ApprovalMsg:
		a := &approvalState{tool: msg.Tool, reason: msg.Reason, args: msg.Args, reply: msg.Reply, rule: msg.Rule, always: msg.Always, remember: msg.Remember}
		if msg.Rule != "" {
			m.lastSuggestedRule = msg.Rule
		}
		if m.approval == nil {
			m.approval = a
		} else {
			m.approvalQ = append(m.approvalQ, a)
		}
		return m, nil
	case DoneMsg:
		return m, m.onDone(msg)
	case recordStartedMsg:
		return m.onRecordStarted(msg)
	case transcriptMsg:
		return m.onTranscriptMsg(msg)
	case speakDoneMsg:
		return m.onSpeakDone(msg)
	case clipboardMsg:
		return m.onClipboardMsg(msg)
	case modelsMsg:
		return m.onModelsRun(msg)
	case spotModelsMsg:
		if msg.err == nil {
			m.spotModels = msg.models
		}
		return m, nil
	case tea.KeyMsg:
		return m.onKey(msg)
	case tea.MouseMsg:
		return m.onMouse(msg)
	case toastExpireMsg:
		if msg.text == m.toast {
			m.toast = ""
		}
		return m, nil
	case copiedMsg:
		if msg.err != nil {
			return m, m.showToast("copy failed: "+msg.err.Error(), true)
		}
		return m, m.showToast("final answer copied", false)
	}
	return m, nil
}

func (m *Model) onDone(msg DoneMsg) tea.Cmd {
	m.running = false
	m.finished = time.Now()
	m.status = msg.Status
	if msg.Turns > 0 {
		m.turns = msg.Turns
	}
	col, icon := theme.Success, "✓"
	switch msg.Status {
	case "done":
	case "partial":
		col, icon = theme.Warn, "◐"
	default:
		col, icon = theme.Error, "✗"
	}
	title := fmt.Sprintf("%s %s · %d turns · %s", icon, strings.ToUpper(msg.Status), m.turns, fmtDur(m.elapsed()))
	final, note := msg.Final, msg.Note
	m.final = final
	m.transcript.AppendRender(func(w int) string { return summaryCard(title, final, note, col, w) })
	if m.submitFn != nil && len(m.pendingQ) == 0 {
		m.transcript.Append(footerStyle.Render("next task: type in the Task box below · [ ] review tabs · tab back to content"))
	} else if m.submitFn == nil {
		m.transcript.Append(footerStyle.Render("press q, esc or enter to exit · [ ] to review changes"))
	}
	m.transcript.ScrollTo(1 << 30)
	Logf(LevelInfo, "run finished status=%s turns=%d", msg.Status, m.turns)
	if len(m.pendingQ) > 0 {
		p := m.pendingQ[0]
		m.pendingQ = m.pendingQ[1:]
		m.transcript.Append(fg(theme.Muted).Render("dequeued: " + truncate(p, 100)))
		return m.startSubmit(p)
	}
	if m.submitFn != nil {
		m.focus = focusPrompt
		return m.prompt.Focus()
	}
	return nil
}

// summaryCard is the closing Box: final answer as Markdown plus any note.
func summaryCard(title, final, note string, col lipgloss.Color, w int) string {
	w = max(20, w)
	inner := w - 4
	var body []string
	if strings.TrimSpace(final) != "" {
		body = append(body, RenderMarkdown(final, inner))
	}
	if strings.TrimSpace(note) != "" {
		body = append(body, fg(theme.Muted).Render(note))
	}
	if len(body) == 0 {
		body = append(body, fg(theme.Muted).Render("(no final message)"))
	}
	var lines []string
	for _, ln := range strings.Split(strings.Join(body, "\n\n"), "\n") {
		lines = append(lines, strings.Split(ansi.Wrap(ln, inner, " "), "\n")...)
	}
	return Box(strings.Join(lines, "\n"), w, len(lines)+2, BoxOpts{
		Title: title, BorderStyle: "rounded", BorderColor: col, PadX: 1,
	})
}

func (m *Model) onEvent(ev EventMsg) {
	m.lastEvent = time.Now()
	if ev.MaxTurns > 0 {
		m.maxTurns = ev.MaxTurns
	}
	if ev.Turn > m.turns {
		m.turns = ev.Turn
	}
	// Streamed fragment: extend the in-flight reply in place.
	if ev.Delta {
		if ev.Turn > m.shownTurn {
			m.shownTurn = ev.Turn
			turn, maxT := ev.Turn, m.maxTurns
			m.transcript.AppendRender(func(w int) string { return turnDivider(turn, maxT, w) })
		}
		m.stream += ev.Text
		m.transcript.UpdateLast(fg(theme.Text).Render(m.stream))
		return
	}
	// Live shell output: extend one faint entry in place (tail-capped;
	// the full output is in the tool result and the transcript store).
	if ev.ShellDelta {
		m.shellStream += ev.Text
		if lines := strings.Split(m.shellStream, "\n"); len(lines) > 40 {
			m.shellStream = strings.Join(lines[len(lines)-40:], "\n")
		}
		rendered := fg(theme.Faint).Render("$ " + m.shellStream)
		if m.shellOpen {
			m.transcript.UpdateLast(rendered)
		} else {
			m.shellOpen = true
			m.transcript.Append(rendered)
		}
		return
	}
	// Any other event closes the shell entry: the next chunk starts fresh.
	m.shellOpen = false
	m.shellStream = ""
	if ev.Kind == "llm" && ev.LLM != nil {
		m.usage.AddLLM(ev.LLM)
	}
	m.tokensIn += ev.TokensIn
	if ev.TokensIn > 0 {
		m.lastCtxIn = ev.TokensIn
	}
	m.tokensOut += ev.TokensOut
	switch ev.Kind {
	case "tool":
		m.toolCount++
	case "checker":
		if strings.Contains(ansi.Strip(ev.Text), "passed") {
			m.checksPass++
		} else {
			m.checksFail++
		}
	}
	if ev.Checkpoint {
		m.checkpoints++
	}
	if ev.File != "" && !containsStr(m.changedFiles, ev.File) {
		m.changedFiles = append(m.changedFiles, ev.File)
	}
	if len(ev.Steps) > 0 {
		m.planSteps = ev.Steps
	}
	if ev.Kind == "step" {
		m.planCurrent = ev.StepIdx
	}
	// Turn divider the first time a turn appears.
	if ev.Kind == "llm" && ev.Turn > m.shownTurn {
		m.shownTurn = ev.Turn
		turn, maxT := ev.Turn, m.maxTurns
		m.transcript.AppendRender(func(w int) string { return turnDivider(turn, maxT, w) })
	}
	// The final llm event closes a streamed reply: replace the live entry
	// with the authoritative text instead of appending a duplicate.
	if ev.Kind == "llm" && m.stream != "" {
		m.stream = ""
		m.transcript.UpdateLast(colorizeDiff(ev.Text))
		Logf(LevelDebug, "%s %s", ev.Kind, ansi.Strip(firstLine(ev.Text)))
		return
	}
	switch {
	case ev.Fold:
		collapsed, summary, detail := ev.Collapsed, ev.Summary, ev.Detail
		sumFn := func(int) string { return summary }
		detFn := func(int) string { return detail }
		if ev.FoldID != "" && m.transcript.UpdateFold(ev.FoldID, sumFn, detFn) {
			// Stable-id block (one per task): updated in place, keeping its
			// collapsed/expanded state and its transcript position.
			break
		}
		id := ev.FoldID
		if id == "" {
			m.foldSeq++
			id = fmt.Sprintf("%s-%d", ev.Kind, m.foldSeq)
		}
		m.transcript.AppendFold(id, collapsed, sumFn, detFn)
	case ev.Text != "":
		m.transcript.Append(colorizeDiff(ev.Text))
	}
	switch {
	case ev.Code != "":
		code, ft, path := ev.Code, ev.Filetype, ev.Path
		m.transcript.Append(codeBlock(code, ft, path, 30))
		if strings.Contains(ansi.Strip(ev.Text), "write_file") {
			m.changeCount++
			m.changes.Append(fg(theme.Accent).Render("✎ wrote ") + fg(theme.Text).Render(path) + fg(theme.Faint).Render(" · turn "+fmt.Sprint(m.turns)))
			m.changes.Append(codeBlock(code, ft, path, 0))
		}
	case ev.Diff != "":
		patch := ev.Diff
		// Only an actual edit counts toward the sidebar totals: a
		// read-only git_diff (or a .patch read_file) can carry the same
		// patch shape without changing anything. ev.File is set only for
		// editing tools (see formatTool).
		if ev.File != "" {
			add, del := countDiffLines(patch)
			m.diffAdd += add
			m.diffDel += del
		}
		render := func(w int) string { return RenderDiff(patch, w) }
		m.transcript.AppendRender(render)
		m.changes.AppendRender(render)
		m.changeCount++
	}
	lvl := LevelDebug
	switch ev.Kind {
	case "llm_error":
		lvl = LevelError
	case "policy", "heal", "checker_fail":
		lvl = LevelWarn
	case "checker", "tool":
		lvl = LevelInfo
	}
	Logf(lvl, "%s %s", ev.Kind, ansi.Strip(firstLine(ev.Text)))
}

func turnDivider(turn, maxT, w int) string {
	label := fmt.Sprintf(" turn %d ", turn)
	if maxT > 0 {
		label = fmt.Sprintf(" turn %d/%d ", turn, maxT)
	}
	rest := max(0, w-ansi.StringWidth(label)-2)
	return fg(theme.Faint).Render("──") + fg(theme.Accent2).Bold(true).Render(label) + fg(theme.Faint).Render(strings.Repeat("─", rest))
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func (m Model) onKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	// A pending approval owns the keyboard until it is answered.
	if m.approval != nil {
		switch k {
		case "y", "Y", "enter":
			m.resolveApproval(true)
		case "a", "A":
			if m.approval.rule != "" && m.approval.always != nil {
				rule := m.approval.rule
				if err := m.approval.always(rule); err != nil {
					return m, m.showToast("could not save rule: "+truncate(err.Error(), 80), true)
				}
				m.resolveApproval(true)
				return m, m.showToast("always allowed: "+rule, false)
			}
		case "s", "S":
			if m.approval.rule != "" && m.approval.remember != nil {
				rule := m.approval.rule
				if err := m.approval.remember(rule); err != nil {
					return m, m.showToast("could not remember rule: "+truncate(err.Error(), 80), true)
				}
				m.resolveApproval(true)
				return m, m.showToast("allowed this session: "+rule, false)
			}
		case "n", "N", "esc":
			m.resolveApproval(false)
		case "ctrl+c":
			m.resolveApproval(false)
			return m.quit()
		}
		return m, nil
	}
	// The key-entry dialog owns the keyboard (and never echoes input).
	if m.conn != nil {
		return m.connectKey(msg)
	}
	// Picker/help dialogs own the keyboard while open.
	if m.pickMode {
		switch k {
		case "esc":
			m.pickMode = false
			return m, nil
		case "ctrl+c":
			return m.quit()
		case "enter":
			if sel, ok := m.picker.Selected(); ok {
				if cmd, handled := m.pickedExtra(m.pickKind, sel.Value); handled {
					m.pickMode = false
					return m, cmd
				}
			}
			if sel, ok := m.picker.Selected(); ok && m.pickKind == "theme" {
				m.pickMode = false
				return m, m.applyTheme(sel.Value)
			}
			if sel, ok := m.picker.Selected(); ok && m.cmdState != nil {
				if m.pickKind == "provider" {
					if m.cmdState.Provider != sel.Value {
						// a model id from another vendor is meaningless here
						m.cmdState.Model = ""
						m.model = ""
					}
					m.cmdState.Provider = sel.Value
					m.provider = sel.Value
					if p, ok := llm.Lookup(sel.Value); ok {
						m.cmdState.BaseURL = p.BaseURL
					}
				} else {
					m.cmdState.Model = sel.Value
					m.model = sel.Value
				}
				m.pickMode = false
				return m, m.showToast(m.pickKind+": "+sel.Value, false)
			}
			m.pickMode = false
			return m, nil
		default:
			m.picker.HandleKey(k, msg.Runes)
			return m, nil
		}
	}
	if m.showHelp {
		if k == "esc" || k == "?" {
			m.showHelp = false
		}
		return m, nil
	}
	if m.dlg != nil {
		return m.dialogKey(k)
	}
	if m.diffV != nil {
		return m.diffKey(k)
	}
	if m.spotMode {
		return m.spotKey(msg)
	}
	// Global keys first (OpenTUI: global keypress listeners precede focus).
	if k == "ctrl+c" {
		return m.quit()
	}
	if m.leader {
		m.leader = false
		return m.leaderChord(k)
	}
	switch k {
	case "ctrl+o":
		return m, m.openSessionsDialog()
	case "alt+down", "ctrl+tab":
		m.cycleSessionTab(1)
		return m, nil
	case "alt+up", "ctrl+shift+tab":
		m.cycleSessionTab(-1)
		return m, nil
	}
	if k == "ctrl+x" && !m.searching && m.cmdState != nil {
		m.leader = true
		return m, m.showToast("leader: n new · v worktree · o workspaces · e editor · l sessions · m models · t theme · s status · g timeline · d diff · x export · ? all", false)
	}
	if IsToggleKey(k) {
		m.console.Toggle()
		return m, nil
	}
	if m.console.HandleKey(k) {
		return m, nil
	}
	if m.searching {
		return m.searchKey(msg)
	}
	// Persistent session prompt owns keys while focused (typing, submit,
	// dictate/speak, history) — before extraKey so "/" and letters type
	// into the prompt instead of triggering search/copy shortcuts.
	if m.focus == focusPrompt {
		return m.promptKey(msg)
	}
	if mm, cmd, ok := m.extraKey(k); ok {
		return mm, cmd
	}
	if !m.running && (k == "q" || k == "esc" || k == "enter") {
		return m, tea.Quit
	}
	switch k {
	case "q":
		return m.quit()
	case "tab":
		switch m.focus {
		case focusContent:
			m.focus = focusTabs
		case focusTabs:
			m.focus = focusPrompt
			return m, m.prompt.Focus()
		default:
			m.focus = focusContent
		}
		return m, nil
	case "shift+tab":
		switch m.focus {
		case focusTabs:
			m.focus = focusContent
		case focusContent:
			m.focus = focusPrompt
			return m, m.prompt.Focus()
		default:
			m.focus = focusTabs
		}
		return m, nil
	case "ctrl+k", "ctrl+p":
		return m, m.openSpotlight()
	case "?":
		m.showHelp = true
		return m, nil
	case "[", "]":
		m.tabs.HandleKey(k)
		return m, nil
	}
	if m.focus == focusTabs {
		if _, sel := m.tabs.HandleKey(k); sel {
			m.focus = focusContent
		}
		return m, nil
	}
	if m.tabs.Index != tabSession && m.activeBox().HandleKey(k) {
		return m, nil
	}
	if p := ImagePathOf(string(msg.Runes)); p != "" && len(msg.Runes) > 3 {
		m.extraImages = append(m.extraImages, p)
		m.transcript.Append(fmt.Sprintf("🖼 image attached (next run): %s", p))
	}
	return m, nil
}

// resolveApproval answers the pending dialog (non-blocking send: the agent
// may already have been cancelled).
func (m *Model) resolveApproval(ok bool) {
	if m.approval == nil {
		return
	}
	select {
	case m.approval.reply <- ok:
	default:
	}
	m.approval = nil
	if len(m.approvalQ) > 0 {
		m.approval, m.approvalQ = m.approvalQ[0], m.approvalQ[1:]
	}
}

func (m Model) quit() (tea.Model, tea.Cmd) {
	if m.recording && m.rec != nil {
		go m.rec.Stop() // never orphan ffmpeg on exit
	}
	if m.running && m.cancel != nil {
		m.cancel()
		m.status = "cancelled"
	}
	m.running = false
	return m, tea.Quit
}

func (m Model) statusColor() lipgloss.Color {
	switch m.status {
	case "done":
		return theme.Success
	case "partial", "cancelled":
		return theme.Warn
	case "error":
		return theme.Error
	}
	return theme.Accent2
}

// progressBar renders a w-cell bar for v/total.
func progressBar(v, total, w int) string {
	if total <= 0 || w <= 0 {
		return ""
	}
	fill := min(w, w*v/total)
	return fg(theme.Accent).Render(strings.Repeat("━", fill)) + fg(theme.Faint).Render(strings.Repeat("─", w-fill))
}

// sessionText is the Session panel (sidebar and Session tab). Long values
// wrap under their label instead of being cut off.
func (m Model) sessionText(w int, heading bool) string {
	const lw = 12
	vw := max(6, w-lw)
	label := func(s string) string { return fg(theme.Muted).Render(padRight(s, lw)) }
	var lines []string
	kv := func(k string, v string, st lipgloss.Style) {
		parts := strings.Split(ansi.Wrap(v, vw, " -/:."), "\n")
		for i, p := range parts {
			if i == 0 {
				lines = append(lines, label(k)+st.Render(p))
			} else {
				lines = append(lines, strings.Repeat(" ", lw)+st.Render(p))
			}
		}
	}
	text := fg(theme.Text)
	if heading {
		lines = append(lines, sideHead.Render("SESSION"))
	}
	kv("provider", orDash(m.provider), text)
	kv("model", orDash(m.model), text)
	kv("task", orDash(m.task), text)
	lines = append(lines, "", sideHead.Render("RUN"))
	kv("status", m.status, lipgloss.NewStyle().Foreground(m.statusColor()).Bold(true))
	kv("elapsed", fmtDur(m.elapsed()), text)
	turns := fmt.Sprint(m.turns)
	if m.maxTurns > 0 {
		turns += " / " + fmt.Sprint(m.maxTurns)
	}
	kv("turns", turns, text)
	if m.maxTurns > 0 {
		lines = append(lines, strings.Repeat(" ", lw)+progressBar(m.turns, m.maxTurns, min(vw, 20)))
	}
	kv("tokens", fmtTokens(m.tokensIn)+" in · "+fmtTokens(m.tokensOut)+" out", text)
	kv("tools", fmt.Sprint(m.toolCount), text)
	kv("checks", fmt.Sprintf("✓ %d  ✗ %d", m.checksPass, m.checksFail), text)
	kv("checkpoints", fmt.Sprint(m.checkpoints), text)
	kv("changes", fmt.Sprint(m.changeCount), text)
	if len(m.planSteps) > 0 {
		lines = append(lines, "", sideHead.Render("TODO"))
		for i, s := range m.planSteps {
			mark, st := "○", fg(theme.Faint)
			switch {
			case i < m.planCurrent:
				mark, st = "✓", fg(theme.Success)
			case i == m.planCurrent:
				mark, st = "▶", fg(theme.Accent)
			}
			lines = append(lines, st.Render(mark+" "+truncate(s, max(8, vw-2))))
		}
	}
	if len(m.changedFiles) > 0 {
		lines = append(lines, "", sideHead.Render("FILES"))
		if m.diffAdd+m.diffDel > 0 {
			lines = append(lines, fg(theme.AddSign).Render(fmt.Sprintf("  +%d", m.diffAdd))+fg(theme.DelSign).Render(fmt.Sprintf(" -%d", m.diffDel)))
		}
		for i, f := range m.changedFiles {
			if i >= 6 {
				lines = append(lines, fg(theme.Faint).Render(fmt.Sprintf("+%d more", len(m.changedFiles)-6)))
				break
			}
			lines = append(lines, fg(theme.Accent).Render("✎ ")+fg(theme.Text).Render(truncate(f, max(8, vw-2))))
		}
	}
	lines = append(lines, "", sideHead.Render("KEYS"))
	key := func(k, d string) {
		lines = append(lines, fg(theme.Accent).Render(padRight(k, 10))+fg(theme.Muted).Render(d))
	}
	key("[ ]", "switch tab")
	key("tab", "focus tabs/content")
	key("↑↓", "scroll")
	key("pgup/dn", "half page")
	key("home/end", "top / follow")
	key("/ ctrl+f", "find · n/N next")
	if m.transcript.FoldCount() > 0 || m.changes.FoldCount() > 0 {
		key("{ }", "select block")
		key("z", "toggle block")
		key("e/w", "expand/collapse all")
	}
	key("wheel", "scroll · click tabs")
	if !m.running {
		key("y", "copy final answer")
	}
	key("`", "debug console")
	if m.running {
		key("q", "stop run & quit")
	} else {
		key("q/enter", "exit")
	}
	return strings.Join(lines, "\n")
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func (m Model) View() string {
	w, h := m.dims()
	sideW := m.sidebarWidth()
	mainW := w - sideW
	bodyH := max(4, h-2-m.promptBoxH()-m.railH())
	boxH := max(3, bodyH-m.tabs.Height())

	right := footerStyle.Render(orDash(m.provider))
	if m.model != "" {
		right += footerStyle.Render(" · " + m.model)
	}
	right += footerStyle.Render(" · ") + lipgloss.NewStyle().Foreground(m.statusColor()).Bold(true).Render(m.status) + " "
	head := barStyled(w, headerStyle.Render(" ◆ GIF")+footerStyle.Render(" — Go Intelligent Fixer"), right)

	waiting := m.running && time.Since(m.lastEvent) > 800*time.Millisecond
	tabs := m.tabs.View(mainW, m.focus == focusTabs)
	opts := BoxOpts{BorderStyle: "rounded", Focused: m.focus == focusContent, BottomAlign: lipgloss.Right}
	var content string
	switch m.tabs.Index {
	case tabSession:
		opts.Title = "Session"
		content = m.sessionText(mainW-4, false)
		opts.PadX = 1
	default:
		sb := m.activeBox()
		opts.Title = m.tabs.Options[m.tabs.Index].Name
		if m.tabs.Index == tabChanges && sb.Len() == 0 {
			content = footerStyle.Render(" no file changes yet — writes and diffs appear here")
		} else {
			content = sb.View()
		}
		switch {
		case len(m.matches) > 0:
			opts.BottomTitle = fmt.Sprintf("match %d/%d · “%s” · n/N next/prev", m.matchIdx+1, len(m.matches), m.query)
		case waiting && m.tabs.Index == tabTranscript:
			opts.BottomTitle = fmt.Sprintf("%s waiting for model · %s", m.spin.View(), fmtDur(time.Since(m.lastEvent)))
		case sb.IsPinned():
			opts.BottomTitle = fmt.Sprintf("● following · %d lines", sb.RowCount())
		default:
			opts.BottomTitle = fmt.Sprintf("⏸ paused %d/%d · end to follow", sb.Offset()+1, sb.RowCount())
		}
	}
	rows := []string{}
	if m.railH() > 0 {
		rows = append(rows, m.sessionRailView(mainW))
	}
	if len(m.sessTabs) > 0 || len(m.live) > 1 {
		rows = append(rows, m.sessionTabsView(mainW))
	}
	if m.isHome() {
		content = m.homeView(mainW-2, boxH-2)
		opts.BottomTitle = ""
	}
	rows = append(rows, tabs, Box(content, mainW, boxH, opts), m.promptBoxView(mainW))
	main := lipgloss.JoinVertical(lipgloss.Left, rows...)
	if sideW > 0 {
		side := Box(m.sessionText(sideW-4, false), sideW, bodyH+m.promptBoxH()+m.railH(), BoxOpts{Title: "Session", BorderStyle: "rounded", PadX: 1})
		main = lipgloss.JoinHorizontal(lipgloss.Top, main, side)
	}

	var left string
	if m.running {
		state := "working"
		if waiting {
			state = "thinking"
		}
		left = fmt.Sprintf(" %s %s · turn %d", m.spin.View(), state, m.turns)
	} else {
		left = fmt.Sprintf(" ■ %s · turn %d", m.status, m.turns)
	}
	if m.maxTurns > 0 {
		left += fmt.Sprintf("/%d", m.maxTurns)
	}
	left += fmt.Sprintf(" · %s tok · %s ", fmtTokens(m.tokensIn+m.tokensOut), fmtDur(m.elapsed()))
	if m.workspace != "" {
		left += "· " + filepath.Base(m.workspace) + " "
	}
	hints := keyHints([][2]string{{"[ ]", "tabs"}, {"/", "find"}, {"`", "console"}, {"q", "quit"}})
	if !m.running {
		hints = keyHints([][2]string{{"[ ]", "tabs"}, {"/", "find"}, {"y", "copy answer"}, {"q/enter", "exit"}})
	}
	if m.focus == focusPrompt {
		hints = keyHints([][2]string{{"enter", "run"}, {"ctrl+r", "dictate"}, {"ctrl+t", "speak"}, {"esc", "blur"}, {"tab", "cycle"}})
	}
	foot := barFill(w, statusBarStyle.Render(left), hints, statusBarStyle)
	if m.searching {
		foot = barFill(w, statusBarStyle.Render(" ")+keyStyle.Render("find ")+statusBarStyle.Render(m.query)+keyStyle.Render("█"),
			keyHints([][2]string{{"enter", "jump"}, {"esc", "cancel"}}), statusBarStyle)
	}
	view := lipgloss.JoinVertical(lipgloss.Left, head, main, foot)
	view = overlayToast(view, m.toast, m.toastErr, w)
	view = m.overlayApproval(view, w)
	if m.pickMode {
		view = m.overlayRunPicker(view, w, h)
	}
	if m.showHelp {
		view = m.overlayHelp(view, w, h)
	}
	if m.spotMode {
		view = m.overlaySpotlight(view, w, h)
	}
	if m.dlg != nil {
		view = m.overlayDialog(view, w, h)
	}
	if m.diffV != nil {
		view = m.overlayDiffViewer(view, w, h)
	}
	if m.conn != nil {
		view = m.overlayConnect(view, w, h)
	}
	return overlayConsole(view, &m.console, w, h)
}

// overlayApproval draws the policy-Ask dialog centered near the top. The
// agent goroutine is blocked until the user picks y or n.
func (m Model) overlayApproval(view string, w int) string {
	if m.approval == nil || w < 30 {
		return view
	}
	bw := min(w-4, 88)
	inner := bw - 4
	body := []string{
		fg(theme.Muted).Render("tool   ") + fg(theme.Accent).Bold(true).Render(m.approval.tool),
		fg(theme.Muted).Render("reason ") + fg(theme.Text).Render(truncate(m.approval.reason, inner-7)),
		fg(theme.Muted).Render("args   ") + fg(theme.Faint).Render(truncate(m.approval.args, inner-7)),
		"",
		fg(theme.Success).Bold(true).Render("y approve") + fg(theme.Faint).Render("   ·   ") + fg(theme.Error).Bold(true).Render("n / esc deny"),
	}
	if m.approval.rule != "" && m.approval.always != nil {
		body = append(body, fg(theme.Accent).Render("a always allow ")+fg(theme.Faint).Render(truncate(m.approval.rule, inner-16)))
	}
	if m.approval.rule != "" && m.approval.remember != nil {
		body = append(body, fg(theme.Accent).Render("s allow this session ")+fg(theme.Faint).Render(truncate(m.approval.rule, inner-22)))
	}
	box := Box(strings.Join(body, "\n"), bw, len(body)+2, BoxOpts{
		Title: "Approve tool call?", BorderStyle: "rounded", BorderColor: theme.Warn, PadX: 1,
	})
	return Overlay(view, box, max(0, (w-bw)/2), 2)
}

// keyHints renders "key label" pairs for the status bar.
func keyHints(pairs [][2]string) string {
	var b strings.Builder
	for _, p := range pairs {
		b.WriteString(keyStyle.Render(" "+p[0]) + statusBarStyle.Render(" "+p[1]+" "))
	}
	return b.String()
}
