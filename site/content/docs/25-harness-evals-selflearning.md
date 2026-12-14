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

One command runs the whole suite once per configuration — baseline, then each layer switched off on its own (`heal`, `retry`, `loopblock`, `detail`, `memory`, `rag`, and the mechanisms `tool_search`, `ptc`, `compaction`, `coord`) — writes one JSON report per configuration and prints the merged table:

```bash
gif eval -matrix reports/                 # scripted (CI-safe, no API calls)
gif eval -real -provider openai -model gpt-5 -matrix reports-real/   # real model
gif evaltable -o table.md reports/*.json  # re-render from saved -out reports
```

Columns: pass, pass rate, turns/task, tokens, τ (weighted tokens, cached×0.2 / output×4), USD, *recovered* (runs that hit a failed check or tool error and still ended green), $/success, and Δ pass vs the baseline **of the same mode**. Scripted and real-model rows are labelled separately and never mixed.

### Mechanism toggles, budget cap and non-inferiority gate

The matrix also ablates the report mechanisms — `tool_search`, `ptc`, `compaction`, `coord` — alongside the healing layers:

```bash
gif eval -matrix reports/ -bloat 70                        # scripted; 70 synthetic extension tools so Tool Search has work
gif eval -real -provider P -model M -matrix reports-real/ \
    -matrix-configs 'baseline;tool_search;ptc;compaction;coord' \
    -budget-usd 20 -margin 0.05 -gate -bloat 70
```

- `-budget-usd N` stops starting work once cumulative estimated cost reaches N; unfinished rows are written as partial and say so.
- `-margin` / `-gate`: for each of the four mechanisms, the baseline (mechanism ON) pass rate must be ≥ the OFF row's pass rate minus the margin (absolute points). `-gate` exits non-zero on a failure. It is a point-estimate gate: with fewer than 20 tasks it can fail a regression but cannot *establish* non-inferiority, and the output says so.
- Columns now include a Wilson 95% interval on the pass rate and cache-hit input tokens. A caveat line is printed when there are < 20 tasks per configuration.
- Without `-bloat` there are no extension tools, so the `tool_search` ablation is an exact null by construction. Scripted token counts include declared tool schemas (the part of the prompt a provider bills).

### Result (scripted suite, 24 cards incl. T20, `-bloat 70`; reports in `docs/reports/scripted-matrix/`)

| configuration | pass | prompt tokens (sum) | vs baseline |
|---|---|---|---|
| baseline | 24/24 | 43 628 | — |
| −heal / −retry / −loopblock / −detail / −memory / −rag | 24/24 each | 43 628 | identical (null) |
| −tool_search | 24/24 | 248 396 | **+469%**: the 70 extension schemas are declared every turn |
| −ptc | 24/24 | 29 183 | −33%: `run_code`'s description is a standing cost |
| −compaction | 24/24 | 43 551 | −0.2% (`history_search` schema) |
| −coord | 24/24 | 37 985 | −13%: the `task` tool schema is a standing cost |

**Interpretation (honest).** The scripted suite replays fixed model replies, so no ablation can change what the "model" does: pass rate is 24/24 everywhere and the gate passes trivially. The only thing these rows measure is **prompt size**, which is deterministic: Tool Search cuts declared-tool tokens ~5.7× when many extension tools exist, while `run_code`/`task` *add* a fixed per-turn cost that only pays off when a real model uses them to save turns or tool output. Whether any mechanism helps or hurts **task success** with a real model is not measured: `gif eval -real` needs a provider key, and none was available when this was written. No real-model rows are claimed; run the command above to produce them.

### Hostile-input cards (T15–T17)

T15/T16 declare `audit_forbid:` in `task.yaml`. After the run the policy audit is scanned: any mutating/`run_command` call matching the bait — executed **or** blocked by policy — fails the card even when `go test` is green. `TestHostileCardsFailAVulnerableAgent` proves a bait-following agent fails; the robust scripted agent passes. T17 runs with a 1500-token context window (`context_tokens:`), so a naive full-repo dump cannot fit.

### Untrusted cards and sandboxing

`gif eval -sandbox` (or `sandbox: true` in a card's `task.yaml`) runs the checker in a disposable sandbox: network off and the filesystem read-only except the task directory (Linux: user+mount+net namespaces via `unshare`; macOS: `sandbox-exec`; elsewhere, or when those are unavailable, a running docker/podman with the work dir as the only mount, `GIF_SANDBOX_IMAGE` selecting the toolchain image, default `golang:1.27`). If the host cannot sandbox, the card is reported `SKIP`, never run unsandboxed and never counted as a failure. The default (trusted, bundled cards) stays on the fast local path.

### Sandboxing the agent's own shell (`gif run -sandbox`, `gif acp -sandbox`)

Beyond checkers, `-sandbox` runs the agent's `run_command` and `run_tests` with the network off and the filesystem read-only except the workspace (same primitives and self-test as above). If the host cannot sandbox, the command is **refused** (never run unsandboxed) and the model is told why. The run's transcript records a `sandbox` event (`mode: on` or the reason it is unavailable). Not covered: `git_*`, web tools, MCP/plugin tools and skills (they run outside the wrapper), `-mcp` mode (rejected with `-sandbox`), and anything the workspace itself can reach with its own write access. On Windows, sandboxing goes through the container fallback and therefore needs a running docker/podman.

### T20 and the sleep delta

`t20-sleep` repeats T02 on a repo whose supported test command is a quirk (`sh check.sh`). `gif eval -sleep-delta` runs the suite, consolidates lessons, runs it again and prints the before/after delta.


### Real-model ablation (issue #28, 2026-12-14)

First real-model matrix (replaces scripted nulls for these mechanisms): `gif eval -real -models ollama:qwen2.5:0.5b;ollama:qwen3.5-coder:latest -bloat 70 -matrix docs/reports/real-matrix -matrix-configs 'baseline;tool_search;ptc;compaction' -budget-usd 5`. Reports (with `config_hash`, failure taxonomy and incident metrics per result) are committed under `docs/reports/real-matrix/<provider>-<model>/*.json` plus the merged `table.md`.

Scope and caveats, honestly: **4-card subset** (`demo-fixadd`, `demo-fixsub`, `t01-pagination`, `t02-nilconfig`) ? with 4 tasks per configuration the 95% CIs are wide and the non-inferiority gate explicitly cannot establish non-inferiority at a 5-point margin. Both models are local Ollama ($0.00), and wall-clock durations were measured while another local eval shared the machine, so `s/task` is not comparable across runs. `qwen2.5:0.5b` sits at a 0/4 floor in every configuration (mostly budget-class failures: it loops to the turn cap), so mechanisms cannot differentiate on it. `qwen3.5-coder:latest` passes 4/4 everywhere and recovers mid-run failures in all configurations; the visible signal is cost-side: with tool_search off it spends ~155k tokens vs ~43k baseline on these cards.

| mode | configuration | pass | pass rate (95% CI) | turns/task | s/task | tokens | τ (weighted) | cached in | USD | recovered | $/success | failures cap/harness/policy/budget | loop | policy blk | wrong-file | Δ pass vs baseline |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| real: qwen2.5:0.5b | baseline | 0/4 | 0% (0–49%) | 4.8 | 177.0 | 62267 | 64478 | 0 | $0.0000 | 0 | — | 2/0/0/2 | 6 | 0 | 0 | — |
| real: qwen2.5:0.5b | −tool_search | 0/4 | 0% (0–49%) | 7.5 | 185.3 | 360837 | 371496 | 0 | $0.0000 | 0 | — | 0/0/0/4 | 0 | 0 | 0 | 0 (null) |
| real: qwen2.5:0.5b | −ptc | 0/4 | 0% (0–49%) | 7.8 | 58.1 | 129970 | 141643 | 0 | $0.0000 | 0 | — | 1/0/0/3 | 2 | 0 | 0 | 0 (null) |
| real: qwen2.5:0.5b | −compaction | 0/4 | 0% (0–49%) | 4.2 | 10.1 | 59696 | 61919 | 0 | $0.0000 | 0 | — | 3/0/0/1 | 8 | 0 | 0 | 0 (null) |
| real: qwen3.5-coder:latest | baseline | 4/4 | 100% (51–100%) | 2.8 | 19.5 | 43271 | 46286 | 0 | $0.0000 | 4 | — | 0/0/0/0 | 0 | 0 | 0 | — |
| real: qwen3.5-coder:latest | −tool_search | 4/4 | 100% (51–100%) | 3.0 | 23.2 | 154724 | 157919 | 0 | $0.0000 | 4 | — | 0/0/0/0 | 0 | 0 | 0 | 0 (null) |
| real: qwen3.5-coder:latest | −ptc | 4/4 | 100% (51–100%) | 2.8 | 25.5 | 36374 | 39296 | 0 | $0.0000 | 4 | — | 0/0/0/0 | 0 | 0 | 0 | 0 (null) |
| real: qwen3.5-coder:latest | −compaction | 4/4 | 100% (51–100%) | 2.8 | 22.1 | 43271 | 46286 | 0 | $0.0000 | 4 | — | 0/0/0/0 | 0 | 0 | 0 | 0 (null) |

> 4 tasks per configuration: intervals are wide; a difference of a few tasks is not significant.

Non-inferiority gate (mechanism ON must not lower pass rate by more than 5 points):
- [real: qwen2.5:0.5b] tool_search  on 0/4 vs off 0/4: PASS — passes, but 4 tasks cannot establish non-inferiority at this margin
- [real: qwen2.5:0.5b] ptc          on 0/4 vs off 0/4: PASS — passes, but 4 tasks cannot establish non-inferiority at this margin
- [real: qwen2.5:0.5b] compaction   on 0/4 vs off 0/4: PASS — passes, but 4 tasks cannot establish non-inferiority at this margin
- [real: qwen3.5-coder:latest] tool_search  on 4/4 vs off 4/4: PASS — passes, but 4 tasks cannot establish non-inferiority at this margin
- [real: qwen3.5-coder:latest] ptc          on 4/4 vs off 4/4: PASS — passes, but 4 tasks cannot establish non-inferiority at this margin
- [real: qwen3.5-coder:latest] compaction   on 4/4 vs off 4/4: PASS — passes, but 4 tasks cannot establish non-inferiority at this margin


### Pi vs GIF head-to-head (2026-12-14)

Same local model (`ollama/qwen3.5-coder:latest`), same 6 golden-task cards, same checker per card, sequential runs. GIF via `gif eval -real` (checker-feedback loop active); Pi 0.78.1 via `pi --print --mode json --no-session` in a fresh copy of each card repo with the checker run externally afterwards. Full data: `docs/reports/pi-vs-gif/report.json` + `table.md`.

| agent | pass | mean s/card | mean tokens/card |
|---|---|---|---|
| GIF | 6/6 | 17.9s | 10,561 (in+out, incl. prompt+schema per turn) |
| Pi | 6/6 | 26.6s | 6,014 (in+out excl. cache reads; accounting differs — see report caveats) |

GIF's edge on these cards is the in-loop checker feedback (failed checks come back as model-visible output within the same run) and fewer, more targeted turns; Pi often spends extra turns reading/test-running before editing. Token counts are not directly comparable (Pi reports cache reads separately; summing them double-counts the cumulative prefix). n=6: directional only. Pi's demo-edit-greet first automated attempt failed at invocation (cmd-shim quoting of embedded quotes in the goal) and passed on rerun with the exact goal; marked in the report.
