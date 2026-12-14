package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// OllamaClient talks to Ollama's native /api/chat endpoint. This matters:
// small local models often fail to emit OpenAI-style tool_calls through the
// /v1 compat layer, while Ollama's native chat template handles tool
// formatting reliably (verified live against local models, see doc 15).
type OllamaClient struct {
	BaseURL string // compat base (…/11434/v1) or native (…/11434) — both accepted
	Model   string
}

func (c *OllamaClient) nativeBase() string {
	_, native, err := ollamaBases(c.BaseURL)
	if err != nil {
		return strings.TrimRight(c.BaseURL, "/")
	}
	return native
}

type oaMsg struct {
	Role      string           `json:"role"`
	Content   string           `json:"content"`
	Images    []string         `json:"images,omitempty"`
	ToolCalls []ollamaToolCall `json:"tool_calls,omitempty"`
}

type ollamaToolCall struct {
	Function struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	} `json:"function"`
}

func (c *OllamaClient) payload(req Request, stream bool) ([]byte, error) {
	msgs := []oaMsg{{Role: "system", Content: req.System}}
	for _, m := range req.Messages {
		om := oaMsg{Role: m.Role, Content: m.Content}
		for _, tc := range m.ToolCalls {
			var otc ollamaToolCall
			otc.Function.Name = tc.Name
			otc.Function.Arguments = tc.Args
			if len(otc.Function.Arguments) == 0 || !json.Valid(otc.Function.Arguments) {
				otc.Function.Arguments = json.RawMessage("{}")
			}
			om.ToolCalls = append(om.ToolCalls, otc)
		}
		for _, im := range m.Images {
			om.Images = append(om.Images, im.DataB64)
		}
		msgs = append(msgs, om)
	}
	body := map[string]any{
		"model":    c.Model,
		"messages": msgs,
		"stream":   stream,
		"options":  map[string]any{"temperature": 0},
	}
	if len(req.Tools) > 0 {
		var tools []any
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
		body["tools"] = tools
	}
	if e := normalizeThinking(req.ReasoningEffort); e == "high" || e == "xhigh" || e == "max" {
		body["think"] = true
	}
	return json.Marshal(body)
}

func (c *OllamaClient) post(ctx context.Context, req Request, stream bool) (*http.Response, error) {
	if c.Model == "" {
		return nil, fmt.Errorf("ollama: no model configured (gif models -provider ollama)")
	}
	payload, err := c.payload(req, stream)
	if err != nil {
		return nil, err
	}
	hctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	httpReq, err := http.NewRequestWithContext(hctx, "POST", c.nativeBase()+"/api/chat", bytes.NewReader(payload))
	if err != nil {
		cancel()
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{}).Do(httpReq)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("ollama chat %s: %w (is `ollama serve` running?)", c.nativeBase(), err)
	}
	// Keep the timeout alive for the body, then release it on close.
	resp.Body = &cancelOnClose{ReadCloser: resp.Body, cancel: cancel}
	return resp, nil
}

func (c *OllamaClient) Complete(ctx context.Context, req Request) (Response, error) {
	resp, err := c.post(ctx, req, false)
	if err != nil {
		return Response{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		return Response{}, fmt.Errorf("ollama http %d: %s", resp.StatusCode, capStr(string(raw), 500))
	}
	var parsed struct {
		Message struct {
			Content   string           `json:"content"`
			ToolCalls []ollamaToolCall `json:"tool_calls"`
		} `json:"message"`
		PromptEvalCount int `json:"prompt_eval_count"`
		EvalCount       int `json:"eval_count"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return Response{}, fmt.Errorf("ollama decode: %w", err)
	}
	out := Response{
		Text: parsed.Message.Content,
		Usage: Usage{
			TokensIn:  parsed.PromptEvalCount,
			TokensOut: parsed.EvalCount,
		},
	}
	for _, tc := range parsed.Message.ToolCalls {
		args := tc.Function.Arguments
		if len(args) == 0 {
			args = json.RawMessage(`{}`)
		}
		out.ToolCalls = append(out.ToolCalls, ToolCall{Name: tc.Function.Name, Args: args})
	}
	return out, nil
}

// CompleteStream consumes Ollama's NDJSON stream, forwarding content chunks
// to onDelta and returning the assembled turn (usage from the final chunk).
func (c *OllamaClient) CompleteStream(ctx context.Context, req Request, onDelta func(string)) (Response, error) {
	resp, err := c.post(ctx, req, true)
	if err != nil {
		return Response{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		raw, _ := io.ReadAll(resp.Body)
		return Response{}, fmt.Errorf("ollama http %d: %s", resp.StatusCode, capStr(string(raw), 500))
	}
	var text strings.Builder
	var calls []ToolCall
	var usage Usage
	doneSeen := false
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var chunk struct {
			Message struct {
				Content   string           `json:"content"`
				ToolCalls []ollamaToolCall `json:"tool_calls"`
			} `json:"message"`
			Error           string `json:"error"`
			Done            bool   `json:"done"`
			PromptEvalCount int    `json:"prompt_eval_count"`
			EvalCount       int    `json:"eval_count"`
		}
		if err := json.Unmarshal([]byte(line), &chunk); err != nil {
			return Response{}, fmt.Errorf("ollama stream: malformed frame: %s", capStr(line, 200))
		}
		// Ollama reports mid-stream failures (OOM, model load) as an
		// {"error": "..."} line with HTTP 200.
		if chunk.Error != "" {
			return Response{}, fmt.Errorf("ollama stream: %s", chunk.Error)
		}
		if chunk.Message.Content != "" {
			text.WriteString(chunk.Message.Content)
			if onDelta != nil {
				onDelta(chunk.Message.Content)
			}
		}
		for _, tc := range chunk.Message.ToolCalls {
			args := tc.Function.Arguments
			if len(args) == 0 {
				args = json.RawMessage(`{}`)
			}
			calls = append(calls, ToolCall{Name: tc.Function.Name, Args: args})
		}
		if chunk.Done {
			doneSeen = true
			usage = Usage{TokensIn: chunk.PromptEvalCount, TokensOut: chunk.EvalCount, Known: true}
		}
	}
	if err := sc.Err(); err != nil {
		return Response{}, fmt.Errorf("ollama stream: %w", err)
	}
	if !doneSeen {
		// A clean EOF without the terminal chunk is a truncated reply: do not
		// let the agent act on partial text or half-assembled tool calls.
		return Response{}, fmt.Errorf("ollama stream ended before the done chunk")
	}
	return Response{Text: text.String(), ToolCalls: calls, Usage: usage}, nil
}
