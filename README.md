# GIF — Go Intelligent Fixer

**A self-healing, MCP-native coding agent for your terminal, written in Go.**

[![CI](https://github.com/KunjShah95/gif/actions/workflows/ci.yml/badge.svg)](https://github.com/KunjShah95/gif/actions/workflows/ci.yml)
[![Go](https://img.shields.io/badge/go-1.27+-00ADD8?logo=go&logoColor=white)](go.mod)
[![Release](https://img.shields.io/github/v/release/KunjShah95/gif)](https://github.com/KunjShah95/gif/releases)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

![GIF - the coding agent that heals itself](docs/assets/og-image.png)

GIF is a terminal coding agent: give it a task, it plans, calls tools, runs your
checker and keeps going until the work is *verifiably* done. A task counts as
solved only when its checker exits 0 - the model's own claim is never the
metric.

What makes it different is what happens when things go wrong. Failed checks and
tool errors feed back into the loop, the workspace can be checkpointed and
restored, transient provider errors are retried without spending a model turn,
and a run that hits a ceiling ends with a partial handoff instead of dying
silently. Lessons from failures are consolidated between runs and injected into
future ones.

It runs against 28 cloud providers or a local Ollama model, ships an
OpenCode-style TUI, speaks MCP both ways, and keeps everything on your machine:
no account, no telemetry, no cloud sync.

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

## Features

- **Verifiable agent loop** - ReAct with budgets, a checker-driven stop
  condition, compaction, and a bounded ledger of user constraints across turns.
- **Self-healing** - retries with backoff at the harness layer, structured tool
  errors the model can correct, checkpoint/restore of the workspace, loop
  detection, and graceful partial handoffs.
- **Self-improving** - sleep-time consolidation turns failures into scored
  lessons; skills, memory and a gated recursive `gif improve` loop.
- **Token-efficient** - Tool Search defers extension schemas behind
  `tool_search`, `run_code` batches tool calls programmatically, and usage is
  reported in cache-aware weighted tokens (τ).
- **Attention-efficient** - `task` delegates to isolated sub-agents with fresh
  context; with `-coord`, background tasks get a FIFO queue, ledger, budgets,
  retry/resume, worktree isolation and patch apply.
- **MCP-native** - both client and server; native tools sit behind the same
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

## Screenshots

![Compose welcome](docs/assets/gif-compose.png) ![Run transcript](docs/assets/gif-run.png) ![Session panel](docs/assets/gif-session.png) ![gif doctor](docs/assets/gif-doctor.png)

A GIF demo lives at [docs/assets/gif-demo.gif](docs/assets/gif-demo.gif)
([MP4](docs/assets/gif-demo.mp4)).

## Benchmarks

First real-model pass on local Ollama models (RTX 4060 Laptop 8 GB, i7-14650HX,
16 GB RAM): five checker-verified cards, one run each. Pass means the card's
checker exited 0; τ is the cache-aware weighted token count (the cost proxy,
since local models report no USD price).

| Model | Pass | Turns | Tokens | τ | Wall |
|---|---|---|---|---|---|
| `hf.co/LiquidAI/LFM3-1.7B-GGUF:Q4_K_M` | **5/5** | 29 | 126,700 | 269,518 | 18m 18s |
| `qwen3.5-coder:latest` | **5/5** | 13 | 42,362 | 54,848 | 7m 58s |
| `bonsai-2:9b` | **5/5** | 23 | 76,594 | 92,716 | 2m 19s |
| `ornith-1.5:9b` | **5/5** | 30 | 98,349 | 109,920 | 4m 21s |
| `inkling-2-mini:q2` | **0/5** | 37 | 125,412 | 133,443 | 9m 47s |
| `qwen2.5:0.5b` | **0/5** | 36 | 133,944 | 168,366 | 25m 19s |

The subset saturates for the capable models, so it measures efficiency rather
than capability - and parameter count predicts neither: the 1.7B was slower
than every 9B, while the 9B q2 model failed all five cards. With five cards and
one repeat the intervals are wide - smoke-level numbers, not a ranking.
Reproduce with:

```bash
gif eval -real -provider ollama -model qwen3.5-coder:latest \
  -only demo-add-file,demo-fixsub,t01-pagination,t02-nilconfig,t07-lru
```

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

No account, no telemetry, no analytics SDK, no crash upload and no cloud sync.
Runs, checkpoints, indexes and lessons stay in `.gif/` in your workspace; only
the provider you choose receives your prompts. `gif privacy` prints the details.

## License

[MIT](LICENSE) © 2026 Kunj Shah
