package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOllamaNativeToolCall(t *testing.T) {
	var sawTools bool
	mux := http.NewServeMux()
	mux.HandleFunc("/api/chat", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sawTools = strings.Contains(string(body), `"write_file"`)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"message": map[string]any{
				"role":    "assistant",
				"content": "",
				"tool_calls": []any{map[string]any{
					"function": map[string]any{
						"name":      "write_file",
						"arguments": map[string]any{"path": "add.go", "content": "package add"},
					},
				}},
			},
			"prompt_eval_count": 42, "eval_count": 7,
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := &OllamaClient{BaseURL: srv.URL + "/v1", Model: "qwen2.5:0.5b"}
	resp, err := c.Complete(context.Background(), Request{
		System:   "sys",
		Messages: []Message{{Role: "user", Content: "fix it", Images: []Image{{MediaType: "image/png", DataB64: "QUJD"}}}},
		Tools:    []ToolSchema{{Name: "write_file", Description: "w", Parameters: json.RawMessage(`{"type":"object"}`)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !sawTools {
		t.Fatal("request did not include tools")
	}
	if len(resp.ToolCalls) != 1 || resp.ToolCalls[0].Name != "write_file" {
		t.Fatalf("tool calls: %+v", resp.ToolCalls)
	}
	if !strings.Contains(string(resp.ToolCalls[0].Args), "add.go") {
		t.Fatalf("args: %s", resp.ToolCalls[0].Args)
	}
	if resp.Usage.TokensIn != 42 || resp.Usage.TokensOut != 7 {
		t.Fatalf("usage: %+v", resp.Usage)
	}
}

func TestOllamaNativeStream(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/chat", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), `"stream":true`) {
			t.Errorf("stream flag missing: %s", body)
		}
		flusher, _ := w.(http.Flusher)
		for _, line := range []string{
			`{"message":{"content":"Hel"},"done":false}`,
			`{"message":{"content":"lo"},"done":false}`,
			`{"message":{"content":"","tool_calls":[{"function":{"name":"read_file","arguments":{"path":"a.go"}}}]},"done":false}`,
			`{"done":true,"prompt_eval_count":9,"eval_count":3}`,
		} {
			fmt.Fprintln(w, line)
			if flusher != nil {
				flusher.Flush()
			}
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := &OllamaClient{BaseURL: srv.URL, Model: "qwen"}
	var deltas []string
	resp, err := c.CompleteStream(context.Background(), Request{System: "s", Messages: []Message{{Role: "user", Content: "hi"}}}, func(s string) {
		deltas = append(deltas, s)
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Text != "Hello" || strings.Join(deltas, "") != "Hello" {
		t.Fatalf("text=%q deltas=%v", resp.Text, deltas)
	}
	if len(resp.ToolCalls) != 1 || resp.ToolCalls[0].Name != "read_file" || !strings.Contains(string(resp.ToolCalls[0].Args), "a.go") {
		t.Fatalf("tool calls = %+v", resp.ToolCalls)
	}
	if resp.Usage.TokensIn != 9 || resp.Usage.TokensOut != 3 {
		t.Fatalf("usage = %+v", resp.Usage)
	}
	if !resp.Usage.Known {
		t.Fatal("usage from the done chunk must be marked known")
	}
}

func ollamaStreamServer(t *testing.T, lines ...string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flusher, _ := w.(http.Flusher)
		for _, line := range lines {
			fmt.Fprintln(w, line)
			if flusher != nil {
				flusher.Flush()
			}
		}
	}))
}

func TestOllamaStreamErrorFrame(t *testing.T) {
	srv := ollamaStreamServer(t, `{"message":{"content":"par"},"done":false}`, `{"error":"model failed to load"}`)
	defer srv.Close()
	c := &OllamaClient{BaseURL: srv.URL, Model: "qwen"}
	if _, err := c.CompleteStream(context.Background(), Request{}, nil); err == nil || !strings.Contains(err.Error(), "failed to load") {
		t.Fatalf("expected the server error, got %v", err)
	}
}

func TestOllamaStreamTruncated(t *testing.T) {
	srv := ollamaStreamServer(t, `{"message":{"content":"partial"},"done":false}`)
	defer srv.Close()
	c := &OllamaClient{BaseURL: srv.URL, Model: "qwen"}
	if _, err := c.CompleteStream(context.Background(), Request{}, nil); err == nil || !strings.Contains(err.Error(), "done chunk") {
		t.Fatalf("expected a truncated-stream error, got %v", err)
	}
}

func TestOllamaStreamMalformedFrame(t *testing.T) {
	srv := ollamaStreamServer(t, `this is not json`)
	defer srv.Close()
	c := &OllamaClient{BaseURL: srv.URL, Model: "qwen"}
	if _, err := c.CompleteStream(context.Background(), Request{}, nil); err == nil || !strings.Contains(err.Error(), "malformed") {
		t.Fatalf("expected a malformed-frame error, got %v", err)
	}
}
