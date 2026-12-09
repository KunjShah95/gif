package a2a

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestCardAndDelegateRoundtrip(t *testing.T) {
	card := Card{ProtocolVersion: "0.1", Name: "gif-test", URL: "http://example.invalid", Skills: []Skill{{Name: "coding"}}}
	srv := httptest.NewServer(NewHandler(card, func(_ context.Context, id, task string) (Result, error) {
		return Result{TaskID: id, Status: "completed", Summary: "did: " + task}, nil
	}))
	defer srv.Close()

	got, err := FetchCard(context.Background(), srv.URL)
	if err != nil || got.Name != "gif-test" || len(got.Skills) != 1 {
		t.Fatalf("card=%+v err=%v", got, err)
	}
	res, err := Delegate(context.Background(), srv.URL, "t-1", "fix the bug")
	if err != nil || res.Status != "completed" || res.TaskID != "t-1" {
		t.Fatalf("delegate=%+v err=%v", res, err)
	}
}

func TestDelegateStream(t *testing.T) {
	card := Card{ProtocolVersion: "0.1", Name: "gif-test", URL: "http://example.invalid", Skills: []Skill{{Name: "coding"}}}
	srv := httptest.NewServer(NewHandler(card, func(_ context.Context, id, task string) (Result, error) {
		return Result{TaskID: id, Status: "completed", Summary: "streamed: " + task}, nil
	}))
	defer srv.Close()

	var events []string
	res, err := DelegateStream(context.Background(), srv.URL, "t-2", "do it", func(ev StreamEvent) error {
		events = append(events, ev.Event)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.TaskID != "t-2" || res.Status != "completed" || res.Summary != "streamed: do it" {
		t.Fatalf("result = %+v", res)
	}
	if len(events) < 2 || events[0] != "task" || events[len(events)-1] != "result" {
		t.Fatalf("events = %v", events)
	}
}

func TestDelegateStreamErrorBecomesResult(t *testing.T) {
	card := Card{ProtocolVersion: "0.1", Name: "gif-test", URL: "http://example.invalid"}
	srv := httptest.NewServer(NewHandler(card, func(_ context.Context, id, _ string) (Result, error) {
		return Result{}, context.DeadlineExceeded
	}))
	defer srv.Close()
	res, err := DelegateStream(context.Background(), srv.URL, "t-3", "x", nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "failed" || res.Summary == "" {
		t.Fatalf("result = %+v", res)
	}
}

func TestPushNotificationPostsExactlyOneTerminalEvent(t *testing.T) {
	var mu sync.Mutex
	var events []map[string]any
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m map[string]any
		_ = json.NewDecoder(r.Body).Decode(&m)
		mu.Lock()
		events = append(events, m)
		mu.Unlock()
	}))
	defer hook.Close()
	srv := httptest.NewServer(NewHandler(Card{Name: "x"}, func(ctx context.Context, id, task string) (Result, error) {
		return Result{TaskID: id, Status: "completed", Summary: "ok"}, nil
	}))
	defer srv.Close()

	card, err := FetchCard(context.Background(), srv.URL)
	if err != nil || !card.Capabilities["pushNotifications"] {
		t.Fatalf("card must advertise pushNotifications: %+v %v", card, err)
	}
	if _, err := DelegateWithWebhook(context.Background(), srv.URL, "t1", "do it", hook.URL); err != nil {
		t.Fatal(err)
	}
	// streaming path
	if _, err := DelegateStream(context.Background(), srv.URL, "t2", "do it", func(StreamEvent) error { return nil }); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(events) != 1 || events[0]["event"] != "task.completed" || events[0]["terminal"] != true {
		t.Fatalf("exactly one terminal event expected: %+v", events)
	}
}

func TestWebhookSSRFRejected(t *testing.T) {
	for _, bad := range []string{
		"http://example.com/hook",        // plain http to a non-loopback host
		"https://169.254.169.254/latest", // cloud metadata
		"https://10.0.0.5/x", "https://192.168.1.10/x",
		"file:///etc/passwd", "ftp://127.0.0.1/x", "not a url",
	} {
		if err := ValidateWebhook(bad); err == nil {
			t.Errorf("%s must be rejected", bad)
		}
	}
	if err := ValidateWebhook("http://127.0.0.1:9/hook"); err != nil {
		t.Errorf("loopback must be allowed: %v", err)
	}
	srv := httptest.NewServer(NewHandler(Card{}, func(ctx context.Context, id, task string) (Result, error) {
		t.Error("task must not run when the webhook is rejected")
		return Result{}, nil
	}))
	defer srv.Close()
	if _, err := DelegateWithWebhook(context.Background(), srv.URL, "t", "x", "https://169.254.169.254/"); err == nil {
		t.Fatal("server must reject an SSRF webhook with 400")
	}
}
