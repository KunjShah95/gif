# 10 — Roadmap, Timeline, Risks & Fallback Scopes

## 1. Phased build plan (each phase ends verifiable, not "mostly done")

| Phase | Weeks* | Build | Exit criteria (checkable) |
|-------|--------|-------|---------------------------|
| 0. Walking skeleton | 1 | Interfaces + FakeLLM loop, CLI stub (this repo) | `go build/vet/test ./...` green offline |
| 1. Core loop + native tools | 2–3 | ReAct loop, stop conditions, file/search/test tools, sandbox v1, run store, transcripts | Solves 3 trivial golden tasks with real LLM; kill⇒resume works |
| 2. MCP | 2 | MCP client + coding-tools server (stdio), schema validation | Same tasks via MCP tools; swap server binary without code change |
| 3. Healing L0–L3 | 2 | Retry classification, checkpoints, reflection retries, loop/stall detection | Recovery-rate experiment runs (injected failures) |
| 4. Context + retrieval | 2 | Truncation/compaction/scratchpad; code index + graph-neighbour retrieval | Long task within budget; no-rag ablation delta measured |
| 5. Supervisor–worker + A2A-lite | 2 | Planner/coder/tester roles, briefs/results, Agent Card delegation demo | Multi vs single ablation table filled |
| 6. Sleep cycle + lessons | 1–2 | Consolidation pipeline, report, lessons injection | Before/after sleep demo on repeat-task class (§06.3) |
| 7. Eval hardening + report | 2–3 | Full golden suite, ablations, chaos tests, thesis writing, demo video | Results chapter tables complete; viva demo runs on `--fake` fallback |

\* Weeks assume a typical final-year cadence alongside other modules; compress/expand
proportionately — the *order and exit criteria* matter more than the numbers.

```mermaid
gantt
    title GIF build (indicative)
    dateFormat  YYYY-MM-DD
    section Build
    Walking skeleton      :done, p0, 2026-09-01, 1w
    Core loop + tools     :p1, after p0, 3w
    MCP client + server   :p2, after p1, 2w
    Healing L0-L3         :p3, after p2, 2w
    Context + retrieval   :p4, after p3, 2w
    Supervisor + A2A-lite :p5, after p4, 2w
    Sleep cycle           :p6, after p5, 2w
    Eval + thesis + demo  :p7, after p6, 3w
```

Adjust dates to your semester start; keep ≥20% buffer before submission — writing
and demo rehearsal always overrun.

## 2. Risk register

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| Scope explosion | High | High | Tiering (§01.4); supervisor sign-off on Tier 1; weekly exit-criteria check |
| MCP/A2A Go SDK instability | Medium | Medium | Phase-2 spike: hand-rolled JSON-RPC fallback (thin; doubles as thesis evidence) |
| API cost during evals | Medium | Medium | FakeLLM tests; cheap model for evals; replay mode; per-run budgets |
| Evaluation shows "no improvement" | Medium | Low | Honest null results are findings; failure taxonomy (§09.6) protects the narrative |
| Unsafe demo incident | Low | High | Sandbox + throwaway repo copy + approvals from Phase 1 (§07) |
| Time overrun in writing | High | Medium | Write results chapter skeleton in Phase 3; demo video scripted early |
| Venue network failure at viva | Medium | Medium | `--fake` offline demo revealing full pipeline deterministically |

## 3. Fallback scopes (decide by Phase 3 review, not by hope)

- **Scope A (full):** Tiers 1+2 — MCP, healing, supervisor, sleep cycle, ablations.
- **Scope B (safe):** Tier 1 + healing + MCP; supervisor/sleep as documented designs + partial demos.
- **Scope C (minimum viable thesis):** Core loop + MCP tools + guardrails + eval harness with ablations of healing/compaction only.

Any scope still answers the research question (§01.2) — the evaluation is the contribution, the feature list is not.

## 4. Definition of done (whole project)

Demo runs end-to-end on a fresh machine · `go test ./...` green offline ·
golden-suite results + ≥3 ablations in the report · audit log demo for RAI ·
sleep-cycle before/after demo (or honest Scope-B write-up) · failures classified
and limitations written before examiners ask.
