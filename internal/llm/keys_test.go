package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func clearKeyEnv(t *testing.T) {
	t.Helper()
	t.Setenv("GIF_CONFIG_DIR", t.TempDir())
	for _, k := range []string{"GIF_LLM_API_KEY", "GIF_LLM_BASE_URL", "GIF_PROVIDER", "OPENAI_API_KEY", "ANTHROPIC_API_KEY", "GEMINI_API_KEY", "GOOGLE_API_KEY"} {
		t.Setenv(k, "")
	}
}

func TestGlobalKeyScopedToSelectedProvider(t *testing.T) {
	clearKeyEnv(t)
	t.Setenv("GIF_LLM_API_KEY", "global-key")
	t.Setenv("GIF_PROVIDER", "openai")
	op, _ := Lookup("openai")
	an, _ := Lookup("anthropic")
	if providerKey(op) != "global-key" {
		t.Fatal("global key should apply to selected provider")
	}
	if providerKey(an) != "" {
		t.Fatal("global key must not leak to a different provider")
	}
	if KeySource(an) != "" {
		t.Fatalf("KeySource leaked: %q", KeySource(an))
	}
	cu, _ := Lookup("custom")
	if providerKey(cu) != "global-key" {
		t.Fatal("custom should use global key")
	}
}

func TestEnvKeyCleaned(t *testing.T) {
	clearKeyEnv(t)
	t.Setenv("OPENAI_API_KEY", "  sk-x\r\n")
	op, _ := Lookup("openai")
	if providerKey(op) != "sk-x" {
		t.Fatalf("got %q", providerKey(op))
	}
}

func TestMissingKeyErrorMentionsAuthLogin(t *testing.T) {
	clearKeyEnv(t)
	_, _, err := ResolveClient("anthropic", "m")
	if err == nil || !strings.Contains(err.Error(), "gif auth login -provider anthropic") {
		t.Fatalf("err=%v", err)
	}
}

func TestListModelsGoogleStripsPrefixAnd401Hint(t *testing.T) {
	clearKeyEnv(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer gk" {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"error":"bad key"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "models/gemini-2.5-pro"}, {"id": "models/gemini-2.5-pro"}}})
	}))
	defer srv.Close()
	t.Setenv("GIF_LLM_BASE_URL", srv.URL)
	t.Setenv("GEMINI_API_KEY", "bad")
	_, err := ListModels(context.Background(), "google")
	if err == nil || !strings.Contains(err.Error(), "env GEMINI_API_KEY") {
		t.Fatalf("expected 401 hint with key source, got %v", err)
	}
	t.Setenv("GEMINI_API_KEY", "gk")
	ms, err := ListModels(context.Background(), "google")
	if err != nil || len(ms) != 1 || ms[0] != "gemini-2.5-pro" {
		t.Fatalf("ms=%v err=%v", ms, err)
	}
}

func TestListModels400BadKeyGetsHint(t *testing.T) {
	clearKeyEnv(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400) // Google/xAI style
		_, _ = w.Write([]byte(`{"error":{"message":"Please pass a valid API key"}}`))
	}))
	defer srv.Close()
	t.Setenv("GIF_LLM_BASE_URL", srv.URL)
	t.Setenv("GEMINI_API_KEY", "bad")
	_, err := ListModels(context.Background(), "google")
	if err == nil || !strings.Contains(err.Error(), "/connect") {
		t.Fatalf("400 bad-key should carry the /connect hint: %v", err)
	}
	// an unrelated 400 must not claim the key is the problem
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		_, _ = w.Write([]byte(`{"error":"bad request shape"}`))
	}))
	defer srv2.Close()
	t.Setenv("GIF_LLM_BASE_URL", srv2.URL)
	_, err = ListModels(context.Background(), "google")
	if err == nil || strings.Contains(err.Error(), "/connect") {
		t.Fatalf("unrelated 400 must not get key hint: %v", err)
	}
}

func TestListModelsAnthropicHeadersAndPagination(t *testing.T) {
	clearKeyEnv(t)
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("x-api-key") != "ak" || r.Header.Get("anthropic-version") == "" {
			w.WriteHeader(401)
			return
		}
		if r.URL.Query().Get("after_id") == "" {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "claude-a"}}, "has_more": true, "last_id": "claude-a"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "claude-b"}}, "has_more": false})
	}))
	defer srv.Close()
	t.Setenv("GIF_LLM_BASE_URL", srv.URL)
	t.Setenv("ANTHROPIC_API_KEY", "ak")
	ms, err := ListModels(context.Background(), "anthropic")
	if err != nil || len(ms) != 2 || calls != 2 {
		t.Fatalf("ms=%v calls=%d err=%v", ms, calls, err)
	}
}
