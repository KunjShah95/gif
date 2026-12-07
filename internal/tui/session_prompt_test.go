package tui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/KunjShah95/gif/internal/commands"
)

func typeText(m Model, s string) Model {
	for _, msg := range typeRunes(s) {
		out, _ := m.Update(msg)
		m = out.(Model)
	}
	return m
}

func TestSessionPromptPersistsAndSubmitsTwice(t *testing.T) {
	var submitted []string
	m := NewRunWithInfo(func() {}, "ollama", "qwen3.5-coder:latest", "")
	m.EnableSessionPrompt(&commands.State{Provider: "ollama", Model: "qwen3.5-coder:latest"}, nil, nil,
		func(task string, _ []string, _ bool) { submitted = append(submitted, task) }, nil)
	out, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = out.(Model)
	if !strings.Contains(m.View(), "Task") {
		t.Fatal("prompt box missing initially")
	}
	m = typeText(m, "fix it")
	out, cmd := m.Update(key(tea.KeyEnter))
	m = out.(Model)
	if cmd != nil {
		cmd() // tea.Cmd runs the submit
	}
	if len(submitted) != 1 || submitted[0] != "fix it" {
		t.Fatalf("submitted=%v", submitted)
	}
	if !m.running {
		t.Fatal("model should be running after submit")
	}
	if !strings.Contains(m.View(), "Task") {
		t.Fatal("prompt box must NOT disappear while running")
	}
	// Finish the run: focus returns to the prompt, box still there.
	out, _ = m.Update(DoneMsg{Status: "done", Turns: 2, Final: "fixed"})
	m = out.(Model)
	if m.running || m.focus != focusPrompt {
		t.Fatalf("after done: running=%v focus=%d", m.running, m.focus)
	}
	if !strings.Contains(m.View(), "Task") {
		t.Fatal("prompt box must persist after done")
	}
	m = typeText(m, "second task")
	out, cmd = m.Update(key(tea.KeyEnter))
	m = out.(Model)
	if cmd != nil {
		cmd()
	}
	if len(submitted) != 2 || submitted[1] != "second task" {
		t.Fatalf("second submit: %v", submitted)
	}
}

func TestProgramSessionPromptPersistent(t *testing.T) {
	// Real BubbleTea program: type -> submit -> done -> type again -> submit.
	// The prompt box must survive across runs (OpenCode-style session).
	var submitted []string
	m := NewRunWithInfo(func() {}, "ollama", "qwen", "")
	m.EnableSessionPrompt(&commands.State{Provider: "ollama", Model: "qwen"}, nil, nil,
		func(task string, _ []string, _ bool) { submitted = append(submitted, task) }, nil)
	msgs := append([]tea.Msg{tea.WindowSizeMsg{Width: 120, Height: 40}}, typeRunes("fix it")...)
	msgs = append(msgs, key(tea.KeyEnter))
	msgs = append(msgs, DoneMsg{Status: "done", Turns: 1, Final: "ok"})
	msgs = append(msgs, typeRunes("again")...)
	msgs = append(msgs, key(tea.KeyEnter))
	msgs = append(msgs, key(tea.KeyEsc)) // blur prompt -> content
	msgs = append(msgs, typeRunes("q")...)
	fm := runProgram(t, m, msgs...).(Model)
	if len(submitted) != 2 || submitted[0] != "fix it" || submitted[1] != "again" {
		t.Fatalf("submitted=%v", submitted)
	}
	if !strings.Contains(fm.View(), "Task") {
		t.Fatal("prompt box must still be visible at exit")
	}
}

func TestSessionPromptSlashStatus(t *testing.T) {
	called := false
	m := NewRunWithInfo(func() {}, "ollama", "qwen", "")
	m.EnableSessionPrompt(&commands.State{Provider: "ollama", Model: "qwen"}, nil, nil,
		func(string, []string, bool) { called = true }, nil)
	out, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = out.(Model)
	m = typeText(m, "/status")
	out, cmd := m.Update(key(tea.KeyEnter))
	m = out.(Model)
	if cmd != nil {
		cmd()
	}
	if called {
		t.Fatal("slash command must not start an agent run")
	}
	if !strings.Contains(m.transcript.PlainText(), "provider=ollama") {
		t.Fatalf("status output missing:\n%s", m.transcript.PlainText())
	}
}

func TestSessionPromptMentionCompletion(t *testing.T) {
	m := NewRunWithInfo(func() {}, "ollama", "qwen", "")
	st := &commands.State{Provider: "ollama", Model: "qwen", Files: []string{"add.go", "utils/helper.go", "notes.md"}}
	m.EnableSessionPrompt(st, nil, nil, func(string, []string, bool) {}, nil)
	out, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = out.(Model)
	m = typeText(m, "fix @add")
	if len(m.mentionSuggestions()) == 0 {
		t.Fatal("expected @add suggestions")
	}
	out, _ = m.Update(key(tea.KeyTab))
	m = out.(Model)
	if !strings.Contains(m.prompt.Value(), "@add.go ") {
		t.Fatalf("mention not completed: %q", m.prompt.Value())
	}
	if m.mentionUses["add.go"] != 1 {
		t.Fatalf("frecency not recorded: %v", m.mentionUses)
	}
}

func TestRunModelPickerSelectsModel(t *testing.T) {
	m := NewRunWithInfo(func() {}, "ollama", "qwen", "fix it")
	st := &commands.State{Provider: "ollama", Model: "qwen"}
	m.EnableSessionPrompt(st, nil, nil, func(string, []string, bool) {}, nil)
	out, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = out.(Model)
	m.enterRunPicker("Select model", []Option{
		{Name: "qwen3.5-coder:latest", Value: "qwen3.5-coder:latest"},
		{Name: "llama3.1", Value: "llama3.1"},
	}, "model")
	if !strings.Contains(m.View(), "Select model") {
		t.Fatalf("picker not rendered:\n%s", m.View())
	}
	out, _ = m.Update(key(tea.KeyDown))
	m = out.(Model)
	out, _ = m.Update(key(tea.KeyEnter))
	m = out.(Model)
	if st.Model != "llama3.1" || m.pickMode {
		t.Fatalf("model=%q pickMode=%v", st.Model, m.pickMode)
	}
}

func TestRunHelpDialogAndSessionRail(t *testing.T) {
	m := NewRunWithInfo(func() {}, "ollama", "qwen", "fix it")
	m = m.WithWorkspace(`C:\Users\jksha\myrepo`)
	m.EnableSessionPrompt(&commands.State{Provider: "ollama", Model: "qwen"}, nil, nil, func(string, []string, bool) {}, nil)
	out, _ := m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m = out.(Model)
	v := m.View()
	if !strings.Contains(v, "▣ session") || !strings.Contains(v, "myrepo") {
		t.Fatalf("session rail missing:\n%s", v)
	}
	// esc blurs prompt -> content, then ? opens help
	out, _ = m.Update(key(tea.KeyEsc))
	m = out.(Model)
	out, _ = m.Update(typeRunes("?")[0])
	m = out.(Model)
	if !m.showHelp || !strings.Contains(m.View(), "Keybindings") {
		t.Fatalf("help dialog not open:\n%s", m.View())
	}
	out, _ = m.Update(key(tea.KeyEsc))
	m = out.(Model)
	if m.showHelp {
		t.Fatal("esc should close help")
	}
}

func TestComposeWelcomeNarrowCenteredBox(t *testing.T) {
	// OpenCode home-style: on the welcome screen the Task box is narrower
	// than the terminal and centered, with provider · model in its footer.
	st := &commands.State{Provider: "ollama", Model: "qwen3.5-coder:latest"}
	cm := NewComposeWithState(context.Background(), nil, nil, "", st)
	out, _ := cm.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	cm = out.(ComposeModel)
	v := cm.View()
	if !strings.Contains(ansi.Strip(v), "ollama · qwen3.5-coder:latest") {
		t.Fatalf("prompt footer model missing:\n%s", ansi.Strip(v))
	}
	for _, ln := range strings.Split(v, "\n") {
		if strings.Contains(ansi.Strip(ln), "Task") && strings.Contains(ln, "╭") {
			if w := lipgloss.Width(strings.TrimRight(ln, " ")); w >= 160 || w < 40 {
				t.Fatalf("welcome Task box width=%d, want centered narrower than 160", w)
			}
			return
		}
	}
	t.Fatal("Task box border line not found")
}

func TestRunFooterWorkspaceAndDiffStats(t *testing.T) {
	m := NewRunWithInfo(func() {}, "ollama", "qwen", "fix it")
	m = m.WithWorkspace(`C:\Users\jksha\myrepo`)
	out, _ := m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m = out.(Model)
	m.onEvent(FormatEvent("tool", map[string]any{"tool": "edit_file", "args": `{"path":"add.go","old":"a - b","new":"a + b"}`, "result": "--- a/add.go\n+++ b/add.go\n@@ -1,1 +1,1 @@\n-x\n+y\n"}))
	s := ansi.Strip(m.sessionText(40, true))
	if !strings.Contains(s, "+1") || !strings.Contains(s, "-1") {
		t.Fatalf("diff stats missing in session panel:\n%s", s)
	}
	if !strings.Contains(ansi.Strip(m.View()), "myrepo") {
		t.Fatalf("footer cwd chip missing:\n%s", ansi.Strip(m.View()))
	}
}
