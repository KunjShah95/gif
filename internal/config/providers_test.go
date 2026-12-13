package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseProvidersBlock(t *testing.T) {
	cfg, err := Parse(`provider: acme
providers:
  - acme: https://llm.acme.example/v1/ key=ACME_API_KEY,ACME_ALT header=api-key
  - local-gw: http://127.0.0.1:4000/v1 nokey
model: m
`)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Providers) != 2 || cfg.Model != "m" || cfg.Provider != "acme" {
		t.Fatalf("cfg=%+v", cfg)
	}
	a := cfg.Providers[0]
	if a.Name != "acme" || a.BaseURL != "https://llm.acme.example/v1" || a.AuthHeader != "api-key" ||
		len(a.KeyEnvs) != 2 || a.KeyEnvs[1] != "ACME_ALT" || a.NoKey {
		t.Fatalf("acme=%+v", a)
	}
	if b := cfg.Providers[1]; !b.NoKey || b.BaseURL != "http://127.0.0.1:4000/v1" {
		t.Fatalf("gw=%+v", b)
	}
}

func TestParseProvidersRejectsBadEntries(t *testing.T) {
	cases := map[string]string{
		"bad name":        "providers:\n  - Bad_Name: https://x.example/v1\n",
		"no url":          "providers:\n  - acme:\n",
		"not http":        "providers:\n  - acme: ftp://x.example\n",
		"javascript url":  "providers:\n  - acme: javascript:alert(1)\n",
		"unknown option":  "providers:\n  - acme: https://x.example/v1 token=abc\n",
		"inline value":    "providers: acme\n",
		"missing colon":   "providers:\n  - acme\n",
		"name with slash": "providers:\n  - a/b: https://x.example/v1\n",
	}
	for name, text := range cases {
		if _, err := Parse(text); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestProvidersBlockEndsAtNextKey(t *testing.T) {
	cfg, err := Parse("providers:\n  - a: https://a.example/v1 nokey\nmax_turns: 7\n")
	if err != nil || len(cfg.Providers) != 1 || cfg.MaxTurns != 7 {
		t.Fatalf("cfg=%+v err=%v", cfg, err)
	}
}

func TestLoadUserFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GIF_CONFIG_DIR", dir)
	if cfg, err := LoadUser(); err != nil || len(cfg.Providers) != 0 {
		t.Fatalf("missing file must be empty: %+v %v", cfg, err)
	}
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte("providers:\n  - acme: https://a.example/v1 key=K\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadUser()
	if err != nil || len(cfg.Providers) != 1 || !strings.HasPrefix(UserFile(), dir) {
		t.Fatalf("cfg=%+v err=%v file=%s", cfg, err, UserFile())
	}
}
