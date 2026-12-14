package tui

import (
	"strings"
	"testing"

	"github.com/KunjShah95/gif/internal/ptc"
	"github.com/charmbracelet/x/ansi"
)

func TestFormatEventNoMapDumps(t *testing.T) {
	ev := FormatEvent("system", map[string]any{"task": "hi", "max_turns": 25, "system_append": ""})
	if s := ansi.Strip(ev.Text); strings.Contains(s, "map[") || !strings.Contains(s, "25 turns") || ev.MaxTurns != 25 {
		t.Fatalf("system: %q max=%d", s, ev.MaxTurns)
	}
	ev = FormatEvent("weird", map[string]any{"b": 2, "a": "x\ny"})
	if s := ansi.Strip(ev.Text); strings.Contains(s, "map[") || !strings.Contains(s, "a=x y b=2") {
		t.Fatalf("default: %q", s)
	}
	ev = FormatEvent("tool", map[string]any{"tool": "run_tests", "args": `{"command":"go test ./..."}`, "result": "ok"})
	if s := ansi.Strip(ev.Text); !strings.Contains(s, "⚙ run_tests go test ./...") {
		t.Fatalf("tool head: %q", s)
	}
}

func TestFormatEventCheckerAndErrors(t *testing.T) {
	ev := FormatEvent("checker", map[string]any{"command": "go test ./...", "pass": false, "output": "--- FAIL: TestAdd\nexpected 3 got -1\nFAIL"})
	if s := ansi.Strip(ev.Text); !strings.Contains(s, "checks failing") || !strings.Contains(s, "expected 3 got -1") {
		t.Fatalf("checker fail: %q", s)
	}
	ev = FormatEvent("llm_error", map[string]any{"turn": 1, "error": "dial tcp 127.0.0.1:11434: connectex: No connection could be made because the target machine actively refused it."})
	if s := ansi.Strip(ev.Text); !strings.Contains(s, "ollama serve") {
		t.Fatalf("missing hint: %q", s)
	}
	ev = FormatEvent("heal", map[string]any{"action": "checkpoint", "seq": 3, "tool": "write_file"})
	if !ev.Checkpoint || !strings.Contains(ansi.Strip(ev.Text), "checkpoint #3") {
		t.Fatalf("checkpoint: %+v", ev)
	}
}

func TestIsSideEvent(t *testing.T) {
	cases := []struct {
		kind string
		p    map[string]any
		want bool
	}{
		{"checker", map[string]any{"pass": true}, true},
		{"policy", map[string]any{"decision": "allow"}, false},
		{"policy", map[string]any{"decision": "ask"}, true},
		{"heal", map[string]any{"action": "checkpoint"}, true},
		{"heal", map[string]any{"action": "loop_detected"}, false}, // already sent by the loop hook
		{"llm", nil, false},
	}
	for _, c := range cases {
		if got := IsSideEvent(c.kind, c.p); got != c.want {
			t.Fatalf("%s %v → %v", c.kind, c.p, got)
		}
	}
}

func TestRunCountersAndSummary(t *testing.T) {
	m := NewRunWithInfo(func() {}, "ollama", "m", "t")
	m.Update(nil)
	for _, ev := range []EventMsg{
		FormatEvent("system", map[string]any{"max_turns": 10}),
		FormatEvent("llm", map[string]any{"turn": 1, "text": "go", "tool_calls": []string{"write_file"}}),
		FormatEvent("heal", map[string]any{"action": "checkpoint", "seq": 1, "tool": "write_file"}),
		FormatEvent("tool", map[string]any{"turn": 1, "tool": "write_file", "args": `{"path":"a.go","content":"package a"}`, "result": "wrote a.go (9 bytes)"}),
		FormatEvent("checker", map[string]any{"command": "go test", "pass": false}),
		FormatEvent("checker", map[string]any{"command": "go test", "pass": true}),
	} {
		m.onEvent(ev)
	}
	if m.maxTurns != 10 || m.checkpoints != 1 || m.changeCount != 1 || m.checksPass != 1 || m.checksFail != 1 {
		t.Fatalf("counters: max=%d cp=%d ch=%d pass=%d fail=%d", m.maxTurns, m.checkpoints, m.changeCount, m.checksPass, m.checksFail)
	}
	if !strings.Contains(m.transcript.PlainText(), "turn 1/10") {
		t.Fatalf("turn divider missing:\n%s", m.transcript.PlainText())
	}
	m.onDone(DoneMsg{Status: "done", Turns: 1, Final: "**Fixed** it"})
	if s := m.transcript.PlainText(); !strings.Contains(s, "✓ DONE · 1 turns") || !strings.Contains(s, "Fixed it") {
		t.Fatalf("summary card:\n%s", s)
	}
}

func TestSessionPanelsPlanAndFiles(t *testing.T) {
	// GIF sidebar/todo + workspace-file-changes inspiration (doc 18):
	// plan events fill TODO, write_file events fill FILES in Session panel.
	m := NewRunWithInfo(func() {}, "ollama", "qwen", "fix it")
	m.onEvent(FormatEvent("plan", map[string]any{"steps": []string{"read add.go", "fix Add", "run tests"}}))
	m.onEvent(FormatEvent("step", map[string]any{"index": 1, "step": "fix Add"}))
	m.onEvent(FormatEvent("tool", map[string]any{"tool": "write_file", "args": `{"path":"add.go","content":"package add"}`, "result": "wrote add.go (9 bytes)"}))
	s := ansi.Strip(m.sessionText(40, true))
	for _, want := range []string{"TODO", "fix Add", "FILES", "add.go"} {
		if !strings.Contains(s, want) {
			t.Fatalf("session panel missing %q:\n%s", want, s)
		}
	}
}

func TestPTCTraceBlockSummarisesInnerCalls(t *testing.T) {
	var calls []ptc.Call
	for i := 0; i < 10; i++ {
		calls = append(calls, ptc.Call{Name: "read_file", Args: `{"path":"f"}`, OK: true})
	}
	calls = append(calls, ptc.Call{Name: "write_file", Args: `{}`, Stubbed: true, OK: true})
	ev := FormatEvent("ptc_trace", map[string]any{"calls": calls, "dry_run": true})
	if !ev.Fold || !ev.Collapsed {
		t.Fatalf("run_code trace should be a collapsed fold: %+v", ev)
	}
	for _, want := range []string{"run_code", "11 call(s)", "10 read_file", "1 stubbed", "dry run"} {
		if !strings.Contains(ev.Summary, want) {
			t.Fatalf("trace summary missing %q:\n%s", want, ev.Summary)
		}
	}
	// Expanding shows every call, nothing is counted away.
	if n := strings.Count(ansi.Strip(ev.Detail), "read_file"); n != 10 {
		t.Fatalf("expanded detail should list all 10 read_file calls, got %d:\n%s", n, ev.Detail)
	}
	if strings.Contains(ev.Detail, "more") {
		t.Fatalf("expanded detail must not truncate:\n%s", ev.Detail)
	}
}
