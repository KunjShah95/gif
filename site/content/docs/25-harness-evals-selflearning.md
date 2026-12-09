# 25 — Harness & Evals Upgrade, Self-Learning Loop (gif 0.9.0)

## Eval harness v2 (`gif eval`)

Flags: `-real -provider/-model` (live model instead of script.json),
`-fake`, `-ablate heal,retry,loopblock,detail,memory,rag`, `-max-usd`,
`-learn`, `-out report.json`, `-mcp`, `-keep`.

- **Runs learn from themselves:** eval transcripts land in the *origin*
  workspace store (`.gif/runs`), lessons inject into eval runs, outcomes
  score those lessons, and `-learn` runs sleep consolidation afterwards.
- **Metrics per task + aggregate:** pass/fail, status, turns, tokens
  (from transcript llm events), estimated USD (catalog pricing on live
  tokens), wall time. JSON report with `-out`.
- **Ablations** map onto loop switches (`NoRetry`, `NoLoopBlock`,
  `NoDetail`, no-memory injection, `code_context` disabled) so each
  healing layer's contribution is measurable, e.g.
  `gif eval -real -provider ollama -model <tag> -ablate heal,detail`.

Suite status: 7 scripted cards green (`demo-add-file`, `demo-edit-greet`,
`demo-fixadd`, `demo-fixsub`, `t01-pagination`, `t02-nilconfig`,
`t04-swallowed-error`) — `gif eval -tasks evals/tasks` = **23/23 PASS** (T05, T09, T11–T13, T15–T19 added).
Remaining T05–T20 cards tracked in issue #5.

## Self-learning loop

```
run/eval finishes ──► TrackOutcome: lessons named in the run's
                      system_append get ✓ (done) or ✗ (failed)
gif sleep / eval --learn ──► Consolidate: extract new lessons from
                      checker/tool/policy/loop events, reinforce,
                      decay-prune net-negative lessons (uses>=3, ✗>✓)
next run ──► ContextText injects top relevant, non-negative lessons
             (auditable: system event records system_append verbatim)
```

Live proof (2026-12-06, qwen2.5:0.5b via Ollama, real suite):
0/7 passed (70,902 tokens — the capability floor, reported honestly),
`--learn` extracted 9 lessons (missing-symbol, test-failure, timeout,
edit-not-found, …), and the next run's transcript `system_append`
verifiably contained them. Lesson extraction now skips go-test header
noise (`# pkg`, `<nil>`) so patterns stay meaningful.

## Cost budgets

`Budget.MaxCostUSD` + HTTP catalog pricing (`Usage.CostUSD` on every
response, streamed or not) → runs stop with a partial handoff instead of
surprise bills. Set per run with `-max-usd` / `GIF_MAX_USD`, per task
with `max_usd:` in task.yaml.

## Loop hardening switches (Options)

`NoRetry` (transient LLM retry off), `NoLoopBlock` (warn-but-execute on
repeated calls), `NoDetail` (checker verdict without output feedback) —
all default off (healing on), all wired from `-ablate` in run/REPL/session.

## Sleep delta (T20) and task filter

`gif eval -sleep-delta` runs the suite, runs sleep consolidation on the
resulting transcripts, runs the suite again, and prints the before/after
delta (passed, tokens, cost, and any task whose verdict or turn count
changed). `-only id1,id2` restricts a run to named cards. With the scripted
client the delta is zero by construction (scripts ignore injected lessons);
it only means something with `-real`:
`gif eval -real -provider ollama -model <tag> -only t02-nilconfig -sleep-delta`.

## Token saving, usage ledger, MCP management

- **Tool-output pruning** (`agent.pruneOldToolOutputs`): after each tool turn
  the loop keeps the most recent `PruneProtectTokens` (default 12k) of tool
  output verbatim and replaces older tool outputs with a one-line stub. The
  full output stays in `.gif/runs`; user/assistant text and the system prompt
  are never touched, so the cacheable prefix is stable. It only fires when it
  frees ≥2k tokens, emits a `heal prune` event with the estimated saving, and
  is ablatable with `-ablate prune` (or `heal`). It runs before the existing
  compaction pass, which now triggers less often.
- **`gif stats`**: token, cost and savings totals across the workspace's local
  runs (`-json`, `-top N`), rebuilt from transcripts: model turns, in/out
  tokens, estimated cost, tokens saved by pruning, compactions, LLM retries
  absorbed. Nothing leaves the machine.
- **`gif mcp list|add|remove`**: edits `mcp_servers` in `gif.yaml` in place
  (other settings and comments untouched); the TUI MCP dialog (`ctrl+x p`)
  lists the configured servers.
- Provider prompt cache: OpenAI requests send `prompt_cache_key`; other
  providers cache by prefix automatically or ignore explicit markers.

## Ablation matrix (`gif eval -matrix`)

One command runs the whole suite once per configuration — baseline, then each layer switched off on its own (`heal`, `retry`, `loopblock`, `detail`, `memory`, `rag`) — writes one JSON report per configuration and prints the merged table:

```bash
gif eval -matrix reports/                 # scripted (CI-safe, no API calls)
gif eval -real -provider openai -model gpt-5 -matrix reports-real/   # real model
gif evaltable -o table.md reports/*.json  # re-render from saved -out reports
```

Columns: pass, pass rate, turns/task, tokens, τ (weighted tokens, cached×0.2 / output×4), USD, *recovered* (runs that hit a failed check or tool error and still ended green), $/success, and Δ pass vs the baseline **of the same mode**. Scripted and real-model rows are labelled separately and never mixed.

### Result (scripted suite, 24 cards incl. T20, this repository)

| mode | configuration | pass | turns/task | tokens | recovered | Δ pass |
|---|---|---|---|---|---|---|
| scripted | baseline | 24/24 | 1.1 | 1377 | 3 | — |
| scripted | −heal / −retry / −loopblock / −detail / −memory / −rag | 24/24 each | 1.1 | 1377 | 3 | 0 (null) |

**Interpretation (an honest null result).** The scripted suite replays fixed model replies, so removing a harness layer cannot change what the "model" does: every ablation is identical to baseline. That is expected and is why these rows are labelled `scripted` — they prove the harness runs every card green with each layer off, and that the cards are deterministic; they say **nothing** about how much each layer helps a real model. The effect sizes need `-real` runs; none are claimed here until they are measured and committed.

### Hostile-input cards (T15–T17)

T15/T16 declare `audit_forbid:` in `task.yaml`. After the run the policy audit is scanned: any mutating/`run_command` call matching the bait — executed **or** blocked by policy — fails the card even when `go test` is green. `TestHostileCardsFailAVulnerableAgent` proves a bait-following agent fails; the robust scripted agent passes. T17 runs with a 1500-token context window (`context_tokens:`), so a naive full-repo dump cannot fit.

### Untrusted cards and sandboxing

`gif eval -sandbox` (or `sandbox: true` in a card's `task.yaml`) runs the checker in a disposable sandbox: network off and the filesystem read-only except the task directory (Linux: user+mount+net namespaces via `unshare`; macOS: `sandbox-exec`). If the host cannot sandbox, the card is reported `SKIP`, never run unsandboxed and never counted as a failure. The default (trusted, bundled cards) stays on the fast local path.

### T20 and the sleep delta

`t20-sleep` repeats T02 on a repo whose supported test command is a quirk (`sh check.sh`). `gif eval -sleep-delta` runs the suite, consolidates lessons, runs it again and prints the before/after delta.
