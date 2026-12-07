# 13 — Terminal Coding Agents Survey (checked Dec 2026)

Sources: local installs probed on this machine + GitHub repos/orgs below.
Star counts are approximate, re-check at submission.

## 1. Checked on this machine (installed CLIs)

| CLI | Version (probed) | GitHub |
|-----|------------------|--------|
| OpenCode | v2.4.5 | github.com/anomalyco/opencode |
| Claude Code | 2.1.325 | closed (Anthropic) |
| Codex (OpenAI) | codex-cli 0.164.0 | github.com/openai/codex |
| Gemini CLI | 0.44.1 | github.com/google-gemini/gemini-cli |
| Qwen Code | 0.20.0 | github.com/QwenLM/qwen-code |
| Copilot CLI | 0.0.420 | github.com/github/copilot-cli |
| Crush | v0.42.0 | github.com/charmbracelet/crush |
| Freebuff | 0.2.38 (self-updated during probe) | github.com/CodebuffAI/freebuff |

Not installed here: aider, goose, cline (IDE ext.), cursor-agent, openhands, swe-agent.

## 2. The field by platform/shape

| Agent | Form factor | Stack / TUI framework | Models | Open? |
|-------|-------------|-----------------------|--------|-------|
| **OpenCode** | Terminal TUI + desktop beta | TypeScript monorepo + Go TUI binary; **Bubble Tea + Charmbracelet** (Lipgloss/Bubbles) — the stack GIF adopts | Any (75+ providers), local | MIT, ~231k★ |
| **Crush** (Charm) | Terminal TUI, Win/Mac/Linux/BSD/Android/WSL | **Go, Bubble Tea ecosystem by its original author** (began as Go OpenCode fork); LSP context, sessions, themes | Any via OpenAI/Anthropic-compatible, Bedrock/Vertex, local; Charm Hyper (GDPR, open-weight) | FSL-1.1-MIT, ~29k★ |
| **Claude Code** | Terminal | Closed binary; plan mode, subagents, skills, hooks, MCP, CLAUDE.md | Claude only | No |
| **Codex CLI** | Terminal + IDE + cloud | **Rust** (codex-rs), Apache-2.0; sandbox profiles, MCP client | OpenAI only | Apache-2.0, ~137k★ |
| **Gemini CLI** | Terminal | TypeScript (Node), Ink-style React TUI | Gemini; generous free tier historically | Apache-2.0 |
| **Qwen Code** | Terminal/desktop/IDE | TypeScript, forked from Gemini CLI v0.8.2, diverged | Qwen + OpenAI/Anthropic/Gemini/local | Apache-2.0 |
| **Aider** | Terminal pair-programmer | Python; git-native micro-edits, repo-map context, very token-frugal | Any API | Apache-2.0 |
| **Goose** | Desktop + CLI + API | Rust/TS (Block → AAIF), ACP integrations, extensions≈MCP-first | 15+ providers + subscriptions | Apache-2.0 |
| **Cline / Roo / Kilo** | VS Code IDE agents | TypeScript extensions; human approvals per tool, MCP marketplace | Any | Apache-2.0-ish |
| **OpenHands / SWE-agent** | Autonomous/headless + web UI | Python sandboxed execution; SWE-bench lineage benchmarks | Any backend model | MIT/Apache |
| **Pi** | Minimal terminal harness | TypeScript, deliberately small core, pay-per-token | Any | MIT |
| **Freebuff / Codebuff** | Terminal+desktop+web+mobile | Multi-model router over cheap/frontier models, ad-funded free tier | DeepSeek/MiMo/Gemini/Haiku-class… | Free tier |
| **Command Code** | Terminal + desktop | `taste-1` continuous style learning (doc 12) | Open+closed (GOAT plan) | Freemium |
| **Copilot CLI** | Terminal | GitHub's agent CLI (this machine: 0.0.420) | GitHub-hosted models | Subscription |

## 3. Lessons GIF takes (with GIF's deltas)

1. **TUI stack:** Bubble Tea + Lipgloss + Bubbles is the Go-native standard
   (OpenCode Go binary, Crush). GIF uses it directly — no custom ANSI hack.
2. **Provider-agnostic wins:** OpenCode/Crush/Qwen-Code prove users want one
   harness over many models → GIF's provider registry (doc 14).
3. **Sessions & resumability:** Crush/OpenCode session model → GIF's run store
   + checkpoints (doc 06, already v1).
4. **Permissions UX:** plan/build agent split (OpenCode), approval prompts
   (Claude/Cline) → GIF policy plane (doc 07); TUI prompts are Phase-3 polish.
5. **LSP context:** Crush uses LSPs for codebase knowledge → GIF's RAG/code
   graph (doc 08, Tier 2) should prefer LSP/AST signals over raw grep.
6. **Where GIF differs:** measured healing/sleep consolidation + ablation
   evaluation. Nobody above publishes recovery-rate or sleep-delta numbers.
