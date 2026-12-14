// Package llm defines the provider-agnostic client interface (LLD §2).
// The agent loop depends only on Client, never on a concrete vendor.
package llm

import (
	"context"
	"encoding/json"
	"strings"
)

// Image is an attached picture (TUI paste/drop, -image flag, API callers).
// DataB64 is raw base64 without the data: URI prefix.
type Image struct {
	MediaType string // image/png | image/jpeg | image/gif | image/webp
	DataB64   string
}

func (im Image) DataURI() string {
	mt := im.MediaType
	if mt == "" {
		mt = "image/png"
	}
	return "data:" + mt + ";base64," + im.DataB64
}

type Message struct {
	Role    string // "system" | "user" | "assistant" | "tool"
	Content string
	Images  []Image // vision attachments; providers without vision ignore/error upstream
	// ToolCalls are the calls an assistant message made. ToolCallID links a
	// "tool" message to the call it answers. Strict OpenAI-compatible APIs
	// reject history without them; wireMessages repairs any shape.
	ToolCalls  []ToolCall
	ToolCallID string
	// Reasoning holds provider reasoning blocks (Anthropic thinking /
	// redacted_thinking, raw JSON) from an assistant turn. They are replayed
	// verbatim on later requests, as the API requires; other providers
	// ignore them.
	Reasoning []json.RawMessage
}

type ToolSchema struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

type ToolCall struct {
	ID   string          `json:"id,omitempty"` // provider-assigned (or loop-assigned) call id
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}

type Usage struct {
	TokensIn  int
	TokensOut int
	// CachedIn is the part of TokensIn served from the provider's prefix
	// cache (0 when unreported). Cached reads are billed at a fraction.
	CachedIn int
	CostUSD  float64
	// Known is false when the provider did not report usage and the token
	// counts (and therefore cost) are local estimates.
	Known bool
}

// Estimator approximates token counts from text when a provider omits usage.
func estimateUsage(promptChars, outputChars int) Usage {
	return Usage{TokensIn: promptChars / 4, TokensOut: outputChars / 4}
}

type Request struct {
	System   string // stable prefix — byte-identical across turns (prompt cache)
	Messages []Message
	Tools    []ToolSchema
	// ReasoningEffort is the thinking level (pi --thinking parity):
	// off|minimal|low|medium|high|xhigh|max, "" = provider default.
	// Providers map it to their native knob (reasoning_effort, thinking
	// budget, ollama think) and clamp to what they accept.
	ReasoningEffort string
}

// ValidThinkingLevel reports whether s is an accepted thinking level.
func ValidThinkingLevel(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "off", "minimal", "low", "medium", "high", "xhigh", "max":
		return true
	}
	return false
}

func normalizeThinking(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

// openAIThinking maps a level onto OpenAI-compatible reasoning_effort
// values ("" = omit the field).
func openAIThinking(level string) string {
	switch normalizeThinking(level) {
	case "minimal", "low":
		return "low"
	case "medium":
		return "medium"
	case "high", "xhigh", "max":
		return "high"
	}
	return ""
}

// anthropicThinkingBudget maps a level onto a Messages thinking budget in
// tokens (0 = disabled).
func anthropicThinkingBudget(level string) int {
	switch normalizeThinking(level) {
	case "minimal":
		return 1024
	case "low":
		return 2048
	case "medium":
		return 4096
	case "high":
		return 8192
	case "xhigh":
		return 16384
	case "max":
		return 32768
	}
	return 0
}

type Response struct {
	Text      string
	ToolCalls []ToolCall // empty => model believes it is done (loop must still verify)
	Usage     Usage
	Reasoning []json.RawMessage // raw reasoning blocks to replay (see Message.Reasoning)
}

type Client interface {
	Complete(ctx context.Context, req Request) (Response, error)
}

// StreamingClient is optionally implemented by clients that can deliver
// content fragments as they arrive (SSE). onDelta is called for each text
// fragment; the returned Response is the complete turn.
type StreamingClient interface {
	CompleteStream(ctx context.Context, req Request, onDelta func(string)) (Response, error)
}

// Weights price token classes as in the MiniMax Code report (Eq. 3): cached
// input αc, uncached input 1, output αo. The defaults (0.2, 4) are the
// report's; they approximate typical provider price ratios.
const (
	WeightCached = 0.2
	WeightOutput = 4.0
)

// Weighted is the usage's weighted-token cost τ: the single number to
// minimise at non-inferior quality (cache reads cheap, output expensive).
func (u Usage) Weighted() float64 {
	cached := min(u.CachedIn, u.TokensIn)
	return float64(u.TokensIn-cached) + WeightCached*float64(cached) + WeightOutput*float64(u.TokensOut)
}
