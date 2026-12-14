// Package project loads the per-project and per-user configuration that
// Claude Code users expect: instruction files (AGENTS.md / CLAUDE.md / GIF.md
// with @imports), lifecycle hooks (PreToolUse / PostToolUse), and custom
// slash commands (.gif/commands/*.md).
package project

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/KunjShah95/gif/internal/pack"
	"github.com/KunjShah95/gif/internal/sandbox"
)

var instructionNames = []string{"AGENTS.md", "CLAUDE.md", "GIF.md"}

const maxInstructionBytes = 24 * 1024

// Instructions gathers instruction files from the user's home (~/.gif and
// ~/.claude) and from the workspace root up to its git root / filesystem
// root, outermost first so the most specific file wins by coming last.
// `@path` lines import other files (depth ≤ 3, inside the same tree).
func Instructions(root, home string) string {
	var files []string
	seen := map[string]bool{}
	add := func(p string) {
		if abs, err := filepath.Abs(p); err == nil && !seen[abs] {
			if st, err := os.Stat(abs); err == nil && !st.IsDir() {
				seen[abs] = true
				files = append(files, abs)
			}
		}
	}
	if home != "" {
		for _, d := range []string{".gif", ".claude"} {
			for _, n := range instructionNames {
				add(filepath.Join(home, d, n))
			}
		}
	}
	var chain []string
	dir, _ := filepath.Abs(root)
	for {
		chain = append([]string{dir}, chain...)
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	for _, d := range chain {
		for _, n := range instructionNames {
			add(filepath.Join(d, n))
		}
	}
	var b strings.Builder
	for _, f := range files {
		body := expand(f, filepath.Dir(f), 0)
		if strings.TrimSpace(body) == "" {
			continue
		}
		fmt.Fprintf(&b, "## Instructions from %s\n%s\n\n", f, strings.TrimSpace(body))
	}
	out := strings.TrimSpace(b.String())
	if len(out) > maxInstructionBytes {
		out = out[:maxInstructionBytes] + "\n…[instruction files truncated]"
	}
	return out
}

var importLine = regexp.MustCompile(`^@(\S+)\s*$`)

func expand(path, base string, depth int) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var out []string
	for _, ln := range strings.Split(string(data), "\n") {
		m := importLine.FindStringSubmatch(strings.TrimRight(ln, "\r"))
		if m == nil || depth >= 3 {
			out = append(out, ln)
			continue
		}
		target := m[1]
		if strings.HasPrefix(target, "~/") {
			if h, err := os.UserHomeDir(); err == nil {
				target = filepath.Join(h, target[2:])
			}
		} else if !filepath.IsAbs(target) {
			target = filepath.Join(base, target)
		}
		if sub := expand(target, filepath.Dir(target), depth+1); sub != "" {
			out = append(out, sub)
		} else {
			out = append(out, ln)
		}
	}
	return strings.Join(out, "\n")
}

// ---- hooks ----

// Hook is one command run around a tool call.
type Hook struct {
	Matcher string `json:"matcher"` // regexp on the tool name; empty = all
	Command string `json:"command"`
	Timeout int    `json:"timeout"` // seconds, default 30
}

// Hooks maps event name → hooks.
type Hooks struct {
	PreToolUse  []Hook `json:"PreToolUse"`
	PostToolUse []Hook `json:"PostToolUse"`
	Stop        []Hook `json:"Stop"`
}

func (h Hooks) Empty() bool {
	return len(h.PreToolUse)+len(h.PostToolUse)+len(h.Stop) == 0
}

// LoadHooks merges user-level hooks (~/.gif/hooks.json, always) with the
// workspace's .gif/hooks.json — the latter only when trustWorkspace is true,
// because a repository's hooks are arbitrary commands from whoever wrote it.
func LoadHooks(root, home string, trustWorkspace bool) (Hooks, []string) {
	var h Hooks
	var warn []string
	load := func(p string) {
		data, err := os.ReadFile(p)
		if err != nil {
			return
		}
		var x Hooks
		if err := json.Unmarshal(data, &x); err != nil {
			warn = append(warn, fmt.Sprintf("%s: %v", p, err))
			return
		}
		h.PreToolUse = append(h.PreToolUse, x.PreToolUse...)
		h.PostToolUse = append(h.PostToolUse, x.PostToolUse...)
		h.Stop = append(h.Stop, x.Stop...)
	}
	if home != "" {
		load(filepath.Join(home, ".gif", "hooks.json"))
	}
	// Hooks contributed by installed packages follow the same trust split.
	if home != "" {
		for _, f := range pack.Resolve(home).HookFiles {
			load(f)
		}
	}
	if trustWorkspace {
		for _, f := range pack.Resolve(root).HookFiles {
			load(f)
		}
	}
	ws := filepath.Join(root, ".gif", "hooks.json")
	if _, err := os.Stat(ws); err == nil {
		if trustWorkspace {
			load(ws)
		} else {
			warn = append(warn, ws+" ignored: workspace hooks run commands; re-run with -trust-config to enable")
		}
	}
	return h, warn
}

// Run executes the matching hooks for an event. The hook gets a JSON
// payload on stdin. For PreToolUse, exit status 2 blocks the call and its
// stderr is returned as the reason; any other failure is reported but does
// not block.
func (h Hooks) Run(ctx context.Context, event, root, tool string, payload map[string]any) (blocked bool, message string) {
	return h.runHooks(ctx, event, root, tool, payload, false, nil)
}

// RunSandboxed is Run with every hook command routed through the sandbox
// wrapper (issue #65): the hook runs with the network off and the filesystem
// writable only inside root, exactly like a sandboxed checker. It fails
// closed: when no sandbox primitive is available the hook is NOT run
// unsandboxed -- a PreToolUse hook blocks the call instead.
func (h Hooks) RunSandboxed(ctx context.Context, event, root, tool string, payload map[string]any, allowNet []string) (blocked bool, message string) {
	return h.runHooks(ctx, event, root, tool, payload, true, allowNet)
}

func (h Hooks) runHooks(ctx context.Context, event, root, tool string, payload map[string]any, sandboxOn bool, allowNet []string) (blocked bool, message string) {
	var list []Hook
	switch event {
	case "PreToolUse":
		list = h.PreToolUse
	case "PostToolUse":
		list = h.PostToolUse
	case "Stop":
		list = h.Stop
	}
	var msgs []string
	for _, hk := range list {
		if hk.Matcher != "" {
			if re, err := regexp.Compile("^(?:" + hk.Matcher + ")$"); err != nil || !re.MatchString(tool) {
				continue
			}
		}
		body, _ := json.Marshal(payload)
		to := time.Duration(hk.Timeout) * time.Second
		if to <= 0 {
			to = 30 * time.Second
		}
		cctx, cancel := context.WithTimeout(ctx, to)
		var cmd *exec.Cmd
		if sandboxOn {
			wrapped, werr := sandbox.WrapWithOpts(root, hk.Command, sandbox.WrapOpts{AllowNet: allowNet})
			if werr != nil {
				cancel()
				reason := "sandbox requested but unavailable; hook not run unsandboxed: " + werr.Error()
				if event == "PreToolUse" {
					return true, "blocked by " + event + " hook: " + reason
				}
				msgs = append(msgs, fmt.Sprintf("hook %q failed: %s", hk.Command, reason))
				continue
			}
			cmd = sandbox.ShellExec(cctx, wrapped)
		} else if runtime.GOOS == "windows" {
			cmd = exec.CommandContext(cctx, "cmd", "/C", hk.Command)
		} else {
			cmd = exec.CommandContext(cctx, "sh", "-c", hk.Command)
		}
		cmd.Dir = root
		cmd.Stdin = bytes.NewReader(body)
		cmd.Env = append(os.Environ(), "GIF_HOOK_EVENT="+event, "GIF_TOOL="+tool, "GIF_WORKSPACE="+root)
		var errb bytes.Buffer
		cmd.Stderr = &errb
		err := cmd.Run()
		cancel()
		if err == nil {
			continue
		}
		reason := strings.TrimSpace(errb.String())
		if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() == 2 && event == "PreToolUse" {
			if reason == "" {
				reason = "blocked by hook"
			}
			return true, "blocked by " + event + " hook: " + reason
		}
		msgs = append(msgs, fmt.Sprintf("hook %q failed: %v %s", hk.Command, err, reason))
	}
	return false, strings.Join(msgs, "\n")
}

// ---- custom slash commands ----

// Command is a user-defined prompt template.
type Command struct {
	Name        string
	Description string
	Body        string
	Path        string
}

// LoadCommands reads ~/.gif/commands and <root>/.gif/commands (workspace
// wins on name clashes). Subdirectories namespace as dir:name.
func LoadCommands(root, home string) []Command {
	byName := map[string]Command{}
	read := func(dir string) {
		_ = filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() || !strings.HasSuffix(p, ".md") {
				return nil
			}
			rel, _ := filepath.Rel(dir, p)
			name := strings.TrimSuffix(filepath.ToSlash(rel), ".md")
			name = strings.ReplaceAll(name, "/", ":")
			data, err := os.ReadFile(p)
			if err != nil {
				return nil
			}
			c := Command{Name: name, Path: p, Body: string(data)}
			if strings.HasPrefix(c.Body, "---\n") {
				if end := strings.Index(c.Body[4:], "\n---"); end >= 0 {
					for _, ln := range strings.Split(c.Body[4:4+end], "\n") {
						if k, v, ok := strings.Cut(ln, ":"); ok && strings.TrimSpace(k) == "description" {
							c.Description = strings.Trim(strings.TrimSpace(v), `"'`)
						}
					}
					c.Body = strings.TrimLeft(c.Body[4+end+4:], "\n")
				}
			}
			if c.Description == "" {
				c.Description = firstLine(c.Body)
			}
			byName[name] = c
			return nil
		})
	}
	if home != "" {
		read(filepath.Join(home, ".gif", "commands"))
	}
	read(filepath.Join(root, ".gif", "commands"))
	// Installed packages contribute /<package>:<command> templates.
	for _, base := range []string{home, root} {
		if base == "" {
			continue
		}
		for _, ref := range pack.Resolve(base).Commands {
			data, err := os.ReadFile(ref.Path)
			if err != nil {
				continue
			}
			name := ref.Package + ":" + ref.Name
			if _, taken := byName[name]; !taken {
				byName[name] = Command{Name: name, Path: ref.Path, Body: string(data), Description: firstLine(string(data))}
			}
		}
	}
	var out []Command
	for _, c := range byName {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func firstLine(s string) string {
	for _, ln := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(strings.TrimLeft(ln, "# ")); t != "" {
			if len(t) > 80 {
				t = t[:80]
			}
			return t
		}
	}
	return ""
}

var sliceArgs = regexp.MustCompile(`\$\{@:(\d+)(?::(\d+))?\}`)

// splitArgs splits like a shell: whitespace-separated, with "double" or
// 'single' quotes grouping words.
func splitArgs(s string) []string {
	var out []string
	var cur strings.Builder
	var quote rune
	inWord := false
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote, inWord = r, true
		case r == ' ' || r == '\t' || r == '\n':
			if inWord {
				out = append(out, cur.String())
				cur.Reset()
				inWord = false
			}
		default:
			cur.WriteRune(r)
			inWord = true
		}
	}
	if inWord {
		out = append(out, cur.String())
	}
	return out
}

// Render substitutes $ARGUMENTS / $@ (all arguments), ${@:N} and ${@:N:L}
// (arguments from the Nth, optionally L of them — pi prompt-template
// syntax) and $1..$9 into the template. Quoted arguments group words.
func (c Command) Render(args string) string {
	fields := splitArgs(args)
	out := c.Body
	had := strings.Contains(out, "$ARGUMENTS") || strings.Contains(out, "$@") || strings.Contains(out, "${@:")
	for i := 1; i <= 9; i++ {
		if strings.Contains(out, fmt.Sprintf("$%d", i)) {
			had = true // positional placeholders consume the arguments
		}
	}
	out = sliceArgs.ReplaceAllStringFunc(out, func(m string) string {
		sm := sliceArgs.FindStringSubmatch(m)
		start, _ := strconv.Atoi(sm[1])
		if start < 1 {
			start = 1
		}
		if start > len(fields) {
			return ""
		}
		rest := fields[start-1:]
		if sm[2] != "" {
			if n, _ := strconv.Atoi(sm[2]); n < len(rest) {
				rest = rest[:n]
			}
		}
		return strings.Join(rest, " ")
	})
	out = strings.ReplaceAll(out, "$ARGUMENTS", args)
	out = strings.ReplaceAll(out, "$@", args)
	for i := 9; i >= 1; i-- {
		v := ""
		if i <= len(fields) {
			v = fields[i-1]
		}
		out = strings.ReplaceAll(out, fmt.Sprintf("$%d", i), v)
	}
	if !had && strings.TrimSpace(args) != "" {
		out += "\n\n" + args
	}
	return strings.TrimSpace(out)
}

// FindCommand returns the named command.
func FindCommand(cmds []Command, name string) (Command, bool) {
	for _, c := range cmds {
		if c.Name == name {
			return c, true
		}
	}
	return Command{}, false
}
