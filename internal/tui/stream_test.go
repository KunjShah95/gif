package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestScrollBoxUpdateLast(t *testing.T) {
	sb := NewScrollBox(true)
	sb.SetSize(40, 5)
	sb.Append("first")
	sb.UpdateLast("second version")
	if sb.Len() != 1 {
		t.Fatalf("UpdateLast should not add an entry: len=%d", sb.Len())
	}
	if !strings.Contains(sb.PlainText(), "second version") || strings.Contains(sb.PlainText(), "first") {
		t.Fatalf("plain text = %q", sb.PlainText())
	}
	sb.UpdateLast("third version")
	if got := strings.Count(sb.PlainText(), "version"); got != 1 {
		t.Fatalf("stale rows after update: %q", sb.PlainText())
	}
}

func TestStreamingEventsUpdateOneEntry(t *testing.T) {
	m := NewRun(func() {})
	out, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = out.(Model)
	for _, frag := range []string{"Hel", "lo, ", "world"} {
		out, _ = m.Update(FormatEvent("llm_delta", map[string]any{"turn": 1, "text": frag}))
		m = out.(Model)
	}
	if rows := strings.Count(m.transcript.PlainText(), "Hello, world"); rows != 1 {
		t.Fatalf("streamed text should live in one entry, got:\n%s", m.transcript.PlainText())
	}
	// The authoritative final event replaces the streamed entry, not appends.
	out, _ = m.Update(FormatEvent("llm", map[string]any{"turn": 1, "text": "Hello, world!", "tool_calls": []string{}}))
	m = out.(Model)
	if n := strings.Count(m.transcript.PlainText(), "Hello, world!"); n != 1 {
		t.Fatalf("final text appears %d times:\n%s", n, m.transcript.PlainText())
	}
	if m.stream != "" {
		t.Fatalf("stream buffer should reset, got %q", m.stream)
	}
}

func TestShellOutputEventsAccumulateOneEntry(t *testing.T) {
	m := NewRun(func() {})
	out, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = out.(Model)
	for _, frag := range []string{"compiling...\n", "ok pkg\n"} {
		out, _ = m.Update(FormatEvent("shell_output", map[string]any{"chunk": frag}))
		m = out.(Model)
	}
	text := m.transcript.PlainText()
	if !strings.Contains(text, "compiling...") || !strings.Contains(text, "ok pkg") {
		t.Fatalf("shell chunks missing: %q", text)
	}
	if strings.Count(text, "compiling...") != 1 {
		t.Fatalf("shell output should live in one updated entry:\n%s", text)
	}
	if !m.shellOpen {
		t.Fatal("shell entry should still be open after shell chunks")
	}
	// A following tool event closes the shell entry; the stored full
	// result is the authoritative text.
	out, _ = m.Update(FormatEvent("tool", map[string]any{"tool": "run_tests", "args": "{\"command\":\"go test\"}", "result": "ok pkg"}))
	m = out.(Model)
	if m.shellOpen || m.shellStream != "" {
		t.Fatalf("tool event must close shell entry: open=%v stream=%q", m.shellOpen, m.shellStream)
	}
	// Mode events render as a readable line, not a flattened payload.
	ev := FormatEvent("mode", map[string]any{"mode": "plan"})
	if ev.Text == "" || strings.Contains(ev.Text, "mode=plan") {
		t.Fatalf("mode event text = %q", ev.Text)
	}
}
