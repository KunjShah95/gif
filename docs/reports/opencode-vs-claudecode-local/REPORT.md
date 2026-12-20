# Local-model benchmarking: GIF vs OpenCode vs Claude Code (2026-12-20)

## Scope
Same 6 golden-task cards used in `docs/reports/pi-vs-gif/` for comparability:
`demo-fixadd, demo-fixsub, demo-add-file, demo-edit-greet, t01-pagination, t02-nilconfig`.

Local model: `ollama/qwen3.5-coder:latest` (6.6 GB, local Ollama). Machine: Windows, Go 1.27.4.

## Final results (completed)

### GIF (real eval, checker-feedback loop) — BASELINE PASS 6/6

Source: `docs/reports/opencode-vs-claudecode-local/gif-qwen3.5-coder.json`

| card | pass | turns | tokens_in | tokens_out | tau | duration_s | recovered | policy_blocks | loop_incidents |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| demo-add-file | PASS | 3 | 14859 | 251 | 15863 | 82.7 | yes | 0 | 0 |
| demo-edit-greet | PASS | 3 | 14800 | 253 | 15812 | 26.3 | yes | 0 | 0 |
| demo-fixadd | PASS | 3 | 14734 | 247 | 15722 | 20.3 | yes | 1 | 0 |
| demo-fixsub | PASS | 3 | 14801 | 270 | 15881 | 18.5 | yes | 0 | 0 |
| t01-pagination | PASS | 2 | 9876 | 169 | 10552 | 181.5 | yes | 0 | 0 |
| t02-nilconfig | PASS | 3 | 14945 | 240 | 15905 | 51.1 | yes | 1 | 0 |
| **total/avg** | **6/6 (100%)** | **2.8 avg** | **84015** | **1430** | **89735** | **63.4s avg** | **6** | **2** | **0** |

Notes: all 6 were "recovered" (checker/tool error mid-run, then green) — GIF's checker-feedback loop did real work. `t01-pagination` is a latency outlier (181.5s for 2 turns) worth investigating (model/server stall, not turn count). Cache hits = 0, prefix_changes = 0.

### OpenCode (v2.6.4) — smoke run (demo-fixadd) — NOT A FAIR PASS

Command:
```powershell
opencode run --format json --model ollama/qwen3.5-coder:latest --auto "Fix Add in add.go so that it returns the sum of its two arguments. All tests must pass. Run the tests to confirm."
```

Observed: the model emitted a text plan containing a bash snippet but made **no tool calls**; `step_finish reason=stop`, tokens in/out 16386/159. `add.go` unchanged; `go test ./...` still fails (`Add(1,2)=-1 want 3`).

Verdict: **BLOCKED (tool-calling did not trigger)** under this local-model invocation. Not counted as a capability fail for OpenCode; it is an invocation/model-compatibility issue to resolve before a fair run.

### Claude Code (v2.1.352) — smoke run (demo-fixadd) — NOT A FAIR PASS

Command (Ollama Anthropic-compatible endpoint):
```powershell
$env:ANTHROPIC_BASE_URL="http://localhost:11434"; $env:ANTHROPIC_API_KEY="ollama"
claude -p --dangerously-skip-permissions --output-format json --model qwen3.5-coder:latest "Fix Add in add.go..."
```

Observed: `num_turns=3`, `is_error=false`, result was the correct diagnosis/fix as text, but **no file edit applied**; `add.go` unchanged; `go test ./...` still fails.

Verdict: **BLOCKED (edit not applied)** under this local-model invocation. Needs a tool-capable local setup (model+endpoint that supports Claude Code tool use) before a fair run.

## In-progress expansion
- `gif-qwen3.5-coder-12cards.json/log` — running: expands to 12 cards (+t03-date-range,t04-swallowed-error,t05-race,t06-chunk,t07-lru,t08-kv-config) on the same model. Use this as the stronger GIF baseline once complete.

## How to work on more improvements

### 1) Make the cross-agent benchmark fair (highest priority)
- **OpenCode + local ollama:** confirm tool-calling works for `qwen3.5-coder:latest` in opencode (check opencode provider config for ollama tool-call format; try `--format default` vs `json`; try a model known to tool-call in opencode, e.g. another local coding model). Re-run smoke until the agent actually edits files.
- **Claude Code + local ollama:** verify Anthropic-compatible tool-use support on the chosen model/endpoint; alternatively benchmark Claude Code against its native models separately and label as non-local (different comparison).
- **Normalize method:** same cards, same checker, fresh repo copy per run, record pass/duration/turns/tokens/tool-calls. Use `scripts/bench-local-agents.ps1` as the runner skeleton.

### 2) Strengthen the eval signal
- Run the 12-card (then full golden) set for GIF across >=2 local models (qwen3.5-coder, ornith-1.5:9b, bonsai-2:9b) to see model sensitivity.
- Use `-repeat 3 -fail-flaky` for real-model stability (pass@1/pass@k/flaky) once the card set is chosen.
- Keep held-out cards out of lesson learning (`-split heldout` / existing split rules) so scores aren't contaminated.
- Add a small "local-agent" matrix report (gif/opencode/claude-code rows) mirroring `docs/reports/pi-vs-gif/table.md`.

### 3) GIF-specific improvements suggested by this run
- **Investigate `t01-pagination` 181.5s / 2-turn outlier** (profile: model latency vs tool/checker latency; confirm no hidden retry loop).
- **"Recovered=6/6" on easy cards:** means every card hit at least one mid-run failure before passing — inspect transcripts for avoidable first-attempt errors (wrong command, policy block on demo-fixadd/t02-nilconfig) to reduce turns/time.
- **Policy blocks (2):** review which actions were blocked on demo-fixadd/t02-nilconfig; ensure blocks are legitimate and error messages are actionable for the model.
- **Cache/prefix stability:** cached_in_tokens=0 across runs (local ollama path) — confirm prompt caching support/measurement; stable prefix is already good (prefix_changes=0).
- **Add OpenCode/Claude Code as external-agent baselines** in reports once invocations are fair, like the existing pi-vs-gif report.

### 4) Reporting hygiene
- Separate harness-measured GIF runs (`gif eval -real`, checker feedback active) from external-agent runs (checker external/manual) — label clearly, as pi-vs-gif does.
- Record model name, version, command, date, machine, and caveats per report.
- Don't claim statistical significance at n=6; treat as directional until repeated.

## Expanded final results (12 cards, completed)

Source: `docs/reports/opencode-vs-claudecode-local/gif-qwen3.5-coder-12cards.json`

| card | pass | status | turns | duration_s | recovered | policy_blocks | loop_incidents |
|---|---:|---|---:|---:|---:|---:|---:|
| demo-add-file | PASS | done | 3 | 26.1 | yes | 0 | 0 |
| demo-edit-greet | PASS | done | 3 | 16.7 | yes | 0 | 0 |
| demo-fixadd | PASS | done | 3 | 15.8 | yes | 1 | 0 |
| demo-fixsub | PASS | done | 3 | 16.0 | yes | 0 | 0 |
| t01-pagination | PASS | done | 2 | 12.5 | yes | 0 | 0 |
| t02-nilconfig | PASS | done | 3 | 18.2 | yes | 1 | 0 |
| t03-date-range | PASS | done | 5 | 26.2 | yes | 1 | 0 |
| t04-swallowed-error | PASS | done | 7 | 33.4 | yes | 3 | 0 |
| t05-race | **FAIL** | partial | 12 | 38.3 | - | 0 | 0 |
| t06-chunk | PASS | done | 3 | 24.7 | yes | 1 | 0 |
| t07-lru | **FAIL** | partial | 10 | 600.0 | - | 0 | 0 |
| t08-kv-config | PASS | done | 3 | 30.5 | yes | 1 | 0 |
| **total** | **10/12 (83.3%)** | - | avg 4.8 | wall 858.4s (avg 71.5s) | 10 | 8 | 0 |

Aggregate: tokens 316714 (in 306083 / out 10631), tau 348607, recovered 10, failed 2 (both `partial` = budget/turn ceiling), skipped 0.

### Failure notes
- **t05-race (FAIL, partial, 12 turns, 38s): ENVIRONMENT-INVALID on this machine (not a model failure). Checker is `go test -race ./...` but `CGO_ENABLED=0`; Go reports `-race requires cgo`. The card should be treated as SKIP/invalid here; re-run on a CGO-enabled toolchain for a real signal.
- **t07-lru (FAIL, partial, 10 turns, 600s):** hit the max-turn/time ceiling; long stall (600s) suggests the model loop struggled with LRU semantics/edge cases. High-value debugging target.

### Variance note
- `t01-pagination` took 181.5s in the 6-card run vs 12.5s in the 12-card run (same model/card) — confirms n=1 runs are noisy; use `-repeat` for stable numbers.


## Additional model baseline (6 cards, completed)

**GIF + `ollama/ornith-1.5:9b`** (`docs/reports/opencode-vs-claudecode-local/gif-ornith-1.5-9b-6cards.json`)

| metric | value |
|---|---:|
| pass | 6/6 (100%) |
| wall / avg | 150.0s / 25.0s |
| turns (avg) | 2.7 |
| tokens | 95681 (in 94390 / out 1291) |
| tau | 99554 |
| recovered | 6 |
| policy_blocks / loop_incidents | 0 / 0 |

Per-card: demo-add-file PASS (3 turns, 36.1s), demo-edit-greet PASS (3, 29.2s), demo-fixadd PASS (2, 29.0s), demo-fixsub PASS (4, 25.8s), t01-pagination PASS (2, 15.2s), t02-nilconfig PASS (2, 14.8s).

Comparison (6 cards, GIF real eval): qwen3.5-coder:latest = 6/6, avg 63.4s (noisy; had 181.5s t01 outlier), tau 89735. ornith-1.5:9b = 6/6, avg 25.0s, tau 99554. Both solve the easy set; differentiation needs the harder 12+ card set.

## OpenCode vs GIF (6 cards, local `ornith-1.5:9b`, fair run)

Source: `docs/reports/opencode-vs-claudecode-local/opencode-ornith-1.5-9b-6cards.json`

| card | GIF (real eval, checker-feedback loop) | OpenCode (`opencode run --auto`, checker external) |
|---|---:|---:|
| demo-fixadd | PASS 29.0s (2 turns) | PASS 54.6s |
| demo-fixsub | PASS 25.8s (4 turns) | PASS 38.7s |
| demo-add-file | PASS 36.1s (3 turns) | PASS 52.4s |
| demo-edit-greet | PASS 29.2s (3 turns) | PASS 40.7s |
| t01-pagination | PASS 15.2s (2 turns) | PASS 71.8s |
| t02-nilconfig | PASS 14.8s (2 turns) | PASS 90.5s |
| **total** | **6/6, avg 25.0s, tau 99554** | **6/6, avg 58.1s** |

Method caveat (important): GIF runs via `gif eval -real` with in-loop checker feedback (the harness under test). OpenCode runs as an external agent (`opencode run --model ollama/ornith-1.5:9b --auto`) with checker run after the agent exits — same pattern as the pi-vs-gif report. Token accounting not normalized for OpenCode in this run (duration/pass is the primary comparable signal). n=6, directional only.

Claude Code: not yet fairly benchmarked on local models (local Ollama Anthropic-compat smoke produced a text answer but no file edit; needs a tool-capable local setup or a labeled native-model run).
