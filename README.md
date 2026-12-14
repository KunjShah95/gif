# GIF — Go Intelligent Fixer

**A self-healing, MCP-native coding agent for your terminal, written in Go.**

[![CI](https://github.com/KunjShah95/gif/actions/workflows/ci.yml/badge.svg)](https://github.com/KunjShah95/gif/actions/workflows/ci.yml)
[![Go](https://img.shields.io/badge/go-1.27+-00ADD8?logo=go&logoColor=white)](go.mod)
[![Release](https://img.shields.io/github/v/release/KunjShah95/gif)](https://github.com/KunjShah95/gif/releases)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

![GIF - the coding agent that heals itself](assets/og-image.png)

## Why GIF

Most coding agents stop when the model says it is done. On a real repository
that is exactly where the trouble starts: a plausible-looking edit, a test that
still fails, a provider timeout, a context window full of tool output - and a
run that dies without saying what it left behind.

GIF is built on the opposite assumption: the model's claim is a hypothesis and
the checker is the truth. A task counts as solved only when its checker exits
0, so GIF keeps working until the work is *verifiably* done, recovers from the
failures in between, and hands back an explicit partial result when a budget
runs out instead of failing silently.

## What GIF is

A terminal coding agent in a single Go binary. You give it a task; it plans,
calls tools, runs your checker, and iterates in the same loop until the checker
passes or a budget is exhausted.

What you get:

- **Verifiable agent loop** - ReAct with turn and cost budgets, a
  checker-driven stop condition, context compaction, and a bounded ledger of
  your constraints that survives compaction.
- **Self-healing** - retries with backoff at the harness layer, structured
  tool errors the model can correct, checkpoint/restore of the workspace, loop
  detection, and graceful partial handoffs.
- **Self-improving** - sleep-time consolidation turns failures into scored
  lessons; skills, memory, and a gated recursive `gif improve` loop.
- **Token-efficient** - Tool Search defers extension schemas behind
  `tool_search`, `run_code` batches calls programmatically, and usage is
  reported in cache-aware weighted tokens (τ).
- **Attention-efficient** - `task` delegates to isolated sub-agents with fresh
  context; with `-coord`, background tasks get a FIFO queue, ledger,
  per-task budgets, retry/resume, worktree isolation and patch apply.
- **MCP-native** - both client and server; native tools share the same
  interface, and plugin packages add more.
- **28 providers + local** - OpenAI, Anthropic, Gemini, DeepSeek, Qwen, GLM,
  Kimi, Mistral, Sarvam, OpenRouter, Groq, xAI, Azure, GitHub Models, Hugging
  Face, Ollama, vLLM, llama.cpp, LM Studio and more (`gif providers`).
- **OpenCode-style TUI** - session rail, model picker, `@file` mentions with
  frecency, staging area, Ctrl+K Spotlight, queued sends, diff stats.
- **ACP editor integration** - `gif acp` serves an editor over JSON-RPC with
  streamed updates, diffs and permission requests.
- **Local-first** - every run, checkpoint, index and lesson stays under
  `.gif/` in your workspace; `gif privacy` shows exactly what leaves the device.

## When to use it

Good fit:

- **Repository work with a real check** - bug fixes, features, refactors and
  test additions where `go test`, `pytest`, `make check` or any command can
  decide success.
- **Long or uncertain tasks** - runs that need many turns, recovery from
  failures, or a clear partial handoff when they hit a ceiling.
- **Private or offline work** - local Ollama/vLLM models keep prompts and
  files on your machine.
- **Parallel exploration** - background task sessions with isolated
  worktrees and patch merging (`-coord`).
- **Editor-driven workflows** - any ACP-capable editor via `gif acp`.

Not the right tool:

- You want an autocomplete or an in-IDE chat panel; use an editor extension.
- There is no way to check the work. GIF still runs, but it can then only stop
  on the model's own claim - it warns you about this.
- You need a hosted, always-on service; GIF is a local CLI you drive.

## How it works

Each turn: the model reasons, GIF gates every tool call through policy and
approvals, executes it, feeds the observation back, and checks the workspace.
The loop ends on a verifiable stop or a ceiling. Around that core:

| Concern | Mechanism |
|---|---|
| Wrong answer, still plausible | external checker is the only success signal |
| Transient provider errors | harness-level retries; no model turn is spent |
| Repeated mistakes | tool errors returned with hints, loop detection, checkpoint restore |
| Context growth | soft compaction plus an archived transcript you can search |
| Too many tools | Tool Search defers schemas; the model discovers them on demand |
| Too much work for one context | `task` sub-agents with fresh contexts and bounded reports |
| Running out of budget | partial handoff with the reason written into the transcript |

## Quick start

**End users (no Go needed):** download the archive for your OS from
[Releases](https://github.com/KunjShah95/gif/releases), unzip, and put `gif`
(`gif.exe` on Windows) on your `PATH`.

**Go users:**

```bash
go install github.com/KunjShah95/gif/cmd/gif@latest
```

**From source:**

```bash
git clone https://github.com/KunjShah95/gif
cd gif && go build -o gif ./cmd/gif
```

Then, with a local model (free, offline):

```bash
ollama pull qwen3.5-coder:latest
gif doctor -provider ollama -model qwen3.5-coder:latest   # verify connection first
cd /path/to/your-repo
gif run -tui -provider ollama -model qwen3.5-coder:latest # type task -> Enter -> next task
```

Cloud models work the same way after setting the provider key
(`gif providers` lists the variables):

```bash
export DEEPSEEK_API_KEY="..."
gif run -provider deepseek -model deepseek-chat -task "Fix the failing tests"
```

## Benchmarks

Five checker-verified cards, one run each, on this machine (RTX 4060 Laptop
8 GB, i7-14650HX, 16 GB RAM) with Ollama. Pass means the card's checker exited
0; τ is the cache-aware weighted token count (`uncached + 0.2×cached +
4×output`), the cost proxy since local models report no USD price.

### Which local model should I pick?

Ranked by pass rate, then wall time. Parameters and quantization are what
Ollama reports for each tag (`ollama show`).

| # | Model | Params | Quant | Pass | Turns | τ | Wall |
|---|---|---|---|---|---|---|---|
| 1 | `bonsai-2:9b` | 9.0B | Q2_0 | **5/5** | 23 | 92,716 | 2m 19s |
| 2 | `ornith-1.5:9b` | 9.0B | Q4_K_M | **5/5** | 30 | 109,920 | 4m 21s |
| 3 | `qwen3.5-coder:latest` | 9.7B | Q4_K_M | **5/5** | 13 | 54,848 | 7m 58s |
| 4 | `hf.co/LiquidAI/LFM3-1.7B-GGUF:Q4_K_M` | 1.73B | Q4_K_M | **5/5** | 29 | 269,518 | 18m 18s |
| 5 | `inkling-2-mini:q2` | 26.1B | Q2_K | **0/5** | 37 | 133,443 | 9m 47s |
| 6 | `qwen2.5:0.5b` | 494M | Q4_K_M | **0/5** | 36 | 168,366 | 25m 19s |

- **1st, fastest and the default pick on 8 GB:** `bonsai-2:9b` - all five cards in 2m 19s.
- **2nd, best quality/size balance:** `ornith-1.5:9b` - same 5/5 at a higher-precision Q4 quant.
- **3rd, most token-efficient:** `qwen3.5-coder` - 13 turns and τ 55k, less than half of any other passer; use it when context cost matters.
- **4th, smallest that still passes:** LFM3-1.7B - 1.73B parameters (~1.1 GB), but the slowest passer.
- **5th, not recommended yet:** `inkling-2-mini:q2` - the largest model (26.1B) squeezed to Q2_K, and it failed every card. Its transcripts show it exploring (`list_dir`/`read_file` loops) until the turn budget ran out without ever making the edit.
- **6th, not usable as an agent:** `qwen2.5:0.5b` - 494M parameters; it often replies with no tool call at all, and two cards hit the 600 s cap. Fine for smoke tests only.

Places are within this five-card subset, and with one repeat the intervals are
wide (Wilson 95%: ~57-100% for 5/5, 0-43% for 0/5) - read them as guidance,
not a definitive ranking. One earlier `ornith` run scored 0/5 because the
Ollama server was down (0 tokens, 0.1 s per card); it was rerun and excluded.
Reproduce with:

```bash
gif eval -real -provider ollama -model qwen3.5-coder:latest \
  -only demo-add-file,demo-fixsub,t01-pagination,t02-nilconfig,t07-lru
```

## Screenshots

![Compose welcome](assets/gif-compose.png) ![Run transcript](assets/gif-run.png) ![Session panel](assets/gif-session.png) ![gif doctor](assets/gif-doctor.png)

A GIF demo lives at [assets/gif-demo.gif](assets/gif-demo.gif)
([MP4](assets/gif-demo.mp4)).

## Documentation

The documentation set is published at **[gif.kunjshah.in/docs](https://gif.kunjshah.in/docs)**.
The design and planning docs are kept locally under `docs/` (git-ignored) and are
not part of the repository.

## Architecture

```
cmd/gif/               CLI entrypoint (run agent, serve MCP, eval, sleep, acp)
internal/
  agent/               ReAct loop, plan/execute/reflect patterns, budgets
  llm/                 provider clients + fake LLM for offline tests
  mcp/                 MCP client + coding-tools MCP server
  a2a/                 Agent Card + delegation (lite)
  tools/               native coding tools (same interface as MCP)
  config/              gif.yaml per-repository profiles, auth store
  rag/                 indexer, retriever, embeddings
  guard/               policy engine, sandbox, approvals, secret redaction
  heal/                checkpointing, retry policy, sleep consolidation
  learn/               lessons, scoring, memory
  store/               append-only run store (transcripts, audit, usage)
  coord/               background task manager (queue, budgets, resume)
  tui/                 Bubble Tea screens (compose, run, session)
evals/tasks/           golden coding tasks with verifiable checks
site/                  the project website (Next.js)
```

## OpenCode-style architecture

GIF follows the OpenCode shape — a client drives a server-side agent loop one
transport at a time — with GIF's checker-verified stop on top:

| OpenCode concept | GIF implementation |
|---|---|
| Agent loop + tool calling | `internal/agent` ReAct loop: budgets, parallel read-only calls, loop/stall detection, checker-driven stop, partial handoffs |
| Codebase exploration + file ops | `internal/tools` registry (`list_dir`, `read_file`, `write_file`, `edit_file`, `search`, `find`, `code_context`, git) shared verbatim over MCP |
| Command execution + streaming | `run_command`/`run_tests` via `tools.RunShellStream` (live line chunks, secret-redacted, stored as `shell_output` events); LLM tokens stream via SSE (`OnDelta`) |
| Client–server | `gif serve-api` (token auth, OpenAPI, SSE event stream, `mode` per run) with the thin `gif attach` client (`-list` runs, `-run ID` follows a run, Ctrl+C cancels server-side), `gif rpc` / `gif run -mode rpc` (JSONL), `gif acp` (editor JSON-RPC), `serve-mcp`/`serve-a2a`; TUI/REPL are in-process clients of the same loop |
| Agent modes + permissions | Modes `build|plan|readonly` (`internal/project/modes.go`): `-agent-mode`, `/mode`, API `"mode"`, ACP `session/set_mode`, and subagent definitions (`mode:` in `.gif/agents/*.md`) — plan denies edits, readonly admits read tools only. Every call still passes `internal/guard` policy + persisted allow/ask/deny rules (`/permissions`) |
| File-change tracking + recovery | Checkpoint snapshot before every mutating tool, `gif restore`, `/undo` + `/redo`, worktree isolation (`-coord`, serve-api isolation) with patch artifacts |
| Context + sessions | Append-only JSONL transcripts under `.gif/runs/<id>/` (`gif sessions`, `-resume`/`-continue`, fork/export), context compaction + pruning with `history_search` recovery |
| LLM providers | `internal/llm`: 28 providers (OpenAI-compatible + Anthropic + Ollama), models.dev catalog, per-role model routing, `gif doctor`/`gif providers`/`gif models` |

## Development

Requires Go ≥ 1.27.

```bash
go build ./... && go vet ./... && go test ./...
gif eval -tasks evals/tasks        # scripted suite; add -mcp for MCP subprocess
```

No API key is needed for tests or the scripted evals - they run against a
deterministic fake LLM, so CI is free and offline. For real runs use
`-provider NAME -model NAME` or the provider env variables.

## Privacy

No account, no analytics SDK, no crash upload and no cloud sync. Telemetry is off unless you opt in (`GIF_OTEL_EXPORTER=file|http`, docs/23).
Runs, checkpoints, indexes and lessons stay in `.gif/` in your workspace; only
the provider you choose receives your prompts. `gif privacy` prints the details.

## License

[MIT](LICENSE) © 2026 Kunj Shah

---
Built by [Kunj Shah](https://kunjshah.in), AI engineer in Ahmedabad.
[See the shipped-project portfolio and 164+ merged PRs (74 public)](https://kunjshah.in/proof-of-work).
Available for [fixed-scope AI agent projects](https://kunjshah.in/hire-ai-agent-developer).
