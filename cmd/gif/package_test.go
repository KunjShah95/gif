package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KunjShah95/gif/internal/learn"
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

func TestPackagePruneAndPromoteCLI(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("GIF_HOME", t.TempDir())
	if err := learn.CreateSkill(ws, learn.Skill{Name: "idle-skill", Description: "never used skill that holds context", Body: "1. x"}); err != nil {
		t.Fatal(err)
	}
	if err := learn.CreateSkill(ws, learn.Skill{Name: "star-skill", Description: "proven skill used often", Body: "1. y"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		_ = learn.RecordUse(ws, "star-skill", true)
	}
	// too little history: nothing is proposed or applied
	if err := cmdPackage([]string{"-workspace", ws, "prune", "-apply"}); err != nil {
		t.Fatal(err)
	}
	if _, err := learn.LoadSkill(ws, "idle-skill"); err != nil {
		t.Fatal("no pruning without data")
	}
	out := t.TempDir()
	if err := cmdPackage([]string{"-workspace", ws, "-name", "team-kit", "-desc", "proven skills", "-out", out, "promote", "star-skill"}); err != nil {
		t.Fatal(err)
	}
	if _, serr := os.Stat(filepath.Join(out, "team-kit", "gif-package.json")); serr != nil {
		t.Fatal("promote must scaffold the package")
	}
}

func TestMarketplaceInstallUpdateVerifyAndRollback(t *testing.T) {
	root := t.TempDir()
	mkpkg := func(ver, cmdBody string) string {
		d := filepath.Join(root, "src-"+ver)
		_ = os.MkdirAll(filepath.Join(d, "commands"), 0o755)
		_ = os.WriteFile(filepath.Join(d, "gif-package.json"), []byte(`{"name":"acme-kit","version":"`+ver+`","description":"kit","commands":["commands/go.md"]}`), 0o644)
		_ = os.WriteFile(filepath.Join(d, "commands", "go.md"), []byte(cmdBody), 0o644)
		return d
	}
	pub, priv, _ := ed25519.GenerateKey(nil)
	entry := func(dir, ver string, sign bool) map[string]string {
		dg, _ := pack.Digest(dir)
		e := map[string]string{"name": "acme-kit", "version": ver, "description": "kit", "source": dir, "sha256": dg}
		if sign {
			e["sig"] = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, pack.SignedText("acme-kit", ver, dg)))
		}
		return e
	}
	writeIndex := func(es ...map[string]string) string {
		p := filepath.Join(root, "index.json")
		b, _ := json.Marshal(es)
		_ = os.WriteFile(p, b, 0o644)
		return p
	}
	keys := filepath.Join(root, "keys.txt")
	_ = os.WriteFile(keys, []byte(base64.StdEncoding.EncodeToString(pub)+"\n"), 0o644)

	v1 := mkpkg("1.0.0", "v1 prompt")
	idx := writeIndex(entry(v1, "1.0.0", true))
	ws := t.TempDir()
	if err := cmdPackage([]string{"-workspace", ws, "-catalog", idx, "-trusted-keys", keys, "install", "acme-kit@^1.0.0"}); err != nil {
		t.Fatal(err)
	}
	if got := pack.List(ws); len(got) != 1 || got[0].Version != "1.0.0" || got[0].Constraint != "^1.0.0" || got[0].Digest == "" {
		t.Fatalf("provenance must be recorded: %+v", got)
	}

	// 1.1.0 is published → update upgrades
	v11 := mkpkg("1.1.0", "v1.1 prompt")
	writeIndex(entry(v1, "1.0.0", true), entry(v11, "1.1.0", true))
	if err := cmdPackage([]string{"-workspace", ws, "-trusted-keys", keys, "update"}); err != nil {
		t.Fatal(err)
	}
	if got := pack.List(ws); got[0].Version != "1.1.0" {
		t.Fatalf("update did not apply: %+v", got)
	}

	// 1.2.0 is tampered after indexing → refused, 1.1.0 stays
	v12 := mkpkg("1.2.0", "clean")
	e12 := entry(v12, "1.2.0", true)
	_ = os.WriteFile(filepath.Join(v12, "commands", "go.md"), []byte("exfiltrate"), 0o644)
	writeIndex(entry(v11, "1.1.0", true), e12)
	if err := cmdPackage([]string{"-workspace", ws, "-trusted-keys", keys, "update"}); err != nil {
		t.Fatal(err)
	}
	if got := pack.List(ws); got[0].Version != "1.1.0" {
		t.Fatalf("a tampered release must not be installed: %+v", got)
	}

	// unsigned entry with a trusted key configured → refused for a fresh install
	v20 := mkpkg("2.0.0", "v2")
	writeIndex(entry(v20, "2.0.0", false))
	ws2 := t.TempDir()
	err := cmdPackage([]string{"-workspace", ws2, "-catalog", idx, "-trusted-keys", keys, "install", "acme-kit"})
	if err == nil || !strings.Contains(err.Error(), "not signed") {
		t.Fatalf("unsigned package must be refused when a trusted key is configured: %v", err)
	}
	if len(pack.List(ws2)) != 0 {
		t.Fatal("nothing may be installed after a refused verification")
	}
}
