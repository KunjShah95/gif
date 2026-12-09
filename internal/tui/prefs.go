package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/KunjShah95/gif/internal/commands"
)

// Prefs is what the TUI remembers between sessions: the last provider and
// model, and recent tasks (newest last) for ↑/↓ history in the Task box.
type Prefs struct {
	Provider string   `json:"provider,omitempty"`
	Model    string   `json:"model,omitempty"`
	History  []string `json:"history,omitempty"`
	Theme    string   `json:"theme,omitempty"`
	Stash    []string `json:"stash,omitempty"` // parked prompt drafts, newest last
}

const maxStash = 20

const maxHistory = 50

var (
	prefsMu sync.Mutex
	// prefsPath is a variable so tests can redirect it away from the
	// user's real config directory.
	prefsPath = func() string {
		dir, err := os.UserConfigDir()
		if err != nil {
			return ""
		}
		return filepath.Join(dir, "gif", "tui.json")
	}
)

// LoadPrefs reads saved preferences; a missing or corrupt file yields zero
// values (never an error the user has to deal with).
func LoadPrefs() Prefs {
	prefsMu.Lock()
	defer prefsMu.Unlock()
	var p Prefs
	path := prefsPath()
	if path == "" {
		return p
	}
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &p)
	}
	return p
}

func savePrefs(p Prefs) {
	prefsMu.Lock()
	defer prefsMu.Unlock()
	path := prefsPath()
	if path == "" {
		return
	}
	if len(p.History) > maxHistory {
		p.History = p.History[len(p.History)-maxHistory:]
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		Logf(LevelWarn, "prefs: %v", err)
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err == nil {
		_ = os.Rename(tmp, path)
	}
}

// ApplyPrefs fills an empty provider/model from the last session.
// The saved model is only reused together with its provider.
func ApplyPrefs(s *commands.State) {
	p := LoadPrefs()
	if p.Theme != "" {
		SetTheme(p.Theme)
	}
	if s.Provider == "" && p.Provider != "" {
		s.Provider = p.Provider
		if s.Model == "" {
			s.Model = p.Model
		}
	}
}

// rememberSession stores provider/model and appends task to history
// (deduplicated: re-running a task moves it to the end).
func rememberSession(s *commands.State, task string) {
	p := LoadPrefs()
	p.Provider, p.Model = s.Provider, s.Model
	task = strings.TrimSpace(task)
	if task != "" {
		out := p.History[:0]
		for _, h := range p.History {
			if h != task {
				out = append(out, h)
			}
		}
		p.History = append(out, task)
	}
	savePrefs(p)
}
