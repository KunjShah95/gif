package tui

import (
	"context"
	"fmt"
	"github.com/KunjShah95/gif/internal/heal"
	"github.com/KunjShah95/gif/internal/store"
	"github.com/KunjShah95/gif/internal/usage"
	"os"
	"path/filepath"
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
	// The prompt box must survive across runs (GIF-style session).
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
	// GIF home-style: on the welcome screen the Task box is narrower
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

func TestCountDiffLinesHunkAware(t *testing.T) {
	// Headers outside hunks don't count; inside a hunk the first marker
	// decides, so added "+++i" / removed "-- comment" lines DO count.
	patch := "--- a/x.go\n+++ b/x.go\n@@ -1,2 +1,3 @@\n-old\n-- removed comment\n+++i++\n context\n"
	add, del := countDiffLines(patch)
	if add != 1 || del != 2 {
		t.Fatalf("add=%d del=%d, want 1/2", add, del)
	}
	// Lines outside any hunk never count.
	add, del = countDiffLines("+not in hunk\n--- a/x\n+++ b/x\n")
	if add != 0 || del != 0 {
		t.Fatalf("outside hunk: add=%d del=%d, want 0/0", add, del)
	}
}

func TestDiffTotalsOnlyCountEdits(t *testing.T) {
	m := NewRunWithInfo(func() {}, "ollama", "qwen", "fix it")
	out, _ := m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m = out.(Model)
	patch := "--- a/add.go\n+++ b/add.go\n@@ -1,1 +1,1 @@\n-x\n+y\n"
	// A read-only git_diff carrying the same patch must not inflate totals.
	m.onEvent(FormatEvent("tool", map[string]any{"tool": "git_diff", "args": `{}`, "result": patch}))
	if m.diffAdd != 0 || m.diffDel != 0 {
		t.Fatalf("git_diff counted: +%d -%d", m.diffAdd, m.diffDel)
	}
	// A real edit counts.
	m.onEvent(FormatEvent("tool", map[string]any{"tool": "edit_file", "args": `{"path":"add.go","old":"x","new":"y"}`, "result": patch}))
	if m.diffAdd != 1 || m.diffDel != 1 {
		t.Fatalf("edit not counted: +%d -%d", m.diffAdd, m.diffDel)
	}
	// Totals reset on the next submit (per-run stats, not session-cumulative).
	m.startSubmit("next task")
	if m.diffAdd != 0 || m.diffDel != 0 {
		t.Fatalf("counters not reset on submit: +%d -%d", m.diffAdd, m.diffDel)
	}
}

func TestComposeNarrowTerminalPromptWidth(t *testing.T) {
	// At 24 columns the welcome box interior is 16 wide; the textarea must
	// be sized to that interior, not clamped to a minimum of 20.
	st := &commands.State{Provider: "ollama", Model: "qwen"}
	cm := NewComposeWithState(context.Background(), nil, nil, "", st)
	out, _ := cm.Update(tea.WindowSizeMsg{Width: 24, Height: 40})
	cm = out.(ComposeModel)
	if got, want := cm.input.Width(), welcomeBoxW(24)-4; got != want {
		t.Fatalf("welcome textarea width=%d want box interior %d", got, want)
	}
	for _, ln := range strings.Split(cm.View(), "\n") {
		if lipgloss.Width(ln) > 24 {
			t.Fatalf("line exceeds 24 cols (%d): %q", lipgloss.Width(ln), ansi.Strip(ln))
		}
	}
}

func TestComposeViewDoesNotResizeInput(t *testing.T) {
	// Regression: View used to SetWidth on a textarea copy, which shares
	// the viewport pointer and silently shrank the real input after the
	// first command left the welcome state.
	st := &commands.State{Provider: "ollama", Model: "qwen"}
	cm := NewComposeWithState(context.Background(), nil, nil, "", st)
	out, _ := cm.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	cm = out.(ComposeModel)
	before := cm.input.Width()
	_ = cm.View()
	if got := cm.input.Width(); got != before {
		t.Fatalf("View mutated input width: %d -> %d", before, got)
	}
	// Leaving the welcome state (first output) widens the box via layout.
	cm.appendOutput("hello")
	if got, want := cm.input.Width(), 160-4; got != want {
		t.Fatalf("post-welcome input width=%d want %d", got, want)
	}
}

func TestSessionPromptQueueWhileRunning(t *testing.T) {
	// Multiple prompts sent while a run is active queue in order and each
	// is submitted after the previous run finishes.
	var submitted []string
	m := NewRunWithInfo(func() {}, "ollama", "qwen", "")
	m.EnableSessionPrompt(&commands.State{Provider: "ollama", Model: "qwen"}, nil, nil,
		func(task string, _ []string, _ bool) { submitted = append(submitted, task) }, nil)
	out, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = out.(Model)
	m = typeText(m, "first")
	out, cmd := m.Update(key(tea.KeyEnter))
	m = out.(Model)
	if cmd != nil {
		cmd()
	}
	if !m.running {
		t.Fatal("first task should be running")
	}
	// Queue two more while running.
	for _, q := range []string{"second", "third"} {
		m = typeText(m, q)
		out, _ = m.Update(key(tea.KeyEnter))
		m = out.(Model)
	}
	if len(m.pendingQ) != 2 || m.pendingQ[0] != "second" || m.pendingQ[1] != "third" {
		t.Fatalf("queue=%v", m.pendingQ)
	}
	// Each Done drains exactly one queued prompt, in order.
	for _, want := range []string{"second", "third"} {
		out, cmd = m.Update(DoneMsg{Status: "done", Turns: 1, Final: "ok"})
		m = out.(Model)
		if cmd != nil {
			cmd()
		}
		if submitted[len(submitted)-1] != want {
			t.Fatalf("drained submit=%v want last=%q", submitted, want)
		}
		if !m.running {
			t.Fatalf("queued %q should be running", want)
		}
	}
	out, _ = m.Update(DoneMsg{Status: "done", Turns: 1, Final: "ok"})
	m = out.(Model)
	if m.running || len(m.pendingQ) != 0 {
		t.Fatalf("queue should be empty and idle: running=%v q=%v", m.running, m.pendingQ)
	}
	if len(submitted) != 3 {
		t.Fatalf("submitted=%v", submitted)
	}
}

func TestSessionPromptStagingMultipleFiles(t *testing.T) {
	dir := t.TempDir()
	mk := func(name string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("package x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	a, b := mk("alpha.go"), mk("beta.go")

	var submitted []string
	m := NewRunWithInfo(func() {}, "ollama", "qwen", "")
	m.EnableSessionPrompt(&commands.State{Provider: "ollama", Model: "qwen", Workspace: dir}, nil, nil,
		func(task string, _ []string, _ bool) { submitted = append(submitted, task) }, nil)
	out, _ := m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m = out.(Model)

	if !m.stageFile(a) || !m.stageFile(b) {
		t.Fatal("stageFile should accept both real files")
	}
	if m.stageFile(a) && len(m.stagedFiles) != 2 {
		t.Fatalf("duplicate staging must dedupe: %v", m.stagedFiles)
	}
	if m.stageFile(dir) {
		t.Fatal("directories must not stage")
	}
	if !strings.Contains(ansi.Strip(m.View()), "staged:") {
		t.Fatalf("staging chips missing from prompt:\n%s", ansi.Strip(m.View()))
	}
	// Workspace-relative staging (the cmdState.Files form).
	if !m.stageFile("alpha.go") {
		t.Fatal("workspace-relative path should stage via workspace resolution")
	}

	m = typeText(m, "fix both files")
	out, cmd := m.Update(key(tea.KeyEnter))
	m = out.(Model)
	if cmd != nil {
		cmd()
	}
	if len(submitted) != 1 {
		t.Fatalf("submitted=%v", submitted)
	}
	if !strings.Contains(submitted[0], "Staged files") || !strings.Contains(submitted[0], a) || !strings.Contains(submitted[0], b) {
		t.Fatalf("staged files not sent with task:\n%s", submitted[0])
	}
	if len(m.stagedFiles) != 0 {
		t.Fatalf("staging must clear after send: %v", m.stagedFiles)
	}
}

func TestSpotlightStagesFileAndSelectsModel(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "spotunique.go")
	if err := os.WriteFile(p, []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := &commands.State{Provider: "ollama", Model: "qwen", Workspace: dir, Files: []string{p}}
	m := NewRunWithInfo(func() {}, "ollama", "qwen", "")
	m.EnableSessionPrompt(st, nil, nil, func(string, []string, bool) {}, nil)
	out, _ := m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m = out.(Model)
	m.spotModels = []string{"llama3.1"}

	// ctrl+k opens Spotlight from the prompt.
	out, _ = m.Update(key(tea.KeyCtrlK))
	m = out.(Model)
	if !m.spotMode {
		t.Fatal("ctrl+k should open Spotlight")
	}
	if !strings.Contains(ansi.Strip(m.View()), "Spotlight") {
		t.Fatalf("Spotlight not rendered:\n%s", ansi.Strip(m.View()))
	}

	// Filter to the unique file and activate it -> staged.
	m.spotQuery = "spotunique"
	m.spotIdx = 0
	items := m.spotItems()
	found := false
	for i, it := range items {
		if it.kind == "file" && it.value == p {
			found = true
			m.spotIdx = i
		}
	}
	if !found {
		t.Fatalf("file item missing from spotlight: %+v", items)
	}
	out, _ = m.Update(key(tea.KeyEnter))
	m = out.(Model)
	if m.spotMode {
		t.Fatal("selection should close Spotlight")
	}
	if len(m.stagedFiles) != 1 || m.stagedFiles[0] != p {
		t.Fatalf("spotlight file should stage: %v", m.stagedFiles)
	}

	// Reopen, filter to a model, activate -> model switched live.
	out, _ = m.Update(key(tea.KeyCtrlK))
	m = out.(Model)
	m.spotQuery = "llama3.1"
	m.spotIdx = 0
	found = false
	for i, it := range m.spotItems() {
		if it.kind == "model" {
			found = true
			m.spotIdx = i
		}
	}
	if !found {
		t.Fatalf("model item missing: %+v", m.spotItems())
	}
	out, _ = m.Update(key(tea.KeyEnter))
	m = out.(Model)
	if st.Model != "llama3.1" || m.model != "llama3.1" {
		t.Fatalf("model not switched: state=%q model=%q", st.Model, m.model)
	}

	// Esc closes without changes.
	out, _ = m.Update(key(tea.KeyCtrlK))
	m = out.(Model)
	if !m.spotMode {
		t.Fatal("ctrl+k should reopen Spotlight")
	}
	out, _ = m.Update(key(tea.KeyEsc))
	m = out.(Model)
	if m.spotMode {
		t.Fatal("esc should close Spotlight")
	}
}

func TestPromptQueuesWhileRunning(t *testing.T) {
	var submitted []string
	m := NewRunWithInfo(func() {}, "ollama", "qwen", "")
	m.EnableSessionPrompt(&commands.State{Provider: "ollama", Model: "qwen"}, nil, nil,
		func(task string, _ []string, _ bool) { submitted = append(submitted, task) }, nil)
	out, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = out.(Model)

	m.running = true // a task is in flight; the box must stay editable
	m = typeText(m, "queued one")
	out, cmd := m.Update(key(tea.KeyEnter))
	m = out.(Model)
	if cmd != nil {
		t.Fatal("queueing must not start a second run")
	}
	m = typeText(m, "queued two")
	out, _ = m.Update(key(tea.KeyEnter))
	m = out.(Model)
	if len(m.pendingQ) != 2 || m.pendingQ[0] != "queued one" || m.pendingQ[1] != "queued two" {
		t.Fatalf("queue = %v", m.pendingQ)
	}
	if m.prompt.Value() != "" {
		t.Fatalf("prompt should clear after queueing, got %q", m.prompt.Value())
	}
	if !strings.Contains(m.View(), "2 queued") {
		t.Fatalf("queue indicator missing from view:\n%s", m.View())
	}

	// Finishing the run dequeues the first task and starts it.
	out, cmd = m.Update(DoneMsg{Status: "done", Turns: 1, Final: "ok"})
	m = out.(Model)
	if cmd == nil || !m.running || len(m.pendingQ) != 1 {
		t.Fatalf("dequeue failed: cmd=%v running=%v queue=%v", cmd != nil, m.running, m.pendingQ)
	}
	cmd()
	if len(submitted) != 1 || submitted[0] != "queued one" {
		t.Fatalf("submitted = %v", submitted)
	}
}

func TestLeaderXClearsQueue(t *testing.T) {
	m := NewRunWithInfo(func() {}, "ollama", "qwen", "")
	m.EnableSessionPrompt(&commands.State{Provider: "ollama", Model: "qwen"}, nil, nil,
		func(string, []string, bool) {}, nil)
	out, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = out.(Model)
	m.pendingQ = []string{"a", "b"}
	out, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlX})
	m = out.(Model)
	out, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}})
	m = out.(Model)
	if len(m.pendingQ) != 0 {
		t.Fatalf("queue = %v", m.pendingQ)
	}
}

func TestReopenSessionAlsoResumes(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	id, err := st.NewRun("task")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Event(id, "final", map[string]any{"text": "done"}); err != nil {
		t.Fatal(err)
	}
	var got string
	cs := &commands.State{Workspace: dir}
	m := NewRunWithInfo(func() {}, "ollama", "qwen", "")
	m.EnableSessionPrompt(cs, nil, nil, func(string, []string, bool) {}, func(id string) error { got = id; return nil })
	m.reopenSession(id)
	if got != id {
		t.Fatalf("resume callback got %q, want %q", got, id)
	}
}

func TestCtxChip(t *testing.T) {
	if ctxChip(0, 100000) != "" {
		t.Fatal("no chip before first turn")
	}
	if got := ctxChip(12300, 100000); got != "12.3k · 12%" {
		t.Fatalf("got %q", got)
	}
	if got := ctxChip(500, 0); got != "500" {
		t.Fatalf("got %q", got)
	}
}

func TestCtrlPOpensPalette(t *testing.T) {
	m := NewRunWithInfo(func() {}, "ollama", "qwen", "")
	m.EnableSessionPrompt(&commands.State{Workspace: t.TempDir()}, nil, nil, func(string, []string, bool) {}, nil)
	out, _ := m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m = out.(Model)
	out, _ = m.Update(key(tea.KeyCtrlP))
	m = out.(Model)
	if !m.spotMode {
		t.Fatal("ctrl+p should open the command palette")
	}
}

func TestLeaderChords(t *testing.T) {
	m := NewRunWithInfo(func() {}, "ollama", "qwen", "")
	m.EnableSessionPrompt(&commands.State{Workspace: t.TempDir()}, nil, nil, func(string, []string, bool) {}, nil)
	out, _ := m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m = out.(Model)

	// ctrl+x then b toggles the sidebar.
	if m.sidebarWidth() == 0 {
		t.Fatal("sidebar should start visible at width 140")
	}
	out, _ = m.Update(key(tea.KeyCtrlX))
	m = out.(Model)
	if !m.leader {
		t.Fatal("ctrl+x should arm the leader")
	}
	out, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	m = out.(Model)
	if m.leader || m.sidebarWidth() != 0 {
		t.Fatalf("leader+b should hide the sidebar (leader=%v width=%d)", m.leader, m.sidebarWidth())
	}

	// ctrl+x then a toggles plan mode.
	out, _ = m.Update(key(tea.KeyCtrlX))
	m = out.(Model)
	out, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	m = out.(Model)
	if !m.cmdState.Plan {
		t.Fatal("leader+a should enable plan mode")
	}

	// An unknown chord just cancels the leader.
	out, _ = m.Update(key(tea.KeyCtrlX))
	m = out.(Model)
	out, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'z'}})
	m = out.(Model)
	if m.leader {
		t.Fatal("unknown chord should cancel the leader")
	}
}

func TestThemeSwitchRebuildsStyles(t *testing.T) {
	prev := prefsPath
	prefsFile := filepath.Join(t.TempDir(), "tui.json")
	prefsPath = func() string { return prefsFile }
	defer func() { prefsPath = prev; SetTheme("gif") }()

	if SetTheme("nope") {
		t.Fatal("unknown theme must be rejected")
	}
	if !SetTheme("nord") || theme.Accent != "#88C0D0" || activeTheme != "nord" {
		t.Fatalf("nord not applied: %v %s", theme.Accent, activeTheme)
	}
	if got := headerStyle.GetForeground(); got != lipgloss.Color("#88C0D0") {
		t.Fatalf("cached style not rebuilt: %v", got)
	}
	for _, n := range themeOrder {
		if _, ok := themes[n]; !ok {
			t.Fatalf("themeOrder lists %q with no palette", n)
		}
	}

	// ctrl+x t opens the picker; enter applies and persists.
	m := NewRunWithInfo(func() {}, "ollama", "qwen", "")
	m.EnableSessionPrompt(&commands.State{Workspace: t.TempDir()}, nil, nil, func(string, []string, bool) {}, nil)
	out, _ := m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m = out.(Model)
	out, _ = m.Update(key(tea.KeyCtrlX))
	m = out.(Model)
	out, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'t'}})
	m = out.(Model)
	if !m.pickMode || m.pickKind != "theme" {
		t.Fatal("leader+t should open the theme picker")
	}
	m.picker.SelectValue("dracula")
	out, _ = m.Update(key(tea.KeyEnter))
	m = out.(Model)
	if activeTheme != "dracula" || LoadPrefs().Theme != "dracula" {
		t.Fatalf("theme not applied/persisted: %s %q", activeTheme, LoadPrefs().Theme)
	}
}

func chord(t *testing.T, m Model, r rune) Model {
	t.Helper()
	out, _ := m.Update(key(tea.KeyCtrlX))
	m = out.(Model)
	out, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	return out.(Model)
}

func newSessionModel(t *testing.T) Model {
	t.Helper()
	dir := t.TempDir()
	m := NewRunWithInfo(func() {}, "ollama", "qwen", "")
	m.EnableSessionPrompt(&commands.State{Provider: "ollama", Model: "qwen", Workspace: dir}, nil, nil, func(string, []string, bool) {}, nil)
	out, _ := m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	return out.(Model)
}

func TestHomeScreenThenTranscript(t *testing.T) {
	m := newSessionModel(t)
	if !m.isHome() {
		t.Fatal("a fresh session should show the home screen")
	}
	if !strings.Contains(ansi.Strip(m.View()), "Go Intelligent Fixer") {
		t.Fatalf("home view missing logo subtitle:\n%s", ansi.Strip(m.View()))
	}
	out, _ := m.Update(placeholderTickMsg{})
	m = out.(Model)
	if m.placeholderIdx != 1 || m.prompt.Placeholder != homePlaceholders[1] {
		t.Fatalf("placeholder did not rotate: %d %q", m.placeholderIdx, m.prompt.Placeholder)
	}
	m.transcript.Append("› hello")
	if m.isHome() {
		t.Fatal("home screen must disappear once the transcript has content")
	}
}

func TestStatusAndMCPDialogs(t *testing.T) {
	m := newSessionModel(t)
	m = chord(t, m, 's')
	if m.dlg == nil || m.dlg.title != "Status" || !strings.Contains(ansi.Strip(m.View()), "provider") {
		t.Fatal("leader+s should open the status dialog")
	}
	out, _ := m.Update(key(tea.KeyEsc))
	m = out.(Model)
	if m.dlg != nil {
		t.Fatal("esc should close the dialog")
	}
	m = chord(t, m, 'p')
	if m.dlg == nil || m.dlg.title != "MCP & tools" {
		t.Fatal("leader+p should open the MCP dialog")
	}
}

func TestCompactChordRequestsCompaction(t *testing.T) {
	commands.TakeCompact()
	m := newSessionModel(t)
	chord(t, m, 'c')
	if !commands.TakeCompact() {
		t.Fatal("leader+c should request compaction")
	}
}

func TestFindChordStartsSearch(t *testing.T) {
	m := newSessionModel(t)
	m = chord(t, m, 'f')
	if !m.searching {
		t.Fatal("leader+f should start find")
	}
}

func TestTimelineJumpsTranscript(t *testing.T) {
	m := newSessionModel(t)
	m.transcript.Append("› fix the bug")
	for i := 0; i < 40; i++ {
		m.transcript.Append("filler line")
	}
	m.transcript.Append("⚙ edit_file main.go")
	m = chord(t, m, 'g')
	if !m.pickMode || m.pickKind != "timeline" {
		t.Fatal("leader+g should open the timeline picker")
	}
	out, _ := m.Update(key(tea.KeyEnter))
	m = out.(Model)
	if m.pickMode {
		t.Fatal("enter should close the timeline picker")
	}
}

func TestExportWritesMarkdown(t *testing.T) {
	m := newSessionModel(t)
	m.transcript.Append("› hello export")
	path, err := m.exportTranscript()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "hello export") {
		t.Fatalf("export missing content: %v %q", err, data)
	}
}

func TestDiffViewerOpensAndCloses(t *testing.T) {
	m := newSessionModel(t)
	m = chord(t, m, 'd')
	if m.diffV != nil {
		t.Fatal("diff viewer must not open with no changes")
	}
	m.changes.Append("+++ b/a.go\n+x")
	m = chord(t, m, 'd')
	if m.diffV == nil {
		t.Fatal("leader+d should open the diff viewer when changes exist")
	}
	if !strings.Contains(ansi.Strip(m.View()), "Diff viewer") {
		t.Fatal("diff viewer not rendered")
	}
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	m = out.(Model)
	out, _ = m.Update(key(tea.KeyEsc))
	m = out.(Model)
	if m.diffV != nil {
		t.Fatal("esc should close the diff viewer")
	}
}

func TestSessionTabsOpenCycleClose(t *testing.T) {
	m := newSessionModel(t)
	m.openSessionTab("run-a", []string{"line a"})
	m.openSessionTab("run-b", []string{"line b"})
	if len(m.sessTabs) != 2 || m.sessTab != 2 {
		t.Fatalf("tabs=%d active=%d", len(m.sessTabs), m.sessTab)
	}
	m.openSessionTab("run-a", nil) // reopening focuses the existing tab
	if len(m.sessTabs) != 2 || m.sessTab != 1 {
		t.Fatalf("reopen should reuse tab: tabs=%d active=%d", len(m.sessTabs), m.sessTab)
	}
	if !strings.Contains(ansi.Strip(m.View()), "run-a") || !strings.Contains(ansi.Strip(m.View()), "s1") {
		t.Fatal("tab rail should list live and opened sessions")
	}
	m.cycleSessionTab(1)
	if m.sessTab != 2 {
		t.Fatalf("cycle next: %d", m.sessTab)
	}
	m.cycleSessionTab(1)
	if m.sessTab != 0 {
		t.Fatalf("cycle should wrap to live: %d", m.sessTab)
	}
	m.sessTab = 2
	m.closeSessionTab()
	if len(m.sessTabs) != 1 || m.sessTab != 1 {
		t.Fatalf("close: tabs=%d active=%d", len(m.sessTabs), m.sessTab)
	}
}

func TestSessionsDialogNeedsRuns(t *testing.T) {
	m := newSessionModel(t)
	if cmd := m.openSessionsDialog(); cmd == nil {
		t.Fatal("empty workspace should toast, not open an empty dialog")
	}
	if m.pickMode {
		t.Fatal("no picker expected without sessions")
	}
}

func TestMCPDialogListsConfiguredServers(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "gif.yaml"), []byte("mcp_servers:\n  - docs: http://127.0.0.1:9000\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := NewRunWithInfo(func() {}, "ollama", "qwen", "")
	m.EnableSessionPrompt(&commands.State{Workspace: dir}, nil, nil, func(string, []string, bool) {}, nil)
	out, _ := m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m = out.(Model)
	m = chord(t, m, 'p')
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "docs") || !strings.Contains(v, "http://127.0.0.1:9000") {
		t.Fatalf("MCP dialog should list gif.yaml servers:\n%s", v)
	}
}

func newMultiModel(t *testing.T, submits *[]string) Model {
	t.Helper()
	m := NewRunWithInfo(func() {}, "ollama", "qwen", "")
	m.EnableSessionPrompt(&commands.State{Provider: "ollama", Model: "qwen", Workspace: t.TempDir()}, nil, nil,
		func(string, []string, bool) {}, nil)
	m.EnableSessions(func(sess, task string, _ []string, _ bool) {
		*submits = append(*submits, sess+":"+task)
	}, func(string, string) error { return nil })
	out, _ := m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	return out.(Model)
}

func TestLiveSessionsIsolateEvents(t *testing.T) {
	var submits []string
	m := newMultiModel(t, &submits)
	m.transcript.Append("s1 only line")
	m.running = true
	m.task = "first task"

	out, _ := m.Update(key(tea.KeyCtrlX))
	m = out.(Model)
	out, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	m = out.(Model)
	if len(m.live) != 2 || m.curSessID() != "s2" {
		t.Fatalf("leader+n should open and focus s2: live=%d cur=%s", len(m.live), m.curSessID())
	}
	if strings.Contains(m.transcript.PlainText(), "s1 only line") || m.running {
		t.Fatal("new session must start with its own empty, idle state")
	}
	if !m.live[0].state.running || m.live[0].state.task != "first task" {
		t.Fatal("s1 must keep running in the background with its own state")
	}

	// An event for background session s1 lands in s1's transcript, not s2's.
	out, _ = m.Update(SessionEventMsg{Session: "s1", Msg: EventMsg{Kind: "llm", Text: "hello from s1", Turn: 1}})
	m = out.(Model)
	if strings.Contains(m.transcript.PlainText(), "hello from s1") {
		t.Fatal("background event leaked into the foreground session")
	}
	if !strings.Contains(m.live[0].state.transcript.PlainText(), "hello from s1") {
		t.Fatalf("background event missing from s1: %q", m.live[0].state.transcript.PlainText())
	}
	if m.curSessID() != "s2" {
		t.Fatal("foreground session must be unchanged by routing")
	}

	// Done in the background marks it unread and stops only s1.
	out, _ = m.Update(SessionEventMsg{Session: "s1", Msg: DoneMsg{Status: "done", Turns: 1, Final: "ok"}})
	m = out.(Model)
	if m.live[0].state.running || !m.live[0].unread {
		t.Fatalf("s1 should be finished+unread: running=%v unread=%v", m.live[0].state.running, m.live[0].unread)
	}
	if !strings.Contains(ansi.Strip(m.View()), "s1") {
		t.Fatal("tab rail should show both live sessions")
	}

	// Switching back restores s1 and clears unread.
	m.cycleSessionTab(-1)
	if m.curSessID() != "s1" || m.live[0].unread || !strings.Contains(m.transcript.PlainText(), "hello from s1") {
		t.Fatal("switching must restore the session's own transcript")
	}
}

func TestSubmitRoutesToForegroundSession(t *testing.T) {
	var submits []string
	m := newMultiModel(t, &submits)
	out, _ := m.Update(key(tea.KeyCtrlX))
	m = out.(Model)
	out, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	m = out.(Model)
	cmd := m.startSubmit("do the thing in s2")
	if cmd == nil {
		t.Fatal("submit should return a command")
	}
	cmd()
	if len(submits) != 1 || submits[0] != "s2:do the thing in s2" {
		t.Fatalf("submit must carry the session id: %v", submits)
	}
}

func TestCloseLiveSession(t *testing.T) {
	var submits []string
	m := newMultiModel(t, &submits)
	if cmd := m.closeLiveSession(); cmd == nil || len(m.live) != 1 {
		t.Fatal("the only live session cannot be closed")
	}
	m.newLiveSession()
	m.closeLiveSession()
	if len(m.live) != 1 || m.curSessID() != "s1" {
		t.Fatalf("close should return to s1: live=%d cur=%s", len(m.live), m.curSessID())
	}
}

func TestApprovalsQueueAcrossSessions(t *testing.T) {
	var submits []string
	m := newMultiModel(t, &submits)
	r1, r2 := make(chan bool, 1), make(chan bool, 1)
	out, _ := m.Update(ApprovalMsg{Tool: "a", Reply: r1})
	m = out.(Model)
	out, _ = m.Update(ApprovalMsg{Tool: "b", Reply: r2})
	m = out.(Model)
	if m.approval == nil || m.approval.tool != "a" || len(m.approvalQ) != 1 {
		t.Fatalf("second approval must queue behind the first: %+v q=%d", m.approval, len(m.approvalQ))
	}
	m.resolveApproval(true)
	if !<-r1 || m.approval == nil || m.approval.tool != "b" {
		t.Fatal("answering the first must surface the second")
	}
	m.resolveApproval(false)
	if <-r2 || m.approval != nil {
		t.Fatal("second approval should be answered false and cleared")
	}
}

func TestWorktreeSessionLifecycle(t *testing.T) {
	var submits []string
	m := newMultiModel(t, &submits)

	// Without the hook, isolation is refused and no session is created.
	m = chord(t, m, 'v')
	if len(m.live) != 1 {
		t.Fatal("leader+v without worktree support must not open a session")
	}

	var created, closed []string
	m.EnableWorktrees(func(sess string) (string, error) {
		created = append(created, sess)
		return "/tmp/wt-" + sess, nil
	}, func(sess string) (string, error) {
		closed = append(closed, sess)
		return "/ws/.gif/exports/" + sess + ".patch", nil
	})
	m = chord(t, m, 'v')
	if len(m.live) != 2 || m.live[1].root != "/tmp/wt-s2" || len(created) != 1 {
		t.Fatalf("leader+v should open s2 in a worktree: live=%d created=%v", len(m.live), created)
	}
	if !strings.Contains(ansi.Strip(m.View()), "⎇ s2") {
		t.Fatal("tab rail should mark the isolated session with ⎇")
	}

	// Workspaces dialog shows each session's directory.
	m = chord(t, m, 'o')
	v := strings.ReplaceAll(ansi.Strip(m.View()), "\\", "/")
	if m.dlg == nil || !strings.Contains(v, "/tmp/wt-s2") || !strings.Contains(v, "isolated git worktree") || !strings.Contains(v, "s1  idle") {
		t.Fatalf("workspaces dialog incomplete:\n%s", v)
	}
	out, _ := m.Update(key(tea.KeyEsc))
	m = out.(Model)

	// Closing the isolated session removes its worktree and reports the patch.
	m = chord(t, m, 'w')
	if len(m.live) != 1 || len(closed) != 1 || closed[0] != "s2" {
		t.Fatalf("close should clean up s2: live=%d closed=%v", len(m.live), closed)
	}
	if !strings.Contains(m.toast, "s2.patch") {
		t.Fatalf("toast should name the saved patch, got %q", m.toast)
	}
}

func TestEditorResultLoadsIntoPrompt(t *testing.T) {
	m := newSessionModel(t)
	out, _ := m.Update(editorDoneMsg{text: "line one\nline two"})
	m = out.(Model)
	if m.prompt.Value() != "line one\nline two" || m.focus != focusPrompt {
		t.Fatalf("editor text not loaded: %q focus=%d", m.prompt.Value(), m.focus)
	}
	out, _ = m.Update(editorDoneMsg{err: os.ErrNotExist})
	m = out.(Model)
	if !strings.Contains(m.toast, "editor") {
		t.Fatalf("editor failure should toast, got %q", m.toast)
	}
}

func TestEditorNeedsEditorEnv(t *testing.T) {
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "")
	m := newSessionModel(t)
	if cmd := m.editPromptCmd(); cmd == nil {
		t.Fatal("without $EDITOR the command should toast")
	}
	if !strings.Contains(m.toast, "EDITOR") {
		t.Fatalf("toast should explain, got %q", m.toast)
	}
}

func TestMCPSlashAddRemove(t *testing.T) {
	dir := t.TempDir()
	m := NewRunWithInfo(func() {}, "ollama", "qwen", "")
	m.EnableSessionPrompt(&commands.State{Workspace: dir}, nil, nil, func(string, []string, bool) {}, nil)
	out, _ := m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m = out.(Model)

	m.sessionSlash("/mcp add docs http://127.0.0.1:9000")
	data, err := os.ReadFile(filepath.Join(dir, "gif.yaml"))
	if err != nil || !strings.Contains(string(data), "- docs: http://127.0.0.1:9000") {
		t.Fatalf("/mcp add should write gif.yaml: %v %q", err, data)
	}
	if m.dlg == nil || !strings.Contains(ansi.Strip(m.View()), "docs") {
		t.Fatal("/mcp add should show the updated MCP dialog")
	}
	m.dlg = nil
	m.sessionSlash("/mcp remove docs")
	data, _ = os.ReadFile(filepath.Join(dir, "gif.yaml"))
	if strings.Contains(string(data), "docs") {
		t.Fatalf("/mcp remove should delete the server: %q", data)
	}
	m.sessionSlash("/mcp add ../x http://x")
	if !strings.Contains(m.toast, "invalid") {
		t.Fatalf("a bad name should toast an error, got %q", m.toast)
	}
}

func TestUndoRedoChordsAndSlash(t *testing.T) {
	m := newSessionModel(t)
	var calls []string
	m.EnableControl(
		func(sess string) (string, error) { calls = append(calls, "undo:"+sess); return "run-1", nil },
		func(sess string) (string, error) { calls = append(calls, "redo:"+sess); return "run-1", nil },
		func(string) bool { return true })
	m = chord(t, m, 'u')
	if !strings.Contains(m.transcript.PlainText(), "reverted") {
		t.Fatalf("undo should note the revert in the transcript: %q", m.transcript.PlainText())
	}
	m = chord(t, m, 'r')
	m.sessionSlash("/undo")
	m.sessionSlash("/redo")
	want := []string{"undo:s1", "redo:s1", "undo:s1", "redo:s1"}
	if strings.Join(calls, ",") != strings.Join(want, ",") {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
	// Refused while a task is running.
	m.running = true
	calls = nil
	m.undoCmd()
	if len(calls) != 0 || !strings.Contains(m.toast, "wait") {
		t.Fatalf("undo during a run must be refused: calls=%v toast=%q", calls, m.toast)
	}
}

func TestDoubleEscInterruptsRunningTask(t *testing.T) {
	m := newSessionModel(t)
	var interrupted []string
	m.EnableControl(nil, nil, func(sess string) bool { interrupted = append(interrupted, sess); return true })
	m.running = true
	m.focus = focusPrompt
	out, _ := m.Update(key(tea.KeyEsc))
	m = out.(Model)
	if len(interrupted) != 0 || m.focus != focusPrompt {
		t.Fatal("first esc only arms the interrupt and keeps focus")
	}
	out, _ = m.Update(key(tea.KeyEsc))
	m = out.(Model)
	if len(interrupted) != 1 || interrupted[0] != "s1" {
		t.Fatalf("second esc should interrupt s1, got %v", interrupted)
	}
}

func TestScrollBoxCloneIsIndependent(t *testing.T) {
	a := NewScrollBox(true)
	for i := 0; i < 3; i++ {
		a.Append("shared")
	}
	b := a.Clone()
	a.Append("only a")
	b.Append("only b")
	if strings.Contains(b.PlainText(), "only a") || strings.Contains(a.PlainText(), "only b") {
		t.Fatalf("clones must not share storage:\na=%q\nb=%q", a.PlainText(), b.PlainText())
	}
	if !strings.Contains(a.PlainText(), "shared") || !strings.Contains(b.PlainText(), "shared") {
		t.Fatal("clone must keep the original content")
	}
}

func TestRenameAndForkSession(t *testing.T) {
	var forked [][2]string
	var submits []string
	m := newMultiModel(t, &submits)
	m.EnableFork(func(from, to string) error { forked = append(forked, [2]string{from, to}); return nil })

	m.transcript.Append("› original work")
	m.renameLiveSession("  refactor auth  ")
	if m.live[0].name != "refactor auth" || !strings.Contains(ansi.Strip(m.View()), "refactor auth") {
		t.Fatalf("rename should label the tab: %q", m.live[0].name)
	}
	m.sessionSlash("/rename payments")
	if m.live[0].name != "payments" {
		t.Fatalf("/rename should rename, got %q", m.live[0].name)
	}

	m = chord(t, m, 'y')
	if len(m.live) != 2 || m.curSessID() != "s2" || len(forked) != 1 || forked[0] != [2]string{"s1", "s2"} {
		t.Fatalf("leader+y should fork s1 into s2: live=%d cur=%s forked=%v", len(m.live), m.curSessID(), forked)
	}
	if !strings.Contains(m.transcript.PlainText(), "original work") || !strings.Contains(m.transcript.PlainText(), "forked from s1") {
		t.Fatalf("fork should start with the original transcript: %q", m.transcript.PlainText())
	}
	if !strings.Contains(m.live[1].name, "⑂") || m.running {
		t.Fatalf("fork should be named and idle: %q running=%v", m.live[1].name, m.running)
	}
	// Work in the fork must not leak back into the original.
	m.transcript.Append("› fork-only work")
	m.cycleSessionTab(-1)
	if m.curSessID() != "s1" || strings.Contains(m.transcript.PlainText(), "fork-only") {
		t.Fatalf("the original must be unaffected by work in the fork: %q", m.transcript.PlainText())
	}

	// A running session cannot be forked.
	m.running = true
	if m.forkLiveSession(); len(m.live) != 2 {
		t.Fatal("forking a running session must be refused")
	}
}

func TestPromptStashRoundTrip(t *testing.T) {
	prev := prefsPath
	prefsFile := filepath.Join(t.TempDir(), "tui.json")
	prefsPath = func() string { return prefsFile }
	defer func() { prefsPath = prev }()

	m := newSessionModel(t)
	if cmd := m.stashCmd(); cmd == nil || !strings.Contains(m.toast, "nothing stashed") {
		t.Fatalf("empty stash should explain, got %q", m.toast)
	}
	m.prompt.SetValue("half-written idea")
	m = chord(t, m, 'z')
	if m.prompt.Value() != "" || len(LoadPrefs().Stash) != 1 {
		t.Fatalf("leader+z should park the draft: prompt=%q stash=%v", m.prompt.Value(), LoadPrefs().Stash)
	}
	m = chord(t, m, 'z') // empty prompt -> open the stash
	if !m.pickMode || m.pickKind != "stash" {
		t.Fatal("leader+z on an empty prompt should open the stash picker")
	}
	out, _ := m.Update(key(tea.KeyEnter))
	m = out.(Model)
	if m.prompt.Value() != "half-written idea" || len(LoadPrefs().Stash) != 0 {
		t.Fatalf("picking should restore and remove the draft: %q %v", m.prompt.Value(), LoadPrefs().Stash)
	}
	// The stash is capped.
	for i := 0; i < maxStash+5; i++ {
		m.prompt.SetValue(fmt.Sprintf("draft %d", i))
		m.stashCmd()
	}
	if n := len(LoadPrefs().Stash); n != maxStash {
		t.Fatalf("stash should cap at %d, got %d", maxStash, n)
	}
}

func TestRestoreRoundTripsAModifiedFile(t *testing.T) {
	dir := t.TempDir()
	st, _ := store.Open(dir)
	id, _ := st.NewRun("edit")
	file := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(file, []byte("v0"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := heal.Snapshot(dir, st.CheckpointDir(id, 1)); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(file, []byte("v1 broken"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "new.txt"), []byte("created later"), 0o644)

	var resumed string
	m := NewRunWithInfo(func() {}, "ollama", "qwen", "")
	m.EnableSessionPrompt(&commands.State{Workspace: dir}, nil, nil, func(string, []string, bool) {}, func(i string) error { resumed = i; return nil })

	msg, err := m.restoreCheckpoint(id, 0, false)
	if err != nil || !strings.Contains(msg, "Confirm with: /restore "+id) {
		t.Fatalf("must ask for confirmation first: %q %v", msg, err)
	}
	if b, _ := os.ReadFile(file); string(b) != "v1 broken" {
		t.Fatal("the unconfirmed call must not touch the workspace")
	}
	msg, err = m.restoreCheckpoint(id, 1, true)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(file); string(b) != "v0" {
		t.Fatalf("file not restored: %q", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "new.txt")); err == nil {
		t.Fatal("file created after the checkpoint must be removed")
	}
	if resumed != id || !strings.Contains(msg, "transcript is now context") {
		t.Fatalf("restored run's transcript must become context: resumed=%q msg=%q", resumed, msg)
	}
	if _, err := m.restoreCheckpoint("../evil", 1, true); err == nil {
		t.Fatal("run id must be validated")
	}
	// through the slash command
	res, _ := commands.Execute(context.Background(), &commands.State{}, commands.Callbacks{Restore: m.restoreCheckpoint}, "/restore "+id)
	if !strings.Contains(res.Output, "Confirm with") {
		t.Fatal(res.Output)
	}
}

func TestUsageChipAndCostMatchStatsFold(t *testing.T) {
	m := NewRunWithInfo(func() {}, "ollama", "qwen", "")
	m.EnableSessionPrompt(&commands.State{Provider: "ollama", Model: "qwen"}, nil, nil, func(string, []string, bool) {}, nil)
	var want usage.Totals
	for _, p := range []map[string]any{
		{"turn": 1, "tokens_in": 2000, "tokens_out": 100, "cached_in": 0, "tau": 2400.0, "cost_usd": 0.004},
		{"turn": 2, "tokens_in": 2500, "tokens_out": 50, "cached_in": 2000, "tau": 1100.0, "cost_usd": 0.002},
	} {
		want.AddLLM(p)
		mm, _ := m.Update(FormatEvent("llm", p))
		m = mm.(Model)
	}
	if m.usage != want {
		t.Fatalf("session ledger %+v must equal the shared fold %+v (the one gif stats uses)", m.usage, want)
	}
	m.width, m.height = 140, 40
	header := ansi.Strip(m.sessionRailView(140))
	if !strings.Contains(header, "τ 3.5k") || !strings.Contains(header, "cache 44%") || !strings.Contains(header, "$0.0060") {
		t.Fatalf("header chip missing: %q", header)
	}
	res, _ := commands.Execute(context.Background(), &commands.State{}, commands.Callbacks{Cost: func() string { return m.usage.Report() }}, "/cost")
	if !strings.Contains(res.Output, "2 turns") || !strings.Contains(res.Output, "cached 2000") || !strings.Contains(res.Output, "weighted τ      3500") {
		t.Fatalf("/cost must print real totals:\n%s", res.Output)
	}
}

func TestApprovalDialogAlwaysAllowPersistsARule(t *testing.T) {
	m := NewRunWithInfo(func() {}, "ollama", "qwen", "")
	m.EnableSessionPrompt(&commands.State{}, nil, nil, func(string, []string, bool) {}, nil)
	var saved string
	reply := make(chan bool, 1)
	mm, _ := m.Update(ApprovalMsg{Tool: "run_command", Reason: "network", Args: `{"command":"git push"}`, Reply: reply,
		Rule: "run_command(git push*)", Always: func(r string) error { saved = r; return nil }})
	m = mm.(Model)
	m.width, m.height = 120, 40
	if v := ansi.Strip(m.overlayApproval(strings.Repeat(strings.Repeat(" ", 120)+"\n", 20), 120)); !strings.Contains(v, "a always allow") {
		t.Fatalf("dialog must offer the always-allow key:\n%s", v)
	}
	mm, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	m = mm.(Model)
	if !<-reply || saved != "run_command(git push*)" || m.approval != nil {
		t.Fatalf("a = approve this call AND persist the rule (saved=%q)", saved)
	}
	// without a rule the key does nothing
	reply2 := make(chan bool, 1)
	mm, _ = m.Update(ApprovalMsg{Tool: "run_command", Reply: reply2})
	m = mm.(Model)
	mm, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	m = mm.(Model)
	select {
	case <-reply2:
		t.Fatal("'a' must not answer when no rule can be derived")
	default:
	}
}

func TestLeaderCyclesAgentMode(t *testing.T) {
	m := NewRunWithInfo(func() {}, "ollama", "qwen", "")
	m.EnableSessionPrompt(&commands.State{Workspace: t.TempDir()}, nil, nil, func(string, []string, bool) {}, nil)
	out, _ := m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m = out.(Model)
	cycle := func(want string) {
		t.Helper()
		out, _ = m.Update(key(tea.KeyCtrlX))
		m = out.(Model)
		out, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'i'}})
		m = out.(Model)
		if m.cmdState.Mode != want {
			t.Fatalf("leader+i: mode=%q want %q", m.cmdState.Mode, want)
		}
	}
	cycle("plan")
	cycle("readonly")
	cycle("build")
}
