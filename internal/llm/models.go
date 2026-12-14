package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

// ListModels queries an OpenAI-compatible GET /models endpoint
// (OpenAI, OpenRouter, Ollama /v1, LM Studio, Groq, ...).
func ListModels(ctx context.Context, providerName string) ([]string, error) {
	c, p, err := ResolveClient(providerName, "")
	if err != nil {
		return nil, err
	}
	base := strings.TrimRight(c.BaseURL, "/") + "/models"
	var out []string
	seen := map[string]bool{}
	afterID := ""
	for page := 0; page < 10; page++ {
		url := base
		if p.Name == "anthropic" {
			url += "?limit=1000"
			if afterID != "" {
				url += "&after_id=" + afterID
			}
		}
		req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
		if err != nil {
			return nil, err
		}
		if c.APIKey != "" {
			req.Header.Set("Authorization", "Bearer "+c.APIKey)
		}
		if p.Name == "anthropic" && c.APIKey != "" {
			// Anthropic's native auth; sent alongside Bearer for the compat layer.
			req.Header.Set("x-api-key", c.APIKey)
			req.Header.Set("anthropic-version", "2023-06-01")
		}
		for k, v := range c.Headers {
			req.Header.Set(k, v)
		}
		resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
		if err != nil {
			return nil, fmt.Errorf("list models from %s (%s): %w", p.Label, url, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 {
			msg := fmt.Sprintf("list models from %s: http %d: %s", p.Label, resp.StatusCode, capStr(string(body), 300))
			// Google and xAI answer a bad key with HTTP 400, not 401.
			if resp.StatusCode == 401 || resp.StatusCode == 403 ||
				(resp.StatusCode == 400 && badKeyBody.MatchString(string(body))) {
				src := KeySource(p)
				if src == "" {
					src = "no key configured"
				}
				msg += fmt.Sprintf(" (key from: %s; fix with /connect or `gif auth login -provider %s`)", src, p.Name)
			}
			return nil, fmt.Errorf("%s", msg)
		}
		var parsed struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
			HasMore bool   `json:"has_more"`
			LastID  string `json:"last_id"`
		}
		if err := json.Unmarshal(body, &parsed); err != nil {
			return nil, fmt.Errorf("decode models from %s: %w", p.Label, err)
		}
		for _, m := range parsed.Data {
			id := normalizeModelID(p, m.ID)
			if id != "" && !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
		if p.Name != "anthropic" || !parsed.HasMore || parsed.LastID == "" {
			break
		}
		afterID = parsed.LastID
	}
	return out, nil
}

var badKeyBody = regexp.MustCompile(`(?i)api[ _-]?key`)

// normalizeModelID strips vendor prefixes that don't work as a -model value
// (Gemini's OpenAI-compat list returns "models/gemini-...").
func normalizeModelID(p Provider, id string) string {
	id = strings.TrimSpace(id)
	if p.Name == "google" {
		id = strings.TrimPrefix(id, "models/")
	}
	return id
}

// OllamaModels lists locally installed models via Ollama's native /api/tags.
// base is the compat base (…/11434/v1); the native root is derived from it.
func OllamaModels(ctx context.Context, base string) ([]string, error) {
	p, native, err := ollamaBases(base)
	if err != nil {
		return nil, err
	}
	_ = p
	req, err := http.NewRequestWithContext(ctx, "GET", native+"/api/tags", nil)
	if err != nil {
		return nil, err
	}
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("ollama at %s unreachable (is `ollama serve` running?): %w", native, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("ollama tags http %d: %s", resp.StatusCode, capStr(string(body), 300))
	}
	var parsed struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	var out []string
	for _, m := range parsed.Models {
		out = append(out, m.Name)
	}
	return out, nil
}

// ListModelsFor lists models for a provider, using the native API for Ollama.
func ListModelsFor(ctx context.Context, providerName string) ([]string, error) {
	p, ok := Lookup(providerName)
	if providerName == "" {
		providerName = os.Getenv("GIF_PROVIDER")
		p, ok = Lookup(providerName)
	}
	if ok && p.Name == "ollama" {
		c, _, err := ResolveClient("ollama", "")
		if err != nil {
			return nil, err
		}
		return OllamaModels(ctx, c.BaseURL)
	}
	return ListModels(ctx, providerName)
}

// ResolveChatClient returns the best chat client for a provider: native
// /api/chat for Ollama (reliable local tool calling), OpenAI-compatible
// HTTP for everything else.
func ResolveChatClient(providerName, model string) (Client, Provider, error) {
	return ResolveChatClientWithBase(providerName, model, "")
}

// ResolveChatClientWithBase is ResolveChatClient with an endpoint override.
func ResolveChatClientWithBase(providerName, model, baseOverride string) (Client, Provider, error) {
	c, p, err := ResolveClientWithBase(providerName, model, baseOverride)
	if err != nil {
		return nil, p, err
	}
	if p.Name == "ollama" {
		return &OllamaClient{BaseURL: c.BaseURL, Model: model}, p, nil
	}
	// Anthropic's own endpoint: use the native Messages API (prompt caching,
	// exact tool-call semantics). A redirected base URL (LiteLLM, a gateway)
	// speaks the OpenAI format, so it keeps the compatible client, as does
	// GIF_ANTHROPIC_COMPAT=1.
	if p.Name == "anthropic" && c.APIKey != "" && os.Getenv("GIF_ANTHROPIC_COMPAT") == "" &&
		strings.TrimRight(c.BaseURL, "/") == strings.TrimRight(p.BaseURL, "/") {
		return &AnthropicClient{BaseURL: c.BaseURL, APIKey: c.APIKey, Model: model}, p, nil
	}
	return c, p, nil
}

// PullOllamaModel downloads a model (`ollama pull` equivalent, non-streaming).
func PullOllamaModel(ctx context.Context, base, model string) error {
	_, native, err := ollamaBases(base)
	if err != nil {
		return err
	}
	payload, _ := json.Marshal(map[string]any{"name": model, "stream": false})
	req, err := http.NewRequestWithContext(ctx, "POST", native+"/api/pull", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("ollama pull %s: %w", model, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		return fmt.Errorf("ollama pull %s http %d: %s", model, resp.StatusCode, capStr(string(body), 300))
	}
	return nil
}

// ollamaBases derives (compatBase, nativeBase) from any form of the address:
// "localhost:11434", "http://host:11434", "http://host:11434/v1", OLLAMA_HOST.
func ollamaBases(input string) (compat string, native string, err error) {
	s := strings.TrimSpace(input)
	if s == "" {
		s = "http://localhost:11434"
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	s = strings.TrimRight(s, "/")
	native = strings.TrimSuffix(s, "/v1")
	compat = native + "/v1"
	return compat, native, nil
}
