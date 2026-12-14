package project

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// Permissions are persisted allow/ask/deny rules (Claude Code's settings
// permissions). A rule is a tool name with an optional argument glob, e.g.
// `run_command(go test*)` or `write_file(docs/*)`.
//
//	deny  — always blocked
//	ask   — always needs approval, even if the policy would allow
//	allow — auto-approves calls the policy would ask about
//
// deny beats ask beats allow. The built-in policy's hard denials (secret
// files, workspace escape) can never be overridden by an allow rule.
type Permissions struct {
	Allow []string `json:"allow,omitempty"`
	Ask   []string `json:"ask,omitempty"`
	Deny  []string `json:"deny,omitempty"`
}

type settingsFile struct {
	Permissions Permissions `json:"permissions"`
}

// PermSet is the live, concurrency-safe rule set of a run.
type PermSet struct {
	mu sync.RWMutex
	p  Permissions
	// sess holds allow rules remembered for THIS process/session only
	// (the approval dialog's "s" key, issue #46). Never written to disk:
	// a fresh LoadPermissions proves they are gone.
	sess []string
	Warn []string // rules ignored at load time (and why)
}

func ruleMatches(entry, tool string, args json.RawMessage) bool {
	return matches(entry, tool, args)
}

// Decide applies the rules to a policy decision. It returns the (possibly
// changed) decision as one of "allow", "ask", "deny" plus a reason suffix.
func (s *PermSet) Decide(tool string, args json.RawMessage, base string) (string, string) {
	if s == nil {
		return base, ""
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, r := range s.p.Deny {
		if ruleMatches(r, tool, args) {
			return "deny", "matched deny rule " + r
		}
	}
	if base == "deny" {
		return "deny", "" // policy hard denials are never overridden
	}
	for _, r := range s.p.Ask {
		if ruleMatches(r, tool, args) {
			return "ask", "matched ask rule " + r
		}
	}
	if base == "ask" {
		for _, r := range s.p.Allow {
			if ruleMatches(r, tool, args) {
				return "allow", "matched allow rule " + r
			}
		}
		for _, r := range s.sess {
			if ruleMatches(r, tool, args) {
				return "allow", "matched session allow rule " + r
			}
		}
	}
	return base, ""
}

// Explain is the dry-run form of Decide: it names the exact rule that would
// decide a call (or says that none matched), for `/permissions explain`.
// Unlike Decide it also names a matching allow rule when the built-in
// policy would already allow the call — the point of the dry run is to show
// the rule, not just the verdict.
func (s *PermSet) Explain(tool string, args json.RawMessage, base string) string {
	if s == nil {
		return base + " \u2014 no matching rule; built-in policy decision (" + base + ") stands"
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, r := range s.p.Deny {
		if ruleMatches(r, tool, args) {
			return "deny \u2014 matched deny rule " + r
		}
	}
	if base == "deny" {
		return "deny \u2014 built-in hard policy denial (allow rules never lift it)"
	}
	for _, r := range s.p.Ask {
		if ruleMatches(r, tool, args) {
			return "ask \u2014 matched ask rule " + r
		}
	}
	for _, r := range s.p.Allow {
		if ruleMatches(r, tool, args) {
			return "allow \u2014 matched allow rule " + r
		}
	}
	for _, r := range s.sess {
		if ruleMatches(r, tool, args) {
			return "allow \u2014 matched session allow rule " + r
		}
	}
	return base + " \u2014 no matching rule; built-in policy decision (" + base + ") stands"
}

// SessionSnapshot returns the session-scoped allow rules (not persisted).
func (s *PermSet) SessionSnapshot() []string {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]string{}, s.sess...)
}

// AddSessionRule remembers an allow rule for this session only.
func (s *PermSet) AddSessionRule(rule string) error {
	if s == nil {
		return fmt.Errorf("no permission set")
	}
	rule = strings.TrimSpace(rule)
	if rule == "" || !validRule(rule) {
		return fmt.Errorf("invalid rule %q: use tool or tool(glob)", rule)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.sess {
		if r == rule {
			return nil
		}
	}
	s.sess = append(s.sess, rule)
	sort.Strings(s.sess)
	return nil
}

// RemoveSessionRule drops one session-scoped rule.
func (s *PermSet) RemoveSessionRule(rule string) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, r := range s.sess {
		if r == rule {
			s.sess = append(s.sess[:i], s.sess[i+1:]...)
			return true
		}
	}
	return false
}

// Snapshot returns a copy of the rules.
func (s *PermSet) Snapshot() Permissions {
	if s == nil {
		return Permissions{}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return Permissions{append([]string{}, s.p.Allow...), append([]string{}, s.p.Ask...), append([]string{}, s.p.Deny...)}
}

// Add inserts a rule into the live set (not persisted).
func (s *PermSet) Add(kind, rule string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return addRule(&s.p, kind, rule)
}

func addRule(p *Permissions, kind, rule string) error {
	rule = strings.TrimSpace(rule)
	if rule == "" || !validRule(rule) {
		return fmt.Errorf("invalid rule %q: use tool or tool(glob)", rule)
	}
	var list *[]string
	switch kind {
	case "allow":
		list = &p.Allow
	case "ask":
		list = &p.Ask
	case "deny":
		list = &p.Deny
	default:
		return fmt.Errorf("kind must be allow, ask or deny")
	}
	for _, r := range *list {
		if r == rule {
			return nil
		}
	}
	*list = append(*list, rule)
	sort.Strings(*list)
	return nil
}

func validRule(r string) bool {
	name, rest, has := strings.Cut(r, "(")
	if name == "" || strings.ContainsAny(name, " \t") {
		return false
	}
	return !has || strings.HasSuffix(rest, ")")
}

func readSettings(path string) (Permissions, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Permissions{}, nil
	}
	var f settingsFile
	if err := json.Unmarshal(data, &f); err != nil {
		return Permissions{}, fmt.Errorf("%s: %v", path, err)
	}
	return f.Permissions, nil
}

func writeSettings(path string, p Permissions) error {
	// preserve unrelated keys of the file
	raw := map[string]json.RawMessage{}
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &raw)
	}
	b, _ := json.Marshal(p)
	raw["permissions"] = b
	out, _ := json.MarshalIndent(raw, "", "  ")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(out, '\n'), 0o644)
}

// UserSettingsPath / WorkspaceSettingsPath locate the files.
func UserSettingsPath(home string) string { return filepath.Join(home, ".gif", "settings.json") }
func WorkspaceSettingsPath(root string) string {
	return filepath.Join(root, ".gif", "settings.json")
}

// LoadPermissions merges ~/.gif/settings.json with <root>/.gif/settings.json.
// Rules that NARROW access (deny, ask) always load from the workspace; rules
// that WIDEN it (allow) from a workspace file only load when the workspace is
// trusted, because a cloned repository must not be able to pre-approve its
// own commands.
func LoadPermissions(root, home string, trustWorkspace bool) *PermSet {
	s := &PermSet{}
	merge := func(p Permissions, allowOK bool, src string) {
		for _, r := range p.Deny {
			_ = addRule(&s.p, "deny", r)
		}
		for _, r := range p.Ask {
			_ = addRule(&s.p, "ask", r)
		}
		for _, r := range p.Allow {
			if allowOK {
				_ = addRule(&s.p, "allow", r)
			} else {
				s.Warn = append(s.Warn, fmt.Sprintf("allow rule %q in %s ignored: workspace not trusted (pass -trust-config)", r, src))
			}
		}
	}
	if home != "" {
		p, err := readSettings(UserSettingsPath(home))
		if err != nil {
			s.Warn = append(s.Warn, err.Error())
		}
		merge(p, true, UserSettingsPath(home))
	}
	wp := WorkspaceSettingsPath(root)
	p, err := readSettings(wp)
	if err != nil {
		s.Warn = append(s.Warn, err.Error())
	}
	merge(p, trustWorkspace, wp)
	return s
}

// Persist adds a rule to the user-level (scope "user") or workspace file and
// to the live set.
func (s *PermSet) Persist(kind, rule, scope, root, home string) error {
	path := UserSettingsPath(home)
	if scope == "workspace" {
		path = WorkspaceSettingsPath(root)
	}
	cur, err := readSettings(path)
	if err != nil {
		return err
	}
	if err := addRule(&cur, kind, rule); err != nil {
		return err
	}
	if err := writeSettings(path, cur); err != nil {
		return err
	}
	return s.Add(kind, rule)
}

// Remove deletes a rule from every file and the live set.
func (s *PermSet) Remove(rule, root, home string) (bool, error) {
	removed := false
	drop := func(list []string) []string {
		var out []string
		for _, r := range list {
			if r == rule {
				removed = true
				continue
			}
			out = append(out, r)
		}
		return out
	}
	for _, path := range []string{UserSettingsPath(home), WorkspaceSettingsPath(root)} {
		if _, err := os.Stat(path); err != nil {
			continue
		}
		cur, err := readSettings(path)
		if err != nil {
			return false, err
		}
		cur.Allow, cur.Ask, cur.Deny = drop(cur.Allow), drop(cur.Ask), drop(cur.Deny)
		if err := writeSettings(path, cur); err != nil {
			return false, err
		}
	}
	s.mu.Lock()
	s.p.Allow, s.p.Ask, s.p.Deny = drop(s.p.Allow), drop(s.p.Ask), drop(s.p.Deny)
	for i, r := range s.sess {
		if r == rule {
			s.sess = append(s.sess[:i], s.sess[i+1:]...)
			removed = true
			break
		}
	}
	s.mu.Unlock()
	return removed, nil
}

// SuggestRule turns a concrete call into a reusable allow rule: the tool name
// plus, for shell commands, the program and subcommand as a prefix glob
// (`run_command(go test*)`), never the whole raw command.
func SuggestRule(tool string, args json.RawMessage) string {
	rule, _ := SuggestRuleEx(tool, args)
	return rule
}

// SuggestRuleEx is SuggestRule plus the refusal reason (issue #72): when
// no safe generalisation exists the rule is "" and reason explains why
// (pipe/redirection/substitution compounds are never generalised; only
// cd-prefixed &&/; chains ending in a test/build command produce a
// segment rule `run_command(&& make test*)`).
func SuggestRuleEx(tool string, args json.RawMessage) (string, string) {
	switch tool {
	case "run_command":
		raw := strings.TrimSpace(argText(args))
		segs := splitShellSegments(raw)
		if len(segs) > 1 {
			return suggestCompoundRule(segs)
		}
		words, compound := shellWords(raw)
		if len(words) == 0 {
			return "", "empty command"
		}
		if compound {
			return "", "compound commands with pipes, redirection or substitution are never generalised"
		}
		prefix := words[0]
		if len(words) > 1 && !strings.HasPrefix(words[1], "-") {
			prefix += " " + words[1]
		}
		return "run_command(" + prefix + "*)", ""

	case "write_file", "edit_file", "patch":
		// Path-prefix rule: allow this directory tree, not every path.
		p := normPath(strings.TrimSpace(argText(args)))
		dir := path.Dir(p)
		if dir == "" || dir == "." {
			return tool, ""
		}
		return tool + "(" + dir + "/*)", ""
	default:
		return tool, ""
	}
}

// suggestCompoundRule generalises ONLY cd-prefixed &&/; chains whose final
// segment is a test/build command (issue #72), as a segment rule. Every
// other compound (pipes, redirection, substitution, arbitrary tails) is
// refused with an explanation rather than guessed.
func suggestCompoundRule(segs []string) (string, string) {
	for _, seg := range segs {
		words, compound := shellWords(seg)
		if compound || len(words) == 0 {
			return "", "compound commands with pipes, redirection or substitution are never generalised"
		}
	}
	for _, seg := range segs[:len(segs)-1] {
		words, _ := shellWords(seg)
		if len(words) == 0 || words[0] != "cd" {
			return "", "only cd-prefixed chains ending in a test/build command can be generalised"
		}
	}
	last, _ := shellWords(segs[len(segs)-1])
	if !isSafeTailCommand(last) {
		return "", "only cd-prefixed chains ending in a test/build command (go test, go vet, make test, cargo test, pytest, npm test) can be generalised"
	}
	prefix := last[0]
	if len(last) > 1 && !strings.HasPrefix(last[1], "-") {
		prefix += " " + last[1]
	}
	return "run_command(&& " + prefix + "*)", ""
}

func isSafeTailCommand(words []string) bool {
	if len(words) == 0 {
		return false
	}
	switch words[0] {
	case "go":
		return len(words) > 1 && (words[1] == "test" || words[1] == "vet")
	case "make":
		return len(words) > 1 && words[1] == "test"
	case "cargo":
		return len(words) > 1 && words[1] == "test"
	case "pytest":
		return true
	case "npm":
		return len(words) > 1 && words[1] == "test"
	}
	return false
}

// Describe renders the rules for /permissions and doctor.
func (s *PermSet) Describe() string {
	p := s.Snapshot()
	var b strings.Builder
	for _, k := range []struct {
		n string
		l []string
	}{{"deny", p.Deny}, {"ask", p.Ask}, {"allow", p.Allow}} {
		for _, r := range k.l {
			fmt.Fprintf(&b, "  %-5s %s\n", k.n, r)
		}
	}
	for _, r := range s.SessionSnapshot() {
		fmt.Fprintf(&b, "  sess  %s (this session only)\n", r)
	}
	if b.Len() == 0 {
		b.WriteString("  (no rules)\n")
	}
	for _, w := range s.Warn {
		b.WriteString("  ! " + w + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// RemoveScoped deletes one rule from ONE source (issue #72): "session"
// removes only the session-scoped copy (a persisted rule of the same text
// survives), "persisted" removes it from the given kind's persisted lists
// and live set only.
func (s *PermSet) RemoveScoped(source, kind, rule, root, home string) (bool, error) {
	if source == "session" {
		if s.RemoveSessionRule(rule) {
			return true, nil
		}
		return false, nil
	}
	removed := false
	dropFrom := func(list []string) ([]string, bool) {
		out := list[:0]
		dropped := false
		for _, r := range list {
			if r == rule {
				dropped = true
				continue
			}
			out = append(out, r)
		}
		return out, dropped
	}
	for _, p := range []string{UserSettingsPath(home), WorkspaceSettingsPath(root)} {
		if _, err := os.Stat(p); err != nil {
			continue
		}
		cur, err := readSettings(p)
		if err != nil {
			return false, err
		}
		var dropped bool
		switch kind {
		case "allow":
			cur.Allow, dropped = dropFrom(cur.Allow)
		case "ask":
			cur.Ask, dropped = dropFrom(cur.Ask)
		case "deny":
			cur.Deny, dropped = dropFrom(cur.Deny)
		default:
			return false, fmt.Errorf("kind must be allow, ask or deny")
		}
		if dropped {
			removed = true
			if err := writeSettings(p, cur); err != nil {
				return false, err
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var dropped bool
	switch kind {
	case "allow":
		s.p.Allow, dropped = dropFrom(s.p.Allow)
	case "ask":
		s.p.Ask, dropped = dropFrom(s.p.Ask)
	case "deny":
		s.p.Deny, dropped = dropFrom(s.p.Deny)
	}
	return removed || dropped, nil
}

// SetKindScoped moves one rule between allow/ask/deny (issue #72, the
// panel's edit action). Persisted rules keep their file(s); a session
// rule switched away from "allow" becomes a persisted rule of the new
// kind (session rules can only allow).
func (s *PermSet) SetKindScoped(source, fromKind, toKind, rule, root, home string) error {
	if fromKind == toKind {
		return nil
	}
	if source == "session" {
		s.RemoveSessionRule(rule)
		return s.Persist(toKind, rule, "user", root, home)
	}
	// Persisted: move the rule within whichever settings file(s) hold it,
	// so an edit never silently changes its scope.
	found := false
	for _, path := range []string{UserSettingsPath(home), WorkspaceSettingsPath(root)} {
		if _, err := os.Stat(path); err != nil {
			continue
		}
		cur, err := readSettings(path)
		if err != nil {
			return err
		}
		var from *[]string
		switch fromKind {
		case "allow":
			from = &cur.Allow
		case "ask":
			from = &cur.Ask
		case "deny":
			from = &cur.Deny
		default:
			return fmt.Errorf("kind must be allow, ask or deny")
		}
		present := false
		kept := (*from)[:0]
		for _, r := range *from {
			if r == rule {
				present = true
				continue
			}
			kept = append(kept, r)
		}
		if !present {
			continue
		}
		*from = kept
		if err := addRule(&cur, toKind, rule); err != nil {
			return err
		}
		if err := writeSettings(path, cur); err != nil {
			return err
		}
		found = true
	}
	if !found {
		return fmt.Errorf("no such %s rule %q", fromKind, rule)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var liveFrom *[]string
	switch fromKind {
	case "allow":
		liveFrom = &s.p.Allow
	case "ask":
		liveFrom = &s.p.Ask
	case "deny":
		liveFrom = &s.p.Deny
	}
	kept := (*liveFrom)[:0]
	for _, r := range *liveFrom {
		if r != rule {
			kept = append(kept, r)
		}
	}
	*liveFrom = kept
	return addRule(&s.p, toKind, rule)
}
