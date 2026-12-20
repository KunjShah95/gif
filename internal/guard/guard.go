// Package guard is the policy plane (doc 07). Invariant: no tool call
// reaches execution without passing here. The model proposes; policy disposes.
package guard

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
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
	// Rules, when set, is consulted after the built-in check with the base
	// decision ("allow"|"ask"|"deny"); see project.PermSet.Decide.
	Rules              func(tool string, args json.RawMessage, base string) (string, string)
	Root               string // absolute workspace root
	ApproveDestructive bool   // CLI --approve: Ask becomes Allow (still audited)
	// ExtraTools are names of external MCP/plugin tools allowed by the policy
	// (their arguments are opaque to the workspace path checks).
	ExtraTools map[string]bool
	// TrustedTools are extension tools loaded by explicit user action
	// (issue #87): allowed by name because their only host access is
	// the gif.tools bridge, whose calls are gated individually.
	TrustedTools map[string]bool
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

// secretValueRE matches common API-key/token shapes (sk-…, ghp_…, AKIA…,
// Bearer …, long hex/base64 blobs after key=/token=).
var secretValueRE = regexp.MustCompile(`(?i)(sk-[a-z0-9_-]{16,}|gh[pousr]_[a-z0-9]{20,}|akia[0-9a-z]{16}|bearer\s+[a-z0-9._-]{16,}|(api[_-]?key|token|secret|passwd|password)=[^&\s]{8,})`)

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

// External tools are classified by whole word tokens in their advertised
// name (MCP tool schemas are opaque to us). Substring matching is not used:
// it both gated read-only names that happen to contain a mutating substring
// ("list_runs" contains "run", "get_credit_balance" contains "edit") and
// waved through destructive names with no listed substring
// ("merge_pull_request", "drop_table", "shell").

// toolNameTokens splits a tool name into lowercase tokens on separators
// (_, -, ., /, space) and camelCase boundaries:
// "plug__read_notes" -> [plug read notes], "getCreditBalance" -> [get credit balance].
func toolNameTokens(name string) []string {
	var tokens []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			tokens = append(tokens, strings.ToLower(string(cur)))
			cur = nil
		}
	}
	runes := []rune(name)
	for i, r := range runes {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			flush()
			continue
		}
		if len(cur) > 0 && unicode.IsUpper(r) {
			prev := runes[i-1]
			nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			if unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && nextLower) {
				flush()
			}
		}
		cur = append(cur, r)
	}
	flush()
	return tokens
}

// mutatingTokens are whole-token verbs/nouns that indicate a write, a
// destructive action, or command execution.
var mutatingTokens = map[string]bool{
	"add": true, "apply": true, "clear": true, "command": true, "create": true,
	"delete": true, "deploy": true, "download": true, "drop": true, "edit": true,
	"eval": true, "exec": true, "execute": true, "insert": true, "install": true,
	"kill": true, "merge": true, "move": true, "patch": true, "post": true,
	"publish": true, "push": true, "put": true, "release": true, "remove": true,
	"rename": true, "reset": true, "restart": true, "restore": true, "rollback": true,
	"run": true, "send": true, "shell": true, "spawn": true, "stop": true,
	"sync": true, "truncate": true, "uninstall": true, "update": true,
	"upload": true, "write": true,
}

// readOnlyTokens are whole-token verbs that indicate a pure query. A tool
// with one of these tokens and no mutating token is allowed without asking.
var readOnlyTokens = map[string]bool{
	"browse": true, "cat": true, "check": true, "count": true, "describe": true,
	"diff": true, "exists": true, "explain": true, "fetch": true, "find": true,
	"get": true, "head": true, "inspect": true, "list": true, "load": true,
	"lookup": true, "preview": true, "query": true, "read": true, "scan": true,
	"search": true, "show": true, "status": true, "tail": true, "view": true,
}

// LooksMutating reports whether an external tool must be treated as
// mutating — gated by approval and checkpointed like a destructive native
// tool. True when any name token is mutating. Names with no recognizable
// read-only token are also treated as mutating: an unrecognized external
// tool is asked about, never silently allowed (a plugin's advertised name
// is not evidence of what it does).
func LooksMutating(name string) bool {
	readOnly := false
	for _, tok := range toolNameTokens(name) {
		if mutatingTokens[tok] {
			return true
		}
		if readOnlyTokens[tok] {
			readOnly = true
		}
	}
	return !readOnly
}

// Check gates one tool call. Returns decision + human-readable reason (audited).
func (p Policy) Check(tool string, args json.RawMessage) (Decision, string) {
	dec, reason := p.check(tool, args)
	if p.Rules == nil {
		return dec, reason
	}
	// User rules (settings.json) refine the built-in decision: they can deny,
	// force approval, or pre-approve an Ask — never lift a hard Deny.
	out, why := p.Rules(tool, args, dec.String())
	switch out {
	case "deny":
		return Deny, joinReason(reason, why)
	case "ask":
		return Ask, joinReason(reason, why)
	case "allow":
		if dec == Ask {
			return Allow, joinReason(reason, why)
		}
	}
	return dec, reason
}

func joinReason(a, b string) string {
	if b == "" {
		return a
	}
	if a == "" {
		return b
	}
	return a + "; " + b
}

func (p Policy) check(tool string, args json.RawMessage) (Decision, string) {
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
	case "apply_patch":
		// Patch text embeds paths; the tool resolves each path inside the
		// workspace. Reject obvious secret targets early.
		patch := argString(args, "patch", "input", "diff")
		if strings.TrimSpace(patch) == "" {
			return Deny, "missing patch argument"
		}
		lower := strings.ToLower(patch)
		if tok, found := secretToken(lower); found {
			return Deny, "patch references secret-looking file " + tok + " - secret files are off limits"
		}
		return Allow, "workspace-scoped patch (paths validated by tool)"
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
	case "skill_list", "skill_view", "skill_manage", "memory", "session_search", "tool_search", "history_search", "run_code", "task", "fan_out", "task_create", "task_list", "task_report", "task_cancel", "task_retry", "task_review", "task_apply", "task_message":
		// Learning tools only touch <workspace>/.gif (and ~/.gif/user.md);
		// content is scanned for secrets/injection before it is persisted.
		return Allow, "workspace-local learning tool"
	case "web_search", "web_fetch":
		// Opt-in network tools (registry refuses to run unless configured).
		// Their arguments leave the machine, so a secret-looking filename or
		// token in a query/URL is refused: a prompt-injected page must not be
		// able to exfiltrate local secrets through a request.
		arg := strings.ToLower(argString(args, "query", "q", "url"))
		if arg == "" {
			return Deny, "missing query/url argument"
		}
		if tok, found := secretToken(arg); found {
			return Deny, "web request references secret-looking file " + tok + " — secrets never leave the machine"
		}
		if secretValueRE.MatchString(argString(args, "query", "q", "url")) {
			return Deny, "web request contains something that looks like an API key or token"
		}
		return Allow, "opt-in read-only web tool"
	default:
		if p.TrustedTools[tool] {
			return Allow, "trusted extension tool (host bridge calls gated individually)"
		}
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
