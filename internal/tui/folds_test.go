package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/KunjShah95/gif/internal/ptc"
)

func TestScrollBoxFoldsToggleAndHitTest(t *testing.T) {
	sb := NewScrollBox(true)
	sb.SetSize(60, 12)
	sb.Append("before")
	sb.AppendFold("f1", true,
		func(int) string { return "run_code summary" },
		func(int) string { return "detail one\ndetail two" })
	sb.AppendFold("f2", false,
		func(int) string { return "task summary" },
		func(int) string { return "task detail" })

	plain := sb.PlainText()
	if !strings.Contains(plain, "▸ run_code summary") || strings.Contains(plain, "detail one") {
		t.Fatalf("collapsed fold:\n%s", plain)
	}
	if !strings.Contains(plain, "▾ task summary") || !strings.Contains(plain, "task detail") {
		t.Fatalf("expanded fold:\n%s", plain)
	}
	if sb.FoldCount() != 2 {
		t.Fatalf("fold count=%d", sb.FoldCount())
	}

	if !sb.ToggleFold("f1") || !strings.Contains(sb.PlainText(), "detail one") {
		t.Fatalf("toggle f1 should expand it:\n%s", sb.PlainText())
	}
	if sb.ToggleFold("missing") {
		t.Fatal("unknown fold id must report false")
	}

	// Clicking any row of a block toggles it (row hit-testing).
	rows := strings.Split(ansi.Strip(sb.PlainText()), "\n")
	row := -1
	for i, ln := range rows {
		if strings.Contains(ln, "task summary") {
			row = i
			break
		}
	}
	if row < 0 || !sb.ToggleFoldAt(row) {
		t.Fatalf("click row %d should toggle f2", row)
	}
	if strings.Contains(sb.PlainText(), "task detail") {
		t.Fatalf("f2 should be collapsed after click:\n%s", sb.PlainText())
	}
	if sb.ToggleFoldAt(len(rows) + 3) {
		t.Fatal("out-of-range row must not toggle")
	}

	if n := sb.SetAllFolds(true); n != 2 || strings.Contains(sb.PlainText(), "detail") {
		t.Fatalf("collapse all n=%d:\n%s", n, sb.PlainText())
	}
	sb.SetAllFolds(false)
	if !strings.Contains(sb.PlainText(), "detail one") || !strings.Contains(sb.PlainText(), "task detail") {
		t.Fatalf("expand all:\n%s", sb.PlainText())
	}
}

func TestScrollBoxFoldCursor(t *testing.T) {
	sb := NewScrollBox(true)
	sb.SetSize(40, 8)
	sb.AppendFold("a", false, func(int) string { return "a" }, func(int) string { return "da" })
	sb.AppendFold("b", true, func(int) string { return "b" }, func(int) string { return "db" })

	if id, ok := sb.SelectFold(1); !ok || id != "a" {
		t.Fatalf("first select=%q ok=%v", id, ok)
	}
	if id, _ := sb.SelectFold(1); id != "b" {
		t.Fatalf("next select=%q", id)
	}
	if id, _ := sb.SelectFold(1); id != "a" { // wraps
		t.Fatalf("wrap select=%q", id)
	}
	if !sb.ToggleSelectedFold() || strings.Contains(sb.PlainText(), "da") {
		t.Fatalf("toggle selected should collapse a:\n%s", sb.PlainText())
	}
	if !sb.ToggleSelectedFold() || !strings.Contains(sb.PlainText(), "da") {
		t.Fatalf("second toggle should expand a:\n%s", sb.PlainText())
	}

	empty := NewScrollBox(true)
	if _, ok := empty.SelectFold(1); ok || empty.ToggleSelectedFold() {
		t.Fatal("empty scrollbox has nothing to select")
	}
}

func TestScrollBoxCloneIsolatesFoldState(t *testing.T) {
	a := NewScrollBox(true)
	a.AppendFold("f", true, func(int) string { return "s" }, func(int) string { return "d" })
	b := a.Clone()
	b.ToggleFold("f")
	if strings.Contains(a.PlainText(), "d") {
		t.Fatal("toggling the clone must not touch the original")
	}
	if !strings.Contains(b.PlainText(), "d") {
		t.Fatal("clone should be expanded")
	}
}

func TestTaskProgressIsFoldable(t *testing.T) {
	ev := FormatEvent("task_progress", map[string]any{
		"id": "t1", "title": "Fix the parser", "turn": 4,
		"last_tool": "run_command", "checker": "failing",
	})
	if !ev.Fold || !ev.Collapsed {
		t.Fatalf("task progress should be a collapsed fold: %+v", ev)
	}
	for _, want := range []string{"t1", "turn 4", "run_command", "checks failing"} {
		if !strings.Contains(ev.Summary, want) {
			t.Fatalf("summary missing %q: %s", want, ev.Summary)
		}
	}
	if !strings.Contains(ev.Detail, "Fix the parser") {
		t.Fatalf("detail should carry the task title: %s", ev.Detail)
	}
}

func TestRunFoldKeys(t *testing.T) {
	m := NewRunWithInfo(func() {}, "ollama", "q", "t")
	out, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = out.(Model)
	m.onEvent(FormatEvent("ptc_trace", map[string]any{
		"calls": []ptc.Call{{Name: "read_file", Args: `{"path":"f"}`, OK: true}},
	}))
	if m.transcript.FoldCount() != 1 {
		t.Fatalf("fold count=%d", m.transcript.FoldCount())
	}
	press := func(s string) {
		out, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
		m = out.(Model)
	}
	// The detail line carries the per-call check mark; the summary does not.
	expanded := func() bool { return strings.Contains(m.transcript.PlainText(), "✓ read_file") }
	if expanded() {
		t.Fatal("trace starts collapsed")
	}
	press("}")
	press("z")
	if !expanded() {
		t.Fatalf("z should expand the selected block:\n%s", m.transcript.PlainText())
	}
	press("w")
	if expanded() {
		t.Fatal("w should collapse all blocks")
	}
	press("e")
	if !expanded() {
		t.Fatal("e should expand all blocks")
	}
}

func TestRunFoldClick(t *testing.T) {
	m := NewRunWithInfo(func() {}, "ollama", "q", "t")
	out, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = out.(Model)
	m.onEvent(FormatEvent("ptc_trace", map[string]any{
		"calls": []ptc.Call{{Name: "read_file", Args: `{"path":"f"}`, OK: true}},
	}))
	row := -1
	for i, ln := range strings.Split(m.transcript.PlainText(), "\n") {
		if strings.Contains(ln, "run_code") {
			row = i
			break
		}
	}
	if row < 0 {
		t.Fatal("trace block not found")
	}
	y := m.boxTopRow() + 1 + row - m.transcript.Offset()
	out, _ = m.Update(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: tea.MouseActionPress, X: 4, Y: y})
	m = out.(Model)
	if !strings.Contains(m.transcript.PlainText(), "✓ read_file") {
		t.Fatalf("click at row %d should expand the block:\n%s", y, m.transcript.PlainText())
	}
}

func TestRunFoldEnterSpaceToggleHeight(t *testing.T) {
	m := NewRunWithInfo(func() {}, "ollama", "q", "t")
	out, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = out.(Model)
	calls := []ptc.Call{
		{Name: "read_file", Args: `{"path":"a"}`, OK: true},
		{Name: "write_file", Args: `{"path":"b"}`, OK: true},
		{Name: "run_command", Args: `{"command":"true"}`, OK: false, Err: "boom"},
	}
	m.onEvent(FormatEvent("ptc_trace", map[string]any{"calls": calls}))
	h0 := m.transcript.RowCount()
	if m.transcript.FoldCount() != 1 {
		t.Fatalf("fold count=%d", m.transcript.FoldCount())
	}
	press := func(msg tea.KeyMsg) {
		out, _ := m.Update(msg)
		m = out.(Model)
	}
	press(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("}")}) // select the block
	press(tea.KeyMsg{Type: tea.KeyEnter})                     // Enter toggles
	if got := m.transcript.RowCount(); got != h0+3 {
		t.Fatalf("expanded height=%d want collapsed %d + 3 detail rows\n%s", got, h0, m.transcript.PlainText())
	}
	if !strings.Contains(m.transcript.PlainText(), "✗ run_command") {
		t.Fatalf("expanded detail missing inner call:\n%s", m.transcript.PlainText())
	}
	press(tea.KeyMsg{Type: tea.KeySpace}) // Space toggles back
	if got := m.transcript.RowCount(); got != h0 {
		t.Fatalf("collapsed height=%d want %d\n%s", got, h0, m.transcript.PlainText())
	}
	if strings.Contains(m.transcript.PlainText(), "✗ run_command") {
		t.Fatal("detail should be hidden after Space collapses")
	}
}

func TestTaskProgressCoalescesToOneRowPerTask(t *testing.T) {
	m := NewRunWithInfo(func() {}, "ollama", "q", "t")
	out, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = out.(Model)
	feed := func(id string, turn int) {
		m.onEvent(FormatEvent("task_progress", map[string]any{
			"id": id, "title": "Job " + id, "turn": turn, "last_tool": "read_file", "checker": "ok",
		}))
	}
	base := m.transcript.RowCount()
	for turn := 1; turn <= 5; turn++ {
		feed("t1", turn)
	}
	for turn := 1; turn <= 3; turn++ {
		feed("t2", turn)
	}
	if got := m.transcript.FoldCount(); got != 2 {
		t.Fatalf("want 2 task blocks (one per task), got %d\n%s", got, m.transcript.PlainText())
	}
	if got := m.transcript.RowCount(); got != base+2 {
		t.Fatalf("N tasks must occupy N collapsed rows regardless of turns: rows=%d base=%d", got, base)
	}
	plain := m.transcript.PlainText()
	if !strings.Contains(plain, "t1 · turn 5") || !strings.Contains(plain, "t2 · turn 3") {
		t.Fatalf("live summary should show the latest turn:\n%s", plain)
	}
	if strings.Contains(plain, "t1 · turn 1") {
		t.Fatalf("stale per-turn summaries must be coalesced away:\n%s", plain)
	}
	// Expanding shows the latest detail only.
	m.transcript.ToggleFold("task_progress-t1")
	if !strings.Contains(m.transcript.PlainText(), "turn") || strings.Contains(m.transcript.PlainText(), "turn 1\n") && strings.Contains(m.transcript.PlainText(), "Job t1") && strings.Count(m.transcript.PlainText(), "Job t1") != 1 {
		t.Fatalf("expanded block should show only the latest turn's detail:\n%s", m.transcript.PlainText())
	}
}
