package project

import (
	"context"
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
