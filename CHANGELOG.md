# Changelog

All notable changes to GIF. Format loosely follows Keep a Changelog; the
project uses `vMAJOR.MINOR.PATCH` git tags and GoReleaser.

## Unreleased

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
