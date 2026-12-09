package config

import (
	"os"
	"strings"
	"testing"
)

func TestAddRemoveMCPServer(t *testing.T) {
	dir := t.TempDir()
	// Creates the file and block.
	if err := AddMCPServer(dir, "fs", `npx -y "@x/server-filesystem" .`); err != nil {
		t.Fatal(err)
	}
	if err := AddMCPServer(dir, "remote", "http://127.0.0.1:8765"); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir)
	if err != nil || len(cfg.MCPServers) != 2 {
		t.Fatalf("load: %v %+v", err, cfg.MCPServers)
	}
	if cfg.MCPServers[0].Name != "fs" || cfg.MCPServers[1].URL != "http://127.0.0.1:8765" {
		t.Fatalf("servers: %+v", cfg.MCPServers)
	}
	// Replace in place, not duplicate.
	if err := AddMCPServer(dir, "fs", "node server.js"); err != nil {
		t.Fatal(err)
	}
	cfg, _ = Load(dir)
	if len(cfg.MCPServers) != 2 {
		t.Fatalf("replace duplicated: %+v", cfg.MCPServers)
	}
	ok, err := RemoveMCPServer(dir, "remote")
	if err != nil || !ok {
		t.Fatalf("remove: %v %v", ok, err)
	}
	if ok, _ = RemoveMCPServer(dir, "remote"); ok {
		t.Fatal("second remove should report false")
	}
	cfg, _ = Load(dir)
	if len(cfg.MCPServers) != 1 || cfg.MCPServers[0].Name != "fs" {
		t.Fatalf("after remove: %+v", cfg.MCPServers)
	}
}

func TestAddMCPServerKeepsOtherSettings(t *testing.T) {
	dir := t.TempDir()
	orig := "provider: ollama\nmodel: qwen\n\n# keep me\nmax_turns: 12\n"
	if err := os.WriteFile(Path(dir), []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := AddMCPServer(dir, "a", "http://localhost:1"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(Path(dir))
	s := string(data)
	for _, want := range []string{"provider: ollama", "# keep me", "max_turns: 12", "mcp_servers:", "  - a: http://localhost:1"} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %q in:\n%s", want, s)
		}
	}
	// Settings after the block survive a remove.
	_ = os.WriteFile(Path(dir), []byte("mcp_servers:\n  - a: http://localhost:1\n  - b: http://localhost:2\nmax_turns: 5\n"), 0o644)
	if ok, err := RemoveMCPServer(dir, "a"); !ok || err != nil {
		t.Fatalf("remove: %v %v", ok, err)
	}
	cfg, err := Load(dir)
	if err != nil || cfg.MaxTurns != 5 || len(cfg.MCPServers) != 1 || cfg.MCPServers[0].Name != "b" {
		t.Fatalf("after remove: %v %+v", err, cfg)
	}
}

func TestAddMCPServerValidates(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range [][2]string{{"bad name", "cmd"}, {"../x", "cmd"}, {"ok", ""}, {"ok", "a\nb"}} {
		if err := AddMCPServer(dir, tc[0], tc[1]); err == nil {
			t.Fatalf("expected error for %q / %q", tc[0], tc[1])
		}
	}
	if _, err := os.Stat(Path(dir)); err == nil {
		t.Fatal("invalid input must not create gif.yaml")
	}
}
