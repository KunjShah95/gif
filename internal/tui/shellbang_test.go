package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestParseBang(t *testing.T) {
	cases := []struct {
		in     string
		cmd    string
		silent bool
		ok     bool
	}{
		{"echo hi", "", false, false},
		{"!echo hi", "echo hi", false, true},
		{"!!echo hi", "echo hi", true, true},
		{"!", "", false, false},
		{"!!", "", false, false},
		{"/help", "", false, false},
	}
	for _, c := range cases {
		cmd, silent, ok := parseBang(c.in)
		if cmd != c.cmd || silent != c.silent || ok != c.ok {
			t.Errorf("parseBang(%q) = %q,%v,%v want %q,%v,%v", c.in, cmd, silent, ok, c.cmd, c.silent, c.ok)
		}
	}
}

func TestShellBangFlowsIntoSubmit(t *testing.T) {
	var captured string
	m := NewRun(func() {})
	out, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = out.(Model)
	m.workspace = t.TempDir()
	m.submitFn = func(task string, images []string, plan bool) { captured = task }

	m.prompt.SetValue("!echo hi-bang")
	_, cmd := m.promptEnter()
	if cmd == nil {
		t.Fatal("bang prompt must return a command")
	}
	msg := cmd()
	sb, ok := msg.(shellBangMsg)
	if !ok {
		t.Fatalf("expected shellBangMsg, got %T", msg)
	}
	if !strings.Contains(sb.out, "hi-bang") {
		t.Fatalf("shell output missing marker: %q err=%v", sb.out, sb.err)
	}
	outModel, cmd2 := m.Update(sb)
	m = outModel.(Model)
	if cmd2 == nil {
		t.Fatal("non-silent bang must submit a follow-up task")
	}
	_ = cmd2()
	if !strings.Contains(captured, "hi-bang") || !strings.Contains(captured, "echo hi-bang") {
		t.Fatalf("submitted task must carry the shell output, got %q", captured)
	}
}

func TestShellBangSilentDoesNotSubmit(t *testing.T) {
	m := NewRun(func() {})
	out, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = out.(Model)
	m.workspace = t.TempDir()
	submitted := false
	m.submitFn = func(task string, images []string, plan bool) { submitted = true }
	m.prompt.SetValue("!!echo secret-local")
	_, cmd := m.promptEnter()
	if cmd == nil {
		t.Fatal("silent bang must still run the command")
	}
	msg := cmd()
	sb := msg.(shellBangMsg)
	if !sb.silent {
		t.Fatal("!! must be silent")
	}
	_, cmd2 := m.Update(sb)
	if cmd2 != nil {
		t.Fatal("silent bang must not submit a task")
	}
	if submitted {
		t.Fatal("silent bang output must never reach the model submitter")
	}
}
