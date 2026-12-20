# Changelog

All notable changes to GIF. Format loosely follows Keep a Changelog; the
project uses `vMAJOR.MINOR.PATCH` git tags and GoReleaser.

## Unreleased

## 0.16.0 - 2026-12-20

### Added
- **Local-model benchmark report:** reproducible GIF vs OpenCode head-to-head on 6 golden cards (`ollama/ornith-1.5:9b`) plus a 12-card GIF run (`qwen3.5-coder:latest`), with JSON artifacts and a consolidated report under `docs/reports/opencode-vs-claudecode-local/`.
- **Benchmarks section on the site:** real pass-rate/time numbers, a benchmark FAQ entry, and full-width section layout across the landing page.
- **Cross-agent benchmark runner:** `scripts/bench-local-agents.ps1` for running the same golden cards through external agents with checker-after-exit scoring.

### Fixed
- **Eval race-toolchain skip:** `gif eval` now skips `-race` cards when CGO is unavailable (`go env CGO_ENABLED != 1`) instead of misreporting them as model failures.

## 0.15.0 - 2026-12-14

### Added
- **Tool parity (pi):** new `find` glob tool; `search` compiles a regular expression (literal fallback) and answers to `grep`; `edit_file` falls back to CRLF-normalized then indent-insensitive matching when the exact text misses (ambiguity still errors); `run_command` output past the cap spills the full text to a temp file and carries its path.
- **Session branching and sharing:** `gif sessions fork <id> -at SEQ`, `gif sessions clone <id>`, `gif sessions export` (html|md|json), `gif sessions share <id> --yes` (private gist via gh), `gif run -continue`, and fork indentation (`⤷` depth) in `gif sessions` and the TUI sessions picker.
- **Thinking levels everywhere:** `-thinking` / `GIF_THINKING` / gif.yaml `thinking:` (off|minimal|low|medium|high|xhigh|max) mapped per provider (OpenAI `reasoning_effort` clamped, Anthropic thinking budgets, Ollama `think`), plus the `/thinking` slash command, Shift+Tab cycling and Ctrl+L model picker in the TUI.
- **RPC mode (#88):** `gif rpc` and `gif run -mode rpc` — JSONL `prompt`/`abort`/`new_session`/`get_state`/`shutdown` commands on stdin with responses and streamed agent events on stdout.
- **!shell commands:** `!cmd` runs in the workspace and feeds its output to the model as context; `!!cmd` stays local-only — in both the REPL and the TUI session prompt.
- **Go diagnostics after edits:** `write_file`/`edit_file` on `.go` files append `gopls check` diagnostics when gopls is on PATH (best-effort, never fails the edit).
- **JS extension engine (#87):** goja-based `.js` extensions register tools via `gif.registerTool`, call host tools through the policy-gated `gif.tools` bridge, and hook lifecycles via `gif.onToolCall` (block with a reason) and `gif.onSessionStart`. Discovery is trust-gated (user dir always, workspace only when trusted, explicit `-extension` always); loads in `gif run`, `gif rpc` and `gif acp`. Docs/35.
- **Format on save:** `formatter:` in gif.yaml (or `-formatter` / `GIF_FORMATTER`) runs a shell command template (`{file}` placeholder) after write/edit through the sandboxed shell; failures are notes on the tool result.
- **Pi vs GIF benchmark:** head-to-head on 6 golden tasks with the same local model committed under `docs/reports/pi-vs-gif/` (GIF 6/6 at 17.9s mean vs Pi 6/6 at 26.6s; token accounting caveats documented).

### Fixed
- **Heal critic determinism:** in-loop critic turns are gated on real checker failures and skipped for scripted Fake clients without a reflect client, so deterministic scripted runs/evals keep exact request sequences.
- **Sessions CLI:** `fork`/`export` accept flags after the run-id positional (`gif sessions fork <id> -at 2`).


## 0.14.0 - 2026-12-14

### Added
- **OpenTelemetry export (#48):** opt-in (`GIF_OTEL_EXPORTER=file|http`, `-otel*` flags) OTLP/JSON spans (run → turn → tool) + metrics (τ, cache hits, cost, approvals). Off by default; span attributes are names/counts/durations/hashes only unless `GIF_OTEL_INCLUDE_CONTENT=1` (redacted + truncated), and endpoint/token can never come from `gif.yaml`. File exporter needs no collector (docs/23).
- **Sandbox coverage (#43):** `-sandbox` now wraps `git_status`/`git_diff`, the checker, skill scripts (argv form) and stdio MCP servers (plugin servers per-process; `gif serve-mcp -sandbox` for self-MCP); HTTP MCP and web tools are refused under `-sandbox` instead of silently bypassing it. `-sandbox-allow-net` adds a per-host network allowlist on macOS (refused on Linux/container backends). Windows backend investigation recorded: container fallback only (docs/25).
- **ACP completion (#42):** client `fs/read_text_file`/`fs/write_text_file` + `terminal/*` callbacks (capability-negotiated in `initialize`), `session/load` with persisted history replay, `mcpServers` in `session/new`, image prompt blocks, and structured `oldText`/`newText` diffs for `edit_file`. Reference client (`examples/acp/client.py`) covers the new surface; Zed verification still pending (docs/33).
- **Subagent preloads, isolated memory, fan-out (#47):** agent front-matter `skills:` preloads learned-skill bodies into the subagent prompt (unknown skill fails loudly); `memory: isolated` gives the subagent its own `.gif/memory/<name>.md` (reads, writes and reflection scoped; shared memory untouched); new `fan_out` tool runs one brief over N inputs in parallel (queue-bounded) and merges reports in input order (docs/32).
- **Permissions depth (#46):** allow-this-session approval (`s`, in-memory only), a `/permissions` rule panel (list/pick-to-remove, incl. session rules), argument-aware matching (path prefixes for file tools, shell-word command prefixes for `run_command`), argument-aware suggested rules, and `/permissions explain <tool> <args>` dry runs naming the deciding rule (docs/17).
- **Real-model eval matrix (#28):** `gif eval -real -matrix -models provider:model;…` runs the ablation grid per model under one shared `-budget-usd`, and the non-inferiority gate is now per-model. First real rows committed (local Ollama, 4-card subset, `docs/reports/real-matrix/`): qwen3.5-coder passes 4/4 in every configuration (tool_search off ~155k vs ~43k tokens); qwen2.5:0.5b is a 0/4 floor effect. Gate PASS with small-sample caveats (docs/25).
- **Tool Search real-embedder eval + tuning (#44):** measured bge-m3 (Ollama) synonym recall@5 0.490 (lexical) → 0.938 held-out (tuned RRF 2/1/4, k=30, adopted as defaults); schema vectors cached on disk keyed by model+schema hash; hosted OpenAI-compatible embeddings authenticated via `GIF_EMBED_API_KEY` (docs/32).

- **Replay (#79):** `gif replay <run-id>` re-executes a recorded run offline through the scripted client seam in a disposable workspace copy (no provider calls, origin never written), diffing status/turns/tool sequence; divergence exits non-zero — a free loop-regression test.
- **Run retention (#76):** `gif sessions prune [-keep N | -older-than D] [-apply]` (dry-run by default), optional `GIF_RUN_RETENTION_KEEP` cap applied at run start, and a per-run status cache so `gif sessions` no longer re-parses every transcript.
- **Per-role model routing (#82):** `planner_model` / `summarise_model` / `reflect_model` / `worker_model` in gif.yaml (safe keys, apply untrusted), `-planner-model` / `-summarise-model` / `-reflect-model` flags and `GIF_*_MODEL` env; precedence flag > env > profile > main model, with named-subagent and `-worker-model` interactions documented. `gif doctor` shows resolved role models.
- **Self-healing L2-L4 (#77):** bounded in-loop critic reflection (at most 3 per run, gated on real checker failures; distinct from post-run learn reflection), a stall detector (4 turns with no new tool-result information forces a strategy change), and plan re-planning (`MaxReplans`) instead of stopping at the first failed step. `-ablate heal|reflect` disables; eval matrix gains the toggle via `heal`.
- **RAG incrementality + graph expansion (#81/#80):** builds load `.gif/index.json` and reuse hash-valid entries and embeddings (zero embed calls when nothing changed; changed files re-embed exactly; embed-model change invalidates; deleted files drop out). `code_context` indexes reference edges and expands one hop from top hits (importers and referenced-symbol files) below exact hits, with path:line citations.
- **Eval failure taxonomy (#78):** every result carries `failure_class` (capability|harness|policy|budget), `loop_incidents`, `policy_blocks` and `wrong_file_edits` (vs optional `expected_files:` in task.yaml); every report carries a stable `config_hash`; `gif evaltable` renders taxonomy + incident columns. Old report JSON stays compatible.
- **Serve-API parity (#73):** `gif serve-api` honours the gif.yaml profile and persisted permissions like `gif run` (`-trust-config` semantics), gains `-sandbox`, returns isolated runs' worktree diff as `delegated.patch`, and `GET /api/runs` accepts `?limit=` / `?status=`.
- **MCP completion (#74):** stdio client performs the full handshake (protocolVersion/clientInfo/capabilities negotiated, `notifications/initialized` sent); servers advertise negotiated versions and workspace-confined `resources/list|read` (secret and outside paths refused under the same policy as tools) plus static `prompts/list|get`. Both transports expose the client surface.
- **ACP hardening + residual surface (#66/#67/#68):** `session/load` ids validated (`sess_<n>` shape, traversal refused), session files written `0600`, replay preserves tool exchanges and image placeholders; editor terminals honour context with timeout + kill-on-cancel and stream live output as `_gif/terminal_output` extension notifications; `session/set_mode` (plan = planning-only, build = coding); `embeddedContext` blocks passed through (advertised); audio blocks go through the configured STT provider or fail explicitly; `search`/`code_context` read unsaved editor buffers. The checker deliberately runs locally, never in the editor terminal (documented in docs/33). Verified end-to-end against the official ACP SDK 1.1.0; Zed 1.32 GUI pass still outstanding (docs/33).
- **Permissions editor + compound rules (#72):** the `/permissions` panel gains an add flow (argument-aware suggestion prefilled from the last approval, composed in the prompt), scoped removal (dropping a session rule no longer deletes a shadowing persisted rule), and allow/ask/deny switching in place. `SuggestRule` generalises only cd-prefixed `&&`/`;` chains ending in a test/build command as segment rules (`run_command(&& make test*)`) and refuses pipes/redirection/substitution with an explanation (`SuggestRuleEx`).
- **Telemetry depth (#70):** error spans for `llm_error` and failed tool calls (status Error, redacted messages), bounded HTTP exporter retry with backoff, periodic flush for long runs (`GIF_OTEL_FLUSH_INTERVAL`), provider/model span attributes, and one shared trace tree across coord/subagent runs instead of a fresh trace per run. Every entrypoint funneling through `runAgent` is covered from env.
- **fan_out failure semantics (#69):** on any wait failure or `wait_seconds` timeout, all fan_out siblings are cancelled (no orphans) and finished reports are returned merged in input order with per-input failure notes, instead of discarding successful work.
- **Tool Search cache lifecycle (#71):** embedding cache keys are endpoint-aware (same model on a different endpoint no longer collides), bounded by size/age eviction, and written concurrently-safe on Windows; tuned fusion defaults pinned by a CI-visible regression test.
- **Sandboxed hooks (#65):** Pre/PostToolUse hooks run inside the sandbox when `-sandbox` is on and fail closed (PreToolUse blocks) when no primitive exists, instead of executing raw shell outside the wrapper.
- **Contract, stall exit, judge freeze (doc 34):** every run writes a `contract.json` (goal, done_when, checker mode, constraints, budgets, hashed judge inputs) plus a `contract` event before acting, and a harness-derived `PROGRESS.md` at finish. Checker feedback is structured EXPECTED/SAW/DEAD-ENDS, and the same checker SAW twice now exits PARTIAL with an escalation note instead of burning the turn budget (`-ablate stall` disables). Judge inputs (checker-referenced files/dirs + pre-existing test files) are hashed at run start; editing them mid-run downgrades a checker-green done to partial. Coord task briefs gain a contract header. Parallel plan steps deferred — `fan_out` + worktrees already cover independence, and no trace yet demands it.

### Fixed
- **Sandbox on Windows (#43):** the container backend actually runs now — mount specs are quoted whole and docker lines execute as argv instead of through `cmd /C` quoting, which previously mangled Windows mount paths ("too many colons") and silently degraded every Windows sandbox to unavailable. The hostile-checker sandbox test genuinely exercises the container on Windows.
- **TUI folds (#41):** `task_progress` coalesces to one live row per task (stable fold ids, in-place updates) instead of a line per turn; `enter`/`space` toggle the selected fold (declining cleanly when none is selected).


## 0.13.0 - 2026-12-12

### Added
- `gif update` now installs the latest release: it downloads the archive for the current OS/arch, verifies its sha256 against the release `checksums.txt`, and replaces the running binary (`-check` only reports, `-y` skips the prompt, `-force` reinstalls). The same flow is exposed as `/update` in the TUI and REPL.
- **Collapsible TUI blocks:** `run_code` traces and `task_progress` events render as foldable transcript blocks (`{`/`}` select, `z` toggle, `e`/`w` expand/collapse all, or click); the expanded trace lists every inner call with args, duration and error instead of counting the tail away.

- **Self-improvement loop:** `gif improve` now mines real usage into a bounded *needs* brief (`-needs`) that steers both proposals and its own instruction rewrite; grows the eval suite from recurring failures and repeated passes (`-mine`, `-mine-passing`); explores archived earlier states every Nth round (`-explore`) while always ending on the global best; tries several candidates per round (`-beam`); re-confirms marginal one-task gains before keeping them (`-stable`); runs each card k times as independent trials (`-repeat`); and reports its state with `-status`. It never optimizes against held-out or quarantined cards (`-split`, default dev).
- **Auto-learn:** after each run, `auto_learn: true` in `gif.yaml` (or `GIF_AUTO_LEARN=1`) consolidates sleep lessons and mines golden cards locally, with no model calls; the gated, model-spending improver stays scheduled (`gif improve -real -mine -if-due 24h`).
- **Sandbox container fallback:** when no OS sandbox primitive exists (e.g. Windows), a running docker/podman is used with the work dir as the only mount, the network off and a read-only root filesystem; the self-test now proves the sandbox both runs a command and blocks an outside write.
- **Eval portability:** every card checker is now Go or a cross-platform command (no POSIX `sh`), so the suite runs on Windows, macOS and Linux; `gif eval -repeat k -quarantine-flaky` appends flaky cards to `quarantine.txt`, and `gif evaltable` shows seconds per task.

### Fixed
- Sleep consolidation no longer counts the same run again on every pass: `Uses` is backed by a per-run `sources` ledger, so the prune threshold reflects distinct runs.
- `gif improve` no longer trains on held-out cards, which leaked the only clean measurement into the improvement signal.
- The learning-loop end-to-end test used a POSIX-only checker and burned its turn budget on Windows.

## 0.12.0 - 2026-12-11

### Added
- **Docs site redesigned from scratch:** grouped sidebar (Get started, Guides, Concepts, Reference, Evaluation, Design, Project), on-this-page table of contents with scroll-spy, ⌘K full-text search, breadcrumbs, callouts, copy buttons on code, Copy page / Open in Claude / ChatGPT / Edit on GitHub actions, raw markdown at `/docs/raw/<slug>`, and new Introduction, Quickstart, CLI reference and Configuration pages.
- **Eval suite:** 36 new cards (t21–t56; 60 total), a `split: heldout|dev` field (held-out cards never write to the origin store, so lessons cannot be learned from them), `gif eval -split`, `-repeat k` with pass@1/pass@k and flaky-card detection (`-fail-flaky`), `evals/quarantine.txt`, and a CI `eval gate` job (flake detection + mechanism non-inferiority gate).
- **Persisted permission rules** (`settings.json` allow/ask/deny, `/permissions`, always-allow in the approval dialog) and **named subagents** (`.gif/agents/*.md`).
- **Coordinator worktree isolation:** `isolate: true` tasks run in their own git worktree, return a patch, and merge with `task_apply` (clean merge, conflict report, overlap warnings).
- **Task progress + steering:** live turn/last-tool/checker state in the ledger and TUI, `task_message` to steer one running task.
- **run_code:** typed signatures from JSON Schema (enums, nested objects, unions), a TUI inner-call trace block, and `dry_run` previews.
- **Tool Search hybrid retrieval:** stemming + trigram ranker fused with BM25 (RRF), optional embedding ranker via `GIF_EMBED_MODEL`, and a 220-tool recall eval.
- **Eval matrix:** `tool_search`/`ptc`/`compaction`/`coord` toggles, `-budget-usd`, `-margin`/`-gate` non-inferiority gate, Wilson intervals, `-bloat`; scripted token counts now include tool schemas. Real-model rows still need a provider key.
- **Editor integration:** `gif acp` (Agent Client Protocol subset over stdio), `examples/acp/client.py`, docs/33.
- **Sandboxed agent shell:** `gif run -sandbox` / `gif acp -sandbox` run `run_command`/`run_tests` with network off and fs read-only outside the workspace; refused when unavailable; audited.
- **Release automation:** `Release cut` workflow (dry-run snapshot + manifest verification, optional tag), `scripts/cut-changelog.sh`, `scripts/verify-packaging.sh`.

### Fixed
- The rendered Winget manifest was invalid YAML (unquoted `: ` in `ShortDescription`).

## 0.11.0 - 2026-12-09

### Added — MiniMax Code report mechanisms and Claude Code parity
- **Token layer:** Tool Search (extension tool schemas deferred behind `tool_search` + `mcp_invoke` past a token budget, frozen catalog, lossless argument repair), history archive with `history_search`, soft compaction at 60% of the window with a ≤500-token constraint ledger, skill catalog budget with usage decay, cache-aware weighted tokens τ (cached×0.2, output×4) and prefix-drift detection in `gif eval`.
- **Programmatic tool calling:** `run_code` runs a sandboxed JavaScript program (pure-Go interpreter, no fs/net/process) that calls `tools.X()` / `tools.parallel()`; every inner call goes through the same policy gate; errors are values; timeout, call and output caps. `GIF_PTC=off` disables.
- **Attention layer:** `task` (isolated sub-agent) and, with `-coord`, background `task_create/list/report/cancel/retry/review` with a FIFO queue (≤3 running, ≤20 queued), ledger, `<task-report>` head/tail truncation, restart recovery with delivery watermarks, reviewer sessions, and `-worker-model` two-model routing.
- **Claude Code parity:** `AGENTS.md` / `CLAUDE.md` / `GIF.md` loading with `@imports`; `PreToolUse` / `PostToolUse` hooks (`~/.gif/hooks.json`; workspace hooks need `-trust-config`); custom slash commands in `.gif/commands/*.md`; `/compact`, `/init`, `/review`, `/cost`; headless `gif run -p … -output-format json|stream-json`; `-allow-tools` / `-deny-tools`.
- TUI `/restore <run-id> [seq]` (confirmed rollback + transcript resume) — closes #19.
- `gif doctor` shows applied vs ignored `gif.yaml` fields; trust model documented — closes #20.
- A2A `pushNotificationUrl` webhook (one terminal event; https/loopback only, SSRF guard) — closes #18.
- Homebrew/Scoop/Winget manifests rendered from signed checksums (`gif packaging`), uploaded by the release workflow — closes #17.
- Eval: T20 card, hostile-input audit assertions (T15/T16) and tiny-window T17, sandboxed checkers for untrusted cards (`-sandbox`, SKIP when unavailable), ablation matrix (`gif eval -matrix`, `gif evaltable`) with honest null results — closes #5 #23 #24 #25.

### Changed
- Go toolchain 1.27.4; modules updated within their stable lines; GitHub Actions bumped (checkout/setup-go/goreleaser v7, cosign-installer v4.1.4, GoReleaser `~> v2`); site `next` 16.5.1 — closes #27.

### Fixed
- Runs in workspaces without a checker no longer end after the first tool call (per-turn checking now requires a real checker).
- Learned `SKILL.md` directories no longer trigger plugin-collision warnings.

### Added
- Self-improvement (docs/30): agent-authored skills (`skill_manage`,
  `skill_view`, `gif skills`), curated memory (`memory`), `session_search`,
  post-run reflection, skill outcome tracking, and `gif improve` — a gated
  recursive loop that keeps edits only when the eval score improves and
  rewrites its own instructions when proposals keep failing.
- `gif improve` controls: `-dry-run` (diff of the proposal, nothing applied),
  `-confirm`, `-if-due`/`-every` scheduling with locking, `-schedule-help`.
- Shareable skills: `gif skills export` / `import` (checksummed, re-validated).
- Image thumbnails in the TUI on attach, plus `/preview`.
- Fix: rejected improvement edits to user-level memory are now rolled back.
- Skill curator, `/skills` and `/memory` views, `learned:` transcript lines, no-vision warning.
- Image paste (docs/31): `ctrl+v` / `/paste` read bitmaps from the clipboard,
  plus `file://` and data-URI drops, `/images`, `/unimage`; images are
  type-sniffed, downscaled and size-capped before sending.
- OpenCode-style TUI: leader (`ctrl+x`) chords, concurrent live sessions,
  isolated git-worktree sessions, undo/redo via checkpoints, timeline, diff
  viewer, export, themes, stash, MCP management dialogs, home screen.
- Token saving: pruning of old tool outputs, OpenAI `prompt_cache_key`.
- Opt-in `web_search` / `web_fetch` (`GIF_WEBSEARCH`, `websearch:`) with
  duckduckgo, searxng, brave, tavily and exa backends; SSRF-safe fetch.
- TUI approval dialog for policy `Ask` decisions (`y` approve / `n` deny) —
  destructive-but-legitimate tools are usable in the session screen.
- Plan-and-execute inside the TUI: `/plan` toggles it and the next submit runs
  the planner + per-step workers with streamed events.
- `gif sessions` (table or `-json`) and `gif run -resume <id>` to continue a
  past run from its local transcript, in plain mode and the TUI.
- `gif privacy` and `docs/23-local-data-and-privacy.md`.
- `gif.yaml` per-repository profiles with flag > env > file precedence.
- SSE streaming (`CompleteStream`) into the TUI transcript for
  OpenAI-compatible providers.
- Three more golden eval tasks: `demo-fixsub`, `demo-edit-greet`,
  `demo-add-file`.
- CI now runs on Linux/macOS/Windows, plus `-race`, `gofmt`, and the eval suite.
- Git-backed checkpoints: snapshots become git tree objects in a work tree
  (temporary index; the real index is untouched), with the old full-copy format
  as fallback. `gif restore` handles both.
- Hybrid `code_context`: optional local embeddings (`GIF_EMBED_MODEL`, e.g.
  `bge-m3` via Ollama) blended with the lexical ranking, plus gopls workspace
  symbols when gopls is installed (`GIF_LSP=off` to disable).
- MCP over streamable HTTP (`gif serve-mcp -http :8765`,
  `gif run -mcp-http URL`) and A2A SSE progress streaming
  (`/tasks/stream`, `gif delegate -stream`).
- Plugin slots: external MCP tool servers declared under `mcp_servers:` in
  `gif.yaml` (stdio command or HTTP URL), merged with collision-safe names.
- Worktree isolation for parallel A2A delegated agents (`serve-a2a`,
  `-isolate=false` to opt out); the delegated diff is saved as
  `delegated.patch`.
- `gif update -check` (latest GitHub release vs running version) and keyless
  cosign signing of release archives/checksums in the release workflow.

## 0.8.0

### Added
- Auth store (`gif auth login/list/logout`) so keys can live outside the
  terminal environment; env vars still take precedence.
- Model catalog metadata (`gif models` shows context, tools, vision, cost).
- Provider registry grown to 28 providers across US/EU/China/India/global and
  local runtimes, including Azure OpenAI (`api-key` auth + endpoint env).
- Slash commands `/plan` and `/sessions`, and a shared session viewer.
- Native SSE streaming, repo profiles, session resume, and the privacy
  command (see Unreleased entries above for the full list).

### Fixed
- xAI/Grok base URL (`api.x.ai`, not `api.x-ai.com`).
- Azure OpenAI requests use the `api-key` header instead of a Bearer token.

## 0.7.0

### Fixed
- `-tui` idle start without a task.
- Symlink escape from the workspace sandbox.
- Secret redaction in persisted transcripts.
- Transient LLM retries, empty-response guard, context compaction.
- Recorder cleanup on TUI quit; no-checker warning; RAG file cap.

## 0.6.x

- Persistent session prompt; `edit_file` surgical edits (0.6.0–0.6.1).

## 0.5.0

- OpenCode-style TUI: Transcript/Changes/Session tabs, search, debug console,
  autocomplete/history, Session sidebar with TODO + FILES.

## 0.4.x

- RAG-lite `code_context`, sleep consolidation, `-plan`, A2A-lite, checker
  feedback, loop escalation, `gif doctor`.

## 0.3.0

- OpenTUI-pattern TUI, slash commands everywhere, first-class Ollama.

## 0.2.0

- Multi-provider registry, Bubble Tea TUI, voice in/out, vision attachments.

## 0.1.0

- First working agent: ReAct loop with budgets + verifiable stop, policy-gated
  tools, checkpoints, JSONL transcripts/audit, MCP stdio client/server, eval
  harness with `demo-fixadd`.
