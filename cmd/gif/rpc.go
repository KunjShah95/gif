package main

// gif rpc / gif run -mode rpc (pi --mode rpc parity, issue #88):
// newline-delimited JSON commands on stdin, JSON responses + streamed
// agent events on stdout. Stdout is protocol-only; diagnostics go to
// stderr. Commands:
//
//	{"id":"1","type":"prompt","message":"...","images":[{"MediaType":"image/png","DataB64":"..."}]}
//	{"id":"2","type":"abort"}
//	{"id":"3","type":"new_session"}
//	{"id":"4","type":"get_state"}
//	{"id":"5","type":"shutdown"}
//
// Responses: {"type":"response","command":<type>,"id":<id>,"success":bool,"data":...|"error":...}
// Events during a prompt: {"type":"event","id":<prompt id>,"event":<kind>,"payload":{...}}

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	"github.com/KunjShah95/gif/internal/config"
	"github.com/KunjShah95/gif/internal/extensions"
	"github.com/KunjShah95/gif/internal/guard"
	"github.com/KunjShah95/gif/internal/heal"
	"github.com/KunjShah95/gif/internal/llm"
	"github.com/KunjShah95/gif/internal/project"
	"github.com/KunjShah95/gif/internal/store"
)

type rpcOptions struct {
	root       string
	st         *store.Store
	client     llm.Client
	checker    string
	maxTurns   int
	sandbox    bool
	sandboxNet []string
	trust      bool
	thinking   string
	agentMode  string // build|plan|readonly ("" = build)
	maxContext int
	perms      *project.PermSet
	extensions []*extensions.Extension
	initHist   []llm.Message
}

type rpcRequest struct {
	ID      json.RawMessage `json:"id,omitempty"`
	Type    string          `json:"type"`
	Message string          `json:"message,omitempty"`
	Images  []llm.Image     `json:"images,omitempty"`
}

func cmdRPC(args []string) error {
	fs := flag.NewFlagSet("rpc", flag.ExitOnError)
	ws := fs.String("workspace", ".", "workspace root")
	provider := fs.String("provider", "", "LLM provider (or GIF_PROVIDER)")
	model := fs.String("model", "", "model name (or GIF_LLM_MODEL)")
	base := fs.String("base-url", "", "provider base URL (or gif.yaml when trusted)")
	fake := fs.Bool("fake", false, "deterministic fake LLM")
	script := fs.String("script", "", "script.json for the fake LLM")
	checker := fs.String("checker", "", "verifiable checker command")
	maxTurns := fs.Int("max-turns", 25, "max agent turns per prompt")
	sbx := fs.Bool("sandbox", false, "run shell tools sandboxed")
	sbxNet := fs.String("sandbox-allow-net", "", "comma list of hosts the sandboxed commands may reach (macOS backend only)")
	trust := fs.Bool("trust-config", false, "trust workspace gif.yaml executable settings")
	thinkingF := fs.String("thinking", "", "reasoning effort: off|minimal|low|medium|high|xhigh|max")
	var extensionPaths listFlag
	fs.Var(&extensionPaths, "extension", "load a JS extension file or dir (repeatable; workspace extensions need -trust-config)")
	agentModeF := fs.String("agent-mode", "", "agent mode: build|plan|readonly (or GIF_AGENT_MODE)")
	_ = fs.Parse(args)
	root, err := absRoot(*ws)
	if err != nil {
		return err
	}
	prof, err := config.Load(root)
	if err != nil {
		return fmt.Errorf("gif.yaml: %w", err)
	}
	trusted := *trust || os.Getenv("GIF_TRUST_WORKSPACE_CONFIG") != ""
	if !trusted {
		prof.BaseURL, prof.Checker, prof.SystemAppend = "", "", ""
	}
	prov, mod := *provider, *model
	if prov == "" && os.Getenv("GIF_PROVIDER") == "" {
		prov = prof.Provider
	}
	if mod == "" && os.Getenv("GIF_LLM_MODEL") == "" {
		mod = prof.Model
	}
	baseURL := *base
	if baseURL == "" && os.Getenv("GIF_LLM_BASE_URL") == "" {
		baseURL = prof.BaseURL
	}
	if *checker == "" {
		*checker = prof.Checker
	}
	agentMode := project.NormalizeModeName(*agentModeF)
	if agentMode == project.ModeBuild && os.Getenv("GIF_AGENT_MODE") != "" {
		agentMode = project.NormalizeModeName(os.Getenv("GIF_AGENT_MODE"))
	}
	if _, ok := project.LookupMode(agentMode); !ok {
		return fmt.Errorf("-agent-mode: invalid mode %q (want %s)", agentMode, project.ModeNames())
	}
	thinking := *thinkingF
	if thinking == "" {
		thinking = os.Getenv("GIF_THINKING")
	}
	if thinking == "" {
		thinking = prof.Thinking
	}
	if !llm.ValidThinkingLevel(thinking) {
		return fmt.Errorf("-thinking: invalid level %q (want off|minimal|low|medium|high|xhigh|max)", thinking)
	}
	client, err := buildClient(prov, mod, *fake, *script, baseURL)
	if err != nil {
		return err
	}
	st, err := store.Open(root)
	if err != nil {
		return err
	}
	opts := rpcOptions{
		root: root, st: st, client: client, checker: *checker, maxTurns: *maxTurns,
		sandbox: *sbx, sandboxNet: splitCommaList(*sbxNet), trust: trusted,
		thinking: thinking, agentMode: agentMode, maxContext: contextTokenBudget(prof.ContextTokens),
		perms: project.LoadPermissions(root, homeDir(), trusted),
	}
	loadedExts, lerr := loadExtensionsFor([]string(extensionPaths), root, trusted)
	if lerr != nil {
		return lerr
	}
	opts.extensions = loadedExts
	return runRPCLoop(context.Background(), os.Stdin, os.Stdout, opts)
}

// rpcPromptDone is sent by a prompt goroutine when its run finishes.
type rpcPromptDone struct {
	id      json.RawMessage
	final   string
	note    string
	status  string
	runID   string
	userMsg llm.Message
	err     error
	aborted bool
}

func runRPCLoop(ctx context.Context, in io.Reader, out io.Writer, opts rpcOptions) error {
	enc := json.NewEncoder(out)
	var wmu sync.Mutex
	writeLine := func(v any) {
		wmu.Lock()
		defer wmu.Unlock()
		_ = enc.Encode(v)
	}
	respond := func(id json.RawMessage, command string, success bool, data any, errMsg string) {
		m := map[string]any{"type": "response", "command": command, "success": success}
		if len(id) > 0 {
			m["id"] = id
		}
		if success {
			m["data"] = data
		} else {
			m["error"] = errMsg
		}
		writeLine(m)
	}
	type cmdLine struct {
		req rpcRequest
		err error
	}
	cmds := make(chan cmdLine, 64)
	go func() {
		sc := bufio.NewScanner(in)
		sc.Buffer(make([]byte, 1<<20), 16<<20)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			var req rpcRequest
			if err := json.Unmarshal([]byte(line), &req); err != nil {
				cmds <- cmdLine{err: err}
				continue
			}
			cmds <- cmdLine{req: req}
		}
		close(cmds)
	}()

	hist := append([]llm.Message{}, opts.initHist...)
	sessionSeq := 0
	sessionID := "rpc-0"
	running := false
	var promptCancel context.CancelFunc
	doneCh := make(chan rpcPromptDone, 1)

	startPrompt := func(req rpcRequest) {
		pctx, cancel := context.WithCancel(ctx)
		promptCancel = cancel
		running = true
		go func() {
			defer cancel()
			runID, nerr := opts.st.NewRun(req.Message)
			if nerr != nil {
				doneCh <- rpcPromptDone{id: req.ID, err: nerr}
				return
			}
			cfg := runConfig{
				root: opts.root, st: opts.st, runID: runID,
				policy:           guard.Policy{Root: opts.root},
				perms:            opts.perms,
				checker:          opts.checker,
				maxTurns:         opts.maxTurns,
				images:           req.Images,
				history:          append([]llm.Message{}, hist...),
				trustHooks:       opts.trust,
				sandbox:          opts.sandbox,
				sandboxNet:       opts.sandboxNet,
				reasoningEffort:  opts.thinking,
				extensions:       opts.extensions,
				agentMode:        opts.agentMode,
				maxContextTokens: opts.maxContext,
				systemAppend:     heal.ContextText(opts.root, req.Message),
				eventHook: func(kind string, p map[string]any) {
					writeLine(map[string]any{"type": "event", "id": req.ID, "event": kind, "payload": p})
				},
			}
			res, rerr := runAgent(pctx, cfg, opts.client, req.Message)
			_ = opts.st.Event(runID, "finished", map[string]any{"status": string(res.Status), "turns": res.Turns, "note": res.Note})
			doneCh <- rpcPromptDone{
				id: req.ID, final: res.Final, note: res.Note, status: string(res.Status), runID: runID,
				userMsg: llm.Message{Role: "user", Content: req.Message, Images: req.Images},
				err:     rerr, aborted: pctx.Err() != nil,
			}
		}()
	}

	for {
		select {
		case <-ctx.Done():
			if promptCancel != nil {
				promptCancel()
			}
			return ctx.Err()
		case done, ok := <-doneCh:
			if !ok {
				return nil
			}
			running = false
			promptCancel = nil
			if done.err != nil {
				respond(done.id, "prompt", false, nil, done.err.Error())
				continue
			}
			final := done.final
			if final == "" {
				final = done.note
			}
			hist = append(hist, done.userMsg, llm.Message{Role: "assistant", Content: final})
			stop := "end_turn"
			if done.aborted {
				stop = "aborted"
			}
			respond(done.id, "prompt", true, map[string]any{"stopReason": stop, "status": done.status, "run_id": done.runID, "final": final}, "")
		case cl, open := <-cmds:
			if !open {
				if promptCancel != nil {
					promptCancel()
				}
				return nil
			}
			if cl.err != nil {
				respond(nil, "parse", false, nil, cl.err.Error())
				continue
			}
			req := cl.req
			switch req.Type {
			case "prompt":
				if running {
					respond(req.ID, "prompt", false, nil, "a prompt is already running")
					continue
				}
				if strings.TrimSpace(req.Message) == "" && len(req.Images) == 0 {
					respond(req.ID, "prompt", false, nil, "prompt needs a message")
					continue
				}
				startPrompt(req)
			case "abort":
				if promptCancel != nil {
					promptCancel()
				}
				respond(req.ID, "abort", true, map[string]any{"aborted": true}, "")
			case "new_session":
				if running {
					respond(req.ID, "new_session", false, nil, "a prompt is already running")
					continue
				}
				hist = nil
				sessionSeq++
				sessionID = fmt.Sprintf("rpc-%d", sessionSeq)
				respond(req.ID, "new_session", true, map[string]any{"session_id": sessionID}, "")
			case "get_state":
				modeName := project.NormalizeModeName(opts.agentMode)
				respond(req.ID, "get_state", true, map[string]any{"running": running, "session_id": sessionID, "messages": len(hist), "mode": modeName}, "")
			case "shutdown":
				if promptCancel != nil {
					promptCancel()
				}
				respond(req.ID, "shutdown", true, map[string]any{"bye": true}, "")
				return nil
			default:
				respond(req.ID, req.Type, false, nil, "unknown command type: "+req.Type)
			}
		}
	}
}
