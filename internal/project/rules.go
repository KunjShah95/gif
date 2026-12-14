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

// normPath makes matching separator-insensitive (Windows backslashes, a
// leading "./") so rules written on one OS match calls on another.
func normPath(s string) string {
	s = strings.ReplaceAll(s, "\\", "/")
	for strings.HasPrefix(s, "./") {
		s = s[2:]
	}
	return s
}

var fileTools = map[string]bool{
	"write_file": true, "edit_file": true, "read_file": true, "patch": true,
}

// shellWords tokenizes a shell command honoring single quotes (literal),
// double quotes (backslash escapes only " and \) and backslash escaping
// outside quotes. compound reports an UNQUOTED shell metacharacter
// (| & ; < > ` or $() — quoted ones are ordinary characters.
func shellWords(s string) (words []string, compound bool) {
	var cur strings.Builder
	inWord := false
	flush := func() {
		if inWord {
			words = append(words, cur.String())
			cur.Reset()
			inWord = false
		}
	}
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		c := runes[i]
		switch {
		case c == '\'':
			inWord = true
			for i++; i < len(runes) && runes[i] != '\''; i++ {
				cur.WriteRune(runes[i])
			}
		case c == '"':
			inWord = true
			for i++; i < len(runes) && runes[i] != '"'; i++ {
				if runes[i] == '\\' && i+1 < len(runes) && (runes[i+1] == '"' || runes[i+1] == '\\') {
					i++
				}
				cur.WriteRune(runes[i])
			}
		case c == '\\':
			inWord = true
			if i+1 < len(runes) {
				i++
				cur.WriteRune(runes[i])
			}
		case c == ' ' || c == '\t' || c == '\n':
			flush()
		case c == '|' || c == '&' || c == ';' || c == '<' || c == '>' || c == '`':
			compound = true
			flush()
		case c == '$' && i+1 < len(runes) && runes[i+1] == '(':
			compound = true
			inWord = true
			cur.WriteRune(c)
		default:
			inWord = true
			cur.WriteRune(c)
		}
	}
	flush()
	return words, compound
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
	arg := argText(args)
	if tool == "run_command" {
		// Segment rules (issue #72): a glob starting "&& " matches when
		// ANY &&/;-separated segment of the command prefix-matches it
		// (`cd x && make test` vs `run_command(&& make test*)`). Pipes
		// are never segment boundaries, so a pipe tail cannot sneak in.
		if strings.HasPrefix(glob, "&& ") {
			want := strings.TrimSpace(strings.TrimPrefix(glob, "&& "))
			for _, seg := range splitShellSegments(arg) {
				segWords, segUnsafe := shellWords(seg)
				if segUnsafe {
					continue
				}
				segJoined := strings.Join(segWords, " ")
				if strings.HasSuffix(want, "*") {
					pw, _ := shellWords(strings.TrimSuffix(want, "*"))
					prefix := strings.Join(pw, " ")
					if prefix == "" || segJoined == prefix || strings.HasPrefix(segJoined, prefix) {
						return true
					}
				} else if gw, _ := shellWords(want); strings.Join(gw, " ") == segJoined {
					return true
				}
			}
			return false
		}
		// Token-wise prefix matching: `go  test` (extra whitespace) and
		// quoted arguments match `run_command(go test*)`.
		argWords, _ := shellWords(arg)
		argJoined := strings.Join(argWords, " ")
		if strings.HasSuffix(glob, "*") {
			prefixWords, _ := shellWords(strings.TrimSuffix(glob, "*"))
			prefix := strings.Join(prefixWords, " ")
			if prefix == "" || argJoined == prefix || strings.HasPrefix(argJoined, prefix) {
				return true
			}
		} else if gw, _ := shellWords(glob); strings.Join(gw, " ") == argJoined {
			return true
		}
	}
	if fileTools[tool] {
		glob, arg = normPath(glob), normPath(arg)
	}
	ok, _ := path.Match(glob, arg)
	if !ok && strings.HasSuffix(glob, "*") {
		ok = strings.HasPrefix(arg, strings.TrimSuffix(glob, "*"))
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

// splitShellSegments splits a command on UNQUOTED && and ; only (issue
// #72). Pipes, redirection, substitution and single & are NOT boundaries:
// they stay inside the segment text where shellWords flags them unsafe.
func splitShellSegments(s string) []string {
	var out []string
	var cur strings.Builder
	runes := []rune(s)
	quote := rune(0)
	for i := 0; i < len(runes); i++ {
		c := runes[i]
		switch {
		case quote == '\'':
			cur.WriteRune(c)
			if c == '\'' {
				quote = 0
			}
		case quote == '"':
			cur.WriteRune(c)
			if c == '"' {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
			cur.WriteRune(c)
		case c == '&' && i+1 < len(runes) && runes[i+1] == '&':
			out = append(out, strings.TrimSpace(cur.String()))
			cur.Reset()
			i++
		case c == ';':
			out = append(out, strings.TrimSpace(cur.String()))
			cur.Reset()
		default:
			cur.WriteRune(c)
		}
	}
	out = append(out, strings.TrimSpace(cur.String()))
	return out
}
