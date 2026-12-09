// Package a2a implements A2A-lite (doc 03): Agent Cards served at
// /.well-known/agent-card.json and task delegation over HTTP POST /tasks.
// Deliberately the smallest useful slice of the A2A protocol: discovery +
// delegated task + structured result, same semantics as the full spec.
package a2a

import (
	"bufio"
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type Skill struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type Card struct {
	ProtocolVersion string          `json:"protocolVersion"`
	Name            string          `json:"name"`
	Description     string          `json:"description,omitempty"`
	URL             string          `json:"url"`
	Version         string          `json:"version,omitempty"`
	Skills          []Skill         `json:"skills"`
	Capabilities    map[string]bool `json:"capabilities,omitempty"`
}

type TaskRequest struct {
	TaskID string `json:"task_id"`
	Task   string `json:"task"`
	// PushNotificationURL, when set, receives exactly one POST with the
	// terminal result. https only (or http to a loopback host); targets that
	// resolve to private/link-local addresses are rejected (SSRF).
	PushNotificationURL string `json:"pushNotificationUrl,omitempty"`
}

type Result struct {
	TaskID    string   `json:"task_id"`
	Status    string   `json:"status"` // completed|failed|partial
	Summary   string   `json:"summary,omitempty"`
	Artifacts []string `json:"artifacts,omitempty"`
}

// FetchCard retrieves an agent's card from its base URL.
func FetchCard(ctx context.Context, baseURL string) (Card, error) {
	url := strings.TrimRight(baseURL, "/") + "/.well-known/agent-card.json"
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return Card{}, err
	}
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return Card{}, fmt.Errorf("fetch agent card %s: %w", url, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		return Card{}, fmt.Errorf("agent card http %d: %s", resp.StatusCode, trunc(string(body), 300))
	}
	var card Card
	if err := json.Unmarshal(body, &card); err != nil {
		return Card{}, fmt.Errorf("decode agent card: %w", err)
	}
	return card, nil
}

// Delegate sends a task to the agent at baseURL and returns its result.
func Delegate(ctx context.Context, baseURL, taskID, task string) (Result, error) {
	return DelegateWithWebhook(ctx, baseURL, taskID, task, "")
}

// DelegateWithWebhook is Delegate plus a push-notification URL the server
// POSTs the terminal event to.
func DelegateWithWebhook(ctx context.Context, baseURL, taskID, task, webhook string) (Result, error) {
	payload, _ := json.Marshal(TaskRequest{TaskID: taskID, Task: task, PushNotificationURL: webhook})
	url := strings.TrimRight(baseURL, "/") + "/tasks"
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(payload))
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if tok := authToken(); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return Result{}, fmt.Errorf("delegate to %s: %w", url, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		return Result{}, fmt.Errorf("delegate http %d: %s", resp.StatusCode, trunc(string(body), 400))
	}
	var res Result
	if err := json.Unmarshal(body, &res); err != nil {
		return Result{}, fmt.Errorf("decode delegate result: %w", err)
	}
	return res, nil
}

type HandlerFunc func(ctx context.Context, taskID, task string) (Result, error)

// authToken is the bearer token sent by clients and required by servers, from
// GIF_A2A_TOKEN. Loopback servers work without it.
func authToken() string { return strings.TrimSpace(os.Getenv("GIF_A2A_TOKEN")) }

func authorized(r *http.Request, token string) bool {
	const prefix = "Bearer "
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, prefix) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(strings.TrimPrefix(auth, prefix)), []byte(token)) == 1
}

// NewAuthHandler is NewHandler guarded by a bearer token. An empty token
// leaves the handler unauthenticated (loopback use).
func NewAuthHandler(card Card, fn HandlerFunc, token string) http.Handler {
	inner := NewHandler(card, fn)
	if token == "" {
		return inner
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !authorized(r, token) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="gif-a2a"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		inner.ServeHTTP(w, r)
	})
}

// NewHandler serves the Agent Card and /tasks delegation endpoint.
func NewHandler(card Card, fn HandlerFunc) http.Handler {
	caps := map[string]bool{}
	for k, v := range card.Capabilities {
		caps[k] = v
	}
	caps["pushNotifications"] = true
	card.Capabilities = caps
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/agent-card.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(card)
	})
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("/tasks", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var treq TaskRequest
		if err := json.NewDecoder(r.Body).Decode(&treq); err != nil || strings.TrimSpace(treq.Task) == "" {
			http.Error(w, "bad task request", http.StatusBadRequest)
			return
		}
		if treq.PushNotificationURL != "" {
			if err := ValidateWebhook(treq.PushNotificationURL); err != nil {
				http.Error(w, "pushNotificationUrl rejected: "+err.Error(), http.StatusBadRequest)
				return
			}
		}
		res, err := fn(r.Context(), treq.TaskID, treq.Task)
		w.Header().Set("Content-Type", "application/json")
		if err != nil {
			res = Result{TaskID: treq.TaskID, Status: "failed", Summary: err.Error()}
			pushTerminal(treq.PushNotificationURL, res)
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": err.Error()})
			return
		}
		pushTerminal(treq.PushNotificationURL, res)
		_ = json.NewEncoder(w).Encode(res)
	})
	// /tasks/stream is the same delegation over Server-Sent Events: an
	// initial "task" event, heartbeats while the worker runs, then "result".
	mux.HandleFunc("/tasks/stream", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming unsupported by this connection", http.StatusInternalServerError)
			return
		}
		var treq TaskRequest
		if err := json.NewDecoder(r.Body).Decode(&treq); err != nil || strings.TrimSpace(treq.Task) == "" {
			http.Error(w, "bad task request", http.StatusBadRequest)
			return
		}
		if treq.PushNotificationURL != "" {
			if err := ValidateWebhook(treq.PushNotificationURL); err != nil {
				http.Error(w, "pushNotificationUrl rejected: "+err.Error(), http.StatusBadRequest)
				return
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		writeEvent := func(event string, data any) {
			b, _ := json.Marshal(data)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b)
			flusher.Flush()
		}
		writeEvent("task", map[string]any{"task_id": treq.TaskID, "status": "working"})
		done := make(chan Result, 1)
		go func() {
			res, err := fn(r.Context(), treq.TaskID, treq.Task)
			if err != nil {
				res = Result{TaskID: treq.TaskID, Status: "failed", Summary: err.Error()}
			}
			done <- res
		}()
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case res := <-done:
				pushTerminal(treq.PushNotificationURL, res)
				writeEvent("result", res)
				return
			case <-ticker.C:
				fmt.Fprint(w, ": heartbeat\n\n")
				flusher.Flush()
			case <-r.Context().Done():
				return
			}
		}
	})
	return mux
}

// StreamEvent is one Server-Sent Event from /tasks/stream.
type StreamEvent struct {
	Event string
	Data  json.RawMessage
}

// DelegateStream sends a task and consumes the SSE progress stream,
// returning the final Result. onEvent (optional) sees every event.
func DelegateStream(ctx context.Context, baseURL, taskID, task string, onEvent func(StreamEvent) error) (Result, error) {
	payload, _ := json.Marshal(TaskRequest{TaskID: taskID, Task: task})
	url := strings.TrimRight(baseURL, "/") + "/tasks/stream"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if tok := authToken(); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return Result{}, fmt.Errorf("delegate stream to %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return Result{}, fmt.Errorf("delegate stream http %d: %s", resp.StatusCode, trunc(string(body), 400))
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	var (
		event string
		data  strings.Builder
		res   Result
		got   bool
	)
	dispatch := func() error {
		if event == "" && data.Len() == 0 {
			return nil
		}
		ev := StreamEvent{Event: event, Data: json.RawMessage(data.String())}
		if event == "result" {
			if err := json.Unmarshal(ev.Data, &res); err != nil {
				return fmt.Errorf("decode stream result: %w", err)
			}
			got = true
		}
		if onEvent != nil {
			return onEvent(ev)
		}
		return nil
	}
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			if err := dispatch(); err != nil {
				return res, err
			}
			event, data = "", strings.Builder{}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue // heartbeat/comment
		}
		if v, ok := strings.CutPrefix(line, "event:"); ok {
			event = strings.TrimSpace(v)
		} else if v, ok := strings.CutPrefix(line, "data:"); ok {
			if data.Len() > 0 {
				data.WriteString("\n")
			}
			data.WriteString(strings.TrimSpace(v))
		}
	}
	if err := sc.Err(); err != nil {
		return res, err
	}
	if err := dispatch(); err != nil {
		return res, err
	}
	if !got {
		return res, fmt.Errorf("a2a stream ended without a result event")
	}
	return res, nil
}

func trunc(s string, n int) string {
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}

// ValidateWebhook accepts https URLs whose host does not resolve to a
// private, link-local, unspecified or multicast address, and http URLs only
// when the host is loopback. Anything else is refused (SSRF guard).
func ValidateWebhook(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return fmt.Errorf("not a valid URL")
	}
	host := u.Hostname()
	ips, lerr := net.LookupIP(host)
	if lerr != nil || len(ips) == 0 {
		return fmt.Errorf("cannot resolve %s", host)
	}
	loopback := true
	for _, ip := range ips {
		if !ip.IsLoopback() {
			loopback = false
		}
	}
	switch u.Scheme {
	case "http":
		if !loopback {
			return fmt.Errorf("http is only allowed for loopback targets; use https")
		}
		return nil
	case "https":
		for _, ip := range ips {
			if ip.IsLoopback() {
				continue // loopback is the local developer path
			}
			if ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
				return fmt.Errorf("%s resolves to a non-public address", host)
			}
		}
		return nil
	}
	return fmt.Errorf("scheme %q not allowed (https, or http to loopback)", u.Scheme)
}

// pushTerminal POSTs the single terminal event. Redirects are not followed
// (a validated host must not bounce the request somewhere internal).
func pushTerminal(webhook string, res Result) {
	if webhook == "" {
		return
	}
	event := "task.completed"
	if res.Status != "completed" {
		event = "task." + res.Status
	}
	body, _ := json.Marshal(map[string]any{"event": event, "terminal": true, "result": res})
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequest("POST", webhook, bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	if resp, err := client.Do(req); err == nil {
		resp.Body.Close()
	}
}
