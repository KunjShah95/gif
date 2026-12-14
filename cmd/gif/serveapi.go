package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/KunjShah95/gif/internal/agent"
	"github.com/KunjShah95/gif/internal/config"
	"github.com/KunjShah95/gif/internal/guard"
	"github.com/KunjShah95/gif/internal/heal"
	"github.com/KunjShah95/gif/internal/llm"
	"github.com/KunjShah95/gif/internal/project"
	"github.com/KunjShah95/gif/internal/store"
	"github.com/KunjShah95/gif/internal/worktree"
)

// gif serve-api: a small, documented HTTP API (OpenAPI 3.1 at /openapi.json)
// so editors, dashboards and scripts can start runs and follow their events.
//
// The agent can read files and run commands, and a localhost port is
// reachable from any web page in the user's browser, so the server is locked
// down by default:
//   - a bearer token is ALWAYS required (GIF_API_TOKEN, or a random one is
//     generated and printed once); compared in constant time;
//   - the Host header must match the bound address (DNS-rebinding defence);
//   - any request carrying an Origin header is refused (browser CSRF/CORS);
//   - the workspace is fixed at startup; callers cannot choose paths, base
//     URLs or checker commands (the checker needs -allow-checker);
//   - run concurrency is capped, request bodies are capped;
//   - API keys are never returned, only their source.

type apiRunRequest struct {
	Task     string  `json:"task"`
	Mode     string  `json:"mode,omitempty"` // agent mode: build|plan|readonly
	Provider string  `json:"provider,omitempty"`
	Model    string  `json:"model,omitempty"`
	Checker  string  `json:"checker,omitempty"`
	MaxTurns int     `json:"max_turns,omitempty"`
	MaxUSD   float64 `json:"max_usd,omitempty"`
}

type apiRunner func(ctx context.Context, runID string, req apiRunRequest) (agent.Result, error)

type apiLiveRun struct {
	cancel context.CancelFunc
	done   chan struct{}
}

type apiServer struct {
	root         string
	st           *store.Store
	token        string
	hosts        map[string]bool
	allowChecker bool
	maxTurns     int
	sem          chan struct{}
	runner       apiRunner
	baseCtx      context.Context

	mu   sync.Mutex
	live map[string]*apiLiveRun
}

func newAPIServer(root string, st *store.Store, token string, hosts []string, maxConcurrent int, run apiRunner) *apiServer {
	a := &apiServer{
		root: root, st: st, token: token, hosts: map[string]bool{},
		maxTurns: 25, sem: make(chan struct{}, max(1, maxConcurrent)),
		runner: run, baseCtx: context.Background(), live: map[string]*apiLiveRun{},
	}
	for _, h := range hosts {
		a.hosts[strings.ToLower(h)] = true
	}
	return a
}

// Shutdown cancels every live run and waits for each to finish writing its
// final event, so nothing is still touching the store when the server exits.
func (a *apiServer) Shutdown() {
	a.mu.Lock()
	runs := make([]*apiLiveRun, 0, len(a.live))
	for _, lr := range a.live {
		runs = append(runs, lr)
	}
	a.mu.Unlock()
	for _, lr := range runs {
		lr.cancel()
	}
	for _, lr := range runs {
		<-lr.done
	}
}

func (a *apiServer) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /openapi.json", a.handleOpenAPI)
	mux.HandleFunc("GET /api/health", a.handleHealth)
	mux.HandleFunc("GET /api/providers", a.handleProviders)
	mux.HandleFunc("GET /api/models", a.handleModels)
	mux.HandleFunc("GET /api/runs", a.handleListRuns)
	mux.HandleFunc("POST /api/runs", a.handleCreateRun)
	mux.HandleFunc("GET /api/runs/{id}", a.handleGetRun)
	mux.HandleFunc("GET /api/runs/{id}/events", a.handleEvents)
	mux.HandleFunc("POST /api/runs/{id}/cancel", a.handleCancel)
	return a.guard(mux)
}

// guard enforces host, origin and token checks before any handler runs.
func (a *apiServer) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if !a.hosts[strings.ToLower(r.Host)] {
			apiError(w, 403, "invalid Host header")
			return
		}
		if r.Header.Get("Origin") != "" {
			apiError(w, 403, "browser cross-origin requests are not allowed")
			return
		}
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if r.Header.Get("Authorization") == got || subtle.ConstantTimeCompare([]byte(got), []byte(a.token)) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="gif"`)
			apiError(w, 401, "missing or invalid bearer token")
			return
		}
		if r.Method == http.MethodPost {
			r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		}
		next.ServeHTTP(w, r)
	})
}

func apiJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func apiError(w http.ResponseWriter, status int, msg string) {
	apiJSON(w, status, map[string]any{"error": msg})
}

func (a *apiServer) handleHealth(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	n := len(a.live)
	a.mu.Unlock()
	apiJSON(w, 200, map[string]any{"ok": true, "version": version, "running": n})
}

func (a *apiServer) handleProviders(w http.ResponseWriter, r *http.Request) {
	type row struct {
		Name      string `json:"name"`
		Label     string `json:"label"`
		Region    string `json:"region"`
		BaseURL   string `json:"base_url"`
		KeyNeeded bool   `json:"key_needed"`
		KeySource string `json:"key_source"` // "env X" / "auth store ..." / "" — never the key
	}
	var out []row
	for _, p := range llm.AllProviders() {
		out = append(out, row{p.Name, p.Label, p.Region, p.BaseURL, p.KeyNeeded, llm.KeySource(p)})
	}
	apiJSON(w, 200, out)
}

func (a *apiServer) handleModels(w http.ResponseWriter, r *http.Request) {
	prov := r.URL.Query().Get("provider")
	if prov == "" {
		apiError(w, 400, "provider query parameter is required")
		return
	}
	if _, ok := llm.Lookup(prov); !ok {
		apiError(w, 404, "unknown provider")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	infos, err := llm.ListModelInfos(ctx, prov)
	if err != nil {
		apiError(w, 502, err.Error())
		return
	}
	type row struct {
		ID        string  `json:"id"`
		Context   int     `json:"context"`
		ToolCall  bool    `json:"tool_call"`
		Vision    bool    `json:"vision"`
		Reasoning bool    `json:"reasoning"`
		CostIn    float64 `json:"cost_in_per_m"`
		CostOut   float64 `json:"cost_out_per_m"`
	}
	out := make([]row, 0, len(infos))
	for _, m := range infos {
		out = append(out, row{m.ID, m.Context, m.ToolCall, m.Vision, m.Reasoning, m.CostIn, m.CostOut})
	}
	apiJSON(w, 200, out)
}

func (a *apiServer) isLive(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	_, ok := a.live[id]
	return ok
}

func (a *apiServer) runStatus(id, stored string) string {
	if a.isLive(id) {
		return "running"
	}
	return stored
}

func (a *apiServer) handleListRuns(w http.ResponseWriter, r *http.Request) {
	runs, err := a.st.ListRuns()
	if err != nil {
		apiError(w, 500, err.Error())
		return
	}
	for i := range runs {
		runs[i].Status = a.runStatus(runs[i].ID, runs[i].Status)
	}
	// Optional filters (issue #73): ?status=<effective status> and ?limit=N
	// (newest first, applied after filtering; 0/absent = all, for backward
	// compatibility with clients that expect the full list).
	if status := strings.TrimSpace(r.URL.Query().Get("status")); status != "" {
		filtered := runs[:0]
		for _, ri := range runs {
			if ri.Status == status {
				filtered = append(filtered, ri)
			}
		}
		runs = filtered
	}
	if v := strings.TrimSpace(r.URL.Query().Get("limit")); v != "" {
		limit, err := parseAPILimit(v)
		if err != nil {
			apiError(w, 400, "limit must be a non-negative integer")
			return
		}
		if limit > 0 && len(runs) > limit {
			runs = runs[:limit]
		}
	}
	if runs == nil {
		runs = []store.RunInfo{}
	}
	apiJSON(w, 200, runs)
}

func parseAPILimit(v string) (int, error) {
	n := 0
	for _, c := range v {
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("invalid limit")
		}
		n = n*10 + int(c-'0')
	}
	return n, nil
}

func (a *apiServer) handleCreateRun(w http.ResponseWriter, r *http.Request) {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields() // no workspace / base_url / etc: reject, don't ignore
	var req apiRunRequest
	if err := dec.Decode(&req); err != nil {
		apiError(w, 400, "invalid JSON body: "+err.Error())
		return
	}
	req.Task = strings.TrimSpace(req.Task)
	switch {
	case req.Task == "":
		apiError(w, 400, "task is required")
		return
	case len(req.Task) > 20000:
		apiError(w, 400, "task is too long (max 20000 chars)")
		return
	case req.Checker != "" && !a.allowChecker:
		apiError(w, 403, "checker overrides are disabled (start the server with -allow-checker)")
		return
	case req.MaxTurns < 0 || req.MaxTurns > 100:
		apiError(w, 400, "max_turns must be between 1 and 100")
		return
	case req.MaxUSD < 0:
		apiError(w, 400, "max_usd must be >= 0")
		return
	}
	if req.Provider != "" {
		if _, ok := llm.Lookup(req.Provider); !ok {
			apiError(w, 400, "unknown provider")
			return
		}
	}
	if req.Mode != "" {
		if _, ok := project.LookupMode(req.Mode); !ok {
			apiError(w, 400, "unknown agent mode (want "+project.ModeNames()+")")
			return
		}
	}
	select {
	case a.sem <- struct{}{}:
	default:
		w.Header().Set("Retry-After", "5")
		apiError(w, 429, "too many concurrent runs")
		return
	}
	runID, err := a.st.NewRun(req.Task)
	if err != nil {
		<-a.sem
		apiError(w, 500, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(a.baseCtx, 20*time.Minute)
	lr := &apiLiveRun{cancel: cancel, done: make(chan struct{})}
	a.mu.Lock()
	a.live[runID] = lr
	a.mu.Unlock()
	go func() {
		defer func() {
			cancel()
			a.mu.Lock()
			delete(a.live, runID)
			a.mu.Unlock()
			<-a.sem
			close(lr.done)
		}()
		res, err := a.runner(ctx, runID, req)
		payload := map[string]any{"status": string(res.Status), "turns": res.Turns, "final": res.Final, "note": res.Note}
		if err != nil {
			payload["status"], payload["note"] = "failed", err.Error()
		} else if ctx.Err() != nil && res.Status != agent.StatusDone {
			payload["status"] = "cancelled"
		}
		_ = a.st.Event(runID, "api_finished", payload)
	}()
	apiJSON(w, 202, map[string]any{"id": runID, "status": "running"})
}

func (a *apiServer) validRun(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !store.ValidRunID(id) {
		apiError(w, 400, "invalid run id")
		return "", false
	}
	return id, true
}

func (a *apiServer) handleGetRun(w http.ResponseWriter, r *http.Request) {
	id, ok := a.validRun(w, r)
	if !ok {
		return
	}
	runs, _ := a.st.ListRuns()
	for _, ri := range runs {
		if ri.ID != id {
			continue
		}
		out := map[string]any{"id": ri.ID, "task": ri.Task, "started_at": ri.StartedAt, "turns": ri.Turns,
			"status": a.runStatus(id, ri.Status)}
		evs, _ := a.st.ReadEvents(id)
		for i := len(evs) - 1; i >= 0; i-- {
			if evs[i].Kind == "api_finished" {
				for _, k := range []string{"final", "note"} {
					if v, _ := evs[i].Payload[k].(string); v != "" {
						out[k] = v
					}
				}
				if n, ok := evs[i].Payload["turns"].(float64); ok && n > 0 {
					out["turns"] = int(n)
				}
				if s, _ := evs[i].Payload["status"].(string); s != "" && !a.isLive(id) {
					out["status"] = s
				}
				break
			}
		}
		// Isolated runs return their worktree diff as an artifact
		// (issue #73, parity with serve-a2a's delegated.patch).
		if patch, err := os.ReadFile(filepath.Join(a.st.RunDir(id), "delegated.patch")); err == nil && len(patch) > 0 {
			out["patch"] = string(patch)
			out["artifacts"] = []string{filepath.Join(a.st.RunDir(id), "delegated.patch")}
		}
		apiJSON(w, 200, out)
		return
	}
	apiError(w, 404, "run not found")
}

func (a *apiServer) handleEvents(w http.ResponseWriter, r *http.Request) {
	id, ok := a.validRun(w, r)
	if !ok {
		return
	}
	after := 0
	if v := r.URL.Query().Get("after"); v != "" {
		fmt.Sscan(v, &after)
	}
	if v := r.Header.Get("Last-Event-ID"); v != "" {
		fmt.Sscan(v, &after)
	}
	after = max(0, after)
	wantSSE := strings.Contains(r.Header.Get("Accept"), "text/event-stream")
	if !wantSSE {
		evs, err := a.st.ReadEvents(id)
		if err != nil {
			apiError(w, 500, err.Error())
			return
		}
		if after > len(evs) {
			after = len(evs)
		}
		if evs == nil {
			evs = []store.Event{}
		}
		apiJSON(w, 200, evs[after:])
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		apiError(w, 500, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(200)
	fl.Flush()
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		evs, _ := a.st.ReadEvents(id)
		for ; after < len(evs); after++ {
			b, _ := json.Marshal(evs[after])
			fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", after+1, evs[after].Kind, b)
		}
		fl.Flush()
		if !a.isLive(id) {
			// one more read so events written just before the run ended are not lost
			evs, _ = a.st.ReadEvents(id)
			if after >= len(evs) {
				fmt.Fprint(w, "event: end\ndata: {}\n\n")
				fl.Flush()
				return
			}
			continue
		}
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
		}
	}
}

func (a *apiServer) handleCancel(w http.ResponseWriter, r *http.Request) {
	id, ok := a.validRun(w, r)
	if !ok {
		return
	}
	a.mu.Lock()
	lr := a.live[id]
	a.mu.Unlock()
	if lr == nil {
		apiError(w, 404, "run is not running")
		return
	}
	lr.cancel()
	apiJSON(w, 202, map[string]any{"id": id, "status": "cancelling"})
}

func (a *apiServer) handleOpenAPI(w http.ResponseWriter, r *http.Request) {
	apiJSON(w, 200, openAPISpec())
}

// openAPISpec describes the API (OpenAPI 3.1).
func openAPISpec() map[string]any {
	str := map[string]any{"type": "string"}
	runIDParam := []any{map[string]any{"name": "id", "in": "path", "required": true, "schema": str}}
	errResp := map[string]any{"description": "error", "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/Error"}}}}
	ok := func(desc string, schema any) map[string]any {
		return map[string]any{"description": desc, "content": map[string]any{"application/json": map[string]any{"schema": schema}}}
	}
	ref := func(n string) map[string]any { return map[string]any{"$ref": "#/components/schemas/" + n} }
	arr := func(item any) map[string]any { return map[string]any{"type": "array", "items": item} }
	return map[string]any{
		"openapi":  "3.1.0",
		"info":     map[string]any{"title": "GIF API", "version": strings.TrimPrefix(version, "gif "), "description": "Start and follow GIF agent runs. Bearer token required; loopback only by default."},
		"security": []any{map[string]any{"bearerAuth": []any{}}},
		"paths": map[string]any{
			"/api/health":    map[string]any{"get": map[string]any{"operationId": "health", "responses": map[string]any{"200": ok("server status", ref("Health"))}}},
			"/api/providers": map[string]any{"get": map[string]any{"operationId": "listProviders", "responses": map[string]any{"200": ok("providers and where their key comes from (never the key)", arr(ref("Provider")))}}},
			"/api/models": map[string]any{"get": map[string]any{"operationId": "listModels",
				"parameters": []any{map[string]any{"name": "provider", "in": "query", "required": true, "schema": str}},
				"responses":  map[string]any{"200": ok("models with limits and prices", arr(ref("Model"))), "404": errResp, "502": errResp}}},
			"/api/runs": map[string]any{
				"get": map[string]any{"operationId": "listRuns", "parameters": []any{
					map[string]any{"name": "limit", "in": "query", "schema": map[string]any{"type": "integer", "minimum": 0}, "description": "max runs to return, newest first (0/absent = all)"},
					map[string]any{"name": "status", "in": "query", "schema": str, "description": "filter by effective status (running|done|partial|failed|cancelled|unfinished)"}},
					"responses": map[string]any{"200": ok("runs, newest first", arr(ref("RunInfo"))), "400": errResp}},
				"post": map[string]any{"operationId": "createRun",
					"requestBody": map[string]any{"required": true, "content": map[string]any{"application/json": map[string]any{"schema": ref("RunRequest")}}},
					"responses":   map[string]any{"202": ok("run started", ref("RunStarted")), "400": errResp, "403": errResp, "429": errResp}}},
			"/api/runs/{id}": map[string]any{"get": map[string]any{"operationId": "getRun", "parameters": runIDParam,
				"responses": map[string]any{"200": ok("run status", ref("RunInfo")), "404": errResp}}},
			"/api/runs/{id}/events": map[string]any{"get": map[string]any{"operationId": "runEvents", "parameters": append(append([]any{}, runIDParam...),
				map[string]any{"name": "after", "in": "query", "schema": map[string]any{"type": "integer"}, "description": "skip this many events (also Last-Event-ID)"}),
				"description": "Send Accept: text/event-stream for a live SSE stream that ends with event: end; otherwise a JSON array.",
				"responses": map[string]any{
					"200": map[string]any{"description": "events", "content": map[string]any{
						"application/json":  map[string]any{"schema": arr(ref("Event"))},
						"text/event-stream": map[string]any{"schema": str}}},
					"400": errResp}}},
			"/api/runs/{id}/cancel": map[string]any{"post": map[string]any{"operationId": "cancelRun", "parameters": runIDParam,
				"responses": map[string]any{"202": ok("cancelling", ref("RunStarted")), "404": errResp}}},
		},
		"components": map[string]any{
			"securitySchemes": map[string]any{"bearerAuth": map[string]any{"type": "http", "scheme": "bearer"}},
			"schemas": map[string]any{
				"Error":  map[string]any{"type": "object", "properties": map[string]any{"error": str}},
				"Health": map[string]any{"type": "object", "properties": map[string]any{"ok": map[string]any{"type": "boolean"}, "version": str, "running": map[string]any{"type": "integer"}}},
				"Provider": map[string]any{"type": "object", "properties": map[string]any{"name": str, "label": str, "region": str, "base_url": str,
					"key_needed": map[string]any{"type": "boolean"}, "key_source": str}},
				"Model": map[string]any{"type": "object", "properties": map[string]any{"id": str, "context": map[string]any{"type": "integer"},
					"tool_call": map[string]any{"type": "boolean"}, "vision": map[string]any{"type": "boolean"}, "reasoning": map[string]any{"type": "boolean"},
					"cost_in_per_m": map[string]any{"type": "number"}, "cost_out_per_m": map[string]any{"type": "number"}}},
				"RunRequest": map[string]any{"type": "object", "required": []any{"task"}, "additionalProperties": false, "properties": map[string]any{
					"task": map[string]any{"type": "string", "maxLength": 20000}, "provider": str, "model": str,
					"checker":   map[string]any{"type": "string", "description": "403 unless the server runs with -allow-checker"},
					"mode":      str,
					"max_turns": map[string]any{"type": "integer", "minimum": 1, "maximum": 100}, "max_usd": map[string]any{"type": "number", "minimum": 0}}},
				"RunStarted": map[string]any{"type": "object", "properties": map[string]any{"id": str, "status": str}},
				"RunInfo": map[string]any{"type": "object", "properties": map[string]any{"id": str, "task": str, "started_at": str, "status": map[string]any{"type": "string",
					"description": "running | done | partial | failed | cancelled | unfinished"}, "turns": map[string]any{"type": "integer"}, "final": str, "note": str}},
				"Event": map[string]any{"type": "object", "properties": map[string]any{"kind": str, "payload": map[string]any{"type": "object"}}},
			},
		},
	}
}

func newToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func cmdServeAPI(args []string) error {
	fs := flag.NewFlagSet("serve-api", flag.ExitOnError)
	ws := fs.String("workspace", ".", "workspace root (fixed: API callers cannot choose paths)")
	host := fs.String("host", "127.0.0.1", "bind host (non-loopback requires GIF_API_TOKEN)")
	port := fs.Int("port", 4096, "bind port")
	fake := fs.Bool("fake", false, "deterministic fake LLM")
	script := fs.String("script", "", "script.json for the fake LLM")
	provider := fs.String("provider", "", "default LLM provider")
	model := fs.String("model", "", "default model")
	maxTurns := fs.Int("max-turns", 25, "default max agent turns per run")
	maxUSD := fs.Float64("max-usd", maxUSDBudget(), "default max estimated USD per run (0 = off)")
	concurrency := fs.Int("max-runs", 2, "max concurrent runs")
	isolate := fs.Bool("isolate", true, "run each task in its own temporary git worktree")
	allowChecker := fs.Bool("allow-checker", false, "let API callers set a checker command (it executes on this machine)")
	sandboxOn := fs.Bool("sandbox", false, "run shell tools sandboxed (network off, fs read-only outside the workspace)")
	sandboxNet := fs.String("sandbox-allow-net", "", "comma list of hosts the sandboxed commands may reach (macOS backend only)")
	trustCfg := fs.Bool("trust-config", false, "trust workspace gif.yaml executable settings (checker, providers, prompts) and allow rules")
	_ = fs.Parse(args)
	setFlags := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { setFlags[f.Name] = true })
	root, err := absRoot(*ws)
	if err != nil {
		return err
	}
	st, err := store.Open(root)
	if err != nil {
		return err
	}
	// Profile + trust, exactly like `gif run` (issue #73): a cloned
	// workspace's gif.yaml executable settings only apply when trusted.
	prof, err := config.Load(root)
	if err != nil {
		return fmt.Errorf("gif.yaml: %w", err)
	}
	trusted := *trustCfg || os.Getenv("GIF_TRUST_WORKSPACE_CONFIG") != ""
	if !trusted {
		if prof.BaseURL != "" || prof.Checker != "" || len(prof.MCPServers) > 0 || prof.SystemAppend != "" || prof.Approve || len(prof.Providers) > 0 {
			fmt.Fprintln(os.Stderr, "note: ignoring gif.yaml executable settings (untrusted workspace); pass -trust-config to apply them")
		}
		prof.BaseURL, prof.Checker, prof.MCPServers, prof.SystemAppend, prof.Approve = "", "", nil, "", false
		prof.Providers = nil
	} else {
		for _, e := range llm.RegisterDefs(prof.Providers) {
			fmt.Fprintf(os.Stderr, "warning: gif.yaml providers: %v\n", e)
		}
	}
	effMaxTurns := *maxTurns
	if !setFlags["max-turns"] && prof.MaxTurns > 0 {
		effMaxTurns = prof.MaxTurns
	}
	token := strings.TrimSpace(os.Getenv("GIF_API_TOKEN"))
	generated := false
	if token == "" {
		if !isLoopbackHost(*host) {
			return fmt.Errorf("refusing to serve the API on %s without GIF_API_TOKEN set", *host)
		}
		token, generated = newToken(), true
	}
	if len(token) < 16 {
		return fmt.Errorf("GIF_API_TOKEN is too short (use at least 16 characters)")
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(*host, fmt.Sprint(*port)))
	if err != nil {
		return err
	}
	_, p, _ := net.SplitHostPort(ln.Addr().String())
	hosts := []string{net.JoinHostPort(*host, p)}
	if isLoopbackHost(*host) {
		hosts = []string{"127.0.0.1:" + p, "localhost:" + p, "[::1]:" + p}
	}
	runner := buildAPIRunner(apiRunnerConfig{
		root: root, st: st,
		provider: *provider, model: *model, baseURL: prof.BaseURL,
		fake: *fake, script: *script,
		maxTurns: effMaxTurns, maxUSD: *maxUSD,
		isolate: *isolate, sandbox: *sandboxOn, sandboxNet: splitCommaList(*sandboxNet),
		trusted: trusted, prof: prof,
	})
	api := newAPIServer(root, st, token, hosts, *concurrency, runner)
	api.allowChecker = *allowChecker
	srv := &http.Server{Handler: api.Handler(), ReadHeaderTimeout: 10 * time.Second}
	fmt.Fprintf(os.Stderr, "gif API listening on http://%s  (workspace %s)\n  OpenAPI: http://%s/openapi.json\n", ln.Addr(), root, hosts[0])
	if generated {
		fmt.Fprintf(os.Stderr, "  token (shown once; or set GIF_API_TOKEN): %s\n", token)
	}
	if !isLoopbackHost(*host) {
		fmt.Fprintln(os.Stderr, "  warning: plain HTTP on a non-loopback address; put it behind TLS")
	}
	// Ctrl+C: stop accepting requests, cancel live runs and let them record
	// their final event before exiting.
	sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	go func() {
		<-sigCtx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
	}()
	err = srv.Serve(ln)
	api.Shutdown()
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// apiRunnerConfig carries the server-level defaults for buildAPIRunner
// (issue #73): profile and trust are resolved once at startup in
// cmdServeAPI, exactly like `gif run`; per-request fields win over them.
type apiRunnerConfig struct {
	root            string
	st              *store.Store
	provider, model string // server defaults (flags); "" = env/below
	baseURL         string // trusted gif.yaml base_url ("" = resolver default)
	fake            bool
	script          string
	maxTurns        int
	maxUSD          float64
	isolate         bool
	sandbox         bool
	sandboxNet      []string
	trusted         bool
	prof            config.Config
	perms           *project.PermSet                                 // test injection; nil = load per run
	clientFactory   func(provider, model string) (llm.Client, error) // test injection
}

// buildAPIRunner is the production serve-api runner (issue #73): it honours
// the gif.yaml profile and persisted permissions like `gif run`, supports
// -sandbox, and returns an isolated run's worktree diff as delegated.patch
// (parity with serve-a2a) instead of discarding the edits.
func buildAPIRunner(cfg apiRunnerConfig) apiRunner {
	return func(ctx context.Context, runID string, req apiRunRequest) (agent.Result, error) {
		prov, mod, base := req.Provider, req.Model, cfg.baseURL
		if prov == "" {
			prov = cfg.provider
		}
		if prov == "" && os.Getenv("GIF_PROVIDER") == "" {
			prov = cfg.prof.Provider
		}
		if mod == "" {
			mod = cfg.model
		}
		if mod == "" && os.Getenv("GIF_LLM_MODEL") == "" {
			mod = cfg.prof.Model
		}
		if os.Getenv("GIF_LLM_BASE_URL") != "" {
			base = "" // resolver reads the env var itself
		}
		var client llm.Client
		var err error
		if cfg.clientFactory != nil {
			client, err = cfg.clientFactory(prov, mod)
		} else {
			client, err = buildClient(prov, mod, cfg.fake, cfg.script, base)
		}
		if err != nil {
			return agent.Result{}, err
		}
		taskRoot := cfg.root
		var wt *worktree.Tree
		if cfg.isolate {
			w, werr := worktree.Create(cfg.root)
			switch {
			case werr == nil:
				wt = w
				taskRoot = w.Dir
				defer func() { _ = w.Remove() }()
			case errors.Is(werr, worktree.ErrNotGit):
			default:
				fmt.Fprintf(os.Stderr, "warning: worktree isolation unavailable: %v (using shared workspace)\n", werr)
			}
		}
		turns := req.MaxTurns
		if turns == 0 {
			turns = cfg.maxTurns
		}
		usd := req.MaxUSD
		if usd == 0 {
			usd = cfg.maxUSD
		}
		checker := req.Checker
		if checker == "" {
			checker = cfg.prof.Checker // already stripped unless trusted
		}
		systemAppend := heal.ContextText(cfg.root, req.Task)
		if cfg.prof.SystemAppend != "" {
			systemAppend = cfg.prof.SystemAppend + "\n\n" + systemAppend
		}
		perms := cfg.perms
		if perms == nil {
			// Persisted settings (user + trusted workspace), loaded like
			// cmdRun so allow rules fast-path destructive-pattern commands
			// instead of every API run hitting "needs approval" (issue #73).
			perms = project.LoadPermissions(cfg.root, homeDir(), cfg.trusted)
		}
		res, err := runAgent(ctx, runConfig{
			root: taskRoot, st: cfg.st, runID: runID,
			policy:           guard.Policy{Root: taskRoot}, // no tty: destructive commands need a persisted allow rule
			perms:            perms,
			checker:          checker,
			maxTurns:         turns,
			maxUSD:           usd,
			trustHooks:       cfg.trusted,
			sandbox:          cfg.sandbox,
			sandboxNet:       cfg.sandboxNet,
			otelProvider:     providerName(prov),
			otelModel:        modelName(mod),
			agentMode:        project.NormalizeModeName(req.Mode),
			maxContextTokens: contextTokenBudget(cfg.prof.ContextTokens),
			systemAppend:     systemAppend,
		}, client, req.Task)
		if wt != nil {
			// Capture the patch BEFORE the deferred Remove runs (issue #73).
			if diff, derr := wt.Diff(); derr == nil && strings.TrimSpace(diff) != "" {
				patchPath := filepath.Join(cfg.root, ".gif", "runs", runID, "delegated.patch")
				if mkErr := os.MkdirAll(filepath.Dir(patchPath), 0o755); mkErr == nil {
					_ = os.WriteFile(patchPath, []byte(diff), 0o644)
				}
			}
		}
		return res, err
	}
}
