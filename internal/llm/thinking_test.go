package llm

import (
	"encoding/json"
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
