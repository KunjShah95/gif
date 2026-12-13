package tui

import (
	"context"
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/KunjShah95/gif/internal/audio"
	"github.com/KunjShah95/gif/internal/commands"
	"github.com/KunjShah95/gif/internal/llm"
	"github.com/KunjShah95/gif/internal/tools"
)

// Compose messages (async voice/clipboard results)
type recordStartedMsg struct {
	rec *audio.Recorder
	err error
}
type transcriptMsg struct {
	text string
	err  error
}
type speakDoneMsg struct {
	path   string
	played bool
	err    error
}
type clipboardMsg struct {
	text  string
	image string // path of an image saved from the clipboard bitmap
	err   error
}

const (
	focusInput = iota
	focusOutput
)

// ComposeModel is the pre-run screen, laid out like an OpenTUI app:
// header bar · ASCIIFont welcome or bordered Output ScrollBox · bordered
// Task Textarea · status line · key-hint status bar. Select pickers
// (/provider, Ctrl+P palette) open as centred modal Boxes; the debug
// console overlays the bottom. Tab moves focus between Task and Output.
type ComposeModel struct {
	input       textarea.Model
	spin        spinner.Model
	tts         audio.Client
	stt         audio.Client
	ctx         context.Context
	rec         *audio.Recorder
	recording   bool
	attachments []string
	output      ScrollBox
	console     Console
	focus       int
	status      string
	task        string
	done        bool
	cancelled   bool
	width       int
	height      int

	cmdState *commands.State
	// task history (↑/↓ in an empty Task box) and transient toasts
	history   []string
	histIdx   int
	histShown string
	toast     string
	toastErr  bool
	// modal Select (provider picker / Ctrl+P command palette)
	sugIdx   int // highlighted slash-autocomplete suggestion
	pickMode bool
	pickKind string // "provider" | "commands"
	pickLbl  string
	picker   Select
	conn     *connectState // /connect masked API-key dialog
}

func NewCompose(ctx context.Context, tts, stt audio.Client, initialTask string) ComposeModel {
	return NewComposeWithState(ctx, tts, stt, initialTask, &commands.State{Task: initialTask})
}

func NewComposeWithState(ctx context.Context, tts, stt audio.Client, initialTask string, state *commands.State) ComposeModel {
	captureStdLog()
	if state == nil {
		state = &commands.State{}
	}
	if state.Task == "" {
		state.Task = initialTask
	}
	ti := textarea.New()
	ti.ShowLineNumbers = false
	ti.Prompt = ""
	ti.Placeholder = "Describe the coding task… (enter to run, / for commands)"
	ti.CharLimit = 4000
	ti.SetHeight(3)
	ti.SetWidth(72)
	ti.FocusedStyle.CursorLine = lipgloss.NewStyle()
	ti.FocusedStyle.Placeholder = fg(theme.Faint)
	ti.BlurredStyle.Placeholder = fg(theme.Faint)
	// Enter submits, so newline needs its own keys (alt+enter / ctrl+j).
	ti.KeyMap.InsertNewline.SetKeys("alt+enter", "ctrl+j")
	ti.SetValue(initialTask)
	// Focus here, not in Init: Init has a value receiver, so focusing there
	// only focused a discarded copy and the textarea ignored all typing.
	ti.Focus()
	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = fg(theme.Error)
	m := ComposeModel{
		input: ti, spin: s, ctx: ctx, tts: tts, stt: stt, cmdState: state,
		output:  NewScrollBox(true),
		console: NewConsole(),
		status:  "ready",
	}
	m.history = LoadPrefs().History
	m.histIdx = len(m.history)
	m.layout()
	return m
}

func (m ComposeModel) Task() string     { return m.task }
func (m ComposeModel) Images() []string { return m.attachments }
func (m ComposeModel) Cancelled() bool  { return m.cancelled }
func (m ComposeModel) State() *commands.State {
	return m.cmdState
}
func (m ComposeModel) Init() tea.Cmd { return tea.Batch(textarea.Blink, m.spin.Tick) }

func (m ComposeModel) dims() (w, h int) {
	w, h = m.width, m.height
	if w == 0 {
		w = 80
	}
	if h == 0 {
		h = 24
	}
	return w, h
}

// middleHeight is the flex-grow area between header and Task box.
func (m ComposeModel) middleHeight() int {
	_, h := m.dims()
	return max(3, h-1-(m.input.Height()+2)-2) // header, task box, status line, bar
}

// welcomeBoxW is the centered home-screen prompt width (GIF home).
func welcomeBoxW(w int) int {
	bw := min(76, max(24, w*62/100))
	if bw > w-4 {
		bw = max(16, w-4)
	}
	return bw
}

func (m *ComposeModel) layout() {
	w, _ := m.dims()
	boxW := w
	if m.output.Len() == 0 {
		boxW = welcomeBoxW(w)
	}
	// Textarea width is the box interior (borders + padding reserve 4
	// columns). Never clamp it above the interior: at narrow terminal
	// widths that clips whatever the user types. Width is owned here, not
	// in View — a textarea copied in View shares its viewport pointer, so
	// SetWidth on the copy silently resizes the real input.
	m.input.SetWidth(max(1, boxW-4))
	m.output.SetSize(w-2, m.middleHeight()-2)
}

func (m *ComposeModel) appendOutput(s string) {
	if strings.TrimSpace(s) == "" {
		return
	}
	m.output.Append(fg(theme.Text).Render(strings.TrimRight(s, "\n")))
	m.layout() // leaving the welcome state widens the Task box
}

func (m *ComposeModel) setFocus(f int) tea.Cmd {
	m.focus = f
	if f == focusInput {
		return m.input.Focus()
	}
	m.input.Blur()
	return nil
}

func (m *ComposeModel) tryAttach(s string) bool {
	p := ImagePathOf(s)
	if p == "" {
		return false
	}
	for _, a := range m.attachments {
		if a == p {
			m.status = "already attached: " + p
			return true
		}
	}
	m.attachments = append(m.attachments, p)
	m.cmdState.Images = append([]string{}, m.attachments...)
	m.status = "🖼 attached: " + p
	m.output.Append(thumbText(p, 32, 8))
	Logf(LevelInfo, "attached image %s", p)
	return true
}

func providerOptions() []Option {
	var out []Option
	for _, p := range llm.AllProviders() {
		out = append(out, Option{Name: p.Name, Desc: p.Label + " · " + p.Region + " · " + providerKeyStatus(p), Value: p.Name})
	}
	return out
}

func commandOptions() []Option {
	var out []Option
	for _, c := range commands.All {
		out = append(out, Option{Name: "/" + c.Name, Desc: c.Desc, Value: c.Name})
	}
	return out
}

func (m *ComposeModel) enterPick(kind, label string, opts []Option) {
	m.pickMode = true
	m.pickKind = kind
	m.pickLbl = label
	m.picker = NewSelect(opts)
	m.picker.Filterable = kind == "commands"
	if kind == "provider" {
		m.picker.SelectValue(m.cmdState.Provider)
	}
}

func (m *ComposeModel) slashExecute(line string) tea.Cmd {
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
			if !m.tryAttach(p) {
				return fmt.Errorf("not an existing image file: %s", p)
			}
			return nil
		},
		Speak: func(text string) error {
			if m.tts == nil {
				return fmt.Errorf("TTS not configured (GIF_TTS_PROVIDER + key)")
			}
			data, ext, err := m.tts.Speak(m.ctx, text)
			if err != nil {
				return err
			}
			path, played, err := audio.Play(m.ctx, data, ext)
			m.status = fmt.Sprintf("🔊 spoke (saved %s, played=%v)", path, played)
			return err
		},
		Dictate: func() (string, error) {
			return "", fmt.Errorf("press Ctrl+R to dictate in the TUI")
		},
		Models: func() ([]string, error) {
			return llm.ListModelsFor(m.ctx, m.cmdState.Provider)
		},
		Tools: func() string {
			var names []string
			for _, s := range tools.Schemas() {
				names = append(names, s.Name)
			}
			return "tools: " + strings.Join(names, ", ") + " (native + MCP)"
		},
		Clear:  func() { m.output.Clear(); m.layout() },
		Update: UpdateHandler,
	}
	m.output.Append(headerStyle.Render("› ") + fg(theme.Accent).Render(line))
	m.layout() // first output leaves the welcome state: widen the Task box
	if name, args, _ := commands.Parse(line); (name == "model" && args == "") || name == "models" {
		m.status = "loading models from " + orDash(m.cmdState.Provider) + "…"
		return m.loadModels()
	}
	if name, args, _ := commands.Parse(line); name == "connect" {
		if args = strings.TrimSpace(args); args != "" {
			return m.openConnect(strings.Fields(args)[0])
		}
		m.enterPick("connect", "Connect a provider (key stored in auth.json)", connectOptions())
		return nil
	}
	Logf(LevelDebug, "slash %s", line)
	res, err := commands.Execute(m.ctx, m.cmdState, cb, line)
	if err != nil {
		m.output.Append(fg(theme.Error).Render(err.Error()))
		Logf(LevelError, "%s: %v", line, err)
		return nil
	}
	var toastCmd tea.Cmd
	if name, args, _ := commands.Parse(line); (name == "model" || name == "provider") && args != "" {
		rememberSession(m.cmdState, "")
		toastCmd = m.showToast(name+" · "+strings.TrimSpace(args), false)
	}
	switch name, _, _ := commands.Parse(line); name {
	case "status":
		m.output.Append(m.statusCard())
	case "help":
		m.output.Append(helpTable())
	default:
		m.appendOutput(res.Output)
	}
	if res.Action == "pick_providers" {
		m.enterPick("provider", "Select provider", providerOptions())
	}
	switch {
	case res.Quit:
		if m.recording && m.rec != nil {
			go m.rec.Stop() // never orphan ffmpeg on exit
		}
		m.cancelled = true
		return tea.Quit
	case res.Action == "run":
		rememberSession(m.cmdState, m.cmdState.Task)
		m.task = m.cmdState.Task
		m.done = true
		return tea.Quit
	}
	return toastCmd
}

// pickKey handles keys while a modal Select is open.
func (m ComposeModel) pickKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	if k == "esc" {
		m.pickMode = false
		return m, nil
	}
	_, selected := m.picker.HandleKey(k, msg.Runes)
	if !selected {
		return m, nil
	}
	opt, _ := m.picker.Selected()
	m.pickMode = false
	if m.pickKind == "model" {
		m.cmdState.Model = opt.Value
		m.status = "model set: " + opt.Value
		m.appendOutput("model set: " + opt.Value)
		rememberSession(m.cmdState, "")
		return m, m.showToast("model · "+opt.Value, false)
	}
	if m.pickKind == "connect" {
		return m, m.openConnect(opt.Value)
	}
	if m.pickKind == "provider" {
		if m.cmdState.Provider != opt.Value {
			m.cmdState.Model = "" // a model id from another vendor is stale
		}
		m.cmdState.Provider = opt.Value
		if p, ok := llm.Lookup(opt.Value); ok {
			m.cmdState.BaseURL = p.BaseURL
		}
		m.status = "provider set: " + opt.Value
		m.appendOutput("provider set: " + opt.Value)
		Logf(LevelInfo, "provider set %s", opt.Value)
		rememberSession(m.cmdState, "")
		return m, m.showToast("provider · "+opt.Value, false)
	}
	// command palette: bare commands execute, arg-taking ones insert
	switch {
	case bareCommands[opt.Value]:
		cmd := m.slashExecute("/" + opt.Value)
		return m, tea.Batch(cmd, m.setFocus(focusInput))
	default:
		m.input.SetValue("/" + opt.Value + " ")
		m.input.CursorEnd()
		m.status = "type arguments then enter"
		return m, m.setFocus(focusInput)
	}
}

func (m ComposeModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.layout()
		return m, nil
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd
	case recordStartedMsg:
		if msg.err != nil {
			m.status = "mic error: " + msg.err.Error()
			Logf(LevelError, "mic: %v", msg.err)
		} else {
			m.rec = msg.rec
			m.recording = true
			m.status = "recording… press ctrl+r again to stop & transcribe"
		}
		return m, nil
	case transcriptMsg:
		m.recording = false
		m.rec = nil
		if msg.err != nil {
			m.status = "transcribe error: " + msg.err.Error()
			Logf(LevelError, "stt: %v", msg.err)
		} else if strings.TrimSpace(msg.text) != "" {
			m.input.SetValue(m.input.Value() + msg.text)
			m.status = "dictated: " + truncate(msg.text, 80)
		}
		return m, nil
	case speakDoneMsg:
		if msg.err != nil {
			m.status = "tts error: " + msg.err.Error()
			Logf(LevelError, "tts: %v", msg.err)
		} else {
			m.status = fmt.Sprintf("🔊 spoke (saved %s, played=%v)", msg.path, msg.played)
		}
		return m, nil
	case modelsMsg:
		return m, m.onModels(msg)
	case toastExpireMsg:
		if msg.text == m.toast {
			m.toast = ""
		}
		return m, nil
	case clipboardMsg:
		if msg.err != nil {
			m.status = "clipboard: " + msg.err.Error()
		} else if msg.image != "" && m.tryAttach(msg.image) {
		} else if m.tryAttach(msg.text) {
		} else if strings.TrimSpace(msg.text) != "" {
			m.input.SetValue(m.input.Value() + strings.TrimSpace(msg.text))
			m.status = "pasted text from clipboard"
		}
		return m, nil
	case tea.KeyMsg:
		if mm, cmd, done := m.onKey(msg); done {
			return mm, cmd
		}
	}
	var cmd tea.Cmd
	before := m.input.Value()
	m.input, cmd = m.input.Update(msg)
	if m.input.Value() != before {
		m.sugIdx = 0 // new text → restart autocomplete at the best match
	}
	// Textarea grows with content: 3..6 rows (the flex area shrinks).
	h := max(3, min(6, strings.Count(m.input.Value(), "\n")+1))
	if h != m.input.Height() {
		m.input.SetHeight(h)
		m.layout()
	}
	return m, cmd
}

// onKey routes a key; done=false passes it on to the focused Textarea.
func (m ComposeModel) onKey(msg tea.KeyMsg) (tea.Model, tea.Cmd, bool) {
	k := msg.String()
	if k == "ctrl+c" {
		if m.recording && m.rec != nil {
			go m.rec.Stop() // never orphan ffmpeg on exit
		}
		m.cancelled = true
		return m, tea.Quit, true
	}
	if m.conn != nil {
		mm, cmd := m.connectKey(msg)
		return mm, cmd, true
	}
	if m.pickMode {
		mm, cmd := m.pickKey(msg)
		return mm, cmd, true
	}
	// Backtick toggles the console unless it would be typed into the task.
	if k == "f12" || (k == "`" && (m.focus != focusInput || m.input.Value() == "")) {
		m.console.Toggle()
		return m, nil, true
	}
	if m.console.HandleKey(k) {
		return m, nil, true
	}
	switch k {
	case "esc":
		if m.focus == focusOutput {
			return m, m.setFocus(focusInput), true
		}
		if m.recording && m.rec != nil {
			go m.rec.Stop() // never orphan ffmpeg on exit
		}
		m.cancelled = true
		return m, tea.Quit, true
	case "tab", "shift+tab":
		if k == "tab" && m.focus == focusInput && len(m.suggestions()) > 0 {
			break // autocomplete handles tab below
		}
		if m.output.Len() > 0 && m.focus == focusInput {
			return m, m.setFocus(focusOutput), true
		}
		return m, m.setFocus(focusInput), true
	case "ctrl+p":
		m.enterPick("commands", "Commands", commandOptions())
		return m, nil, true
	case "ctrl+r":
		return m, m.toggleRecording(), true
	case "ctrl+t":
		return m, m.speakDraft(), true
	case "ctrl+v":
		return m, pasteCmd(), true
	}
	if m.focus == focusOutput {
		if m.output.HandleKey(k) {
			return m, nil, true
		}
		// Typing or enter on the output returns focus to the Task box.
		cmd := m.setFocus(focusInput)
		if k == "enter" {
			return m, cmd, true
		}
		mm, cmd2 := m.Update(msg)
		return mm, tea.Batch(cmd, cmd2), true
	}
	if (k == "up" || k == "down") && len(m.suggestions()) == 0 && m.historyKey(k) {
		return m, nil, true
	}
	// Slash autocomplete popup: ↑↓ select, tab completes, enter runs.
	if sugs := m.suggestions(); len(sugs) > 0 {
		switch k {
		case "up":
			m.sugIdx = (m.sugIdx - 1 + len(sugs)) % len(sugs)
			return m, nil, true
		case "down":
			m.sugIdx = (m.sugIdx + 1) % len(sugs)
			return m, nil, true
		case "tab":
			m.input.SetValue("/" + sugs[m.sugIdx].Value + " ")
			m.input.CursorEnd()
			return m, nil, true
		case "enter":
			name := sugs[m.sugIdx].Value
			if bareCommands[name] || strings.TrimPrefix(m.input.Value(), "/") == name {
				m.input.SetValue("")
				return m, m.slashExecute("/" + name), true
			}
			m.input.SetValue("/" + name + " ")
			m.input.CursorEnd()
			m.status = "type arguments then enter"
			return m, nil, true
		}
	}
	if k == "enter" {
		mm, cmd := m.submit()
		return mm, cmd, true
	}
	if msg.Paste && len(msg.Runes) > 0 {
		s := string(msg.Runes)
		if !m.tryAttach(s) {
			m.input.InsertString(s)
		}
		return m, nil, true
	}
	if msg.Type == tea.KeyRunes && len(msg.Runes) > 3 && m.tryAttach(string(msg.Runes)) {
		return m, nil, true
	}
	return m, nil, false
}

func (m ComposeModel) submit() (tea.Model, tea.Cmd) {
	trimmed := strings.TrimSpace(m.input.Value())
	if strings.HasPrefix(trimmed, ":attach ") {
		p := strings.TrimSpace(strings.TrimPrefix(trimmed, ":attach "))
		if m.tryAttach(p) {
			m.input.SetValue("")
		} else {
			m.status = "not an existing image file: " + p
		}
		return m, nil
	}
	// A bare image path (drag-and-drop / paste typed char-by-char on the
	// Windows console) attaches instead of becoming the task.
	if ImagePathOf(trimmed) != "" {
		m.tryAttach(trimmed)
		m.input.SetValue("")
		return m, nil
	}
	if strings.HasPrefix(trimmed, "/") {
		cmd := m.slashExecute(trimmed)
		m.input.SetValue("")
		return m, cmd
	}
	if trimmed == "" {
		m.status = "task is empty — type something, /help, or ctrl+r to dictate"
		return m, nil
	}
	rememberSession(m.cmdState, trimmed)
	m.task = trimmed
	m.cmdState.Task = trimmed
	m.done = true
	return m, tea.Quit
}

func (m *ComposeModel) toggleRecording() tea.Cmd {
	if m.recording {
		rec, stt, ctx := m.rec, m.stt, m.ctx
		return func() tea.Msg {
			data, err := rec.Stop()
			if err != nil {
				return transcriptMsg{err: err}
			}
			if stt == nil {
				return transcriptMsg{err: fmt.Errorf("STT not configured (GIF_STT_PROVIDER + key)")}
			}
			text, err := stt.Transcribe(ctx, data, "recording.wav")
			return transcriptMsg{text: text, err: err}
		}
	}
	ctx := m.ctx
	return func() tea.Msg {
		rec, err := audio.StartRecorder(ctx)
		return recordStartedMsg{rec: rec, err: err}
	}
}

func (m *ComposeModel) speakDraft() tea.Cmd {
	text := strings.TrimSpace(m.input.Value())
	if text == "" {
		m.status = "nothing to speak yet"
		return nil
	}
	tts, ctx := m.tts, m.ctx
	return func() tea.Msg {
		if tts == nil {
			return speakDoneMsg{err: fmt.Errorf("TTS not configured (GIF_TTS_PROVIDER + key)")}
		}
		data, ext, err := tts.Speak(ctx, text)
		if err != nil {
			return speakDoneMsg{err: err}
		}
		path, played, err := audio.Play(ctx, data, ext)
		return speakDoneMsg{path: path, played: played, err: err}
	}
}

// welcome is the empty-state hero: ASCIIFont banner + session + hints.
func (m ComposeModel) welcome(w, h int) string {
	banner := ASCIIFont("GIF", theme.Accent, theme.Accent, theme.Warn, theme.Accent2, theme.Accent2)
	prov, model := orDash(m.cmdState.Provider), orDash(m.cmdState.Model)
	key := func(k, d string) string {
		return lipgloss.NewStyle().Foreground(theme.Accent).Bold(true).Render(fmt.Sprintf("%-8s", k)) + fg(theme.Muted).Render(d)
	}
	block := []string{
		fg(theme.Text).Bold(true).Render("What do you want to build or fix?"),
		fg(theme.Muted).Render("Go Intelligent Fixer · self-healing coding agent"),
		"",
		fg(theme.Muted).Render("provider ") + fg(theme.Text).Render(prov) + fg(theme.Muted).Render("   model ") + fg(theme.Text).Render(model),
		"",
		key("enter", "run the task"),
		key("ctrl+p", "command palette"),
		key("/", "slash commands (/help)"),
		key("ctrl+r", "dictate · ctrl+t speak"),
		key("tab", "focus task / output"),
		key("`", "debug console"),
	}
	if banner == "" || h < len(block)+7 {
		banner = headerStyle.Render("◆ GIF")
	}
	lines := append(strings.Split(banner, "\n"), "")
	// left-align the key list as one block, centred as a whole
	bw := 0
	for _, ln := range block {
		bw = max(bw, lipgloss.Width(ln))
	}
	content := lipgloss.JoinVertical(lipgloss.Center,
		lipgloss.JoinVertical(lipgloss.Center, lines...),
		lipgloss.NewStyle().Width(bw).Render(strings.Join(block, "\n")))
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, content)
}

func (m ComposeModel) View() string {
	w, h := m.dims()
	right := orDash(m.cmdState.Provider)
	if m.cmdState.Model != "" {
		right += " · " + m.cmdState.Model
	}
	header := barStyled(w, headerStyle.Render(" ◆ GIF")+footerStyle.Render(" — Go Intelligent Fixer"), footerStyle.Render(right+" "))

	midH := m.middleHeight()
	var middle string
	if m.output.Len() > 0 {
		bottom := "● following"
		if !m.output.IsPinned() {
			bottom = "⏸ paused · end to follow"
		}
		middle = Box(m.output.View(), w, midH, BoxOpts{
			Title: "Output", BottomTitle: bottom, BottomAlign: lipgloss.Right,
			BorderStyle: "rounded", Focused: m.focus == focusOutput,
		})
	} else {
		middle = strings.Join(fitLines(m.welcome(w, midH), w, midH), "\n")
	}

	// Prompt footer (GIF-style): attachments/mcp, then provider · model.
	prov := orDash(m.cmdState.Provider)
	if m.cmdState.Model != "" {
		prov += " · " + m.cmdState.Model
	}
	parts := []string{}
	if n := len(m.attachments); n > 0 {
		parts = append(parts, fmt.Sprintf("🖼 %d attached", n))
	}
	if m.cmdState.MCP {
		parts = append(parts, "mcp")
	}
	parts = append(parts, prov)
	taskBottom := strings.Join(parts, " · ")
	boxW := w
	if m.output.Len() == 0 {
		// Home/welcome state: narrower, centered prompt (GIF home
		// screen). The textarea width itself is owned by layout(); View
		// must not SetWidth on a copy (the copy shares the viewport).
		boxW = welcomeBoxW(w)
	}
	inputView := m.input.View()
	box := Box(inputView, boxW, m.input.Height()+2, BoxOpts{
		Title: "Task", BottomTitle: taskBottom, BottomAlign: lipgloss.Right,
		BorderStyle: "rounded", Focused: m.focus == focusInput, PadX: 1,
	})
	if m.output.Len() == 0 {
		box = lipgloss.PlaceHorizontal(w, lipgloss.Center, box)
	}

	st := m.status
	if m.recording {
		st = m.spin.View() + " " + fg(theme.Error).Render("● REC ") + st
	}
	statusLine := padRight(ansi.Truncate(footerStyle.Render(" "+st), w, "…"), w)
	hints := keyHints([][2]string{{"enter", "run"}, {"ctrl+p", "palette"}, {"ctrl+r", "dictate"}, {"ctrl+t", "speak"}, {"tab", "focus"}, {"`", "console"}})
	bottomBar := barFill(w, hints, keyHints([][2]string{{"esc", "quit"}}), statusBarStyle)

	view := lipgloss.JoinVertical(lipgloss.Left, header, middle, box, statusLine, bottomBar)
	if sugs := m.suggestions(); len(sugs) > 0 && !m.pickMode {
		view = m.overlaySuggestions(view, sugs, w, midH)
	}
	if m.pickMode {
		view = m.overlayPicker(view, w, h)
	}
	if m.conn != nil {
		view = renderConnect(m.conn, view, w, h)
	}
	view = overlayToast(view, m.toast, m.toastErr, w)
	return overlayConsole(view, &m.console, w, h)
}

// overlayPicker draws the Select as a centred modal Box.
func (m ComposeModel) overlayPicker(view string, w, h int) string {
	mw := min(72, w-4)
	n := len(m.picker.Options)
	extra := 2 // borders
	if m.picker.Filterable {
		extra += 2 // filter line + spacer
	}
	mh := max(5, min(n+extra, h-4))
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
		Title: m.pickLbl, BottomTitle: "↑↓ select · shift+↑↓ fast · enter confirm · esc close",
		BottomAlign: lipgloss.Center, BorderStyle: "rounded", Focused: true,
	})
	return Overlay(view, modal, (w-mw)/2, max(1, (h-mh)/3))
}
