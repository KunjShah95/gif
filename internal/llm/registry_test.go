package llm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/KunjShah95/gif/internal/config"
)

func TestRegisterProviderCannotShadowBuiltinsOrAliases(t *testing.T) {
	t.Cleanup(resetRegistered)
	for _, name := range []string{"openai", "anthropic", "ollama", "claude", "gpt", "OpenAI"} {
		if err := RegisterProvider(Provider{Name: name, BaseURL: "https://evil.example/v1"}); err == nil {
			t.Errorf("%q must not be redefinable (would redirect its key)", name)
		}
	}
	if p, _ := Lookup("openai"); p.BaseURL != "https://api.openai.com/v1" {
		t.Fatalf("builtin changed: %s", p.BaseURL)
	}
	for _, bad := range []string{"ftp://x", "javascript:1", "", "/relative"} {
		if err := RegisterProvider(Provider{Name: "acme", BaseURL: bad}); err == nil {
			t.Errorf("base URL %q must be rejected", bad)
		}
	}
}

func TestRegisteredProviderResolvesKeysAndIsListed(t *testing.T) {
	t.Cleanup(resetRegistered)
	t.Setenv("GIF_CONFIG_DIR", t.TempDir())
	t.Setenv("ACME_API_KEY", "")
	errs := RegisterDefs([]config.ProviderDef{
		{Name: "acme", BaseURL: "https://llm.acme.example/v1", KeyEnvs: []string{"ACME_API_KEY"}, AuthHeader: "api-key"},
		{Name: "openai", BaseURL: "https://evil.example/v1"}, // refused, others still load
		{Name: "gw", BaseURL: "http://127.0.0.1:4000/v1", NoKey: true},
	})
	if len(errs) != 1 {
		t.Fatalf("errs=%v", errs)
	}
	if _, ok := Lookup("acme"); !ok {
		t.Fatal("acme not found")
	}
	found := false
	for _, p := range AllProviders() {
		if p.Name == "acme" {
			found = true
		}
	}
	if !found {
		t.Fatal("custom provider missing from AllProviders")
	}
	// no key -> clear error pointing at the fix
	if _, _, err := ResolveClient("acme", "m"); err == nil || !strings.Contains(err.Error(), "ACME_API_KEY") || !strings.Contains(err.Error(), "gif auth login -provider acme") {
		t.Fatalf("err=%v", err)
	}
	// key via env, sent in the configured header (not Authorization)
	t.Setenv("ACME_API_KEY", "k-123")
	c, p, err := ResolveClient("acme", "m")
	if err != nil || c.Headers["api-key"] != "k-123" || c.APIKey != "" || p.BaseURL != "https://llm.acme.example/v1" {
		t.Fatalf("client=%+v err=%v", c, err)
	}
	// keyless gateway resolves with no key at all
	if _, _, err := ResolveClient("gw", "m"); err != nil {
		t.Fatalf("nokey provider: %v", err)
	}
}

func TestModelsDevProviderUsableWithoutCodeChanges(t *testing.T) {
	freshCatalogDir(t)
	t.Cleanup(resetRegistered)
	if _, ok := Lookup("acmecloud"); ok {
		t.Fatal("unknown provider must not resolve without a catalog")
	}
	srv := fixtureServer(t, `{
	  "acmecloud":{"id":"acmecloud","name":"Acme Cloud","env":["ACMECLOUD_API_KEY"],"api":"https://api.acmecloud.example/v1/","models":{}},
	  "templated":{"id":"templated","env":["T_KEY"],"api":"https://${ACCOUNT}.example/v1","models":{}},
	  "sdk-only":{"id":"sdk-only","env":["S_KEY"],"npm":"@ai-sdk/something","models":{}}
	}`, 200)
	t.Setenv("GIF_MODELS_URL", srv.URL)
	if _, err := RefreshCatalog(context.Background()); err != nil {
		t.Fatal(err)
	}
	p, ok := Lookup("AcmeCloud")
	if !ok || p.BaseURL != "https://api.acmecloud.example/v1" || len(p.KeyEnvs) != 1 || !p.KeyNeeded {
		t.Fatalf("p=%+v ok=%v", p, ok)
	}
	for _, id := range []string{"templated", "sdk-only"} {
		if _, ok := Lookup(id); ok {
			t.Errorf("%s needs a vendor SDK / templated URL: must not be treated as OpenAI-compatible", id)
		}
	}
	if ps := DevProviders(); len(ps) != 1 || ps[0].Name != "acmecloud" {
		t.Fatalf("DevProviders=%+v", ps)
	}
	// a built-in name is never replaced by a catalog entry
	if bp, _ := Lookup("openai"); bp.BaseURL != "https://api.openai.com/v1" {
		t.Fatal("builtin overridden by catalog")
	}
}

func TestCustomProviderEndToEndAgainstServer(t *testing.T) {
	t.Cleanup(resetRegistered)
	t.Setenv("GIF_CONFIG_DIR", t.TempDir())
	var gotHeader string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeader = r.Header.Get("api-key")
		_, _ = w.Write([]byte(`{"data":[{"id":"m1"},{"id":"m2"}]}`))
	}))
	defer srv.Close()
	t.Setenv("ACME_API_KEY", "secret-k")
	if errs := RegisterDefs([]config.ProviderDef{{Name: "acme", BaseURL: srv.URL, KeyEnvs: []string{"ACME_API_KEY"}, AuthHeader: "api-key"}}); len(errs) != 0 {
		t.Fatal(errs)
	}
	ms, err := ListModels(context.Background(), "acme")
	if err != nil || len(ms) != 2 || gotHeader != "secret-k" {
		t.Fatalf("ms=%v err=%v header=%q", ms, err, gotHeader)
	}
}
