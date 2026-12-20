# GIF â€” Go Intelligent Fixer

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

A terminal coding agent in a single Go binary (no Node, no Python, no runtime
dependencies). You give it a task; it plans, calls tools, runs your checker,
and iterates in the same loop until the checker passes or a budget is
exhausted.

What you get:

- **Verifiable agent loop** - ReAct with turn and cost budgets, a
  checker-driven stop condition, context compaction, and a bounded ledger of
  your constraints that survives compaction.
- **Self-healing** - harness-level retries with backoff, structured tool
  errors the model can correct, checkpoint/restore of the workspace, loop
  detection, an in-loop critic that revises the approach after repeated
  checker failures, a stall detector, plan re-planning, and graceful partial
  handoffs.
- **Self-improving** - sleep-time consolidation turns failures into scored
  lessons; skills, memory, and a gated recursive `gif improve` loop that only
  keeps changes the eval suite proves better.
- **Token-efficient** - Tool Search defers extension schemas behind
  `tool_search`, `run_code` batches several tool calls into one sandboxed
  program, and usage is reported in cache-aware weighted tokens (tau).
- **Attention-efficient** - `task` delegates to isolated sub-agents with fresh
  context; with `-coord`, background tasks get a FIFO queue, ledger,
  per-task budgets, retry/resume, worktree isolation and patch apply.
- **MCP-native** - both client (stdio + HTTP, with resources/prompts) and
  server; native tools share the same interface, and plugin packages add more.
- **28 providers + local** - OpenAI, Anthropic (native Messages client),
  Gemini, DeepSeek, Qwen, GLM, Kimi, Mistral, Sarvam, OpenRouter, Groq, xAI,
  Azure, GitHub Models, Hugging Face, Ollama, vLLM, llama.cpp, LM Studio and
  more (`gif providers`), plus custom OpenAI-compatible endpoints.
- **Per-role model routing + thinking levels** - a cheap model can plan,
  summarize and reflect while a strong model codes; reasoning effort is
  configurable per run (`-thinking`) and mapped per provider.
- **Embeddable JS extensions** - `.js` files register custom tools and
  lifecycle hooks through a `gif.*` host API, trust-gated like hooks.
- **OpenCode/pi-style TUI** - session rail, model picker (Ctrl+L), thinking
  cycling (Shift+Tab), `@file` mentions with frecency, staging area, Ctrl+K
  Spotlight, queued sends, foldable tool blocks, diff stats.
- **ACP editor integration** - `gif acp` serves an editor over JSON-RPC with
  streamed updates, structured diffs, permission requests, editor
  filesystems/terminals, plan/build modes and session/load.
- **RPC mode** - `gif rpc` / `gif run -mode rpc`: JSONL commands
  (prompt/abort/new_session/get_state) with streamed events, for embedding
  GIF in your own harness.
- **Local-first** - every run, checkpoint, index and lesson stays under
  `.gif/` in your workspace; `gif privacy` shows exactly what leaves the
  device. Telemetry is opt-in OpenTelemetry, off by default.

## GIF or Pi?

Both are excellent terminal agents. Pi (earendil-works/pi-mono) is a minimal,
TypeScript-based harness you customize with extensions and packages; GIF is a
finished Go binary with the harness features built in. In a June-2026-style
head-to-head on this machine (same local model, same 6 golden tasks, same
checkers), both passed 6/6; GIF averaged 17.9s/card vs Pi's 26.6s, largely
because GIF's loop receives checker output mid-run. Full data:
`docs/reports/pi-vs-gif/`.

Simplified: choose **GIF** for a self-verifying agent out of the box
(sandbox, evals, subagents, one binary); choose **Pi** if you want to hack on
the harness itself in TypeScript and live in the npm extension ecosystem.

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
  worktrees and patch merging (`-coord`, `fan_out`).
- **Editor-driven workflows** - any ACP-capable editor via `gif acp`.
- **Embedding** - drive GIF from your own app via RPC mode or the HTTP API.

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
| Wrong answer, still plausible | external checker is the only success signal; structured EXPECTED/SAW/DEAD-ENDS feedback |
| Repeated checker/tool failures | bounded in-loop critic reflection (at most 3 per run) proposes a revised approach |
| Stalled exploration | stall detector: 4 turns with no new tool-result information forces a strategy change |
| Same checker result twice | exits PARTIAL with an escalation note instead of burning the turn budget (judge freeze) |
| Transient provider errors | harness-level retries; no model turn is spent |
| Repeated mistakes | tool errors returned with hints, identical-call loop blocking, checkpoint/restore |
| Context growth | soft compaction plus an archived transcript you can search (`history_search`) |
| Too many tools | Tool Search defers schemas; the model discovers them on demand |
| Too much work for one context | `task` sub-agents with fresh contexts; `fan_out` merges partial results in input order |
| Running out of budget | partial handoff with the reason written into the transcript |

Every run also writes a `contract.json` (goal, done-criteria, checker mode,
constraints, budgets, hashed judge inputs) and a `PROGRESS.md` summary at
finish. Editing judge inputs mid-run downgrades a checker-green "done" to
partial - the goalposts cannot move silently.

## Benchmarks

GIF is measured against golden coding tasks with a real checker. A task passes only when its checker exits 0. Full reports live in docs/reports/.

### Local-model head-to-head (6 golden cards, ollama/ornith-1.5:9b, 2026-12-20)

Same card set as the pi-vs-gif report (demo-fixadd, demo-fixsub, demo-add-file, demo-edit-greet, 	01-pagination, 	02-nilconfig). GIF ran with in-loop checker feedback (gif eval -real); OpenCode ran as an external agent with the checker executed after exit.

| Agent | Pass | Avg time / card | Notes |
|---|---:|---:|---|
| GIF | 6/6 | 25.0s | checker feedback in-loop; 6/6 recovered; tau 99554 |
| OpenCode (v2.6.4) | 6/6 | 58.1s | opencode run --model ollama/ornith-1.5:9b --auto; external checker |

### GIF expanded local run (12 cards, ollama/qwen3.5-coder:latest)

| Metric | Value |
|---|---:|
| Pass rate | 10/12 (83.3%) |
| Wall time | 858.4s (avg 71.5s/card) |
| Tokens / tau | 316714 / 348607 |
| Recovered passes | 10 |

Failures: 	07-lru (partial, budget/timeout ceiling, 600s) and 	05-race (environment-invalid on this machine: go test -race requires CGO; CGO_ENABLED=0). Directional only (n=1 per card); use -repeat for stability.

See the consolidated report: docs/reports/opencode-vs-claudecode-local/REPORT.md.
## Install

**End users (no Go needed):** download the archive for your OS from
[Releases](https://github.com/KunjShah95/gif/releases), unzip, and put `gif`
(`gif.exe` on Windows) on your `PATH`. Signed checksums are published with
every release, and Homebrew/Scoop/Winget manifests are rendered from them.
Already installed? `gif update` verifies the checksum and swaps the binary.

**Go users:**

```bash
go install github.com/KunjShah95/gif/cmd/gif@latest
```

**From source:**

```bash
git clone https://github.com/KunjShah95/gif
cd gif && go build -o gif ./cmd/gif
```

Requires Go 1.27+ to build.

## Quick start

With a local model (free, offline):

```bash
ollama pull qwen3.5-coder:latest
gif doctor -provider ollama -model qwen3.5-coder:latest   # verify connection first
cd /path/to/your-repo
gif run -provider ollama -model qwen3.5-coder:latest -task "Fix the failing tests"
gif run -tui -provider ollama -model qwen3.5-coder:latest # interactive session UI
```

Cloud models work the same way after setting the provider key:

```bash
gif auth login -provider deepseek        # stores the key in the auth store (0600)
# or: export DEEPSEEK_API_KEY="..."
gif run -provider deepseek -model deepseek-chat -task "Fix the failing tests"
gif doctor                                # shows exactly which key source was found (never the key)
```

Key resolution order: provider env vars (e.g. `OPENAI_API_KEY`) ->
`GIF_LLM_API_KEY` (only where it applies) -> the `gif auth login` store.
Endpoints can be overridden with `GIF_LLM_BASE_URL` or per-provider endpoint
env vars (e.g. Azure); custom OpenAI-compatible providers can be declared in
`gif.yaml` (trusted workspaces only). `gif providers` lists every provider,
its key env vars and where its key currently comes from.

## Ways to run GIF

| Mode | Command | Notes |
|---|---|---|
| Interactive TUI | `gif run -tui` | session rail, folds, spotlight, queued sends, live sessions + worktrees |
| REPL | `gif run` (no task) | line-based loop with slash commands |
| Headless | `gif run -p -task "..."` | `-output-format json\|stream-json` for scripts |
| Plan mode | `gif run -plan -task "..."` | planner splits the task; steps execute with bounded re-planning |
| RPC | `gif rpc` / `gif run -mode rpc` | JSONL commands (prompt/abort/new_session/get_state/shutdown) on stdin, responses + streamed events on stdout |
| Editor (ACP) | `gif acp` | Agent Client Protocol over stdio for Zed and other ACP editors |
| HTTP API | `gif serve-api` | token-protected REST + SSE with OpenAPI 3.1 at `/openapi.json` |
| MCP server | `gif serve-mcp [-http :port]` | exposes the native tools (and resources/prompts) to any MCP client |
| A2A | `gif serve-a2a` / `gif delegate` | Agent Card discovery + delegated tasks with patch artifacts |

In the REPL and the TUI prompt, prefix a line with `!` to run a shell command
in the workspace: `!git status` shows its output and feeds it to the model as
context; `!!cmd` runs it locally only.

## Tools

Native tools (the same catalogue backs MCP and ACP):

| Tool | Purpose |
|---|---|
| `read_file` | read a workspace file (output capped; advisory gopls diagnostics appended for Go files when gopls is on PATH) |
| `write_file` / `edit_file` | create/overwrite; surgical exact edits with CRLF- and indent-insensitive fallbacks; ambiguity still errors. Both checkpoint first and run your formatter afterwards when one is configured |
| `list_dir` (`ls`) | list a directory |
| `find` | glob filename search (`**/*.go`, `*test*.py`; secret/vendored files skipped) |
| `search` (`grep`) | text search by literal string or regular expression, `path:line` hits |
| `code_context` | ranked, cited context pack from the code index (symbols, imports, reference-graph neighbours) |
| `run_command` / `run_tests` | shell commands and test runs (policy-gated, timed out; full output spills to a temp file past the cap) |
| `git_status` / `git_diff` | repository state |
| `task` / `fan_out` | delegate to isolated sub-agents (with `-coord`: background queue, budgets, worktree isolation, patch apply, steering) |
| `run_code` | batch several tool calls in one sandboxed JS program (policy-checked per inner call) |
| `tool_search` / `mcp_invoke` | discover deferred extension/MCP schemas on demand |
| `web_search` / `web_fetch` | opt-in web access (`GIF_WEBSEARCH=` / `websearch:` in gif.yaml); refused under `-sandbox` |
| memory / skills tools | learned skills, persistent memory, session search (learning loop) |
| extension tools | anything a JS extension registers (below) |

`code_context` is incremental: builds reuse `.gif/index.json` entries whose
content hash still matches and re-embed only changed files. Query packs expand
one hop from the top hits through importers and referenced symbols, cited
with `path:line`, ranked strictly below exact symbol hits.

## Sessions

Every run is stored as plain JSONL under `.gif/runs/<id>/` (transcript,
audit, checkpoints, optional `delegated.patch`).

```bash
gif sessions                      # list runs (forks indented under their parents)
gif sessions -json                # machine-readable
gif run -resume <id>              # continue a run with its transcript as history
gif run -continue                 # resume the newest run automatically
gif sessions fork <id> -at 12     # branch at transcript seq 12 (original untouched)
gif sessions clone <id>           # whole-run copy with a new id
gif sessions export <id>          # standalone HTML (default) | -format md|json
gif sessions share <id> --yes     # private GitHub gist of the HTML export via gh
gif sessions prune -keep 20       # dry-run retention preview; add -apply to delete
gif replay <id>                   # offline re-execution of the recorded responses; non-zero exit on divergence
gif restore -run <id> -seq 3      # roll the workspace back to a checkpoint
```

Retention can also be automatic: `GIF_RUN_RETENTION_KEEP=20` caps history at
run start. Forks are visible as indented children in `gif sessions` and in
the TUI sessions picker.

## Models, routing and thinking

Per-role models let a cheap model do the cheap jobs:

```yaml
# gif.yaml (model names only - safe keys, apply without trust)
model: qwen3.5-coder:latest
planner_model: qwen3.5-coder:latest
summarise_model: qwen2.5:0.5b
reflect_model: qwen2.5:0.5b
worker_model: qwen2.5:0.5b
thinking: medium
```

Precedence per role: named-subagent `model:` > `-worker-model` (worker role) >
flag > env (`GIF_PLANNER_MODEL`, `GIF_SUMMARISE_MODEL`/`GIF_REFLECT_MODEL`,
`GIF_WORKER_MODEL`) > gif.yaml > main model. `gif doctor` prints the resolved
roles. Unset roles behave exactly like a single-model run.

Thinking levels (`-thinking`, `GIF_THINKING=`, gif.yaml `thinking:`, the
`/thinking` slash command, or Shift+Tab in the TUI prompt):
`off | minimal | low | medium | high | xhigh | max`. They map per provider:
OpenAI-compatible `reasoning_effort` (clamped to low/medium/high), Anthropic
thinking budgets (with `max_tokens` raised above the budget), Ollama
`think` for high+. Critic and planner calls deliberately stay at the provider
default.

## Safety: sandbox, permissions, trust

- **Sandbox** (`-sandbox`): shell tools, the checker, git tools, skill
  scripts, hooks and stdio MCP servers run with the network off and the
  filesystem read-only outside the workspace. Backends: Linux namespaces
  (`unshare`), macOS `sandbox-exec` (the only one that can honour
  `-sandbox-allow-net` host lists), and Docker/Podman containers everywhere
  else â€” including Windows, where there is no native backend (documented in
  the sandbox package). HTTP MCP and web tools are refused under `-sandbox`
  rather than silently bypassing it. A self-test proves isolation before
  anything runs; unavailable means refused, never silently unsandboxed.
- **Permissions**: persisted allow/ask/deny rules in `settings.json`
  (argument-aware: path prefixes, shell-word command prefixes, compound
  segment rules like `run_command(&& make test*)`), session-scoped
  allow-once answers, a full rule editor panel (add with prefilled
  suggestions, scoped removal, allow/ask/deny switching), and
  `/permissions explain` dry runs. Secret-looking files are hard-denied and
  can never be allowed by rule.
- **Trust**: workspace `gif.yaml` settings that execute code, redirect
  traffic, inject prompts or weaken approvals (`checker`, `base_url`,
  `mcp_servers`, `system_append`, `approve`, custom providers) only apply
  with `-trust-config`. Model names, thinking levels and formatters are
  safe keys and always apply. `gif doctor` reports applied vs ignored fields.
- **Hooks**: `PreToolUse`/`PostToolUse`/`Stop` shell hooks from
  `~/.gif/hooks.json` (always) and the workspace (trusted only); under
  `-sandbox` they run inside it or fail closed.

## Extensions

Drop a `.js` file in `~/.gif/extensions/` (always loaded), in
`<workspace>/.gif/extensions/` (trusted workspaces only), or pass
`-extension <path>` (repeatable) to `gif run`, `gif rpc` or `gif acp`:

```js
gif.registerTool({
  name: "double_file",
  description: "write a doubled number via the host write tool",
  parameters: { type: "object", properties: { path: { type: "string" }, n: { type: "number" } }, required: ["path", "n"] },
  execute: (args) => {
    gif.tools.write_file({ path: args.path, content: "value=" + (args.n * 2) + "\n" });
    return "wrote";
  },
});
```

The `gif` host API offers `registerTool`, `log`, `extension({name})`, the
`gif.tools.*` bridge (sync or async; every bridge call re-enters the full
policy/checkpoint gate), and lifecycle hooks: `gif.onToolCall(fn)` /
`gif.on("tool.call", fn)` can block any call with a reason before it runs,
and `gif.onSessionStart(fn)` fires once per run. The goja VM has no
require/import and no fs/net/process access. Full guide: docs/35.

Format-on-save is a one-liner in gif.yaml: `formatter: gofmt -w {file}`
(runs after write/edit through the same sandboxed shell; failures are notes
on the tool result, never edit errors).

## MCP and ACP

- **MCP client**: stdio and HTTP servers from `gif.yaml` (`mcp_servers:`)
  merge into the tool catalogue; `tool_search` defers their schemas.
  The stdio handshake is spec-complete (negotiated protocol version,
  `notifications/initialized`).
- **MCP server** (`gif serve-mcp`): exposes the native tools plus
  workspace-confined `resources/list|read` (repo files; secret/outside
  paths refused) and static `prompts/list|get`. Both transports share the
  implementation.
- **ACP** (`gif acp`): editor sessions with streamed updates, structured
  diffs, permission prompts, editor filesystem callbacks (unsaved buffers
  are visible to `read_file`, `edit_file`, `search` and `code_context`),
  editor terminals with live output streaming (`_gif/terminal_output`
  extension notifications), image and embedded-context prompt blocks,
  audio via the configured STT provider (explicit error when unavailable),
  `session/set_mode` plan/build, and `session/load` with faithful replay
  (ids validated, files `0600`, tool exchanges preserved). The checker
  deliberately runs locally, never in the editor terminal. Verified
  end-to-end against the official ACP SDK 1.1.0; a literal Zed GUI pass
  is still outstanding (docs/33).

## Configuration

`gif.yaml` in the workspace root (precedence: flag > env > gif.yaml >
default; keys never hold secrets):

| Key | Meaning |
|---|---|
| `provider`, `model`, `base_url` | default provider/model/endpoint (base_url needs trust) |
| `planner_model`, `summarise_model`, `reflect_model`, `worker_model` | per-role model overrides |
| `thinking` | reasoning effort: off\|minimal\|low\|medium\|high\|xhigh\|max |
| `formatter` | format-on-save command template (`{file}` placeholder) |
| `checker`, `max_turns`, `context_tokens` | verification command, budgets |
| `approve` | auto-approve destructive-pattern commands (needs trust) |
| `websearch` | opt-in web backend: duckduckgo\|searxng\|brave\|tavily\|exa |
| `auto_learn` | run local sleep consolidation + card mining after each run |
| `system_append` | extra system prompt text (needs trust) |
| `mcp_servers`, `providers` | plugin MCP servers / custom OpenAI-compatible providers (block lists, trust-gated) |

Environment highlights: `GIF_PROVIDER`, `GIF_LLM_MODEL`, `GIF_LLM_BASE_URL`,
`GIF_LLM_API_KEY`, `GIF_THINKING`, `GIF_FORMATTER`, `GIF_EMBED_MODEL`
(RAG/embeddings), `GIF_RUN_RETENTION_KEEP`, `GIF_TRUST_WORKSPACE_CONFIG`,
`GIF_OTEL_*` (telemetry), `GIF_API_TOKEN` (serve-api), provider key vars
(`OPENAI_API_KEY`, `ANTHROPIC_API_KEY`, ... â€” `gif providers` lists them).
Run `gif privacy` for the complete local-data picture.

## TUI highlights

- Session prompt stays docked; typing while a run is active queues the next
  task; `!cmd` runs a shell command (`!!cmd` keeps output local).
- Shift+Tab cycles thinking levels; Ctrl+L opens the model picker;
  Ctrl+K/Ctrl+P opens Spotlight (sessions, files, commands).
- Tool output blocks fold: `{`/`}` select, `z`/`enter`/`space` toggle,
  `e`/`w` expand/collapse all. Live sessions run in parallel tabs or in
  isolated git worktrees.
- `/thinking`, `/plan`, `/fork`, `/undo`, `/redo`, `/stash`, `/permissions`,
  `/sessions`, `/models`, `/provider`, `/connect`, `/mcp` and the rest of the
  slash registry work the same in the TUI and the REPL.

## Eval and benchmarks

GIF ships a 60-card golden-task suite with portable checkers (plus a
held-out split that never feeds learning):

```bash
gif eval -tasks evals/tasks                          # scripted suite (offline, free)
gif eval -real -provider ollama -model qwen3.5-coder:latest -tasks evals/tasks
gif eval -real -matrix -models 'ollama:qwen2.5:0.5b;ollama:qwen3.5-coder:latest' \
  -matrix-configs 'baseline;tool_search;ptc;compaction;coord' -budget-usd 5
gif evaltable reports/*.json                         # render merged tables
```

Every result carries a failure class (`capability|harness|policy|budget`),
loop/policy/wrong-file incident counts and a stable `config_hash`; the
matrix gate checks per-model non-inferiority of each mechanism. Reports from
real runs live under `docs/reports/`.

Recent real-model findings (local Ollama, docs/25): qwen3.5-coder passes
4/4 on the ablation subset in every configuration (tool_search off costs
~155k vs ~43k tokens), while qwen2.5:0.5b floors at 0/4 â€” pick coder-class
9B models for agent work, not sub-1B chat models.

**Pi vs GIF head-to-head** (same model, same 6 cards, same checkers,
sequential): GIF 6/6 at 17.9s/card mean; Pi 6/6 at 26.6s/card. GIF's edge is
the in-loop checker feedback; token accounting differs between harnesses (Pi
reports cache reads separately). Data: `docs/reports/pi-vs-gif/`.

### Which local model should I pick?

Ranked by pass rate, then wall time, on a five-card subset (RTX 4060 Laptop
8 GB, Ollama; pass = checker exit 0; tau is the cache-aware weighted token
count). Intervals are wide (Wilson 95%: ~57-100% for 5/5) - guidance, not a
definitive ranking.

| # | Model | Params | Quant | Pass | Turns | tau | Wall |
|---|---|---|---|---|---|---|---|
| 1 | `bonsai-2:9b` | 9.0B | Q2_0 | **5/5** | 23 | 92,716 | 2m 19s |
| 2 | `ornith-1.5:9b` | 9.0B | Q4_K_M | **5/5** | 30 | 109,920 | 4m 21s |
| 3 | `qwen3.5-coder:latest` | 9.7B | Q4_K_M | **5/5** | 13 | 54,848 | 7m 58s |
| 4 | `hf.co/LiquidAI/LFM3-1.7B-GGUF:Q4_K_M` | 1.73B | Q4_K_M | **5/5** | 29 | 269,518 | 18m 18s |
| 5 | `inkling-2-mini:q2` | 26.1B | Q2_K | **0/5** | 37 | 133,443 | 9m 47s |
| 6 | `qwen2.5:0.5b` | 494M | Q4_K_M | **0/5** | 36 | 168,366 | 25m 19s |

- **1st, fastest default on 8 GB:** `bonsai-2:9b` - all five cards in 2m 19s.
- **2nd, best quality/size balance:** `ornith-1.5:9b` - same 5/5 at Q4 precision.
- **3rd, most token-efficient:** `qwen3.5-coder` - 13 turns and tau 55k, less than half of any other passer.
- **6th, not usable as an agent:** `qwen2.5:0.5b` - often replies with no tool call at all. Smoke tests only.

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
not part of the repository; the tracked publishing copies live in
`site/content/docs/`.

## Architecture

```
cmd/gif/               CLI entrypoint (run agent, TUI/REPL, rpc, acp, serve-*, eval)
internal/
  agent/               ReAct loop, plan/execute/reflect patterns, budgets, critic/stall healing
  llm/                 provider clients (OpenAI-compat, Anthropic, Ollama), key resolution, fake LLM
  mcp/                 MCP client + coding-tools MCP server (tools, resources, prompts)
  acp/                 Agent Client Protocol server for editors
  a2a/                 Agent Card + delegation (lite)
  tools/               native coding tools (same interface as MCP)
  extensions/          goja JavaScript extensions (registerTool, hooks, gif.tools bridge)
  config/              gif.yaml per-repository profiles, auth store
  rag/                 incremental indexer, reference graph, embeddings/hybrid retrieval
  guard/               policy engine, approvals, secret redaction
  heal/                checkpointing, retry policy, sleep consolidation
  learn/               lessons, scoring, memory, reflection
  store/               append-only run store (transcripts, audit, status cache, fork/clone)
  coord/               background task manager (queue, budgets, resume, fan_out)
  sandbox/             Linux/macOS/container sandbox backends
  telemetry/           opt-in OpenTelemetry spans + metrics (file/HTTP exporters)
  commands/            shared slash-command registry (TUI + REPL)
  tui/                 Bubble Tea screens (compose, run, session, spotlight)
  ptc/                 run_code sandboxed JS tool batching
  toolsearch/          hybrid tool retrieval + embedding disk cache
evals/tasks/           golden coding tasks with verifiable checkers
site/                  the project website (Next.js)
```

## OpenCode-style architecture

GIF follows the OpenCode shape â€” a client drives a server-side agent loop one
transport at a time â€” with GIF's checker-verified stop on top:

| OpenCode concept | GIF implementation |
|---|---|
| Agent loop + tool calling | `internal/agent` ReAct loop: budgets, parallel read-only calls, loop/stall detection, checker-driven stop, partial handoffs |
| Codebase exploration + file ops | `internal/tools` registry (`list_dir`, `read_file`, `write_file`, `edit_file`, `search`, `find`, `code_context`, git) shared verbatim over MCP |
| Command execution + streaming | `run_command`/`run_tests` via `tools.RunShellStream` (live line chunks, secret-redacted, stored as `shell_output` events); LLM tokens stream via SSE (`OnDelta`) |
| Clientâ€“server | `gif serve-api` (token auth, OpenAPI, SSE event stream, `mode` per run) with the thin `gif attach` client (`-list` runs, `-run ID` follows a run, Ctrl+C cancels server-side), `gif rpc` / `gif run -mode rpc` (JSONL), `gif acp` (editor JSON-RPC), `serve-mcp`/`serve-a2a`; TUI/REPL are in-process clients of the same loop |
| Agent modes + permissions | Modes `build|plan|readonly` (`internal/project/modes.go`): `-agent-mode`, `/mode`, API `"mode"`, ACP `session/set_mode`, and subagent definitions (`mode:` in `.gif/agents/*.md`) â€” plan denies edits, readonly admits read tools only. Every call still passes `internal/guard` policy + persisted allow/ask/deny rules (`/permissions`) |
| File-change tracking + recovery | Checkpoint snapshot before every mutating tool, `gif restore`, `/undo` + `/redo`, worktree isolation (`-coord`, serve-api isolation) with patch artifacts |
| Context + sessions | Append-only JSONL transcripts under `.gif/runs/<id>/` (`gif sessions`, `-resume`/`-continue`, fork/export), context compaction + pruning with `history_search` recovery |
| LLM providers | `internal/llm`: 28 providers (OpenAI-compatible + Anthropic + Ollama), models.dev catalog, per-role model routing, `gif doctor`/`gif providers`/`gif models` |

## Development

Requires Go 1.27+.

```bash
go build ./... && go vet ./... && go test ./...
gif eval -tasks evals/tasks        # scripted suite; add -mcp for MCP subprocess
cd site && npm ci && npm run build # website (CI runs this too)
```

No API key is needed for tests or the scripted evals - they run against a
deterministic fake LLM, so CI is free and offline. For real runs use
`-provider NAME -model NAME` or the provider env variables.

Releases are cut with the **Release Cut** workflow (version input, tests,
snapshot build, manifest verification, then tag + publish via GoReleaser
with cosign-signed artifacts).

## Privacy

No account, no analytics SDK, no crash upload and no cloud sync. Telemetry is off unless you opt in (`GIF_OTEL_EXPORTER=file|http`, docs/23).
Runs, checkpoints, indexes and lessons stay in `.gif/` in your workspace; only
the provider you choose receives your prompts. `gif privacy` prints the details.

## License

[MIT](LICENSE) Â© 2026 Kunj Shah

---
Built by [Kunj Shah](https://kunjshah.in), AI engineer in Ahmedabad.
[See the shipped-project portfolio and 164+ merged PRs (74 public)](https://kunjshah.in/proof-of-work).
Available for [fixed-scope AI agent projects](https://kunjshah.in/hire-ai-agent-developer).

