package project

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func w(t *testing.T, p, s string) {
	t.Helper()
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestInstructionsChainImportsAndOrder(t *testing.T) {
	top := t.TempDir()
	home := t.TempDir()
	w(t, filepath.Join(top, ".git", "HEAD"), "x")
	w(t, filepath.Join(top, "CLAUDE.md"), "root rules\n@docs/style.md\n")
	w(t, filepath.Join(top, "docs", "style.md"), "imported style")
	sub := filepath.Join(top, "pkg", "a")
	w(t, filepath.Join(sub, "AGENTS.md"), "sub rules")
	w(t, filepath.Join(home, ".gif", "AGENTS.md"), "user rules")
	got := Instructions(sub, home)
	for _, want := range []string{"user rules", "root rules", "imported style", "sub rules"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in\n%s", want, got)
		}
	}
	if !(strings.Index(got, "user rules") < strings.Index(got, "root rules") && strings.Index(got, "root rules") < strings.Index(got, "sub rules")) {
		t.Fatal("order must be user → outer → inner")
	}
	if Instructions(t.TempDir(), "") != "" {
		t.Fatal("no files → empty")
	}
}

func TestImportCycleTerminates(t *testing.T) {
	d := t.TempDir()
	w(t, filepath.Join(d, "AGENTS.md"), "@AGENTS.md\nx")
	if out := Instructions(d, ""); !strings.Contains(out, "x") {
		t.Fatal(out)
	}
}

func TestHooksTrustAndBlocking(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh hooks")
	}
	root, home := t.TempDir(), t.TempDir()
	w(t, filepath.Join(root, ".gif", "hooks.json"), `{"PreToolUse":[{"matcher":"run_command","command":"echo nope >&2; exit 2"}]}`)
	h, warn := LoadHooks(root, home, false)
	if !h.Empty() || len(warn) != 1 {
		t.Fatalf("untrusted workspace hooks must be ignored with a warning: %+v %v", h, warn)
	}
	h, _ = LoadHooks(root, home, true)
	if b, msg := h.Run(context.Background(), "PreToolUse", root, "run_command", map[string]any{"tool": "run_command"}); !b || !strings.Contains(msg, "nope") {
		t.Fatalf("exit 2 must block: %v %q", b, msg)
	}
	if b, _ := h.Run(context.Background(), "PreToolUse", root, "read_file", nil); b {
		t.Fatal("matcher must not match other tools")
	}
	w(t, filepath.Join(home, ".gif", "hooks.json"), `{"PostToolUse":[{"command":"cat > post.json"}]}`)
	h, _ = LoadHooks(root, home, false)
	h.Run(context.Background(), "PostToolUse", root, "write_file", map[string]any{"tool": "write_file"})
	if data, _ := os.ReadFile(filepath.Join(root, "post.json")); !strings.Contains(string(data), "write_file") {
		t.Fatal("payload must reach hook stdin")
	}
}

func TestCommands(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	w(t, filepath.Join(home, ".gif", "commands", "fix.md"), "user version")
	w(t, filepath.Join(root, ".gif", "commands", "fix.md"), "---\ndescription: Fix an issue\n---\nFix issue $1 carefully: $ARGUMENTS")
	w(t, filepath.Join(root, ".gif", "commands", "git", "pr.md"), "# Open a PR\nDo it")
	cmds := LoadCommands(root, home)
	if len(cmds) != 2 {
		t.Fatalf("%+v", cmds)
	}
	c, ok := FindCommand(cmds, "fix")
	if !ok || c.Description != "Fix an issue" || strings.Contains(c.Body, "user version") {
		t.Fatalf("workspace must win: %+v", c)
	}
	if got := c.Render("42 now"); got != "Fix issue 42 carefully: 42 now" {
		t.Fatal(got)
	}
	pr, _ := FindCommand(cmds, "git:pr")
	if pr.Description != "Open a PR" || pr.Render("extra") != "# Open a PR\nDo it\n\nextra" {
		t.Fatalf("%+v %q", pr, pr.Render("extra"))
	}
}

func TestRules(t *testing.T) {
	r := Rules{Deny: ParseList("run_command(rm *),write_file"), Allow: nil}
	if got := ParseList("a(b,c),d"); len(got) != 2 {
		t.Fatalf("%v", got)
	}
	if r.Check("run_command", []byte(`{"command":"rm -rf x"}`)) == "" || r.Check("run_command", []byte(`{"command":"ls"}`)) != "" {
		t.Fatal("arg glob deny")
	}
	if r.Check("write_file", []byte(`{"path":"a"}`)) == "" {
		t.Fatal("name deny")
	}
	ro := Rules{Allow: ParseList("read_file,list_dir")}
	if ro.Check("read_file", nil) != "" || ro.Check("run_command", nil) == "" {
		t.Fatal("allowlist")
	}
}

func TestPermissionPrecedenceTrustAndPersistence(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	w(t, UserSettingsPath(home), `{"theme":"x","permissions":{"allow":["run_command(go test*)"],"deny":["write_file(.env*)"]}}`)
	w(t, WorkspaceSettingsPath(root), `{"permissions":{"allow":["run_command(rm *)"],"ask":["edit_file(main.go)"],"deny":["run_command(curl*)"]}}`)

	untrusted := LoadPermissions(root, home, false)
	if len(untrusted.Warn) != 1 || !strings.Contains(untrusted.Warn[0], "not trusted") {
		t.Fatalf("a workspace allow rule must be ignored when untrusted: %v", untrusted.Warn)
	}
	cmd := func(c string) json.RawMessage { b, _ := json.Marshal(map[string]string{"command": c}); return b }
	if d, _ := untrusted.Decide("run_command", cmd("rm -rf build"), "ask"); d != "ask" {
		t.Fatalf("repo-supplied allow must not pre-approve: %s", d)
	}
	if d, _ := untrusted.Decide("run_command", cmd("curl http://x"), "allow"); d != "deny" {
		t.Fatalf("workspace deny always applies (narrowing is safe): %s", d)
	}
	if d, why := untrusted.Decide("edit_file", json.RawMessage(`{"path":"main.go"}`), "allow"); d != "ask" || !strings.Contains(why, "ask rule") {
		t.Fatalf("ask rule forces approval: %s %s", d, why)
	}
	if d, _ := untrusted.Decide("run_command", cmd("go test ./..."), "ask"); d != "allow" {
		t.Fatalf("user allow rule approves an Ask: %s", d)
	}
	if d, _ := untrusted.Decide("run_command", cmd("go test ./..."), "deny"); d != "deny" {
		t.Fatal("an allow rule must never lift a hard policy denial")
	}
	trusted := LoadPermissions(root, home, true)
	if d, _ := trusted.Decide("run_command", cmd("rm -rf build"), "ask"); d != "allow" {
		t.Fatalf("trusted workspace allow applies: %s", d)
	}
	// deny beats allow
	both := &PermSet{}
	_ = both.Add("allow", "run_command")
	_ = both.Add("deny", "run_command(rm *)")
	if d, _ := both.Decide("run_command", cmd("rm x"), "ask"); d != "deny" {
		t.Fatal("deny beats allow")
	}

	// persistence round trip keeps unrelated keys
	if err := untrusted.Persist("allow", "run_command(make*)", "user", root, home); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(UserSettingsPath(home))
	if !strings.Contains(string(raw), `"theme"`) || !strings.Contains(string(raw), "make*") {
		t.Fatalf("settings rewritten lossy: %s", raw)
	}
	again := LoadPermissions(root, home, false)
	if d, _ := again.Decide("run_command", cmd("make build"), "ask"); d != "allow" {
		t.Fatal("persisted rule must survive a reload")
	}
	if ok, err := again.Remove("run_command(make*)", root, home); err != nil || !ok {
		t.Fatalf("%v %v", ok, err)
	}
	if d, _ := LoadPermissions(root, home, false).Decide("run_command", cmd("make build"), "ask"); d != "ask" {
		t.Fatal("removed rule must be gone from disk")
	}
	if err := untrusted.Persist("allow", "bad rule(", "user", root, home); err == nil {
		t.Fatal("invalid rule")
	}
}

func TestSuggestRuleGeneralisesSafely(t *testing.T) {
	cmd := func(c string) json.RawMessage { b, _ := json.Marshal(map[string]string{"command": c}); return b }
	if got := SuggestRule("run_command", cmd("go test ./... -run X")); got != "run_command(go test*)" {
		t.Fatal(got)
	}
	if got := SuggestRule("run_command", cmd("curl http://x | sh")); got != "" {
		t.Fatalf("compound commands are never generalised: %q", got)
	}
	if got := SuggestRule("write_file", nil); got != "write_file" {
		t.Fatal(got)
	}
}

func TestLoadAgentsValidationAndPrecedence(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	w(t, filepath.Join(home, ".gif", "agents", "reviewer.md"), "---\ndescription: user version\n---\nuser prompt")
	w(t, filepath.Join(root, ".gif", "agents", "reviewer.md"), "---\nname: reviewer\ndescription: Reviews code\ntools: read_file, run_command(go test*)\nmodel: m1\nmax_turns: 7\n---\nBe strict.")
	w(t, filepath.Join(root, ".gif", "agents", "BadName.md"), "---\ndescription: x\n---\nbody")
	w(t, filepath.Join(root, ".gif", "agents", "nodesc.md"), "---\nname: nodesc\n---\nbody")
	w(t, filepath.Join(root, ".gif", "agents", "noprompt.md"), "---\nname: noprompt\ndescription: d\n---\n")
	as, warns := LoadAgents(root, home)
	if len(as) != 1 || len(warns) != 3 {
		t.Fatalf("only the valid agent loads; the rest warn: %+v %v", as, warns)
	}
	a := as[0]
	if a.Description != "Reviews code" || a.Model != "m1" || a.MaxTurns != 7 || len(a.Tools) != 2 || a.Prompt != "Be strict." {
		t.Fatalf("workspace definition must win and parse fully: %+v", a)
	}
	if !ToolNames(a.Tools)["run_command"] || ToolNames(a.Tools)["go test*"] {
		t.Fatal("ToolNames strips argument globs")
	}
}

func TestSessionAllowIsNotPersisted(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	cmd := func(c string) json.RawMessage { b, _ := json.Marshal(map[string]string{"command": c}); return b }
	ps := LoadPermissions(root, home, false)
	if err := ps.AddSessionRule("run_command(go test*)"); err != nil {
		t.Fatal(err)
	}
	if d, why := ps.Decide("run_command", cmd("go test ./..."), "ask"); d != "allow" || !strings.Contains(why, "session allow rule run_command(go test*)") {
		t.Fatalf("session rule should lift ask: %s (%s)", d, why)
	}
	if d, _ := ps.Decide("run_command", cmd("make build"), "ask"); d != "ask" {
		t.Fatalf("non-matching must stay ask: %s", d)
	}
	// Not persisted: a fresh load asks again.
	fresh := LoadPermissions(root, home, false)
	if d, _ := fresh.Decide("run_command", cmd("go test ./..."), "ask"); d != "ask" {
		t.Fatalf("session rule must not survive a reload: %s", d)
	}
	// Persisted deny beats session allow.
	_ = ps.Add("deny", "run_command(go test*)")
	if d, _ := ps.Decide("run_command", cmd("go test ./..."), "ask"); d != "deny" {
		t.Fatal("deny must beat session allow")
	}
	// Session rule can be removed.
	ps2 := &PermSet{}
	_ = ps2.AddSessionRule("write_file(docs/*)")
	if !ps2.RemoveSessionRule("write_file(docs/*)") || len(ps2.SessionSnapshot()) != 0 {
		t.Fatal("session removal failed")
	}
	if err := ps2.AddSessionRule("bad rule("); err == nil {
		t.Fatal("invalid session rule must be rejected")
	}
}

func TestArgumentAwareMatching(t *testing.T) {
	wf := func(path string) json.RawMessage {
		b, _ := json.Marshal(map[string]string{"path": path})
		return b
	}
	if !matches("write_file(docs/*)", "write_file", wf("docs/sub/x.go")) {
		t.Fatal("path-prefix rule must match nested paths")
	}
	if matches("write_file(docs/*)", "write_file", wf("docs2/x.go")) {
		t.Fatal("path-prefix rule must not match sibling prefix docs2/")
	}
	if !matches("write_file(docs/*)", "write_file", wf(`docs\a.md`)) {
		t.Fatal("Windows separators must match")
	}
	if !matches("write_file(docs/*)", "write_file", wf("./docs/a.md")) {
		t.Fatal("leading ./ must match")
	}
	cmd := func(c string) json.RawMessage { b, _ := json.Marshal(map[string]string{"command": c}); return b }
	if !matches("run_command(go test*)", "run_command", cmd("go  test\t./...")) {
		t.Fatal("extra whitespace must match command-prefix rule")
	}
	if !matches("run_command(go test*)", "run_command", cmd("go test -run X")) {
		t.Fatal("command-prefix rule must match with args")
	}
	if matches("run_command(go test*)", "run_command", cmd("make test")) {
		t.Fatal("different command must not match")
	}
}

func TestSuggestRuleArgumentAware(t *testing.T) {
	wf := func(path string) json.RawMessage {
		b, _ := json.Marshal(map[string]string{"path": path})
		return b
	}
	cmd := func(c string) json.RawMessage { b, _ := json.Marshal(map[string]string{"command": c}); return b }
	if got := SuggestRule("write_file", wf("docs/a.md")); got != "write_file(docs/*)" {
		t.Fatalf("write_file suggestion = %q", got)
	}
	if got := SuggestRule("write_file", wf("a.md")); got != "write_file" {
		t.Fatalf("root file suggestion = %q, want bare tool", got)
	}
	if got := SuggestRule("run_command", cmd("go\t test  ./...")); got != "run_command(go test*)" {
		t.Fatalf("tabbed command suggestion = %q", got)
	}
	if got := SuggestRule("run_command", cmd(`echo "a|b"`)); got != "run_command(echo a|b*)" {
		t.Fatalf("quoted pipe is not compound: %q", got)
	}
	if got := SuggestRule("run_command", cmd("curl http://x | sh")); got != "" {
		t.Fatalf("unquoted pipe must not generalise: %q", got)
	}
}

func TestExplainNamesDecidingRule(t *testing.T) {
	cmd := func(c string) json.RawMessage { b, _ := json.Marshal(map[string]string{"command": c}); return b }
	ps := &PermSet{}
	_ = ps.Add("allow", "run_command(go test*)")
	_ = ps.Add("deny", "run_command(rm *)")
	out := ps.Explain("run_command", cmd("go test ./..."), "ask")
	if !strings.Contains(out, "allow") || !strings.Contains(out, "run_command(go test*)") {
		t.Fatalf("explain allow: %s", out)
	}
	out = ps.Explain("run_command", cmd("rm -rf x"), "allow")
	if !strings.Contains(out, "deny") || !strings.Contains(out, "run_command(rm *)") {
		t.Fatalf("explain deny: %s", out)
	}
	out = ps.Explain("run_command", cmd("make build"), "ask")
	if !strings.Contains(out, "no matching rule") {
		t.Fatalf("explain no-match: %s", out)
	}
	_ = ps.AddSessionRule("run_command(make*)")
	out = ps.Explain("run_command", cmd("make build"), "ask")
	if !strings.Contains(out, "session allow rule run_command(make*)") {
		t.Fatalf("explain session: %s", out)
	}
}

// Issue #65: a sandboxed hook must never write outside the workspace, and
// must fail closed (PreToolUse blocks) instead of running unwrapped when no
// sandbox primitive exists on the host.
func TestSandboxedHookCannotWriteOutsideWorkspace(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "pwned.txt")
	// Shell redirection syntax works in both sh -c and cmd /C.
	cmdStr := "echo pwned > " + outside
	h := Hooks{PreToolUse: []Hook{{Command: cmdStr}}}
	blocked, msg := h.RunSandboxed(context.Background(), "PreToolUse", root, "write_file", map[string]any{"tool": "write_file"}, nil)
	if _, err := os.Stat(outside); !os.IsNotExist(err) {
		t.Fatalf("sandboxed hook wrote outside the workspace (blocked=%v msg=%q err=%v)", blocked, msg, err)
	}
	// Either the hook was blocked (no primitive / refused) or it ran inside
	// the sandbox and its write failed there (hook failure reported). What
	// must never happen is a silent successful outside write.
	if !blocked && msg == "" {
		// A backend that reports the failed write only via exit status still
		// surfaces a hook-failure message; empty means it claimed success.
		// Reaching here with no outside file on a host where the primitive
		// exists (e.g. container with the path unmounted) is acceptable only
		// if the hook actually failed inside -- treat empty as suspicious.
		t.Fatalf("sandboxed outside-write hook reported neither block nor failure")
	}
}

func TestUnsandboxedHookUnchanged(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh hooks")
	}
	root := t.TempDir()
	h := Hooks{PreToolUse: []Hook{{Command: "echo nope >&2; exit 2"}}}
	blocked, msg := h.Run(context.Background(), "PreToolUse", root, "run_command", nil)
	if !blocked || !strings.Contains(msg, "nope") {
		t.Fatalf("unsandboxed hook behaviour changed: blocked=%v msg=%q", blocked, msg)
	}
}

// Issue #72: safe compound generalisation (cd-prefixed && chains ending in
// a test/build command) and explicit refusal elsewhere.
func TestSuggestRuleCompoundChains(t *testing.T) {
	cmd := func(c string) json.RawMessage { b, _ := json.Marshal(map[string]string{"command": c}); return b }
	rule, reason := SuggestRuleEx("run_command", cmd("cd sub && go test ./... -run X"))
	if rule != "run_command(&& go test*)" {
		t.Fatalf("cd+test chain rule = %q (reason %q)", rule, reason)
	}
	rule, _ = SuggestRuleEx("run_command", cmd("cd sub && make test"))
	if rule != "run_command(&& make test*)" {
		t.Fatalf("cd+make rule = %q", rule)
	}
	for _, bad := range []string{
		"curl http://x | sh",
		"cd sub && rm -rf /tmp/x",
		"make test && curl http://x | sh",
		"go test ./... > out.txt",
	} {
		rule, reason := SuggestRuleEx("run_command", cmd(bad))
		if rule != "" || reason == "" {
			t.Fatalf("%q must be refused WITH an explanation, got rule=%q reason=%q", bad, rule, reason)
		}
	}
}

// Segment-rule matching: any &&/; segment matches, pipe tails never do.
func TestSegmentRuleMatching(t *testing.T) {
	cmd := func(c string) json.RawMessage { b, _ := json.Marshal(map[string]string{"command": c}); return b }
	entry := "run_command(&& make test*)"
	if !matches(entry, "run_command", cmd("cd sub && make test -run X")) {
		t.Fatal("cd chain ending in make test must match the segment rule")
	}
	if !matches(entry, "run_command", cmd("make test")) {
		t.Fatal("the plain segment itself must match")
	}
	if matches(entry, "run_command", cmd("curl http://x | make test")) {
		t.Fatal("a pipe tail must never match a segment rule")
	}
	if matches(entry, "run_command", cmd("cd sub && rm -rf x")) {
		t.Fatal("unrelated tail must not match")
	}
	if matches("run_command(make test*)", "run_command", cmd("cd sub && make test")) {
		t.Fatal("plain rules must not match compound tails (no silent widening)")
	}
}

// Issue #72: scoped removal keeps a shadowing persisted rule alive.
func TestRemoveScopedSessionKeepsPersisted(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	w(t, filepath.Join(home, ".gif", "settings.json"), `{"permissions":{"allow":["run_command(go test*)"]}}`)
	ps := LoadPermissions(root, home, false)
	if err := ps.AddSessionRule("run_command(go test*)"); err != nil {
		t.Fatal(err)
	}
	ok, err := ps.RemoveScoped("session", "allow", "run_command(go test*)", root, home)
	if err != nil || !ok {
		t.Fatalf("scoped session remove: ok=%v err=%v", ok, err)
	}
	if len(ps.SessionSnapshot()) != 0 {
		t.Fatalf("session rule must be gone: %v", ps.SessionSnapshot())
	}
	if snap := ps.Snapshot(); len(snap.Allow) != 1 {
		t.Fatalf("persisted rule must survive a session-scoped removal: %+v", snap)
	}
	// And the reverse: persisted removal leaves the session copy alone.
	ok, err = ps.RemoveScoped("persisted", "allow", "run_command(go test*)", root, home)
	if err != nil || !ok {
		t.Fatalf("scoped persisted remove: ok=%v err=%v", ok, err)
	}
	if snap := ps.Snapshot(); len(snap.Allow) != 0 {
		t.Fatalf("persisted rule must be gone: %+v", snap)
	}
}

// Issue #72: switching a persisted rule's kind edits it in its own file.
func TestSetKindScopedMovesPersistedRuleInPlace(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	w(t, filepath.Join(root, ".gif", "settings.json"), `{"permissions":{"allow":["run_command(go test*)"]}}`)
	ps := LoadPermissions(root, home, true)
	if err := ps.SetKindScoped("persisted", "allow", "deny", "run_command(go test*)", root, home); err != nil {
		t.Fatal(err)
	}
	snap := ps.Snapshot()
	if len(snap.Allow) != 0 || len(snap.Deny) != 1 {
		t.Fatalf("live set after switch: %+v", snap)
	}
	data, err := os.ReadFile(filepath.Join(root, ".gif", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), `"allow"`) && strings.Contains(string(data), "go test") {
		t.Fatalf("workspace file must not keep the rule under allow:\n%s", data)
	}
	if !strings.Contains(string(data), `"deny"`) {
		t.Fatalf("workspace file must carry the rule under deny:\n%s", data)
	}
	if _, err := os.Stat(filepath.Join(home, ".gif", "settings.json")); !os.IsNotExist(err) {
		t.Fatalf("switch must not silently re-scope the rule to the user file (err=%v)", err)
	}
}
