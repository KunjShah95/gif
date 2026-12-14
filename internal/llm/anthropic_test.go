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

func asMap(t *testing.T, v any) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("not an object: %#v", v)
	}
	return m
}

func TestAnthropicMessagesGroupsToolResultsAndRepairs(t *testing.T) {
	msgs := []Message{
		{Role: "user", Content: "fix it"},
		{Role: "assistant", Content: "reading", ToolCalls: []ToolCall{
			{ID: "c1", Name: "read_file", Args: json.RawMessage(`{"path":"a.go"}`)},
			{ID: "c2", Name: "list_dir"}, // nil args -> {}
			{ID: "dropped", Name: "x"},   // no result -> must be dropped
		}},
		{Role: "tool", Content: "file a", ToolCallID: "c1"},
		{Role: "tool", Content: "dir", ToolCallID: "c2"},
		{Role: "tool", Content: "stale orphan"}, // no matching call: user text
		{Role: "user", Content: "also do this"}, // merges into the same user turn
	}
	out := anthropicMessages(msgs)
	if len(out) != 3 || out[0].Role != "user" || out[1].Role != "assistant" || out[2].Role != "user" {
		t.Fatalf("roles wrong: %+v", out)
	}
	var uses []string
	for _, b := range out[1].Content {
		if b["type"] == "tool_use" {
			uses = append(uses, b["id"].(string))
		}
	}
	if len(uses) != 2 || uses[0] != "c1" || uses[1] != "c2" {
		t.Fatalf("tool_use ids=%v (dropped call must not appear)", uses)
	}
	last := out[2].Content
	if last[0]["type"] != "tool_result" || last[1]["type"] != "tool_result" || last[0]["tool_use_id"] != "c1" {
		t.Fatalf("tool_result blocks must lead the user turn: %+v", last)
	}
	if last[2]["type"] != "text" || last[2]["text"] != "stale orphan" || last[3]["text"] != "also do this" {
		t.Fatalf("orphan/user text lost or misplaced: %+v", last)
	}
}

func TestAnthropicMessagesAlwaysStartsWithUser(t *testing.T) {
	out := anthropicMessages([]Message{{Role: "assistant", Content: "hi"}})
	if out[0].Role != "user" || len(out) != 2 {
		t.Fatalf("%+v", out)
	}
	if out := anthropicMessages(nil); len(out) != 1 || out[0].Role != "user" {
		t.Fatalf("empty history: %+v", out)
	}
}

func TestAnthropicPayloadShapeAndCacheBreakpoints(t *testing.T) {
	c := &AnthropicClient{Model: "claude-sonnet-4-5"}
	t.Setenv("GIF_MAX_TOKENS", "")
	raw, err := c.payload(Request{
		System:   "sys prompt",
		Messages: []Message{{Role: "user", Content: "task", Images: []Image{{MediaType: "image/png", DataB64: "QUJD"}}}},
		Tools: []ToolSchema{
			{Name: "a", Description: "da", Parameters: json.RawMessage(`{"type":"object","properties":{"x":{"type":"string"}}}`)},
			{Name: "b", Description: "db"}, // empty schema -> valid object schema
		},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	_ = json.Unmarshal(raw, &body)
	if body["stream"] != true || body["model"] != "claude-sonnet-4-5" || body["max_tokens"].(float64) < 1 {
		t.Fatalf("body=%v", body)
	}
	sys := asMap(t, body["system"].([]any)[0])
	if sys["text"] != "sys prompt" || asMap(t, sys["cache_control"])["type"] != "ephemeral" {
		t.Fatalf("system cache breakpoint missing: %v", sys)
	}
	tools := body["tools"].([]any)
	if _, has := asMap(t, tools[0])["cache_control"]; has {
		t.Fatal("only the LAST tool carries the breakpoint")
	}
	if asMap(t, tools[1])["cache_control"] == nil || asMap(t, asMap(t, tools[1])["input_schema"])["type"] != "object" {
		t.Fatalf("last tool: %v", tools[1])
	}
	msg := asMap(t, body["messages"].([]any)[0])
	blocks := msg["content"].([]any)
	if asMap(t, blocks[0])["type"] != "image" || asMap(t, asMap(t, blocks[0])["source"])["media_type"] != "image/png" {
		t.Fatalf("image block: %v", blocks[0])
	}
	if asMap(t, blocks[len(blocks)-1])["cache_control"] == nil {
		t.Fatal("rolling breakpoint must sit on the newest block")
	}
}

func anthropicServer(t *testing.T, handler func(w http.ResponseWriter, r *http.Request, body map[string]any)) (*httptest.Server, *AnthropicClient) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(b, &body)
		if r.URL.Path != "/v1/messages" || r.Header.Get("x-api-key") != "ak" || r.Header.Get("anthropic-version") != anthropicVersion {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"type":"error","error":{"type":"authentication_error","message":"bad key or path"}}`))
			return
		}
		handler(w, r, body)
	}))
	t.Cleanup(srv.Close)
	return srv, &AnthropicClient{BaseURL: srv.URL + "/v1", APIKey: "ak", Model: "claude-sonnet-4-5"}
}

func TestAnthropicCompleteToolUseAndCacheAwareUsage(t *testing.T) {
	_, c := anthropicServer(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		_, _ = w.Write([]byte(`{"content":[
		  {"type":"text","text":"let me look"},
		  {"type":"tool_use","id":"toolu_1","name":"read_file","input":{"path":"a.go"}}],
		 "usage":{"input_tokens":100,"output_tokens":50,"cache_read_input_tokens":1000,"cache_creation_input_tokens":200}}`))
	})
	resp, err := c.Complete(context.Background(), Request{System: "s", Messages: []Message{{Role: "user", Content: "go"}}})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Text != "let me look" || len(resp.ToolCalls) != 1 || resp.ToolCalls[0].ID != "toolu_1" ||
		string(resp.ToolCalls[0].Args) != `{"path":"a.go"}` {
		t.Fatalf("resp=%+v", resp)
	}
	if resp.Usage.TokensIn != 1300 || resp.Usage.CachedIn != 1000 || resp.Usage.TokensOut != 50 || !resp.Usage.Known {
		t.Fatalf("usage=%+v", resp.Usage)
	}
}

func TestAnthropicStreamReassemblesTextAndToolInput(t *testing.T) {
	_, c := anthropicServer(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		if body["stream"] != true {
			t.Errorf("stream flag missing")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, ev := range []string{
			`event: message_start` + "\n" + `data: {"type":"message_start","message":{"usage":{"input_tokens":10,"cache_read_input_tokens":500}}}`,
			`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hel"}}`,
			`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"lo"}}`,
			`data: {"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"toolu_9","name":"write_file"}}`,
			`data: {"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"path\":\"a"}}`,
			`data: {"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":".go\"}"}}`,
			`data: {"type":"content_block_delta","index":1,"delta":{"type":"thinking_delta","thinking":"ignored"}}`,
			`data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":42}}`,
			`data: {"type":"message_stop"}`,
		} {
			fmt.Fprint(w, ev+"\n\n")
		}
	})
	var got strings.Builder
	resp, err := c.CompleteStream(context.Background(), Request{Messages: []Message{{Role: "user", Content: "go"}}}, func(s string) { got.WriteString(s) })
	if err != nil {
		t.Fatal(err)
	}
	if got.String() != "Hello" || resp.Text != "Hello" {
		t.Fatalf("deltas=%q text=%q", got.String(), resp.Text)
	}
	if len(resp.ToolCalls) != 1 || resp.ToolCalls[0].ID != "toolu_9" || string(resp.ToolCalls[0].Args) != `{"path":"a.go"}` {
		t.Fatalf("tool=%+v", resp.ToolCalls)
	}
	if resp.Usage.TokensIn != 510 || resp.Usage.CachedIn != 500 || resp.Usage.TokensOut != 42 {
		t.Fatalf("usage=%+v", resp.Usage)
	}
}

func TestAnthropicStreamErrorEventAndHTTPErrors(t *testing.T) {
	_, c := anthropicServer(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		fmt.Fprint(w, `data: {"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`+"\n\n")
	})
	if _, err := c.CompleteStream(context.Background(), Request{Messages: []Message{{Role: "user", Content: "x"}}}, nil); err == nil || !strings.Contains(err.Error(), "overloaded_error") {
		t.Fatalf("err=%v", err)
	}
	bad := &AnthropicClient{BaseURL: c.BaseURL, APIKey: "wrong", Model: "m"}
	_, err := bad.Complete(context.Background(), Request{Messages: []Message{{Role: "user", Content: "x"}}})
	if err == nil || !strings.Contains(err.Error(), "llm http 401") || !strings.Contains(err.Error(), "authentication_error") {
		t.Fatalf("err=%v", err)
	}
	// 529 must stay recognisable as transient for the retry loop
	if e := anthropicError(529, []byte(`{"error":{"type":"overloaded_error","message":"x"}}`)); !strings.Contains(e.Error(), "529") {
		t.Fatalf("%v", e)
	}
}

func TestAnthropicRetriesWithLowerMaxTokensOn402(t *testing.T) {
	calls, seen := 0, []float64{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(b, &body)
		seen = append(seen, body["max_tokens"].(float64))
		calls++
		if calls == 1 {
			w.WriteHeader(402)
			_, _ = w.Write([]byte(`{"type":"error","error":{"type":"billing_error","message":"requested up to 16384 tokens, but can only afford 5000"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":1,"output_tokens":1}}`))
	}))
	defer srv.Close()
	c := &AnthropicClient{BaseURL: srv.URL + "/v1", APIKey: "ak", Model: "claude-afford-test"}
	t.Cleanup(func() { affordCaps.Delete(c.BaseURL + "|" + c.Model) })
	resp, err := c.Complete(context.Background(), Request{Messages: []Message{{Role: "user", Content: "x"}}})
	if err != nil || resp.Text != "ok" || calls != 2 {
		t.Fatalf("resp=%+v err=%v calls=%d", resp, err, calls)
	}
	if seen[1] != 4500 || seen[0] <= seen[1] {
		t.Fatalf("max_tokens sequence %v, want a drop to 4500", seen)
	}
	// remembered for the next request
	if _, err := c.Complete(context.Background(), Request{Messages: []Message{{Role: "user", Content: "y"}}}); err != nil {
		t.Fatal(err)
	}
	if seen[len(seen)-1] != 4500 {
		t.Fatalf("cap not remembered: %v", seen)
	}
}

func TestAnthropicCostUsesCacheRates(t *testing.T) {
	c := &AnthropicClient{Model: "claude-3-5-sonnet"} // built-in: $3 in / $15 out per 1M
	u := c.usage(anthUsage{InputTokens: 1_000_000, OutputTokens: 1_000_000, CacheReadTokens: 1_000_000, CacheCreationTokens: 1_000_000})
	// 1M*3 + 1M*0.1*3 + 1M*1.25*3 + 1M*15 = 3 + 0.3 + 3.75 + 15
	if d := u.CostUSD - 22.05; d > 1e-9 || d < -1e-9 {
		t.Fatalf("cost=%v want 22.05", u.CostUSD)
	}
}

func TestResolveChatClientUsesNativeOnlyForAnthropicHost(t *testing.T) {
	t.Setenv("GIF_CONFIG_DIR", t.TempDir())
	t.Setenv("ANTHROPIC_API_KEY", "ak")
	t.Setenv("GIF_LLM_API_KEY", "")
	t.Setenv("GIF_LLM_BASE_URL", "")
	t.Setenv("GIF_ANTHROPIC_COMPAT", "")
	if cl, _, err := ResolveChatClient("anthropic", "claude-x"); err != nil {
		t.Fatal(err)
	} else if _, ok := cl.(*AnthropicClient); !ok {
		t.Fatalf("want native client, got %T", cl)
	}
	t.Setenv("GIF_LLM_BASE_URL", "http://127.0.0.1:4000/v1") // gateway: OpenAI format
	if cl, _, _ := ResolveChatClient("anthropic", "claude-x"); func() bool { _, ok := cl.(*HTTPClient); return !ok }() {
		t.Fatalf("redirected base must keep the compatible client, got %T", cl)
	}
	t.Setenv("GIF_LLM_BASE_URL", "")
	t.Setenv("GIF_ANTHROPIC_COMPAT", "1")
	if cl, _, _ := ResolveChatClient("anthropic", "claude-x"); func() bool { _, ok := cl.(*HTTPClient); return !ok }() {
		t.Fatalf("GIF_ANTHROPIC_COMPAT must force the compatible client, got %T", cl)
	}
}
