package llm

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// AnthropicClient speaks Anthropic's native Messages API (POST /v1/messages).
// Anthropic's OpenAI-compatibility layer is documented as a stopgap: it has no
// prompt caching, which is the main cost lever for an agent loop that resends
// a long, stable prefix (tools + system + history) every turn. This client
// marks cache breakpoints on that prefix and prices cached reads/writes at
// their real rates.
//
// Set GIF_ANTHROPIC_COMPAT=1 to use the OpenAI-compatible client instead.
type AnthropicClient struct {
	BaseURL string // https://api.anthropic.com/v1 (no trailing slash needed)
	APIKey  string
	Model   string
	Client  *http.Client
}

const anthropicVersion = "2023-06-01"

type anthBlock = map[string]any

type anthMessage struct {
	Role    string
	Content []anthBlock
}

// anthropicMessages converts gif history to Messages-API turns. Like
// wireMessages it repairs any history shape: tool results are grouped into a
// single user turn directly after the assistant turn that made the calls, a
// call without a result is dropped, an orphan tool message becomes user text,
// and consecutive same-role turns are merged (the API requires alternation).
func anthropicMessages(msgs []Message) []anthMessage {
	var out []anthMessage
	push := func(role string, blocks ...anthBlock) {
		if len(blocks) == 0 {
			return
		}
		if n := len(out); n > 0 && out[n-1].Role == role {
			out[n-1].Content = append(out[n-1].Content, blocks...)
			return
		}
		out = append(out, anthMessage{Role: role, Content: blocks})
	}
	text := func(s string) []anthBlock {
		if strings.TrimSpace(s) == "" {
			return nil
		}
		return []anthBlock{{"type": "text", "text": s}}
	}
	for i := 0; i < len(msgs); i++ {
		m := msgs[i]
		switch {
		case m.Role == "assistant" && len(m.ToolCalls) > 0:
			end := i + 1
			for end < len(msgs) && msgs[end].Role == "tool" {
				end++
			}
			answered := map[string]bool{}
			for _, tm := range msgs[i+1 : end] {
				if tm.ToolCallID != "" {
					answered[tm.ToolCallID] = true
				}
			}
			blocks := append(reasoningBlocks(m.Reasoning), text(m.Content)...)
			keep := map[string]bool{}
			for _, tc := range m.ToolCalls {
				if tc.ID == "" || !answered[tc.ID] || keep[tc.ID] {
					continue
				}
				keep[tc.ID] = true
				input := json.RawMessage(tc.Args)
				if len(input) == 0 || !json.Valid(input) || input[0] != '{' {
					input = json.RawMessage("{}")
				}
				blocks = append(blocks, anthBlock{"type": "tool_use", "id": tc.ID, "name": tc.Name, "input": input})
			}
			push("assistant", blocks...)
			var results, extra []anthBlock
			for _, tm := range msgs[i+1 : end] {
				if keep[tm.ToolCallID] {
					c := tm.Content
					if c == "" {
						c = "(no output)"
					}
					var content any = c
					if len(tm.Images) > 0 {
						parts := []anthBlock{{"type": "text", "text": c}}
						for _, im := range tm.Images {
							parts = append(parts, anthImage(im))
						}
						content = parts
					}
					results = append(results, anthBlock{"type": "tool_result", "tool_use_id": tm.ToolCallID, "content": content})
				} else {
					extra = append(extra, text(tm.Content)...)
				}
			}
			// tool_result blocks must come first in the user turn
			push("user", append(results, extra...)...)
			i = end - 1
		case m.Role == "tool":
			push("user", text(m.Content)...)
		case m.Role == "assistant":
			push("assistant", append(reasoningBlocks(m.Reasoning), text(m.Content)...)...)
		default: // user (and anything unknown) -> user
			var blocks []anthBlock
			for _, im := range m.Images {
				mt := im.MediaType
				if mt == "" {
					mt = "image/png"
				}
				blocks = append(blocks, anthBlock{"type": "image", "source": map[string]any{"type": "base64", "media_type": mt, "data": im.DataB64}})
			}
			blocks = append(blocks, text(m.Content)...)
			push("user", blocks...)
		}
	}
	if len(out) == 0 || out[0].Role != "user" {
		out = append([]anthMessage{{Role: "user", Content: []anthBlock{{"type": "text", "text": "Continue."}}}}, out...)
	}
	return out
}

// maxOutputTokens: Messages requires max_tokens. Use the model's known output
// limit (capped, so a small balance isn't over-reserved), else a safe default.
func (c *AnthropicClient) maxOutputTokens() int {
	n := 8192
	if info, ok := CatalogLookup("anthropic", c.Model); ok && info.Output > 0 {
		n = min(info.Output, 16384)
	}
	if v, err := strconv.Atoi(os.Getenv("GIF_MAX_TOKENS")); err == nil && v > 0 {
		n = v
	}
	if cap, ok := affordCaps.Load(c.BaseURL + "|" + c.Model); ok {
		n = min(n, cap.(int)) // learned from a "can only afford N" reply
	}
	return n
}

func (c *AnthropicClient) payload(req Request, stream bool) ([]byte, error) {
	msgs := anthropicMessages(req.Messages)
	// Rolling cache breakpoint on the newest block: everything before it
	// (tools, system, earlier turns) is served from cache on the next turn.
	if n := len(msgs); n > 0 {
		last := msgs[n-1].Content
		last[len(last)-1] = withCache(last[len(last)-1])
	}
	wire := make([]map[string]any, 0, len(msgs))
	for _, m := range msgs {
		wire = append(wire, map[string]any{"role": m.Role, "content": m.Content})
	}
	maxTokens := c.maxOutputTokens()
	thinkingBudget := 0
	if !anthropicAdaptive(c.Model) {
		thinkingBudget = anthropicThinkingBudget(req.ReasoningEffort)
	}
	if thinkingBudget > 0 && thinkingBudget >= maxTokens {
		maxTokens = thinkingBudget + 1024 // Messages requires budget < max_tokens
	}
	body := map[string]any{
		"model": c.Model, "max_tokens": maxTokens, "messages": wire,
	}
	if thinkingBudget > 0 {
		body["thinking"] = map[string]any{"type": "enabled", "budget_tokens": thinkingBudget}
	}
	if req.System != "" {
		body["system"] = []anthBlock{{"type": "text", "text": req.System, "cache_control": map[string]any{"type": "ephemeral"}}}
	}
	if len(req.Tools) > 0 {
		tools := make([]anthBlock, 0, len(req.Tools))
		for _, t := range req.Tools {
			schema := json.RawMessage(t.Parameters)
			if len(schema) == 0 || !json.Valid(schema) {
				schema = json.RawMessage(`{"type":"object","properties":{}}`)
			}
			tools = append(tools, anthBlock{"name": t.Name, "description": t.Description, "input_schema": schema})
		}
		tools[len(tools)-1] = withCache(tools[len(tools)-1])
		body["tools"] = tools
	}
	if eff := anthropicEffort(c.Model, req.ReasoningEffort); eff != "" {
		// Claude 4.6+ think adaptively; effort is the depth control
		// (budget_tokens is rejected on 4.7+ and 5.x). Older models take
		// the thinking budget set above instead.
		body["thinking"] = map[string]any{"type": "adaptive"}
		body["output_config"] = map[string]any{"effort": eff}
	}
	if stream {
		body["stream"] = true
	}
	return json.Marshal(body)
}

func withCache(b anthBlock) anthBlock {
	out := anthBlock{}
	for k, v := range b {
		out[k] = v
	}
	out["cache_control"] = map[string]any{"type": "ephemeral"}
	return out
}

func (c *AnthropicClient) post(ctx context.Context, payload []byte) (*http.Response, error) {
	url := strings.TrimRight(c.BaseURL, "/") + "/messages"
	hctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	r, err := http.NewRequestWithContext(hctx, "POST", url, strings.NewReader(string(payload)))
	if err != nil {
		cancel()
		return nil, err
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("x-api-key", c.APIKey)
	r.Header.Set("anthropic-version", anthropicVersion)
	hc := c.Client
	if hc == nil {
		hc = &http.Client{}
	}
	resp, err := hc.Do(r)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("llm request: %w", err)
	}
	resp.Body = &cancelOnClose{ReadCloser: resp.Body, cancel: cancel}
	return resp, nil
}

type anthUsage struct {
	InputTokens         int `json:"input_tokens"`
	OutputTokens        int `json:"output_tokens"`
	CacheReadTokens     int `json:"cache_read_input_tokens"`
	CacheCreationTokens int `json:"cache_creation_input_tokens"`
}

// usage maps Anthropic's split accounting to gif's Usage: TokensIn is ALL
// input (fresh + cache reads + cache writes), CachedIn the cache-read part.
func (c *AnthropicClient) usage(u anthUsage) Usage {
	out := Usage{
		TokensIn:  u.InputTokens + u.CacheReadTokens + u.CacheCreationTokens,
		TokensOut: u.OutputTokens,
		CachedIn:  u.CacheReadTokens,
	}
	out.Known = out.TokensIn > 0 || out.TokensOut > 0
	if info, ok := CatalogLookup("anthropic", c.Model); ok {
		// Anthropic bills cache reads at 0.1x and 5-minute cache writes at 1.25x.
		in := float64(u.InputTokens) + 0.1*float64(u.CacheReadTokens) + 1.25*float64(u.CacheCreationTokens)
		out.CostUSD = in/1e6*info.CostIn + float64(u.OutputTokens)/1e6*info.CostOut
	}
	return out
}

func (c *AnthropicClient) Complete(ctx context.Context, req Request) (Response, error) {
	if c.Model == "" {
		return Response{}, fmt.Errorf("llm: no model configured (set GIF_LLM_MODEL)")
	}
	resp, err := c.send(ctx, req, false)
	if err != nil {
		return Response{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		return Response{}, anthropicError(resp.StatusCode, raw)
	}
	var parsed struct {
		Content []struct {
			Type  string          `json:"type"`
			Text  string          `json:"text"`
			ID    string          `json:"id"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		} `json:"content"`
		Usage anthUsage `json:"usage"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return Response{}, fmt.Errorf("llm decode: %w", err)
	}
	var rawBlocks struct {
		Content []json.RawMessage `json:"content"`
	}
	_ = json.Unmarshal(raw, &rawBlocks)
	var out Response
	for i, b := range parsed.Content {
		if (b.Type == "thinking" || b.Type == "redacted_thinking") && i < len(rawBlocks.Content) {
			out.Reasoning = append(out.Reasoning, rawBlocks.Content[i])
			continue
		}
		switch b.Type {
		case "text":
			out.Text += b.Text
		case "tool_use":
			out.ToolCalls = append(out.ToolCalls, ToolCall{ID: b.ID, Name: b.Name, Args: b.Input})
		}
	}
	out.Usage = c.usage(parsed.Usage)
	if !out.Usage.Known {
		out.Usage = estimateUsage(promptChars(req), len(out.Text))
	}
	return out, nil
}

func (c *AnthropicClient) CompleteStream(ctx context.Context, req Request, onDelta func(string)) (Response, error) {
	if c.Model == "" {
		return Response{}, fmt.Errorf("llm: no model configured (set GIF_LLM_MODEL)")
	}
	resp, err := c.send(ctx, req, true)
	if err != nil {
		return Response{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		raw, _ := io.ReadAll(resp.Body)
		if resp.StatusCode == 400 || resp.StatusCode == 422 {
			if out, cerr := c.Complete(ctx, req); cerr == nil {
				if out.Text != "" && onDelta != nil {
					onDelta(out.Text)
				}
				return out, nil
			}
		}
		return Response{}, anthropicError(resp.StatusCode, raw)
	}

	type tool struct {
		id, name string
		args     strings.Builder
	}
	var (
		text   strings.Builder
		tools  = map[int]*tool{}
		thinks = map[int]*streamThink{}
		order  []int
		torder []int
		u      anthUsage
	)
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue // event: lines and keep-alives
		}
		var ev struct {
			Type  string `json:"type"`
			Index int    `json:"index"`
			Error struct {
				Type    string `json:"type"`
				Message string `json:"message"`
			} `json:"error"`
			Message struct {
				Usage anthUsage `json:"usage"`
			} `json:"message"`
			Usage        anthUsage `json:"usage"`
			ContentBlock struct {
				Type string `json:"type"`
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"content_block"`
			Delta struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				PartialJSON string `json:"partial_json"`
				Thinking    string `json:"thinking"`
				Signature   string `json:"signature"`
			} `json:"delta"`
		}
		if json.Unmarshal([]byte(strings.TrimSpace(data)), &ev) != nil {
			continue
		}
		if ev.Type == "content_block_start" && (ev.ContentBlock.Type == "thinking" || ev.ContentBlock.Type == "redacted_thinking") {
			var cb struct {
				ContentBlock json.RawMessage `json:"content_block"`
			}
			_ = json.Unmarshal([]byte(strings.TrimSpace(data)), &cb)
			thinks[ev.Index] = &streamThink{start: cb.ContentBlock}
			torder = append(torder, ev.Index)
		}
		switch ev.Type {
		case "message_start":
			u = ev.Message.Usage
		case "content_block_start":
			if ev.ContentBlock.Type == "tool_use" {
				tools[ev.Index] = &tool{id: ev.ContentBlock.ID, name: ev.ContentBlock.Name}
				order = append(order, ev.Index)
			}
		case "content_block_delta":
			switch ev.Delta.Type {
			case "text_delta":
				text.WriteString(ev.Delta.Text)
				if onDelta != nil && ev.Delta.Text != "" {
					onDelta(ev.Delta.Text)
				}
			case "input_json_delta":
				if t := tools[ev.Index]; t != nil {
					t.args.WriteString(ev.Delta.PartialJSON)
				}
			case "thinking_delta":
				if t := thinks[ev.Index]; t != nil {
					t.thinking.WriteString(ev.Delta.Thinking)
				}
			case "signature_delta":
				if t := thinks[ev.Index]; t != nil {
					t.signature.WriteString(ev.Delta.Signature)
				}
			}
		case "message_delta":
			// final output count (cumulative); input counts may be restated
			if ev.Usage.OutputTokens > 0 {
				u.OutputTokens = ev.Usage.OutputTokens
			}
			if ev.Usage.InputTokens > 0 {
				u.InputTokens = ev.Usage.InputTokens
			}
			if ev.Usage.CacheReadTokens > 0 {
				u.CacheReadTokens = ev.Usage.CacheReadTokens
			}
			if ev.Usage.CacheCreationTokens > 0 {
				u.CacheCreationTokens = ev.Usage.CacheCreationTokens
			}
		case "error":
			return Response{}, fmt.Errorf("llm stream error (%s): %s", ev.Error.Type, ev.Error.Message)
		}
	}
	if err := sc.Err(); err != nil {
		return Response{}, fmt.Errorf("llm stream: %w", err)
	}
	out := Response{Text: text.String()}
	for _, idx := range torder {
		if b := thinks[idx].block(); b != nil {
			out.Reasoning = append(out.Reasoning, b)
		}
	}
	for _, idx := range order {
		t := tools[idx]
		args := t.args.String()
		if args == "" {
			args = "{}"
		}
		out.ToolCalls = append(out.ToolCalls, ToolCall{ID: t.id, Name: t.name, Args: json.RawMessage(args)})
	}
	out.Usage = c.usage(u)
	if !out.Usage.Known {
		out.Usage = estimateUsage(promptChars(req), len(out.Text))
	}
	return out, nil
}

// anthropicError keeps the "llm http <status>" shape the retry logic matches
// (429/529/5xx are transient) and surfaces Anthropic's error message.
func anthropicError(status int, raw []byte) error {
	var e struct {
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &e) == nil && e.Error.Message != "" {
		return fmt.Errorf("llm http %d: %s: %s", status, e.Error.Type, capStr(e.Error.Message, 400))
	}
	return fmt.Errorf("llm http %d: %s", status, capStr(string(raw), 500))
}

// streamThink accumulates one streamed thinking block.
type streamThink struct {
	start     json.RawMessage // content_block as started (redacted_thinking carries data here)
	thinking  strings.Builder
	signature strings.Builder
}

// block rebuilds the complete block for verbatim replay.
func (t *streamThink) block() json.RawMessage {
	var m map[string]any
	if json.Unmarshal(t.start, &m) != nil || m == nil {
		return nil
	}
	if m["type"] == "thinking" {
		prev, _ := m["thinking"].(string)
		m["thinking"] = prev + t.thinking.String()
		if sig := t.signature.String(); sig != "" {
			m["signature"] = sig
		}
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil
	}
	return b
}

// reasoningBlocks decodes replayable reasoning blocks for an assistant turn.
func reasoningBlocks(raw []json.RawMessage) []anthBlock {
	var out []anthBlock
	for _, r := range raw {
		var b anthBlock
		if json.Unmarshal(r, &b) == nil && (b["type"] == "thinking" || b["type"] == "redacted_thinking") {
			out = append(out, b)
		}
	}
	return out
}

var claudeVersion = regexp.MustCompile(`claude-(?:opus|sonnet|haiku)-(\d+)(?:-(\d{1,2}))?(?:\D|$)`)

// anthropicAdaptive reports whether a model uses adaptive thinking with
// output_config.effort (Claude 4.6 and later, Fable/Mythos) rather than a
// fixed budget_tokens. Unknown names fall back to the budget path.
func anthropicAdaptive(model string) bool {
	m := strings.ToLower(model)
	if strings.Contains(m, "fable") || strings.Contains(m, "mythos") {
		return true
	}
	v := claudeVersion.FindStringSubmatch(m)
	if v == nil {
		return false
	}
	major, _ := strconv.Atoi(v[1])
	minor, _ := strconv.Atoi(v[2])
	return major >= 5 || (major == 4 && minor >= 6)
}

// anthropicEffort maps a thinking level onto output_config.effort for
// adaptive models ("" = leave the provider default; off cannot disable
// thinking on current models, so it also means default).
func anthropicEffort(model, level string) string {
	if !anthropicAdaptive(model) {
		return ""
	}
	switch l := normalizeThinking(level); l {
	case "minimal", "low":
		return "low"
	case "medium", "high", "max":
		return l
	case "xhigh":
		if v := claudeVersion.FindStringSubmatch(strings.ToLower(model)); v != nil && v[1] == "4" && v[2] == "6" {
			return "high" // xhigh arrived with 4.7
		}
		return "xhigh"
	}
	return ""
}

func anthImage(im Image) anthBlock {
	mt := im.MediaType
	if mt == "" {
		mt = "image/png"
	}
	return anthBlock{"type": "image", "source": map[string]any{"type": "base64", "media_type": mt, "data": im.DataB64}}
}
