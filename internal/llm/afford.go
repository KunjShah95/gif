package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"sync"
)

// Providers that bill against a prepaid balance (OpenRouter) reserve the
// model's full max output against it, so a small balance fails with HTTP 402
// "can only afford N" even for a tiny task. gif sends no max_tokens by
// default; on that specific 402 it retries once with max_tokens capped under
// N and remembers the cap for the rest of the session.

var canAfford = regexp.MustCompile(`(?i)can only afford (\d+)`)

var affordCaps sync.Map // key: BaseURL|Model -> int

func affordKey(c *HTTPClient) string { return c.BaseURL + "|" + c.Model }

func affordCapFor(c *HTTPClient) int {
	if v, ok := affordCaps.Load(affordKey(c)); ok {
		return v.(int)
	}
	return 0
}

// send is the native-Anthropic twin of HTTPClient.send: one retry with a
// lower max_tokens when the account cannot afford the default reservation
// (OpenRouter's Messages endpoint answers 402 billing_error like its chat one).
func (c *AnthropicClient) send(ctx context.Context, req Request, stream bool) (*http.Response, error) {
	payload, err := c.payload(req, stream)
	if err != nil {
		return nil, err
	}
	resp, err := c.post(ctx, payload)
	if err != nil || resp.StatusCode != 402 {
		return resp, err
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	key := c.BaseURL + "|" + c.Model
	n := parseAfford(raw)
	if cur, ok := affordCaps.Load(key); n == 0 || (ok && cur.(int) <= n) {
		resp.Body = io.NopCloser(bytes.NewReader(raw))
		return resp, nil
	}
	affordCaps.Store(key, n)
	payload, err = c.payload(req, stream)
	if err != nil {
		return nil, err
	}
	return c.post(ctx, payload)
}

// parseAfford returns the max_tokens to retry with (0 = not an affordability
// error). It leaves ~10% headroom and never goes below a usable minimum.
func parseAfford(raw []byte) int {
	m := canAfford.FindSubmatch(raw)
	if m == nil {
		return 0
	}
	n, err := strconv.Atoi(string(m[1]))
	if err != nil || n <= 0 {
		return 0
	}
	n = n * 9 / 10
	if n < 256 {
		return 0 // too little to be useful: surface the real error instead
	}
	return n
}

// send posts the request, transparently retrying once with a lower
// max_tokens when the account cannot afford the default reservation.
func (c *HTTPClient) send(ctx context.Context, req Request, stream bool) (*http.Response, error) {
	payload, err := c.payload(req, stream)
	if err != nil {
		return nil, err
	}
	resp, err := c.post(ctx, payload)
	if err != nil || resp.StatusCode != 402 {
		return resp, err
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	n := parseAfford(raw)
	if n == 0 || (affordCapFor(c) > 0 && affordCapFor(c) <= n) {
		resp.Body = io.NopCloser(bytes.NewReader(raw)) // not adaptable: hand the error back
		return resp, nil
	}
	affordCaps.Store(affordKey(c), n)
	payload, err = c.payload(req, stream)
	if err != nil {
		return nil, err
	}
	return c.post(ctx, payload)
}

// httpError formats a non-200 reply. 402 gets a plain-language message
// (the raw body can carry account identifiers); everything else keeps the
// capped raw body so provider detail is not lost.
func httpError(status int, raw []byte) error {
	if status == 402 {
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		msg := ""
		if json.Unmarshal(raw, &e) == nil {
			msg = e.Error.Message
		}
		if msg == "" {
			msg = capStr(string(raw), 200)
		}
		return fmt.Errorf("llm http 402: insufficient credits — %s (top up the provider balance or pick a cheaper/free model)", capStr(msg, 300))
	}
	return fmt.Errorf("llm http %d: %s", status, capStr(string(raw), 500))
}
