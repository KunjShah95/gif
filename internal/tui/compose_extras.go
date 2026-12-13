package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/KunjShah95/gif/internal/commands"
	"github.com/KunjShah95/gif/internal/llm"
)

// bareCommands run immediately when chosen (no arguments required);
// the rest are inserted as "/name " for the user to complete.
var bareCommands = map[string]bool{
	"help": true, "providers": true, "provider": true, "tools": true, "status": true,
	"clear": true, "models": true, "exit": true, "voice": true,
}

// suggestions returns slash commands matching the typed prefix while the
// task box holds a single "/word" (no space yet).
func (m ComposeModel) suggestions() []Option {
	if m.focus != focusInput || m.pickMode {
		return nil
	}
	v := m.input.Value()
	if !strings.HasPrefix(v, "/") || strings.ContainsAny(v, " \n") {
		return nil
	}
	prefix := strings.ToLower(v[1:])
	var out []Option
	for _, c := range commands.All {
		if strings.HasPrefix(c.Name, prefix) {
			out = append(out, Option{Name: c.Usage, Desc: c.Desc, Value: c.Name})
		}
	}
	return out
}

// overlaySuggestions draws the autocomplete list just above the Task box.
func (m ComposeModel) overlaySuggestions(view string, sugs []Option, w, midH int) string {
	rows := min(len(sugs), 8)
	bw := min(76, w-4)
	bh := rows + 2
	sel := NewSelect(sugs)
	sel.Index = m.sugIdx % len(sugs)
	box := Box(sel.View(bw-2, rows), bw, bh, BoxOpts{
		Title: "commands", BottomTitle: "↑↓ select · tab complete · enter run",
		BottomAlign: lipgloss.Right, BorderStyle: "rounded", Focused: true,
	})
	// Rows 1..midH are the flex area (its last row is the Output border);
	// sit just above that border, inset from the left edge.
	top := max(1, midH-bh)
	return Overlay(view, box, 2, top)
}

// statusCard renders /status as aligned key/value rows.
func (m ComposeModel) statusCard() string {
	s := m.cmdState
	endpoint := s.BaseURL
	if endpoint == "" {
		if p, ok := llm.Lookup(s.Provider); ok {
			endpoint = p.BaseURL
		}
	}
	onOff := func(b bool) string {
		if b {
			return fg(theme.Success).Render("on")
		}
		return fg(theme.Faint).Render("off")
	}
	row := func(k, v string) string { return fg(theme.Muted).Render(padRight(k, 10)) + v }
	text := fg(theme.Text)
	lines := []string{
		sideHead.Render("SESSION"),
		row("provider", text.Render(orDash(s.Provider))),
		row("model", text.Render(orDash(s.Model))),
		row("endpoint", text.Render(orDash(endpoint))),
		row("mcp", onOff(s.MCP)),
		row("speak", onOff(s.Speak)),
		row("images", text.Render(fmt.Sprint(len(m.attachments)))),
		row("task", text.Render(orDash(truncate(s.Task, 80)))),
	}
	return strings.Join(lines, "\n")
}

// helpTable renders /help as a styled command table plus key bindings.
func helpTable() string {
	nameW := 0
	for _, c := range commands.All {
		nameW = max(nameW, len(c.Usage))
	}
	lines := []string{sideHead.Render("SLASH COMMANDS")}
	for _, c := range commands.All {
		lines = append(lines, fg(theme.Accent).Render(padRight(c.Usage, nameW+2))+fg(theme.Muted).Render(c.Desc))
	}
	lines = append(lines, "", sideHead.Render("KEYS"))
	for _, kv := range [][2]string{
		{"enter", "run the task (or the highlighted command)"},
		{"ctrl+j", "new line in the task"},
		{"ctrl+p", "command palette"},
		{"tab", "complete command · focus output"},
		{"ctrl+r / ctrl+t", "dictate / speak"},
		{"`  / F12", "debug console"},
		{"esc", "quit"},
	} {
		lines = append(lines, fg(theme.Accent).Render(padRight(kv[0], nameW+2))+fg(theme.Muted).Render(kv[1]))
	}
	return strings.Join(lines, "\n")
}

type modelsMsg struct {
	provider string
	models   []string
	err      error
}

type toastExpireMsg struct{ text string }

const toastTTL = 2500 * time.Millisecond

// showToast sets a transient notification and schedules its expiry.
func (m *ComposeModel) showToast(text string, isErr bool) tea.Cmd {
	m.toast, m.toastErr = text, isErr
	return tea.Tick(toastTTL, func(time.Time) tea.Msg { return toastExpireMsg{text} })
}

// overlayToast draws a small notification box in the top-right corner
// (OpenTUI apps render these as absolute-positioned Boxes).
func overlayToast(view, text string, isErr bool, w int) string {
	if text == "" || w < 20 {
		return view
	}
	col, icon := theme.Success, "✓ "
	if isErr {
		col, icon = theme.Error, "✗ "
	}
	body := lipgloss.NewStyle().Foreground(col).Bold(true).Render(icon) + fg(theme.Text).Render(text)
	bw := min(w-2, ansi.StringWidth(icon+text)+4)
	box := Box(body, bw, 3, BoxOpts{BorderStyle: "rounded", BorderColor: col, PadX: 1})
	return Overlay(view, box, w-bw-1, 1)
}

// loadModels fetches the provider's model list without blocking the UI.
func (m *ComposeModel) loadModels() tea.Cmd {
	ctx, prov := m.ctx, m.cmdState.Provider
	return func() tea.Msg {
		cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		ms, err := llm.ListModelsFor(cctx, prov)
		return modelsMsg{provider: prov, models: ms, err: err}
	}
}

// onModels opens the model picker (Select) or reports why it can't.
func (m *ComposeModel) onModels(msg modelsMsg) tea.Cmd {
	// ignore a late reply for a provider the user already switched away from
	if msg.provider != "" && msg.provider != m.cmdState.Provider {
		return nil
	}
	if isNoKeyErr(msg.err) {
		if p, ok := llm.Lookup(msg.provider); ok && p.KeyNeeded {
			m.conn = &connectState{prov: p}
			return m.showToast("no key for "+p.Name+" — paste it now", false)
		}
	}
	if msg.err != nil {
		m.output.Append(fg(theme.Error).Render("models: " + msg.err.Error()))
		if h := errorHint(msg.err.Error()); h != "" {
			m.output.Append(fg(theme.Warn).Render("hint: " + h))
		}
		m.layout()
		m.status = "could not list models"
		return m.showToast("could not list models", true)
	}
	if len(msg.models) == 0 {
		m.appendOutput("no models reported by " + orDash(msg.provider) + " — set one with /model <name>")
		m.status = "no models found"
		return nil
	}
	opts := make([]Option, 0, len(msg.models))
	for _, name := range msg.models {
		opts = append(opts, Option{Name: name, Value: name})
	}
	m.enterPick("model", fmt.Sprintf("Select model · %s (%d)", orDash(msg.provider), len(opts)), opts)
	m.picker.Filterable = len(opts) > 8 // long lists: type to filter
	m.picker.SelectValue(m.cmdState.Model)
	m.status = fmt.Sprintf("%d models from %s", len(opts), orDash(msg.provider))
	return nil
}

// historyKey walks previous tasks with ↑/↓ while the Task box is empty or
// still showing a recalled entry. Reports whether the key was used.
func (m *ComposeModel) historyKey(k string) bool {
	v := m.input.Value()
	browsing := v != "" && v == m.histShown
	if v != "" && !browsing {
		return false // editing real text: arrows move the cursor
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
			m.input.SetValue("")
			m.status = "ready"
			return true
		}
	}
	m.histShown = m.history[m.histIdx]
	m.input.SetValue(m.histShown)
	m.input.CursorEnd()
	m.status = fmt.Sprintf("history %d/%d · ↑↓ browse · enter run", m.histIdx+1, len(m.history))
	return true
}
