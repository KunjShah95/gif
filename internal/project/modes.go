package project

import (
	"encoding/json"
	"strings"
)

// Agent modes (OpenCode primary-agent parity): one named posture per run,
// shared by every transport: CLI -agent-mode, /mode, serve-api "mode",
// gif rpc -agent-mode, and ACP session/set_mode.
//
//	build     full coding agent (default): every tool, mutating calls are
//	          checkpointed and policy-gated as usual.
//	plan      explore and propose, never edit: write_file/edit_file/patch
//	          are denied; read-only checks (including run_command under the
//	          usual destructive-pattern approval) stay available, and the
//	          model is told to finish with a concrete step-by-step plan.
//	          Distinct from -plan (plan-and-execute multi-step runs).
//	readonly  explore only: an allow-list of read tools (no shell, no
//	          tests; executing code can write); anything else is denied
//	          at the policy gate and hidden from the advertised schemas.
const (
	ModeBuild    = "build"
	ModePlan     = "plan"
	ModeReadOnly = "readonly"
)

// Mode is one named agent posture.
type Mode struct {
	Name        string
	Description string
	Prompt      string   // appended to the system prompt
	ReadOnly    bool     // true when the mode must never change the workspace
	Allow       []string // bare tool names; nil = no allow-list restriction
	Deny        []string // bare tool names denied outright
}

// readOnlyTools are the tools a readonly run may use. Meta tools that only
// read local state (history/session search, skill listing, tool_search
// discovery) are included; anything that persists or executes is not.
var readOnlyTools = []string{
	"list_dir", "read_file", "search", "find", "code_context",
	"git_status", "git_diff",
	"history_search", "session_search", "skill_list", "skill_view",
	"tool_search", "web_search", "web_fetch",
}

var allModes = []Mode{
	{
		Name:        ModeBuild,
		Description: "full coding agent: edits files and runs commands (checkpointed)",
	},
	{
		Name:        ModePlan,
		Description: "explore and write a plan; file edits are denied",
		Prompt:      "Mode: plan. Explore the workspace with read/search tools and read-only commands, then finish with a concrete step-by-step plan: ordered steps, files likely touched, risks, and how each step will be verified. Do not edit files; write/edit tools are denied in this mode.",
		Deny:        []string{"write_file", "edit_file", "patch"},
	},
	{
		Name:        ModeReadOnly,
		Description: "read-only exploration: no edits and no command execution",
		ReadOnly:    true,
		Prompt:      "Mode: readonly. This is a read-only review/exploration run: no shell commands and no file edits are available, and every other tool is denied by policy. Answer with findings (file:line) only.",
		Allow:       readOnlyTools,
	},
}

// AllModes returns every agent mode, build first.
func AllModes() []Mode {
	out := make([]Mode, len(allModes))
	copy(out, allModes)
	return out
}

// ModeNames is the "build|plan|readonly" list used in errors and help.
func ModeNames() string {
	names := make([]string, len(allModes))
	for i, m := range allModes {
		names[i] = m.Name
	}
	return strings.Join(names, "|")
}

// NormalizeModeName canonicalizes user input: case-insensitive, and
// "read-only"/"read_only"/"read" all mean readonly. "" means build (the
// default) and normalizes to "build".
func NormalizeModeName(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "build":
		return ModeBuild
	case "plan":
		return ModePlan
	case "readonly", "read-only", "read_only", "read":
		return ModeReadOnly
	}
	return strings.ToLower(strings.TrimSpace(s))
}

// LookupMode resolves a mode name (see NormalizeModeName). Unknown names
// return ok=false.
func LookupMode(s string) (Mode, bool) {
	want := NormalizeModeName(s)
	for _, m := range allModes {
		if m.Name == want {
			return m, true
		}
	}
	return Mode{}, false
}

// bareNames strips any "(glob)" suffix from rule entries.
func bareNames(rules []string) map[string]bool {
	out := make(map[string]bool, len(rules))
	for _, r := range rules {
		name, _, _ := strings.Cut(r, "(")
		out[strings.TrimSpace(name)] = true
	}
	return out
}

// AllowsTool reports whether the mode admits tool at all (schema scoping):
// an Allow list restricts to its members, Deny always wins.
func (m Mode) AllowsTool(tool string) bool {
	if bareNames(m.Deny)[tool] {
		return false
	}
	if len(m.Allow) == 0 {
		return true
	}
	return bareNames(m.Allow)[tool]
}

// Decide is the guard.Policy.Rules shape: it layers the mode over the
// built-in/persisted decision. Mode denials win over everything, including
// persisted allow rules: a mode is the operator's explicit posture for
// this run, not a default a settings file can widen.
func (m Mode) Decide(tool string, _ json.RawMessage, base string) (string, string) {
	if bareNames(m.Deny)[tool] {
		return "deny", "tool " + tool + " is denied in " + m.Name + " mode"
	}
	if len(m.Allow) > 0 && !bareNames(m.Allow)[tool] {
		return "deny", "tool " + tool + " is not available in " + m.Name + " mode (read-only tool set)"
	}
	return base, ""
}

// Rules returns the mode as project.Rules (for hooks/rules checks).
func (m Mode) Rules() Rules {
	return Rules{
		Allow: append([]string{}, m.Allow...),
		Deny:  append([]string{}, m.Deny...),
	}
}
