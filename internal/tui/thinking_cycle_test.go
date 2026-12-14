package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/KunjShah95/gif/internal/commands"
)

func TestShiftTabCyclesThinking(t *testing.T) {
	m := NewRun(func() {})
	out, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = out.(Model)
	m.cmdState = &commands.State{Thinking: "low"}
	shiftTab := tea.KeyMsg{Type: tea.KeyShiftTab}
	if shiftTab.String() != "shift+tab" {
		t.Fatalf("fixture key string = %q", shiftTab.String())
	}
	_, cmd := m.promptKey(shiftTab)
	if cmd == nil {
		t.Fatal("cycle must toast the new level")
	}
	if m.cmdState.Thinking != "medium" {
		t.Fatalf("thinking after shift+tab = %q, want medium", m.cmdState.Thinking)
	}
}

func TestCtrlLOpensModelPicker(t *testing.T) {
	m := NewRun(func() {})
	out, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = out.(Model)
	m.cmdState = &commands.State{Provider: "ollama", Model: "m"}
	ctrlL := tea.KeyMsg{Type: tea.KeyCtrlL}
	if ctrlL.String() != "ctrl+l" {
		t.Fatalf("fixture key string = %q", ctrlL.String())
	}
	_, cmd := m.promptKey(ctrlL)
	if cmd == nil {
		t.Fatal("ctrl+l must return the models fetch command")
	}
}
