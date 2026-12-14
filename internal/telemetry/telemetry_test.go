package telemetry

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type parsedSpan struct {
	TraceID      string `json:"traceId"`
	SpanID       string `json:"spanId"`
	ParentSpanID string `json:"parentSpanId"`
	Name         string `json:"name"`
	Attributes   []struct {
		Key   string         `json:"key"`
		Value map[string]any `json:"value"`
	} `json:"attributes"`
}

func readExported(t *testing.T, path string) (spans []parsedSpan, metricsRaw string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 {
		t.Fatalf("want traces+metrics lines, got %d: %s", len(lines), data)
	}
	var traces struct {
		ResourceSpans []struct {
			ScopeSpans []struct {
				Spans []parsedSpan `json:"spans"`
			} `json:"scopeSpans"`
		} `json:"resourceSpans"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &traces); err != nil {
		t.Fatal(err)
	}
	for _, rs := range traces.ResourceSpans {
		for _, ss := range rs.ScopeSpans {
			spans = append(spans, ss.Spans...)
		}
	}
	return spans, lines[1]
}

func attrStr(sp parsedSpan, key string) string {
	for _, a := range sp.Attributes {
		if a.Key == key {
			if v, ok := a.Value["stringValue"].(string); ok {
				return v
			}
		}
	}
	return ""
}

func feed(c *Collector) {
	c.OnEvent("run-1", "system", map[string]any{"task": "fix the bug sk-secretkey123456", "max_turns": 5})
	c.OnEvent("run-1", "llm", map[string]any{
		"turn": 1, "text": "working on it", "tool_calls": []string{"read_file"},
		"tokens_in": 1000, "tokens_out": 100, "cached_in": 500,
		"cost_usd": 0.01, "usage_known": true, "tau": 1000.0, "prefix": "abc123", "duration_ms": int64(12),
	})
	c.OnEvent("run-1", "tool", map[string]any{
		"turn": 1, "tool": "read_file", "args": `{"path":"a.go"}`,
		"result": "token=supersecretvalue contents", "duration_ms": int64(3),
	})
	c.RecordDecision("run-1", "read_file", "allow")
}

// Collector-less acceptance test (#48): file exporter validates the span
// tree and attributes; no content leaves by default.
func TestFileExporterSpanTreeAndNoContentByDefault(t *testing.T) {
	path := filepath.Join(t.TempDir(), "otlp.jsonl")
	exp := &FileExporter{Path: path}
	c := NewCollector(Config{Exporter: "file"}, exp)
	feed(c)
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	spans, metrics := readExported(t, path)
	if len(spans) != 3 {
		t.Fatalf("want run+turn+tool spans, got %d: %+v", len(spans), spans)
	}
	run, turn, tool := spans[0], spans[1], spans[2]
	if run.Name != "gif.run" || turn.ParentSpanID != run.SpanID || tool.ParentSpanID != turn.SpanID {
		t.Fatalf("span tree broken: run=%+v turn=%+v tool=%+v", run, turn, tool)
	}
	if run.TraceID != turn.TraceID || turn.TraceID != tool.TraceID || len(run.TraceID) != 32 {
		t.Fatalf("trace ids wrong: %q %q %q", run.TraceID, turn.TraceID, tool.TraceID)
	}
	if got := attrStr(turn, "gif.prefix_hash"); got != "abc123" {
		t.Fatalf("prefix hash attr = %q", got)
	}
	raw, _ := os.ReadFile(path)
	for _, banned := range []string{"sk-secretkey123456", "supersecretvalue", "fix the bug", "working on it", `{"path":"a.go"}`} {
		if strings.Contains(string(raw), banned) {
			t.Fatalf("content leaked by default: %q present in exported OTLP", banned)
		}
	}
	for _, want := range []string{"gif.tokens.weighted", "gif.cache.hit_rate", "gif.cost.usd", "gif.tool.calls", "gif.policy.decisions"} {
		if !strings.Contains(metrics, want) {
			t.Fatalf("metric %s missing from %s", want, metrics)
		}
	}
	if !strings.Contains(string(raw), "\"gif.tau\"") {
		t.Fatalf("tau attribute missing: %s", raw)
	}
}

func TestContentOptInIsRedacted(t *testing.T) {
	path := filepath.Join(t.TempDir(), "otlp.jsonl")
	c := NewCollector(Config{Exporter: "file", IncludeContent: true}, &FileExporter{Path: path})
	feed(c)
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), "sk-secretkey123456") || strings.Contains(string(raw), "supersecretvalue") {
		t.Fatalf("secret leaked even with redaction: %s", raw)
	}
	if !strings.Contains(string(raw), "***redacted***") {
		t.Fatalf("expected redaction marker: %s", raw)
	}
	if !strings.Contains(string(raw), "fix the bug") {
		t.Fatalf("opted-in content missing: %s", raw)
	}
}

func TestHTTPExporterShape(t *testing.T) {
	var paths []string
	var ctype string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		ctype = r.Header.Get("Content-Type")
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()
	c, err := NewFromConfig(Config{Exporter: "http", Endpoint: srv.URL}, "")
	if err != nil {
		t.Fatal(err)
	}
	feed(c)
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if len(paths) != 2 || paths[0] != "/v1/traces" || paths[1] != "/v1/metrics" {
		t.Fatalf("POST paths = %v", paths)
	}
	if ctype != "application/json" {
		t.Fatalf("content-type = %q", ctype)
	}
	// Exporter must surface errors without panicking; collector Close wraps.
	bad := &HTTPExporter{Endpoint: "http://127.0.0.1:1", Client: &http.Client{}}
	if err := bad.Export(context.Background(), []byte(`{}`), nil); err == nil {
		t.Fatal("expected error from unreachable endpoint")
	}
	// Disabled config yields no collector.
	off, err := NewFromConfig(Config{Exporter: "off"}, "")
	if err != nil || off != nil {
		t.Fatalf("off config: collector=%v err=%v", off, err)
	}
	// Env resolution.
	t.Setenv("GIF_OTEL_EXPORTER", "file")
	t.Setenv("GIF_OTEL_INCLUDE_CONTENT", "1")
	env := FromEnv()
	if !env.Enabled() || !env.IncludeContent {
		t.Fatalf("FromEnv = %+v", env)
	}
}
