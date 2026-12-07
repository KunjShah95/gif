# 01 — Ideation & Project Proposal

## 1. Working titles

| Pick | Title | Angle |
|------|-------|-------|
| **★ Primary** | **GIF: Design and Evaluation of a Self-Healing, MCP-Native Multi-Agent Coding System in Go** | Balanced: systems + evaluation; defensible scope |
| Alt A | A Self-Healing Coding Agent with MCP Tool Federation and Sleep-Time Memory Consolidation | Novelty-forward (healing + sleep cycle) |
| Alt B | Secure Multi-Agent Code Generation: Guardrails, Sandbox Execution, and Responsible AI for Autonomous Coding Agents | Security/RAI-forward |
| Alt C | Context- and Cost-Efficient Autonomous Coding Agents: An Empirical Study of Compaction, Retrieval, and Model Routing in Go | Efficiency/evaluation-forward |

Examiner tip: keep the primary title. It promises a *system + evaluation*, not
"an AI that improves itself forever" — which no examiner will accept unscoped.

**Final name decision:** the project is **GIF — Go Intelligent Fixer**
(pronounced “jiff”), replacing the former working title RelayOps. Rationale,
DeepMind-style: a short one-word codename (Gemini, Jules, AlphaCode) whose
expansion encodes the thesis — implemented in **Go**, an **intelligent** agent,
and a **fixer** (self-healing/recovery is the wedge, §12.5). Always spell out
the acronym at first use so it is never confused with image GIFs. The on-disk
folder (`C:\RELAYOPS`) is a legacy path; module/binary/package names are `gif`.

## 2. Problem statement

Coding agents exist, but most student/demo implementations are a single prompt
loop around a framework in Python, with:

1. **No reliability story** — one bad tool call, test failure, or context blow-up
   kills the run; nothing checkpoints, retries intelligently, or recovers.
2. **No safety story** — agents often get unrestricted shell/filesystem access;
   a prompt-injected README in a repo can become arbitrary code execution.
3. **No measurement story** — "it worked when I tried it" instead of success
   rate, tokens, cost, latency, and recovery rate on fixed tasks, with ablations.
4. **No protocol story** — tools are hard-coded functions, so agents can't
   discover/connect to external tools (MCP) or delegate to other agents (A2A).

**Research question:** *Which mechanisms — MCP tool federation, supervisor–worker
orchestration, context compaction, checkpoint-based self-healing, sleep-time
consolidation, and guardrails — measurably improve the reliability, safety, and
efficiency of a from-scratch coding agent, and at what cost?*

## 3. Objectives (deliverable = measurable)

| # | Objective | Success criterion |
|---|-----------|-------------------|
| O1 | Agent loop from scratch in Go (ReAct core) | Runs end-to-end on golden tasks; stop conditions enforced |
| O2 | MCP client + MCP coding-tools server | Tools discovered/called via MCP JSON-RPC, not hard-coded calls |
| O3 | Supervisor–worker multi-agent orchestration | ≥3 roles (planner/coder/tester-reviewer); demonstrable handoff gain or honest null result |
| O4 | Context engineering | Compaction + external scratchpad; runs within a fixed token budget on long tasks |
| O5 | Self-healing | Checkpoint/resume + retry policy; measured *recovery rate* vs no-healing ablation |
| O6 | Sleep-time consolidation | Background cycle produces a lessons store that changes later-run behaviour (shown in traces) |
| O7 | Guardrails & RAI | Sandbox + policy approvals + audit log; red-team prompts blocked (test cases) |
| O8 | RAG / GraphRAG-lite over a codebase | Retrieval-grounded answers/changes; ablation vs no-retrieval |
| O9 | Evaluation & observability | Golden-task harness reports success, turns, tokens, cost, latency; full run transcripts |
| O10 | Efficiency | Model routing + prompt-cache-friendly prefixes + parallel tool calls; cost-per-success metric |

## 4. Scope — deliberately tiered (this is what makes it finishable)

### Tier 1 — Core deliverable (must ship)
Go agent loop · fake + real LLM providers · native & MCP tools (read/write/list/
search/run-tests/git-diff) · sandbox + permissions · structured logging/run store ·
checkpointing · golden-task eval harness · CLI demo.

### Tier 2 — Differentiators (ship if Tier 1 is solid by mid-project)
Supervisor–worker orchestration · context compaction · reflection/retry loop ·
retrieval over codebase (chunk + symbol index) · sleep-time consolidation v1 ·
HITL approval prompts · ablation runner.

### Tier 3 — Stretch / future-work chapter
Full A2A federation between processes · true GraphRAG (graph DB + community
summaries) · learned routing · automatic prompt rewriting from eval failures ·
weight-level self-improvement (explicitly **out of scope** — see §6).

> Rule for the whole project: **Tier 1 working + evaluated beats Tier 3 attempted.**
> The original 2026 concept list is the *vision*; this tiering is the *thesis*.

## 5. Why Go (justify in one paragraph of the report)

Goroutines/channels map naturally onto parallel tool calls, supervisor fan-out,
and background sleep-time jobs; static typing makes tool schemas and protocol
messages compile-checked; single static binaries simplify demo/deployment;
low runtime overhead keeps agent-harness cost measurable against LLM cost;
and both MCP and A2A have Go SDKs, while existing from-scratch Go agent
examples prove feasibility. The novelty vs typical Python final-year projects
is real and examiner-legible.

## 6. Honest definitions (put these in the report verbatim — examiners reward this)

- **Self-improving** in this project = *scaffold-level* improvement only:
  persistent lessons memory, reflection-driven plan/prompt adjustments, and a
  growing skill/tool-notes library, all driven by evaluation feedback.
  **Not** model retraining/fine-tuning.
- **Sleep healing ("sleep-time consolidation")** = a background cycle run
  between/after tasks (like memory consolidation during sleep): replay recent
  traces → extract lessons → prune failed strategies → re-index the codebase →
  run self-test probes → write a consolidation report. It *heals* the agent's
  memory/index, it does not modify weights.
- **Self-healing (in-task)** = detecting failure (tool error, test failure,
  timeout, loop stall), then retry-with-alternative, checkpoint-restore, or
  escalate — inside a single run.
- **RAI** = Responsible AI practices: transparency (audit log of every action),
  contestability (human approval for risky actions), safety limits (sandbox,
  budgets), and privacy (secret redaction, no repo exfiltration by default).

## 7. Stakeholders & users

| Stakeholder | Interest |
|---|---|
| Student (you) | Portfolio + interview-grade systems/AI engineering skill |
| Supervisor/examiners | Sound engineering, honest evaluation, literature grounding |
| Developer-user (demo) | A coding agent they can run on a local repo with visible approvals |
| Future maintainer | Clean Go interfaces; every subsystem testable without API keys |

## 8. Literature anchors to cite (start here, then go deeper)

- ReAct (Yao et al., 2022) — interleaved reasoning + acting.
- Model Context Protocol spec (Anthropic, 2024–) — tools/resources/prompts over JSON-RPC.
- A2A protocol (Google-led, 2025–) — Agent Cards, task delegation.
- Reflexion (Shinn et al., 2023) — verbal self-reflection from episode feedback.
- Plan-and-execute / hierarchical agents; LangGraph-style graph workflows.
- GraphRAG (Microsoft, 2024) — graph-indexed retrieval.
- SWE-bench style evaluation — verifiable task outcomes (tests pass) over vibes.
- Sleep-time compute literature (memory consolidation analogy) — cite carefully as inspiration, define your own mechanism.

## 9. Risks to the idea itself (and the mitigation baked into scope)

| Risk | Mitigation |
|------|-----------|
| Scope explosion ("all 8 concepts!") | Tiering above; supervisor sign-off on Tier 1 |
| API cost during evaluation | Fake LLM for unit tests; cached transcripts/replay; evals on a small model first |
| Non-deterministic results | Golden tasks with *verifiable* checks; report success rates over k runs, not single runs |
| Unsafe demo (agent runs shell) | Sandbox-by-default from day one (doc 07), never bolted on later |
| "Multi-agent theatre" (roles with no benefit) | Ablation required: if supervisor doesn't help, report that honestly — it's still a finding |
