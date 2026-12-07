// Package guard is the policy plane (doc 07). Invariant: no tool call
// reaches execution without passing here. The model proposes; policy disposes.
package guard

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
)

type Decision int

const (
	Deny Decision = iota
	Ask
	Allow
)

func (d Decision) String() string {
	switch d {
	case Allow:
		return "allow"
	case Ask:
		return "ask"
	default:
		return "deny"
	}
}

type Policy struct {
	Root               string // absolute workspace root
	ApproveDestructive bool   // CLI --approve: Ask becomes Allow (still audited)
	// ExtraTools are names of external MCP/plugin tools allowed by the policy
	// (their arguments are opaque to the workspace path checks).
	ExtraTools map[string]bool
	// ExtraMutating marks registered external tools that change state even
	// when their name does not look mutating (e.g. a skill manifest).
	ExtraMutating map[string]bool
}

var destructive = []string{
	"rm -rf", "rm -fr", "rmdir /s", "del /s", "mkfs", "dd if=", "format ",
	"drop table", "drop database", "truncate table", "sudo ", "su -",
	"chmod 777", "chown ", "shutdown", "reboot", "curl ", "wget ",
	"powershell -enc", "invoke-expression", "iex ",
}

var secretNames = map[string]bool{
	".env": true, "id_rsa": true, "id_ed25519": true, "id_ecdsa": true,
	"credentials": true, ".git-credentials": true, ".netrc": true,
}

// IsSecret reports whether a base filename looks like a credential store.
// Tools must apply this per file, not only to the requested path: a directory
// walk (search) would otherwise read .env or id_rsa files it is denied direct
// access to.
func IsSecret(base string) bool {
	b := strings.ToLower(base)
	if secretNames[b] || strings.HasPrefix(b, ".env.") {
		return true
	}
	for _, suf := range []string{".pem", ".key", ".p12", ".pfx"} {
		if strings.HasSuffix(b, suf) {
			return true
		}
	}
	return false
}

// secretToken returns the first shell word in command that names a
// secret-looking file. This is best-effort: shell expansion and quoting can
// evade tokenisation, so run_command output is additionally redacted.
func secretToken(command string) (string, bool) {
	for _, tok := range strings.FieldsFunc(command, func(r rune) bool {
		switch r {
		case ' ', '\t', '\r', '\n', ';', '|', '&', '(', ')', '<', '>', ',', '=', '\'', '"', '`':
			return true
		}
		return false
	}) {
		tok = strings.Trim(tok, "\"'`")
		// Upload operands name files indirectly: curl --data-binary @.env,
		// curl -F file=@id_rsa. Strip the '@' reference prefix before the
		// basename check or the deny-list is trivially evaded.
		tok = strings.TrimLeft(tok, "@")
		if tok == "" {
			continue
		}
		if IsSecret(filepath.Base(tok)) {
			return tok, true
		}
	}
	return "", false
}

// ResolveInWorkspace cleans target (joined to root if relative) and verifies
// it stays inside the workspace — including through symlinks: a symlinked
// file or directory inside the workspace that points outside is denied.
// Returns the original cleaned absolute path (safe to operate on) or an error.
func (p Policy) ResolveInWorkspace(target string) (string, error) {
	abs := target
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(p.Root, abs)
	}
	abs = filepath.Clean(abs)
	// Lexical check first (fast path / non-existent deep paths).
	rel, err := filepath.Rel(p.Root, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path %q escapes workspace %q", target, p.Root)
	}
	// Symlink-aware check: resolve the root and the target (or its nearest
	// existing parent for not-yet-created files) and re-check containment.
	rootEval := evalPath(p.Root)
	targetEval := evalPathForWrite(abs)
	relEval, err := filepath.Rel(rootEval, targetEval)
	if err != nil || relEval == ".." || strings.HasPrefix(relEval, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path %q escapes workspace %q (via symlink)", target, p.Root)
	}
	if strings.Contains(abs, ".ssh") || strings.Contains(targetEval, ".ssh") {
		return "", fmt.Errorf("path %q is in a forbidden location", target)
	}
	return abs, nil
}

func evalPath(p string) string {
	if e, err := filepath.EvalSymlinks(p); err == nil {
		return e
	}
	return filepath.Clean(p)
}

func evalPathForWrite(abs string) string {
	if e, err := filepath.EvalSymlinks(abs); err == nil {
		return e
	}
	// Walk up to the nearest existing ancestor (e.g. /var on macOS is a
	// symlink to /private/var, and the target's parent may not exist yet),
	// evaluate it, then re-join the remaining suffix.
	dir := filepath.Dir(abs)
	suffix := filepath.Base(abs)
	for {
		if e, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(e, suffix)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return abs
		}
		suffix = filepath.Join(filepath.Base(dir), suffix)
		dir = parent
	}
}

func argString(args json.RawMessage, keys ...string) string {
	var m map[string]any
	if json.Unmarshal(args, &m) != nil {
		return ""
	}
	for _, k := range keys {
		if v, ok := m[k].(string); ok && v != "" {
			return v
		}
	}
	return ""
}

// mutatingWords classify an external tool by name. MCP tool schemas are
// opaque to us, so a name that suggests a write or a command is treated as
// mutating and gated like a destructive native tool.
var mutatingWords = []string{
	"write", "edit", "create", "delete", "remove", "move", "rename", "run",
	"exec", "command", "patch", "update", "insert", "apply", "push", "deploy",
}

// LooksMutating reports whether an external tool name suggests it changes the
// workspace or executes something.
func LooksMutating(name string) bool {
	l := strings.ToLower(name)
	for _, w := range mutatingWords {
		if strings.Contains(l, w) {
			return true
		}
	}
	return false
}

// Check gates one tool call. Returns decision + human-readable reason (audited).
func (p Policy) Check(tool string, args json.RawMessage) (Decision, string) {
	switch tool {
	case "read_file", "write_file", "edit_file", "list_dir", "search", "code_context":
		path := argString(args, "path", "file", "dir")
		if path == "" && tool != "list_dir" && tool != "search" && tool != "code_context" {
			return Deny, "missing path argument"
		}
		abs, err := p.ResolveInWorkspace(path)
		if err != nil {
			return Deny, err.Error()
		}
		if IsSecret(filepath.Base(abs)) {
			return Deny, "secret-looking file is off limits: " + filepath.Base(abs)
		}
		return Allow, "inside workspace"
	case "run_command":
		cmd := strings.ToLower(argString(args, "command", "cmd"))
		if tok, found := secretToken(cmd); found {
			return Deny, "command references secret-looking file " + tok + " — secret files are off limits"
		}
		for _, bad := range destructive {
			if strings.Contains(cmd, bad) {
				if p.ApproveDestructive {
					return Allow, "destructive pattern present but --approve set: " + bad
				}
				return Ask, "potentially destructive/network command (" + strings.TrimSpace(bad) + ") needs approval"
			}
		}
		return Allow, "command not on destructive list"
	case "run_tests", "git_diff", "git_status":
		return Allow, "read-only tool"
	default:
		if p.ExtraTools[tool] {
			// Registration alone is not authorization: a plugin that can
			// write, delete or execute needs the same approval as a
			// destructive native command.
			if !p.ApproveDestructive && (p.ExtraMutating[tool] || LooksMutating(tool)) {
				return Ask, "external MCP/plugin tool may modify the workspace; needs approval"
			}
			return Allow, "external MCP/plugin tool (registered)"
		}
		return Deny, "unknown tool: " + tool
	}
}
