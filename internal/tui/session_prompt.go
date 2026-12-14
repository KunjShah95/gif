package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/KunjShah95/gif/internal/audio"
	"github.com/KunjShah95/gif/internal/commands"
	"github.com/KunjShah95/gif/internal/config"
	"github.com/KunjShah95/gif/internal/heal"
	"github.com/KunjShah95/gif/internal/llm"
	"github.com/KunjShah95/gif/internal/project"
	"github.com/KunjShah95/gif/internal/store"
	"github.com/KunjShah95/gif/internal/tools"
)

// Persistent session prompt (GIF-style): the Task box stays docked at
// the bottom of the run screen forever. Submit a task -> it runs above ->
// focus returns to the box for the next task. Typing while a run is active
// queues one pending task. Slash commands run in-session.

func newSessionPrompt() textarea.Model {
	ti := textarea.New()
	ti.ShowLineNumbers = false
	ti.Prompt = " "
	ti.Placeholder = "Ask GIF to build or fix…  (/help for commands)"
	ti.CharLimit = 4000
	ti.SetHeight(1)
	ti.SetWidth(72)
	return ti
}

func (m *Model) promptBoxH() int {
	h := m.prompt.Height() + 2
	if len(m.mentionSuggestions()) > 0 {
		h++ // suggestion line above the box
	}
	if len(m.stagedFiles) > 0 {
		h++ // staging line above the box
	}
	return h
}

// WithWorkspace sets the footer cwd chip (GIF-style status bar).
func (m Model) WithWorkspace(ws string) Model { m.workspace = ws; return m }

// --- @file mentions with frecency (GIF prompt/mention) ---

func (m *Model) mentionToken() (int, string, bool) {
	v := m.prompt.Value()
	idx := strings.LastIndex(v, "@")
	if idx < 0 {
		return 0, "", false
	}
	if idx > 0 && v[idx-1] != ' ' && v[idx-1] != '\n' {
		return 0, "", false
	}
	q := v[idx+1:]
	if strings.ContainsAny(q, " \n\t") {
		return 0, "", false
	}
	return idx, q, true
}

func (m *Model) mentionSuggestions() []string {
	_, q, ok := m.mentionToken()
	if !ok || m.cmdState == nil {
		return nil
	}
	lq := strings.ToLower(q)
	var matches []string
	for _, f := range m.cmdState.Files {
		if q == "" || strings.Contains(strings.ToLower(f), lq) {
			matches = append(matches, f)
		}
	}
	sort.Slice(matches, func(i, j int) bool {
		ui, uj := m.mentionUses[matches[i]], m.mentionUses[matches[j]]
		if ui != uj {
			return ui > uj // frecency: most-used mentions first
		}
		return matches[i] < matches[j]
	})
	if len(matches) > 6 {
		matches = matches[:6]
	}
	return matches
}

func (m *Model) acceptMention() bool {
	sugs := m.mentionSuggestions()
	if len(sugs) == 0 {
		return false
	}
	if m.mentionIdx < 0 || m.mentionIdx >= len(sugs) {
		m.mentionIdx = 0
	}
	start, _, _ := m.mentionToken()
	pick := sugs[m.mentionIdx]
	v := m.prompt.Value()
	m.prompt.SetValue(v[:start+1] + pick + " ")
	if m.mentionUses == nil {
		m.mentionUses = map[string]int{}
	}
	m.mentionUses[pick]++
	m.mentionIdx = 0
	m.syncPromptHeight()
	return true
}

// --- Picker dialog (GIF dialog-model/provider) ---

func (m *Model) enterRunPicker(label string, opts []Option, kind string) {
	m.picker = NewSelect(opts)
	m.picker.Filterable = len(opts) > 8
	if m.cmdState != nil {
		if kind == "theme" {
			m.picker.SelectValue(activeTheme)
		} else if kind == "provider" {
			m.picker.SelectValue(m.cmdState.Provider)
		} else {
			m.picker.SelectValue(m.cmdState.Model)
		}
	}
	m.pickMode = true
	m.pickKind = kind
	m.pickLbl = label
}

func themeOptionsList() []Option {
	var out []Option
	for _, n := range themeOrder {
		out = append(out, Option{Name: n, Desc: "", Value: n})
	}
	return out
}

// applyTheme switches the palette, remembers it, and reports via toast.
func (m *Model) applyTheme(name string) tea.Cmd {
	if !SetTheme(name) {
		return m.showToast("unknown theme: "+name, true)
	}
	prefs := LoadPrefs()
	prefs.Theme = name
	savePrefs(prefs)
	return m.showToast("theme: "+name, false)
}

func providerOptionsList() []Option {
	var out []Option
	for _, p := range llm.AllProviders() {
		out = append(out, Option{Name: p.Name + " · " + p.Label, Desc: p.Region + " · " + providerKeyStatus(p), Value: p.Name})
	}
	return out
}

func (m *Model) onModelsRun(msg modelsMsg) (tea.Model, tea.Cmd) {
	// A slow reply for a provider the user already switched away from must
	// not hijack the picker.
	if m.cmdState != nil && msg.provider != "" && msg.provider != m.cmdState.Provider {
		return *m, nil
	}
	if isNoKeyErr(msg.err) {
		if p, ok := llm.Lookup(msg.provider); ok && p.KeyNeeded {
			m.conn = &connectState{prov: p}
			return *m, m.showToast("no key for "+p.Name+" — paste it now", false)
		}
	}
	if msg.err != nil {
		m.transcript.Append(fg(theme.Error).Render("models: " + truncate(msg.err.Error(), 180)))
		if h := errorHint(msg.err.Error()); h != "" {
			m.transcript.Append(fg(theme.Warn).Render(h))
		}
		return *m, m.showToast("could not list models", true)
	}
	if len(msg.models) == 0 {
		m.transcript.Append(fg(theme.Muted).Render("no models reported by " + msg.provider))
		return *m, nil
	}
	opts := make([]Option, 0, len(msg.models))
	for _, id := range msg.models {
		opts = append(opts, Option{Name: id, Value: id})
	}
	m.enterRunPicker("Select model · "+msg.provider, opts, "model")
	return *m, nil
}

func (m *Model) overlayRunPicker(view string, w, h int) string {
	mw := min(72, w-4)
	vis := m.picker.Visible()
	rows := min(max(1, len(vis)), 10)
	extra := 2
	if m.picker.Filterable {
		extra += 2
	}
	mh := max(5, min(rows+extra, h-4))
	listH := mh - extra
	var body string
	if m.picker.Filterable {
		cursor := lipgloss.NewStyle().Foreground(theme.Accent).Render("█")
		f := fg(theme.Accent).Render("› ") + fg(theme.Text).Render(m.picker.Filter) + cursor
		if m.picker.Filter == "" {
			f = fg(theme.Accent).Render("› ") + cursor + fg(theme.Faint).Render(" type to filter")
		}
		body = f + "\n\n"
	}
	body += m.picker.View(mw-2, listH)
	modal := Box(body, mw, mh, BoxOpts{
		Title: m.pickLbl, BottomTitle: "↑↓ select · enter confirm · esc cancel",
		BottomAlign: lipgloss.Center, BorderStyle: "rounded", Focused: true,
	})
	return Overlay(view, modal, (w-mw)/2, max(1, (h-mh)/3))
}

// --- Keybinds help dialog (?) ---

func (m *Model) overlayHelp(view string, w, h int) string {
	row := func(k, d string) string {
		return fg(theme.Accent).Render(padRight(k, 12)) + fg(theme.Muted).Render(d)
	}
	lines := []string{
		row("enter", "run task / confirm"),
		row("tab", "cycle focus content→tabs→prompt"),
		row("[ ]", "switch tab"),
		row("/", "find in transcript"),
		row("ctrl+p / ctrl+k", "command palette: commands/files/models/sessions"),
		row("ctrl+r / ctrl+t", "dictate / speak"),
		row("ctrl+v", "paste clipboard image or text"),
		row("ctrl+x …", "leader: n new · v worktree · o workspaces · e editor · s status · p mcp · g timeline · f find · c compact · x export · d diff · t theme · w close · b sidebar · a plan · i mode · u undo · r redo · y fork · , rename · z stash · k clear queue · m model (cycles -models) · q quit"),
		row("ctrl+o", "open menu: recent sessions"),
		row("alt+↑/↓", "switch session tab"),
		row("↑↓", "scroll · history in prompt"),
		row("`", "debug console"),
		row("?", "this help"),
		row("esc", "blur prompt / close dialog"),
		row("ctrl+c", "quit"),
	}
	bw := min(64, w-4)
	bh := len(lines) + 2
	box := Box(strings.Join(lines, "\n"), bw, bh, BoxOpts{
		Title: "Keybindings", BottomTitle: "esc close", BottomAlign: lipgloss.Center,
		BorderStyle: "rounded", Focused: true, PadX: 1,
	})
	return Overlay(view, box, (w-bw)/2, max(1, (h-bh)/3))
}

// --- Session rail (GIF session-tabs rail, single-session form) ---

func (m *Model) railH() int {
	if m.submitFn != nil {
		if len(m.sessTabs) > 0 || len(m.live) > 1 {
			return 2
		}
		return 1
	}
	return 0
}

func (m *Model) sessionRailView(w int) string {
	label := "workspace"
	if m.workspace != "" {
		label = filepath.Base(m.workspace)
	}
	task := "new session"
	if m.sessionNo > 0 {
		task = fmt.Sprintf("task #%d", m.sessionNo)
	}
	left := fg(theme.Accent).Render(" ▣ session") + fg(theme.Muted).Render(fmt.Sprintf(" · %s · %s", label, task))
	right := ""
	if m.cmdState != nil {
		right = orDash(m.cmdState.Provider)
		if m.cmdState.Model != "" {
			right += " · " + m.cmdState.Model
		}
		if m.cmdState.Mode != "" && m.cmdState.Mode != "build" {
			right += " · mode:" + m.cmdState.Mode
		}
	}
	if c := ctxChip(m.lastCtxIn, contextLimit()); c != "" {
		right = c + " · " + right
	}
	if u := m.usage.Chip(); u != "" {
		right = u + " · " + right
	}
	return barStyled(w, left, fg(theme.Muted).Render(right+" "))
}

// EnableSessionPrompt turns the run screen into a persistent session:
// prompt focused, attachments from state, optional auto-submit of the
// preset task (m.task) via Init.
func (m *Model) EnableSessionPrompt(st *commands.State, tts, stt audio.Client, submit func(task string, images []string, plan bool), resume func(id string) error) {
	m.cmdState = st
	m.tts, m.stt = tts, stt
	m.submitFn = submit
	m.resumeFn = resume
	m.ensureLive()
	m.attachments = append([]string{}, st.Images...)
	m.focus = focusPrompt
	m.prompt.Focus() // synchronous: textarea ignores keys until focused
	if m.task == "" {
		m.running = false
	} else {
		m.autoTask = m.task
	}
}

func (m *Model) syncPromptHeight() {
	h := strings.Count(m.prompt.Value(), "\n") + 1
	if h < 1 {
		h = 1
	}
	if h > 3 {
		h = 3
	}
	if h != m.prompt.Height() {
		m.prompt.SetHeight(h)
		m.layout()
	}
}

func (m *Model) tryAttachSession(s string) bool {
	p := ImagePathOf(s)
	if p == "" {
		return false
	}
	for _, a := range m.attachments {
		if a == p {
			return true
		}
	}
	m.attachments = append(m.attachments, p)
	if m.cmdState != nil {
		m.cmdState.Images = append([]string{}, m.attachments...)
	}
	// Show what was attached so a wrong paste is noticed before sending.
	m.transcript.Append(thumbText(p, 32, 8))
	return true
}

func (m *Model) promptKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "enter":
		return m.promptEnter()
	case "esc":
		if m.running && m.interruptFn != nil {
			return *m, m.interruptRun()
		}
		m.focus = focusContent
		m.prompt.Blur()
		return *m, nil
	case "tab":
		if m.acceptMention() {
			return *m, nil
		}
		m.focus = focusContent
		m.prompt.Blur()
		return *m, nil
	case "shift+tab":
		// Pi parity: Shift+Tab in the prompt cycles the thinking level.
		// (Tab-focus navigation remains available via Tab from content.)
		return *m, m.cycleThinking()
	case "ctrl+l":
		return *m, m.sessionSlash("/models")
	case "ctrl+k", "ctrl+p":
		return *m, m.openSpotlight()
	case "ctrl+r":
		return *m, m.toggleRecordCmd()
	case "ctrl+t":
		return *m, m.speakPromptCmd()
	case "ctrl+v":
		return *m, pasteCmd()
	case "up", "down":
		if sugs := m.mentionSuggestions(); len(sugs) > 0 {
			if msg.String() == "up" && m.mentionIdx > 0 {
				m.mentionIdx--
			}
			if msg.String() == "down" && m.mentionIdx < len(sugs)-1 {
				m.mentionIdx++
			}
			return *m, nil
		}
		if m.historyKey(msg.String()) {
			return *m, nil
		}
	}
	if msg.Paste && len(msg.Runes) > 0 {
		s := string(msg.Runes)
		if m.tryAttachSession(s) {
			return *m, nil
		}
		m.prompt.SetValue(m.prompt.Value() + s)
		m.syncPromptHeight()
		return *m, nil
	}
	if msg.Type == tea.KeyRunes && len(msg.Runes) > 3 && m.tryAttachSession(string(msg.Runes)) {
		return *m, nil
	}
	var cmd tea.Cmd
	m.prompt, cmd = m.prompt.Update(msg)
	m.syncPromptHeight()
	return *m, cmd
}

// shellBangMsg carries a finished !shell command (pi/OpenCode parity):
// !cmd runs and its output joins the conversation; !!cmd runs silently
// (transcript only, never sent to the model).
type shellBangMsg struct {
	cmd    string
	out    string
	silent bool
	err    error
}

// parseBang splits a !/!! shell line from a regular prompt.
func parseBang(v string) (cmd string, silent bool, ok bool) {
	if !strings.HasPrefix(v, "!") {
		return "", false, false
	}
	rest := strings.TrimSpace(v[1:])
	if strings.HasPrefix(rest, "!") {
		silent = true
		rest = strings.TrimSpace(rest[1:])
	}
	if rest == "" {
		return "", false, false
	}
	return rest, silent, true
}

// cycleThinking advances the session thinking level (pi Shift+Tab parity)
// and toasts the new level. The level lives on cmdState and is applied by
// the submit closure in cmd/gif (cfg2.reasoningEffort).
func (m *Model) cycleThinking() tea.Cmd {
	if m.cmdState == nil {
		m.cmdState = &commands.State{Provider: m.provider, Model: m.model}
	}
	m.cmdState.Thinking = commands.NextThinking(m.cmdState.Thinking)
	return m.showToast("thinking: "+m.cmdState.Thinking, false)
}

func (m *Model) promptEnter() (tea.Model, tea.Cmd) {
	v := strings.TrimSpace(m.prompt.Value())
	if v == "" {
		if !m.running {
			return *m, tea.Quit
		}
		return *m, nil
	}
	if m.acceptMention() {
		return *m, nil // first Enter completes the @mention; second submits
	}
	if m.permsAddKind != "" {
		// Composing a new rule from the permissions panel (issue #72):
		// the prompt text IS the rule; save it, then re-open the panel.
		kind := m.permsAddKind
		m.permsAddKind = ""
		m.prompt.SetValue("")
		m.syncPromptHeight()
		if PermissionsHandler != nil {
			if _, err := PermissionsHandler(kind + " " + v); err != nil {
				return *m, m.showToast(truncate(err.Error(), 120), true)
			}
		}
		return *m, m.openPermissionsDialog()
	}
	if cmdText, silent, ok := parseBang(v); ok {
		m.prompt.SetValue("")
		m.syncPromptHeight()
		ws := m.workspace
		return *m, func() tea.Msg {
			out, err := tools.RunShell(context.Background(), ws, cmdText, 120*time.Second)
			return shellBangMsg{cmd: cmdText, out: out, silent: silent, err: err}
		}
	}
	// Record history (skip consecutive duplicates).
	if len(m.history) == 0 || m.history[len(m.history)-1] != v {
		m.history = append(m.history, v)
	}
	m.histIdx = len(m.history)
	m.histShown = ""
	if strings.HasPrefix(v, "/") {
		m.prompt.SetValue("")
		m.syncPromptHeight()
		return *m, m.sessionSlash(v)
	}
	if m.submitFn == nil {
		return *m, m.showToast("session prompt not enabled in this mode — esc blurs, ctrl+c quits", true)
	}
	if m.running {
		m.pendingQ = append(m.pendingQ, v)
		m.prompt.SetValue("")
		m.syncPromptHeight()
		m.transcript.Append(fg(theme.Muted).Render(fmt.Sprintf("queued #%d for after this run: %s (ctrl+x k clears · /steer <msg> redirects the running task now)", len(m.pendingQ), truncate(v, 100))))
		m.layout()
		return *m, nil
	}
	return *m, m.startSubmit(v)
}

func (m *Model) startSubmit(v string) tea.Cmd {
	m.sessionNo++
	m.task = v
	if m.cmdState != nil {
		m.cmdState.Task = v
	}
	ww := m.width - m.sidebarWidth()
	if ww < 20 {
		ww = 20
	}
	m.transcript.Append(userMsgStyle.Width(ww).Render("❯ " + v))
	m.running = true
	// The box stays editable during the run: typing goes into a queue.
	m.focus = focusPrompt
	m.prompt.Focus()
	m.turns = 0
	m.shownTurn = 0
	m.planSteps = nil
	m.planCurrent = 0
	m.diffAdd = 0
	m.diffDel = 0
	m.prompt.SetValue("")
	m.syncPromptHeight()
	sendText := v
	if len(m.stagedFiles) > 0 {
		sendText += "\n\nStaged files (read these first):\n"
		for _, f := range m.stagedFiles {
			sendText += "- " + f + "\n"
		}
		m.stagedFiles = nil
	}
	fn := m.submitter()
	if m.cmdState != nil {
		commands.PublishSelection(m.cmdState.Provider, m.cmdState.Model)
	}
	imgs := append([]string{}, m.attachments...)
	plan := m.cmdState != nil && m.cmdState.Plan
	m.layout()
	if fn == nil {
		return nil
	}
	return func() tea.Msg {
		fn(sendText, imgs, plan)
		return nil
	}
}

func (m *Model) sessionSlash(line string) tea.Cmd {
	if m.cmdState == nil {
		m.cmdState = &commands.State{Provider: m.provider, Model: m.model}
	}
	// Dialog-backed commands: /models fetches async then opens the picker;
	// bare /provider opens the provider picker directly.
	if f := strings.Fields(line); len(f) > 0 && f[0] == "/mcp" {
		return m.mcpSlash(f[1:])
	}
	if f := strings.Fields(line); len(f) > 0 && f[0] == "/connect" {
		if len(f) > 1 {
			return m.openConnect(f[1])
		}
		m.enterRunPicker("Connect a provider (key stored in auth.json)", connectOptions(), "connect")
		return nil
	}
	if f := strings.Fields(line); len(f) > 0 && f[0] == "/rename" {
		return m.renameLiveSession(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "/rename")))
	}
	switch strings.TrimSpace(line) {
	case "/preview":
		return m.openPreviewDialog(0)
	case "/skills":
		m.openLearningDialog("Skills the agent learned", false)
		return nil
	case "/memory":
		m.openLearningDialog("Persistent memory", true)
		return nil
	case "/fork":
		return m.forkLiveSession()
	case "/stash":
		return m.stashCmd()
	case "/undo":
		return m.undoCmd()
	case "/redo":
		return m.redoCmd()
	}
	switch strings.TrimSpace(line) {
	case "/models":
		prov := m.cmdState.Provider
		return func() tea.Msg {
			ctx, cancel := modelsCtx()
			defer cancel()
			ms, err := llm.ListModelsFor(ctx, prov)
			return modelsMsg{provider: prov, models: ms, err: err}
		}
	case "/provider":
		m.enterRunPicker("Select provider", providerOptionsList(), "provider")
		return nil
	case "/permissions":
		if PermissionsSnapshot != nil {
			return m.openPermissionsDialog()
		}
		// No snapshot installed: fall through to the text listing below.
	}
	cb := commands.Callbacks{
		Paste: ClipboardImagePath,
		Unattach: func(i int) bool {
			if i < 0 {
				m.attachments = nil
			} else if i < len(m.attachments) {
				m.attachments = append(append([]string{}, m.attachments[:i]...), m.attachments[i+1:]...)
			}
			return true
		},
		Attach: func(p string) error {
			// Images attach as vision; any other existing file is staged
			// and sent with the next task as context.
			if m.tryAttachSession(p) || m.stageFile(p) {
				return nil
			}
			return fmt.Errorf("not an existing file: %s", p)
		},
		Speak: func(text string) error {
			if m.tts == nil {
				return fmt.Errorf("TTS not configured (GIF_TTS_PROVIDER + key)")
			}
			data, ext, err := m.tts.Speak(context.Background(), text)
			if err != nil {
				return err
			}
			_, _, err = audio.Play(context.Background(), data, ext)
			return err
		},
		Dictate: func() (string, error) {
			return "", fmt.Errorf("press Ctrl+R to dictate in the session prompt")
		},
		Models: func() ([]string, error) {
			return llm.ListModelsFor(context.Background(), m.cmdState.Provider)
		},
		Clear: func() {
			m.transcript.Clear()
			m.changes.Clear()
		},
		Resume: func(id string) error {
			return m.resume(id)
		},
		Restore:     m.restoreCheckpoint,
		Cost:        func() string { return m.usage.Report() },
		Permissions: m.permissionsCmd,
		Update:      UpdateHandler,
	}
	res, err := commands.Execute(context.Background(), m.cmdState, cb, line)
	if err != nil {
		m.transcript.Append(fg(theme.Error).Render(truncate(err.Error(), 200)))
		return nil
	}
	for _, ln := range strings.Split(res.Output, "\n") {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		m.transcript.Append(fg(theme.Muted).Render(truncate(ln, 300)))
	}
	switch {
	case res.Quit:
		return tea.Quit
	case res.Action == "run":
		return m.startSubmit(m.cmdState.Task)
	}
	return nil
}

func (m *Model) toggleRecordCmd() tea.Cmd {
	if m.recording {
		rec, stt := m.rec, m.stt
		return func() tea.Msg {
			data, err := rec.Stop()
			if err != nil {
				return transcriptMsg{err: err}
			}
			if stt == nil {
				return transcriptMsg{err: fmt.Errorf("STT not configured (GIF_STT_PROVIDER + key)")}
			}
			text, err := stt.Transcribe(context.Background(), data, "recording.wav")
			return transcriptMsg{text: text, err: err}
		}
	}
	return func() tea.Msg {
		rec, err := audio.StartRecorder(context.Background())
		return recordStartedMsg{rec: rec, err: err}
	}
}

func (m *Model) speakPromptCmd() tea.Cmd {
	text := strings.TrimSpace(m.prompt.Value())
	if text == "" {
		return m.showToast("nothing to speak — type something first", true)
	}
	tts := m.tts
	if tts == nil {
		return func() tea.Msg {
			return speakDoneMsg{err: fmt.Errorf("TTS not configured (GIF_TTS_PROVIDER + key)")}
		}
	}
	return func() tea.Msg {
		data, ext, err := tts.Speak(context.Background(), text)
		if err != nil {
			return speakDoneMsg{err: err}
		}
		path, played, err := audio.Play(context.Background(), data, ext)
		return speakDoneMsg{path: path, played: played, err: err}
	}
}

func (m *Model) historyKey(k string) bool {
	v := m.prompt.Value()
	browsing := v != "" && v == m.histShown
	if v != "" && !browsing {
		return false
	}
	if len(m.history) == 0 {
		return false
	}
	switch k {
	case "up":
		if m.histIdx > 0 {
			m.histIdx--
		}
	case "down":
		if !browsing {
			return false
		}
		m.histIdx++
		if m.histIdx >= len(m.history) {
			m.histIdx = len(m.history)
			m.histShown = ""
			m.prompt.SetValue("")
			m.syncPromptHeight()
			return true
		}
	}
	m.histShown = m.history[m.histIdx]
	m.prompt.SetValue(m.histShown)
	m.prompt.CursorEnd()
	m.syncPromptHeight()
	return true
}

// Async message handlers (voice/clipboard), mirroring compose behavior.
func (m *Model) onRecordStarted(msg recordStartedMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		return *m, m.showToast("mic error: "+msg.err.Error(), true)
	}
	m.rec = msg.rec
	m.recording = true
	return *m, m.showToast("recording… ctrl+r again to stop & transcribe", false)
}

func (m *Model) onTranscriptMsg(msg transcriptMsg) (tea.Model, tea.Cmd) {
	m.recording = false
	m.rec = nil
	if msg.err != nil {
		return *m, m.showToast("transcribe error: "+msg.err.Error(), true)
	}
	if strings.TrimSpace(msg.text) != "" {
		m.prompt.SetValue(m.prompt.Value() + msg.text)
		m.syncPromptHeight()
		return *m, m.showToast("dictated into prompt", false)
	}
	return *m, nil
}

func (m *Model) onSpeakDone(msg speakDoneMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		return *m, m.showToast("tts error: "+msg.err.Error(), true)
	}
	return *m, m.showToast(fmt.Sprintf("spoke (saved %s, played=%v)", msg.path, msg.played), false)
}

func (m *Model) onClipboardMsg(msg clipboardMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		return *m, m.showToast("clipboard: "+msg.err.Error(), true)
	}
	if msg.image != "" && m.tryAttachSession(msg.image) {
		return *m, m.showToast("image pasted: "+filepath.Base(msg.image), false)
	}
	if m.tryAttachSession(msg.text) {
		return *m, m.showToast("image attached: "+filepath.Base(ImagePathOf(msg.text)), false)
	}
	if strings.TrimSpace(msg.text) != "" {
		m.prompt.SetValue(m.prompt.Value() + strings.TrimSpace(msg.text))
		m.syncPromptHeight()
	}
	return *m, nil
}

func (m *Model) promptBoxView(w int) string {
	title := "Task"
	if m.running {
		title = "Task · running (type to queue)"
	}
	bottom := ""
	if n := len(m.pendingQ); n > 0 {
		bottom = fmt.Sprintf("⏳ %d queued", n)
	}
	if n := len(m.attachments); n > 0 {
		if bottom != "" {
			bottom += " · "
		}
		if n == 1 {
			bottom += "🖼 " + filepath.Base(m.attachments[0])
		} else {
			bottom += fmt.Sprintf("🖼 %d attached", n)
		}
	}
	if m.cmdState != nil && m.cmdState.MCP {
		if bottom != "" {
			bottom += " · "
		}
		bottom += "mcp"
	}
	if m.cmdState != nil {
		prov := orDash(m.cmdState.Provider)
		if m.cmdState.Model != "" {
			prov += " · " + m.cmdState.Model
		}
		if bottom != "" {
			bottom += " · "
		}
		bottom += prov
	}
	box := Box(m.prompt.View(), w, m.promptBoxH(), BoxOpts{
		Title: title, BottomTitle: bottom, BottomAlign: lipgloss.Right,
		BorderStyle: "rounded", Focused: m.focus == focusPrompt, PadX: 1,
	})
	var prefix []string
	if len(m.stagedFiles) > 0 {
		var chips []string
		for _, f := range m.stagedFiles {
			chips = append(chips, fg(theme.Accent).Render("📎 "+f))
		}
		prefix = append(prefix, fg(theme.Faint).Render("staged: ")+strings.Join(chips, "  "))
	}
	if sugs := m.mentionSuggestions(); len(sugs) > 0 {
		var parts []string
		for i, s := range sugs {
			if i == m.mentionIdx {
				parts = append(parts, fg(theme.Accent).Render("> @"+s))
			} else {
				parts = append(parts, fg(theme.Muted).Render("@"+s))
			}
		}
		prefix = append(prefix, fg(theme.Faint).Render("▸ ")+strings.Join(parts, "  "))
	}
	if len(prefix) > 0 {
		return strings.Join(prefix, "\n") + "\n" + box
	}
	return box
}

// leaderChord runs the key pressed after the ctrl+x leader. Any key that is
// not a known chord just cancels the leader (GIF behaviour).
func (m Model) leaderChord(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "n":
		if m.submitSess != nil {
			return m, m.newLiveSession()
		}
		m.transcript.Clear()
		m.changes.Clear()
		m.sessTab = 0
		m.layout()
		return m, m.showToast("new session view", false)
	case "l":
		return m, m.openSessionsDialog()
	case "m":
		// With a -models scope, cycle it (pi Ctrl+P); otherwise pick.
		if next := commands.NextModel(m.cmdState); next != "" {
			return m, m.showToast("model: "+next+" (applies to the next task)", false)
		}
		return m, m.sessionSlash("/models")
	case "t":
		m.enterRunPicker("Themes", themeOptionsList(), "theme")
		return m, nil
	case "b":
		m.sideHidden = !m.sideHidden
		m.layout()
		return m, nil
	case "a":
		if m.cmdState != nil {
			m.cmdState.Plan = !m.cmdState.Plan
			state := "off"
			if m.cmdState.Plan {
				state = "on"
			}
			return m, m.showToast("plan mode "+state, false)
		}
	case "i":
		// Cycle the agent mode (build -> plan -> readonly), OpenCode
		// primary-agent parity. Applies to the next submit; /mode sets
		// an exact mode.
		if m.cmdState != nil {
			modes := project.AllModes()
			cur := project.NormalizeModeName(m.cmdState.Mode)
			next := modes[0].Name
			for i, md := range modes {
				if md.Name == cur {
					next = modes[(i+1)%len(modes)].Name
					break
				}
			}
			m.cmdState.Mode = next
			return m, m.showToast("agent mode: "+next, false)
		}
	case "h":
		m.showHelp = true
	case "s":
		m.openStatusDialog()
	case "p":
		m.openMCPDialog()
	case "c":
		commands.RequestCompact()
		return m, m.showToast("history will be compacted at the start of the next task", false)
	case "f":
		if m.tabs.Index == tabSession {
			m.tabs.Index = tabTranscript
		}
		m.searching, m.query, m.matches, m.matchIdx = true, "", nil, 0
		m.focus = focusContent
		m.prompt.Blur()
		return m, nil
	case "g":
		return m, m.openTimeline()
	case "x":
		path, err := m.exportTranscript()
		if err != nil {
			return m, m.showToast("export failed: "+truncate(err.Error(), 80), true)
		}
		return m, m.showToast("exported → "+path, false)
	case "d":
		w, h := m.dims()
		return m, m.openDiffViewer(w, h)
	case "v":
		return m, m.openLiveSession(true)
	case "o":
		m.openWorkspacesDialog()
	case "e":
		return m, m.editPromptCmd()
	case "w":
		if m.sessTab > 0 {
			m.closeSessionTab()
			return m, nil
		}
		return m, m.closeLiveSession()
	case "y":
		return m, m.forkLiveSession()
	case ",":
		m.prompt.SetValue("/rename ")
		m.syncPromptHeight()
		m.focus = focusPrompt
		return m, m.prompt.Focus()
	case "z":
		return m, m.stashCmd()
	case "u":
		return m, m.undoCmd()
	case "r":
		return m, m.redoCmd()
	case "k":
		if len(m.pendingQ) == 0 {
			return m, m.showToast("queue is empty", true)
		}
		n := len(m.pendingQ)
		m.pendingQ = nil
		m.layout()
		return m, m.showToast(fmt.Sprintf("cleared %d queued task(s)", n), false)
	case "q":
		return m.quit()
	}
	return m, nil
}

// mcpSlash implements /mcp, /mcp add NAME CMD|URL and /mcp remove NAME against
// the workspace's gif.yaml (changes apply to the next run).
func (m *Model) mcpSlash(args []string) tea.Cmd {
	if m.cmdState == nil || m.cmdState.Workspace == "" {
		return m.showToast("no workspace configured", true)
	}
	root := m.cmdState.Workspace
	if len(args) == 0 {
		m.openMCPDialog()
		return nil
	}
	switch args[0] {
	case "add":
		if len(args) < 3 {
			return m.showToast("usage: /mcp add NAME COMMAND-OR-URL", true)
		}
		if err := config.AddMCPServer(root, args[1], strings.Join(args[2:], " ")); err != nil {
			return m.showToast("mcp: "+truncate(err.Error(), 90), true)
		}
		m.openMCPDialog()
		return m.showToast("added MCP server "+args[1]+" (used by the next run)", false)
	case "remove", "rm":
		if len(args) != 2 {
			return m.showToast("usage: /mcp remove NAME", true)
		}
		ok, err := config.RemoveMCPServer(root, args[1])
		if err != nil {
			return m.showToast("mcp: "+truncate(err.Error(), 90), true)
		}
		if !ok {
			return m.showToast("no MCP server named "+args[1], true)
		}
		m.openMCPDialog()
		return m.showToast("removed MCP server "+args[1], false)
	}
	return m.showToast("usage: /mcp [add NAME CMD|URL | remove NAME]", true)
}

// restoreCheckpoint implements /restore: describe, then (on confirmation)
// roll the workspace back to a run checkpoint and load that run's transcript
// as context for the next submit.
func (m *Model) restoreCheckpoint(runID string, seq int, apply bool) (string, error) {
	ws := m.workspace
	if m.cmdState != nil && m.cmdState.Workspace != "" {
		ws = m.cmdState.Workspace
	}
	if ws == "" {
		return "", fmt.Errorf("no workspace in this screen")
	}
	if !store.ValidRunID(runID) {
		return "", fmt.Errorf("invalid run id %q (see /sessions)", runID)
	}
	seqs := heal.Checkpoints(ws, runID)
	if len(seqs) == 0 {
		return "", fmt.Errorf("run %s has no checkpoints", runID)
	}
	if seq == 0 {
		seq = seqs[0] // first checkpoint = state before the run's first change
	}
	if !apply {
		return fmt.Sprintf("restore would overwrite workspace files with run %s checkpoint %03d (available: %v); files created since will be removed.\nConfirm with: /restore %s %d yes", runID, seq, seqs, runID, seq), nil
	}
	if err := heal.RestoreRun(ws, runID, seq); err != nil {
		return "", err
	}
	msg := fmt.Sprintf("restored workspace to run %s checkpoint %03d", runID, seq)
	if err := m.resume(runID); err != nil {
		return msg + " (transcript not loaded: " + err.Error() + ")", nil
	}
	return msg + "; its transcript is now context for the next task", nil
}

// PermissionsHandler is installed by the harness: it lists or edits the
// persisted allow/ask/deny rules ("" lists; "allow RULE", "ask RULE",
// "deny RULE", "remove RULE" edit; add "workspace" as a last word to write
// the workspace file instead of the user file).
var PermissionsHandler func(args string) (string, error)

// PermissionsSnapshot, when installed, feeds the /permissions rule panel
// (list/edit/remove). nil falls back to the text listing.
var PermissionsSnapshot func() (allow, ask, deny, sess []string)

func (m *Model) permissionsCmd(args string) (string, error) {
	if PermissionsHandler == nil {
		return "", fmt.Errorf("no permission store in this build")
	}
	return PermissionsHandler(args)
}
