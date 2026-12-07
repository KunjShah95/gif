# 05 — Agent Loop, Patterns & Context Engineering

## 1. The canonical loop (start here, complicate only when forced)

```
messages = [system_prompt, task, lessons_context]
while turns < MAX_TURNS and tokens < BUDGET:
    resp = LLM(messages, tools)                 # parallel calls allowed per turn
    if resp.tool_calls is empty:
        if verify(task): DONE
        else: inject "not verified: <checker output>" and continue (bounded)
    for call in resp.tool_calls:                # independent calls run concurrently
        decision = policy.Check(call)
        result   = execute_sandboxed(call)      # or denial/error as a tool result
        messages += result
    observe(messages)                           # truncate, loop-detect, maybe compact
return PARTIAL(handoff_note(messages))          # never fail silently
```

Most production agents are this loop + good tools + good context discipline.
Graphs/planners/committees are added only when this demonstrably fails (below).

## 2. Stop conditions (the #1 failure source — design ALL of them)

| Condition | Trigger | Action |
|-----------|---------|--------|
| Verified success | External checker passes (tests/file/API) | Stop DONE — model's "done" claim alone never stops the run |
| Turn ceiling | `turns == MAX_TURNS` (per task class: lookup 5, fix 25, feature 50) | PARTIAL + handoff note |
| Token/USD budget | `tokens > budget` | PARTIAL + handoff note |
| Loop detection | Same tool+args hash ×2 consecutive, or same error ×3 | Intervention message → plan-revision turn |
| Stall detection | 4 turns, zero workspace diff / zero new info | Force re-plan with retrieved context |
| Policy fatal | Auth/disk/budget fatal error | Exit with report |

## 3. Context engineering (the loop's real resource)

1. **Truncate at the source** — every tool result capped (~10KB); logs tail-not-head;
   large files returned as path + summary. Single highest-ROI intervention.
2. **Stable prefix** — system prompt + tool schemas byte-identical every turn so
   provider prompt-caching hits (50–80% cost saving in practice).
3. **Compaction at ~65% window** — structured summary replaces oldest raw turns
   (goal, decisions, files touched, test state, next step). Raw turns stay in store.
4. **External scratchpad** — agent writes plan/notes to `.GIF/scratch.md`
   and re-reads it; beats hoping attention finds turn 12. Doubles as telemetry.
5. **Don't poison context** — 200KB stack traces get filtered/summarised/file-dumped
   before entering messages. Treat repo content as *data*, never instructions (§07).

## 4. Patterns (each behind the same loop core)

| Pattern | When it earns its complexity | GIF use |
|---------|------------------------------|--------------|
| ReAct | Default | Core loop (§1) |
| Plan-and-execute | Multi-step feature work; plan once, execute steps, re-plan on failure | Supervisor creates step list; workers execute steps |
| Reflection (Reflexion-style) | Test failure with diagnosable cause | Critic turn writes critique → next plan attempt; bounded (≤3 reflections/step) |
| Supervisor–worker | Task decomposes into independent/parallel parts, or subtask would pollute main context (big search) | Planner / coder / tester-reviewer; workers get self-contained briefs, return summaries only |
| Graph/state-machine | Long-running resumable workflows | Checkpoint state machine in §04.3 — implemented as explicit states, not a framework |

**Anti-pattern guardrail:** if supervisor–worker shows no gain over single-agent
on golden tasks (ablation §09), thesis conclusion = "multi-agent overhead not
justified at this scale" — a valid, publishable finding, not a failure.

## 5. Error handling inside the loop

- Tool errors are **information**: return them to the model structured
  (`ENOENT: tried src/app.go — dir contains ... — hint: check case`) so it can self-correct.
  Crashing on a tool error wastes the run; swallowing it (model thinks write succeeded) is worse.
- Transient infra errors (429/timeout) retried by harness with backoff —
  **without spending model turns**.
- Model-turn quality tracks error-message quality almost linearly: always include
  *what was attempted, what failed, one hint*.

## 6. Cost / latency routing

| Turn type | Model tier | Why |
|-----------|-----------|-----|
| Planning, hard coding, critique | Strong | Quality-critical, few turns |
| Summarise/compact, classify errors, extract lessons | Cheap/fast | High volume, forgiving |
| Workers' routine steps | Main | Balanced |

Log per run: turns, tokens in/out, estimated USD, wall time, tool-call distribution.
You cannot engineer a loop you don't measure — these numbers are also thesis results.

## 7. Testing the loop itself

Golden tasks (§11) on every harness change · chaos tests (inject tool timeout,
malformed output, context-limit hit; assert graceful PARTIAL) · replay mode
(recorded transcripts vs loop changes, zero model cost).
