package tui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/KunjShah95/gif/internal/commands"
	"github.com/KunjShah95/gif/internal/config"
	"github.com/KunjShah95/gif/internal/llm"
)

func TestConnectDialogSavesKeyAndResetsModel(t *testing.T) {
	t.Setenv("GIF_CONFIG_DIR", t.TempDir())
	t.Setenv("DEEPSEEK_API_KEY", "")
	m := NewRunWithInfo(func() {}, "openai", "gpt-4o", "")
	m.cmdState = nil
	cmd := m.openConnect("deepseek")
	if cmd != nil || m.conn == nil || m.conn.prov.Name != "deepseek" {
		t.Fatalf("dialog not opened: conn=%v", m.conn)
	}
	var tm tea.Model = m
	for _, r := range "  Bearer sk-abc123 " {
		typ := tea.KeyRunes
		if r == ' ' {
			typ = tea.KeySpace
		}
		tm, _ = tm.(Model).onKey(tea.KeyMsg{Type: typ, Runes: []rune{r}})
	}
	if v := tm.(Model).View(); strings.Contains(v, "sk-abc123") {
		t.Fatal("key echoed in view")
	}
	tm, _ = tm.(Model).onKey(tea.KeyMsg{Type: tea.KeyEnter})
	got := tm.(Model)
	if got.conn != nil {
		t.Fatalf("dialog still open, err=%q", got.conn.err)
	}
	if k := config.AuthKey("deepseek"); k != "sk-abc123" {
		t.Fatalf("stored key=%q", k)
	}
	if got.cmdState.Provider != "deepseek" || got.cmdState.Model != "" {
		t.Fatalf("state provider=%q model=%q", got.cmdState.Provider, got.cmdState.Model)
	}
}

func TestConnectDialogEscCancelsAndRejectsEmpty(t *testing.T) {
	t.Setenv("GIF_CONFIG_DIR", t.TempDir())
	m := NewRunWithInfo(func() {}, "openai", "", "")
	m.openConnect("openai")
	tm, _ := m.onKey(tea.KeyMsg{Type: tea.KeyEnter})
	if c := tm.(Model).conn; c == nil || c.err == "" {
		t.Fatal("empty key should keep dialog open with error")
	}
	tm, _ = tm.(Model).onKey(tea.KeyMsg{Type: tea.KeyEsc})
	if tm.(Model).conn != nil {
		t.Fatal("esc should close dialog")
	}
	if config.AuthKey("openai") != "" {
		t.Fatal("nothing should be stored")
	}
}

func TestComposeConnectDialog(t *testing.T) {
	t.Setenv("GIF_CONFIG_DIR", t.TempDir())
	t.Setenv("MISTRAL_API_KEY", "")
	t.Setenv("GIF_LLM_API_KEY", "")
	m := NewComposeWithState(context.Background(), nil, nil, "", &commands.State{Provider: "openai", Model: "gpt-4o"})
	if cmd := m.openConnect("mistral"); cmd != nil || m.conn == nil {
		t.Fatal("dialog not opened")
	}
	var tm tea.Model = m
	for _, r := range "mk-123" {
		tm, _, _ = tm.(ComposeModel).onKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	tm, _, _ = tm.(ComposeModel).onKey(tea.KeyMsg{Type: tea.KeyEnter})
	got := tm.(ComposeModel)
	if got.conn != nil || config.AuthKey("mistral") != "mk-123" {
		t.Fatalf("conn=%v key=%q", got.conn, config.AuthKey("mistral"))
	}
	if got.cmdState.Provider != "mistral" || got.cmdState.Model != "" {
		t.Fatalf("state %q/%q", got.cmdState.Provider, got.cmdState.Model)
	}
}

func TestProviderKeyStatus(t *testing.T) {
	t.Setenv("GIF_CONFIG_DIR", t.TempDir())
	t.Setenv("GIF_LLM_API_KEY", "")
	t.Setenv("GIF_PROVIDER", "")
	t.Setenv("MISTRAL_API_KEY", "")
	mp, _ := llm.Lookup("mistral")
	if s := providerKeyStatus(mp); !strings.Contains(s, "no key") {
		t.Fatalf("status=%q", s)
	}
	op, _ := llm.Lookup("ollama")
	if s := providerKeyStatus(op); s != "no key needed" {
		t.Fatalf("ollama status=%q", s)
	}
}
