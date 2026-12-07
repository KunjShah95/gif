# 12 — Landscape 2026: Models, Harnesses, Agents — and Where GIF Stands

*Snapshot from Dec-2026 web sources; model version numbers move monthly — cite
the structure and re-check versions at thesis submission.*

## 1. Three layers people conflate (separate them in the report)

| Layer | What it is | Examples |
|-------|-----------|----------|
| **A. Models** | The LLM doing reasoning/codegen | See §2 by region |
| **B. Harnesses / CLI agents** | Loop + tools + context + policy around a model | Claude Code, Codex CLI, OpenCode, Freebuff, Command Code, Aider, Cline |
| **C. IDE / cloud agents** | Editor-embedded or async cloud task runners | Cursor, Windsurf, Copilot, Jules/Antigravity-style cloud agents, OpenHands |

Same model in different harnesses gives different results — harness quality
(loop, context, tools, recovery) is a first-order variable. **That is GIF' thesis.**

## 2. Model providers by region (coding-focused, indicative)

| Region | Providers / flagships | Character |
|--------|----------------------|-----------|
| **US** | Anthropic Claude (Opus/Sonnet/Haiku tiers), OpenAI GPT + Codex-tuned, Google Gemini (Pro/Flash), Meta Muse Spark-class agentic models, xAI | Frontier capability, closed weights, premium API price; best hard multi-file reasoning in 2026 comparisons |
| **China** | Alibaba Qwen-Coder, DeepSeek (V/Flash tiers), Zhipu GLM, Moonshot Kimi, Xiaomi MiMo, MiniMax, Tencent Hy | Open-weight or cheap-API, very strong price/performance; GLM/Qwen/DeepSeek widely used inside free/cheap agent plans; long-context variants common |
| **Europe** | Mistral AI (Codestral / Devstral family, France) | Sovereign/open-leaning European champion; smaller than US/China frontier labs, relevant for EU data-sovereignty arguments |

Implication for a student budget: **the China open/cheap tier + provider-agnostic
harness is what makes large evaluation runs affordable.** GIF' `LLMClient`
interface (§04) is exactly the adapter needed to swap tiers per role.

## 3. Harnesses / coding agents (the direct comparison set)

| Agent | Type | Models | Notable traits (2026 sources) |
|-------|------|--------|-------------------------------|
| **Claude Code** (Anthropic) | Closed CLI agent | Claude only | Repeatedly rated best daily driver for large multi-file work; plan mode, CLAUDE.md, skills, subagents, hooks, MCP; heavy token usage; no non-Claude routing |
| **OpenAI Codex** (CLI + cloud) | Closed CLI/cloud agent | OpenAI only | Strong sandbox/safety posture; fast terminal work; MCP client; slower on some hard multi-file tasks vs Claude in comparisons |
| **OpenCode** | **Open source (MIT)** CLI/TUI | Any, incl. local | Provider-agnostic harness — architecturally closest to GIF; skills/subagents/MCP; community proof that "harness ≠ model" is a real market |
| **Freebuff** (Codebuff team) | Free CLI/desktop/web/mobile agent | Router over many (DeepSeek, MiMo, Gemini, Haiku-class, …) | Ad-funded free tier, no API key needed; massive claimed user base; paid plans unlock stronger models. Distribution/model-router play, not a research artefact |
| **Codebuff** | Paid multi-agent coding agent | Multi-model | Origin of Freebuff team; parallel-agent positioning |
| **Command Code** | CLI + desktop agent | Open + closed models (GOAT plan) | **Closest conceptual rival for self-improving:** `taste-1` continuously learns your coding style from edits/accepts/rejects; markets 99%+ cache-hit efficiency. Opaque mechanism, no public ablation — GIF differentiates on *measured* failure-lesson learning |
| **Aider** | Open-source terminal pair-programmer | Any | Git-native, small-scope edits, very token-efficient; older loop design |
| **Cline / Roo Code** | Open-source IDE (VS Code) agents | Any | Human-in-the-loop approvals, MCP-heavy; IDE-bound |
| **OpenHands** | Open-source autonomous SWE agent | Any | Sandboxed task execution, benchmark-oriented (SWE-bench lineage) |
| **Cursor / Windsurf / Copilot** | IDE agents | Multi-model pickers | UX + codebase indexing incumbents; not from-scratch harnesses |
| **Qwen Code & vendor CLIs** | Vendor harnesses | Own models mainly | China vendors ship agent CLIs around their coders |

## 4. Where GIF currently stands (honest)

```
Capability/maturity ──────────────────────────────────────────────►
Student skeleton   Open-source hobby    Research prototype   Production agents
(doc 01-12 +      (Aider early,        (OpenHands-style     (Claude Code, Codex,
 fake-LLM loop)    OpenCode early)       eval systems)        Freebuff, Cursor)
      ▲ GIF YOU are here (Phase 0 done)
```

| Dimension | Incumbents | GIF today | Gap severity |
|-----------|-----------|----------------|--------------|
| Model capability | Frontier US/China models | None own — provider interface only | N/A by design (never compete here) |
| Harness maturity | Years of UX/tool polish, millions of users | Compiling skeleton, fake LLM | 🔴 Large — normal for Phase 0 |
| Self-healing | Retries/approvals exist; recovery rarely *measured* | Designed L0–L5 + checkpoints + **measured recovery rate** (not yet built) | 🟡 Your wedge |
| Self-improving | Command Code `taste-1` learns taste (black box) | Sleep-time failure-lesson consolidation, designed for ablation (not yet built) | 🟡 Differentiator if measured |
| Evaluation rigour | Vendor benchmarks (marketing) | Golden tasks + ablations + failure taxonomy (designed) | 🟢 Strength on paper |
| Safety/RAI | Codex sandbox strong; others vary | Policy/audit/HITL designed, sandbox v1 honest limits | 🟡 Parity goal |
| Cost to run | Free tiers exist (Freebuff) / subscriptions | £0 offline (FakeLLM); cheap via China-tier APIs later | 🟢 Fine for thesis |
| Distribution/users | 100k–1M+ developers | Zero (and irrelevant for a thesis) | ⚪ Ignore |

## 5. Positioning — do NOT fight on their axis

You will not out-Claude-Code Claude Code with a final-year timeline. Your
defensible axis is different:

> **"First-class measured self-healing":** checkpoint/resume, sleep-time
> consolidation, and loop/context safeguards — each switched on/off in
> ablations on verifiable tasks, in Go, provider-agnostic across US frontier,
> China cheap/open, and European models.

Practical moves this implies:

1. **Use incumbents as baselines & teachers:** run 2–3 golden tasks on OpenCode
   (free, any-model) and Freebuff (free) — cite the comparison; steal patterns
   (skills, plan mode) with attribution in lit review.
2. **Exploit the price war:** evals on a China-tier cheap coder; reserve US
   frontier calls for planner/critic roles. Report cost-per-success — vendors don't.
3. **Watch Command Code:** it's the proof the market wants continuous learning;
   your counter is transparency (lessons store is inspectable SQLite, every
   heal action logged) + ablation numbers.
4. **Race condition:** frontier harnesses absorb scaffold tricks quarterly.
   The durable thesis asset is the *evaluation method + failure taxonomy*, not any single trick.
5. **Scope guard:** per §01.4 tiers + §10 fallbacks. A Scope-B thesis with
   complete ablations beats a Scope-A demo that only works live.

## 6. Why would anyone choose GIF over stronger incumbents?

**Not as a like-for-like Claude Code replacement — don't claim that.**
GIF does not train a model; it is a harness that can plug in Claude /
GPT / Gemini / Qwen / DeepSeek / GLM / Mistral / local models. The choice is
*harness + control*, not *my model vs their model*.

| Who chooses it | Why GIF (and over whom) |
|----------------|------------------------------|
| **Cost-constrained / offline / privacy-sensitive dev** | Any model incl. local/China-cheap/EU; no subscription (vs Claude Code/Codex lock-in), no ads/account/router opacity (vs Freebuff), data stays in `.GIF/` |
| **Researcher / student** | Inspectable loop, lessons store, transcripts; ablations incumbents don't publish (vs Command Code's black-box `taste-1`, vendor benchmarks) |
| **Team needing auditability** | Every tool/heal/policy/approval action logged; checkpoint rollback; deterministic replay (vs closed harnesses) |
| **Long unattended batch runs** | Budgets + L0–L5 healing + resume-after-kill with *measured* recovery rate (vs hope-and-retry loops) |
| **Custom internal tooling** | Own MCP servers/tools, own policy rules, Go single binary embeddable in CI (vs fixed toolsets) |
| **Examiner / future maintainer** | From-scratch typed interfaces; each mechanism ablatable — contribution is the *method*, even where a feature loses |

**Where incumbents still win (say this unprompted):** raw coding power with
frontier models, UX polish, indexing maturity, speed, ecosystem, support.
If someone just wants the best code today with least effort, they should pick
Claude Code / Codex / Freebuff / OpenCode. GIF wins only where
**control, transparency, customisation, privacy, cost-per-success, or
measured reliability** outrank raw power — and today it must still *build*
those features (Phases 1–6) before claiming even that.
