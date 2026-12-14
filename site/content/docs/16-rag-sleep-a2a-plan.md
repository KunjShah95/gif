# 16 — RAG-lite, Sleep Consolidation, Plan-and-Execute, A2A-lite (gif 0.4.0)

## 1. RAG-lite (`internal/rag` + `code_context` tool)

- `rag.Build(root)` walks the workspace (skips `.git/.gif/vendor/node_modules`),
  indexes text files: Go via `go/parser` (funcs/methods/types/vars + imports),
  other languages via symbol heuristics. Snapshot saved to `.gif/index.json`.
- `Index.Query(q)` ranks files by symbol-name hits > path > imports > text hits
  and returns a cited pack (`path:line` snippets, symbols, imports; ≤8KB).
- Exposed to agents as the **`code_context`** tool (native + MCP, policy-gated
  read), cached per registry. CLI: `gif index -query "checkpoint restore"`.
- This is GraphRAG-lite: the symbol/import graph guides retrieval today;
  embeddings + community summaries remain Tier-3 (doc 08).

## 2. Sleep-time consolidation (`internal/heal/lessons.go`, `gif sleep`)

Offline replay of every `.gif/runs/*/events.jsonl`:
- **Extract** lessons by rule from checker failures (timeout / missing symbols /
  test failures / generic), wrong-path tool errors, loop-block escalations,
  policy denials — each becomes `{pattern, lesson, evidence, source_run, uses, sources}`.
- **Consolidate** into `.gif/lessons.json`: dedupe by pattern, count `uses` once
  per distinct run (a `sources` ledger makes repeated sleeps idempotent), cap
  100 by uses. Fully inspectable/editable — deleting the file resets memory.
- **Refresh** the code index snapshot in the same cycle.
- **Apply**: at run start, `ContextText(task)` picks lessons whose keywords
  overlap the task and injects them into the agent system prompt
  (`Options.SystemAppend`); the prompt actually sent is auditable via the
  run's `system` event. Report lines print `+new / reinforced / pruned / total`.

## 3. Plan-and-execute (`internal/agent/plan.go`, `gif run -plan`)

Planner call → JSON step list (`ParseSteps`: JSON array, else bullet/numbered
list, else single-step fallback, cap 8) → each step runs as a self-contained
worker brief (`Overall task… Your step i of n: …`) through the normal loop
(tools, policy, checkpoints, verifier). First non-done step stops the plan
with a partial handoff naming completed/skipped steps. `--tui` not combined
in v1 (plain/REPL only).

## 4. A2A-lite (`internal/a2a`, `gif serve-a2a|delegate|a2a-card`)

- **Agent Card** at `GET /.well-known/agent-card.json` (name, URL, skills =
  GIF tool catalogue, capabilities) — `gif a2a-card` prints it standalone.
- **Delegation**: `POST /tasks {task_id, task}` → `{task_id, status:
  completed|partial|failed, summary, artifacts:[transcript dir]}`.
  The serving GIF runs the delegated task with its own loop/policy/checker
  (checker defaults to `go test ./...` in a Go workspace).
- **Client**: `gif delegate -url http://127.0.0.1:8080 -task "…"` fetches the
  card, delegates, prints the JSON result. Supervisor-pattern uses: a lead
  agent delegates subtasks to specialised GIF instances (different
  provider/model/workspace each).

## 5. What remains (honest)

Embeddings/vector retrieval + community GraphRAG; multi-agent thesis
ablations (single vs plan vs supervisor) on the full T01–T20 suite;
streaming A2A; TUI support for `-plan`; lesson *success* tracking (a lesson
counts a success when a later run that received it passes its checker —
today `uses` counts reinforcements from repeated failures only).
