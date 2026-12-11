# GIF

**GIF (Go Intelligent Fixer): Design and Evaluation of a Self-Healing, MCP-Native Multi-Agent Coding System in Go**

> Naming: one-word codename in the Gemini/Jules/AlphaCode style. **GIF = Go
> Intelligent Fixer** (pronounced “jiff”) — Go-based, and a *fixer*: healing,
> checkpoint-rollback, and sleep-time consolidation are the product. This
> replaces the former working title “RelayOps” (the `C:\RELAYOPS` folder name
> is a legacy path only; the project and binary are `gif`, module
> `github.com/KunjShah95/gif`).

A final-year project that builds a coding agent **from scratch in Go** — no Python
LangChain wrapper — implementing, in prioritised depth:

MCP (Model Context Protocol) · A2A (Agent2Agent, lite) · multi-agent orchestration ·
context engineering · guardrails & Responsible AI (RAI) · ReAct / plan-execute /
reflection patterns · RAG / GraphRAG-lite · evaluations & observability ·
self-healing ( incl. a *sleep-time consolidation* cycle) · self-improvement
(scaffold-level) · efficiency (token/cost/latency budgets).

> **One-line pitch for your supervisor:** *How can we build coding agents that are
> reliable, safer, and cheaper — by implementing the agent loop, tool protocol,
> recovery, and evaluation harness ourselves in Go, and measuring what actually helps?*

![GIF — the coding agent that heals itself](docs/assets/og-image.png)

## Screenshots

![GIF session demo — type a task, watch it run in the transcript, session panel alongside](docs/assets/gif-demo.gif)

**[⬇ Download the GIF demo as .MP4](docs/assets/gif-demo.mp4)** · Make your own in the [MotionLaunch studio](launchvideo/index.html) (Download .MP4 button)

| Compose | Run transcript | Session panel | Doctor |
|---|---|---|---|
| ![Compose welcome](docs/assets/gif-compose.png) | ![Run transcript with tools, code block and checker](docs/assets/gif-run.png) | ![Session panel: TODO + FILES](docs/assets/gif-session.png) | ![gif doctor checks](docs/assets/gif-doctor.png) |

**MotionLaunch** (`launchvideo/`): make your own launch film for GIF (or any
product) — browse prompt cards, fill a template's fields, preview on canvas,
export WebM/PNG, or copy the generated agent prompt/SKILL.md. Run
`launchvideo/index.html` or serve the folder (see docs/22).

---

## Read in this order

| # | Doc | What it answers |
|---|-----|-----------------|
| 1 | [docs/01-ideation-and-proposal.md](docs/01-ideation-and-proposal.md) | Title, problem, objectives, scope in/out, novelty, why Go |
| 2 | [docs/02-requirements-srs.md](docs/02-requirements-srs.md) | Functional / non-functional requirements, use cases |
| 3 | [docs/03-hld.md](docs/03-hld.md) | High-level architecture, containers, protocols, tech choices |
| 4 | [docs/04-lld.md](docs/04-lld.md) | Low-level design: packages, Go interfaces, state machines, schemas |
| 5 | [docs/05-agent-loop-and-patterns.md](docs/05-agent-loop-and-patterns.md) | ReAct loop, stop conditions, context engineering, orchestration patterns |
| 6 | [docs/06-self-healing-improving-efficiency.md](docs/06-self-healing-improving-efficiency.md) | Retries, checkpoints, sleep-time healing, lessons memory, efficiency levers |
| 7 | [docs/07-rai-guardrails-security.md](docs/07-rai-guardrails-security.md) | Sandbox, permissions, prompt-injection defence, audit, HITL |
| 8 | [docs/08-rag-and-graphrag.md](docs/08-rag-and-graphrag.md) | Codebase index, retrieval, GraphRAG-lite |
| 9 | [docs/09-evaluation-and-observability.md](docs/09-evaluation-and-observability.md) | Golden tasks, metrics, ablations, tracing |
| 10 | [docs/10-roadmap-risks-timeline.md](docs/10-roadmap-risks-timeline.md) | Phased build plan, milestones, risks, fallback scopes A/B/C |
| 11 | [docs/11-golden-tasks.md](docs/11-golden-tasks.md) | The evaluation task suite (v1) |
| 12 | [docs/12-landscape-positioning.md](docs/12-landscape-positioning.md) | 2026 landscape (Freebuff, Claude Code, OpenCode, Codex, Command Code, China/US/EU models) & where GIF stands |
| 13 | [docs/13-terminal-agents-survey.md](docs/13-terminal-agents-survey.md) | Terminal agents checked on this machine + GitHub (OpenCode, Crush, Codex, Gemini/Qwen CLI, Aider, Goose…) |
| 14 | [docs/14-providers-voice-vision.md](docs/14-providers-voice-vision.md) | Multi-provider registry (OpenRouter/Gemini/Grok/Mistral/China/Sarvam…), TTS/STT voice, image attach, Bubble Tea TUI |
| 15 | [docs/15-opentui-slash-ollama.md](docs/15-opentui-slash-ollama.md) | OpenTUI patterns mapped to GIF's TUI, slash commands (REPL/TUI/palette), Ollama support |
| 16 | [docs/16-rag-sleep-a2a-plan.md](docs/16-rag-sleep-a2a-plan.md) | RAG-lite `code_context`, sleep lessons, plan-and-execute (`-plan`), A2A-lite (`serve-a2a`/`delegate`) |
| 17 | [docs/17-providers-how-to-connect.md](docs/17-providers-how-to-connect.md) | Step-by-step provider connection (env keys per provider, Ollama, custom endpoints, troubleshooting) + `gif doctor` |
| 18 | [docs/18-opencode-ui-inspirations.md](docs/18-opencode-ui-inspirations.md) | OpenCode GitHub TUI anatomy (packages/tui) → GIF equivalents: tabs, sidebar TODO/FILES, prompt autocomplete/history, dialogs→pickers, theme |
| 19 | [docs/19-liquid-model-tests.md](docs/19-liquid-model-tests.md) | Live head-to-head: GIF vs OpenCode with Liquid LFM3-1.7B on demo-fixadd; `edit_file` adoption |
| 20 | [docs/20-roadmap-improvements.md](docs/20-roadmap-improvements.md) | 0.7.0 hardening batch + prioritized roadmap (approvals UI, streaming, git checkpoints, full eval suite…) |
| 21 | [docs/21-install-and-run.md](docs/21-install-and-run.md) | Install & run: release binary / `go install` / from source, first-run checklist, config env, updates |
| 22 | [docs/22-motionlaunch.md](docs/22-motionlaunch.md) | MotionLaunch launch-video platform (modeled on motionvideo.xyz): gallery, templates, studio, skill/MCP — in `launchvideo/` |
| 23 | [docs/23-local-data-and-privacy.md](docs/23-local-data-and-privacy.md) | Where data lives (all local), what leaves the device, sessions/resume, `gif.yaml` profiles |
| 24 | [docs/24-multi-provider.md](docs/24-multi-provider.md) | Multi-provider at OpenCode grade: 28-provider registry, auth store (`gif auth`), model catalog (context/caps/cost), key precedence |
| 25 | [docs/25-harness-evals-selflearning.md](docs/25-harness-evals-selflearning.md) | Eval harness v2 (real-mode, ablations, metrics, cost budgets) and the self-learning loop: track outcomes → reinforce/decay lessons → inject |
| 30 | [docs/30-self-improvement.md](docs/30-self-improvement.md) | Skills, curated memory, session search, reflection, and the gated recursive `gif improve` loop |
| 31 | [docs/31-image-paste.md](docs/31-image-paste.md) | Clipboard image paste, drops, `/paste`, normalisation |
| 32 | [docs/32-token-attention-leverage-parity.md](docs/32-token-attention-leverage-parity.md) | MiniMax-style token/attention/leverage layers (tool search, `run_code`, coordinator tasks, plugin packages) and Claude Code parity (CLAUDE.md, hooks, custom commands, headless) |
| 33 | [docs/33-ide-integration.md](docs/33-ide-integration.md) | Editor integration: `gif acp` (Agent Client Protocol subset over stdio) with streamed updates, diffs, permission requests and a reference client |
| 34 | [docs/34-local-model-benchmarks.md](docs/34-local-model-benchmarks.md) | First real-model benchmark pass on local Ollama models (LFM3, Qwen, Bonsai): pass rate, turns, tokens, τ and wall time |
| 26 | [docs/26-opencode-tui-refinement.md](docs/26-opencode-tui-refinement.md) | TUI refinement toward OpenCode: centered home prompt, prompt-footer model, user blocks, cwd footer chip, sidebar diff stats |
| 27 | [docs/27-opencode-tui-parity.md](docs/27-opencode-tui-parity.md) | OpenCode TUI parity tranche: session rail, model/provider picker dialogs, @file mentions with frecency, `?` keybinds help |
| 28 | [docs/28-staging-spotlight-queue.md](docs/28-staging-spotlight-queue.md) | Prompt coordination: staging area for multiple files, Ctrl+K Spotlight (commands/files/models/sessions), queued sends while running |

## Local model benchmarks

First real-model pass on local Ollama models (RTX 4060 Laptop 8 GB, i7-14650HX,
16 GB RAM), five checker-verified cards, one run each. Pass is the card's
checker exiting 0; τ is the cache-aware weighted token count (the cost proxy,
since local models report no USD price).

| Model | Pass | Turns | Tokens | τ | Wall |
|---|---|---|---|---|---|
| `hf.co/LiquidAI/LFM3-1.7B-GGUF:Q4_K_M` | **5/5** | 29 | 126,700 | 269,518 | 18m 18s |
| `qwen3.5-coder:latest` | **5/5** | 13 | 42,362 | 54,848 | 7m 58s |
| `bonsai-2:9b` | **5/5** | 23 | 76,594 | 92,716 | 2m 19s |
| `qwen2.5:0.5b` | **0/5** | 36 | 133,944 | 168,366 | 25m 19s |

The subset saturates for the capable models, so it measures efficiency rather
than capability (and parameter count does not predict cost: the 1.7B was the
slowest, the 9B the fastest). With five cards and one repeat the intervals are
wide - smoke-level numbers, not a ranking. Full write-up, JSON reports and
reproduce commands: [docs/34-local-model-benchmarks.md](docs/34-local-model-benchmarks.md).

## Repo layout (target — see 04-lld.md §2)

```
cmd/GIF/          CLI entrypoint (run agent, serve MCP, eval, sleep-cycle)
internal/
  agent/               loop, patterns (ReAct/plan-execute/reflect), orchestration
  llm/                 provider clients + fake LLM for offline tests
  mcp/                 MCP client + coding-tools MCP server
  a2a/                 Agent Card + delegation (lite)
  tools/               native coding tools (behind the same interface as MCP)
  context/             memory, compaction, scratchpad files
  config/              gif.yaml per-repository profiles
  rag/                 indexer, retriever, code graph
  guard/               policy engine, sandbox, approvals, secret redaction
  heal/                checkpointing, retry policy, sleep-time consolidation
  eval/                golden-task runner, metrics, ablation flags
  obs/                 structured logging, tracing, run store
  store/               SQLite persistence (runs, traces, lessons)
evals/tasks/           golden coding tasks with verifiable checks
docs/                  this documentation set
```

## Status

- [x] Ideation, proposal, SRS, HLD, LLD, roadmap (this docs set)
- [x] Walking skeleton: interfaces + fake-LLM loop that compiles (`go build ./...`)
- [x] **Phase 1 EOD release (gif 0.1.0):** working agent — ReAct loop with budgets +
  verifiable stop, policy-gated native tools, checkpoint/restore, JSONL run
  transcripts/audit, OpenAI-compatible real-LLM client + scripted FakeLLM,
  MCP stdio client+server, `eval` harness passing `demo-fixadd` (native **and** MCP)
- [x] **gif 0.2.0:** multi-provider registry (OpenAI/OpenRouter/Claude/Gemini/Grok/
  Groq/Mistral-France/DeepSeek/Qwen/GLM/Kimi/Sarvam-India/local — `gif providers`),
  Bubble Tea TUI (`-tui`, OpenCode/Crush stack: compose + live run screens),
  voice in/out (`-voice` dictation STT, `-speak`/Ctrl+T TTS; OpenAI-compat or
  Sarvam), vision attach (`-image`, TUI drop/paste/Ctrl+V, `:attach`)
- [x] **gif 0.3.0:** OpenTUI-pattern TUI (flex sidebar, sticky ScrollBox, Textarea,
  Select pickers, diff coloring, Ctrl+P palette), slash commands everywhere
  (`/help /provider /model /models /attach /speak /voice /run /exit`… in TUI,
  palette, and plain `gif run` REPL), Ollama-first-class (`gif models`, native
  `/api/tags`, `OLLAMA_HOST`, `/v1` chat — verified live)
- [x] **gif 0.4.0:** RAG-lite `code_context` tool + `gif index`, sleep-time
  consolidation (`gif sleep` → lessons injected into future runs), plan-and-execute
  (`gif run -plan`), A2A-lite (`gif serve-a2a` / `gif delegate` / `gif a2a-card`),
  checker-output feedback + loop-block escalation + verify-after-turn (all
  live-verified against local Ollama models)
- [x] **gif 0.4.1:** `gif doctor` connection/environment diagnostics (key presence,
  endpoint+model verification, embedding-model guard, stale-binary, ffmpeg, TTY,
  workspace/checker) + docs/17 provider connection guide
- [x] **gif 0.5.0:** OpenCode-style TUI refinement — Transcript/Changes/Session tabs,
  ScrollBox follow/paused, search (`/`, ctrl+f), debug console (`` ` ``), prompt
  autocomplete + history + model picker, welcome logo, toasts, Session sidebar with
  TODO (plan steps) + FILES (changed files) panels (docs/18)
- [x] **gif 0.6.0:** persistent session prompt — the Task box stays docked in the
  run screen across submits (queue-while-running, focus returns after Done,
  multi-task sessions with conversation history), replacing compose→run programs
- [x] **gif 0.6.1:** `edit_file` surgical-edit tool (native + MCP, checkpointed);
  live-verified Liquid LFM3-1.7B head-to-head vs OpenCode on demo-fixadd (docs/19)
- [x] **gif 0.11.0:** staging area (multiple files sent with next task), Ctrl+K Spotlight palette, queued sends while a run is active (docs/28)
- [x] **gif 0.10.0:** OpenCode TUI parity — session rail, model/provider picker dialogs in the session screen, `@file` mentions with frecency, `?` keybinds help (docs/27)
- [x] **gif 0.9.1:** TUI refinement toward OpenCode — centered welcome prompt with provider·model footer, full-width user message blocks, cwd footer chip, sidebar diff stats (+/−) (docs/26)
- [x] **gif 0.9.0:** harness/evals + self-learning — eval v2 (real-model mode, ablations, per-task tokens/cost/time metrics, JSON reports, `-learn`), golden suite at 7 scripted cards, lesson outcome scoring (reinforce/decay/prune), cost budgets (`-max-usd`) (docs/25)
- [x] **gif 0.8.0:** multi-provider upgrade — 28-provider registry (incl. Azure/GitHub/HF/local servers), `gif auth` key store, model catalog with context/capabilities/pricing in `gif models`, doctor key-source detection (docs/24)
- [x] **gif 0.7.0:** hardening batch — `-tui` idle-start fix, symlink-safe sandbox,
  transcript secret redaction, transient LLM retry, empty-response guard, context
  compaction (`GIF_CONTEXT_TOKENS`), recorder cleanup, no-checker warning, RAG cap;
  remaining roadmap in docs/20
- [x] **post-0.7.0 batch (unreleased):** provider registry expanded (Azure/Together/
  Fireworks/Cerebras/Perplexity/Cohere/GitHub Models/Hugging Face/vLLM/llama.cpp/
  LiteLLM + xAI host fix), SSE streaming into the TUI transcript, `gif sessions`
  + `gif run -resume`, optional `gif.yaml` repo profiles, `gif privacy` (docs/23),
  interactive TUI approvals for policy `Ask`, `/plan` in the session screen, and
  a 4-task golden eval suite (see [CHANGELOG.md](CHANGELOG.md))
- [x] **post-0.7.0 batch 2 (unreleased):** git-backed checkpoints, hybrid
  embeddings + gopls context for `code_context`, MCP streamable HTTP and A2A SSE
  streaming, external MCP plugin servers via `gif.yaml`, worktree-isolated
  delegated agents, `gif update -check` and cosign-signed releases
- [ ] Phases 2–7 (healing L2/L4 experiments, RAG, supervisor/A2A-lite, sleep cycle,
  full ablations) — see docs/10-roadmap-risks-timeline.md

## Install & run

**End users (no Go needed):** download the archive for your OS from
[Releases](https://github.com/KunjShah95/gif/releases), unzip, put `gif`
(`gif.exe` on Windows) on your PATH. **Go users:**
`go install github.com/KunjShah95/gif/cmd/gif@latest`. **From source:**
`git clone` → `go build -o gif ./cmd/gif`. Full guide: [docs/21](docs/21-install-and-run.md).

```powershell
# First run with a local model (free, offline):
ollama pull qwen3.5-coder:latest
gif doctor -provider ollama -model qwen3.5-coder:latest   # verify connection/models first
cd C:\path\to\your-repo
gif run -tui -provider ollama -model qwen3.5-coder:latest # type task -> Enter -> type next task -> Enter
# Cloud models: set the provider key env first (docs/17), e.g.
# $env:DEEPSEEK_API_KEY="..."; gif run -provider deepseek -model deepseek-chat -task "Fix the failing tests"
```

### Developer quick check

```powershell
go build ./... && go vet ./... && go test ./...
gif eval -tasks evals/tasks        # demo-fixadd PASS (add -mcp for MCP subprocess)
gif providers                      # provider registry (US/China/EU/India/local)
gif sessions                       # past runs in this workspace (resume with -resume)
gif privacy                        # where data lives + what leaves the device
gif update -check                  # compare with the latest GitHub release
```

## Verify the skeleton

```powershell
go build ./...
go vet ./...
go test ./...
```

Requires Go ≥ 1.27 (Bubble Tea deps). No API key needed for tests/evals —
they run against a deterministic fake LLM so CI is free and offline.
Real runs: `gif providers`, then `-provider NAME -model NAME` or env vars.
