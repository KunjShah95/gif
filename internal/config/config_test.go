package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseFullProfile(t *testing.T) {
	text := `# repo profile
provider: deepseek
model: deepseek-chat
base_url: "https://gateway.local/v1"   # local gateway
max_turns: 30
context_tokens: 120000
checker: go test ./...
approve: true
system_append: keep changes small
auto_learn: true
future_key: ignored
`
	cfg, err := Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Provider != "deepseek" || cfg.Model != "deepseek-chat" {
		t.Fatalf("provider/model = %q/%q", cfg.Provider, cfg.Model)
	}
	if cfg.BaseURL != "https://gateway.local/v1" {
		t.Fatalf("base_url = %q (inline comment not stripped?)", cfg.BaseURL)
	}
	if cfg.MaxTurns != 30 || cfg.ContextTokens != 120000 {
		t.Fatalf("numbers = %d/%d", cfg.MaxTurns, cfg.ContextTokens)
	}
	if !cfg.Approve || cfg.Checker != "go test ./..." || cfg.SystemAppend != "keep changes small" || !cfg.AutoLearn {
		t.Fatalf("unexpected config: %+v", cfg)
	}
}

func TestParseQuotedAndComments(t *testing.T) {
	cfg, err := Parse("model: 'qwen3.5-coder:latest'\n# full-line comment\nprovider: ollama\n")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Model != "qwen3.5-coder:latest" {
		t.Fatalf("model = %q", cfg.Model)
	}
	if cfg.Provider != "ollama" {
		t.Fatalf("provider = %q", cfg.Provider)
	}
}

func TestParseInvalidNumber(t *testing.T) {
	if _, err := Parse("max_turns: lots\n"); err == nil {
		t.Fatal("expected an error for a non-numeric max_turns")
	}
}

func TestLoadMissingFileIsZero(t *testing.T) {
	cfg, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Provider != "" || cfg.Model != "" || cfg.MaxTurns != 0 || len(cfg.MCPServers) != 0 {
		t.Fatalf("missing gif.yaml should give zero config, got %+v", cfg)
	}
}

func TestLoadFromWorkspace(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte("provider: ollama\nmodel: qwen\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Provider != "ollama" || cfg.Model != "qwen" {
		t.Fatalf("cfg = %+v", cfg)
	}
}

func TestParseMCPServers(t *testing.T) {
	text := `provider: ollama
mcp_servers:
  - filesystem: npx -y "@modelcontextprotocol/server-filesystem" .
  - remote: http://127.0.0.1:8765
checker: go test ./...
`
	cfg, err := Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.MCPServers) != 2 {
		t.Fatalf("servers = %+v", cfg.MCPServers)
	}
	fs := cfg.MCPServers[0]
	if fs.Name != "filesystem" || fs.Command != "npx" || len(fs.Args) != 3 || fs.Args[1] != "@modelcontextprotocol/server-filesystem" {
		t.Fatalf("stdio server = %+v", fs)
	}
	if cfg.MCPServers[1].Name != "remote" || cfg.MCPServers[1].URL != "http://127.0.0.1:8765" {
		t.Fatalf("http server = %+v", cfg.MCPServers[1])
	}
	// A scalar value after mcp_servers is a config error, not silently ignored.
	if _, err := Parse("mcp_servers: nope\n"); err == nil {
		t.Fatal("expected an error for a non-list mcp_servers value")
	}
	if _, err := Parse("mcp_servers:\n  - broken-line\n"); err == nil {
		t.Fatal("expected an error for a malformed item")
	}
}

func TestSplitCommand(t *testing.T) {
	got := splitCommand(`npx -y "my package" --root C:\work\repo`)
	want := []string{"npx", "-y", "my package", "--root", `C:\work\repo`}
	if len(got) != len(want) {
		t.Fatalf("got %v want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}
}

func TestParseWebsearch(t *testing.T) {
	cfg, err := Parse("websearch: DuckDuckGo\n")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Websearch != "duckduckgo" {
		t.Fatalf("websearch = %q", cfg.Websearch)
	}
}

func TestRoleModelKeysParseAndFallback(t *testing.T) {
	cfg, err := Parse("model: main-coder\nplanner_model: strong-planner\nsummarise_model: cheap\nworker_model: qwen3:0.5b\n")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.RoleModel("planner") != "strong-planner" {
		t.Fatalf("planner = %q", cfg.RoleModel("planner"))
	}
	if cfg.RoleModel("summarise") != "cheap" || cfg.RoleModel("reflect") != "cheap" {
		t.Fatalf("summarise/reflect must share the summarise override: %q %q", cfg.RoleModel("summarise"), cfg.RoleModel("reflect"))
	}
	if cfg.RoleModel("worker") != "qwen3:0.5b" {
		t.Fatalf("worker (colon tag) = %q", cfg.RoleModel("worker"))
	}
	cfg2, err := Parse("reflect_model: refl-only\n")
	if err != nil {
		t.Fatal(err)
	}
	if cfg2.RoleModel("reflect") != "refl-only" || cfg2.RoleModel("summarise") != "refl-only" {
		t.Fatalf("reflect override must cover summarise when unset: %q %q", cfg2.RoleModel("reflect"), cfg2.RoleModel("summarise"))
	}
	if cfg2.RoleModel("planner") != "" || cfg2.RoleModel("bogus") != "" {
		t.Fatal("unset/unknown roles must be empty (caller falls back to main model)")
	}
}
