package tui

import (
	"context"
	"fmt"
	"github.com/KunjShah95/gif/internal/learn"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/KunjShah95/gif/internal/commands"
	"github.com/KunjShah95/gif/internal/config"
)

// This file holds the GIF-style session screen extras: leader-chord
// dialogs (status, MCP, timeline, sessions), transcript export, the full
// screen diff viewer, session tabs and the home screen. Everything here is an
// independent Go implementation of the behaviour, not a port of any code.

// --- Read-only text dialog (status / MCP) ---

type textDialog struct {
	title string
	lines []string
	off   int
}

func (m *Model) openStatusDialog() {
	var lines []string
	kv := func(k, v string) {
		lines = append(lines, fg(theme.Muted).Render(padRight(k, 11))+fg(theme.Text).Render(v))
	}
	st := m.cmdState
	if st != nil {
		kv("provider", orDash(st.Provider))
		kv("model", orDash(st.Model))
		kv("workspace", orDash(st.Workspace))
		kv("plan mode", fmt.Sprint(st.Plan))
		kv("agent mode", orDash(st.Mode))
		kv("mcp", fmt.Sprint(st.MCP))
		kv("lessons", fmt.Sprint(st.Lessons))
		kv("staged", fmt.Sprintf("%d file(s), %d image(s)", len(m.stagedFiles), len(m.attachments)))
	}
	kv("theme", activeTheme)
	kv("run", fmt.Sprintf("%s · turn %d · %s tok · %s", m.status, m.turns, fmtTokens(m.tokensIn+m.tokensOut), fmtDur(m.elapsed())))
	if c := ctxChip(m.lastCtxIn, contextLimit()); c != "" {
		kv("context", c)
	}
	if u := m.usage.Chip(); u != "" {
		kv("usage", u)
	}
	kv("queued", fmt.Sprint(len(m.pendingQ)))
	m.dlg = &textDialog{title: "Status", lines: lines}
}

func (m *Model) openMCPDialog() {
	var lines []string
	if m.cmdState != nil {
		state := "off (tools run in-process)"
		if m.cmdState.MCP {
			state = "on (tools run through an MCP subprocess)"
		}
		lines = append(lines, fg(theme.Muted).Render("mcp       ")+fg(theme.Text).Render(state), "")
	}
	if m.cmdState != nil && m.cmdState.Workspace != "" {
		if cfg, err := config.Load(m.cmdState.Workspace); err == nil && len(cfg.MCPServers) > 0 {
			lines = append(lines, fg(theme.Accent).Render("configured servers (gif.yaml)"))
			for _, sv := range cfg.MCPServers {
				spec := sv.URL
				if spec == "" {
					spec = strings.TrimSpace(sv.Command + " " + strings.Join(sv.Args, " "))
				}
				lines = append(lines, fg(theme.Text).Render("  "+padRight(sv.Name, 14))+fg(theme.Muted).Render(truncate(spec, 56)))
			}
			lines = append(lines, "")
		} else if err == nil {
			lines = append(lines, fg(theme.Muted).Render("no external servers · add one: gif mcp add NAME CMD|URL"), "")
		}
	}
	res, _ := commands.Execute(context.Background(), &commands.State{}, commands.Callbacks{}, "/tools")
	for _, ln := range strings.Split(strings.TrimSpace(res.Output), "\n") {
		lines = append(lines, fg(theme.Text).Render(ln))
	}
	m.dlg = &textDialog{title: "MCP & tools", lines: lines}
}

func (m Model) dialogKey(k string) (tea.Model, tea.Cmd) {
	d := *m.dlg
	switch k {
	case "esc", "q", "enter", "ctrl+c":
		m.dlg = nil
		return m, nil
	case "up", "k":
		d.off = max(0, d.off-1)
	case "down", "j":
		d.off = min(max(0, len(d.lines)-1), d.off+1)
	}
	m.dlg = &d
	return m, nil
}

func (m Model) overlayDialog(view string, w, h int) string {
	d := m.dlg
	bw := min(86, w-4)
	rows := min(max(3, len(d.lines)), max(3, h-8))
	bh := rows + 2
	end := min(len(d.lines), d.off+rows)
	body := strings.Join(d.lines[d.off:end], "\n")
	box := Box(body, bw, bh, BoxOpts{
		Title: d.title, BottomTitle: "↑↓ scroll · esc close", BottomAlign: lipgloss.Center,
		BorderStyle: "rounded", Focused: true, PadX: 1,
	})
	return Overlay(view, box, (w-bw)/2, max(1, (h-bh)/4))
}

// --- Picker-backed dialogs: sessions, timeline ---

// openSessionsDialog lists recent runs (GIF dialog-session-list /
// ctrl+o open menu). Selecting one reopens it in its own session tab.
func (m *Model) openSessionsDialog() tea.Cmd {
	var opts []Option
	for _, s := range m.spotSessionsN(30) {
		opts = append(opts, Option{Name: s.label, Desc: s.desc, Value: s.value})
	}
	if len(opts) == 0 {
		return m.showToast("no past sessions in this workspace yet", true)
	}
	m.enterRunPicker("Sessions", opts, "session")
	return nil
}

// openTimeline lists the milestones of the live transcript (task starts,
// tool calls, checks) and jumps the transcript to the chosen one.
func (m *Model) openTimeline() tea.Cmd {
	rows := strings.Split(m.transcript.PlainText(), "\n")
	var opts []Option
	for i, r := range rows {
		t := strings.TrimSpace(r)
		if t == "" {
			continue
		}
		if strings.HasPrefix(t, "⚙") || strings.HasPrefix(t, "▸") || strings.HasPrefix(t, "✓") ||
			strings.HasPrefix(t, "✗") || strings.HasPrefix(t, "◐") || strings.HasPrefix(t, "›") {
			opts = append(opts, Option{Name: fmt.Sprintf("%3d  %s", i+1, truncate(t, 64)), Value: fmt.Sprint(i)})
		}
	}
	if len(opts) == 0 {
		return m.showToast("timeline is empty: nothing has happened yet", true)
	}
	m.enterRunPicker("Timeline", opts, "timeline")
	return nil
}

// permValue encodes a rule's source+kind+text into one picker value
// (issue #72): a session rule shadowing a persisted rule of the same text
// must stay distinguishable, so options never carry the bare rule string.
func permValue(source, kind, rule string) string {
	return source + "\x1f" + kind + "\x1f" + rule
}

func parsePermValue(v string) (source, kind, rule string, ok bool) {
	parts := strings.SplitN(v, "\x1f", 3)
	if len(parts) != 3 {
		return "", "", "", false
	}
	return parts[0], parts[1], parts[2], true
}

// openPermissionsDialog lists every tool rule (persisted + session-scoped)
// and always offers "+ add rule" first (issue #72). Picking a rule opens
// its actions (remove / switch kind); picking add opens the kind picker,
// then composes the rule text in the prompt (argument-aware suggestion
// prefilled from the last approval).
func (m *Model) openPermissionsDialog() tea.Cmd {
	if PermissionsSnapshot == nil {
		return m.showToast("no permission store in this build", true)
	}
	allow, ask, deny, sess := PermissionsSnapshot()
	opts := []Option{{Name: "+ add rule", Desc: "compose a new rule", Value: "__add__"}}
	add := func(source, kind string, rules []string) {
		for _, r := range rules {
			opts = append(opts, Option{Name: kind + " " + r, Desc: source, Value: permValue(source, kind, r)})
		}
	}
	add("persisted", "deny", deny)
	add("persisted", "ask", ask)
	add("persisted", "allow", allow)
	add("session", "allow", sess)
	m.enterRunPicker("Tool rules (enter: actions, + add rule first)", opts, "perms")
	return nil
}

// permActions opens the action picker for one encoded rule (issue #72).
func (m *Model) permActions(encoded string) (tea.Cmd, bool) {
	source, kind, rule, ok := parsePermValue(encoded)
	if !ok {
		return nil, false
	}
	opts := []Option{{Name: "remove rule", Desc: source + " " + kind, Value: "remove\x1f" + encoded}}
	if source == "persisted" {
		for _, other := range []string{"allow", "ask", "deny"} {
			if other != kind {
				opts = append(opts, Option{Name: "switch to " + other, Desc: "move this rule", Value: "setkind\x1f" + other + "\x1f" + encoded})
			}
		}
	}
	m.enterRunPicker("Rule: "+rule, opts, "perms-action")
	return nil, true
}

// pickedExtra handles picker kinds owned by this file. ok=false means the
// kind is not ours (provider/model/theme are handled by the caller).
func (m *Model) pickedExtra(kind, value string) (tea.Cmd, bool) {
	switch kind {
	case "connect":
		return m.openConnect(value), true
	case "session":
		m.reopenSession(value)
		return nil, true
	case "stash":
		var idx int
		fmt.Sscan(value, &idx)
		prefs := LoadPrefs()
		if idx < 0 || idx >= len(prefs.Stash) {
			return nil, true
		}
		draft := prefs.Stash[idx]
		prefs.Stash = append(prefs.Stash[:idx], prefs.Stash[idx+1:]...)
		savePrefs(prefs)
		m.prompt.SetValue(draft)
		m.syncPromptHeight()
		m.focus = focusPrompt
		return m.prompt.Focus(), true
	case "perms":
		if value == "__add__" {
			m.enterRunPicker("New rule kind", []Option{
				{Name: "allow", Desc: "auto-approve matching calls", Value: "allow"},
				{Name: "ask", Desc: "always ask first", Value: "ask"},
				{Name: "deny", Desc: "never allow matching calls", Value: "deny"},
			}, "perms-add-kind")
			return nil, true
		}
		if _, handled := m.permActions(value); handled {
			return nil, true
		}
		// Legacy bare-rule values (older tests/callers): remove everywhere.
		if PermissionsHandler != nil {
			if _, err := PermissionsHandler("remove " + value); err != nil {
				return m.showToast(truncate(err.Error(), 120), true), true
			}
		}
		return m.openPermissionsDialog(), true
	case "perms-add-kind":
		// Compose in the prompt with the argument-aware suggestion prefilled.
		m.permsAddKind = value
		m.pickMode = false
		suggestion := m.lastSuggestedRule
		if suggestion == "" {
			suggestion = "run_command(go test*)"
		}
		m.prompt.SetValue(suggestion)
		m.syncPromptHeight()
		m.focus = focusPrompt
		return m.prompt.Focus(), true
	case "perms-action":
		action, rest, found := strings.Cut(value, "\x1f")
		if !found {
			return m.showToast("bad rule action", true), true
		}
		encoded := rest
		toKind := ""
		if action == "setkind" {
			// setkind values carry the target kind before the perm value.
			toKind, encoded, found = strings.Cut(rest, "\x1f")
			if !found {
				return m.showToast("bad rule action", true), true
			}
		}
		source, kind, rule, ok := parsePermValue(encoded)
		if !ok {
			return m.showToast("bad rule reference", true), true
		}
		if PermissionsHandler != nil {
			var cmd string
			if action == "remove" {
				cmd = "remove-from " + source + " " + kind + " " + rule
			} else {
				cmd = "setkind " + source + " " + kind + " " + toKind + " " + rule
			}
			if _, err := PermissionsHandler(cmd); err != nil {
				return m.showToast(truncate(err.Error(), 120), true), true
			}
		}
		return m.openPermissionsDialog(), true
	case "timeline":
		var row int
		fmt.Sscan(value, &row)
		m.tabs.Index = tabTranscript
		m.sessTab = 0
		m.transcript.Reveal(row)
		return nil, true
	}
	return nil, false
}

// --- Prompt stash ---

// stashCmd parks the current prompt draft; with an empty prompt it opens the
// stash so a parked draft can be brought back (OpenCode dialog-stash).
func (m *Model) stashCmd() tea.Cmd {
	draft := strings.TrimSpace(m.prompt.Value())
	prefs := LoadPrefs()
	if draft != "" {
		prefs.Stash = append(prefs.Stash, draft)
		if len(prefs.Stash) > maxStash {
			prefs.Stash = prefs.Stash[len(prefs.Stash)-maxStash:]
		}
		savePrefs(prefs)
		m.prompt.SetValue("")
		m.syncPromptHeight()
		return m.showToast(fmt.Sprintf("stashed (%d parked) — ctrl+x z on an empty prompt restores", len(prefs.Stash)), false)
	}
	if len(prefs.Stash) == 0 {
		return m.showToast("nothing stashed: type a draft, then ctrl+x z", true)
	}
	var opts []Option
	for i := len(prefs.Stash) - 1; i >= 0; i-- { // newest first
		opts = append(opts, Option{Name: truncate(strings.ReplaceAll(prefs.Stash[i], "\n", " ⏎ "), 70), Value: fmt.Sprint(i)})
	}
	m.enterRunPicker("Stash", opts, "stash")
	return nil
}

// --- Export ---

// exportTranscript writes the live transcript as Markdown under
// <workspace>/.gif/exports and returns the path.
func (m *Model) exportTranscript() (string, error) {
	ws := m.workspace
	if m.cmdState != nil && m.cmdState.Workspace != "" {
		ws = m.cmdState.Workspace
	}
	if ws == "" {
		return "", fmt.Errorf("no workspace configured")
	}
	dir := filepath.Join(ws, ".gif", "exports")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "session-"+time.Now().Format("20060102-150405")+".md")
	body := "# GIF session export\n\n```text\n" + ansi.Strip(m.transcript.PlainText()) + "\n```\n"
	if m.final != "" {
		body += "\n## Final answer\n\n" + m.final + "\n"
	}
	return path, os.WriteFile(path, []byte(body), 0o644)
}

// --- Full-screen diff viewer ---

type diffViewer struct {
	box   ScrollBox
	files []int // rows that start a file header
	cur   int
}

func (m *Model) openDiffViewer(w, h int) tea.Cmd {
	if m.changes.Len() == 0 {
		return m.showToast("no file changes yet", true)
	}
	box := m.changes // copy: shares immutable items, own scroll state
	box.SetSize(w-4, h-4)
	box.ScrollTo(0)
	dv := &diffViewer{box: box}
	// File headers are the accent-coloured "path" rows RenderDiff emits; use
	// the unified-diff markers in the plain text to index them.
	for i, r := range strings.Split(box.PlainText(), "\n") {
		t := strings.TrimSpace(r)
		if strings.HasPrefix(t, "+++") || strings.HasPrefix(t, "diff ") || strings.HasPrefix(t, "▌") {
			dv.files = append(dv.files, i)
		}
	}
	m.diffV = dv
	return nil
}

func (m Model) diffKey(k string) (tea.Model, tea.Cmd) {
	dv := *m.diffV
	switch k {
	case "esc", "q", "ctrl+c":
		m.diffV = nil
		return m, nil
	case "j", "down":
		dv.box.ScrollBy(1)
	case "k", "up":
		dv.box.ScrollBy(-1)
	case "ctrl+d":
		dv.box.ScrollBy(dv.box.height / 2)
	case "ctrl+u":
		dv.box.ScrollBy(-dv.box.height / 2)
	case "pgdown", "ctrl+f":
		dv.box.ScrollBy(dv.box.height)
	case "pgup", "ctrl+b":
		dv.box.ScrollBy(-dv.box.height)
	case "g", "home":
		dv.box.ScrollTo(0)
	case "G", "end":
		dv.box.ScrollTo(1 << 30)
	case "n", "p":
		if len(dv.files) > 0 {
			if k == "n" {
				dv.cur = (dv.cur + 1) % len(dv.files)
			} else {
				dv.cur = (dv.cur - 1 + len(dv.files)) % len(dv.files)
			}
			dv.box.ScrollTo(dv.files[dv.cur])
		}
	}
	m.diffV = &dv
	return m, nil
}

func (m Model) overlayDiffViewer(view string, w, h int) string {
	dv := m.diffV
	bw, bh := w-2, h-2
	hint := "j/k scroll · ctrl+d/u half page · g/G ends · n/p next/prev file · esc close"
	if len(dv.files) > 0 {
		hint = fmt.Sprintf("file %d/%d · ", dv.cur+1, len(dv.files)) + hint
	}
	box := Box(dv.box.View(), bw, bh, BoxOpts{
		Title: "Diff viewer", BottomTitle: hint, BottomAlign: lipgloss.Center,
		BorderStyle: "rounded", Focused: true,
	})
	return Overlay(view, box, 1, 1)
}

// --- Session tabs ---

type sessTab struct {
	id  string
	box ScrollBox
}

// openSessionTab shows a past run in its own read-only tab next to the live
// session (GIF session-tabs). The live transcript is never touched.
func (m *Model) openSessionTab(id string, lines []string) {
	for i, t := range m.sessTabs {
		if t.id == id {
			m.sessTab = i + 1
			m.tabs.Index = tabTranscript
			return
		}
	}
	box := NewScrollBox(false)
	w, h := m.dims()
	box.SetSize(max(10, w-m.sidebarWidth()-2), max(3, h-12))
	for _, ln := range lines {
		box.Append(ln)
	}
	box.ScrollTo(0)
	m.sessTabs = append(m.sessTabs, sessTab{id: id, box: box})
	m.sessTab = len(m.sessTabs)
	m.tabs.Index = tabTranscript
	m.layout()
}

// cycleSessionTab moves through every tab: live sessions first, then the
// read-only past-session tabs.
func (m *Model) cycleSessionTab(delta int) {
	m.ensureLive()
	n := len(m.live) + len(m.sessTabs)
	if n <= 1 {
		return
	}
	pos := m.cur
	if m.sessTab > 0 {
		pos = len(m.live) + m.sessTab - 1
	}
	pos = (pos + delta + n) % n
	m.tabs.Index = tabTranscript
	if pos < len(m.live) {
		m.switchLive(pos)
		return
	}
	m.sessTab = pos - len(m.live) + 1
}

func (m *Model) closeSessionTab() {
	if m.sessTab == 0 {
		return
	}
	i := m.sessTab - 1
	m.sessTabs = append(m.sessTabs[:i], m.sessTabs[i+1:]...)
	if m.sessTab > len(m.sessTabs) {
		m.sessTab = len(m.sessTabs)
	}
	m.layout()
}

func (m Model) sessionTabsView(w int) string {
	style := func(active bool, s string) string {
		if active {
			return lipgloss.NewStyle().Background(theme.SelBg).Foreground(theme.SelFg).Bold(true).Render(" " + s + " ")
		}
		return fg(theme.Muted).Render(" " + s + " ")
	}
	parts := m.liveTabsView()
	for i, t := range m.sessTabs {
		parts = append(parts, style(m.sessTab == i+1, "▤ "+truncate(t.id, 22)))
	}
	line := strings.Join(parts, fg(theme.Faint).Render("│"))
	hint := fg(theme.Faint).Render("alt+↓/↑ switch · ctrl+x n new · ctrl+x w close ")
	return barFill(w, line, hint, lipgloss.NewStyle())
}

// --- Home screen ---

var homePlaceholders = []string{
	"Fix a TODO in the codebase",
	"What is the tech stack of this project?",
	"Fix broken tests",
	"Explain how the agent loop works",
	"Add tests for the untested branch",
}

type placeholderTickMsg struct{}

func placeholderTick() tea.Cmd {
	return tea.Tick(4*time.Second, func(time.Time) tea.Msg { return placeholderTickMsg{} })
}

// isHome reports whether the session screen should show the centred logo
// instead of an empty transcript: a docked-prompt session with nothing run.
func (m Model) isHome() bool {
	return m.submitFn != nil && m.sessionNo == 0 && !m.running &&
		m.transcript.Len() == 0 && m.sessTab == 0 && m.tabs.Index == tabTranscript
}

func (m Model) homeView(w, h int) string {
	logo := ASCIIFont("GIF", theme.Accent, theme.Accent2)
	sub := fg(theme.Muted).Render("Go Intelligent Fixer")
	tip := fg(theme.Faint).Render("ctrl+p commands · ctrl+x leader · ? help")
	hint := fg(theme.Faint).Render("try: ") + fg(theme.Muted).Render(homePlaceholders[m.placeholderIdx%len(homePlaceholders)])
	block := lipgloss.JoinVertical(lipgloss.Center, logo, "", sub, "", hint, tip)
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, block)
}

// openLearningDialog shows what the agent has learned: skills with their
// track record, then persistent memory (/skills, /memory).
func (m *Model) openLearningDialog(title string, memory bool) {
	ws := ""
	if m.cmdState != nil {
		ws = m.cmdState.Workspace
	}
	var lines []string
	if ws == "" {
		lines = []string{fg(theme.Muted).Render("no workspace configured")}
		m.dlg = &textDialog{title: title, lines: lines}
		return
	}
	if !memory {
		sk := learn.ListSkills(ws)
		if len(sk) == 0 {
			lines = append(lines, fg(theme.Muted).Render("no skills yet — the agent saves them after non-trivial tasks"))
		}
		for _, s := range sk {
			head := fmt.Sprintf("%s  v%d  ✓%d ✗%d", s.Name, s.Version, s.Successes, s.Failures)
			if s.NeedsWork() {
				head += "  ⚠ needs work"
			}
			lines = append(lines, fg(theme.Accent).Render(head), fg(theme.Muted).Render("  "+truncate(s.Description, 90)))
		}
		if p := learn.ReadPlaybook(ws); p != "" {
			lines = append(lines, "", fg(theme.Accent).Render("playbook"))
			for _, ln := range strings.Split(p, "\n") {
				lines = append(lines, fg(theme.Text).Render("  "+truncate(ln, 100)))
			}
		}
	} else {
		for _, sc := range []string{"user", "project"} {
			lines = append(lines, fg(theme.Accent).Render(sc+" memory"))
			e := learn.ReadMemory(ws, sc)
			if len(e) == 0 {
				lines = append(lines, fg(theme.Muted).Render("  (empty)"))
			}
			for _, x := range e {
				lines = append(lines, fg(theme.Text).Render("  • "+truncate(x, 100)))
			}
			lines = append(lines, "")
		}
	}
	m.dlg = &textDialog{title: title, lines: lines}
}

// openPreviewDialog shows a larger thumbnail of attachment n (0-based) with a
// caption; /preview cycles through the attached images.
func (m *Model) openPreviewDialog(n int) tea.Cmd {
	if len(m.attachments) == 0 {
		return m.showToast("no images attached (ctrl+v pastes one)", true)
	}
	n = n % len(m.attachments)
	lines, cap, err := RenderThumb(m.attachments[n], 64, 22)
	if len(lines) == 0 {
		msg := cap
		if err != nil {
			msg += " — " + err.Error()
		}
		lines = []string{fg(theme.Muted).Render(msg)}
	} else {
		lines = append(lines, "", fg(theme.Muted).Render(cap))
	}
	if len(m.attachments) > 1 {
		lines = append(lines, fg(theme.Faint).Render(fmt.Sprintf("image %d of %d · /images lists all · /unimage <n> removes", n+1, len(m.attachments))))
	}
	m.dlg = &textDialog{title: "Image preview", lines: lines}
	return nil
}
