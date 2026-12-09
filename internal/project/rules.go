package project

import (
	"encoding/json"
	"fmt"
	"path"
	"strings"
)

// Rules restrict which tools the agent may call (Claude Code's
// --allowedTools / --disallowedTools). An entry is a tool name, optionally
// with an argument glob: `run_command(rm *)` matches shell commands whose
// text matches the glob; `write_file(docs/*)` matches paths.
type Rules struct {
	Allow []string // when non-empty, ONLY these may run
	Deny  []string
}

// ParseList splits a comma list, keeping commas inside parentheses.
func ParseList(s string) []string {
	var out []string
	depth, start := 0, 0
	for i, r := range s {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				if t := strings.TrimSpace(s[start:i]); t != "" {
					out = append(out, t)
				}
				start = i + 1
			}
		}
	}
	if t := strings.TrimSpace(s[start:]); t != "" {
		out = append(out, t)
	}
	return out
}

func (r Rules) Empty() bool { return len(r.Allow)+len(r.Deny) == 0 }

func argText(args json.RawMessage) string {
	var m map[string]any
	if json.Unmarshal(args, &m) != nil {
		return string(args)
	}
	for _, k := range []string{"command", "path", "file", "url", "query", "pattern"} {
		if v, ok := m[k].(string); ok {
			return v
		}
	}
	return string(args)
}

func matches(entry, tool string, args json.RawMessage) bool {
	name, glob, has := strings.Cut(entry, "(")
	if name != tool {
		return false
	}
	if !has {
		return true
	}
	glob = strings.TrimSuffix(glob, ")")
	ok, _ := path.Match(glob, argText(args))
	if !ok && strings.HasSuffix(glob, "*") {
		ok = strings.HasPrefix(argText(args), strings.TrimSuffix(glob, "*"))
	}
	return ok
}

// Check returns a refusal reason, or "" when the call is permitted.
func (r Rules) Check(tool string, args json.RawMessage) string {
	for _, d := range r.Deny {
		if matches(d, tool, args) {
			return fmt.Sprintf("tool %s is disallowed by --deny-tools (%s)", tool, d)
		}
	}
	if len(r.Allow) > 0 {
		for _, a := range r.Allow {
			if matches(a, tool, args) {
				return ""
			}
		}
		return fmt.Sprintf("tool %s is not in --allow-tools", tool)
	}
	return ""
}
