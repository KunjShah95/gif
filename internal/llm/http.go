package llm

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// HTTPClient is an OpenAI-compatible chat-completions client. It works with
// OpenAI, DeepSeek, Qwen (compatible-mode), GLM and most other providers via
// BaseURL — the provider-agnostic seam in doc 04.
type HTTPClient struct {
	BaseURL  string // e.g. https://api.openai.com/v1  (no trailing slash needed)
	APIKey   string
	Model    string
	Provider string            // canonical provider name (catalog cost lookups)
	Headers  map[string]string // extra headers (e.g. OpenRouter X-Title)
	Client   *http.Client
}

// promptChars is the rough size of a request, for token estimation.
func promptChars(req Request) int {
	n := len(req.System)
	for _, m := range req.Messages {
		n += len(m.Content) + len(m.Images)*4000
	}
	return n
}

// applyCost fills Usage.CostUSD from catalog pricing for this provider/model.
func (c *HTTPClient) applyCost(u *Usage) {
	if info, ok := CatalogLookup(c.Provider, c.Model); ok {
		u.CostUSD = float64(u.TokensIn)/1e6*info.CostIn + float64(u.TokensOut)/1e6*info.CostOut
	}
}

type oaToolCall struct {
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// payload builds the OpenAI-compatible request body. stream=true asks for
// SSE chunks and is only used by CompleteStream.
func (c *HTTPClient) payload(req Request, stream bool) ([]byte, error) {
	// Messages with images use OpenAI content-parts format:
	// [{type:text,...},{type:image_url,image_url:{url:data:...}}]
	messages := []map[string]any{{"role": "system", "content": req.System}}
	for _, m := range req.Messages {
		if len(m.Images) == 0 {
			messages = append(messages, map[string]any{"role": m.Role, "content": m.Content})
			continue
		}
		parts := []any{map[string]any{"type": "text", "text": m.Content}}
		for _, im := range m.Images {
			parts = append(parts, map[string]any{
				"type":      "image_url",
				"image_url": map[string]any{"url": im.DataURI()},
			})
		}
		messages = append(messages, map[string]any{"role": m.Role, "content": parts})
	}
	var tools []map[string]any
	for _, t := range req.Tools {
		tools = append(tools, map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        t.Name,
				"description": t.Description,
				"parameters":  t.Parameters,
			},
		})
	}
	body := map[string]any{
		"model": c.Model, "messages": messages, "temperature": 0,
	}
	if len(tools) > 0 {
		body["tools"] = tools
	}
	if key := cacheKey(c.Provider, req.System); key != "" {
		body["prompt_cache_key"] = key
	}
	if stream {
		body["stream"] = true
		// Ask for the final usage frame: without it a streamed turn reports
		// zero cost and a -max-usd budget can never trip.
		body["stream_options"] = map[string]any{"include_usage": true}
	}
	return json.Marshal(body)
}

// post sends one chat-completions request and returns the live response.
func (c *HTTPClient) post(ctx context.Context, payload []byte) (*http.Response, error) {
	url := strings.TrimRight(c.BaseURL, "/") + "/chat/completions"
	hctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	httpReq, err := http.NewRequestWithContext(hctx, "POST", url, bytes.NewReader(payload))
	if err != nil {
		cancel()
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if c.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	for k, v := range c.Headers {
		httpReq.Header.Set(k, v)
	}
	hc := c.Client
	if hc == nil {
		hc = &http.Client{}
	}
	resp, err := hc.Do(httpReq)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("llm request: %w", err)
	}
	// The timeout context must outlive the body; close it when the body does.
	resp.Body = &cancelOnClose{ReadCloser: resp.Body, cancel: cancel}
	return resp, nil
}

type cancelOnClose struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (c *cancelOnClose) Close() error {
	err := c.ReadCloser.Close()
	c.cancel()
	return err
}

func (c *HTTPClient) Complete(ctx context.Context, req Request) (Response, error) {
	if c.Model == "" {
		return Response{}, fmt.Errorf("llm: no model configured (set GIF_LLM_MODEL)")
	}
	payload, err := c.payload(req, false)
	if err != nil {
		return Response{}, err
	}
	resp, err := c.post(ctx, payload)
	if err != nil {
		return Response{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		return Response{}, fmt.Errorf("llm http %d: %s", resp.StatusCode, capStr(string(raw), 500))
	}
	var parsed struct {
		Choices []struct {
			Message struct {
				Content   string       `json:"content"`
				ToolCalls []oaToolCall `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
		Usage oaUsage `json:"usage"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return Response{}, fmt.Errorf("llm decode: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return Response{}, fmt.Errorf("llm: empty choices")
	}
	m := parsed.Choices[0].Message
	out := Response{
		Text: m.Content,
		Usage: Usage{
			TokensIn:  parsed.Usage.PromptTokens,
			TokensOut: parsed.Usage.CompletionTokens,
			CachedIn:  parsed.Usage.cached(),
		},
	}
	out.Usage.Known = out.Usage.TokensIn > 0 || out.Usage.TokensOut > 0
	if !out.Usage.Known {
		out.Usage = estimateUsage(promptChars(req), len(out.Text))
	}
	c.applyCost(&out.Usage)
	for _, tc := range m.ToolCalls {
		out.ToolCalls = append(out.ToolCalls, ToolCall{
			Name: tc.Function.Name, Args: json.RawMessage(tc.Function.Arguments),
		})
	}
	return out, nil
}

// CompleteStream is the SSE variant: onDelta receives each content fragment
// as it arrives (for the TUI transcript) while the full Response is returned
// at the end, with tool calls reassembled from their deltas.
func (c *HTTPClient) CompleteStream(ctx context.Context, req Request, onDelta func(string)) (Response, error) {
	if c.Model == "" {
		return Response{}, fmt.Errorf("llm: no model configured (set GIF_LLM_MODEL)")
	}
	payload, err := c.payload(req, true)
	if err != nil {
		return Response{}, err
	}
	resp, err := c.post(ctx, payload)
	if err != nil {
		return Response{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		raw, _ := io.ReadAll(resp.Body)
		// Some providers reject streaming (or stream_options) with a 4xx.
		// Fall back to a buffered completion instead of failing the run.
		if resp.StatusCode == 400 || resp.StatusCode == 422 {
			if out, cerr := c.Complete(ctx, req); cerr == nil {
				if out.Text != "" && onDelta != nil {
					onDelta(out.Text)
				}
				return out, nil
			}
		}
		return Response{}, fmt.Errorf("llm http %d: %s", resp.StatusCode, capStr(string(raw), 500))
	}

	var text strings.Builder
	type agg struct{ name, args strings.Builder }
	calls := map[int]*agg{}
	var order []int
	var usage Usage
	usageKnown := false

	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, ":") || strings.HasPrefix(line, "event:") || strings.HasPrefix(line, "id:") {
			continue
		}
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue
		}
		data = strings.TrimSpace(data)
		if data == "[DONE]" {
			break
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content   string `json:"content"`
					ToolCalls []struct {
						Index    int `json:"index"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
			Usage *oaUsage `json:"usage"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue // ignore keep-alives and provider-specific frames
		}
		if chunk.Usage != nil {
			usage = Usage{TokensIn: chunk.Usage.PromptTokens, TokensOut: chunk.Usage.CompletionTokens, CachedIn: chunk.Usage.cached()}
			usageKnown = true
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		d := chunk.Choices[0].Delta
		if d.Content != "" {
			text.WriteString(d.Content)
			if onDelta != nil {
				onDelta(d.Content)
			}
		}
		for _, tc := range d.ToolCalls {
			a := calls[tc.Index]
			if a == nil {
				a = &agg{}
				calls[tc.Index] = a
				order = append(order, tc.Index)
			}
			a.name.WriteString(tc.Function.Name)
			a.args.WriteString(tc.Function.Arguments)
		}
	}
	if err := sc.Err(); err != nil {
		return Response{}, fmt.Errorf("llm stream: %w", err)
	}
	out := Response{Text: text.String(), Usage: usage}
	if usageKnown {
		out.Usage.Known = true
	} else {
		// No usage frame: estimate so a cost budget still bounds the run.
		outChars := len(out.Text)
		for _, idx := range order {
			outChars += calls[idx].args.Len()
		}
		out.Usage = estimateUsage(promptChars(req), outChars)
	}
	c.applyCost(&out.Usage)
	for _, idx := range order {
		a := calls[idx]
		out.ToolCalls = append(out.ToolCalls, ToolCall{Name: a.name.String(), Args: json.RawMessage(a.args.String())})
	}
	return out, nil
}

func capStr(s string, n int) string {
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}

// cacheKey is the prompt-cache routing hint for providers that document one.
// Requests that share a system prompt get the same key, so the provider can
// serve the stable prefix (system + tool schemas + early history) from cache.
// Only providers known to accept the field get it: strict OpenAI-compatible
// servers reject unknown parameters.
func cacheKey(provider, system string) string {
	if provider != "openai" || system == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(system))
	return "gif-" + hex.EncodeToString(sum[:8])
}

// oaUsage covers the cache-hit fields OpenAI-compatible providers report:
// OpenAI prompt_tokens_details.cached_tokens, DeepSeek prompt_cache_hit_tokens,
// and Anthropic-style cache_read_input_tokens (some gateways).
type oaUsage struct {
	PromptTokens        int `json:"prompt_tokens"`
	CompletionTokens    int `json:"completion_tokens"`
	PromptCacheHit      int `json:"prompt_cache_hit_tokens"`
	CacheReadInput      int `json:"cache_read_input_tokens"`
	PromptTokensDetails struct {
		CachedTokens int `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
}

func (u oaUsage) cached() int {
	switch {
	case u.PromptTokensDetails.CachedTokens > 0:
		return u.PromptTokensDetails.CachedTokens
	case u.PromptCacheHit > 0:
		return u.PromptCacheHit
	}
	return u.CacheReadInput
}
