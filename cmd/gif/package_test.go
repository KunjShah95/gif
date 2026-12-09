package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/KunjShah95/gif/internal/pack"
	"github.com/KunjShah95/gif/internal/project"
)

func TestPackageLifecycleFeedsCommandsHooksAndMCP(t *testing.T) {
	src, ws := t.TempDir(), t.TempDir()
	put := func(rel, body string) {
		p := filepath.Join(src, rel)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("gif-package.json", `{"name":"acme-ship","version":"0.3.0","description":"ship helpers","skills":["skills/ship-it"],"commands":["commands/ship.md"],"hooks":"hooks.json","mcp_servers":[{"name":"shipper","command":"shipper-mcp"}]}`)
	put("skills/ship-it/SKILL.md", "---\nname: ship-it\ndescription: ship the release\nversion: 1\n---\n1. tag and push\n")
	put("commands/ship.md", "Ship version $1 now")
	put("hooks.json", `{"PreToolUse":[{"matcher":"run_command","command":"exit 0"}]}`)

	if err := cmdPackage([]string{"-workspace", ws, "validate", src}); err != nil {
		t.Fatal(err)
	}
	if err := cmdPackage([]string{"-workspace", ws, "install", src}); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	cmds := project.LoadCommands(ws, home)
	c, ok := project.FindCommand(cmds, "acme-ship:ship")
	if !ok || c.Render("1.2") != "Ship version 1.2 now" {
		t.Fatalf("package command not exposed: %+v", cmds)
	}
	// workspace-package hooks and MCP servers need trust
	if hk, _ := project.LoadHooks(ws, home, false); !hk.Empty() {
		t.Fatal("untrusted workspace package hooks must not load")
	}
	if hk, _ := project.LoadHooks(ws, home, true); hk.Empty() {
		t.Fatal("trusted workspace package hooks must load")
	}
	if got := packageMCP(ws, home, false); len(got) != 0 {
		t.Fatalf("untrusted workspace must not spawn package MCP servers: %+v", got)
	}
	if got := packageMCP(ws, home, true); len(got) != 1 || got[0].Name != "shipper" {
		t.Fatalf("%+v", got)
	}
	if err := cmdPackage([]string{"-workspace", ws, "cost"}); err != nil {
		t.Fatal(err)
	}
	if err := cmdPackage([]string{"-workspace", ws, "remove", "acme-ship"}); err != nil {
		t.Fatal(err)
	}
	if len(pack.List(ws)) != 0 {
		t.Fatal("not removed")
	}
	if err := cmdPackage([]string{"-workspace", ws, "install", t.TempDir()}); err == nil {
		t.Fatal("a directory without a manifest must be rejected")
	}
}
