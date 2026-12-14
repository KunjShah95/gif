package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/KunjShah95/gif/internal/commands"
	"github.com/KunjShah95/gif/internal/config"
	"github.com/KunjShah95/gif/internal/llm"
)

// connectState is the masked API-key entry dialog (OpenCode-style /connect),
// shared by the session TUI and the compose screen: pick a provider, paste
// the key (never echoed), it is saved to the auth store and the model list
// for that provider opens straight away.
type connectState struct {
	prov llm.Provider
	buf  []rune
	err  string
}

// providerKeyStatus is a short, secret-free status for a provider row.
func providerKeyStatus(p llm.Provider) string {
	if !p.KeyNeeded && len(p.KeyEnvs) == 0 {
		return "no key needed"
	}
	if src := llm.KeySource(p); src != "" {
		return "✓ " + src
	}
	if p.KeyNeeded {
		return "✗ no key"
	}
	return "key optional"
}

func connectOptions() []Option {
	var out []Option
	for _, p := range llm.AllProviders() {
		out = append(out, Option{
			Name:  p.Name + " · " + p.Label,
			Desc:  p.Region + " · " + providerKeyStatus(p),
			Value: p.Name,
		})
	}
	return out
}

// needsKey reports whether /connect should prompt for a key for p.
func needsKey(p llm.Provider) bool { return p.KeyNeeded || len(p.KeyEnvs) > 0 }

// handleKey applies one key press. closed=true means the dialog is done;
// saved=true means a key was stored (c.prov is the provider to switch to).
func (c *connectState) handleKey(msg tea.KeyMsg) (closed, saved bool) {
	switch msg.Type {
	case tea.KeyEsc:
		return true, false
	case tea.KeyBackspace:
		if len(c.buf) > 0 {
			c.buf = c.buf[:len(c.buf)-1]
		}
		c.err = ""
	case tea.KeyCtrlU:
		c.buf = nil
		c.err = ""
	case tea.KeyEnter:
		key := config.CleanKey(string(c.buf))
		switch {
		case key == "":
			c.err = "empty key"
		case strings.ContainsAny(key, " \t\r\n"):
			c.err = "key contains whitespace — paste only the key value"
		default:
			if err := config.SaveAuthKey(c.prov.Name, key); err != nil {
				c.err = truncate(err.Error(), 120)
				return false, false
			}
			return true, true
		}
	case tea.KeyRunes, tea.KeySpace:
		for _, r := range msg.Runes {
			if r != '\n' && r != '\r' && r != '\t' {
				c.buf = append(c.buf, r)
			}
		}
		if msg.Type == tea.KeySpace {
			c.buf = append(c.buf, ' ')
		}
		c.err = ""
	}
	return false, false
}

// renderConnect draws the dialog over view.
func renderConnect(c *connectState, view string, w, h int) string {
	mw := min(70, w-4)
	n := min(len(c.buf), mw-8)
	mask := strings.Repeat("•", n)
	cursor := lipgloss.NewStyle().Foreground(theme.Accent).Render("█")
	lines := []string{
		fg(theme.Text).Render("API key for " + c.prov.Label),
		"",
		fg(theme.Accent).Render("› ") + fg(theme.Text).Render(mask) + cursor,
		"",
	}
	if src := llm.KeySource(c.prov); strings.HasPrefix(src, "env ") {
		lines = append(lines, fg(theme.Warn).Render(truncate(src+" is set and overrides a stored key", mw-4)))
	}
	if len(c.prov.KeyEnvs) > 0 {
		lines = append(lines, fg(theme.Muted).Render("env alternative: "+strings.Join(c.prov.KeyEnvs, " / ")))
	}
	lines = append(lines, fg(theme.Muted).Render("stored in "+truncate(config.AuthPath(), mw-14)+" (value never shown)"))
	if c.err != "" {
		lines = append(lines, "", fg(theme.Error).Render(c.err))
	}
	mh := min(len(lines)+2, h-2)
	modal := Box(strings.Join(lines, "\n"), mw, mh, BoxOpts{
		Title: "Connect · " + c.prov.Name, BottomTitle: "paste key · enter save · ctrl+u clear · esc cancel",
		BottomAlign: lipgloss.Center, BorderStyle: "rounded", Focused: true,
	})
	return Overlay(view, modal, (w-mw)/2, max(1, (h-mh)/3))
}

// openConnect starts the key dialog for a provider, or goes straight to the
// model list for providers that need no key.
func (m *Model) openConnect(name string) tea.Cmd {
	p, ok := llm.Lookup(name)
	if !ok {
		return m.showToast(fmt.Sprintf("unknown provider %q — /connect lists them", name), true)
	}
	if !needsKey(p) {
		return m.switchProvider(p)
	}
	m.conn = &connectState{prov: p}
	return nil
}

// switchProvider makes p the active provider, clears the (now stale) model
// and opens that provider's model picker.
func (m *Model) switchProvider(p llm.Provider) tea.Cmd {
	if m.cmdState == nil {
		m.cmdState = &commands.State{Provider: m.provider, Model: m.model}
	}
	if m.cmdState.Provider != p.Name {
		m.cmdState.Model = ""
		m.model = ""
	}
	m.cmdState.Provider = p.Name
	m.cmdState.BaseURL = p.BaseURL
	m.provider = p.Name
	return m.sessionSlash("/models")
}

func (m Model) connectKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.Type == tea.KeyCtrlC {
		return m.quit()
	}
	c := m.conn
	closed, saved := c.handleKey(msg)
	if !closed {
		return m, nil
	}
	m.conn = nil
	if !saved {
		return m, nil
	}
	toast := m.showToast("saved key for "+c.prov.Name+" (hidden)", false)
	return m, tea.Batch(toast, m.switchProvider(c.prov))
}

func (m Model) overlayConnect(view string, w, h int) string {
	return renderConnect(m.conn, view, w, h)
}

// --- compose screen ---

// openConnect starts the key dialog on the compose screen.
func (m *ComposeModel) openConnect(name string) tea.Cmd {
	p, ok := llm.Lookup(name)
	if !ok {
		return m.showToast(fmt.Sprintf("unknown provider %q — /connect lists them", name), true)
	}
	if !needsKey(p) {
		return m.switchProvider(p)
	}
	m.conn = &connectState{prov: p}
	return nil
}

func (m *ComposeModel) switchProvider(p llm.Provider) tea.Cmd {
	if m.cmdState.Provider != p.Name {
		m.cmdState.Model = ""
	}
	m.cmdState.Provider = p.Name
	m.cmdState.BaseURL = p.BaseURL
	rememberSession(m.cmdState, "")
	m.status = "loading models from " + p.Name + "…"
	return m.loadModels()
}

func (m ComposeModel) connectKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	c := m.conn
	closed, saved := c.handleKey(msg)
	if !closed {
		return m, nil
	}
	m.conn = nil
	if !saved {
		return m, nil
	}
	toast := m.showToast("saved key for "+c.prov.Name+" (hidden)", false)
	return m, tea.Batch(toast, m.switchProvider(c.prov))
}

// isNoKeyErr reports whether err is the "no API key for X" resolve failure.
func isNoKeyErr(err error) bool {
	return err != nil && strings.Contains(err.Error(), "no API key for")
}

func modelsCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 20*time.Second)
}
