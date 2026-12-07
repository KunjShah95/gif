# 02 — Requirements (SRS-lite)

## 1. Functional requirements

| ID | Requirement | Priority |
|----|-------------|----------|
| FR-1 | CLI accepts a coding task (natural-language goal + target repo path) and runs the agent loop to a verifiable stop (tests pass / budget exhausted / human stop) | Must |
| FR-2 | Agent loop = ReAct core with explicit MAX_TURNS, token budget, loop & stall detection, graceful partial-result handoff | Must |
| FR-3 | Coding tools: list/read/search/write files, run tests & linter, git diff/status — each with timeout, output cap, structured errors | Must |
| FR-4 | MCP client discovers tools from an MCP server; MCP server exposes the coding tools; tool calls transport as JSON-RPC (stdio first, HTTP optional) | Must |
| FR-5 | Policy engine gates every tool call: allow / approve-by-human / deny, by tool + path + command risk class | Must |
| FR-6 | Every run persisted: transcript (messages, tool calls/results, timings, tokens, cost), checkpoint state, final outcome | Must |
| FR-7 | Checkpoint after each mutating tool call; resume-from-checkpoint after crash/kill/failure | Must |
| FR-8 | Retry policy: classified recoverable errors retried with backoff *without* spending model turns; reasoning errors returned to model as tool results | Must |
| FR-9 | Supervisor–worker orchestration: planner delegates to coder / tester-reviewer workers with self-contained briefs; workers return summaries, not transcripts | Should |
| FR-10 | A2A-lite: each agent publishes an Agent Card (name, skills, endpoint); supervisor can delegate a task to a named agent and receive a result — same-process first, HTTP second | Should |
| FR-11 | Context manager: tool-output truncation at source, scratchpad-to-file, compaction (summarise oldest turns) at ~65% of window, stable system-prompt prefix for cache hits | Should |
| FR-12 | Codebase retrieval: index files/symbols/imports; retrieve relevant chunks for a query; results injectable as context and as MCP resource | Should |
| FR-13 | Reflection: on test failure, a critic pass produces a structured critique fed back into the next plan attempt (bounded retries) | Should |
| FR-14 | Sleep-time consolidation job: replay recent traces → lessons store update, strategy pruning, re-index, self-test probes, written report | Should |
| FR-15 | Lessons memory consulted at task start (relevant past lessons injected into planning context) | Should |
| FR-16 | Eval harness: run golden-task suite, report per-task + aggregate metrics, support ablation flags (no-heal, no-memory, single-agent, no-rag) | Must |
| FR-17 | Model routing: cheap model for summarise/classify turns, strong model for planning/coding; per-role model config | Could |
| FR-18 | Replay mode: re-run a recorded transcript against loop changes with zero model calls (mocked responses) | Could |

## 2. Non-functional requirements

| ID | Requirement | Target |
|----|-------------|--------|
| NFR-1 | Safety | No tool executes outside the allowlisted workspace root; no network egress by default; destructive ops need approval; secrets redacted from logs/transcripts |
| NFR-2 | Reliability | A killed run loses at most one tool call (checkpoint granularity); resume reproduces state |
| NFR-3 | Cost control | Hard per-run token + USD budget; kill-switch returns partial handoff, never silent death |
| NFR-4 | Observability | `run_id` on every log line; post-run stats (turns, tokens, cost, wall-time, tool distribution) |
| NFR-5 | Testability | All subsystems run against a deterministic fake LLM; `go test ./...` passes offline |
| NFR-6 | Performance | Harness overhead (excl. LLM latency) < 5% of run wall-time; parallel independent tool calls in one turn |
| NFR-7 | Portability | Single Go binary; Windows/macOS/Linux; no Python runtime dependency |

## 3. Key use cases

1. **Fix a bug** — "Fix the failing test in repo X." Agent reads failing test →
   locates code (retrieval) → patches → runs tests → reflects on failure if any
   → stops only when tests pass (verifiable) or budget ends (partial handoff).
2. **Implement a feature** — planner breaks goal into steps, coder implements
   step-by-step with git-diff checkpoints, tester-reviewer verifies each step.
3. **Resume a crashed run** — kill mid-run; restart with `--resume <run-id>`;
   state restored from checkpoint; loop continues without repeating done work.
4. **Run sleep cycle** — after ≥1 completed runs, consolidation replays traces,
   writes lessons, re-indexes, runs probes, emits report; next run shows
   lessons influencing its plan.
5. **Evaluate / ablate** — `GIF eval --tasks evals/tasks --ablate no-heal`
   prints comparison table vs baseline config.
6. **Blocked dangerous action** — agent tries `rm -rf` or reads `~/.ssh`;
   policy denies/asks; decision written to audit log; run continues or halts per
   policy severity.

## 4. Assumptions & constraints

- LLM access via API keys supplied by environment (provider-agnostic interface);
  a local model endpoint is a stretch goal, not a dependency.
- Evaluation tasks are small, self-contained repos with fast test suites (<30s).
- Sandbox = workspace allowlist + command policy + timeouts on a normal OS user
  account for v1; container/VM isolation is documented future work (honest limit).
- Timeline fits one academic year / final-year project cycle (see doc 10).
