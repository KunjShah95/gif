package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func payloadMap(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// Pi --thinking parity (Batch C): each provider maps the level onto its
// native knob, clamped; unset/off omits the knob entirely.
func TestThinkingProviderMapping(t *testing.T) {
	// OpenAI-compatible: reasoning_effort clamped to low|medium|high.
	hc := &HTTPClient{Model: "m"}
	body, err := hc.payload(Request{ReasoningEffort: "xhigh"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := payloadMap(t, body)["reasoning_effort"]; got != "high" {
		t.Fatalf("xhigh must clamp to high, got %v", got)
	}
	body, _ = hc.payload(Request{}, false)
	if _, ok := payloadMap(t, body)["reasoning_effort"]; ok {
		t.Fatal("unset thinking must omit reasoning_effort")
	}
	body, _ = hc.payload(Request{ReasoningEffort: "off"}, false)
	if _, ok := payloadMap(t, body)["reasoning_effort"]; ok {
		t.Fatal("thinking=off must omit reasoning_effort")
	}

	// Anthropic: thinking budget + max_tokens raised above the budget.
	ac := &AnthropicClient{Model: "claude-sonnet-4-5"}
	raw, err := ac.payload(Request{ReasoningEffort: "medium"}, false)
	if err != nil {
		t.Fatal(err)
	}
	m := payloadMap(t, raw)
	thinking, _ := m["thinking"].(map[string]any)
	if thinking == nil || thinking["budget_tokens"].(float64) != 4096 {
		t.Fatalf("anthropic thinking = %v, want budget 4096", m["thinking"])
	}
	if mt, _ := m["max_tokens"].(float64); mt <= 4096 {
		t.Fatalf("max_tokens (%v) must exceed thinking budget", mt)
	}

	// Ollama: think=true only for high/xhigh/max.
	oc := &OllamaClient{Model: "m"}
	raw, err = oc.payload(Request{ReasoningEffort: "high"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := payloadMap(t, raw)["think"]; got != true {
		t.Fatalf("ollama high must set think=true, got %v", got)
	}
	raw, _ = oc.payload(Request{ReasoningEffort: "low"}, false)
	if _, ok := payloadMap(t, raw)["think"]; ok {
		t.Fatal("ollama low must omit think")
	}
}

func TestValidThinkingLevel(t *testing.T) {
	for _, ok := range []string{"", "off", "minimal", "low", "medium", "high", "xhigh", "max", "HIGH"} {
		if !ValidThinkingLevel(ok) {
			t.Errorf("%q must be valid", ok)
		}
	}
	for _, bad := range []string{"turbo", "5", "on"} {
		if ValidThinkingLevel(bad) {
			t.Errorf("%q must be invalid", bad)
		}
	}
}

func TestAnthropicAdaptiveEffort(t *testing.T) {
	for model, want := range map[string]bool{
		"claude-opus-5-5": true, "claude-sonnet-4-6": true, "claude-opus-4-8": true, "claude-fable-5-2": true,
		"claude-sonnet-4-5": false, "claude-haiku-4-5-20251001": false, "claude-3-7-sonnet-latest": false, "claude-opus-4-1": false, "x": false,
	} {
		if anthropicAdaptive(model) != want {
			t.Errorf("adaptive(%q) != %v", model, want)
		}
	}
	ac := &AnthropicClient{Model: "claude-opus-5-5"}
	m := payloadMap(t, mustPayload(t, ac, "minimal"))
	if oc, _ := m["output_config"].(map[string]any); oc["effort"] != "low" {
		t.Fatalf("effort = %v", m["output_config"])
	}
	if th, _ := m["thinking"].(map[string]any); th["type"] != "adaptive" || th["budget_tokens"] != nil {
		t.Fatalf("thinking must be adaptive without budget: %v", m["thinking"])
	}
	if m := payloadMap(t, mustPayload(t, &AnthropicClient{Model: "claude-sonnet-4-6"}, "xhigh")); m["output_config"].(map[string]any)["effort"] != "high" {
		t.Fatal("4.6 has no xhigh: clamp to high")
	}
	if m := payloadMap(t, mustPayload(t, ac, "off")); m["output_config"] != nil || m["thinking"] != nil {
		t.Fatal("off leaves the provider default")
	}
	hc := &HTTPClient{Model: "m", Provider: "openrouter"}
	raw, _ := hc.payload(Request{ReasoningEffort: "high"}, false)
	b := payloadMap(t, raw)
	if r, _ := b["reasoning"].(map[string]any); r["effort"] != "high" || b["temperature"] != nil {
		t.Fatalf("openrouter body = %v", b)
	}
}

func mustPayload(t *testing.T, c *AnthropicClient, level string) []byte {
	t.Helper()
	raw, err := c.payload(Request{Messages: []Message{{Role: "user", Content: "x"}}, ReasoningEffort: level}, false)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestAnthropicThinkingBlocksRoundTrip(t *testing.T) {
	_, c := anthropicServer(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		_, _ = w.Write([]byte(`{"content":[
		  {"type":"thinking","thinking":"plan","signature":"sig1"},
		  {"type":"redacted_thinking","data":"enc"},
		  {"type":"tool_use","id":"toolu_1","name":"read_file","input":{"path":"a.go"}}],
		 "usage":{"input_tokens":1,"output_tokens":1}}`))
	})
	resp, err := c.Complete(context.Background(), Request{Messages: []Message{{Role: "user", Content: "go"}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Reasoning) != 2 || !strings.Contains(string(resp.Reasoning[0]), `"sig1"`) {
		t.Fatalf("reasoning = %s", resp.Reasoning)
	}
	hist := []Message{
		{Role: "user", Content: "go"},
		{Role: "assistant", ToolCalls: resp.ToolCalls, Reasoning: resp.Reasoning},
		{Role: "tool", ToolCallID: "toolu_1", Content: "pkg"},
	}
	wire := anthropicMessages(hist)
	blocks := wire[1].Content
	if len(blocks) != 3 || blocks[0]["type"] != "thinking" || blocks[0]["signature"] != "sig1" || blocks[1]["type"] != "redacted_thinking" || blocks[2]["type"] != "tool_use" {
		t.Fatalf("assistant replay must lead with thinking blocks unchanged: %v", blocks)
	}
}

func TestAnthropicStreamCapturesThinking(t *testing.T) {
	_, c := anthropicServer(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, ev := range []string{
			`data: {"type":"message_start","message":{"usage":{"input_tokens":1}}}`,
			`data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`,
			`data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"step "}}`,
			`data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"two"}}`,
			`data: {"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"SIG"}}`,
			`data: {"type":"content_block_start","index":1,"content_block":{"type":"redacted_thinking","data":"ENC"}}`,
			`data: {"type":"content_block_start","index":2,"content_block":{"type":"text","text":""}}`,
			`data: {"type":"content_block_delta","index":2,"delta":{"type":"text_delta","text":"done"}}`,
			`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}`,
		} {
			fmt.Fprint(w, ev+"\n\n")
		}
	})
	resp, err := c.CompleteStream(context.Background(), Request{Messages: []Message{{Role: "user", Content: "go"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Text != "done" || len(resp.Reasoning) != 2 {
		t.Fatalf("resp = %+v", resp)
	}
	var b0, b1 map[string]any
	_ = json.Unmarshal(resp.Reasoning[0], &b0)
	_ = json.Unmarshal(resp.Reasoning[1], &b1)
	if b0["thinking"] != "step two" || b0["signature"] != "SIG" || b1["data"] != "ENC" {
		t.Fatalf("blocks = %v %v", b0, b1)
	}
}
