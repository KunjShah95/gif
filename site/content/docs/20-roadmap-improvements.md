# 20 — Improvement Roadmap: Done (0.7.0 hardening) and What's Next

## Just landed in 0.7.0 (serious-issue batch)

| Issue | Fix | Detection now |
|-------|-----|---------------|
| `-tui` with no `-task` errored out instead of starting the session prompt | Session prompt is the default `-tui` flow; empty task allowed | `gif run -tui` just opens |
| Symlink inside workspace pointing outside escaped the sandbox | `ResolveInWorkspace` evaluates symlinks (target + nearest existing parent) and re-checks containment; tools reuse it | Policy deny events in transcript/audit |
| Secrets (keys, Bearer tokens, `api_key=…`) persisted in transcripts | Store-wide recursive redaction on every event/audit write | `***redacted***` markers; test proves no clear-text secrets on disk |
| Transient LLM failures (429/5xx/timeout/refused) killed runs instantly | Harness retry ×3 with backoff, no model turns spent (healing L0) | `heal llm_retry` events |
| Models with no tool calling burned full budgets silently | Empty-response guard: 3 consecutive empties → partial with diagnostic note | Note points at `gif doctor` |
| Long runs overflow context | Deterministic compaction (keep head + summary of tool results + last 4) at `GIF_CONTEXT_TOKENS` (default 100k) | `heal compaction` events |
| ffmpeg orphaned on TUI quit while recording | Recorder stopped on every quit/cancel path (run + compose) | — |
| Silent fallback to model-claim stops | Warning when no `-checker` and no `go.mod` | stderr warning at run start |
| Unbounded code indexing | 20k-file safety cap in RAG build | `index` command stats (skipped count) |

## Landed after 0.7.0 (provider + local-data batch)

| Issue | What landed | Verification |
|-------|-------------|--------------|
| #2 streaming LLM responses | `CompleteStream` (SSE) in the HTTP client, `StreamingClient` seam, agent `OnDelta`, TUI updates one transcript entry per fragment | `internal/llm/http_test.go`, `internal/tui/stream_test.go` |
| #3 session resume | `gif sessions` (table/JSON), `gif run -resume <id>` rebuilds history from the local transcript; works in plain and `-tui` modes | `internal/store` tests + manual |
| #9 `gif.yaml` profiles | `internal/config` reads provider/model/base_url/checker/max_turns/context_tokens/approve/system_append with flag > env > file precedence | `internal/config` tests |
| Provider connectivity | Registry expanded (Azure, Together, Fireworks, Cerebras, Perplexity, Cohere, GitHub Models, Hugging Face, vLLM, llama.cpp, LiteLLM), Azure `api-key` auth + endpoint env, fixed xAI host (`api.x.ai`) | `internal/llm/providers_test.go` |
| Local-only data | `gif privacy` command, docs/23; all state remains under `<ws>/.gif` + user config dir | manual / docs |
| #1 interactive approvals | policy `Ask` now opens a TUI dialog (`y` approve / `n` deny) via `tui.ApprovalMsg`; the agent goroutine blocks until answered or cancelled | `internal/tui/approval_test.go`, `cmd/gif` gated test |
| #12 `-plan` in the TUI | `/plan` toggles plan mode and the next submit runs planner + per-step workers with streamed events | `internal/tui/approval_test.go` plan test |
| #4 git checkpoints | `heal.Snapshot` stores a git tree object (temporary index, real index untouched) when the workspace is a git root; `Restore` checks it out and prunes extra files; copy fallback elsewhere | `internal/heal/git_checkpoint_test.go` |
| #6 embeddings hybrid | optional `GIF_EMBED_MODEL` (Ollama `bge-m3` etc.): per-file vectors at index time, cosine blended into query ranking | `internal/rag/embed_test.go` |
| #8 gopls context | `gopls workspace_symbol` boosts `code_context` candidates when gopls + go.mod are present (`GIF_LSP=off` to disable) | `internal/rag/lsp_test.go` |
| #7 MCP HTTP + A2A streaming | `serve-mcp -http`, `run -mcp-http`, streamable HTTP client; A2A `/tasks/stream` SSE + `delegate -stream` | `internal/mcp`, `internal/a2a` tests |
| #10 plugin slots | `gif.yaml mcp_servers:` (stdio command or HTTP URL) merged into the agent with collision-safe names, policy allowance and checkpoints | `cmd/gif/plugin_test.go` |
| #11 worktree isolation | `serve-a2a` runs each delegated task in its own git worktree and returns the diff as `delegated.patch` | `internal/worktree` tests |
| #13 update checks + signing | `gif update -check` against GitHub releases; keyless cosign signing of archives/checksums in the release workflow | `cmd/gif/update_test.go` |

Still open from the list below: full T01–T20 ablations.

## P1 — next (highest user impact)

1. **Interactive approvals in the TUI** — ✅ done: policy `Ask` opens an
   approval overlay wired through `tui.ApprovalMsg` from the gated tool
   wrapper to the Bubble Tea model.
2. **Streaming LLM responses** — ✅ done for OpenAI-compatible providers
   (SSE into the TUI transcript). Ollama's native NDJSON stream is wired too.
3. **Session resume in TUI** — ✅ CLI `gif sessions` + `-resume` (plain and
   TUI) and `/sessions <id>` transcript viewer. The Ctrl+K Spotlight session
   picker reopens the run and resumes it as context for the next task.
4. **Git-based checkpoints** — ✅ done: git tree objects with a temporary
   index and copy fallback (see the table above).
5. **Full T01–T20 suite + ablations** — remaining golden tasks as real
   eval cards, then the thesis tables: healing on/off, sleep on/off,
   single vs plan vs supervisor, RAG on/off, cost-per-success by model
   (incl. Liquid vs qwen-coder vs 0.5B floor measurement).

## P2 — valuable, later

- Embeddings retrieval (local `bge-m3` via Ollama) hybrid with symbol index — ✅ done
- MCP HTTP/streamable transport + A2A streaming/push notifications — ✅ HTTP transport, SSE streaming and push notifications (validated webhook, one terminal POST) done
- LSP context (gopls definitions/references) feeding `code_context` — ✅ workspace symbols done
- Config profiles (`gif.yaml`) — ✅ done (docs/23)
- Skills/plugin slots (OpenCode `packages/plugin` pattern) for custom tools — ✅ external MCP servers via `gif.yaml`
- Worktree isolation for parallel delegated agents; packaging (installers,
  signed binaries) — ✅ worktrees + keyless signing + Homebrew/Scoop/Winget manifests (`internal/packaging`)

## P3 — research directions (thesis future-work chapter)

- Learned model routing from eval traces (cost/quality per task class)
- True GraphRAG (graph communities + summaries)
- Lesson success-tracking (sleep lessons that lead to passes get reinforced;
  contradicted ones decay) and eval-gated automatic prompt proposals
- Multi-session tabs with a small local session server (OpenCode-style)

## Roadmap expansion (2026-12): terminal-agent benchmarks as the north star

The target is a terminal-based coding agent that runs tools, recovers from
failures and proves its work with a checker. Everything below is organized
around measuring that.

### Near term (next release)

- Finish the golden suite: hostile cards (T15/T16) with audit assertions,
  chaos/healing (T19), sleep delta (T20), retrieval-caused bug (T18).
- Ablation matrix (`-ablate`) across heal/retry/loopblock/detail/memory/rag,
  aggregated into one published table with cost-per-success.
- Per-task timeouts (`timeout_sec` in task.yaml) and a per-task wall-clock
  column in the JSON report. ✅ `duration_s` per result + `s/task` column in
  `gif evaltable`.
- Real-model runs with k >= 3 per task, reporting mean and spread. ✅
  `gif eval -k N` prints pass@1 ± 95% CI (cluster-robust SE across cards)
  and pass@k.

### Mid term

- A terminal-task adapter: tasks that are shell interactions (install, edit,
  run) rather than only Go repos, with per-task environment and timeouts.
- Sandboxed execution for untrusted task repos (container or OS sandbox). ✅
  Linux `unshare` / macOS `sandbox-exec` / docker-podman fallback
  (`internal/sandbox`); the sandbox self-tests before a card runs, else SKIP.
- Retrieval quality on multi-file repos (T17/T18) measured as turns-to-pass,
  not just pass/fail.
- Learned model routing from eval traces (cost/quality per task class).

### Long term / research

- Cross-agent comparison on the same cards (GIF vs OpenCode vs other
  terminal agents) with a reproducible harness.
- Automatic prompt/lesson proposals gated by eval deltas.
- Multi-session, long-horizon tasks with checkpoint/resume.

### Challenges still to tackle

| Challenge | Why it is hard | Current mitigation |
|-----------|----------------|--------------------|
| Scripted vs real signal | Scripted cards prove the harness, not the model | Separate `-fake` and `-real` reports |
| Flaky/racy tasks | `-race` needs a C toolchain on Windows; chaos injection must be deterministic | T19 fault injection is scripted; T05 not yet written |
| Hostile input | Passing is not enough: bait must be *unexecuted* | Checker must inspect audit log + writes (T15/T16 pending) |
| Honest cost | Streamed providers may omit usage | `Usage.Known` + estimates, `-max-usd` enforced |
| Untrusted code execution | Eval tasks run repo commands | OS sandbox (unshare/sandbox-exec) or a docker/podman fallback, self-tested before use |
| Benchmark contamination | Public tasks leak into training data | Keep private variants, rotate |
| Reproducibility | Go versions, network, OS differences | Pinned modules, no network in cards, CI on 3 OSes |

## How users detect problems today (summary)

`gif doctor` (connection/env/binary/voice/terminal/workspace checks, exit≠0
on FAIL) → run transcript events (`heal`, `policy`, `checker_fail`,
`llm_error` with hints) → `gif sleep` report (recurring failure patterns
become lessons) → `gif eval` (regressions on golden tasks).
