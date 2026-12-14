package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/KunjShah95/gif/internal/commands"
	"github.com/KunjShah95/gif/internal/llm"
	"github.com/KunjShah95/gif/internal/store"
)

// Spotlight (ctrl+k): unified fuzzy search over slash commands, workspace
// files, provider models, and past sessions — GIF prompt/autocomplete
// + command-palette in one overlay. Selecting a file stages it; selecting
// a session reopens its transcript lines into the current transcript.

type spotItem struct {
	kind  string // command|file|model|session
	label string
	desc  string
	value string
}

type spotModelsMsg struct {
	models []string
	err    error
}

// stageFile adds a regular file to the staging area (sent with the next task).
// Paths may be absolute, cwd-relative, or workspace-relative (the form
// stored in cmdState.Files for @mentions/Spotlight).
func (m *Model) stageFile(p string) bool {
	ok := func(cand string) bool {
		info, err := os.Stat(cand)
		return err == nil && !info.IsDir()
	}
	if !ok(p) {
		resolved := false
		if m.cmdState != nil && m.cmdState.Workspace != "" && !filepath.IsAbs(p) {
			if ok(filepath.Join(m.cmdState.Workspace, p)) {
				resolved = true
			}
		}
		if !resolved {
			return false
		}
	}
	for _, f := range m.stagedFiles {
		if f == p {
			return true
		}
	}
	m.stagedFiles = append(m.stagedFiles, p)
	return true
}

func (m *Model) openSpotlight() tea.Cmd {
	m.spotMode = true
	m.spotQuery = ""
	m.spotIdx = 0
	if m.cmdState == nil || m.cmdState.Provider == "" {
		return nil
	}
	prov := m.cmdState.Provider
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		ms, err := llm.ListModelsFor(ctx, prov)
		return spotModelsMsg{models: ms, err: err}
	}
}

func (m *Model) spotItems() []spotItem {
	q := strings.ToLower(m.spotQuery)
	match := func(s string) bool { return q == "" || strings.Contains(strings.ToLower(s), q) }
	var out []spotItem
	for _, c := range commands.All {
		label := "/" + c.Name
		if match(label + " " + c.Desc + " " + c.Usage) {
			out = append(out, spotItem{"command", label, c.Desc, c.Name})
		}
	}
	if m.cmdState != nil {
		files := append([]string{}, m.cmdState.Files...)
		sort.Slice(files, func(i, j int) bool {
			ui, uj := m.mentionUses[files[i]], m.mentionUses[files[j]]
			if ui != uj {
				return ui > uj
			}
			return files[i] < files[j]
		})
		n := 0
		for _, f := range files {
			if match(f) && n < 6 {
				out = append(out, spotItem{"file", "@" + f, "stage file", f})
				n++
			}
		}
	}
	prov := ""
	if m.cmdState != nil {
		prov = m.cmdState.Provider
	}
	for _, id := range m.spotModels {
		if match(id) {
			out = append(out, spotItem{"model", id, "model · " + orDash(prov), id})
		}
	}
	for _, s := range m.spotSessions() {
		if match(s.label + " " + s.desc) {
			out = append(out, s)
		}
	}
	// Themes only appear once the user types something that matches, so
	// they do not crowd the default list.
	if q != "" {
		for _, name := range themeOrder {
			if match("theme " + name) {
				out = append(out, spotItem{"theme", "theme: " + name, "switch theme", name})
			}
		}
	}
	if len(out) > 12 {
		out = out[:12]
	}
	return out
}

func (m *Model) spotSessions() []spotItem { return m.spotSessionsN(4) }

func (m *Model) spotSessionsN(limit int) []spotItem {
	if m.cmdState == nil || m.cmdState.Workspace == "" {
		return nil
	}
	entries, err := os.ReadDir(filepath.Join(m.cmdState.Workspace, ".gif", "runs"))
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	parents := map[string]string{}
	var out []spotItem
	depthOf := func(id string) int {
		d, seen := 0, map[string]bool{}
		for cur := parents[id]; cur != "" && !seen[cur] && d < 8; cur = parents[cur] {
			seen[cur] = true
			d++
		}
		return d
	}
	for _, id := range names {
		parent := ""
		if data, err := os.ReadFile(filepath.Join(m.cmdState.Workspace, ".gif", "runs", id, "meta.json")); err == nil {
			var meta struct {
				ForkedFrom string `json:"forked_from"`
			}
			_ = json.Unmarshal(data, &meta)
			parent = meta.ForkedFrom
		}
		parents[id] = parent
	}
	for _, id := range names {
		task := ""
		if data, err := os.ReadFile(filepath.Join(m.cmdState.Workspace, ".gif", "runs", id, "meta.json")); err == nil {
			var meta struct {
				Task string `json:"task"`
			}
			_ = json.Unmarshal(data, &meta)
			task = meta.Task
		}
		label := truncate(task, 60)
		if d := depthOf(id); d > 0 {
			label = strings.Repeat("  ", d) + "⤷ " + label
		}
		out = append(out, spotItem{"session", id, label, id})
		if len(out) >= limit {
			break
		}
	}
	return out
}

func (m *Model) spotKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "ctrl+k":
		m.spotMode = false
		return *m, nil
	case "ctrl+c":
		return m.quit()
	case "enter":
		return *m, m.spotActivate()
	case "up":
		if m.spotIdx > 0 {
			m.spotIdx--
		}
		return *m, nil
	case "down":
		if n := len(m.spotItems()); m.spotIdx < n-1 {
			m.spotIdx++
		}
		return *m, nil
	case "backspace":
		r := []rune(m.spotQuery)
		if len(r) > 0 {
			m.spotQuery = string(r[:len(r)-1])
		}
		m.spotIdx = 0
		return *m, nil
	default:
		if msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace {
			m.spotQuery += string(msg.Runes)
			m.spotIdx = 0
		}
		return *m, nil
	}
}

func (m *Model) spotActivate() tea.Cmd {
	items := m.spotItems()
	if len(items) == 0 {
		return nil
	}
	if m.spotIdx < 0 || m.spotIdx >= len(items) {
		m.spotIdx = 0
	}
	it := items[m.spotIdx]
	m.spotMode = false
	switch it.kind {
	case "command":
		if bareCommands[it.value] {
			return m.sessionSlash("/" + it.value)
		}
		m.focus = focusPrompt
		m.prompt.SetValue("/" + it.value + " ")
		m.syncPromptHeight()
		return m.prompt.Focus()
	case "file":
		if m.stageFile(it.value) {
			m.focus = focusPrompt
			return m.showToast("staged: "+it.value, false)
		}
		return m.showToast("cannot stage "+it.value, true)
	case "model":
		if m.cmdState != nil {
			m.cmdState.Model = it.value
		}
		m.model = it.value
		return m.showToast("model: "+it.value, false)
	case "session":
		m.reopenSession(it.value)
		return nil
	case "theme":
		return m.applyTheme(it.value)
	}
	return nil
}

func (m *Model) reopenSession(id string) {
	if m.cmdState == nil || m.cmdState.Workspace == "" {
		m.transcript.Append(fg(theme.Muted).Render("no workspace configured for sessions"))
		return
	}
	st, err := store.Open(m.cmdState.Workspace)
	if err != nil {
		m.transcript.Append(fg(theme.Error).Render("sessions: " + truncate(err.Error(), 160)))
		return
	}
	evs, err := st.ReadEvents(id)
	if err != nil {
		m.transcript.Append(fg(theme.Error).Render("session " + id + ": " + truncate(err.Error(), 160)))
		return
	}
	var lines []string
	lines = append(lines, fg(theme.Accent).Render(fmt.Sprintf("▸ session %s (read-only, %d events)", id, len(evs))))
	shown := 0
	for _, ev := range evs {
		text := FormatEvent(ev.Kind, ev.Payload).Text
		if strings.TrimSpace(ansi.Strip(text)) == "" {
			continue
		}
		lines = append(lines, colorizeDiff(text))
		shown++
		if shown >= 200 {
			lines = append(lines, fg(theme.Faint).Render("…[truncated]"))
			break
		}
	}
	m.openSessionTab(id, lines)
	// Picking a session also makes it live: its transcript becomes the
	// conversation history for the next task typed in the docked prompt.
	if m.resumeFn != nil || m.resumeSess != nil {
		if err := m.resume(id); err != nil {
			m.transcript.Append(fg(theme.Error).Render("resume: " + truncate(err.Error(), 160)))
		} else {
			m.layout()
		}
	}
}

func (m *Model) overlaySpotlight(view string, w, h int) string {
	items := m.spotItems()
	if m.spotIdx >= len(items) {
		m.spotIdx = max(0, len(items)-1)
	}
	rows := min(max(1, len(items)), 8)
	bw := min(76, w-4)
	bh := rows + 4
	start := 0
	if m.spotIdx >= rows {
		start = m.spotIdx - rows + 1
	}
	var lines []string
	lines = append(lines, fg(theme.Accent).Render("› ")+fg(theme.Text).Render(m.spotQuery)+fg(theme.Accent).Render("█"))
	if len(items) == 0 {
		lines = append(lines, fg(theme.Faint).Render("  no matches"))
	}
	for i := start; i < len(items) && i < start+rows; i++ {
		it := items[i]
		marker := "  "
		var line string
		if i == m.spotIdx {
			marker = "> "
			line = fg(theme.Accent).Render(marker+it.label) + fg(theme.Muted).Render("  "+it.desc)
		} else {
			line = fg(theme.Faint).Render(marker) + fg(theme.Text).Render(it.label) + fg(theme.Muted).Render("  "+it.desc)
		}
		lines = append(lines, ansi.Truncate(line, bw-4, "…"))
	}
	// pad to bh-2 body lines
	for len(lines) < bh-2 {
		lines = append(lines, "")
	}
	box := Box(strings.Join(lines, "\n"), bw, bh, BoxOpts{
		Title: "Spotlight", BottomTitle: "↑↓ navigate · enter select · esc close",
		BottomAlign: lipgloss.Center, BorderStyle: "rounded", Focused: true, PadX: 1,
	})
	return Overlay(view, box, (w-bw)/2, max(1, (h-bh)/6))
}
