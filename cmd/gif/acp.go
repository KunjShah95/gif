package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/KunjShah95/gif/internal/acp"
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
	trust := fs.Bool("trust-config", false, "trust workspace-controlled executable config (hooks, allow rules)")
	_ = fs.Parse(args)
	client, err := buildClient(*provider, *model, *fake, *script, *base)
	if err != nil {
		return err
	}
	ag := &acpAgent{client: client, checker: *checker, maxTurns: *maxTurns, trust: *trust, sandbox: *sbx, hist: map[string][]llm.Message{}}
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

	mu   sync.Mutex
	seq  int
	hist map[string][]llm.Message
}

func (a *acpAgent) NewSession(_ context.Context, cwd string) (*acp.Session, error) {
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
	defer a.mu.Unlock()
	a.seq++
	return &acp.Session{ID: fmt.Sprintf("sess_%d", a.seq), Cwd: root}, nil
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

func (a *acpAgent) Prompt(ctx context.Context, s *acp.Session, text string, sink acp.Sink) (string, error) {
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
		maxContextTokens: contextTokenBudget(0),
		noLearn:          true,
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
			case tool == "write_file" && status == "completed" && path != "":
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
	if len(fin) > 500 {
		fin = fin[:500]
	}
	a.mu.Lock()
	h := append(a.hist[s.ID], llm.Message{Role: "user", Content: text}, llm.Message{Role: "assistant", Content: fin})
	if len(h) > 40 {
		h = h[len(h)-40:]
	}
	a.hist[s.ID] = h
	a.mu.Unlock()
	if res.Status != "done" && res.Turns >= a.maxTurns {
		return "max_turn_requests", nil
	}
	return "end_turn", nil
}
