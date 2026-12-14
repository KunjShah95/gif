package project

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Agent is a user-defined subagent (.gif/agents/<name>.md): a system prompt,
// a tool scope, an optional model and turn budget. The file is
//
//	---
//	name: reviewer
//	description: Reviews diffs for bugs; use after code changes
//	tools: read_file, search, run_command(go test*)
//	mode: readonly                      (agent mode: build|plan|readonly)
//	model: gpt-5-mini
//	max_turns: 12
//	skills: fix-go-tests, review-checklist   (learned skills preloaded into the prompt)
//	memory: isolated                          (own memory file, never shared)
//	---
//	You are a meticulous reviewer. ...
type Agent struct {
	Name        string
	Description string
	Tools       []string // allow-list (rules: tool or tool(glob)); empty = all tools
	// Mode, when set, is the agent mode this subagent runs in
	// (build|plan|readonly, see LookupMode); empty = inherit the
	// parent run's mode.
	Mode     string
	Model    string
	MaxTurns int
	// Skills lists learned skills (.gif/skills/<name>/SKILL.md, see
	// internal/learn) whose full body is preloaded into the subagent's
	// system prompt at spawn (issue #47).
	Skills []string
	// Memory requests an isolated per-agent memory file
	// (<ws>/.gif/memory/<name>.md): the subagent neither reads nor writes
	// the shared project/user memory (issue #47).
	Memory bool
	Prompt string
	Path   string
}

var agentNameRE = regexp.MustCompile(`^[a-z][a-z0-9-]{1,40}$`)

// parseFrontMatter splits "---\nk: v\n---\nbody".
func parseFrontMatter(text string) (map[string]string, string) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	meta := map[string]string{}
	if !strings.HasPrefix(text, "---\n") {
		return meta, text
	}
	end := strings.Index(text[4:], "\n---")
	if end < 0 {
		return meta, text
	}
	for _, ln := range strings.Split(text[4:4+end], "\n") {
		if k, v, ok := strings.Cut(ln, ":"); ok {
			meta[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return meta, strings.TrimLeft(text[4+end+4:], "\n")
}

// LoadAgents reads ~/.gif/agents and <root>/.gif/agents (workspace wins).
// Invalid files are reported in warnings and skipped, never half-loaded.
func LoadAgents(root, home string) ([]Agent, []string) {
	byName := map[string]Agent{}
	var warns []string
	read := func(dir string) {
		ents, _ := os.ReadDir(dir)
		for _, e := range ents {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
				continue
			}
			p := filepath.Join(dir, e.Name())
			data, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			meta, body := parseFrontMatter(string(data))
			name := meta["name"]
			if name == "" {
				name = strings.TrimSuffix(e.Name(), ".md")
			}
			switch {
			case !agentNameRE.MatchString(name):
				warns = append(warns, fmt.Sprintf("%s: invalid agent name %q", p, name))
				continue
			case strings.TrimSpace(meta["description"]) == "":
				warns = append(warns, fmt.Sprintf("%s: description is required (it is how the model decides to delegate)", p))
				continue
			case strings.TrimSpace(body) == "":
				warns = append(warns, fmt.Sprintf("%s: empty prompt", p))
				continue
			case strings.TrimSpace(meta["mode"]) != "" && !func() bool { _, ok := LookupMode(meta["mode"]); return ok }():
				warns = append(warns, fmt.Sprintf("%s: invalid mode %q (want %s)", p, meta["mode"], ModeNames()))
				continue
			}
			a := Agent{Name: name, Description: meta["description"], Model: meta["model"], Prompt: strings.TrimSpace(body), Path: p,
				Tools:  ParseList(meta["tools"]),
				Skills: ParseList(meta["skills"])}
			if strings.TrimSpace(meta["mode"]) != "" {
				a.Mode = NormalizeModeName(meta["mode"])
			}
			switch strings.ToLower(strings.TrimSpace(meta["memory"])) {
			case "isolated", "true", "yes", "1":
				a.Memory = true
			}
			if n, err := strconv.Atoi(meta["max_turns"]); err == nil && n > 0 {
				a.MaxTurns = n
			}
			byName[name] = a
		}
	}
	if home != "" {
		read(filepath.Join(home, ".gif", "agents"))
	}
	read(filepath.Join(root, ".gif", "agents"))
	var out []Agent
	for _, a := range byName {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, warns
}

// FindAgent returns the named agent.
func FindAgent(as []Agent, name string) (Agent, bool) {
	for _, a := range as {
		if a.Name == name {
			return a, true
		}
	}
	return Agent{}, false
}

// ToolNames returns the bare tool names in an allow-list ("run_command(go
// test*)" → "run_command").
func ToolNames(rules []string) map[string]bool {
	out := map[string]bool{}
	for _, r := range rules {
		name, _, _ := strings.Cut(r, "(")
		out[name] = true
	}
	return out
}
