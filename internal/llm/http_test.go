package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCompleteStreamSSE(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path = %s", r.URL.Path)
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["stream"] != true {
			t.Errorf("stream flag missing: %v", body["stream"])
		}
		so, _ := body["stream_options"].(map[string]any)
		if so["include_usage"] != true {
			t.Errorf("stream_options.include_usage missing: %v", body["stream_options"])
		}
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		frames := []string{
			`data: {"choices":[{"delta":{"content":"hel"}}]}`,
			`data: {"choices":[{"delta":{"content":"lo"}}]}`,
			`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"name":"read_file","arguments":"{\"path\":"}}]}}]}`,
			`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"main.go\"}"}}]}}]}`,
			`data: {"choices":[],"usage":{"prompt_tokens":11,"completion_tokens":4}}`,
			`data: [DONE]`,
		}
		for _, f := range frames {
			fmt.Fprintln(w, f)
			if flusher != nil {
				flusher.Flush()
			}
		}
	}))
	defer srv.Close()

	c := &HTTPClient{BaseURL: srv.URL + "/v1", Model: "m"}
	var deltas []string
	resp, err := c.CompleteStream(context.Background(), Request{System: "s", Messages: []Message{{Role: "user", Content: "hi"}}}, func(s string) {
		deltas = append(deltas, s)
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Text != "hello" {
		t.Fatalf("text = %q", resp.Text)
	}
	if strings.Join(deltas, "") != "hello" {
		t.Fatalf("deltas = %v", deltas)
	}
	if len(resp.ToolCalls) != 1 || resp.ToolCalls[0].Name != "read_file" || string(resp.ToolCalls[0].Args) != `{"path":"main.go"}` {
		t.Fatalf("tool calls = %+v", resp.ToolCalls)
	}
	if resp.Usage.TokensIn != 11 || resp.Usage.TokensOut != 4 {
		t.Fatalf("usage = %+v", resp.Usage)
	}
	if !resp.Usage.Known {
		t.Fatal("usage from a real frame must be marked known")
	}
}

// A provider that rejects streaming must fall back to a buffered completion.
func TestCompleteStreamFallsBackOn400(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["stream"] == true {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":"stream not supported"}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"content":"buffered"}}],"usage":{"prompt_tokens":5,"completion_tokens":2}}`)
	}))
	defer srv.Close()

	c := &HTTPClient{BaseURL: srv.URL, Model: "m"}
	var deltas []string
	resp, err := c.CompleteStream(context.Background(), Request{Messages: []Message{{Role: "user", Content: "hi"}}}, func(s string) {
		deltas = append(deltas, s)
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Text != "buffered" || strings.Join(deltas, "") != "buffered" {
		t.Fatalf("text=%q deltas=%v", resp.Text, deltas)
	}
	if !resp.Usage.Known || resp.Usage.TokensIn != 5 {
		t.Fatalf("usage = %+v", resp.Usage)
	}
}

// Without a usage frame the counts are estimated (Known=false), so a cost
// budget can still be enforced.
func TestCompleteStreamEstimatesMissingUsage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"some streamed text"}}]}`)
		fmt.Fprintln(w, `data: [DONE]`)
	}))
	defer srv.Close()

	c := &HTTPClient{BaseURL: srv.URL, Model: "m"}
	resp, err := c.CompleteStream(context.Background(), Request{Messages: []Message{{Role: "user", Content: strings.Repeat("x", 400)}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Usage.Known {
		t.Fatal("missing usage frame must not be marked known")
	}
	if resp.Usage.TokensIn == 0 || resp.Usage.TokensOut == 0 {
		t.Fatalf("expected estimated tokens, got %+v", resp.Usage)
	}
}

func TestCompleteStreamHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		fmt.Fprint(w, `{"error":"bad key"}`)
	}))
	defer srv.Close()
	c := &HTTPClient{BaseURL: srv.URL, Model: "m"}
	if _, err := c.CompleteStream(context.Background(), Request{}, nil); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("expected a 401 error, got %v", err)
	}
}

func TestPromptCacheKeyOnlyForOpenAI(t *testing.T) {
	req := Request{System: "stable system prompt", Messages: []Message{{Role: "user", Content: "hi"}}}
	has := func(provider string) (string, bool) {
		c := &HTTPClient{Provider: provider, Model: "m"}
		raw, err := c.payload(req, false)
		if err != nil {
			t.Fatal(err)
		}
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatal(err)
		}
		k, ok := body["prompt_cache_key"].(string)
		return k, ok
	}
	k1, ok := has("openai")
	if !ok || !strings.HasPrefix(k1, "gif-") {
		t.Fatalf("openai requests should carry a cache key, got %q %v", k1, ok)
	}
	if k2, _ := has("openai"); k1 != k2 {
		t.Fatal("the same system prompt must give the same key")
	}
	for _, p := range []string{"ollama", "groq", "anthropic", ""} {
		if _, ok := has(p); ok {
			t.Fatalf("provider %q must not receive prompt_cache_key", p)
		}
	}
	req.System = "different"
	if k3, _ := has("openai"); k3 == k1 {
		t.Fatal("a different system prompt must change the key")
	}
}
