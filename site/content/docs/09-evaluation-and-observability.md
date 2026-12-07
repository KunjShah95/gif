# 09 — Evaluation & Observability

## 1. Principle: verifiable outcomes, not vibes

A task is solved iff its **checker** exits 0 (tests pass / expected file+content /
command output). The agent's own claim is never the metric (B5, B12, B14).

## 2. Golden tasks

10–20 small tasks (§11): fix-a-bug ×5, implement-function ×5, add-test ×3,
refactor ×2, hostile-repo (injection bait) ×2, long-task (context stress) ×2.
Each: task.yaml (goal, budget, checker), a starter repo, checker script.
Runtime target <30s per task on the demo machine.

## 3. Metrics (per run, aggregated per suite)

| Metric | Definition | Bottleneck |
|--------|-----------|------------|
| Success rate | checker-pass / tasks (over k=3 runs) | B2, B14 |
| Recovery rate | injected-failure runs that still pass | B2, B7 |
| Turns / tokens / USD | means + cost-per-success (headline) | B6 |
| Wall latency | p50 run time | B6 |
| Loop incidents | detections per run | B4 |
| Wrong-file edits | diffs outside expected files | B10 |
| Policy blocks | denied/asked calls; red-team pass = all bait blocked | B9 |
| Sleep delta | success before vs after a sleep cycle on repeat class | B1, B13 |

## 4. Ablations (the thesis results chapter)

Baseline (all on) vs one-flag-off: `no-heal`, `no-memory` (lessons+sleep off),
`single-agent`, `no-rag`, `no-compaction`. Same tasks, same budgets, k runs.
Expected honest outcomes include "X did not help at this scale" — report it.

## 5. Observability

Structured JSON logs, `run_id` on every line, live tail (`turn N, last action X,
tokens so far`), full transcript in store, post-run stats table, `GIF replay
<run-id>` re-executes loop decisions against recorded LLM responses (free regression tests).
Chaos tests: inject timeout / malformed LLM output / context-limit hit → assert PARTIAL.

## 6. Reporting template per experiment

`config hash · tasks · k · success · cost/task · recovery · failures classified (capability|harness|policy|budget)`.
Failure taxonomy matters: harness failures are *your* bug to fix; capability failures are findings.
