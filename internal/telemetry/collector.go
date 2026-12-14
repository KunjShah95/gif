package telemetry

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/KunjShah95/gif/internal/guard"
	"github.com/KunjShah95/gif/internal/usage"
)

const maxContentBytes = 2000

type attribute struct {
	Key   string         `json:"key"`
	Value map[string]any `json:"value"`
}

func strAttr(k, v string) attribute { return attribute{k, strAttrValue(v)} }
func intAttr(k string, v int64) attribute {
	return attribute{k, intAttrValue(v)}
}
func dblAttr(k string, v float64) attribute {
	return attribute{k, map[string]any{"doubleValue": v}}
}
func boolAttr(k string, v bool) attribute {
	return attribute{k, map[string]any{"boolValue": v}}
}

type span struct {
	TraceID           string      `json:"traceId"`
	SpanID            string      `json:"spanId"`
	ParentSpanID      string      `json:"parentSpanId,omitempty"`
	Name              string      `json:"name"`
	Kind              int         `json:"kind"`
	StartTimeUnixNano string      `json:"startTimeUnixNano"`
	EndTimeUnixNano   string      `json:"endTimeUnixNano"`
	Attributes        []attribute `json:"attributes"`
	Status            spanStatus  `json:"status"`
}

type spanStatus struct {
	Code    int    `json:"code"`
	Message string `json:"message,omitempty"`
}

type metricPoint struct {
	Attributes []attribute `json:"attributes"`
	AsDouble   *float64    `json:"asDouble,omitempty"`
	AsInt      *int64      `json:"asInt,omitempty"`
}

type metric struct {
	Name  string       `json:"name"`
	Unit  string       `json:"unit,omitempty"`
	Sum   *metricSum   `json:"sum,omitempty"`
	Gauge *metricGauge `json:"gauge,omitempty"`
}

type metricSum struct {
	DataPoints             []metricPoint `json:"dataPoints"`
	AggregationTemporality int           `json:"aggregationTemporality"`
	IsMonotonic            bool          `json:"isMonotonic"`
}

type metricGauge struct {
	DataPoints []metricPoint `json:"dataPoints"`
}

type runState struct {
	id        string
	traceID   string
	runSpanID string
	start     time.Time
	end       time.Time
	spans     []span
	turnSpans map[int]string
	totals    usage.Totals
	tools     map[string]int64
	decisions map[string]int64
	seq       int
	flushed   int // spans[:flushed] already exported by Flush (issue #70)
}

func (r *runState) nextSpanID() string {
	r.seq++
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s:%d", r.id, r.seq)))
	return hex.EncodeToString(sum[:8])
}

// Collector folds agent events (the same payloads written to .gif/runs) into
// a span tree run -> turn -> tool plus metric sums. Safe for concurrent use:
// coord subagents and parallel tool calls share one collector per run tree.
type Collector struct {
	cfg      Config
	exporter Exporter
	mu       sync.Mutex
	runs     map[string]*runState
	links    map[string]string // child runID -> parent runID (one trace tree, issue #70)
	closed   bool
	stop     chan struct{}
}

// NewCollector creates a collector with an explicit exporter.
func NewCollector(cfg Config, exp Exporter) *Collector {
	if exp == nil {
		exp = NopExporter{}
	}
	c := &Collector{cfg: cfg.withDefaults(), exporter: exp, runs: map[string]*runState{}, links: map[string]string{}}
	if c.cfg.FlushInterval > 0 {
		c.stop = make(chan struct{})
		go func(stop chan struct{}, interval time.Duration) {
			t := time.NewTicker(interval)
			defer t.Stop()
			for {
				select {
				case <-t.C:
					_ = c.Flush()
				case <-stop:
					return
				}
			}
		}(c.stop, c.cfg.FlushInterval)
	}
	return c
}

// LinkChildRun makes child a child of parent in the same trace (issue #70):
// coord/subagent runs share the coordinator's trace instead of starting a
// fresh one per run. Call before the child's first event.
func (c *Collector) LinkChildRun(childID, parentID string) {
	if c == nil || childID == "" || parentID == "" || childID == parentID {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.links == nil {
		c.links = map[string]string{}
	}
	c.links[childID] = parentID
}

// NewFromConfig returns a collector for cfg, or nil when telemetry is off.
func NewFromConfig(cfg Config, fileDefault string) (*Collector, error) {
	if !cfg.Enabled() {
		return nil, nil
	}
	exp, err := NewExporter(cfg, fileDefault)
	if err != nil {
		return nil, err
	}
	return NewCollector(cfg, exp), nil
}

func (c *Collector) runLocked(runID string, now time.Time) *runState {
	r, ok := c.runs[runID]
	if ok {
		return r
	}
	sum := sha256.Sum256([]byte(runID))
	r = &runState{
		id: runID, traceID: hex.EncodeToString(sum[:16]),
		start: now, turnSpans: map[int]string{},
		tools: map[string]int64{}, decisions: map[string]int64{},
	}
	attrs := []attribute{
		strAttr("gif.run_id", runID),
		strAttr("service.name", "gif"),
		strAttr("service.version", serviceVersion()),
	}
	if c.cfg.Provider != "" {
		attrs = append(attrs, strAttr("gen_ai.provider.name", c.cfg.Provider))
	}
	if c.cfg.Model != "" {
		attrs = append(attrs, strAttr("gen_ai.response.model", c.cfg.Model))
	}
	root := span{
		TraceID: r.traceID, Name: "gif.run", Kind: 1,
		StartTimeUnixNano: nano(now), Attributes: attrs,
	}
	// Child runs (coord/subagents) join the parent's trace (issue #70).
	if parentID, linked := c.links[runID]; linked && parentID != runID {
		parent := c.runLocked(parentID, now)
		r.traceID = parent.traceID
		root.ParentSpanID = parent.runSpanID
		root.Attributes = append(root.Attributes, strAttr("gif.parent_run_id", parentID))
	}
	r.runSpanID = r.nextSpanID()
	root.TraceID = r.traceID
	root.SpanID = r.runSpanID
	r.spans = append(r.spans, root)
	c.runs[runID] = r
	return r
}

func nano(t time.Time) string { return strconv.FormatInt(t.UnixNano(), 10) }

func num(v any) float64 {
	switch n := v.(type) {
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case float64:
		return n
	}
	return 0
}

func str(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// contentAttr is the ONLY path by which prompt/tool text can enter a span:
// explicit opt-in, always through guard.RedactString, always truncated.
func (c *Collector) contentAttr(k, v string) (attribute, bool) {
	if !c.cfg.IncludeContent || v == "" {
		return attribute{}, false
	}
	v = guard.RedactString(v)
	if len(v) > maxContentBytes {
		v = v[:maxContentBytes] + "...[truncated]"
	}
	return strAttr(k, v), true
}

// OnEvent records one agent event. It accepts exactly the payloads the loop
// already emits (system/llm/tool/heal/...); unknown kinds only extend the
// run span's lifetime.
func (c *Collector) OnEvent(runID, kind string, p map[string]any) {
	if c == nil {
		return
	}
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	r := c.runLocked(runID, now)
	r.end = now
	switch kind {
	case "system":
		if a, ok := c.contentAttr("gen_ai.system.task", str(p["task"])); ok {
			r.spans[0].Attributes = append(r.spans[0].Attributes, a)
		}
		if mt := num(p["max_turns"]); mt > 0 {
			r.spans[0].Attributes = append(r.spans[0].Attributes, intAttr("gif.max_turns", int64(mt)))
		}
	case "llm":
		r.totals.AddLLM(p)
		turn := int(num(p["turn"]))
		dur := time.Duration(num(p["duration_ms"])) * time.Millisecond
		start := now.Add(-dur)
		attrs := []attribute{
			intAttr("gif.turn", int64(turn)),
			intAttr("llm.tokens_in", int64(num(p["tokens_in"]))),
			intAttr("llm.tokens_out", int64(num(p["tokens_out"]))),
			intAttr("llm.cached_in", int64(num(p["cached_in"]))),
			dblAttr("gif.tau", num(p["tau"])),
			dblAttr("llm.cost_usd", num(p["cost_usd"])),
			boolAttr("llm.usage_known", p["usage_known"] == true),
			strAttr("gif.prefix_hash", str(p["prefix"])),
			intAttr("llm.duration_ms", int64(num(p["duration_ms"]))),
		}
		if c.cfg.Provider != "" {
			attrs = append(attrs, strAttr("gen_ai.provider.name", c.cfg.Provider))
		}
		if c.cfg.Model != "" {
			attrs = append(attrs, strAttr("gen_ai.response.model", c.cfg.Model))
		}
		if a, ok := c.contentAttr("gen_ai.completion", str(p["text"])); ok {
			attrs = append(attrs, a)
		}
		sp := span{
			TraceID: r.traceID, SpanID: r.nextSpanID(), ParentSpanID: r.runSpanID,
			Name: "gif.llm.turn", Kind: 3,
			StartTimeUnixNano: nano(start), EndTimeUnixNano: nano(now),
			Attributes: attrs, Status: spanStatus{Code: 1},
		}
		r.spans = append(r.spans, sp)
		r.turnSpans[turn] = sp.SpanID
	case "llm_error":
		// Error spans (issue #70): an llm_error must not vanish, and must
		// not look like a successful turn. Status code 2 = OTLP Error.
		turn := int(num(p["turn"]))
		msg := errorMessage(str(p["error"]))
		r.spans = append(r.spans, span{
			TraceID: r.traceID, SpanID: r.nextSpanID(), ParentSpanID: r.turnSpans[turn],
			Name: "gif.llm.error", Kind: 3,
			StartTimeUnixNano: nano(now), EndTimeUnixNano: nano(now),
			Attributes: []attribute{
				intAttr("gif.turn", int64(turn)),
				strAttr("error.type", "llm_error"),
			},
			Status: spanStatus{Code: 2, Message: msg},
		})
		if r.turnSpans[turn] == "" {
			r.spans[len(r.spans)-1].ParentSpanID = r.runSpanID
		}
	case "tool":
		tool := str(p["tool"])
		r.tools[tool]++
		turn := int(num(p["turn"]))
		dur := time.Duration(num(p["duration_ms"])) * time.Millisecond
		start := now.Add(-dur)
		attrs := []attribute{
			strAttr("gen_ai.tool.name", tool),
			intAttr("gif.turn", int64(turn)),
			intAttr("tool.duration_ms", int64(num(p["duration_ms"]))),
		}
		if a, ok := c.contentAttr("gen_ai.tool.arguments", str(p["args"])); ok {
			attrs = append(attrs, a)
		}
		if a, ok := c.contentAttr("gen_ai.tool.result", str(p["result"])); ok {
			attrs = append(attrs, a)
		}
		status := spanStatus{Code: 1}
		if failed, why := toolFailure(p); failed {
			status = spanStatus{Code: 2, Message: errorMessage(why)}
			attrs = append(attrs, strAttr("error.type", "tool_error"))
		}
		r.spans = append(r.spans, span{
			TraceID: r.traceID, SpanID: r.nextSpanID(), ParentSpanID: r.turnSpans[turn],
			Name: "gif.tool " + tool, Kind: 1,
			StartTimeUnixNano: nano(start), EndTimeUnixNano: nano(now),
			Attributes: attrs, Status: status,
		})
	}
}

// RecordDecision counts one policy decision (allow/ask_approved/ask_denied/
// deny) for a tool. Called from the gated wrapper in cmd/gif.
func (c *Collector) RecordDecision(runID, tool, decision string) {
	if c == nil {
		return
	}
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	r := c.runLocked(runID, now)
	r.end = now
	r.decisions[tool+"="+decision]++
}

// errorMessage bounds and redacts an error string for a span status
// (always redacted, even without content opt-in: errors can carry URLs
// with keys, paths and provider payloads).
func errorMessage(s string) string {
	s = strings.TrimSpace(guard.RedactString(s))
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 300 {
		s = s[:300] + "...[truncated]"
	}
	return s
}

// toolFailure reports whether a tool event represents a failed call
// (issue #70): explicit error flag, or the result shapes the loop/policy
// layer produces for failures.
func toolFailure(p map[string]any) (bool, string) {
	if p["error"] == true {
		return true, str(p["result"])
	}
	result := str(p["result"])
	low := strings.ToLower(strings.TrimSpace(result))
	if strings.HasPrefix(low, "tool error") || strings.HasPrefix(low, "policy denied") || strings.HasPrefix(low, "policy:") || strings.HasPrefix(low, "blocked by") {
		return true, result
	}
	return false, ""
}

// Flush exports spans recorded since the last flush/close for every run,
// without closing the collector: long runs survive a crash instead of
// losing everything at Close (issue #70). Metrics are exported at Close.
func (c *Collector) Flush() error {
	if c == nil {
		return nil
	}
	type snapshot struct {
		r     *runState
		spans []span
		from  int
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	var snaps []snapshot
	for _, r := range c.runs {
		spans := append([]span{}, r.spans...)
		from := r.flushed
		if from > len(spans) {
			from = len(spans)
		}
		snaps = append(snaps, snapshot{r, spans, from})
	}
	c.mu.Unlock()
	var firstErr error
	for _, sn := range snaps {
		payload, err := spansPayload(sn.r, sn.spans, sn.from)
		if err == nil {
			err = c.exporter.Export(context.Background(), payload, nil)
		}
		if err != nil && firstErr == nil {
			firstErr = err
			continue
		}
		c.mu.Lock()
		if sn.from == len(sn.spans) && sn.r.flushed < len(sn.spans) {
			sn.r.flushed = len(sn.spans)
		} else if sn.r.flushed < len(sn.spans) && len(sn.spans) > sn.r.flushed {
			// Advance only past what this snapshot exported.
			if len(sn.spans) > sn.r.flushed {
				sn.r.flushed = len(sn.spans)
			}
		}
		c.mu.Unlock()
	}
	return firstErr
}

// Close flushes every run's spans+metrics and stops recording. Export
// failures are returned, never fatal to the caller (cmd/gif logs them).
func (c *Collector) Close() error {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	if c.stop != nil {
		close(c.stop)
		c.stop = nil
	}
	runs := c.runs
	c.runs = map[string]*runState{}
	c.mu.Unlock()

	var firstErr error
	for _, r := range runs {
		traces, err := r.tracesJSONRange(r.flushed)
		if err == nil {
			var metrics []byte
			metrics, err = r.metricsJSON()
			if err == nil {
				err = c.exporter.Export(context.Background(), traces, metrics)
			}
		}
		if err != nil && firstErr == nil {
			firstErr = fmt.Errorf("telemetry export run %s: %w", r.id, err)
		}
	}
	return firstErr
}

func (r *runState) tracesJSON() ([]byte, error) { return r.tracesJSONRange(0) }

// tracesJSONRange renders the root span plus spans[from:] (from<=1 renders
// everything; from>=len renders the root alone as a final heartbeat).
func (r *runState) tracesJSONRange(from int) ([]byte, error) {
	return spansPayload(r, append([]span{}, r.spans...), from)
}

func spansPayload(r *runState, all []span, from int) ([]byte, error) {
	var spans []span
	if len(all) > 0 {
		root := all[0]
		root.EndTimeUnixNano = nano(r.end)
		if root.Status.Code == 0 {
			root.Status.Code = 1
		}
		spans = append(spans, root)
		start := from
		if start < 1 {
			start = 1
		}
		if start < len(all) {
			spans = append(spans, all[start:]...)
		}
	}
	payload := map[string]any{
		"resourceSpans": []any{map[string]any{
			"resource": map[string]any{"attributes": []attribute{
				strAttr("service.name", "gif"),
				strAttr("service.version", serviceVersion()),
			}},
			"scopeSpans": []any{map[string]any{
				"scope": map[string]any{"name": "github.com/KunjShah95/gif/internal/telemetry"},
				"spans": spans,
			}},
		}},
	}
	return json.Marshal(payload)
}

func (r *runState) metricsJSON() ([]byte, error) {
	d := func(v float64) *float64 { return &v }
	iv := func(v int64) *int64 { return &v }
	runAttr := attribute{Key: "gif.run_id", Value: strAttrValue(r.id)}
	metrics := []metric{
		{Name: "gif.tokens.weighted", Unit: "1", Sum: &metricSum{DataPoints: []metricPoint{{AsDouble: d(r.totals.Tau), Attributes: []attribute{runAttr}}}, AggregationTemporality: 2, IsMonotonic: true}},
		{Name: "gif.tokens.cached", Unit: "1", Sum: &metricSum{DataPoints: []metricPoint{{AsInt: iv(int64(r.totals.Cached)), Attributes: []attribute{runAttr}}}, AggregationTemporality: 2, IsMonotonic: true}},
		{Name: "gif.cost.usd", Unit: "USD", Sum: &metricSum{DataPoints: []metricPoint{{AsDouble: d(r.totals.CostUSD), Attributes: []attribute{runAttr}}}, AggregationTemporality: 2, IsMonotonic: true}},
		{Name: "gif.llm.turns", Unit: "1", Sum: &metricSum{DataPoints: []metricPoint{{AsInt: iv(int64(r.totals.Turns)), Attributes: []attribute{runAttr}}}, AggregationTemporality: 2, IsMonotonic: true}},
		{Name: "gif.cache.hit_rate", Unit: "1", Gauge: &metricGauge{DataPoints: []metricPoint{{AsDouble: d(r.totals.CacheRate()), Attributes: []attribute{runAttr}}}}},
	}
	toolPoints := make([]metricPoint, 0, len(r.tools))
	for tool, n := range r.tools {
		toolPoints = append(toolPoints, metricPoint{AsInt: iv(n), Attributes: []attribute{strAttr("gen_ai.tool.name", tool)}})
	}
	if len(toolPoints) > 0 {
		metrics = append(metrics, metric{Name: "gif.tool.calls", Unit: "1", Sum: &metricSum{DataPoints: toolPoints, AggregationTemporality: 2, IsMonotonic: true}})
	}
	decPoints := make([]metricPoint, 0, len(r.decisions))
	for k, n := range r.decisions {
		tool, decision, _ := strings.Cut(k, "=")
		decPoints = append(decPoints, metricPoint{AsInt: iv(n), Attributes: []attribute{strAttr("gen_ai.tool.name", tool), strAttr("gif.policy.decision", decision)}})
	}
	if len(decPoints) > 0 {
		metrics = append(metrics, metric{Name: "gif.policy.decisions", Unit: "1", Sum: &metricSum{DataPoints: decPoints, AggregationTemporality: 2, IsMonotonic: true}})
	}
	payload := map[string]any{
		"resourceMetrics": []any{map[string]any{
			"resource": map[string]any{"attributes": []attribute{
				strAttr("service.name", "gif"),
				strAttr("service.version", serviceVersion()),
			}},
			"scopeMetrics": []any{map[string]any{
				"scope":   map[string]any{"name": "github.com/KunjShah95/gif/internal/telemetry"},
				"metrics": metrics,
			}},
		}},
	}
	return json.Marshal(payload)
}
