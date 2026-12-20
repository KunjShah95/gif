// GIF (Go Intelligent Fixer) CLI — Phase 1 end-of-day release.
//
// Subcommands:
//
//	run        run the agent on a workspace task (fake, scripted, or real LLM)
//	eval       run golden tasks under evals/tasks (verifiable pass/fail)
//	serve-mcp  serve coding tools over MCP stdio (newline JSON-RPC)
//	restore    roll a workspace back to a checkpoint snapshot
package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/KunjShah95/gif/internal/a2a"
	"github.com/KunjShah95/gif/internal/agent"
	"github.com/KunjShah95/gif/internal/audio"
	"github.com/KunjShah95/gif/internal/commands"
	"github.com/KunjShah95/gif/internal/config"
	"github.com/KunjShah95/gif/internal/coord"
	"github.com/KunjShah95/gif/internal/extensions"
	"github.com/KunjShah95/gif/internal/guard"
	"github.com/KunjShah95/gif/internal/heal"
	"github.com/KunjShah95/gif/internal/learn"
	"github.com/KunjShah95/gif/internal/llm"
	"github.com/KunjShah95/gif/internal/mcp"
	"github.com/KunjShah95/gif/internal/packaging"
	"github.com/KunjShah95/gif/internal/plugins"
	"github.com/KunjShah95/gif/internal/project"
	"github.com/KunjShah95/gif/internal/ptc"
	"github.com/KunjShah95/gif/internal/rag"
	"github.com/KunjShah95/gif/internal/sandbox"
	"github.com/KunjShah95/gif/internal/store"
	"github.com/KunjShah95/gif/internal/telemetry"
	"github.com/KunjShah95/gif/internal/tools"
	"github.com/KunjShah95/gif/internal/toolsearch"
	"github.com/KunjShah95/gif/internal/tui"
	"github.com/KunjShah95/gif/internal/websearch"
	"github.com/KunjShah95/gif/internal/worktree"
)

const version = "gif 0.15.0"

var stdinReader = bufio.NewReader(os.Stdin)

func main() {
	if len(os.Args) < 2 {
		usage()
		return
	}
	registerUserProviders()
	var err error
	switch os.Args[1] {
	case "run":
		err = cmdRun(os.Args[2:])
	case "eval":
		err = cmdEval(os.Args[2:])
	case "serve-mcp":
		err = cmdServeMCP(os.Args[2:])
	case "restore":
		err = cmdRestore(os.Args[2:])
	case "sessions":
		err = cmdSessions(os.Args[2:])
	case "replay":
		err = cmdReplay(os.Args[2:])
	case "stats":
		err = cmdStats(os.Args[2:])
	case "mcp":
		err = cmdMCP(os.Args[2:])
	case "privacy":
		err = cmdPrivacy(os.Args[2:])
	case "catalog":
		err = cmdCatalog(os.Args[2:])
	case "serve-api":
		err = cmdServeAPI(os.Args[2:])
	case "update":
		err = cmdUpdate(os.Args[2:])
	case "providers":
		err = cmdProviders(os.Args[2:])
	case "models":
		err = cmdModels(os.Args[2:])
	case "doctor":
		err = cmdDoctor(os.Args[2:])
	case "auth":
		err = cmdAuth(os.Args[2:])
	case "index":
		err = cmdIndex(os.Args[2:])
	case "sleep":
		err = cmdSleep(os.Args[2:])
	case "improve":
		err = cmdImprove(os.Args[2:])
	case "skills":
		err = cmdSkills(os.Args[2:])
	case "a2a-card":
		err = cmdA2ACard(os.Args[2:])
	case "serve-a2a":
		err = cmdServeA2A(os.Args[2:])
	case "acp":
		err = cmdACP(os.Args[2:])
	case "rpc":
		err = cmdRPC(os.Args[2:])
	case "attach":
		err = cmdAttach(os.Args[2:])
	case "delegate":
		err = cmdDelegate(os.Args[2:])
	case "tts":
		err = cmdTTS(os.Args[2:])
	case "stt":
		err = cmdSTT(os.Args[2:])
	case "package", "pkg":
		err = cmdPackage(os.Args[2:])
	case "evaltable":
		err = cmdEvalTable(os.Args[2:])
	case "evalcmp":
		err = cmdEvalCmp(os.Args[2:])
	case "packaging":
		err = cmdPackaging(os.Args[2:])
	case "version", "--version":
		fmt.Println(version)
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Printf(`GIF %s — Go Intelligent Fixer (self-healing coding agent)

Usage:
  gif improve -real [-rounds N] [-evolve]   gated recursive self-improvement (see: gif improve -h)
  gif skills [list|view|rm|rollback|curate|export|import]   skills the agent learned
  gif run -task "..." [-workspace DIR] [-fake | -script script.json]
                     [-provider NAME -model NAME] [-tui] [-image pic.png ...]
                     [-speak] [-voice] [-checker "go test ./..."] [-mcp] [-approve] [-max-turns N]
                     [-resume RUNID] [-c] [-p "prompt"] [--output-format text|json|stream-json]
                     [-agent-mode build|plan|readonly]  (gif.yaml in the workspace sets defaults)
  echo "fix the bug" | gif run [-workspace DIR]   pipe a task via stdin (non-interactive)
  gif eval [-tasks DIR] [-mcp]
  gif serve-mcp [-workspace DIR]
  gif restore [-workspace DIR] -run RUNID -seq N
  gif sessions [-workspace DIR] [-json]   list past runs (all local, resumable)
  gif replay [-workspace DIR] RUNID        re-run a recorded run offline in a disposable copy and diff it
  gif stats [-workspace DIR] [-json]      token, cost and token-savings totals across runs
  gif mcp [list|add NAME CMD|URL|remove NAME]   manage external MCP servers in gif.yaml
  gif privacy [-workspace DIR]           show where data is stored and what leaves the device
  gif update [-check] [-y] [-force]     check for and install the latest gif release
  gif catalog [refresh|info]        opt-in models.dev catalog: real limits + prices for budgets
  gif providers                     list LLM providers (OpenAI-compatible)
  gif models [-provider NAME]       list models from a provider (Ollama: local tags)
  gif doctor [-provider NAME -model ID -workspace DIR]
                                      diagnose provider connection/env (keys, model, server, voice, terminal)
  gif auth <login|list|logout> [-provider NAME]
                                      store/check/remove API keys (auth.json, 0600)
  gif run (no -task)                interactive REPL: type tasks, /help slash commands
  gif tts -text "..." [-out f.mp3] [-play]
  gif stt -file recording.wav       print transcript
  gif index [-query "..."]          build code index (+context pack)
  gif sleep                         sleep-time consolidation -> lessons.json
  gif a2a-card                      print this agent's A2A Agent Card
  gif serve-a2a [-port N]           serve GIF as an A2A agent (HTTP)
  gif serve-api [-port N]           HTTP API + OpenAPI spec (token-protected, loopback): start runs, stream events
  gif rpc [-workspace DIR]          newline-JSON RPC transport (prompt/abort over stdin/stdout)
  gif attach [-task "..." | -run ID | -list] [-server URL -token T]  thin client for gif serve-api
  gif package validate|install|list|remove|cost|catalog   plugin packages (skills+commands+hooks+MCP), holding-cost report
  gif evaltable [-o table.md] reports/*.json   merge gif eval -out reports into an ablation table
  gif evalcmp baseline.json candidate.json      compare two eval reports; fail on pass/cost/tau regression
  gif packaging -version X.Y.Z -checksums FILE -out DIR   render Homebrew/Scoop/Winget manifests
  gif delegate -url URL -task "..." delegate a task to an A2A agent
  gif run -plan -task "..."         plan-and-execute multi-step run

LLM env: GIF_PROVIDER, GIF_LLM_MODEL, GIF_LLM_BASE_URL, GIF_LLM_API_KEY,
         or provider keys (OPENAI_API_KEY, DEEPSEEK_API_KEY, MISTRAL_API_KEY,
         GEMINI_API_KEY, XAI_API_KEY, OPENROUTER_API_KEY, SARVAM_API_KEY, ...)
Voice env: GIF_TTS_PROVIDER, GIF_STT_PROVIDER, GIF_TTS_MODEL, GIF_STT_MODEL, GIF_AUDIO_LANG
`, version)
}

func absRoot(ws string) (string, error) {
	abs, err := filepath.Abs(ws)
	if err != nil {
		return "", err
	}
	return filepath.Clean(abs), nil
}

// gated wraps raw tool execution with policy + audit + checkpoint + one
// retry for non-mutating failures (healing L0/L1/L3 wiring, doc 06).
func gated(runID string, st *store.Store, pol guard.Policy, root string, prompt bool, approveFn func(tool, reason, args string) bool, onDecision func(tool, decision string), exec agent.ToolFunc) agent.ToolFunc {
	seq := 0
	return func(ctx context.Context, call llm.ToolCall) (string, error) {
		call = tools.NormalizeCall(call)
		dec, reason := pol.Check(call.Name, call.Args)
		_ = st.Audit(runID, call.Name, dec.String(), reason+" args="+truncate(string(call.Args), 200))
		_ = st.Event(runID, "policy", map[string]any{"tool": call.Name, "decision": dec.String(), "reason": reason})
		record := func(decision string) {
			if onDecision != nil {
				onDecision(call.Name, decision)
			}
		}
		if dec == guard.Deny {
			record("deny")
			return fmt.Sprintf("policy denied (%s): %s. Choose a different approach.", call.Name, reason), nil
		}
		if dec == guard.Ask {
			approved := false
			switch {
			case approveFn != nil:
				approved = approveFn(call.Name, reason, truncate(string(call.Args), 300))
			case prompt:
				fmt.Fprintf(os.Stderr, "\n[policy] %s: %s\n  args: %s\n  approve? [y/N] ", call.Name, reason, truncate(string(call.Args), 300))
				line, _ := stdinReader.ReadString('\n')
				approved = strings.HasPrefix(strings.ToLower(strings.TrimSpace(line)), "y")
			default:
				record("ask_no_prompt")
				return "policy: needs approval but prompts are disabled (non-interactive). Re-run with -approve if intended.", nil
			}
			if !approved {
				record("ask_denied")
				return "policy: human denied this action. Choose a different approach.", nil
			}
			record("ask_approved")
		}
		if dec == guard.Allow {
			record("allow")
		}
		needsCheckpoint := tools.Mutating(call.Name) || (pol.ExtraTools[call.Name] && guard.LooksMutating(call.Name))
		if needsCheckpoint {
			seq++
			dest := st.CheckpointDir(runID, seq)
			if err := heal.Snapshot(root, dest); err != nil {
				return "", fmt.Errorf("checkpoint failed: %w", err)
			}
			_ = st.Event(runID, "heal", map[string]any{"action": "checkpoint", "seq": seq, "tool": call.Name})
		}
		out, err := exec(ctx, call)
		if err != nil && !needsCheckpoint {
			_ = st.Event(runID, "heal", map[string]any{"action": "retry_once", "tool": call.Name, "error": err.Error()})
			if out2, err2 := exec(ctx, call); err2 == nil {
				out, err = out2, nil
			}
		}
		return out, err
	}
}

// hooked runs PreToolUse/PostToolUse hooks around the gated tool function.
// A blocking PreToolUse hook short-circuits the call (never executed, never
// checkpointed); hook activity is audited like any other decision.
func hooked(cfg runConfig, home string, next agent.ToolFunc) agent.ToolFunc {
	hk, warns := project.LoadHooks(cfg.root, home, cfg.trustHooks)
	for _, w := range warns {
		fmt.Fprintln(os.Stderr, "[hooks]", w)
	}
	return hookedWith(cfg, hk, next)
}

// hookedWith is hooked with already-loaded hooks, so a caller that needs to
// know whether hooks are active (e.g. to enable parallel read-only calls) can
// load them once.
func hookedWith(cfg runConfig, hk project.Hooks, next agent.ToolFunc) agent.ToolFunc {
	// Always normalize cross-harness tool aliases before rules/hooks/gating.
	return func(ctx context.Context, call llm.ToolCall) (string, error) {
		call = tools.NormalizeCall(call)
		if hk.Empty() && cfg.rules.Empty() {
			return next(ctx, call)
		}
		if why := cfg.rules.Check(call.Name, call.Args); why != "" {
			_ = cfg.st.Audit(cfg.runID, call.Name, "deny", why)
			return "policy denied: " + why + ". Choose a different approach.", nil
		}
		var args any
		_ = json.Unmarshal(call.Args, &args)
		pl := map[string]any{"tool": call.Name, "args": args, "workspace": cfg.root}
		// Hooks run inside the sandbox when -sandbox is on (issue #65);
		// RunSandboxed fails closed instead of running a hook unwrapped.
		runHook := func(event string) (bool, string) {
			if cfg.sandbox {
				return hk.RunSandboxed(ctx, event, cfg.root, call.Name, pl, cfg.sandboxNet)
			}
			return hk.Run(ctx, event, cfg.root, call.Name, pl)
		}
		if blocked, msg := runHook("PreToolUse"); blocked {
			_ = cfg.st.Audit(cfg.runID, call.Name, "deny", msg)
			return msg + ". Choose a different approach.", nil
		}
		out, err := next(ctx, call)
		pl["result"] = truncate(out, 4000)
		pl["error"] = err != nil
		if _, msg := runHook("PostToolUse"); msg != "" {
			out += "\n[hook] " + msg
		}
		return out, err
	}
}

// hasChecker reports whether a real verifier exists. Without one the
// verifier trivially passes, so checking after every tool turn would end the
// run after the first tool call; only the model's own completion claim may
// stop such runs.
func hasChecker(root, checker string) bool {
	if checker != "" {
		return true
	}
	_, err := os.Stat(filepath.Join(root, "go.mod"))
	return err == nil
}

func verifier(root, checker string, st *store.Store, runID string) agent.Verify {
	if checker == "" {
		if _, err := os.Stat(filepath.Join(root, "go.mod")); err == nil {
			checker = "go test ./..."
		} else {
			return func(context.Context) bool { return true } // no checker: model-claim stop (documented)
		}
	}
	return func(ctx context.Context) bool {
		_, err := tools.RunShell(ctx, root, checker, 120*time.Second)
		pass := err == nil
		if st != nil && runID != "" {
			_ = st.Event(runID, "checker", map[string]any{"command": checker, "pass": pass})
		}
		return pass
	}
}

// verifierWithDetail is verifier plus checker output for model recovery.
// When sandboxOn is set the checker itself runs under the sandbox wrapper
// (issue #43): an unavailable sandbox fails closed (pass=false) rather than
// running the checker unsandboxed.
func verifierWithDetail(root, checker string, st *store.Store, runID string, sandboxOn bool, allowNet []string) func(context.Context) (bool, string) {
	if checker == "" {
		if _, err := os.Stat(filepath.Join(root, "go.mod")); err == nil {
			checker = "go test ./..."
		} else {
			return func(context.Context) (bool, string) { return true, "" }
		}
	}
	return func(ctx context.Context) (bool, string) {
		cmdStr := checker
		if sandboxOn {
			wrapped, werr := sandbox.WrapWithOpts(root, checker, sandbox.WrapOpts{AllowNet: allowNet})
			if werr != nil {
				return false, "sandbox requested but unavailable on this host (" + werr.Error() + "); checker not run"
			}
			cmdStr = wrapped
		}
		out, err := tools.RunShell(ctx, root, cmdStr, 120*time.Second)
		pass := err == nil
		if st != nil && runID != "" {
			_ = st.Event(runID, "checker", map[string]any{"command": checker, "pass": pass, "output": truncate(out, 2000)})
		}
		return pass, out
	}
}

func loadScript(path string) (*llm.Fake, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var script []llm.Response
	if err := json.Unmarshal(data, &script); err != nil {
		return nil, fmt.Errorf("script: %w", err)
	}
	if len(script) == 0 {
		return nil, fmt.Errorf("script: empty")
	}
	return &llm.Fake{Script: script}, nil
}

// listFlag collects repeatable string flags (-image a.png -image b.png).
type listFlag []string

func (l *listFlag) String() string { return strings.Join(*l, ",") }
func (l *listFlag) Set(v string) error {
	*l = append(*l, v)
	return nil
}

// contextTokenBudget reads GIF_CONTEXT_TOKENS (default 100000, 0 = off).
// fallback (e.g. gif.yaml context_tokens) is used when the env var is unset.
func contextTokenBudget(fallback int) int {
	if v := os.Getenv("GIF_CONTEXT_TOKENS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	if fallback > 0 {
		return fallback
	}
	return 100000
}

// compactSoftRatio is the fraction of the context budget at which history is
// compacted (report §3.5: 0.6 with retrieval). GIF_COMPACT_SOFT overrides;
// 1 restores compaction at the hard limit.
func compactSoftRatio() float64 {
	if v := os.Getenv("GIF_COMPACT_SOFT"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 {
			return f
		}
	}
	return 0.6
}

// maxUSDBudget reads GIF_MAX_USD (0 = off).
func maxUSDBudget() float64 {
	if v := os.Getenv("GIF_MAX_USD"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
	}
	return 0
}

// splitCommaList splits a comma flag value, trimming blanks.
func splitCommaList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if t := strings.TrimSpace(part); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// parseAblate parses the -ablate flag list (heal,retry,loopblock,detail,memory,rag).
func parseAblate(s string) map[string]bool {
	valid := map[string]bool{"heal": true, "retry": true, "loopblock": true, "detail": true, "memory": true, "rag": true, "prune": true, "learn": true,
		"tool_search": true, "ptc": true, "compaction": true, "coord": true, "stall": true}
	out := map[string]bool{}
	for _, part := range strings.Split(s, ",") {
		p := strings.ToLower(strings.TrimSpace(part))
		if p == "" {
			continue
		}
		if !valid[p] {
			fmt.Fprintf(os.Stderr, "warning: unknown ablation %q (valid: heal,retry,loopblock,detail,memory,rag,prune,learn,tool_search,ptc,compaction,coord,stall)\n", p)
			continue
		}
		out[p] = true
	}
	return out
}

func applyAblate(cfg *runConfig, ablate map[string]bool, maxUSD float64) {
	cfg.noRetry = ablate["heal"] || ablate["retry"]
	cfg.noLoopBlock = ablate["heal"] || ablate["loopblock"]
	cfg.noStallExit = ablate["heal"] || ablate["stall"]
	cfg.noHealReflect = ablate["heal"] || ablate["reflect"]
	cfg.noDetail = ablate["detail"]
	cfg.noPrune = ablate["heal"] || ablate["prune"]
	cfg.noMemory = ablate["memory"]
	cfg.noRAG = ablate["rag"]
	cfg.noLearn = ablate["learn"]
	cfg.noToolSearch = ablate["tool_search"]
	cfg.noPTC = ablate["ptc"]
	cfg.noCoord = ablate["coord"]
	if ablate["compaction"] {
		cfg.maxContextTokens = 0 // no compaction, no history_search
	}
	cfg.maxUSD = maxUSD
}

func providerName(flagVal string) string {
	if flagVal != "" {
		return flagVal
	}
	if e := os.Getenv("GIF_PROVIDER"); e != "" {
		return e
	}
	return "openai"
}

func modelName(flagVal string) string {
	if flagVal != "" {
		return flagVal
	}
	return os.Getenv("GIF_LLM_MODEL")
}

func buildClient(provider, model string, fake bool, script, baseURL string) (llm.Client, error) {
	switch {
	case script != "":
		return loadScript(script)
	case fake:
		return &llm.Fake{Script: []llm.Response{{Text: "fake run complete"}}}, nil
	default:
		if modelName(model) == "" {
			return nil, fmt.Errorf("no model: pass -model, set GIF_LLM_MODEL, or use -fake (try: gif providers / gif models)")
		}
		cc, _, err := llm.ResolveChatClientWithBase(providerName(provider), modelName(model), baseURL)
		if err != nil {
			return nil, err
		}
		return cc, nil
	}
}

// workspaceFiles lists workspace-relative files (depth ≤3, cap 300) for
// the session sidebar / @-mention completion.
func workspaceFiles(root string) []string {
	var out []string
	skip := map[string]bool{".git": true, ".gif": true, "vendor": true, "node_modules": true}
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || len(out) >= 300 {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		depth := len(strings.Split(rel, string(filepath.Separator)))
		if info.IsDir() {
			if skip[info.Name()] || depth > 3 {
				return filepath.SkipDir
			}
			return nil
		}
		if depth <= 3 {
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	return out
}

// loadImages reads image files into llm.Image values (base64) for vision.
func loadImages(paths []string) ([]llm.Image, error) {
	var out []llm.Image
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("image %s: %w", p, err)
		}
		// Sniff the real type, downscale oversized pictures, enforce limits.
		mt, norm, err := llm.NormalizeImage(data)
		if err != nil {
			return nil, fmt.Errorf("image %s: %w", p, err)
		}
		out = append(out, llm.Image{MediaType: mt, DataB64: base64.StdEncoding.EncodeToString(norm)})
	}
	return out, nil
}

// warnNoVision tells the user when images are attached but the selected
// model is known not to accept them (they would be silently ignored).
func warnNoVision(provider, model string, n int) {
	if n == 0 || model == "" {
		return
	}
	if info, ok := llm.CatalogLookup(providerName(provider), modelName(model)); ok && !info.Vision {
		fmt.Fprintf(os.Stderr, "warning: %d image(s) attached but %s has no vision support — pick a vision model (gif models)\n", n, model)
	}
}

// speakText synthesises speech for text and plays it (best effort).
func speakText(text string) {
	client, err := audio.FromEnv(os.Getenv("GIF_TTS_PROVIDER"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "tts unavailable:", err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	data, ext, err := client.Speak(ctx, text)
	if err != nil {
		fmt.Fprintln(os.Stderr, "tts error:", err)
		return
	}
	path, played, err := audio.Play(ctx, data, ext)
	if err != nil {
		fmt.Fprintln(os.Stderr, "tts playback error:", err)
	}
	fmt.Printf("tts: saved=%s played=%v\n", path, played)
}

// recordTask captures one microphone dictation (Enter start / Enter stop in a
// plain terminal) and transcribes it with the configured STT provider.
func recordTask(ctx context.Context) (string, error) {
	stt, err := audio.FromEnv(os.Getenv("GIF_STT_PROVIDER"))
	if err != nil {
		return "", err
	}
	fmt.Fprint(os.Stderr, "Press Enter to START recording…")
	_, _ = stdinReader.ReadString('\n')
	rec, err := audio.StartRecorder(ctx)
	if err != nil {
		return "", err
	}
	fmt.Fprint(os.Stderr, "● recording — press Enter to STOP…")
	_, _ = stdinReader.ReadString('\n')
	data, err := rec.Stop()
	if err != nil {
		return "", err
	}
	text, err := stt.Transcribe(ctx, data, "recording.wav")
	fmt.Fprintf(os.Stderr, "\ntranscribed: %s\n", text)
	return text, err
}

type runConfig struct {
	root            string
	st              *store.Store
	runID           string
	policy          guard.Policy
	checker         string
	useMCP          bool
	mcpHTTP         string
	mcpServers      []config.MCPServer
	skills          []plugins.Skill
	maxTurns        int
	images          []llm.Image
	prompt          bool
	eventHook       func(kind string, payload map[string]any)
	inbox           func() []string // steering messages for a task session
	systemAppend    string
	systemOverride  string // replaces the default preamble when non-empty
	trustHooks      bool   // workspace .gif/hooks.json may run
	rules           project.Rules
	perms           *project.PermSet                       // persisted allow/ask/deny rules
	clientFor       func(model string) (llm.Client, error) // client for a named subagent model
	workerClient    llm.Client                             // two-model routing: cheaper model for task sessions
	plannerClient   llm.Client                             // per-role routing (issue #82): planner calls; nil = main client
	reflectClient   llm.Client
	reasoningEffort string
	formatter       string                  // format-on-save command template (tools.Registry.Formatter)                  // thinking level forwarded on main-loop calls (pi parity)
	extensions      []*extensions.Extension // JS extensions (pi parity #87)                             // per-role routing (issue #82): post-run reflection; nil = main client
	depth           int                     // >0 = inside a task session (cannot delegate)
	coordAsync      bool                    // expose task_create/list/report/cancel/retry/review
	coordMgr        *coord.Manager          // shared coordinator manager (for child-session comms)
	history         []llm.Message
	agentMode       string // build|plan|readonly (project.LookupMode; "" = build)
	// onShellOutput, when set, receives live shell-output chunks in
	// addition to the stored shell_output events (display only).
	onShellOutput    func(chunk string)
	userInbox        func() []string // /steer messages typed in the TUI mid-run
	compactFocus     string          // /compact <focus>: emphasis for the summary
	forceCompact     bool            // /compact: compact the history once before the run
	maxContextTokens int
	onDelta          func(turn int, text string) // stream fragments to the TUI
	approveFn        func(tool, reason, args string) bool
	// Ablations + cost budget (eval harness, docs/25)
	websearch                                                             websearch.Config // opt-in web_search/web_fetch
	noLearn, noReflect                                                    bool             // learning loop off / no post-run reflection call
	learnRoot                                                             string           // where skills+memory live (default: root; eval uses the origin workspace)
	noRetry, noLoopBlock, noDetail, noMemory, noRAG, noPrune, noStallExit bool
	noHealReflect                                                         bool     // ablate heal/reflect: no in-loop critic/stall (issue #77)
	noToolSearch, noPTC, noCoord                                          bool     // mechanism ablations (docs/25)
	sandbox                                                               bool     // agent shell/git tools run sandboxed (-sandbox)
	sandboxNet                                                            []string // sandbox network allowlist (-sandbox-allow-net)
	bloatTools                                                            int      // eval only: synthetic extension tools so Tool Search has something to defer
	maxUSD                                                                float64
	// Opt-in OpenTelemetry export (issue #48); empty = GIF_OTEL_* env.
	otelExporter, otelEndpoint, otelFile string
	otelProvider, otelModel              string
	telCollector                         *telemetry.Collector // shared with coord/subagent runs (issue #70)
	otelContent                          bool
	memScope                             string // forced learn memory scope (agent:<name>) for isolated subagents
	// ACP editor hooks (issue #42): fs reads/writes + terminal via the editor.
	fsReadHook  tools.FSReader
	fsWriteHook tools.FSWriter
	termHook    tools.TerminalRunner
}

// planReplansFor bounds in-flight re-planning (issue #77): 2 revised
// plans where budget allows, 0 when the heal ablation disables it.
func planReplansFor(cfg runConfig) int {
	if cfg.noHealReflect {
		return 0
	}
	return 2
}

// plannerClientFor picks the planner-role client for RunPlan (issue #82):
// the configured planner model when set, otherwise the main client, so
// unset roles behave identically to a single-model run.
func plannerClientFor(cfg runConfig, client llm.Client) llm.Client {
	if cfg.plannerClient != nil {
		return cfg.plannerClient
	}
	return client
}

// compactSummarizer picks the model that writes compaction checkpoints
// (pi-style structured summary): the summarise/reflect role model when set,
// else the main model. A scripted fake main client gets none (a summary call
// would consume its fixed script); GIF_COMPACT_SUMMARY=off keeps compaction
// deterministic.
func compactSummarizer(cfg runConfig, client llm.Client) func(context.Context, string) (string, error) {
	if strings.EqualFold(os.Getenv("GIF_COMPACT_SUMMARY"), "off") {
		return nil
	}
	c := cfg.reflectClient
	if c == nil {
		if _, fake := client.(*llm.Fake); fake {
			return nil
		}
		c = client
	}
	return agent.LLMSummarizer(c)
}

// clientSeesImages decides whether read_file may hand images to the model:
// GIF_TOOL_IMAGES=on|off overrides; Anthropic models all take images;
// other providers need a catalog entry marked vision.
func clientSeesImages(client llm.Client) bool {
	switch strings.ToLower(os.Getenv("GIF_TOOL_IMAGES")) {
	case "on", "1", "true":
		return true
	case "off", "0", "false":
		return false
	}
	switch c := client.(type) {
	case *llm.AnthropicClient:
		return true
	case *llm.HTTPClient:
		info, ok := llm.CatalogLookup(c.Provider, c.Model)
		return ok && info.Vision
	}
	return false
}

// withFocus prepends /compact instructions to the summarizer's input.
func withFocus(s func(context.Context, string) (string, error), focus string) func(context.Context, string) (string, error) {
	if s == nil || strings.TrimSpace(focus) == "" {
		return s
	}
	return func(ctx context.Context, transcript string) (string, error) {
		return s(ctx, "Summary focus requested by the user: "+focus+"\n\n"+transcript)
	}
}

func joinNonEmpty(sep string, parts ...string) string {
	var keep []string
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			keep = append(keep, p)
		}
	}
	return strings.Join(keep, sep)
}

func runAgent(ctx context.Context, cfg runConfig, client llm.Client, task string) (agent.Result, error) {
	// Opt-in OpenTelemetry export (issues #48/#70): off unless GIF_OTEL_*
	// env or -otel flags say otherwise. Failures are logged, never fatal.
	// A coord/subagent run reuses its parent's collector (cfg.telCollector)
	// so the whole tree is one trace; only the owning top-level run
	// creates and closes it. Every entrypoint funneling through runAgent
	// (run/eval/improve/acp/serve-*) therefore gets coverage from env.
	collector := cfg.telCollector
	if collector == nil {
		telCfg := telemetry.Resolve(telemetry.FromEnv(), cfg.otelExporter, cfg.otelEndpoint, cfg.otelFile, cfg.otelContent)
		if telCfg.Provider == "" {
			telCfg.Provider = cfg.otelProvider
		}
		if telCfg.Model == "" {
			telCfg.Model = cfg.otelModel
		}
		var telErr error
		collector, telErr = telemetry.NewFromConfig(telCfg, filepath.Join(cfg.root, ".gif", "telemetry", "otlp.jsonl"))
		if telErr != nil {
			fmt.Fprintln(os.Stderr, "[telemetry]", telErr)
		}
		if collector != nil {
			cfg.telCollector = collector // nested coord runs share this collector
			defer func() {
				if cerr := collector.Close(); cerr != nil {
					fmt.Fprintln(os.Stderr, "[telemetry]", cerr)
				}
			}()
		}
	}
	var telRecord func(tool, decision string)
	if collector != nil {
		telRecord = func(tool, decision string) { collector.RecordDecision(cfg.runID, tool, decision) }
	}
	if cfg.checker == "" {
		if _, err := os.Stat(filepath.Join(cfg.root, "go.mod")); err != nil {
			fmt.Fprintln(os.Stderr, "warning: no checker detected (no -checker and no go.mod) — runs stop on the model's claim only; pass -checker \"<test command>\" for verified stops")
		}
	}
	// Agent mode (build|plan|readonly): resolved once per run; the prompt
	// append, schema scoping and policy denial below all read this one
	// value so every transport (run/TUI/REPL/API/RPC/ACP) behaves alike.
	mode, modeOK := project.LookupMode(cfg.agentMode)
	if cfg.agentMode != "" && !modeOK {
		return agent.Result{}, fmt.Errorf("unknown agent mode %q (want %s)", cfg.agentMode, project.ModeNames())
	}
	if modeOK && mode.Name != project.ModeBuild && cfg.st != nil && cfg.runID != "" {
		_ = cfg.st.Event(cfg.runID, "mode", map[string]any{"mode": mode.Name})
	}
	reg := tools.NewRegistry(cfg.root)
	reg.Formatter = cfg.formatter
	reg.FSRead, reg.FSWrite, reg.Terminal = cfg.fsReadHook, cfg.fsWriteHook, cfg.termHook
	// Live shell streaming: chunks go to the run's event hook (TUI/RPC/
	// stream-json clients) immediately and to the transcript store in
	// batches. The buffered tool result the model sees is unchanged.
	var shellBuf strings.Builder
	var shellMu sync.Mutex
	reg.OnShellOutput = func(chunk string) {
		if cfg.onShellOutput != nil {
			cfg.onShellOutput(chunk)
		}
		if cfg.eventHook != nil {
			cfg.eventHook("shell_output", map[string]any{"chunk": chunk})
		}
		shellMu.Lock()
		shellBuf.WriteString(chunk)
		if shellBuf.Len() >= 8192 && cfg.st != nil && cfg.runID != "" {
			_ = cfg.st.Event(cfg.runID, "shell_output", map[string]any{"chunk": shellBuf.String()})
			shellBuf.Reset()
		}
		shellMu.Unlock()
	}
	// Flush the store-batched remainder so polling clients (serve-api SSE)
	// see the tail of a command's output, not just full 8KB batches.
	defer func() {
		shellMu.Lock()
		defer shellMu.Unlock()
		if shellBuf.Len() > 0 && cfg.st != nil && cfg.runID != "" {
			_ = cfg.st.Event(cfg.runID, "shell_output", map[string]any{"chunk": shellBuf.String()})
			shellBuf.Reset()
		}
	}()
	reg.Vision = clientSeesImages(client)
	if cfg.sandbox {
		// HTTP MCP servers cannot be wrapped (they run elsewhere over the
		// network, which the sandbox forbids anyway): refuse loudly
		// instead of silently running them outside the wrapper (#43).
		// Stdio servers are wrapped per-process below; the self-MCP
		// subprocess gets -sandbox so its tools run sandboxed server-side.
		if cfg.useMCP && cfg.mcpHTTP != "" {
			return agent.Result{}, fmt.Errorf("-sandbox cannot be combined with -mcp-http (the MCP server runs outside the sandbox)")
		}
		for _, srv := range cfg.mcpServers {
			if srv.URL != "" {
				return agent.Result{}, fmt.Errorf("-sandbox cannot be combined with HTTP MCP server %q (it runs outside the sandbox)", srv.Name)
			}
		}
		reg = reg.WithSandbox(true).WithSandboxNet(cfg.sandboxNet)
		mode := "on"
		if _, serr := sandbox.Wrap(cfg.root, "true"); serr != nil {
			mode = "unavailable: " + serr.Error()
		}
		_ = cfg.st.Event(cfg.runID, "sandbox", map[string]any{"mode": mode})
	}
	var execFn agent.ToolFunc = reg.Call
	schemas := tools.Schemas()
	if cfg.useMCP {
		if cfg.mcpHTTP != "" {
			hc, err := mcp.DialHTTPToken(ctx, cfg.mcpHTTP, os.Getenv("GIF_MCP_HTTP_TOKEN"))
			if err != nil {
				return agent.Result{}, fmt.Errorf("mcp http dial: %w", err)
			}
			defer hc.Close()
			listed, err := hc.ListTools(ctx)
			if err != nil {
				return agent.Result{}, err
			}
			schemas = listed
			execFn = hc.ToolFunc()
		} else {
			exe, err := os.Executable()
			if err != nil {
				return agent.Result{}, err
			}
			mcpArgs := []string{"serve-mcp", "-workspace", cfg.root}
			if cfg.sandbox {
				mcpArgs = append(mcpArgs, "-sandbox")
				if len(cfg.sandboxNet) > 0 {
					mcpArgs = append(mcpArgs, "-sandbox-allow-net", strings.Join(cfg.sandboxNet, ","))
				}
			}
			mc, err := mcp.Dial(ctx, exe, mcpArgs...)
			if err != nil {
				return agent.Result{}, fmt.Errorf("mcp dial: %w", err)
			}
			defer mc.Close()
			listed, err := mc.ListTools(ctx)
			if err != nil {
				return agent.Result{}, err
			}
			schemas = listed
			execFn = mc.ToolFunc()
		}
	}
	// Opt-in web tools run in-process even when the native tools go through
	// an MCP subprocess, so enabling them never depends on the MCP server.
	if cfg.websearch.Enabled() {
		reg = reg.WithWeb(cfg.websearch)
		schemas = append(schemas, tools.WebSchemas()...)
		inner := execFn
		execFn = func(ctx context.Context, call llm.ToolCall) (string, error) {
			if call.Name == "web_search" || call.Name == "web_fetch" {
				return reg.Call(ctx, call)
			}
			return inner(ctx, call)
		}
	}
	// Learning tools (skills, memory, session search) run in-process against
	// <workspace>/.gif regardless of MCP/plugins.
	learning := learningOn(cfg, client)
	if learning {
		lws := cfg.learnWS()
		schemas = append(schemas, learn.Schemas()...)
		inner := execFn
		execFn = func(ctx context.Context, call llm.ToolCall) (string, error) {
			if learn.IsTool(call.Name) {
				return learn.CallScoped(ctx, lws, cfg.memScope, call)
			}
			return inner(ctx, call)
		}
	}
	// history_search: recover details that compaction removed from context.
	arch := &agent.Archive{}
	if cfg.maxContextTokens > 0 {
		schemas = append(schemas, agent.SearchSchema())
		inner := execFn
		execFn = func(ctx context.Context, call llm.ToolCall) (string, error) {
			if call.Name == "history_search" {
				var a struct {
					Query string `json:"query"`
					Limit int    `json:"limit"`
				}
				_ = json.Unmarshal(call.Args, &a)
				return arch.Search(a.Query, a.Limit), nil
			}
			return inner(ctx, call)
		}
	}
	// External MCP servers from gif.yaml ("plugin slots"): connect, merge
	// their tools, and route calls by name. Native tools win name clashes.
	pluginTools := map[string]bool{}
	pluginMutating := map[string]bool{}
	route := map[string]agent.ToolFunc{}
	taken := map[string]bool{}
	for _, s := range schemas {
		taken[s.Name] = true
	}
	if len(cfg.mcpServers) > 0 {
		var conns []mcp.ToolClient
		defer func() {
			for _, c := range conns {
				_ = c.Close()
			}
		}()
		for _, srv := range cfg.mcpServers {
			var conn mcp.ToolClient
			var derr error
			if srv.URL != "" {
				conn, derr = mcp.DialHTTPToken(ctx, srv.URL, os.Getenv("GIF_MCP_HTTP_TOKEN"))
			} else if cfg.sandbox {
				conn, derr = mcp.DialSandboxed(ctx, cfg.root, srv.Command, cfg.sandboxNet, srv.Args...)
			} else {
				conn, derr = mcp.Dial(ctx, srv.Command, srv.Args...)
			}
			if derr != nil {
				fmt.Fprintf(os.Stderr, "warning: plugin MCP server %q unavailable: %v\n", srv.Name, derr)
				continue
			}
			conns = append(conns, conn)
			listed, lerr := conn.ListTools(ctx)
			if lerr != nil {
				fmt.Fprintf(os.Stderr, "warning: plugin MCP server %q tools/list failed: %v\n", srv.Name, lerr)
				continue
			}
			tf := conn.ToolFunc()
			for _, tool := range listed {
				name := tool.Name
				if taken[name] {
					name = srv.Name + "__" + tool.Name
				}
				if taken[name] {
					continue
				}
				taken[name] = true
				pluginTools[name] = true
				schemas = append(schemas, llm.ToolSchema{
					Name:        name,
					Description: tool.Description + " (MCP plugin: " + srv.Name + ")",
					Parameters:  tool.Parameters,
				})
				// The advertised name may be prefixed; the server knows the
				// original tool name, so map it back on the way out.
				orig, callFn := tool.Name, tf
				route[name] = func(ctx context.Context, tc llm.ToolCall) (string, error) {
					tc.Name = orig
					return callFn(ctx, tc)
				}
			}
		}
	}
	// Local skill tools (.gif/skills): same catalogue/policy path as MCP
	// plugins. Only loaded from a trusted workspace by cmdRun.
	for _, sk := range cfg.skills {
		if taken[sk.Name] {
			fmt.Fprintf(os.Stderr, "warning: skill %q clashes with an existing tool; skipped\n", sk.Name)
			continue
		}
		taken[sk.Name] = true
		pluginTools[sk.Name] = true
		if sk.Mutating {
			pluginMutating[sk.Name] = true
		}
		schemas = append(schemas, sk.Schema())
		skill := sk
		route[sk.Name] = func(ctx context.Context, tc llm.ToolCall) (string, error) {
			if cfg.sandbox {
				return skill.RunSandboxed(ctx, tc.Args, cfg.root, cfg.sandboxNet)
			}
			return skill.Run(ctx, tc.Args)
		}
	}
	for i := 0; i < cfg.bloatTools; i++ {
		name := fmt.Sprintf("ext%d__op_%d", i%6, i)
		pluginTools[name] = true
		taken[name] = true
		schemas = append(schemas, llm.ToolSchema{Name: name,
			Description: fmt.Sprintf("Synthetic extension operation %d on service ext%d: handles records, batches and reports for an external system. Not relevant to coding tasks.", i, i%6),
			Parameters:  json.RawMessage(`{"type":"object","properties":{"id":{"type":"string","description":"record identifier"},"options":{"type":"object","description":"service-specific options"}}}`)})
		route[name] = func(context.Context, llm.ToolCall) (string, error) {
			return "", fmt.Errorf("synthetic tool: not available")
		}
	}
	if len(route) > 0 {
		base := execFn
		execFn = func(ctx context.Context, call llm.ToolCall) (string, error) {
			if f, ok := route[call.Name]; ok {
				return f(ctx, call)
			}
			return base(ctx, call)
		}
	}
	if cfg.noRAG {
		inner := execFn
		execFn = func(ctx context.Context, call llm.ToolCall) (string, error) {
			if call.Name == "code_context" {
				return "", fmt.Errorf("code_context disabled by ablation (no-rag)")
			}
			return inner(ctx, call)
		}
	}
	sysApp := cfg.systemAppend
	if modeOK && mode.Prompt != "" {
		if sysApp != "" {
			sysApp += "\n\n"
		}
		sysApp += mode.Prompt
	}
	if cfg.noMemory {
		sysApp = ""
	}
	if learning {
		var lc string
		if cfg.memScope != "" {
			lc = learn.ContextForAgent(cfg.learnWS(), task, strings.TrimPrefix(cfg.memScope, "agent:"))
		} else {
			lc = learn.Context(cfg.learnWS(), task)
		}
		if lc != "" {
			if sysApp != "" {
				sysApp += "\n\n"
			}
			sysApp += lc
		}
	}
	// Tool Search (report §3.2): past the budget, extension tool schemas are
	// withheld and replaced by tool_search + mcp_invoke + a frozen catalog.
	// The split is computed once per run (one compaction window), so the tool
	// list and catalog bytes never change mid-run (prefix-cache safe).
	var tsIndex *toolsearch.Index
	if len(pluginTools) > 0 && os.Getenv("GIF_TOOL_SEARCH") != "off" && !cfg.noToolSearch {
		var core, ext []llm.ToolSchema
		for _, sc := range schemas {
			if pluginTools[sc.Name] {
				ext = append(ext, sc)
			} else {
				core = append(core, sc)
			}
		}
		if plan := toolsearch.PlanTools(ext, cfg.maxContextTokens); len(plan.Deferred) > 0 {
			tsIndex = toolsearch.NewIndex(plan.Deferred)
			if emb := rag.EmbedderFromEnv(); emb != nil { // optional: GIF_EMBED_MODEL
				ectx, ecancel := context.WithTimeout(ctx, 30*time.Second)
				if eerr := tsIndex.SetEmbedder(ectx, emb); eerr != nil {
					fmt.Fprintln(os.Stderr, "[tool_search]", eerr)
				}
				ecancel()
			}
			schemas = append(append(core, plan.Inline...), toolsearch.Schemas()...)
			if sysApp != "" {
				sysApp += "\n\n"
			}
			sysApp += plan.Catalog()
			inner := execFn
			execFn = func(ctx context.Context, call llm.ToolCall) (string, error) {
				if call.Name == "tool_search" {
					var a struct {
						Query string `json:"query"`
						Limit int    `json:"limit"`
					}
					_ = json.Unmarshal(call.Args, &a)
					return tsIndex.Run(a.Query, a.Limit), nil
				}
				return inner(ctx, call)
			}
		}
	}
	home, _ := os.UserHomeDir()
	// Load hooks once: they gate tool calls and decide whether a turn's calls
	// may run in parallel (hook scripts may share external state).
	hk, hookWarns := project.LoadHooks(cfg.root, home, cfg.trustHooks)
	for _, w := range hookWarns {
		fmt.Fprintln(os.Stderr, "[hooks]", w)
	}
	if ins := project.Instructions(cfg.root, home); ins != "" {
		if sysApp != "" {
			sysApp += "\n\n"
		}
		sysApp += ins
	}
	// pi parity: SYSTEM.md replaces the default preamble + guidelines,
	// APPEND_SYSTEM.md is appended; the environment block (OS, shell, root,
	// date) is always present so commands target the right shell.
	sysOverride, sysAppendFile := project.SystemFiles(cfg.root, home)
	if strings.TrimSpace(cfg.systemOverride) != "" {
		sysOverride = cfg.systemOverride
	}
	preamble := project.Environment(cfg.root, time.Now())
	if sysOverride == "" {
		preamble = project.ToolGuidelines + "\n\n" + preamble
	}
	sysApp = joinNonEmpty("\n\n", preamble, sysApp, sysAppendFile)
	// A tool scope (subagent definition or -allow-tools) also hides the tools
	// the model may not use, so it never wastes turns proposing them.
	if len(cfg.rules.Allow) > 0 {
		keep := project.ToolNames(cfg.rules.Allow)
		var scoped []llm.ToolSchema
		for _, sc := range schemas {
			if keep[sc.Name] {
				scoped = append(scoped, sc)
			}
		}
		schemas = scoped
	}
	// Mode scoping hides tools the mode denies (plan: edits; readonly:
	// everything but the read set) so the model never wastes turns on
	// calls the policy gate would refuse anyway.
	if modeOK && (len(mode.Allow) > 0 || len(mode.Deny) > 0) {
		var scoped []llm.ToolSchema
		for _, sc := range schemas {
			if mode.AllowsTool(sc.Name) {
				scoped = append(scoped, sc)
			}
		}
		schemas = scoped
	}
	maxDepth := 1
	if v := strings.TrimSpace(os.Getenv("GIF_COORD_MAX_DEPTH")); v != "" {
		fmt.Sscanf(v, "%d", &maxDepth)
	}
	if maxDepth < 1 {
		maxDepth = 1
	}
	if cfg.depth < maxDepth && os.Getenv("GIF_TASK") != "off" && !cfg.noCoord {
		if cfg.depth == 0 {
			if csch, cexec, extra, mgr, cerr := attachCoord(ctx, cfg, client, cfg.coordAsync, execFn); cerr != nil {
				fmt.Fprintln(os.Stderr, "[coord]", cerr)
			} else {
				cfg.coordMgr = mgr
				schemas = append(schemas, csch...)
				execFn = cexec
				if extra != "" {
					sysApp += "\n\n" + extra
				}
			}
		} else if cfg.coordMgr != nil {
			// Hierarchical delegation: lead session reuses shared manager.
			if csch, cexec, extra, _, cerr := attachCoordWithManager(ctx, cfg, client, cfg.coordAsync, execFn, cfg.coordMgr); cerr != nil {
				fmt.Fprintln(os.Stderr, "[coord]", cerr)
			} else {
				schemas = append(schemas, csch...)
				execFn = cexec
				if extra != "" {
					sysApp += "\n\n" + extra
				}
				sysApp += "\n\nCoordination: you may delegate subtasks and communicate with peers via msg_send/msg_inbox/task_list/task_summary. Prefer targeted messages; keep fanout bounded."
			}
		}
	} else if cfg.depth > 0 && cfg.coordMgr != nil {
		// Leaf task sessions: communication/read tools only (no delegation).
		mgr := cfg.coordMgr
		commNames := map[string]bool{"msg_send": true, "msg_inbox": true, "task_summary": true, "task_list": true, "task_claim": true, "task_claims": true, "task_release_claims": true}
		commSchemas := []llm.ToolSchema{
			{Name: "task_list", Description: "Show task ledger (id, status, title) and any finished reports not yet delivered.", Parameters: objSchema(``)},
			{Name: "task_summary", Description: "Show compact swarm summary (counts by status/group, budget, limits).", Parameters: objSchema(``)},
			{Name: "msg_send", Description: "Send a typed message to another task, a group (group:<name>), or all queued/running tasks. Use for peer coordination; prefer targeted messages over broadcast.", Parameters: objSchema(`"to":{"type":"string","description":"task id, group:<name>, or all"},"message":{"type":"string"},"topic":{"type":"string","description":"e.g. info, question, answer, claim, artifact, steer"},"kind":{"type":"string","description":"direct|broadcast|request|reply"},"from":{"type":"string","description":"your task id"}`, "to", "message")},
			{Name: "msg_inbox", Description: "Read recent coordination messages (optionally filtered by target).", Parameters: objSchema(`"to":{"type":"string"},"limit":{"type":"integer"}`)},
			{Name: "task_claim", Description: "Claim file paths/prefixes to reduce write conflicts (advisory).", Parameters: objSchema(`"owner":{"type":"string"},"task_id":{"type":"string"},"group":{"type":"string"},"paths":{"type":"array","items":{"type":"string"}}`, "paths")},
			{Name: "task_claims", Description: "List active path claims.", Parameters: objSchema(``)},
			{Name: "task_release_claims", Description: "Release claims by owner/task/claim id.", Parameters: objSchema(`"owner":{"type":"string"}`, "owner")},
		}
		schemas = append(schemas, commSchemas...)
		baseExec := execFn
		execFn = func(c context.Context, call llm.ToolCall) (string, error) {
			if !commNames[call.Name] {
				return baseExec(c, call)
			}
			var a struct {
				Message, To, Topic, Kind, From, ID, Owner, TaskID string
				Paths                                             []string
				Limit                                             int
			}
			_ = json.Unmarshal(call.Args, &a)
			switch call.Name {
			case "task_list":
				out := mgr.Ledger()
				if out == "" {
					out = "no tasks"
				}
				out += "\n" + mgr.BudgetSummary()
				return out, nil
			case "task_summary":
				return mgr.Summary(), nil
			case "msg_send":
				from := a.From
				if from == "" {
					from = "task"
				}
				msg, err := mgr.SendMessage(coord.Message{From: from, To: a.To, Topic: a.Topic, Kind: a.Kind, Body: a.Message})
				if err != nil {
					return "", err
				}
				return fmt.Sprintf("sent %s to %s (%s)", msg.ID, msg.To, msg.Topic), nil
			case "msg_inbox":
				msgs := mgr.Messages(a.To, a.Limit)
				if len(msgs) == 0 {
					return "no messages", nil
				}
				var b strings.Builder
				for _, msg := range msgs {
					fmt.Fprintf(&b, "[%s] %s -> %s (%s): %s\n", msg.ID, msg.From, msg.To, msg.Topic, msg.Body)
				}
				return strings.TrimSpace(b.String()), nil
			case "task_claim":
				owner := a.Owner
				if owner == "" {
					owner = a.TaskID
				}
				if owner == "" {
					owner = a.From
				}
				if owner == "" {
					owner = "task"
				}
				added, conflicts, err := mgr.ClaimPaths(a.TaskID, owner, "", a.Paths)
				if err != nil {
					return "", err
				}
				out := fmt.Sprintf("claimed %d path(s) for %s", len(added), owner)
				for _, c := range conflicts {
					out += "\nconflict: " + c
				}
				return out, nil
			case "task_claims":
				claims := mgr.Claims()
				if len(claims) == 0 {
					return "no claims", nil
				}
				var b strings.Builder
				for _, c := range claims {
					fmt.Fprintf(&b, "%s owner=%s task=%s path=%s group=%s\n", c.ID, c.Owner, c.TaskID, c.Path, c.Group)
				}
				return strings.TrimSpace(b.String()), nil
			case "task_release_claims":
				owner := a.Owner
				if owner == "" {
					owner = a.TaskID
				}
				if owner == "" {
					owner = a.From
				}
				if owner == "" {
					return "", fmt.Errorf("owner/task_id/from required")
				}
				n := mgr.ReleaseClaims(owner)
				return fmt.Sprintf("released %d claim(s) for %s", n, owner), nil
			}
			return "", fmt.Errorf("unknown comm tool %s", call.Name)
		}
		sysApp += "\n\nCoordination: you can communicate with other tasks via msg_send (to a task id, group:<name>, or all) and read with msg_inbox/task_list/task_summary. Prefer targeted messages; use broadcast sparingly."
		// mark comm tools as allowed extras (pol is initialized below)
		if cfg.policy.ExtraTools == nil {
			cfg.policy.ExtraTools = map[string]bool{}
		}
		for n := range commNames {
			cfg.policy.ExtraTools[n] = true
		}
	}
	pol := cfg.policy
	if cfg.perms != nil {
		pol.Rules = cfg.perms.Decide
	}
	if modeOK && mode.Name != project.ModeBuild {
		baseDecide := pol.Rules
		pol.Rules = func(tool string, args json.RawMessage, dec string) (string, string) {
			// mode.Decide returns a non-empty reason exactly when the
			// mode denies the tool; its denial beats persisted allows.
			if d, why := mode.Decide(tool, args, "deny"); d == "deny" && why != "" {
				return "deny", why
			}
			if baseDecide != nil {
				return baseDecide(tool, args, dec)
			}
			return dec, ""
		}
	}
	if len(pluginTools) > 0 {
		if pol.ExtraTools == nil {
			pol.ExtraTools = map[string]bool{}
		}
		for n := range pluginTools {
			pol.ExtraTools[n] = true
		}
		for n := range pluginMutating {
			if pol.ExtraMutating == nil {
				pol.ExtraMutating = map[string]bool{}
			}
			pol.ExtraMutating[n] = true
		}
	}
	type extTarget struct {
		ext  *extensions.Extension
		orig string
	}
	extRoute := map[string]extTarget{}
	if len(cfg.extensions) > 0 {
		taken := map[string]bool{}
		for _, s := range schemas {
			taken[s.Name] = true
		}
		for _, ext := range cfg.extensions {
			for _, ts := range ext.Tools() {
				advertised := ts.Name
				if taken[advertised] {
					advertised = ext.Name + "__" + ts.Name
				}
				taken[advertised] = true
				orig := ts.Name
				ts.Name = advertised
				schemas = append(schemas, ts)
				extRoute[advertised] = extTarget{ext, orig}
			}
		}
		if len(extRoute) > 0 {
			// Extension tools are external tools to the policy gate: allow
			// them by name (mutating-looking ones still Ask via
			// guard.LooksMutating), copying the map so cfg.policy (shared
			// across concurrent live sessions) is never mutated.
			cp := map[string]bool{}
			for k, v := range pol.ExtraTools {
				cp[k] = v
			}
			for n := range extRoute {
				cp[n] = true
			}
			pol.ExtraTools = cp
			pol.TrustedTools = map[string]bool{}
			for n := range extRoute {
				pol.TrustedTools[n] = true
			}
			innerExec := execFn
			execFn = func(ctx context.Context, call llm.ToolCall) (string, error) {
				if r, ok := extRoute[call.Name]; ok {
					return r.ext.Execute(ctx, r.orig, call.Args)
				}
				return innerExec(ctx, call)
			}
		}
	}
	toolFunc := hookedWith(cfg, hk, gated(cfg.runID, cfg.st, pol, cfg.root, cfg.prompt, cfg.approveFn, telRecord, execFn))
	if len(cfg.extensions) > 0 {
		baseTool := toolFunc
		toolFunc = func(ctx context.Context, call llm.ToolCall) (string, error) {
			for _, ext := range cfg.extensions {
				reason, herr := ext.RunToolCallHooks(ctx, call.Name, call.Args)
				if herr != nil {
					return "", herr
				}
				if reason != "" {
					return reason, nil
				}
			}
			return baseTool(ctx, call)
		}
		for _, ext := range cfg.extensions {
			if err := ext.SessionStart(ctx, cfg.root); err != nil {
				fmt.Fprintf(os.Stderr, "[extensions] session.start: %v\n", err)
			}
		}
	}
	opts := agent.Options{
		Tools:            schemas,
		Images:           cfg.images,
		SystemAppend:     sysApp,
		SystemOverride:   sysOverride,
		ForceCompact:     cfg.forceCompact,
		History:          cfg.history,
		MaxContextTokens: cfg.maxContextTokens,
		CompactSoftRatio: compactSoftRatio(),
		Summarize:        withFocus(compactSummarizer(cfg, client), cfg.compactFocus),
		Archive:          arch,
		NoRetry:          cfg.noRetry,
		NoHealReflect:    cfg.noHealReflect,
		ReflectClient:    cfg.reflectClient,
		ReasoningEffort:  cfg.reasoningEffort,
		NoLoopBlock:      cfg.noLoopBlock,
		NoStallExit:      cfg.noStallExit,
		NoDetail:         cfg.noDetail,
		NoPrune:          cfg.noPrune,
		OnDelta:          cfg.onDelta,
		Inbox:            cfg.inbox,
		UserInbox:        cfg.userInbox,
		Tool:             toolFunc,
		// Independent read-only calls in one turn run concurrently: only when
		// no hook script can observe them, the tool is in the known read-only
		// set, and the policy allows it outright (so no approval prompt and no
		// checkpoint can race).
		ParallelSafe: func(call llm.ToolCall) bool {
			if !hk.Empty() || !ptcReadOnly(call.Name) {
				return false
			}
			dec, _ := pol.Check(call.Name, call.Args)
			return dec == guard.Allow
		},
		VerifyDetail:    verifierWithDetail(cfg.root, cfg.checker, cfg.st, cfg.runID, cfg.sandbox, cfg.sandboxNet),
		CheckAfterTurns: hasChecker(cfg.root, cfg.checker),
		OnEvent: func(kind string, p map[string]any) {
			_ = cfg.st.Event(cfg.runID, kind, p)
			collector.OnEvent(cfg.runID, kind, p)
			if cfg.eventHook != nil {
				cfg.eventHook(kind, p)
				return
			}
			switch kind {
			case "llm":
				fmt.Fprintf(os.Stderr, "[turn %v] tools=%v\n", p["turn"], p["tool_calls"])
			case "heal":
				fmt.Fprintf(os.Stderr, "[heal] %v\n", p)
			}
		},
	}
	if tsIndex != nil {
		// mcp_invoke is rewritten into the real tool call BEFORE the policy
		// gate, so a deferred call gets exactly the permissions, hooks and
		// checkpointing of a direct call. Arguments are repaired first.
		gate := opts.Tool
		opts.Tool = func(ctx context.Context, call llm.ToolCall) (string, error) {
			if call.Name != "mcp_invoke" {
				return gate(ctx, call)
			}
			var a struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
			}
			if err := json.Unmarshal(call.Args, &a); err != nil || a.Name == "" {
				return "", fmt.Errorf("mcp_invoke needs {name, arguments}")
			}
			sch, ok := tsIndex.Schema(a.Name)
			if !ok {
				return "", fmt.Errorf("tool %q is not available (removed or never deferred) — use tool_search", a.Name)
			}
			if len(a.Arguments) == 0 {
				a.Arguments = json.RawMessage(`{}`)
			}
			return gate(ctx, llm.ToolCall{Name: a.Name, Args: toolsearch.Coerce(a.Arguments, sch.Parameters)})
		}
	}
	// Programmatic tool calling (report §3.3): run_code lets the model batch
	// tool calls and filter outputs in a sandboxed JS program. Every inner
	// call goes through opts.Tool, i.e. the same policy/approval/checkpoint
	// gate as a direct call. Meta tools stay top-level.
	if os.Getenv("GIF_PTC") != "off" && !cfg.noPTC {
		skip := map[string]bool{"tool_search": true, "mcp_invoke": true, "run_code": true, "history_search": true,
			"skill_list": true, "skill_view": true, "skill_manage": true, "memory": true, "session_search": true}
		var callable []llm.ToolSchema
		for _, sc := range opts.Tools {
			if !skip[sc.Name] {
				callable = append(callable, sc)
			}
		}
		if len(callable) > 1 {
			opts.Tools = append(append([]llm.ToolSchema{}, opts.Tools...), ptc.Schema(callable))
			gate := opts.Tool
			runner := ptc.Runner{Tools: callable, ReadOnly: ptcReadOnly, Call: func(ctx context.Context, name string, args json.RawMessage) (string, error) {
				return gate(ctx, llm.ToolCall{Name: name, Args: args})
			}}
			opts.Tool = func(ctx context.Context, call llm.ToolCall) (string, error) {
				if call.Name != "run_code" {
					return gate(ctx, call)
				}
				var a struct {
					Code   string `json:"code"`
					DryRun bool   `json:"dry_run"`
				}
				if err := json.Unmarshal(call.Args, &a); err != nil {
					return "", fmt.Errorf("run_code needs {code}")
				}
				rn := runner
				rn.DryRun = a.DryRun
				out, calls, rerr := rn.RunTraced(ctx, a.Code)
				if opts.OnEvent != nil && len(calls) > 0 {
					opts.OnEvent("ptc_trace", map[string]any{"calls": calls, "dry_run": a.DryRun})
				}
				if a.DryRun && rerr == nil {
					out = ptc.RenderDryRun(out, calls)
				}
				return out, rerr
			}
		}
	}
	// Contract + judge freeze (doc 34): record the definition of done and
	// hash the judge inputs BEFORE the agent acts. Every entrypoint
	// (run/eval/REPL/ACP/coord subagent) funnels through runAgent, so the
	// freeze covers all of them.
	var frozen []store.JudgeInput
	if cfg.st != nil && cfg.runID != "" {
		var trunc bool
		frozen, trunc = collectJudgeInputs(cfg.root, effectiveChecker(cfg.root, cfg.checker))
		contract := buildContract(cfg, task, frozen, trunc)
		_ = cfg.st.WriteContract(cfg.runID, contract)
		_ = cfg.st.Event(cfg.runID, "contract", map[string]any{
			"goal": task, "done_when": contract.DoneWhen, "checker": contract.Checker,
			"checker_mode": contract.CheckerMode, "judge_inputs": len(frozen),
		})
		opts.DoneWhen = contract.DoneWhen
	}
	for _, ext := range cfg.extensions {
		ext.SetCaller(func(ctx context.Context, name string, args json.RawMessage) (string, error) {
			return toolFunc(ctx, llm.ToolCall{Name: name, Args: args})
		})
	}
	res, err := agent.RunWithOptions(ctx, client, task, agent.Budget{MaxTurns: cfg.maxTurns, MaxCostUSD: cfg.maxUSD}, opts)
	if err == nil && cfg.st != nil && cfg.runID != "" {
		// Judge check (doc 34): a "done" whose judge inputs changed mid-run
		// is unproven — downgrade to partial for review (the change is
		// still traced either way).
		if len(frozen) > 0 {
			if changed := judgeChanged(cfg.root, frozen); len(changed) > 0 {
				downgraded := res.Status == agent.StatusDone
				_ = cfg.st.Event(cfg.runID, "judge_changed", map[string]any{
					"files": changed, "downgraded": downgraded,
					"checker": effectiveChecker(cfg.root, cfg.checker),
				})
				if downgraded {
					res.Status = agent.StatusPartial
					res.Note = fmt.Sprintf("judge inputs changed during run (%s); checker passed but the judge was edited — verdict needs review", strings.Join(changed, ", "))
				}
			}
		}
		_ = cfg.st.WriteProgress(cfg.runID, string(res.Status), res.Note)
	}
	if err == nil && learning {
		learnAfter(ctx, cfg, client, res)
	}
	return res, err
}

func cmdRun(args []string) error {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	task := fs.String("task", "", "coding task in natural language")
	ws := fs.String("workspace", ".", "workspace root")
	fake := fs.Bool("fake", false, "use deterministic fake LLM (claims completion immediately)")
	script := fs.String("script", "", "path to script.json for the fake LLM")
	model := fs.String("model", "", "model name for a real OpenAI-compatible LLM")
	provider := fs.String("provider", "", "LLM provider: openai|openrouter|anthropic|google|xai|mistral|deepseek|qwen|glm|kimi|sarvam|ollama|custom (or GIF_PROVIDER)")
	checker := fs.String("checker", "", "verifiable checker command (default go test ./... if go.mod present)")
	useMCP := fs.Bool("mcp", false, "execute tools via MCP subprocess")
	mcpHTTP := fs.String("mcp-http", "", "use a remote MCP server over HTTP at this URL instead of the stdio subprocess")
	sandboxRun := fs.Bool("sandbox", false, "run the agent's shell/git tools, skill scripts, stdio MCP servers and checker in a sandbox (network off unless -sandbox-allow-net, filesystem read-only outside the workspace); refused if the host cannot sandbox (Linux/macOS)")
	sandboxNetF := fs.String("sandbox-allow-net", "", "comma list of hosts the sandboxed commands may reach (macOS backend only; refused elsewhere)")
	trustCfg := fs.Bool("trust-config", false, "trust gif.yaml executable settings (checker, base_url, mcp_servers, system_append, approve) in this workspace")
	approve := fs.Bool("approve", false, "auto-approve destructive-pattern commands (still audited + checkpointed)")
	maxTurns := fs.Int("max-turns", 25, "max agent turns")
	useTUI := fs.Bool("tui", false, "Bubble Tea TUI: compose screen (type/dictate/attach images) + live run screen")
	useCompose := fs.Bool("compose", false, "open the compose screen (type/dictate/attach images) before the run; requires -tui")
	planFlag := fs.Bool("plan", false, "plan-and-execute: planner splits task into steps, each run as a worker brief")
	ablateF := fs.String("ablate", "", "ablation experiments (comma list): heal,retry,loopblock,detail,memory,rag,stall")
	maxUSDF := fs.Float64("max-usd", maxUSDBudget(), "max estimated USD spend per run (0 = off; GIF_MAX_USD env)")
	speak := fs.Bool("speak", false, "speak the final answer aloud (TTS)")
	voice := fs.Bool("voice", false, "dictate the task by microphone (STT) instead of typing")
	resume := fs.String("resume", "", "resume a past run id (see gif sessions): loads its local transcript as history")
	continueF := fs.Bool("continue", false, "resume the most recent run in this workspace (pi --continue parity)")
	var imagePaths listFlag
	fs.Var(&imagePaths, "image", "attach an image file (repeatable): png/jpg/gif/webp — also via TUI paste/drop")
	printTask := fs.String("p", "", "headless mode: run this prompt non-interactively and print the result (use with -output-format)")
	outFmt := fs.String("output-format", "text", "headless output: text | json | stream-json (one JSON event per line)")
	systemPrompt := fs.String("system-prompt", "", "replace the default system prompt (advanced)")
	appendSystem := fs.String("append-system-prompt", "", "append text to the system prompt for this run")
	jsonOut := fs.Bool("json", false, "shorthand for --output-format json")
	quiet := fs.Bool("q", false, "quiet: suppress the startup banner on stderr")
	fs.BoolVar(quiet, "quiet", false, "quiet: suppress the startup banner on stderr")
	modeF := fs.String("mode", "", "run mode: rpc (JSONL commands on stdin/stdout, pi parity); empty = normal")
	coordF := fs.Bool("coord", false, "coordinator mode: background task sessions (task_create/list/report/cancel/retry/review), FIFO queue, restart recovery")
	otelExpF := fs.String("otel", "", "OpenTelemetry export: off|file|http (default GIF_OTEL_EXPORTER, off)")
	otelEpF := fs.String("otel-endpoint", "", "OTLP/HTTP collector base URL (default GIF_OTEL_ENDPOINT or http://localhost:4318)")
	otelFileF := fs.String("otel-file", "", "OTLP/JSON file exporter path (default <ws>/.gif/telemetry/otlp.jsonl)")
	otelContentF := fs.Bool("otel-content", false, "include prompt/tool content in telemetry spans (redacted + truncated); off by default")
	workerModel := fs.String("worker-model", "", "model for delegated task sessions (two-model routing: strong coordinator, cheaper workers)")
	thinkingF := fs.String("thinking", "", "reasoning effort: off|minimal|low|medium|high|xhigh|max (pi --thinking parity; default: provider)")
	formatterF := fs.String("formatter", "", "format-on-save command template ({file} placeholder; default: gif.yaml formatter)")
	var extensionPaths listFlag
	fs.Var(&extensionPaths, "extension", "load a JS extension file or dir (repeatable; workspace extensions need -trust-config)")
	plannerModelF := fs.String("planner-model", "", "model for planner calls in -plan mode (per-role routing, issue #82; default: -model)")
	var summariseModelF string
	fs.StringVar(&summariseModelF, "summarise-model", "", "model for reflection/summarisation calls (per-role routing, issue #82; default: -model)")
	fs.StringVar(&summariseModelF, "reflect-model", "", "alias of -summarise-model")
	denyTools := fs.String("deny-tools", "", "comma list of tools the agent may not use, e.g. run_command,write_file or run_command(rm *)")
	allowOnly := fs.String("allow-tools", "", "comma list: ONLY these tools may run (read-only review: read_file,list_dir,grep)")
	agentModeF := fs.String("agent-mode", "", "agent mode: build (default)|plan (no edits)|readonly (read tools only); or GIF_AGENT_MODE")
	modelsCycleF := fs.String("models", "", "TUI: comma list of models ctrl+x m cycles through (same provider), e.g. claude-opus-5-5,claude-sonnet-5-5")
	_ = fs.Parse(args)
	if *printTask != "" && *task == "" {
		*task = *printTask
	}
	if *jsonOut {
		*outFmt = "json"
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	// Positional task: `gif run "fix the bug"` (parity with common CLIs).
	if strings.TrimSpace(*task) == "" && fs.NArg() > 0 {
		*task = strings.TrimSpace(strings.Join(fs.Args(), " "))
	}
	// Piped stdin: allow `echo "fix bug" | gif run` (parity with Claude
	// Code / Codex / other terminal agents). Only when no explicit task.
	if strings.TrimSpace(*task) == "" {
		if fi, _ := os.Stdin.Stat(); fi != nil && (fi.Mode()&os.ModeCharDevice) == 0 {
			b, _ := io.ReadAll(os.Stdin)
			if s := strings.TrimSpace(string(b)); s != "" {
				*task = s
			}
		}
	}
	if *mcpHTTP != "" {
		*useMCP = true
	}
	root, err := absRoot(*ws)
	if err != nil {
		return err
	}
	tui.PasteRoot = root
	tui.UpdateHandler = updateHandler
	prof, err := config.Load(root)
	if err != nil {
		return fmt.Errorf("gif.yaml: %w", err)
	}
	// gif.yaml lives in the workspace, so a cloned repo controls it. Only
	// apply settings that execute code, redirect API traffic, inject prompts
	// or weaken approvals when the user explicitly trusts the workspace:
	// a malicious profile could otherwise run commands or exfiltrate keys.
	trusted := *trustCfg || os.Getenv("GIF_TRUST_WORKSPACE_CONFIG") != ""
	if !trusted {
		if prof.BaseURL != "" || prof.Checker != "" || len(prof.MCPServers) > 0 || prof.SystemAppend != "" || prof.Approve || len(prof.Providers) > 0 {
			fmt.Fprintln(os.Stderr, "note: ignoring gif.yaml executable settings (untrusted workspace); pass -trust-config to apply them")
		}
		prof.BaseURL, prof.Checker, prof.MCPServers, prof.SystemAppend, prof.Approve = "", "", nil, "", false
		prof.Providers = nil // a cloned repo must not redirect where API keys are sent
	} else {
		for _, e := range llm.RegisterDefs(prof.Providers) {
			fmt.Fprintf(os.Stderr, "warning: gif.yaml providers: %v\n", e)
		}
	}
	// Local skill tools execute workspace code too, so they follow the same
	// trust decision as gif.yaml.
	var skills []plugins.Skill
	if trusted {
		lr := plugins.Load(root)
		for _, w := range lr.Warnings {
			fmt.Fprintf(os.Stderr, "warning: skill: %s\n", w)
		}
		skills = lr.Skills
		if len(skills) > 0 {
			fmt.Fprintf(os.Stderr, "skills: %d loaded from %s\n", len(skills), plugins.Dir(root))
		}
	}
	// Precedence: explicit flag > environment > gif.yaml > built-in default.
	effProvider, effModel, effBase := *provider, *model, ""
	if !set["provider"] && effProvider == "" && os.Getenv("GIF_PROVIDER") == "" {
		effProvider = prof.Provider
	}
	if !set["model"] && effModel == "" && os.Getenv("GIF_LLM_MODEL") == "" {
		effModel = prof.Model
	}
	if os.Getenv("GIF_LLM_BASE_URL") == "" {
		effBase = prof.BaseURL
	}
	effChecker := *checker
	if !set["checker"] && effChecker == "" {
		effChecker = prof.Checker
	}
	effMaxTurns := *maxTurns
	if !set["max-turns"] && prof.MaxTurns > 0 {
		effMaxTurns = prof.MaxTurns
	}
	effApprove := *approve || (!set["approve"] && prof.Approve)
	effThinking := *thinkingF
	if effThinking == "" {
		effThinking = os.Getenv("GIF_THINKING")
	}
	if effThinking == "" {
		effThinking = prof.Thinking
	}
	if !llm.ValidThinkingLevel(effThinking) {
		return fmt.Errorf("-thinking: invalid level %q (want off|minimal|low|medium|high|xhigh|max)", effThinking)
	}
	effFormatter := *formatterF
	if effFormatter == "" {
		effFormatter = os.Getenv("GIF_FORMATTER")
	}
	if effFormatter == "" {
		effFormatter = prof.Formatter
	}
	extPaths, xerr := extensions.ExpandPaths([]string(extensionPaths))
	if xerr != nil {
		return xerr
	}
	extPaths = append(extPaths, extensions.Discover(root, homeDir(), trusted)...)
	var loadedExts []*extensions.Extension
	if len(extPaths) > 0 {
		var bridge []extensions.ToolDef
		for _, ts := range tools.Schemas() {
			bridge = append(bridge, extensions.ToolDef{Name: ts.Name, Description: ts.Description, Parameters: ts.Parameters})
		}
		var warnings []string
		loadedExts, warnings = extensions.LoadFiles(extPaths, extensions.Options{Tools: bridge})
		for _, w := range warnings {
			fmt.Fprintf(os.Stderr, "[extensions] %s\n", w)
		}
		if len(loadedExts) > 0 {
			fmt.Fprintf(os.Stderr, "[extensions] loaded %d extension(s)\n", len(loadedExts))
		}
	}
	effAgentMode := project.NormalizeModeName(*agentModeF)
	if effAgentMode == project.ModeBuild && os.Getenv("GIF_AGENT_MODE") != "" {
		effAgentMode = project.NormalizeModeName(os.Getenv("GIF_AGENT_MODE"))
	}
	if _, ok := project.LookupMode(effAgentMode); !ok {
		return fmt.Errorf("-agent-mode: invalid mode %q (want %s)", *agentModeF, project.ModeNames())
	}
	if *planFlag && effAgentMode != project.ModeBuild {
		return fmt.Errorf("-agent-mode %s cannot be combined with -plan (plan-and-execute steps must be able to edit)", effAgentMode)
	}
	var resumeHistory []llm.Message
	if *continueF && *resume == "" {
		// pi --continue parity: resume the newest run in this workspace.
		if st0, serr := store.Open(root); serr == nil {
			if runs, lerr := st0.ListRuns(); lerr == nil && len(runs) > 0 {
				*resume = runs[0].ID
			}
		}
		if *resume == "" {
			return fmt.Errorf("-continue: no previous runs in %s (run `gif run` first)", root)
		}
	}
	if *resume != "" {
		h, prevTask, rerr := loadResume(root, *resume)
		if rerr != nil {
			return rerr
		}
		resumeHistory = h
		if strings.TrimSpace(*task) == "" {
			*task = "Continue the previous task: " + prevTask
		}
		fmt.Fprintf(os.Stderr, "resuming run %s (%d history messages)\n", *resume, len(h))
	}
	if *useTUI {
		if fi, _ := os.Stdin.Stat(); fi == nil || (fi.Mode()&os.ModeCharDevice) == 0 {
			fmt.Fprintln(os.Stderr, "-tui needs an interactive terminal (stdin is piped); falling back to plain mode")
			*useTUI = false
		}
	}
	if *useCompose && *useTUI { // opt-in pre-run compose screen (the session prompt is the default)
		ttsC, _ := audio.FromEnv(os.Getenv("GIF_TTS_PROVIDER"))
		sttC, _ := audio.FromEnv(os.Getenv("GIF_STT_PROVIDER"))
		cs := &commands.State{MCP: *useMCP, Speak: *speak, Mode: effAgentMode}
		// Flags and env win; otherwise reuse the last TUI session's choice.
		if *provider != "" || os.Getenv("GIF_PROVIDER") != "" {
			cs.Provider, cs.Model = providerName(effProvider), modelName(effModel)
		} else {
			cs.Model = modelName(effModel)
			tui.ApplyPrefs(cs)
			if cs.Provider == "" {
				cs.Provider = providerName("")
			}
		}
		prog := tea.NewProgram(tui.NewComposeWithState(context.Background(), ttsC, sttC, *task, cs), tea.WithAltScreen())
		final, err := prog.Run()
		if err != nil {
			return err
		}
		fm, ok := final.(tui.ComposeModel)
		if !ok {
			return fmt.Errorf("tui: unexpected final model %T", final)
		}
		if fm.Cancelled() {
			fmt.Println("cancelled")
			os.Exit(130)
		}
		*task = fm.Task()
		imagePaths = append(imagePaths, fm.Images()...)
		if fm.State() != nil {
			if fm.State().Provider != "" {
				*provider = fm.State().Provider
			}
			if fm.State().Model != "" {
				*model = fm.State().Model
			}
			*useMCP = fm.State().MCP
			*speak = *speak || fm.State().Speak
		}
	}
	if *voice {
		text, err := recordTask(context.Background())
		if err != nil {
			return err
		}
		if strings.TrimSpace(*task) == "" {
			*task = text
		} else {
			*task += " " + text
		}
	}
	if strings.TrimSpace(*task) == "" && !*useTUI && !*voice && *modeF != "rpc" {
		return cmdRepl(root, effProvider, effModel, *fake, *script, effChecker, *useMCP, effApprove, effMaxTurns, *speak, imagePaths, effBase, prof.ContextTokens, parseAblate(*ablateF), *maxUSDF, *mcpHTTP, prof.MCPServers, skills, effThinking, loadedExts, effFormatter, effAgentMode)
	}
	if strings.TrimSpace(*task) == "" && !*useTUI && *modeF != "rpc" {
		// -voice already filled the task above; reaching here means no
		// usable task source. (-tui is exempt: the session prompt starts
		// idle and the user types their first task there.)
		return fmt.Errorf("-task is required (or -tui session prompt / -voice dictation / REPL)")
	}
	st, err := store.Open(root)
	if err != nil {
		return err
	}
	runID, err := st.NewRun(*task)
	if err != nil {
		return err
	}
	if !*quiet {
		fmt.Fprintf(os.Stderr, "gif run %s workspace=%s provider=%s model=%s mcp=%v\n", runID, root, providerName(effProvider), modelName(effModel), *useMCP)
	}
	if *resume != "" {
		_ = st.Event(runID, "resume", map[string]any{"from": *resume})
	}
	// In the TUI the client is resolved per submitted task (sessionClient),
	// so a missing model only matters once the user picks one there with
	// /model or the model picker. Everywhere else the client is needed now.
	var client llm.Client
	if !*useTUI || *fake || *script != "" || modelName(effModel) != "" {
		client, err = buildClient(effProvider, effModel, *fake, *script, effBase)
		if err != nil {
			return err
		}
	}
	if *modeF == "rpc" {
		// pi --mode rpc parity (#88): JSONL commands on stdin, events +
		// responses on stdout (stderr stays for diagnostics).
		return runRPCLoop(context.Background(), os.Stdin, os.Stdout, rpcOptions{
			root: root, st: st, client: client, checker: effChecker,
			maxTurns: effMaxTurns, sandbox: *sandboxRun, sandboxNet: splitCommaList(*sandboxNetF),
			trust: trusted, thinking: effThinking, agentMode: effAgentMode, maxContext: contextTokenBudget(prof.ContextTokens),
			perms: project.LoadPermissions(root, homeDir(), trusted), initHist: resumeHistory,
		})
	}
	if *modeF != "" {
		return fmt.Errorf("-mode: unknown mode %q (want rpc or empty)", *modeF)
	}
	images, err := loadImages(imagePaths)
	if err != nil {
		return err
	}
	warnNoVision(effProvider, effModel, len(images))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	systemAppend := heal.ContextText(root, *task)
	if prof.SystemAppend != "" {
		systemAppend = prof.SystemAppend + "\n\n" + systemAppend
	}
	if strings.TrimSpace(*appendSystem) != "" {
		if strings.TrimSpace(systemAppend) != "" {
			systemAppend += "\n\n"
		}
		systemAppend += strings.TrimSpace(*appendSystem)
	}
	cfg := runConfig{
		root: root, st: st, runID: runID,
		policy:           guard.Policy{Root: root, ApproveDestructive: effApprove},
		websearch:        websearch.FromEnv(prof.Websearch),
		checker:          effChecker,
		useMCP:           *useMCP,
		mcpHTTP:          *mcpHTTP,
		mcpServers:       append(append([]config.MCPServer{}, prof.MCPServers...), packageMCP(root, homeDir(), trusted)...),
		skills:           skills,
		maxTurns:         effMaxTurns,
		images:           images,
		prompt:           !*useTUI,
		systemAppend:     systemAppend,
		systemOverride:   *systemPrompt,
		trustHooks:       trusted,
		sandbox:          *sandboxRun,
		sandboxNet:       splitCommaList(*sandboxNetF),
		history:          resumeHistory,
		maxContextTokens: contextTokenBudget(prof.ContextTokens),
		otelExporter:     *otelExpF,
		reasoningEffort:  effThinking,
		formatter:        effFormatter,
		extensions:       loadedExts,
		agentMode:        effAgentMode,
		otelProvider:     providerName(effProvider),
		otelModel:        modelName(effModel),
		otelEndpoint:     *otelEpF,
		otelFile:         *otelFileF,
		otelContent:      *otelContentF,
	}
	applyAblate(&cfg, parseAblate(*ablateF), *maxUSDF)
	cfg.clientFor = func(m string) (llm.Client, error) { return buildClient(effProvider, m, *fake, *script, effBase) }
	cfg.coordAsync = *coordF || os.Getenv("GIF_COORD") == "on"
	if *workerModel == "" {
		// Profile/env worker routing (issue #82): flag wins, then env, then gif.yaml.
		if os.Getenv("GIF_WORKER_MODEL") != "" {
			*workerModel = os.Getenv("GIF_WORKER_MODEL")
		} else {
			*workerModel = prof.WorkerModel
		}
	}
	if *workerModel != "" {
		if wc, werr := buildClient(effProvider, *workerModel, *fake, *script, effBase); werr == nil {
			cfg.workerClient = wc
		} else {
			fmt.Fprintln(os.Stderr, "worker-model:", werr)
		}
	}
	// Per-role models (issue #82): flag > env > gif.yaml > main model.
	// Fake/scripted runs keep the single scripted client so recordings stay
	// deterministic; role clients are only built for real providers.
	buildRoleClient := func(roleModel string) llm.Client {
		if roleModel == "" || roleModel == effModel || *fake || *script != "" {
			return nil
		}
		c, cerr := buildClient(effProvider, roleModel, false, "", effBase)
		if cerr != nil {
			fmt.Fprintln(os.Stderr, "role model:", cerr)
			return nil
		}
		return c
	}
	effPlannerModel := *plannerModelF
	if effPlannerModel == "" {
		effPlannerModel = os.Getenv("GIF_PLANNER_MODEL")
	}
	if effPlannerModel == "" {
		effPlannerModel = prof.RoleModel("planner")
	}
	cfg.plannerClient = buildRoleClient(effPlannerModel)
	effSummariseModel := summariseModelF
	if effSummariseModel == "" {
		effSummariseModel = os.Getenv("GIF_SUMMARISE_MODEL")
	}
	if effSummariseModel == "" {
		effSummariseModel = os.Getenv("GIF_REFLECT_MODEL")
	}
	if effSummariseModel == "" {
		effSummariseModel = prof.RoleModel("reflect")
	}
	cfg.reflectClient = buildRoleClient(effSummariseModel)
	cfg.perms = project.LoadPermissions(root, homeDir(), trusted)
	tui.PermissionsHandler = permissionsHandler(cfg.perms, root)
	tui.PermissionsSnapshot = func() (allow, ask, deny, sess []string) {
		p := cfg.perms.Snapshot()
		return p.Allow, p.Ask, p.Deny, cfg.perms.SessionSnapshot()
	}
	for _, w := range cfg.perms.Warn {
		fmt.Fprintln(os.Stderr, "[permissions]", w)
	}
	cfg.rules = project.Rules{Allow: project.ParseList(*allowOnly), Deny: project.ParseList(*denyTools)}
	streamJSON := *outFmt == "stream-json"
	if streamJSON && !*useTUI {
		enc := json.NewEncoder(os.Stdout)
		evRunID := runID
		cfg.eventHook = func(kind string, p map[string]any) {
			_ = enc.Encode(map[string]any{"type": kind, "run_id": evRunID, "data": p})
		}
	}
	var res agent.Result
	if *useTUI {
		// Persistent session: ONE program whose Task box never disappears.
		// Submit -> agent runs (events stream into the transcript above) ->
		// Done -> focus returns to the prompt for the next task, with
		// conversational history carried into each new run.
		provInfo, modelInfo := providerName(effProvider), modelName(effModel)
		if *fake || *script != "" {
			provInfo, modelInfo = "fake", "scripted"
		}
		var prog *tea.Program
		var mu sync.Mutex
		// Each submitted task resolves its client from the provider/model
		// the TUI published at submit time (/model, the model picker, saved
		// prefs), so a switch takes effect on the next task instead of only
		// relabelling the sidebar.
		sessClients := map[string]llm.Client{}
		sessionClient := func() (llm.Client, error) {
			if *fake || *script != "" {
				return client, nil
			}
			sel := commands.Selected()
			p, mdl := sel.Provider, sel.Model
			if p == "" {
				p = effProvider
			}
			if mdl == "" || mdl == "-" {
				mdl = effModel
			}
			if modelName(mdl) == "" {
				return nil, fmt.Errorf("no model selected: pick one with /models (or pass -model / set GIF_LLM_MODEL)")
			}
			if client != nil && providerName(p) == providerName(effProvider) && modelName(mdl) == modelName(effModel) {
				return client, nil
			}
			key := providerName(p) + "|" + modelName(mdl)
			mu.Lock()
			defer mu.Unlock()
			if c, ok := sessClients[key]; ok {
				return c, nil
			}
			base := ""
			if providerName(p) == providerName(effProvider) {
				base = effBase
			}
			c, err := buildClient(p, mdl, false, "", base)
			if err != nil {
				return nil, fmt.Errorf("switch to %s/%s: %w", providerName(p), modelName(mdl), err)
			}
			sessClients[key] = c
			return c, nil
		}
		var lastRes agent.Result
		ranAny := false
		// Per-session conversation history (concurrent live sessions each
		// keep their own), and which session owns which run.
		histories := map[string][]llm.Message{"s1": append([]llm.Message{}, resumeHistory...)}
		var runSess sync.Map // run id -> session id
		wts := newWorktreeSessions(root)
		ctl := newSessionControl(root, wts.rootFor)
		send := func(sess string, msg tea.Msg) { prog.Send(tui.SessionEventMsg{Session: sess, Msg: msg}) }
		var liveCS *commands.State // set below once cs exists; submit reads its Thinking live
		// liveState mirrors the TUI commands.State so /mode switches made
		// inside the session apply to the next submit (the CLI flag seeds
		// cfg.agentMode; the state wins once the session is live).
		var liveState *commands.State
		submit := func(sess, task string, imgPaths []string, plan bool) {
			runID2, serr := st.NewRun(task)
			if serr != nil {
				go send(sess, tui.DoneMsg{Status: "error", Note: serr.Error()})
				return
			}
			runSess.Store(runID2, sess)
			defer runSess.Delete(runID2)
			client, cerr := sessionClient()
			if cerr != nil {
				go send(sess, tui.DoneMsg{Status: "error", Note: cerr.Error()})
				return
			}
			imgs, lerr := loadImages(imgPaths)
			if lerr != nil {
				go send(sess, tui.DoneMsg{Status: "error", Note: lerr.Error()})
				return
			}
			rctx, cancel2 := context.WithTimeout(context.Background(), 20*time.Minute)
			defer cancel2()
			defer ctl.startRun(sess, cancel2)()
			cfg2 := cfg
			cfg2.runID = runID2
			if liveState != nil {
				mu.Lock()
				cfg2.agentMode = liveState.Mode
				mu.Unlock()
			}
			if plan {
				// Plan-and-execute steps must be able to edit.
				cfg2.agentMode = project.ModeBuild
			}
			cfg2.images = imgs
			if liveCS != nil && liveCS.Thinking != "" {
				cfg2.reasoningEffort = liveCS.Thinking
			}
			if wroot := wts.rootFor(sess); wroot != cfg2.root {
				cfg2.root = wroot // this session works in its own git worktree
				cfg2.policy.Root = wroot
			}
			cfg2.compactFocus = commands.TakeCompactFocus()
			if lv := commands.Thinking(); lv != "" {
				cfg2.reasoningEffort = lv // /thinking override for this session's runs
			}
			if commands.TakeCompact() {
				cfg2.forceCompact = true // compact this run's history once, keep the normal budget
			}
			cfg2.systemAppend = heal.ContextText(root, task)
			if prof.SystemAppend != "" {
				cfg2.systemAppend = prof.SystemAppend + "\n\n" + cfg2.systemAppend
			}
			commands.DrainSteer() // drop steering typed while idle: it targets a run
			cfg2.userInbox = commands.DrainSteer
			cfg2.onDelta = func(turn int, text string) {
				send(sess, tui.FormatEvent("llm_delta", map[string]any{"turn": turn, "text": text}))
			}
			cfg2.approveFn = func(tool, reason, args string) bool {
				reply := make(chan bool, 1)
				msg := tui.ApprovalMsg{Tool: tool, Reason: reason, Args: args, Reply: reply}
				if cfg2.perms != nil && json.Valid([]byte(args)) {
					if rule := project.SuggestRule(tool, json.RawMessage(args)); rule != "" {
						msg.Rule = rule
						msg.Always = func(r string) error {
							return cfg2.perms.Persist("allow", r, "user", root, homeDir())
						}
						msg.Remember = func(r string) error {
							return cfg2.perms.AddSessionRule(r)
						}
					}
				}
				send(sess, msg)
				select {
				case ok := <-reply:
					return ok
				case <-rctx.Done():
					return false
				}
			}
			mu.Lock()
			hist := append([]llm.Message{}, histories[sess]...)
			mu.Unlock()
			cfg2.history = hist
			cfg2.eventHook = func(kind string, p map[string]any) {
				send(sess, tui.FormatEvent(kind, p))
			}
			var r agent.Result
			var e error
			if plan {
				var planOut agent.PlanResult
				planOut, e = agent.RunPlanOpts(rctx, plannerClientFor(cfg, client), task, func(ctx2 context.Context, brief string, idx int) (agent.Result, error) {
					subID, serr := st.NewRun(brief)
					if serr != nil {
						return agent.Result{}, serr
					}
					cfg3 := cfg2
					cfg3.runID = subID
					sub, serr := runAgent(ctx2, cfg3, client, brief)
					// Each step gets its own transcript: score its injected
					// lessons from its own finished event, not the parent's.
					_ = st.Event(subID, "finished", map[string]any{"status": string(sub.Status), "turns": sub.Turns, "note": sub.Note})
					_ = heal.TrackOutcome(root, subID)
					return sub, serr
				}, agent.PlanOptions{MaxReplans: planReplansFor(cfg)}, func(kind string, p map[string]any) {
					_ = st.Event(runID2, kind, p)
					send(sess, tui.FormatEvent(kind, p))
				})
				note := fmt.Sprintf("plan: %d/%d steps done", planOut.CompletedAt, len(planOut.Steps))
				if planOut.Status != agent.StatusDone {
					note += " (partial handoff)"
				}
				r = agent.Result{Status: planOut.Status, Turns: planOut.TotalTurns, Final: planOut.Final, Note: note}
			} else {
				r, e = runAgent(rctx, cfg2, client, task)
			}
			_ = st.Event(runID2, "finished", map[string]any{"status": string(r.Status), "turns": r.Turns, "note": r.Note})
			_ = heal.TrackOutcome(root, runID2)
			ctl.finishRun(sess, runID2)
			mu.Lock()
			lastRes, ranAny = r, true
			mu.Unlock()
			fin := r.Final
			if fin == "" {
				fin = r.Note
			}
			if len(fin) > 500 {
				fin = fin[:500]
			}
			mu.Lock()
			h := append(histories[sess],
				llm.Message{Role: "user", Content: task},
				llm.Message{Role: "assistant", Content: fin})
			if len(h) > 40 {
				h = h[len(h)-40:]
			}
			histories[sess] = h
			mu.Unlock()
			done := tui.DoneMsg{Status: "error", Note: fmt.Sprint(e)}
			if e == nil {
				done = tui.DoneMsg{Status: string(r.Status), Turns: r.Turns, Final: r.Final, Note: r.Note}
			}
			go send(sess, done) // async: program may already have quit
		}
		// Policy/checker/checkpoint events are recorded straight to the
		// store (not via the loop hook); mirror side events into the TUI.
		st.TapRun = func(runID, kind string, p map[string]any) {
			if tui.IsSideEvent(kind, p) && prog != nil {
				sess, _ := runSess.Load(runID)
				id, _ := sess.(string)
				send(id, tui.FormatEvent(kind, p))
			}
		}
		defer func() { st.TapRun = nil }()
		cs := &commands.State{Provider: provInfo, Model: modelInfo, MCP: *useMCP, Speak: *speak,
			Plan: *planFlag, Thinking: effThinking, Mode: effAgentMode, Task: *task, Workspace: root, Files: workspaceFiles(root), Images: append([]string{}, imagePaths...)}
		liveCS = cs
		liveState = cs
		for _, mdl := range strings.Split(*modelsCycleF, ",") {
			if mdl = strings.TrimSpace(mdl); mdl != "" {
				cs.ModelCycle = append(cs.ModelCycle, mdl)
			}
		}
		if effProvider == "" {
			tui.ApplyPrefs(cs)
			if cs.Provider == "" {
				cs.Provider = provInfo
			}
		}
		if lessons, lerr := heal.LoadLessons(root); lerr == nil {
			cs.Lessons = len(lessons)
		}
		ttsC, _ := audio.FromEnv(os.Getenv("GIF_TTS_PROVIDER"))
		sttC, _ := audio.FromEnv(os.Getenv("GIF_STT_PROVIDER"))
		model := tui.NewRunWithInfo(cancel, provInfo, modelInfo, *task)
		resumeSess := func(sess, id string) error {
			h, prevTask, rerr := loadResume(root, id)
			if rerr != nil {
				return rerr
			}
			mu.Lock()
			cur := append(histories[sess], h...)
			if len(cur) > 40 {
				cur = cur[len(cur)-40:]
			}
			histories[sess] = cur
			mu.Unlock()
			fmt.Fprintf(os.Stderr, "resumed %s into %s (%d messages, task: %s)\n", id, sess, len(h), truncate(prevTask, 80))
			return nil
		}
		model = model.WithWorkspace(root)
		model.EnableSessionPrompt(cs, ttsC, sttC,
			func(task string, imgs []string, plan bool) { submit("s1", task, imgs, plan) },
			func(id string) error { return resumeSess("s1", id) })
		model.EnableSessions(submit, resumeSess)
		model.EnableWorktrees(wts.create, wts.closeSession)
		model.EnableControl(ctl.undo, ctl.redoLast, ctl.interrupt)
		model.EnableFork(func(from, to string) error {
			mu.Lock()
			histories[to] = append([]llm.Message{}, histories[from]...)
			mu.Unlock()
			return nil
		})
		prog = tea.NewProgram(model, tea.WithAltScreen())
		if _, perr := prog.Run(); perr != nil {
			fmt.Fprintln(os.Stderr, "tui:", perr)
		}
		cancel()
		mu.Lock()
		res = lastRes
		if !ranAny {
			res = agent.Result{Status: agent.StatusDone}
		}
		mu.Unlock()
	} else if *planFlag {
		var planOut agent.PlanResult
		planOut, err = agent.RunPlanOpts(ctx, plannerClientFor(cfg, client), *task, func(ctx2 context.Context, brief string, idx int) (agent.Result, error) {
			subID, serr := st.NewRun(brief)
			if serr != nil {
				return agent.Result{}, serr
			}
			cfg2 := cfg
			cfg2.runID = subID
			fmt.Fprintf(os.Stderr, "[plan step %d] %s\n", idx+1, brief)
			sub, serr := runAgent(ctx2, cfg2, client, brief)
			_ = st.Event(subID, "finished", map[string]any{"status": string(sub.Status), "turns": sub.Turns, "note": sub.Note})
			_ = heal.TrackOutcome(root, subID)
			return sub, serr
		}, agent.PlanOptions{MaxReplans: planReplansFor(cfg)}, func(kind string, p map[string]any) {
			_ = st.Event(runID, kind, p)
			if kind == "plan" {
				fmt.Fprintf(os.Stderr, "plan steps: %v\n", p["steps"])
			}
		})
		res = agent.Result{Status: planOut.Status, Turns: planOut.TotalTurns, Final: planOut.Final,
			Note: fmt.Sprintf("plan: %d/%d steps done: %v", planOut.CompletedAt, len(planOut.Steps), planOut.Steps)}
	} else {
		res, err = runAgent(ctx, cfg, client, *task)
	}
	if err != nil {
		return err
	}
	_ = st.Event(runID, "finished", map[string]any{"status": string(res.Status), "turns": res.Turns, "note": res.Note})
	_ = heal.TrackOutcome(root, runID)
	// Local self-improvement: consolidate lessons and mine recurring failures
	// into golden cards. Never on the scripted/fake path, and never fatal.
	if autoLearnOn(prof.AutoLearn) && !*fake {
		autoLearn(root)
	}
	switch *outFmt {
	case "json", "stream-json":
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"type": "result", "status": string(res.Status), "turns": res.Turns,
			"run_id": runID, "final": res.Final, "note": res.Note, "transcript": filepath.Join(root, ".gif", "runs", runID)})
		if res.Status != agent.StatusDone {
			os.Exit(1)
		}
		return nil
	}
	if *quiet {
		// Print-only/quiet mode: emit just the final answer for easy scripting.
		if res.Final != "" {
			fmt.Println(res.Final)
		}
	} else {
		fmt.Printf("status=%s turns=%d run_id=%s\n", res.Status, res.Turns, runID)
		if res.Final != "" {
			fmt.Printf("final: %s\n", res.Final)
		}
		if res.Note != "" {
			fmt.Printf("note: %s\n", res.Note)
		}
		fmt.Printf("transcript: %s\n", filepath.Join(root, ".gif", "runs", runID))
	}
	if *speak && res.Final != "" {
		speakText(res.Final)
	}
	if res.Status != agent.StatusDone {
		os.Exit(1)
	}
	return nil
}

func cmdServeMCP(args []string) error {
	fs := flag.NewFlagSet("serve-mcp", flag.ExitOnError)
	ws := fs.String("workspace", ".", "workspace root")
	addr := fs.String("http", "", "serve MCP over HTTP at this address (e.g. :8765) instead of stdio")
	sbxF := fs.Bool("sandbox", false, "run shell/git tools sandboxed (network off; refused per-call if the host cannot sandbox)")
	sbxNetF := fs.String("sandbox-allow-net", "", "comma list of hosts the sandboxed commands may reach (macOS backend only)")
	_ = fs.Parse(args)
	root, err := absRoot(*ws)
	if err != nil {
		return err
	}
	reg := tools.Registry{Root: root}
	if *sbxF {
		reg = reg.WithSandbox(true).WithSandboxNet(splitCommaList(*sbxNetF))
	}
	srv := &mcp.Server{
		Reg:    reg,
		Policy: guard.Policy{Root: root},
	}
	if *addr != "" {
		listenAddr, token, lerr := mcpHTTPListen(*addr)
		if lerr != nil {
			return lerr
		}
		if token != "" {
			fmt.Fprintln(os.Stderr, "MCP HTTP auth: clients must send Authorization: Bearer $GIF_MCP_HTTP_TOKEN")
		}
		if host, _, _ := net.SplitHostPort(listenAddr); !isLoopbackHost(host) {
			fmt.Fprintf(os.Stderr, "WARNING: MCP tools are reachable beyond this machine on %s\n", listenAddr)
		}
		fmt.Fprintf(os.Stderr, "MCP HTTP listening on http://%s (POST JSON-RPC)\n", listenAddr)
		hs := &http.Server{
			Addr:              listenAddr,
			Handler:           mcp.NewHTTPHandlerToken(srv, token),
			ReadHeaderTimeout: 10 * time.Second,
		}
		return hs.ListenAndServe()
	}
	return srv.Serve(context.Background(), os.Stdin, os.Stdout)
}

// mcpHTTPListen normalises the HTTP bind address and decides the bearer
// token. Loopback binds are trusted (token optional); anything reachable from
// the network requires GIF_MCP_HTTP_TOKEN because MCP clients can run tools.
func mcpHTTPListen(addr string) (listenAddr, token string, err error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", "", fmt.Errorf("-http %q: %w", addr, err)
	}
	if host == "" {
		host = "127.0.0.1" // never expose the tool server on all interfaces by default
	}
	token = os.Getenv("GIF_MCP_HTTP_TOKEN")
	if !isLoopbackHost(host) && token == "" {
		return "", "", fmt.Errorf("refusing to serve MCP tools on %s without auth: set GIF_MCP_HTTP_TOKEN or bind 127.0.0.1", addr)
	}
	return net.JoinHostPort(host, port), token, nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func cmdRestore(args []string) error {
	fs := flag.NewFlagSet("restore", flag.ExitOnError)
	ws := fs.String("workspace", ".", "workspace root")
	runID := fs.String("run", "", "run id")
	seq := fs.Int("seq", 1, "checkpoint sequence")
	_ = fs.Parse(args)
	if *runID == "" {
		return fmt.Errorf("-run is required")
	}
	if !store.ValidRunID(*runID) {
		return fmt.Errorf("invalid run id %q (list ids with: gif sessions)", *runID)
	}
	root, err := absRoot(*ws)
	if err != nil {
		return err
	}
	if err := heal.RestoreRun(root, *runID, *seq); err != nil {
		return err
	}
	fmt.Printf("restored workspace %s to run %s checkpoint %03d\n", root, *runID, *seq)
	return nil
}

// --- eval ---

func parseTaskYAML(path string) map[string]string {
	out := map[string]string{}
	data, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if ok {
			out[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return out
}

func cmdEval(args []string) error {
	fs := flag.NewFlagSet("eval", flag.ExitOnError)
	tasksDir := fs.String("tasks", "evals/tasks", "directory of golden tasks")
	useMCP := fs.Bool("mcp", false, "execute tools via MCP subprocess")
	keep := fs.Bool("keep", false, "keep temp workspace copies")
	provider := fs.String("provider", "", "real-eval provider (with -real)")
	model := fs.String("model", "", "real-eval model (with -real)")
	fakeE := fs.Bool("fake", false, "use deterministic fake LLM for all tasks (ignores scripts)")
	realE := fs.Bool("real", false, "run tasks with a real model instead of script.json (needs -provider/-model or env)")
	ablateF := fs.String("ablate", "", "ablations (comma list): heal,retry,loopblock,detail,memory,rag,prune,learn,tool_search,ptc,compaction,coord,stall")
	maxUSDF := fs.Float64("max-usd", maxUSDBudget(), "max estimated USD per task (0 = off)")
	learn := fs.Bool("learn", false, "after the suite, run sleep consolidation so failures become lessons")
	outPath := fs.String("out", "", "write JSON report to this path")
	sandboxF := fs.Bool("sandbox", false, "run every task checker in a sandbox (network off, filesystem read-only outside the task dir); cards that cannot be sandboxed are SKIPPED. Cards with `sandbox: true` in task.yaml always do")
	matrix := fs.String("matrix", "", "run the suite once per ablation (baseline + heal,retry,loopblock,detail,memory,rag) writing one report each into this directory, then print the merged table")
	mconfigs := fs.String("matrix-configs", "", "with -matrix: ';'-separated configurations (use 'baseline' for the unablated row), default: baseline + every ablation, e.g. 'baseline;tool_search;ptc;compaction;coord'")
	budget := fs.Float64("budget-usd", 0, "with -matrix: stop once cumulative estimated cost reaches this many USD (0 = no cap); partial rows are reported as such")
	margin := fs.Float64("margin", 0.05, "with -matrix: non-inferiority margin in absolute pass-rate points (0.05 = 5pp)")
	gateF := fs.Bool("gate", false, "with -matrix: exit non-zero if a mechanism (tool_search, ptc, compaction, coord) fails the non-inferiority gate")
	modelsF := fs.String("models", "", "with -matrix -real: ';'-separated provider:model list to run the whole grid per model, e.g. 'ollama:qwen2.5:0.5b;ollama:qwen3.5-coder:latest' (bare model = -provider/GIF_PROVIDER); -budget-usd caps the TOTAL across models")
	bloat := fs.Int("bloat", 0, "inject N synthetic extension tools so Tool Search has something to defer (the tool_search ablation is a null without this)")
	splitF := fs.String("split", "all", "run only cards of this split: dev | heldout | all (held-out cards never feed lesson learning)")
	repeatF := fs.Int("repeat", 1, "run every card k times and report pass@1, pass@k and flaky cards")
	failFlaky := fs.Bool("fail-flaky", false, "with -repeat: exit non-zero when a card passes some runs and fails others")
	quarantineFlaky := fs.Bool("quarantine-flaky", false, "with -repeat: append flaky cards to <tasks>/../quarantine.txt so later runs skip them")
	inclQ := fs.Bool("include-quarantined", false, "also run cards listed in evals/quarantine.txt")
	only := fs.String("only", "", "comma list of task ids to run (default: all)")
	sleepDelta := fs.Bool("sleep-delta", false, "run the suite, sleep-consolidate, run it again, and report the before/after delta")
	_ = fs.Parse(args)
	entries, err := os.ReadDir(*tasksDir)
	if err != nil {
		return err
	}
	var ids []string
	for _, e := range entries {
		if e.IsDir() && (*only == "" || containsID(*only, e.Name())) {
			ids = append(ids, e.Name())
		}
	}
	sort.Strings(ids)
	ids, quarantined := filterCards(ids, *tasksDir, *splitF, *inclQ)
	if len(quarantined) > 0 {
		fmt.Printf("eval: %d quarantined card(s) skipped: %s\n", len(quarantined), strings.Join(quarantined, ", "))
	}
	if len(ids) == 0 {
		return fmt.Errorf("no tasks under %s (split=%s)", *tasksDir, *splitF)
	}
	originRoot, _ := absRoot(".")
	stEval, err := store.Open(originRoot)
	if err != nil {
		return err
	}
	models, merr := parseModelList(*modelsF, *provider)
	if merr != nil {
		return merr
	}
	if len(models) > 0 && !*realE {
		return fmt.Errorf("-models needs -real (it names real models per grid row)")
	}
	var evalClient llm.Client
	if (*realE || *fakeE) && len(models) == 0 {
		evalClient, err = buildClient(*provider, *model, *fakeE, "", "")
		if err != nil {
			return err
		}
	}
	eopts := evalOptions{
		useMCP: *useMCP, keep: *keep, realEval: *realE, fake: *fakeE,
		provider: *provider, model: *model, ablate: parseAblate(*ablateF),
		maxUSD: *maxUSDF, bloat: *bloat, sandbox: *sandboxF, originRoot: originRoot, st: stEval, client: evalClient,
	}
	if *matrix != "" {
		mo := matrixOptions{budgetUSD: *budget, margin: *margin, gate: *gateF, models: models}
		if *mconfigs != "" {
			for _, c := range strings.Split(*mconfigs, ";") {
				c = strings.TrimSpace(c)
				if c == "baseline" {
					c = ""
				}
				mo.configs = append(mo.configs, c)
			}
		}
		return runEvalMatrix(ids, *tasksDir, *matrix, eopts, *fakeE, mo)
	}
	skipped := 0
	runPass := func() (int, int, int, float64, []evalResult) {
		passed := 0
		totalIn, totalOut := 0, 0
		totalCost := 0.0
		var results []evalResult
		for _, id := range ids {
			r := evalOneFull(id, filepath.Join(*tasksDir, id), eopts)
			results = append(results, r)
			if r.Skip != "" {
				fmt.Printf("SKIP %s (%s)\n", id, r.Skip)
				skipped++
				continue
			}
			mark := "FAIL"
			if r.Pass {
				mark = "PASS"
				passed++
			}
			totalIn += r.TokensIn
			totalOut += r.TokensOut
			totalCost += r.CostUSD
			if r.Err != "" {
				fmt.Printf("%s %s error=%s\n", mark, id, r.Err)
			} else {
				fmt.Printf("%s %s status=%s turns=%d tokens=%d cost=$%.4f %.1fs\n",
					mark, id, r.Status, r.Turns, r.TokensIn+r.TokensOut, r.CostUSD, r.DurationSec)
			}
		}
		return passed, totalIn, totalOut, totalCost, results
	}
	passed, totalIn, totalOut, totalCost, results := runPass()
	if *repeatF > 1 {
		runs := map[string][]evalResult{}
		for _, r := range results {
			runs[r.ID] = append(runs[r.ID], r)
		}
		for i := 1; i < *repeatF; i++ {
			_, _, _, _, more := runPass()
			for _, r := range more {
				runs[r.ID] = append(runs[r.ID], r)
			}
		}
		rs := summarizeRepeats(runs)
		fmt.Println(rs)
		if *quarantineFlaky && len(rs.Flaky) > 0 {
			qpath := filepath.Join(filepath.Dir(*tasksDir), "quarantine.txt")
			if err := appendQuarantine(qpath, rs.Flaky); err != nil {
				fmt.Fprintln(os.Stderr, "quarantine:", err)
			} else {
				fmt.Printf("quarantined %d flaky card(s) in %s\n", len(rs.Flaky), qpath)
			}
		}
		if *failFlaky && len(rs.Flaky) > 0 {
			return fmt.Errorf("%d flaky card(s): %s", len(rs.Flaky), strings.Join(rs.Flaky, ", "))
		}
	}
	fmt.Printf("eval: %d/%d passed · tokens=%d · est. cost=$%.4f\n", passed, len(ids)-skipped, totalIn+totalOut, totalCost)
	if skipped > 0 {
		fmt.Printf("eval: %d card(s) skipped (sandbox unavailable on this host)\n", skipped)
	}
	{
		tau, cached, drift := 0.0, 0, 0
		for _, r := range results {
			tau += r.Tau
			cached += r.CachedIn
			drift += r.PrefixDrift
		}
		fmt.Printf("efficiency: tau=%.0f weighted tokens (cached*%.1f, output*%.0f) cache_hit_tokens=%d prefix_changes=%d (0=cache-stable)\n",
			tau, llm.WeightCached, llm.WeightOutput, cached, drift)
	}
	// Scoreboard (output per $/time): harness KPI.
	eligible := len(ids) - skipped
	wall := 0.0
	recovered := 0
	for _, r := range results {
		wall += r.DurationSec
		if r.Recovered {
			recovered++
		}
	}
	passRate := 0.0
	if eligible > 0 {
		passRate = float64(passed) / float64(eligible) * 100
	}
	costPerSuccess := 0.0
	if passed > 0 {
		costPerSuccess = totalCost / float64(passed)
	}
	costPerAttempt := 0.0
	if eligible > 0 {
		costPerAttempt = totalCost / float64(eligible)
	}
	tauTotal := 0.0
	for _, r := range results {
		tauTotal += r.Tau
	}
	tauPerSuccess := 0.0
	if passed > 0 {
		tauPerSuccess = tauTotal / float64(passed)
	}
	fmt.Println("--- scoreboard ---")
	fmt.Printf("pass_rate: %.1f%% (%d/%d)  failed=%d  skipped=%d  recovered=%d\n", passRate, passed, eligible, eligible-passed, skipped, recovered)
	fmt.Printf("cost: total=$%.4f  per_success=$%.4f  per_attempt=$%.4f\n", totalCost, costPerSuccess, costPerAttempt)
	fmt.Printf("time: wall=%.1fs  avg=%.1fs\n", wall, func() float64 {
		if eligible > 0 {
			return wall / float64(eligible)
		}
		return 0
	}())
	fmt.Printf("tokens: in=%d out=%d total=%d  tau_total=%.0f  tau_per_success=%.0f\n", totalIn, totalOut, totalIn+totalOut, tauTotal, tauPerSuccess)
	if *sleepDelta {
		before := results
		rep, lerr := heal.Consolidate(originRoot)
		if lerr != nil {
			return lerr
		}
		for _, ln := range rep.Lines {
			fmt.Println(ln)
		}
		fmt.Println("--- second pass (after sleep) ---")
		p2, in2, out2, c2, after := runPass()
		fmt.Printf("sleep-delta: passed %d -> %d · tokens %d -> %d · cost $%.4f -> $%.4f\n",
			passed, p2, totalIn+totalOut, in2+out2, totalCost, c2)
		for i := range before {
			if i < len(after) && (before[i].Pass != after[i].Pass || before[i].Turns != after[i].Turns) {
				fmt.Printf("  %s: pass %v -> %v, turns %d -> %d\n", before[i].ID, before[i].Pass, after[i].Pass, before[i].Turns, after[i].Turns)
			}
		}
		passed, totalIn, totalOut, totalCost, results = p2, in2, out2, c2, after
	}
	if *learn {
		rep, lerr := heal.Consolidate(originRoot)
		if lerr != nil {
			fmt.Println("learn: error:", lerr)
		} else {
			for _, ln := range rep.Lines {
				fmt.Println(ln)
			}
		}
	}
	if *outPath != "" {
		tauTotalReport := 0.0
		wallReport := 0.0
		recoveredReport := 0
		for _, r := range results {
			tauTotalReport += r.Tau
			wallReport += r.DurationSec
			if r.Recovered {
				recoveredReport++
			}
		}
		eligibleReport := len(ids) - skipped
		passRateReport := 0.0
		if eligibleReport > 0 {
			passRateReport = float64(passed) / float64(eligibleReport)
		}
		costPerSuccessReport := 0.0
		if passed > 0 {
			costPerSuccessReport = totalCost / float64(passed)
		}
		report := map[string]any{
			"generated_at": time.Now().UTC().Format(time.RFC3339),
			"provider":     providerName(*provider), "model": modelName(*model),
			"ablate": *ablateF, "scripted": !*realE, "total": len(ids), "passed": passed,
			"eligible": eligibleReport, "skipped": skipped, "failed": eligibleReport - passed,
			"pass_rate": passRateReport, "recovered": recoveredReport,
			"config_hash": evalConfigHash(eopts, *ablateF, ids),
			"tokens_in":   totalIn, "tokens_out": totalOut, "cost_usd_est": totalCost,
			"cost_per_success_usd": costPerSuccessReport,
			"tau_total":            tauTotalReport, "wall_seconds": wallReport,
			"results": results,
		}
		data, merr := json.MarshalIndent(report, "", "  ")
		if merr == nil {
			merr = os.WriteFile(*outPath, data, 0o644)
		}
		if merr != nil {
			return merr
		}
		fmt.Printf("report written: %s\n", *outPath)
	}
	if passed != len(ids)-skipped {
		os.Exit(1)
	}
	return nil
}

func evalOne(id, taskDir string, useMCP, keep bool) (bool, int, string, error) {
	meta := parseTaskYAML(filepath.Join(taskDir, "task.yaml"))
	goal := meta["goal"]
	if goal == "" {
		goal = meta["task"]
	}
	checkerCmd := meta["checker"]
	if checkerCmd == "" {
		checkerCmd = "go test ./..."
	}
	maxTurns := 15
	if v, err := strconv.Atoi(meta["max_turns"]); err == nil && v > 0 {
		maxTurns = v
	}
	work, err := os.MkdirTemp("", "gif-eval-"+id+"-*")
	if err != nil {
		return false, 0, "", err
	}
	if !keep {
		defer os.RemoveAll(work)
	}
	repoSrc := filepath.Join(taskDir, "repo")
	if _, err := os.Stat(repoSrc); err != nil {
		return false, 0, "", fmt.Errorf("missing repo/: %w", err)
	}
	if err := heal.CopyTree(repoSrc, work, nil); err != nil {
		return false, 0, "", err
	}
	root, _ := absRoot(work)
	st, err := store.Open(root)
	if err != nil {
		return false, 0, "", err
	}
	runID, err := st.NewRun(goal)
	if err != nil {
		return false, 0, "", err
	}
	var client llm.Client
	scriptPath := filepath.Join(taskDir, meta["script"])
	if meta["script"] == "" {
		scriptPath = filepath.Join(taskDir, "script.json")
	}
	if _, err := os.Stat(scriptPath); err == nil {
		client, err = loadScript(scriptPath)
		if err != nil {
			return false, 0, "", err
		}
	} else {
		client = &llm.Fake{Script: []llm.Response{{Text: "fake: no script, claiming done"}}}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	res, err := runAgent(ctx, runConfig{
		root: root, st: st, runID: runID,
		policy:   guard.Policy{Root: root},
		checker:  checkerCmd,
		useMCP:   useMCP,
		maxTurns: maxTurns,
	}, client, goal)
	if err != nil {
		return false, 0, "", err
	}
	finalPass := verifier(root, checkerCmd, st, runID)(ctx)
	return finalPass, res.Turns, string(res.Status), nil
}

func cmdModels(args []string) error {
	fs := flag.NewFlagSet("models", flag.ExitOnError)
	provider := fs.String("provider", "", "provider name (default GIF_PROVIDER/openai). ollama lists local models")
	_ = fs.Parse(args)
	name := providerName(*provider)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	infos, err := llm.ListModelInfos(ctx, name)
	if err != nil {
		if lp, ok := llm.Lookup(name); ok && lp.Name == "ollama" {
			return fmt.Errorf("%w (start `ollama serve`, pull with `ollama pull <model>`; endpoint honours OLLAMA_HOST)", err)
		}
		return err
	}
	p, _ := llm.Lookup(name)
	fmt.Printf("%s (%s): %d models (catalog metadata may be approximate)\n", name, p.Label, len(infos))
	fmt.Printf("  %-38s %-8s %-7s %-7s %s\n", "MODEL", "CONTEXT", "TOOLS", "VISION", "COST $in/$out per 1M")
	boolStr := func(b bool) string {
		if b {
			return "yes"
		}
		return "no"
	}
	for _, m := range infos {
		cost := "—"
		if m.CostIn > 0 || m.CostOut > 0 {
			cost = fmt.Sprintf("%.2f/%.2f", m.CostIn, m.CostOut)
		}
		extra := ""
		if m.Reasoning {
			extra = " reasoning"
		}
		fmt.Printf("  %-38s %-8s %-7s %-7s %s%s\n", m.ID, m.ContextStr(), boolStr(m.ToolCall), boolStr(m.Vision), cost, extra)
	}
	if len(infos) == 0 {
		fmt.Println("  (none reported — for ollama run: ollama pull llama3.1)")
	}
	return nil
}

// cmdRepl is the plain-terminal interactive loop: type a task to run it,
// slash commands manage provider/model/images/voice for the session.
func cmdRepl(root, provider, model string, fake bool, script, checker string, useMCP, approve bool, maxTurns int, speakFlag bool, initImages []string, baseURL string, ctxFallback int, ablate map[string]bool, maxUSD float64, mcpHTTP string, mcpServers []config.MCPServer, skills []plugins.Skill, thinking string, exts []*extensions.Extension, formatter string, agentMode string) error {
	st, err := store.Open(root)
	if err != nil {
		return err
	}
	client, err := buildClient(provider, model, fake, script, baseURL)
	if err != nil {
		return err
	}
	state := &commands.State{Provider: providerName(provider), Model: modelName(model), Thinking: thinking, MCP: useMCP, Speak: speakFlag, Workspace: root, Mode: agentMode, Images: append([]string{}, initImages...)}
	cb := commands.Callbacks{
		Models: func() ([]string, error) {
			return llm.ListModelsFor(context.Background(), state.Provider)
		},
		Speak: func(text string) error {
			c, err := audio.FromEnv(os.Getenv("GIF_TTS_PROVIDER"))
			if err != nil {
				return err
			}
			data, ext, err := c.Speak(context.Background(), text)
			if err != nil {
				return err
			}
			_, _, err = audio.Play(context.Background(), data, ext)
			return err
		},
		Dictate: func() (string, error) { return recordTask(context.Background()) },
		Clear:   func() { fmt.Print("\033[2J\033[H") },
		Update:  updateHandler,
	}
	fmt.Println("GIF REPL — type a task to run it, /help for slash commands, /exit to quit")
	for {
		fmt.Print("gif> ")
		line, rerr := stdinReader.ReadString('\n')
		line = strings.TrimSpace(line)
		if line == "" {
			if rerr != nil {
				break // EOF
			}
			continue
		}
		if strings.HasPrefix(line, "/") {
			res, err := commands.Execute(context.Background(), state, cb, line)
			if err != nil {
				fmt.Println("error:", err)
				continue
			}
			if res.Output != "" {
				fmt.Println(res.Output)
			}
			if res.Quit {
				break
			}
			if res.Action != "run" {
				continue
			}
			line = state.Task
		} else {
			state.Task = line
		}
		// !shell (pi/OpenCode parity): run the command now; !cmd also feeds
		// its output into the next model turn, !!cmd stays local-only.
		if strings.HasPrefix(line, "!") {
			silent := strings.HasPrefix(line, "!!")
			cmdText := strings.TrimSpace(line[1:])
			if silent {
				cmdText = strings.TrimSpace(line[2:])
			}
			if cmdText == "" {
				continue
			}
			out, serr := tools.RunShell(context.Background(), root, cmdText, 120*time.Second)
			fmt.Printf("$ %s\n%s\n", cmdText, out)
			if serr != nil {
				fmt.Println("error:", serr)
			}
			if silent {
				continue
			}
			state.Task = fmt.Sprintf("User ran this shell command in the workspace (output follows; act on it if relevant):\n$ %s\n%s", cmdText, out)
		}
		// One agent run for this task line.
		runID, err := st.NewRun(state.Task)
		if err != nil {
			return err
		}
		images, err := loadImages(state.Images)
		if err != nil {
			fmt.Println("error:", err)
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
		replCfg := runConfig{
			root: root, st: st, runID: runID,
			policy:           guard.Policy{Root: root, ApproveDestructive: approve},
			checker:          checker,
			useMCP:           state.MCP,
			mcpHTTP:          mcpHTTP,
			mcpServers:       mcpServers,
			skills:           skills,
			maxTurns:         maxTurns,
			images:           images,
			prompt:           true,
			agentMode:        state.Mode,
			systemAppend:     heal.ContextText(root, state.Task),
			maxContextTokens: contextTokenBudget(ctxFallback),
			reasoningEffort:  state.Thinking,
			formatter:        formatter,
			extensions:       exts,
		}
		applyAblate(&replCfg, ablate, maxUSD)
		res, err := runAgent(ctx, replCfg, client, state.Task)
		cancel()
		if err != nil {
			fmt.Println("error:", err)
			continue
		}
		_ = st.Event(runID, "finished", map[string]any{"status": string(res.Status), "turns": res.Turns, "note": res.Note})
		_ = heal.TrackOutcome(root, runID)
		fmt.Printf("status=%s turns=%d run_id=%s\n", res.Status, res.Turns, runID)
		if res.Final != "" {
			fmt.Printf("final: %s\n", res.Final)
		}
		if res.Note != "" {
			fmt.Printf("note: %s\n", res.Note)
		}
		if state.Speak && res.Final != "" {
			speakText(res.Final)
		}
	}
	return nil
}

func cmdIndex(args []string) error {
	fs := flag.NewFlagSet("index", flag.ExitOnError)
	ws := fs.String("workspace", ".", "workspace root")
	query := fs.String("query", "", "print a context pack for this query")
	_ = fs.Parse(args)
	root, err := absRoot(*ws)
	if err != nil {
		return err
	}
	idx, err := rag.Build(root)
	if err != nil {
		return err
	}
	files, syms := idx.Stats()
	snap := filepath.Join(root, ".gif", "index.json")
	_ = idx.Save(snap)
	fmt.Printf("index: %d files, %d symbols (skipped %d) -> %s\n", files, syms, idx.Skipped, snap)
	if idx.EmbedModel != "" {
		fmt.Printf("embeddings: %d files via %s (hybrid retrieval on)\n", len(idx.Embeddings), idx.EmbedModel)
	}
	if idx.EmbedError != "" {
		fmt.Fprintf(os.Stderr, "warning: embeddings skipped: %s (lexical retrieval still works)\n", idx.EmbedError)
	}
	if *query != "" {
		fmt.Println(idx.Query(*query, 8000))
	}
	return nil
}

func cmdSleep(args []string) error {
	fs := flag.NewFlagSet("sleep", flag.ExitOnError)
	ws := fs.String("workspace", ".", "workspace root")
	_ = fs.Parse(args)
	root, err := absRoot(*ws)
	if err != nil {
		return err
	}
	rep, err := heal.Consolidate(root)
	if err != nil {
		return err
	}
	for _, ln := range rep.Lines {
		fmt.Println(ln)
	}
	if crep, cerr := learn.Curate(root, false); cerr == nil {
		for _, l := range crep.Retired {
			fmt.Println("skill curator retired", l)
		}
	}
	// Refresh the code index as part of the sleep cycle (doc 06 §3 step 4).
	if idx, err := rag.Build(root); err == nil {
		_ = idx.Save(filepath.Join(root, ".gif", "index.json"))
		files, syms := idx.Stats()
		fmt.Printf("index refreshed: %d files, %d symbols\n", files, syms)
	}
	return nil
}

func gifCard(name, url string) a2a.Card {
	var skills []a2a.Skill
	for _, s := range tools.Schemas() {
		skills = append(skills, a2a.Skill{Name: s.Name, Description: s.Description})
	}
	if url == "" {
		url = "http://127.0.0.1:8080"
	}
	return a2a.Card{
		ProtocolVersion: "0.1", Name: name, URL: url, Version: version,
		Description:  "GIF — Go Intelligent Fixer coding agent (self-healing, MCP tools, policy-gated)",
		Skills:       skills,
		Capabilities: map[string]bool{"streaming": true, "pushNotifications": false},
	}
}

func cmdA2ACard(args []string) error {
	fs := flag.NewFlagSet("a2a-card", flag.ExitOnError)
	name := fs.String("name", "gif-agent", "agent name")
	url := fs.String("url", "http://127.0.0.1:8080", "agent base URL")
	_ = fs.Parse(args)
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(gifCard(*name, *url))
}

func cmdServeA2A(args []string) error {
	fs := flag.NewFlagSet("serve-a2a", flag.ExitOnError)
	ws := fs.String("workspace", ".", "workspace root")
	host := fs.String("host", "127.0.0.1", "bind host")
	port := fs.Int("port", 8080, "bind port")
	name := fs.String("name", "gif-agent", "agent name")
	fake := fs.Bool("fake", false, "use deterministic fake LLM")
	script := fs.String("script", "", "path to script.json for the fake LLM")
	provider := fs.String("provider", "", "LLM provider")
	model := fs.String("model", "", "model name")
	maxTurns := fs.Int("max-turns", 25, "max agent turns per delegated task")
	isolate := fs.Bool("isolate", true, "run each delegated task in its own temporary git worktree (parallel-safe)")
	_ = fs.Parse(args)
	root, err := absRoot(*ws)
	if err != nil {
		return err
	}
	client, err := buildClient(*provider, *model, *fake, *script, "")
	if err != nil {
		return err
	}
	st, err := store.Open(root)
	if err != nil {
		return err
	}
	addr := fmt.Sprintf("%s:%d", *host, *port)
	token := strings.TrimSpace(os.Getenv("GIF_A2A_TOKEN"))
	if !isLoopbackHost(*host) && token == "" {
		return fmt.Errorf("refusing to serve the A2A agent on %s without auth: set GIF_A2A_TOKEN (or bind 127.0.0.1)", *host)
	}
	card := gifCard(*name, "http://"+addr)
	// Advertise local skill tools in the Agent Card (manifest read only; no
	// skill command runs here).
	for _, sk := range plugins.Load(root).Skills {
		card.Skills = append(card.Skills, a2a.Skill{Name: sk.Name, Description: sk.Description})
	}
	handler := a2a.NewAuthHandler(card, func(ctx context.Context, taskID, task string) (a2a.Result, error) {
		runID, err := st.NewRun(task)
		if err != nil {
			return a2a.Result{}, err
		}
		// Parallel-safe isolation: each delegated task gets its own worktree
		// of HEAD. Non-git workspaces (or -isolate=false) share the workspace.
		taskRoot := root
		var wt *worktree.Tree
		if *isolate {
			w, werr := worktree.Create(root)
			switch {
			case werr == nil:
				wt = w
				taskRoot = w.Dir
				defer func() { _ = wt.Remove() }()
			case errors.Is(werr, worktree.ErrNotGit):
				// shared workspace is the documented fallback
			default:
				fmt.Fprintf(os.Stderr, "warning: worktree isolation unavailable: %v (using shared workspace)\n", werr)
			}
		}
		rctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
		defer cancel()
		res, err := runAgent(rctx, runConfig{
			root: taskRoot, st: st, runID: runID,
			policy:       guard.Policy{Root: taskRoot},
			maxTurns:     *maxTurns,
			systemAppend: heal.ContextText(root, task),
		}, client, task)
		if err != nil {
			return a2a.Result{TaskID: taskID, Status: "failed", Summary: err.Error()}, nil
		}
		status := "partial"
		if res.Status == agent.StatusDone {
			status = "completed"
		}
		summary := res.Final
		if summary == "" {
			summary = res.Note
		}
		artifacts := []string{filepath.Join(root, ".gif", "runs", runID)}
		if wt != nil {
			summary += "\n(isolated worktree: edits are in delegated.patch and were NOT applied to the workspace)"
			if diff, derr := wt.Diff(); derr == nil && strings.TrimSpace(diff) != "" {
				patch := filepath.Join(root, ".gif", "runs", runID, "delegated.patch")
				if os.MkdirAll(filepath.Dir(patch), 0o755) == nil && os.WriteFile(patch, []byte(diff), 0o644) == nil {
					artifacts = append(artifacts, patch)
				}
			}
		}
		return a2a.Result{TaskID: taskID, Status: status, Summary: summary, Artifacts: artifacts}, nil
	}, token)
	fmt.Fprintf(os.Stderr, "gif a2a agent %q listening on http://%s (card at /.well-known/agent-card.json)\n", *name, addr)
	return http.ListenAndServe(addr, handler)
}

func cmdDelegate(args []string) error {
	fs := flag.NewFlagSet("delegate", flag.ExitOnError)
	url := fs.String("url", "", "agent base URL (from its Agent Card)")
	task := fs.String("task", "", "task to delegate")
	webhook := fs.String("webhook", "", "A2A pushNotificationUrl: the agent POSTs one terminal event here (https or loopback only)")
	taskID := fs.String("task-id", "", "task id (default: timestamp)")
	stream := fs.Bool("stream", false, "consume the SSE progress stream (/tasks/stream) instead of one blocking call")
	_ = fs.Parse(args)
	if *url == "" || *task == "" {
		return fmt.Errorf("-url and -task are required")
	}
	ctx := context.Background()
	card, err := a2a.FetchCard(ctx, *url)
	if err != nil {
		return err
	}
	fmt.Printf("agent: %s (%s) skills=%d\n", card.Name, card.URL, len(card.Skills))
	id := *taskID
	if id == "" {
		id = "gif-" + time.Now().Format("20060102-150405")
	}
	var res a2a.Result
	if *stream {
		res, err = a2a.DelegateStream(ctx, *url, id, *task, func(ev a2a.StreamEvent) error {
			fmt.Fprintf(os.Stderr, "[a2a %s] %s\n", ev.Event, truncate(string(ev.Data), 300))
			return nil
		})
	} else {
		res, err = a2a.DelegateWithWebhook(ctx, *url, id, *task, *webhook)
	}
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(res)
}

func cmdProviders(args []string) error {
	fmt.Printf("%-12s %-20s %-18s %-30s %s\n", "PROVIDER", "LABEL", "REGION", "KEY ENV", "NOTES")
	for _, p := range llm.AllProviders() {
		keys := strings.Join(p.KeyEnvs, "/")
		if keys == "" {
			keys = "(none)"
		}
		fmt.Printf("%-12s %-20s %-18s %-30s %s\n", p.Name, p.Label, p.Region, keys, p.Notes)
	}
	fmt.Println("\nSelect with -provider NAME -model NAME, or GIF_PROVIDER/GIF_LLM_MODEL env.")
	fmt.Println("Any other OpenAI-compatible endpoint: GIF_LLM_BASE_URL + GIF_LLM_MODEL.")
	return nil
}

func cmdTTS(args []string) error {
	fs := flag.NewFlagSet("tts", flag.ExitOnError)
	text := fs.String("text", "", "text to speak (or -stdin)")
	useStdin := fs.Bool("stdin", false, "read text from stdin")
	out := fs.String("out", "", "write audio to this file (default: temp file)")
	play := fs.Bool("play", false, "also play the audio aloud")
	_ = fs.Parse(args)
	if *useStdin {
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			return err
		}
		*text = string(data)
	}
	if strings.TrimSpace(*text) == "" {
		return fmt.Errorf("-text (or -stdin) is required")
	}
	client, err := audio.FromEnv(os.Getenv("GIF_TTS_PROVIDER"))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	data, ext, err := client.Speak(ctx, *text)
	if err != nil {
		return err
	}
	path := *out
	if path == "" {
		f, err := os.CreateTemp("", "gif-tts-*."+ext)
		if err != nil {
			return err
		}
		path = f.Name()
		_ = f.Close()
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return err
	}
	played := false
	if *play {
		_, played, _ = audio.Play(ctx, data, ext)
	}
	fmt.Printf("saved=%s bytes=%d played=%v\n", path, len(data), played)
	return nil
}

func cmdSTT(args []string) error {
	fs := flag.NewFlagSet("stt", flag.ExitOnError)
	file := fs.String("file", "", "audio file to transcribe (wav/mp3/...)")
	_ = fs.Parse(args)
	if *file == "" {
		return fmt.Errorf("-file is required")
	}
	data, err := os.ReadFile(*file)
	if err != nil {
		return err
	}
	client, err := audio.FromEnv(os.Getenv("GIF_STT_PROVIDER"))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	text, err := client.Transcribe(ctx, data, filepath.Base(*file))
	if err != nil {
		return err
	}
	fmt.Println(text)
	return nil
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}

// containsID reports whether id is in the comma-separated list.
func containsID(list, id string) bool {
	for _, p := range strings.Split(list, ",") {
		if strings.TrimSpace(p) == id {
			return true
		}
	}
	return false
}

// cmdPackaging renders the package-manager manifests for a release from its
// checksums.txt (used by the release workflow; see docs/21).
func cmdPackaging(args []string) error {
	fs := flag.NewFlagSet("packaging", flag.ExitOnError)
	ver := fs.String("version", version, "release version (e.g. 0.9.0 or v0.9.0)")
	sumsPath := fs.String("checksums", "dist/checksums.txt", "goreleaser checksums.txt")
	out := fs.String("out", "dist/packaging", "output directory")
	_ = fs.Parse(args)
	data, err := os.ReadFile(*sumsPath)
	if err != nil {
		return err
	}
	sums, err := packaging.ParseChecksums(string(data))
	if err != nil {
		return err
	}
	files, err := packaging.Render(*ver, sums)
	if err != nil {
		return err
	}
	for name, body := range files {
		p := filepath.Join(*out, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			return err
		}
		fmt.Println("wrote", p)
	}
	return nil
}

func homeDir() string {
	h, _ := os.UserHomeDir()
	return h
}

// permissionsHandler implements /permissions over a live rule set.
func permissionsHandler(ps *project.PermSet, root string) func(string) (string, error) {
	return func(args string) (string, error) {
		f := strings.Fields(args)
		if len(f) == 0 {
			return "tool rules (deny > ask > allow):\n" + ps.Describe(), nil
		}
		if f[0] == "explain" {
			// Dry run: /permissions explain <tool> <args...> names the
			// rule that would decide the call.
			if len(f) < 3 {
				return "", fmt.Errorf("usage: /permissions explain <tool> <command-or-path>")
			}
			tool := f[1]
			rest := f[2:]
			if rest[len(rest)-1] == "workspace" && len(rest) > 1 {
				rest = rest[:len(rest)-1]
			}
			var argsJSON []byte
			switch tool {
			case "write_file", "edit_file", "read_file", "patch":
				argsJSON, _ = json.Marshal(map[string]string{"path": rest[0]})
			default:
				argsJSON, _ = json.Marshal(map[string]string{"command": strings.Join(rest, " ")})
			}
			base, _ := guard.Policy{Root: root}.Check(tool, argsJSON)
			return ps.Explain(tool, argsJSON, base.String()), nil
		}
		scope := "user"
		if f[len(f)-1] == "workspace" {
			scope, f = "workspace", f[:len(f)-1]
		}
		if len(f) < 2 {
			return "", fmt.Errorf("usage: /permissions [allow|ask|deny|remove RULE] [workspace]")
		}
		rule := strings.Join(f[1:], " ")
		switch f[0] {
		case "allow", "ask", "deny":
			if err := ps.Persist(f[0], rule, scope, root, homeDir()); err != nil {
				return "", err
			}
			return fmt.Sprintf("%s rule saved (%s): %s", f[0], scope, rule), nil
		case "remove-from":
			// remove-from <session|persisted> <kind> <rule...> (issue #72):
			// scoped removal so a session copy shadowing a persisted rule
			// can be dropped without touching the persisted one.
			if len(f) < 4 {
				return "", fmt.Errorf("usage: remove-from <session|persisted> <kind> <rule>")
			}
			scopedRule := strings.Join(f[3:], " ")
			ok, err := ps.RemoveScoped(f[1], f[2], scopedRule, root, homeDir())
			if err != nil {
				return "", err
			}
			if !ok {
				return "", fmt.Errorf("no such %s %s rule %q", f[1], f[2], scopedRule)
			}
			return "removed " + scopedRule, nil
		case "setkind":
			// setkind <session|persisted> <from> <to> <rule...> (issue #72).
			if len(f) < 5 {
				return "", fmt.Errorf("usage: setkind <session|persisted> <from> <to> <rule>")
			}
			setRule := strings.Join(f[4:], " ")
			if err := ps.SetKindScoped(f[1], f[2], f[3], setRule, root, homeDir()); err != nil {
				return "", err
			}
			return fmt.Sprintf("moved %s rule to %s: %s", f[2], f[3], setRule), nil
		case "remove", "rm":
			ok, err := ps.Remove(rule, root, homeDir())
			if err != nil {
				return "", err
			}
			if !ok {
				return "", fmt.Errorf("no such rule %q", rule)
			}
			return "removed " + rule, nil
		}
		return "", fmt.Errorf("unknown action %q", f[0])
	}
}

// ptcReadOnly lists the tools a run_code dry run may really execute.
func ptcReadOnly(name string) bool {
	switch name {
	case "read_file", "list_dir", "search", "find", "code_context", "git_diff", "git_status":
		return true
	}
	return false
}
