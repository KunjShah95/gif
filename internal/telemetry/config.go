// Package telemetry is GIF's opt-in OpenTelemetry export (issue #48).
//
// It is OFF by default: nothing leaves the machine unless the user sets
// GIF_OTEL_EXPORTER=file|http (or passes -otel on `gif run`). When enabled it
// exports a span per run / LLM turn / tool call plus metrics for weighted
// tokens (tau), cache hits, cost and policy decisions, in OTLP/JSON shape.
//
// Redaction/content rule: by default span attributes carry only names,
// counts, durations and hashes - never prompt text, file contents, tool
// arguments or tool results. Content attributes are added only when
// IncludeContent is explicitly set (GIF_OTEL_INCLUDE_CONTENT=1 /
// -otel-content) and even then every string passes guard.RedactString and is
// truncated. Metrics never carry content.
//
// The exporter is hand-rolled OTLP/JSON (stdlib only) so GIF keeps its
// zero-dependency stance; a collector-less test can validate the payload
// with the file exporter.
package telemetry

import (
	"context"
	"fmt"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
	"time"
)

// Config selects the exporter. Resolution order handled by the caller:
// explicit flags > environment > defaults. There is deliberately no gif.yaml
// key for the endpoint/token: a cloned workspace must not be able to aim
// telemetry (or an auth header) at an attacker-chosen collector.
type Config struct {
	Exporter       string // "off" (default) | "file" | "http"
	Endpoint       string // OTLP/HTTP base, default http://localhost:4318
	File           string // file exporter path (JSONL, one OTLP object per line)
	IncludeContent bool   // explicit opt-in to prompt/tool content attributes (redacted)
	AuthToken      string // bearer token for the HTTP exporter; env only
	// Provider and Model label spans (gen_ai.provider.name /
	// gen_ai.response.model, issue #70). Display/config data only.
	Provider string
	Model    string
	// FlushInterval, when >0, periodically flushes spans of long runs
	// instead of exporting only at Close (issue #70).
	FlushInterval time.Duration
}

// FromEnv builds a Config from GIF_OTEL_* environment variables.
func FromEnv() Config {
	c := Config{
		Exporter:  strings.ToLower(strings.TrimSpace(os.Getenv("GIF_OTEL_EXPORTER"))),
		Endpoint:  strings.TrimSpace(os.Getenv("GIF_OTEL_ENDPOINT")),
		File:      strings.TrimSpace(os.Getenv("GIF_OTEL_FILE")),
		AuthToken: strings.TrimSpace(os.Getenv("GIF_OTEL_AUTH_TOKEN")),
	}
	if v := strings.TrimSpace(os.Getenv("GIF_OTEL_INCLUDE_CONTENT")); v == "1" || strings.EqualFold(v, "true") {
		c.IncludeContent = true
	}
	if v := strings.TrimSpace(os.Getenv("GIF_OTEL_PROVIDER")); v != "" {
		c.Provider = v
	}
	if v := strings.TrimSpace(os.Getenv("GIF_OTEL_MODEL")); v != "" {
		c.Model = v
	}
	if v := strings.TrimSpace(os.Getenv("GIF_OTEL_FLUSH_INTERVAL")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			c.FlushInterval = time.Duration(n) * time.Second
		}
	}
	return c.withDefaults()
}

func (c Config) withDefaults() Config {
	switch c.Exporter {
	case "otlp", "otlp-http":
		c.Exporter = "http"
	case "none":
		c.Exporter = "off"
	}
	if c.Endpoint == "" {
		c.Endpoint = "http://localhost:4318"
	}
	return c
}

// Enabled reports whether export is on.
func (c Config) Enabled() bool {
	c = c.withDefaults()
	return c.Exporter == "file" || c.Exporter == "http"
}

// Resolve merges flag values (non-empty wins) over base (usually FromEnv).
func Resolve(base Config, exporter, endpoint, file string, includeContent bool) Config {
	c := base
	if exporter != "" {
		c.Exporter = exporter
	}
	if endpoint != "" {
		c.Endpoint = endpoint
	}
	if file != "" {
		c.File = file
	}
	if includeContent {
		c.IncludeContent = true
	}
	return c.withDefaults()
}

func serviceVersion() string {
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return bi.Main.Version
	}
	return "dev"
}

// Exporter receives one finished run's traces and metrics as OTLP/JSON.
// Implementations must never fail the run: the collector logs and drops.
type Exporter interface {
	Export(ctx context.Context, tracesJSON, metricsJSON []byte) error
}

// NewExporter builds the exporter for cfg. fileDefault is used when cfg.File
// is empty and the exporter is "file" (callers pass <ws>/.gif/telemetry/...).
func NewExporter(cfg Config, fileDefault string) (Exporter, error) {
	cfg = cfg.withDefaults()
	switch cfg.Exporter {
	case "", "off":
		return NopExporter{}, nil
	case "file":
		path := cfg.File
		if path == "" {
			path = fileDefault
		}
		if path == "" {
			return nil, fmt.Errorf("telemetry: GIF_OTEL_EXPORTER=file needs GIF_OTEL_FILE or a workspace default")
		}
		return &FileExporter{Path: path}, nil
	case "http":
		return &HTTPExporter{Endpoint: cfg.Endpoint, AuthToken: cfg.AuthToken}, nil
	default:
		return nil, fmt.Errorf("telemetry: unknown GIF_OTEL_EXPORTER %q (want off|file|http)", cfg.Exporter)
	}
}

func strAttrValue(v string) map[string]any { return map[string]any{"stringValue": v} }
func intAttrValue(v int64) map[string]any {
	return map[string]any{"intValue": strconv.FormatInt(v, 10)}
}
