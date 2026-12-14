package tui

import (
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

type copiedMsg struct{ err error }

func (m *Model) showToast(text string, isErr bool) tea.Cmd {
	m.toast, m.toastErr = text, isErr
	return tea.Tick(toastTTL, func(time.Time) tea.Msg { return toastExpireMsg{text} })
}

// extraKey handles search start, match navigation and copy.
func (m Model) extraKey(k string) (Model, tea.Cmd, bool) {
	switch k {
	case "/", "ctrl+f":
		if m.tabs.Index == tabSession {
			m.tabs.Index = tabTranscript
		}
		m.searching, m.query, m.matches, m.matchIdx = true, "", nil, 0
		m.focus = focusContent
		return m, nil, true
	case "n", "N":
		if len(m.matches) == 0 {
			return m, nil, false
		}
		if k == "n" {
			m.matchIdx = (m.matchIdx + 1) % len(m.matches)
		} else {
			m.matchIdx = (m.matchIdx - 1 + len(m.matches)) % len(m.matches)
		}
		m.activeBox().Reveal(m.matches[m.matchIdx])
		return m, nil, true
	case "{", "}":
		if m.tabs.Index == tabSession {
			return m, nil, false
		}
		d := 1
		if k == "{" {
			d = -1
		}
		if _, ok := m.activeBox().SelectFold(d); ok {
			return m, nil, true
		}
		return m, nil, false
	case "z", "enter", " ":
		// Toggle the block under the fold cursor. With no block selected
		// this declines: Enter keeps its quit-when-done meaning and Space
		// still pages down (handled later by the ScrollBox keymap).
		if m.tabs.Index != tabSession && m.activeBox().ToggleSelectedFold() {
			return m, nil, true
		}
		return m, nil, false
	case "e", "w":
		if m.tabs.Index != tabSession {
			if n := m.activeBox().SetAllFolds(k == "w"); n > 0 {
				verb := "expanded"
				if k == "w" {
					verb = "collapsed"
				}
				return m, m.showToast(fmt.Sprintf("%s %d block(s)", verb, n), false), true
			}
		}
		return m, nil, false
	case "esc":
		if len(m.matches) > 0 { // first esc clears search results
			m.matches, m.query = nil, ""
			return m, nil, true
		}
	case "y":
		if m.running {
			return m, m.showToast("copy is available when the run finishes", true), true
		}
		if m.final == "" {
			return m, m.showToast("no final answer to copy", true), true
		}
		text := m.final
		return m, func() tea.Msg { return copiedMsg{CopyToClipboard(text)} }, true
	}
	return m, nil, false
}

// searchKey edits the query; results update live as you type.
func (m Model) searchKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.searching, m.query, m.matches = false, "", nil
		return m, nil
	case "enter":
		m.searching = false
		if len(m.matches) == 0 && m.query != "" {
			return m, m.showToast(fmt.Sprintf("no matches for “%s”", m.query), true)
		}
		return m, nil
	case "backspace":
		if r := []rune(m.query); len(r) > 0 {
			m.query = string(r[:len(r)-1])
		}
	default:
		if msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace {
			m.query += string(msg.Runes)
		} else {
			return m, nil
		}
	}
	box := m.activeBox()
	m.matches = box.Find(m.query)
	m.matchIdx = 0
	// prefer the first match at/after the current view
	for i, r := range m.matches {
		if r >= box.Offset() {
			m.matchIdx = i
			break
		}
	}
	if len(m.matches) > 0 {
		box.Reveal(m.matches[m.matchIdx])
	}
	return m, nil
}

// onMouse: wheel scrolls the active pane; clicking a tab selects it.
func (m Model) onMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		if m.tabs.Index != tabSession {
			m.activeBox().ScrollBy(-3)
		}
	case tea.MouseButtonWheelDown:
		if m.tabs.Index != tabSession {
			m.activeBox().ScrollBy(3)
		}
	case tea.MouseButtonLeft:
		if msg.Action != tea.MouseActionPress {
			break
		}
		w, _ := m.dims()
		mainW := w - m.sidebarWidth()
		if (msg.Y == 1 || msg.Y == 2) && msg.X < mainW {
			if i := m.tabs.IndexAt(msg.X, mainW); i >= 0 {
				m.tabs.Index = i
				m.focus = focusContent
				return m, nil
			}
		}
		// Click a foldable block (run_code trace, task progress) to toggle it.
		if row, ok := m.foldRowAt(msg.X, msg.Y, mainW); ok {
			m.activeBox().ToggleFoldAt(row)
		}
	}
	return m, nil
}
