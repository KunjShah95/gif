// Package llm defines the provider-agnostic client interface (LLD §2).
// The agent loop depends only on Client, never on a concrete vendor.
package llm

import (
	"context"
	"encoding/json"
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
}

type Response struct {
	Text      string
	ToolCalls []ToolCall // empty => model believes it is done (loop must still verify)
	Usage     Usage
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
