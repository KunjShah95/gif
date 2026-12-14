package learn

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	MaxMemoryEntry = 300
	MaxMemoryTotal = 3000
)

// MemoryFile returns the path for a scope: "project" (<ws>/.gif/memory.md),
// "user" (<GIF_HOME or ~/.gif>/user.md — shared across projects), or
// "agent:<name>" (<ws>/.gif/memory/<name>.md — a named subagent's isolated
// memory, issue #47).
func MemoryFile(ws, scope string) string {
	if agent, ok := strings.CutPrefix(scope, "agent:"); ok {
		return MemoryFileFor(ws, agent)
	}
	if scope == "user" {
		home := os.Getenv("GIF_HOME")
		if home == "" {
			h, _ := os.UserHomeDir()
			home = filepath.Join(h, ".gif")
		}
		return filepath.Join(home, "user.md")
	}
	return filepath.Join(ws, ".gif", "memory.md")
}

// MemoryFileFor returns a named subagent's isolated memory file.
func MemoryFileFor(ws, agent string) string {
	return filepath.Join(ws, ".gif", "memory", sanitizeAgentName(agent)+".md")
}

func sanitizeAgentName(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "agent"
	}
	return out
}

// ReadMemory returns the entries (one per line) of a scope.
func ReadMemory(ws, scope string) []string {
	data, err := os.ReadFile(MemoryFile(ws, scope))
	if err != nil {
		return nil
	}
	var out []string
	for _, ln := range strings.Split(string(data), "\n") {
		if t := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(ln), "- ")); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func writeMemory(ws, scope string, entries []string) error {
	total := 0
	for _, e := range entries {
		total += len(e) + 3
	}
	if total > MaxMemoryTotal {
		return fmt.Errorf("memory full (%d/%d chars): remove or replace an entry first", total, MaxMemoryTotal)
	}
	p := MemoryFile(ws, scope)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	var b strings.Builder
	for _, e := range entries {
		b.WriteString("- " + e + "\n")
	}
	return os.WriteFile(p, []byte(b.String()), 0o644)
}

func cleanEntry(t string) (string, error) {
	t = strings.Join(strings.Fields(t), " ")
	if t == "" || len(t) > MaxMemoryEntry {
		return "", fmt.Errorf("memory entry must be 1-%d chars", MaxMemoryEntry)
	}
	return t, ValidateText(t)
}

// MemoryAdd appends a fact (deduplicated).
func MemoryAdd(ws, scope, text string) error {
	t, err := cleanEntry(text)
	if err != nil {
		return err
	}
	cur := ReadMemory(ws, scope)
	for _, e := range cur {
		if strings.EqualFold(e, t) {
			return nil
		}
	}
	return writeMemory(ws, scope, append(cur, t))
}

func matchOne(entries []string, match string) (int, error) {
	idx := -1
	for i, e := range entries {
		if strings.Contains(strings.ToLower(e), strings.ToLower(match)) {
			if idx >= 0 {
				return -1, fmt.Errorf("%q matches more than one entry: be more specific", match)
			}
			idx = i
		}
	}
	if idx < 0 {
		return -1, fmt.Errorf("no memory entry contains %q", match)
	}
	return idx, nil
}

// MemoryReplace rewrites the single entry containing match.
func MemoryReplace(ws, scope, match, text string) error {
	t, err := cleanEntry(text)
	if err != nil {
		return err
	}
	cur := ReadMemory(ws, scope)
	i, err := matchOne(cur, match)
	if err != nil {
		return err
	}
	cur[i] = t
	return writeMemory(ws, scope, cur)
}

// MemoryRemove deletes the single entry containing match.
func MemoryRemove(ws, scope, match string) error {
	cur := ReadMemory(ws, scope)
	i, err := matchOne(cur, match)
	if err != nil {
		return err
	}
	return writeMemory(ws, scope, append(cur[:i], cur[i+1:]...))
}

// PlaybookPath is the agent-wide guidance the improvement loop evolves.
func PlaybookPath(ws string) string { return filepath.Join(ws, ".gif", "playbook.md") }

const MaxPlaybook = 4000

// ReadPlaybook returns the current playbook text ("" when none).
func ReadPlaybook(ws string) string {
	data, _ := os.ReadFile(PlaybookPath(ws))
	return strings.TrimSpace(string(data))
}

// WritePlaybook replaces the playbook after validation.
func WritePlaybook(ws, text string) error {
	text = strings.TrimSpace(text)
	if len(text) > MaxPlaybook {
		return fmt.Errorf("playbook too long (%d > %d)", len(text), MaxPlaybook)
	}
	if err := ValidateText(text); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(PlaybookPath(ws)), 0o755); err != nil {
		return err
	}
	return os.WriteFile(PlaybookPath(ws), []byte(text+"\n"), 0o644)
}
