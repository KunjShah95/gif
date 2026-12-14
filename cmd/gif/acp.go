package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/KunjShah95/gif/internal/acp"
	"github.com/KunjShah95/gif/internal/config"
	"github.com/KunjShah95/gif/internal/guard"
	"github.com/KunjShah95/gif/internal/heal"
	"github.com/KunjShah95/gif/internal/llm"
	"github.com/KunjShah95/gif/internal/project"
	"github.com/KunjShah95/gif/internal/store"
)

// cmdACP: `gif acp` serves GIF to an editor over JSON-RPC on stdio (a subset
// of the Agent Client Protocol; see internal/acp). Every approval the policy
// gate asks for is forwarded to the editor as session/request_permission.
func cmdACP(args []string) error {
	fs := flag.NewFlagSet("acp", flag.ExitOnError)
	provider := fs.String("provider", "", "LLM provider (or GIF_PROVIDER)")
	model := fs.String("model", "", "model name (or GIF_LLM_MODEL)")
	base := fs.String("base-url", "", "provider base URL")
	fake := fs.Bool("fake", false, "deterministic fake LLM")
	script := fs.String("script", "", "script.json for the fake LLM")
	checker := fs.String("checker", "", "verifiable checker command")
	maxTurns := fs.Int("max-turns", 25, "max agent turns per prompt")
	sbx := fs.Bool("sandbox", false, "run shell tools sandboxed (network off, fs read-only outside the workspace)")
	sbxNet := fs.String("sandbox-allow-net", "", "comma list of hosts the sandboxed commands may reach (macOS backend only)")
	trust := fs.Bool("trust-config", false, "trust workspace-controlled executable config (hooks, allow rules)")
	_ = fs.Parse(args)
	client, err := buildClient(*provider, *model, *fake, *script, *base)
	if err != nil {
		return err
	}
	ag := &acpAgent{client: client, checker: *checker, maxTurns: *maxTurns, trust: *trust, sandbox: *sbx, sandboxNet: splitCommaList(*sbxNet), hist: map[string][]llm.Message{}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	return acp.New(ag, version).Serve(ctx, os.Stdin, os.Stdout)
}

type acpAgent struct {
	client   llm.Client
	checker  string
	maxTurns int
	trust    bool
	sandbox  bool

	sandboxNet []string

	mu   sync.Mutex
	seq  int
	hist map[string][]llm.Message
	// mcp holds per-session MCP servers from session/new|load (#42).
	mcp map[string][]config.MCPServer
}

func (a *acpAgent) mcpFor(id string) []config.MCPServer {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]config.MCPServer{}, a.mcp[id]...)
}

func (a *acpAgent) setMCP(id string, m []config.MCPServer) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.mcp == nil {
		a.mcp = map[string][]config.MCPServer{}
	}
	a.mcp[id] = append([]config.MCPServer{}, m...)
}

// acpPersisted is the on-disk session record enabling session/load (#42):
// <cwd>/.gif/acp/<sessionId>.json with the conversation history (images in
// history are not persisted) and the session's MCP servers.
type acpPersisted struct {
	ID         string             `json:"id"`
	Cwd        string             `json:"cwd"`
	Hist       []llm.Message      `json:"hist"`
	MCPServers []config.MCPServer `json:"mcpServers,omitempty"`
}

func acpPersistPath(cwd, id string) string {
	return filepath.Join(cwd, ".gif", "acp", id+".json")
}

func (a *acpAgent) persistSession(s *acp.Session) {
	a.mu.Lock()
	hist := append([]llm.Message{}, a.hist[s.ID]...)
	mcp := append([]config.MCPServer{}, a.mcp[s.ID]...)
	a.mu.Unlock()
	data, err := json.Marshal(acpPersisted{ID: s.ID, Cwd: s.Cwd, Hist: hist, MCPServers: mcp})
	if err != nil {
		return
	}
	path := acpPersistPath(s.Cwd, s.ID)
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	_ = os.WriteFile(path, data, 0o644)
}

func (a *acpAgent) NewSession(_ context.Context, cwd string, mcp []config.MCPServer) (*acp.Session, error) {
	if cwd == "" {
		cwd = "."
	}
	root, err := absRoot(cwd)
	if err != nil {
		return nil, err
	}
	if _, err := store.Open(root); err != nil {
		return nil, err
	}
	a.mu.Lock()
	a.seq++
	id := fmt.Sprintf("sess_%d", a.seq)
	a.mu.Unlock()
	a.setMCP(id, mcp)
	return &acp.Session{ID: id, Cwd: root, MCPServers: append([]config.MCPServer{}, mcp...)}, nil
}

// LoadSession resumes a persisted session (issue #42): restores its history
// (so the next prompt continues the conversation) and its MCP servers
// (call parameters win when provided), and returns the history for replay.
func (a *acpAgent) LoadSession(_ context.Context, id, cwd string, mcp []config.MCPServer) (*acp.Session, []acp.HistMsg, error) {
	if id == "" {
		return nil, nil, fmt.Errorf("session/load: missing sessionId")
	}
	if cwd == "" {
		return nil, nil, fmt.Errorf("session/load: missing cwd (cannot locate the persisted session)")
	}
	root, err := absRoot(cwd)
	if err != nil {
		return nil, nil, err
	}
	data, err := os.ReadFile(acpPersistPath(root, id))
	if err != nil {
		return nil, nil, fmt.Errorf("unknown session %s (no persisted state in %s)", id, root)
	}
	var rec acpPersisted
	if err := json.Unmarshal(data, &rec); err != nil {
		return nil, nil, fmt.Errorf("session %s corrupt: %w", id, err)
	}
	chosen := rec.MCPServers
	if len(mcp) > 0 {
		chosen = mcp
	}
	a.mu.Lock()
	if a.hist == nil {
		a.hist = map[string][]llm.Message{}
	}
	a.hist[id] = append([]llm.Message{}, rec.Hist...)
	a.mu.Unlock()
	a.setMCP(id, chosen)
	var replay []acp.HistMsg
	for _, m := range rec.Hist {
		if m.Role == "user" || m.Role == "assistant" {
			replay = append(replay, acp.HistMsg{Role: m.Role, Text: m.Content})
		}
	}
	return &acp.Session{ID: id, Cwd: root, MCPServers: append([]config.MCPServer{}, chosen...)}, replay, nil
}

// Editor-backed tool hooks (issue #42), active only when the client
// negotiated the matching capability in initialize.
type acpFSRead struct {
	sink acp.Sink
	ctx  context.Context
}

func (a acpFSRead) ReadTextFile(_ context.Context, absPath string) (string, error) {
	return a.sink.ReadTextFile(a.ctx, absPath)
}

type acpFSWrite struct {
	sink acp.Sink
	ctx  context.Context
}

func (a acpFSWrite) WriteTextFile(_ context.Context, absPath, content string) error {
	return a.sink.WriteTextFile(a.ctx, absPath, content)
}

type acpTerminal struct {
	sink acp.Sink
	ctx  context.Context
}

func (a acpTerminal) RunTerminal(_ context.Context, command, cwd string) (string, int, error) {
	id, err := a.sink.TerminalCreate(a.ctx, command, cwd)
	if err != nil {
		return "", -1, err
	}
	defer func() { _ = a.sink.TerminalRelease(a.ctx, id) }()
	code, err := a.sink.TerminalWaitForExit(a.ctx, id)
	if err != nil {
		_ = a.sink.TerminalKill(a.ctx, id)
		return "", -1, err
	}
	out, err := a.sink.TerminalOutput(a.ctx, id)
	return out, code, err
}

func acpKind(tool string) string {
	switch tool {
	case "read_file", "list_dir", "search", "code_context", "git_diff", "git_status":
		return "read"
	case "write_file", "edit_file":
		return "edit"
	case "run_command", "run_tests":
		return "execute"
	}
	return "other"
}

func (a *acpAgent) Prompt(ctx context.Context, s *acp.Session, text string, images []llm.Image, sink acp.Sink) (string, error) {
	st, err := store.Open(s.Cwd)
	if err != nil {
		return "", err
	}
	runID, err := st.NewRun(text)
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	hist := append([]llm.Message{}, a.hist[s.ID]...)
	a.mu.Unlock()

	var seq int
	streamed := map[int]bool{}
	cfg := runConfig{
		root: s.Cwd, st: st, runID: runID,
		policy:           guard.Policy{Root: s.Cwd},
		checker:          a.checker,
		maxTurns:         a.maxTurns,
		prompt:           true,
		history:          hist,
		systemAppend:     heal.ContextText(s.Cwd, text),
		trustHooks:       a.trust,
		sandbox:          a.sandbox,
		sandboxNet:       a.sandboxNet,
		maxContextTokens: contextTokenBudget(0),
		noLearn:          true,
		images:           images,
		mcpServers:       a.mcpFor(s.ID),
	}
	// Editor capabilities (issue #42): fs reads/writes go through the
	// editor when negotiated; shell commands run in the editor terminal
	// when negotiated (never combined with -sandbox, which keeps the
	// local sandboxed shell).
	if caps := sink.Caps(); caps.FSRead {
		cfg.fsReadHook = acpFSRead{sink: sink, ctx: ctx}
	}
	if caps := sink.Caps(); caps.FSWrite {
		cfg.fsWriteHook = acpFSWrite{sink: sink, ctx: ctx}
	}
	if sink.Caps().Terminal && !a.sandbox {
		cfg.termHook = acpTerminal{sink: sink, ctx: ctx}
	}
	cfg.perms = project.LoadPermissions(s.Cwd, homeDir(), a.trust)
	cfg.onDelta = func(turn int, t string) {
		streamed[turn] = true
		sink.Update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": t}})
	}
	cfg.approveFn = func(tool, reason, args string) bool {
		seq++
		ok, perr := sink.Permission(ctx, acp.PermissionRequest{
			ToolCallID: fmt.Sprintf("approve_%d", seq), Title: tool + ": " + reason, Kind: acpKind(tool), RawInput: args,
		})
		return perr == nil && ok
	}
	cfg.eventHook = func(kind string, p map[string]any) {
		switch kind {
		case "llm":
			turn, _ := p["turn"].(int)
			if t, _ := p["text"].(string); strings.TrimSpace(t) != "" && !streamed[turn] {
				sink.Update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": t}})
			}
		case "tool":
			seq++
			tool, _ := p["tool"].(string)
			args, _ := p["args"].(string)
			result, _ := p["result"].(string)
			status := "completed"
			low := strings.ToLower(result)
			if strings.HasPrefix(low, "tool error") || strings.Contains(low, "policy denied") || strings.HasPrefix(low, "policy:") {
				status = "failed"
			}
			var raw map[string]any
			_ = json.Unmarshal([]byte(args), &raw)
			path, _ := raw["path"].(string)
			title := tool
			if path != "" {
				title += " " + path
			} else if c, _ := raw["command"].(string); c != "" {
				title += " " + c
			}
			content := []map[string]any{}
			switch {
			case tool == "edit_file" && status == "completed" && path != "" && cfg.fsWriteHook == nil:
				// Structured diff (issue #42): reconstruct the pre-image by
				// reverse-applying the edit to the post-edit file. Exact
				// for the single/multi replacement the tool performed;
				// skipped (text fallback) when it cannot be verified.
				if d := acpEditDiff(s.Cwd, path, raw); d != nil {
					content = append(content, d)
				} else if result != "" {
					content = append(content, map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": truncate(result, 4000)}})
				}
			case tool == "write_file" && status == "completed" && path != "":
				// newText only: the prior content is unrecoverable after an
				// overwrite (no pre-image was captured), so oldText is
				// omitted rather than fabricated.
				c, _ := raw["content"].(string)
				content = append(content, map[string]any{"type": "diff", "path": path, "newText": c})
			case result != "":
				if len(result) > 4000 {
					result = result[:4000] + "…"
				}
				content = append(content, map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": result}})
			}
			upd := map[string]any{"sessionUpdate": "tool_call", "toolCallId": fmt.Sprintf("tc_%d", seq), "title": title,
				"kind": acpKind(tool), "status": status, "content": content}
			if json.Valid([]byte(args)) {
				upd["rawInput"] = json.RawMessage(args)
			}
			sink.Update(upd)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	res, rerr := runAgent(ctx, cfg, a.client, text)
	_ = st.Event(runID, "finished", map[string]any{"status": string(res.Status), "turns": res.Turns, "note": res.Note})
	_ = heal.TrackOutcome(s.Cwd, runID)
	if ctx.Err() != nil {
		return "cancelled", nil
	}
	if rerr != nil {
		return "", rerr
	}
	fin := res.Final
	if fin == "" {
		fin = res.Note
	}
	a.mu.Lock()
	if a.hist == nil {
		a.hist = map[string][]llm.Message{}
	}
	h := append(a.hist[s.ID], llm.Message{Role: "user", Content: text}, llm.Message{Role: "assistant", Content: fin})
	if len(h) > 40 {
		h = h[len(h)-40:]
	}
	a.hist[s.ID] = h
	a.mu.Unlock()
	a.persistSession(s) // enables session/load in a later process (#42)
	if res.Status != "done" && res.Turns >= a.maxTurns {
		return "max_turn_requests", nil
	}
	return "end_turn", nil
}

// acpEditDiff reconstructs a structured {oldText,newText} diff for an
// edit_file call by reverse-applying it to the post-edit file (issue #42).
// Returns nil when the pre-image cannot be verified (caller falls back to
// text content). Honours replace_all exactly as the tool did.
func acpEditDiff(cwd, path string, raw map[string]any) map[string]any {
	first := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := raw[k].(string); ok && v != "" {
				return v
			}
		}
		return ""
	}
	oldS, newS := first("old", "old_string"), first("new", "new_string", "content")
	if oldS == "" || newS == "" {
		return nil
	}
	abs := path
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(cwd, path)
	}
	abs = filepath.Clean(abs)
	root := filepath.Clean(cwd)
	if abs != root && !strings.HasPrefix(abs, root+string(filepath.Separator)) {
		return nil
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return nil
	}
	post := string(data)
	var pre string
	if ra, _ := raw["replace_all"].(bool); ra {
		if !strings.Contains(post, newS) {
			return nil
		}
		pre = strings.ReplaceAll(post, newS, oldS)
	} else {
		if !strings.Contains(post, newS) {
			return nil
		}
		pre = strings.Replace(post, newS, oldS, 1)
	}
	return map[string]any{"type": "diff", "path": path, "oldText": pre, "newText": post}
}
