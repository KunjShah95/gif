package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestParseAfford(t *testing.T) {
	msg := `{"error":{"message":"You requested up to 16384 tokens, but can only afford 11556."}}`
	if n := parseAfford([]byte(msg)); n != 10400 {
		t.Fatalf("n=%d", n)
	}
	if parseAfford([]byte(`{"error":"other"}`)) != 0 {
		t.Fatal("non-affordability error must be 0")
	}
	if parseAfford([]byte(`can only afford 100`)) != 0 {
		t.Fatal("a uselessly small budget must surface the real error")
	}
}

func TestSendRetriesOnceWithLowerMaxTokens(t *testing.T) {
	var calls int32
	var second map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if atomic.AddInt32(&calls, 1) == 1 {
			w.WriteHeader(402)
			_, _ = w.Write([]byte(`{"error":{"message":"requested 16384, but can only afford 5000"},"user_id":"u_secret"}`))
			return
		}
		_ = json.Unmarshal(b, &second)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{"content": "ok"}}},
			"usage":   map[string]any{"prompt_tokens": 1, "completion_tokens": 1},
		})
	}))
	defer srv.Close()
	c := &HTTPClient{BaseURL: srv.URL, Model: "afford-test-model", Provider: "custom"}
	t.Cleanup(func() { affordCaps.Delete(affordKey(c)) })
	resp, err := c.Complete(context.Background(), Request{System: "s", Messages: []Message{{Role: "user", Content: "hi"}}})
	if err != nil || resp.Text != "ok" {
		t.Fatalf("resp=%+v err=%v", resp, err)
	}
	if atomic.LoadInt32(&calls) != 2 {
		t.Fatalf("calls=%d want 2", calls)
	}
	if got, _ := second["max_tokens"].(float64); int(got) != 4500 {
		t.Fatalf("retry max_tokens=%v want 4500", second["max_tokens"])
	}
	// the cap is remembered: the next request sends it up front
	atomic.StoreInt32(&calls, 1) // skip the 402 branch
	if _, err := c.Complete(context.Background(), Request{System: "s"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := second["max_tokens"].(float64); int(got) != 4500 {
		t.Fatalf("remembered cap not sent: %v", second["max_tokens"])
	}
}

func TestHTTPError402IsPlainAndHidesAccountFields(t *testing.T) {
	raw := []byte(`{"error":{"message":"needs more credits"},"user_id":"user_SECRET123"}`)
	err := httpError(402, raw)
	s := err.Error()
	if !strings.Contains(s, "needs more credits") || strings.Contains(s, "user_SECRET123") {
		t.Fatalf("bad 402 message: %s", s)
	}
	if e := httpError(500, []byte("boom")); !strings.Contains(e.Error(), "llm http 500: boom") {
		t.Fatalf("other statuses keep raw body: %v", e)
	}
}
