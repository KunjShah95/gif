package tui

import (
	"context"
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/KunjShah95/gif/internal/audio"
	"github.com/KunjShah95/gif/internal/commands"
	"github.com/KunjShah95/gif/internal/llm"
)

var userMsgStyle = lipgloss.NewStyle().Background(theme.SelBg).Foreground(theme.Text).Padding(0, 1)

// Persistent session prompt (OpenCode-style): the Task box stays docked at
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

func (m *Model) promptBoxH() int { return m.prompt.Height() + 2 }

// EnableSessionPrompt turns the run screen into a persistent session:
// prompt focused, attachments from state, optional auto-submit of the
// preset task (m.task) via Init.
// WithWorkspace sets the footer cwd chip (OpenCode-style status bar).
func (m Model) WithWorkspace(ws string) Model { m.workspace = ws; return m }

func (m *Model) EnableSessionPrompt(st *commands.State, tts, stt audio.Client, submit func(task string, images []string, plan bool), resume func(id string) error) {
	m.cmdState = st
	m.tts, m.stt = tts, stt
	m.submitFn = submit
	m.resumeFn = resume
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
	return true
}

func (m *Model) promptKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "enter":
		return m.promptEnter()
	case "esc":
		m.focus = focusContent
		m.prompt.Blur()
		return *m, nil
	case "tab":
		m.focus = focusContent
		m.prompt.Blur()
		return *m, nil
	case "shift+tab":
		m.focus = focusTabs
		m.prompt.Blur()
		return *m, nil
	case "ctrl+r":
		return *m, m.toggleRecordCmd()
	case "ctrl+t":
		return *m, m.speakPromptCmd()
	case "ctrl+v":
		return *m, func() tea.Msg {
			s, err := ClipboardText()
			return clipboardMsg{text: s, err: err}
		}
	case "up", "down":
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

func (m *Model) promptEnter() (tea.Model, tea.Cmd) {
	v := strings.TrimSpace(m.prompt.Value())
	if v == "" {
		if !m.running {
			return *m, tea.Quit
		}
		return *m, nil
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
		m.pending = v
		m.prompt.SetValue("")
		m.syncPromptHeight()
		m.transcript.Append(fg(theme.Muted).Render("queued for after this run: " + truncate(v, 100)))
		m.layout()
		return *m, nil
	}
	return *m, m.startSubmit(v)
}

func (m *Model) startSubmit(v string) tea.Cmd {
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
	m.turns = 0
	m.shownTurn = 0
	m.planSteps = nil
	m.planCurrent = 0
	m.prompt.SetValue("")
	m.syncPromptHeight()
	fn := m.submitFn
	imgs := append([]string{}, m.attachments...)
	plan := m.cmdState != nil && m.cmdState.Plan
	m.layout()
	if fn == nil {
		return nil
	}
	return func() tea.Msg {
		fn(v, imgs, plan)
		return nil
	}
}

func (m *Model) sessionSlash(line string) tea.Cmd {
	if m.cmdState == nil {
		m.cmdState = &commands.State{Provider: m.provider, Model: m.model}
	}
	cb := commands.Callbacks{
		Attach: func(p string) error {
			if !m.tryAttachSession(p) {
				return fmt.Errorf("not an existing image file: %s", p)
			}
			return nil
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
			if m.resumeFn == nil {
				return fmt.Errorf("no run store in this screen")
			}
			return m.resumeFn(id)
		},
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
	if m.tryAttachSession(msg.text) {
		return *m, m.showToast("image attached: "+ImagePathOf(msg.text), false)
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
	if n := len(m.attachments); n > 0 {
		bottom = fmt.Sprintf("🖼 %d attached", n)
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
	return Box(m.prompt.View(), w, m.promptBoxH(), BoxOpts{
		Title: title, BottomTitle: bottom, BottomAlign: lipgloss.Right,
		BorderStyle: "rounded", Focused: m.focus == focusPrompt, PadX: 1,
	})
}
