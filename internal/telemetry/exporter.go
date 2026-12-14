package telemetry

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// NopExporter discards everything (telemetry off).
type NopExporter struct{}

// Export implements Exporter.
func (NopExporter) Export(context.Context, []byte, []byte) error { return nil }

// FileExporter appends OTLP/JSON objects (one per line) to a file: traces
// first, then metrics. This is the collector-less path used in tests.
type FileExporter struct {
	Path string
	mu   sync.Mutex
}

// Export implements Exporter.
func (f *FileExporter) Export(_ context.Context, tracesJSON, metricsJSON []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if dir := filepath.Dir(f.Path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	fh, err := os.OpenFile(f.Path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer fh.Close()
	for _, line := range [][]byte{tracesJSON, metricsJSON} {
		if len(line) == 0 {
			continue
		}
		if _, err := fh.Write(append(bytes.TrimSpace(line), '\n')); err != nil {
			return err
		}
	}
	return nil
}

// HTTPExporter POSTs OTLP/JSON to <endpoint>/v1/traces and .../v1/metrics.
type HTTPExporter struct {
	Endpoint  string
	AuthToken string
	Client    *http.Client
}

// Bounded exporter retry (issue #70): a collector blip must not lose a
// whole run. Vars so tests can shrink them.
var (
	httpRetryAttempts = 3
	httpRetryBase     = 100 * time.Millisecond
)

func retryableStatus(code int) bool {
	return code == http.StatusTooManyRequests || code >= 500
}

func (h *HTTPExporter) post(ctx context.Context, path string, body []byte) error {
	if len(body) == 0 {
		return nil
	}
	url := strings.TrimRight(h.Endpoint, "/") + path
	client := h.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	attempts := httpRetryAttempts
	if attempts < 1 {
		attempts = 1
	}
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(httpRetryBase << (attempt - 1)):
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		if h.AuthToken != "" {
			req.Header.Set("Authorization", "Bearer "+h.AuthToken)
		}
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue // transport failure: retry within the bound
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode >= 300 {
			lastErr = fmt.Errorf("OTLP endpoint %s returned %s", url, resp.Status)
			if retryableStatus(resp.StatusCode) {
				continue
			}
			return lastErr // other 4xx will not heal by retrying
		}
		return nil
	}
	return lastErr
}

// Export implements Exporter.
func (h *HTTPExporter) Export(ctx context.Context, tracesJSON, metricsJSON []byte) error {
	if err := h.post(ctx, "/v1/traces", tracesJSON); err != nil {
		return err
	}
	return h.post(ctx, "/v1/metrics", metricsJSON)
}
