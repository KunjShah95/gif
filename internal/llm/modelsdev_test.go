package llm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

const devFixture = `{
  "openrouter": {"id":"openrouter","env":["OPENROUTER_API_KEY"],"api":"https://openrouter.ai/api/v1","models":{
    "openai/gpt-4o-mini":{"id":"openai/gpt-4o-mini","name":"GPT-4o mini","tool_call":true,"reasoning":false,
      "modalities":{"input":["text","image"]},"limit":{"context":128000,"output":16384},"cost":{"input":0.15,"output":0.6}},
    "acme/brand-new-model":{"id":"acme/brand-new-model","name":"Brand New","tool_call":true,"reasoning":true,
      "modalities":{"input":["text"]},"limit":{"context":500000,"output":64000},"cost":{"input":1.5,"output":7.5}}}},
  "togetherai": {"id":"togetherai","models":{"meta/llama-x":{"id":"meta/llama-x","tool_call":true,"limit":{"context":9000,"output":900},"cost":{"input":0.2,"output":0.2}}}}
}`

func fixtureServer(t *testing.T, body string, status int) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func freshCatalogDir(t *testing.T) {
	t.Helper()
	t.Setenv("GIF_CONFIG_DIR", t.TempDir())
	resetDevCache()
	t.Cleanup(resetDevCache)
}

func TestNoCacheMeansBuiltinOnly(t *testing.T) {
	freshCatalogDir(t)
	if _, ok := devLookup("openrouter", "acme/brand-new-model"); ok {
		t.Fatal("no cache: devLookup must miss")
	}
	if st := CatalogInfo(); !st.Fetched.IsZero() {
		t.Fatalf("status without cache: %+v", st)
	}
}

func TestRefreshThenLookupUsesRealLimitsAndPrices(t *testing.T) {
	freshCatalogDir(t)
	srv := fixtureServer(t, devFixture, 200)
	t.Setenv("GIF_MODELS_URL", srv.URL)
	st, err := RefreshCatalog(context.Background())
	if err != nil || st.Providers != 2 || st.Models != 3 {
		t.Fatalf("st=%+v err=%v", st, err)
	}
	// a model the built-in catalog has never heard of now has price + limits
	info, ok := CatalogLookup("openrouter", "acme/brand-new-model")
	if !ok || info.Context != 500000 || info.CostIn != 1.5 || info.CostOut != 7.5 || !info.Reasoning {
		t.Fatalf("brand-new: %+v ok=%v", info, ok)
	}
	// vision comes from modalities
	if gi, _ := CatalogLookup("openrouter", "openai/gpt-4o-mini"); !gi.Vision || gi.CostIn != 0.15 {
		t.Fatalf("gpt-4o-mini: %+v", gi)
	}
	// gif provider names map to models.dev ids (together -> togetherai)
	if ti, ok := CatalogLookup("together", "meta/llama-x"); !ok || ti.Context != 9000 {
		t.Fatalf("together mapping: %+v ok=%v", ti, ok)
	}
	// a model absent from the cache still falls back to the built-in rules
	if _, ok := CatalogLookup("openai", "gpt-4o"); !ok {
		t.Fatal("fallback to built-in catalog lost")
	}
	// and cost accounting (the -max-usd budget) uses the cached price
	c := &HTTPClient{Provider: "openrouter", Model: "acme/brand-new-model"}
	u := Usage{TokensIn: 1_000_000, TokensOut: 1_000_000}
	c.applyCost(&u)
	if u.CostUSD != 9.0 {
		t.Fatalf("cost=%v want 9.0", u.CostUSD)
	}
}

func TestFailedRefreshKeepsOldCache(t *testing.T) {
	freshCatalogDir(t)
	good := fixtureServer(t, devFixture, 200)
	t.Setenv("GIF_MODELS_URL", good.URL)
	if _, err := RefreshCatalog(context.Background()); err != nil {
		t.Fatal(err)
	}
	for name, srv := range map[string]*httptest.Server{
		"http 500":     fixtureServer(t, "oops", 500),
		"not catalog":  fixtureServer(t, `["not","an","object"]`, 200),
		"empty object": fixtureServer(t, `{}`, 200),
	} {
		t.Setenv("GIF_MODELS_URL", srv.URL)
		if _, err := RefreshCatalog(context.Background()); err == nil {
			t.Fatalf("%s: expected error", name)
		}
		if _, ok := CatalogLookup("openrouter", "acme/brand-new-model"); !ok {
			t.Fatalf("%s: old cache was lost", name)
		}
	}
}

func TestCorruptCacheFallsBackToBuiltins(t *testing.T) {
	freshCatalogDir(t)
	if err := os.WriteFile(CatalogCachePath(), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if info, ok := CatalogLookup("openai", "gpt-4o"); !ok || info.CostIn != 2.50 {
		t.Fatalf("corrupt cache must not break lookups: %+v ok=%v", info, ok)
	}
}
