# 06 — Self-Healing, Self-Improving, Efficiency — and the Bottlenecks They Attack

> **This is the project's centre of gravity.** Read §1 (bottlenecks) as the
> problem chapter, §2–§4 (healing layers) as the solution chapter, §5 as future work.

## 1. Current bottlenecks in coding agents (what actually breaks)

| # | Bottleneck | How it manifests in current agents | GIF mechanism | Metric that proves it |
|---|-----------|--------------------------------------|--------------------|-------------------------|
| B1 | **No memory between runs** | Agent repeats the *same* mistakes on the *same* repo every fresh run; every session starts from zero | Lessons store + sleep-time consolidation (§3) | Success rate on repeat-task class before vs after sleep cycle |
| B2 | **Fragile loop / no recovery** | One tool error, timeout, or test failure kills the run; partial work lost | Layered healing L0–L5 (§2), checkpoints | **Recovery rate**: % of injected-failure runs that still finish |
| B3 | **Context overflow & poisoning** | 200KB stack trace or full-file dumps flood turn 5; quality collapses by turn 30 | Source truncation, compaction, scratchpad files (§05) | Long-task success + tokens/run vs no-compaction ablation |
| B4 | **Looping / stalling** | Same failing command 40×; model doesn't notice it's circling | Hash-based loop detection + stall detection + forced re-plan | Wasted turns eliminated; loop incidents/run |
| B5 | **False completion** | "I've completed the task!" while tests fail | Verifiable stop condition only (checker exit 0) | False-done events = 0 by construction; measure checker-vs-claim gap |
| B6 | **Cost blow-up** | Unbounded turns × strong model × rebuilt context; no budget until invoice | Token/USD budgets, model routing, stable-prefix prompt cache, parallel calls | **Cost per successful task** (headline efficiency metric) |
| B7 | **Tool unreliability** | Flaky test, 429, timeout treated as agent failure (or swallowed silently) | Error classification; harness retries for transient, structured errors for reasoning (§04.4.3) | Transient-failure survival rate |
| B8 | **No resumability** | Crash/kill at turn 48 of 50 loses everything | Checkpoint per mutating call; `--resume` | Work lost per kill = ≤1 tool call (chaos test) |
| B9 | **Unsafe tool access** | Unrestricted shell/fs; prompt-injected repo file → arbitrary execution | Policy engine, sandbox, HITL approvals, audit log (§07) | Red-team cases blocked; zero out-of-workspace writes |
| B10 | **Retrieval absence / wrong-context** | Agent greps blindly, edits wrong file, misses callers of a function | Code graph + symbol index + cited retrieval (§08) | Tasks solved with/without RAG (ablation); wrong-file edit rate |
| B11 | **Multi-agent error compounding** | Worker hallucinates → supervisor trusts → tester rubber-stamps; coordination overhead > benefit at small scale | Evidence-based handoff (diff + test output, not claims); ablation may *disprove* multi-agent value honestly | Single vs multi-agent success/cost delta |
| B12 | **Unmeasurable** | Single demo runs, no baseline, "it worked once"; regressions invisible | Golden tasks, transcripts, replay, ablations (§09) | Regression detection on every harness change |
| B13 | **No offline improvement** | All learning must happen live inside a run, burning tokens | Sleep-time consolidation: replay traces offline, cheap model, zero user waiting (§3) | Lessons reused count; improvement per sleep cycle |
| B14 | **Eval non-determinism** | Same task passes/fails randomly; results cherry-picked | Verifiable checkers; success over k runs; fake-LLM deterministic unit tests | Variance reported, not hidden |

**Thesis sentence this table buys you:** *"Current coding agents fail less from
weak models than from fragile harnesses — no memory, no recovery, no budgets,
no verification. GIF tests whether harness-level healing fixes that."*

## 2. Self-healing: five layers (cheapest first — escalate only on failure)

```
L0  Harness retry        transient 429/timeout/flake → backoff+jitter ≤3, NO model turn spent
        │ still failing
L1  In-loop recovery     structured tool error (+hint) → model self-corrects next turn
        │ test still failing after K attempts
L2  Reflection + retry   critic pass diagnoses → revised plan/step (≤3 reflections per step)
        │ repeated failure / loop detected
L3  Checkpoint restore   roll workspace back to last good checkpoint, re-plan from there
        │ strategy itself is wrong
L4  Strategy switch      supervisor re-plans: different files, different approach, or route to worker/human
        │ fatal / budget / policy
L5  Graceful escalation  PARTIAL handoff note: done ✓ / remaining / blocker — never silent death
```

Rules: (a) spend model turns only on errors requiring *reasoning*; (b) every heal
action is logged as a `heal` event in the run store — healing is auditable, not magic;
(c) healing is ablatable (`--ablate no-heal`) so its contribution is *measured*, B2/B7.

**Checkpoint mechanics:** before each mutating tool call, snapshot = `git stash -u`
(or commit to a scratch branch) + checkpoint row `(run_id, seq, git_ref)`.
Restore = checkout that ref. Cost is milliseconds; benefit is B8 solved.

## 3. Sleep-time healing (consolidation cycle) — the novel part

Run between tasks / on a schedule (`GIF sleep`), analogous to memory
consolidation in sleep and to sleep-time-compute ideas: expensive reflection
happens *offline*, so live runs stay cheap and fast.

```
SLEEP CYCLE
1. REPLAY    read recent run traces from store (no LLM calls yet)
2. EXTRACT   cheap model: per failed step → lesson {pattern, context, fix, evidence}
             e.g. "go test ./... times out on this repo → use -short / target pkg"
3. CONSOLIDATE  dedupe/merge lessons; increment uses/successes; prune lessons
             contradicted by ≥2 later failures; cap store size (keep highest-value)
4. RE-INDEX  refresh code_index for changed files; rebuild import graph
5. PROBE     run 3–5 cheap self-test tasks (fake/cheap model); log probe results
6. REPORT    consolidation report: lessons added/pruned, index stats, probe deltas
             → next live run injects top relevant lessons into planning context
```

What sleep healing does **not** do: modify model weights, rewrite code, or change
prompts silently. Any prompt/skill change it proposes is a logged, reversible diff
a human (or the eval harness) approves. That boundary is what makes it RAI-safe (§07).

**How you prove it works (examiner bait — do this):** pick a task class the agent
fails on run 1 (e.g. repo-specific test-command quirk). Run sleep cycle. Re-run task.
Show trace diff: lesson injected → different first action → pass. Repeat ×5 tasks,
report before/after success. That single demo is your strongest viva moment.

## 4. Self-improving — honest scope

| Level | Mechanism | In scope? |
|-------|-----------|-----------|
| Scaffold | Lessons memory (§3), reflection, scratchpad continuity | ✅ Core |
| Scaffold+ | Eval-driven prompt tweaks (human-approved diffs from failure clusters) | ✅ Tier 2 |
| Tool growth | Agent proposes a new tool/note; sandbox-tested; human approves | ⚠️ Stretch, document only |
| Weights | Fine-tuning / RL on own traces | ❌ Out of scope — name it as future work with data you'd need |

## 5. Efficiency levers (each measurable, B6)

1. **Budgets everywhere** — max turns/tokens/USD per run; cost-per-success headline metric.
2. **Model routing** — cheap model for summarise/classify/extract (high volume), strong for plan/code/critique.
3. **Prompt-cache-friendly prefixes** — stable system+tools prefix; append-only messages.
4. **Parallel tool calls** — independent reads/searches batched in one turn (goroutines).
5. **Context diet** — truncation + compaction + retrieval packs with token caps (§05, §08).
6. **Caching** — embeddings/index by file hash; memoised tool results within a run; transcript replay instead of re-paying for evals.
7. **Early exit** — verified stop the moment checker passes; no victory-lap turns.

## 6. What healing cannot fix (state this in the report — examiners probe exactly here)

- A model that lacks the capability for the task (healing retries a wrong strategy
  more reliably; L4 strategy-switch + L5 escalation are the honest answers).
- Ambiguous/wrong task specifications (garbage brief → healed garbage).
- Anything requiring network/credentials the sandbox correctly denies.
- Non-determinism itself — healing raises success *rate*; it never promises certainty.
