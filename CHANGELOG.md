# Changelog

All notable changes to GIF. Format loosely follows Keep a Changelog; the
project uses `vMAJOR.MINOR.PATCH` git tags and GoReleaser.

## Unreleased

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
