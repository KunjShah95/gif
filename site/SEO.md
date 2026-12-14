# Search strategy: SEO, AEO and GEO

Research date: 2026-12-07; content last reviewed 2026-12-12 against v0.13.0. Re-check quarterly; this space moves fast.

- **SEO**: rank in classic search results.
- **AEO** (answer engine optimisation): get lifted into Google AI Overviews and featured snippets.
- **GEO** (generative engine optimisation): get cited by ChatGPT, Perplexity, Claude, Gemini and Copilot.

## What the research showed

1. **The head terms are crowded.** "Best terminal AI coding agent 2026", "Claude Code alternative" and "open source Claude Code alternative" each return a wall of listicles (dev.to, kilo.ai, amux.io, vibecompare.dev, agentscamp.com and others). Those pages are what AI answers cite. The realistic goal is to be *listed in them*, not to outrank them.
2. **OpenCode, Aider, Codex CLI and Claude Code dominate every list.** OpenCode is the default "open source" answer; Aider is the default "works with any model" answer.
3. **"Harness engineering" is the 2026 buzzword**, framed as the successor to prompt and context engineering. GIF's thesis ("the harness is the product") is exactly this, and few products claim it yet.
4. **Agent checkpoint and rollback is an active research topic** (DeltaBox, AgentRewind, CRAB). A 2026 survey names *rollback of sleep-time consolidated memory* as an open gap. GIF ships checkpoint restore and reversible lessons, a rare, concrete answer.
5. **Developer trust is shaken.** Telemetry-on-by-default in several CLIs and a reported "local-first" tool uploading repos created real demand for "no telemetry" and "local models" agents.
6. **Many tiny Go single-binary agents exist** (kincode, tau, gen-code, scay…). None owns "self-healing".
7. **llms.txt**: adoption is growing, but no major provider has confirmed reading it. It costs nothing, so ship it, but don't count on it.

## Keyword map

Priority: **P1** = target now with the homepage and FAQ; **P2** = target with a dedicated page next; **P3** = long tail picked up by docs.

| Cluster | Example queries | Intent | Competition | Where GIF wins | Priority | Target page |
|---|---|---|---|---|---|---|
| Self-healing agent | self-healing coding agent, self-healing AI agent, agent that fixes its own errors | Learn / evaluate | Low | Six healing levels, logged and ablatable | P1 | `/#heal`, FAQ, doc 06 |
| Checkpoint / rollback | agent checkpoint rollback, undo AI agent changes, coding agent git checkpoint | Learn / solve | Low–medium (research-heavy) | Git checkpoint before every write, millisecond restore | P1 | FAQ "How does GIF undo a bad edit?" |
| Privacy | coding agent no telemetry, privacy-first AI coding agent, does Claude Code send my code | Evaluate (trust) | Medium, rising | Zero telemetry, plain files under `.gif/`, `gif privacy` | P1 | FAQ, hero facts |
| Local models | Ollama coding agent, local AI coding agent, offline coding agent, qwen coder agent | Evaluate / do | Medium | Ollama, vLLM, llama.cpp first-class; fake LLM for tests | P1 | FAQ, doc 21, doc 24 |
| Open-source alternative | open source Claude Code alternative, Claude Code alternative free, BYOK coding agent | Compare | High | MIT, 28 providers, honest "where it fits" | P1 | `/#compare`, FAQ |
| Harness engineering | harness engineering, coding agent harness, context engineering | Learn | Medium, rising fast | The harness is the product; doc set is a worked example | P2 | New explainer page (see backlog) |
| Sleep-time compute | sleep-time compute agent, agent memory consolidation, agent lessons learned | Learn | Low | `gif sleep`, reversible lessons | P2 | `/#sleep`, doc 16, doc 25 |
| Terminal / CLI agent | terminal coding agent, CLI coding agent, best terminal AI coding agent 2026 | Compare | High | One static binary, no runtime | P2 | Homepage, comparison page |
| MCP | MCP coding agent, MCP server in Go, Model Context Protocol client | Do | Medium | Client and server, stdio and streamable HTTP | P2 | FAQ, doc 03 |
| Go | AI agent in Go, Go coding agent single binary, golang LLM agent | Learn / do | Low–medium | Built from scratch in Go, no Python wrapper | P2 | Homepage, doc 04 |
| Evals | coding agent evaluation, golden tasks, agent ablation study | Learn | Low | `gif eval`, ablations | P3 | doc 09, doc 25 |
| Guardrails | coding agent sandbox, prompt injection coding agent, agent permissions | Learn | Medium | Permissions, audit, HITL | P3 | doc 07 |

Rule from the Princeton GEO study: keyword stuffing *reduces* AI visibility by about 10%. Use each phrase where it reads naturally, once.

## What is implemented on the site

- **Metadata**: keyword-led title and 155-character description, keywords, canonical URL per page, `max-snippet:-1` and large image previews, Open Graph and Twitter cards (`summary_large_image`).
- **OG image**: generated at `/opengraph-image`, used by every page.
- **Structured data (JSON-LD)**: home has `WebSite`, `SoftwareApplication` (price 0, features, version, OS, license), `SoftwareSourceCode`, `FAQPage` and `HowTo` (install). Docs index has `CollectionPage`. Each doc has `TechArticle` and `BreadcrumbList`.
- **Answer-ready content**: definition-first hero lede; a 15-question FAQ whose answers are 40–60 words and always visible (no accordion); an honest "Where it fits" comparison covering Claude Code, OpenCode, Aider, Codex CLI and GIF.
- **One URL per doc**: `/docs/<slug>`, 35 static pages with their own title, description and canonical, linked with real `<a>` tags so crawlers can follow them.
- **AI crawlers**: `robots.txt` explicitly allows GPTBot, OAI-SearchBot, ChatGPT-User, ClaudeBot, Claude-SearchBot, PerplexityBot, Google-Extended, Bingbot and others.
- **`/sitemap.xml`**: home, docs index and all 35 docs.
- **`/llms.txt`**: key facts, install, doc map, FAQ and positioning. **`/llms-full.txt`**: every doc in one file.
- All FAQ, JSON-LD and llms.txt answers come from `lib/site.ts`, so they cannot drift apart.

The canonical domain is `https://gif.kunjshah.in` (override with `NEXT_PUBLIC_SITE_URL`).

## Off-site playbook (this is where most AI citations come from)

AI answers cite third-party pages far more often than a product's own site. In order of payoff:

1. **Get added to the listicles that already rank.** Email or open a PR to the authors of the "best terminal coding agents 2026" and "open source Claude Code alternatives" pages listed below. Lead with the one-line differentiator: *the only open-source terminal agent with built-in checkpoint restore and six healing levels; MIT, Go, no telemetry.*
2. **Show HN**: "Show HN: GIF, a self-healing coding agent in Go (checkpoint restore, no telemetry)". Have the eval numbers ready.
3. **Reddit**: r/LocalLLaMA (Ollama path, no telemetry), r/golang (built from scratch in Go), r/ChatGPTCoding. Answer existing "Claude Code alternative" threads honestly rather than posting ads.
4. **Awesome lists**: open PRs to `awesome-harness-engineering`, awesome-mcp, awesome-go and awesome coding-agent lists.
5. **Publish one piece of original data.** Run the golden-task suite with healing on vs off and publish the delta. Original statistics are the single strongest citation signal (+37–40%).
6. **A 90-second YouTube demo** of a failing test getting healed. Google AI Overviews cite YouTube often for how-to queries.
7. Make sure the GitHub repo description, topics (`coding-agent`, `self-healing`, `mcp`, `golang`, `ollama`, `claude-code-alternative`, `harness-engineering`) and README first paragraph match the site's definition sentence.

## Content backlog (next pages to build)

1. **`/compare/claude-code`, `/compare/opencode`, `/compare/aider`**: fair, table-based, dated. Comparison pages get about a third of all AI citations.
2. **`/learn/harness-engineering`**: "What is harness engineering?" with GIF as the worked example. Rides the 2026 term.
3. **`/learn/self-healing-coding-agents`**: definition, the six levels, the research context (DeltaBox, AgentRewind), with sources.
4. **`/benchmarks`**: the healing on/off ablation as a dated, citable table.
5. **`/guides/ollama`**: "Run a coding agent fully offline with Ollama" as a HowTo page.

## Monthly check (no tools needed)

Run these queries in ChatGPT, Perplexity and Google, and log who gets cited:

- best open source Claude Code alternative
- self-healing coding agent
- coding agent with no telemetry
- coding agent that works with Ollama
- what is harness engineering
- how do AI coding agents roll back bad edits

## Sources

- Terminal agent roundups: [DEV Community](https://dev.to/thedailyagent/top-5-terminal-ai-coding-agents-in-2026-272), [Kilo](https://kilo.ai/articles/best-cli-coding-agents), [amux](https://amux.io/blog/best-terminal-ai-coding-agents-2026/), [vibecompare](https://vibecompare.dev/guides/best-terminal-ai-coding-agents/), [Pinggy](https://pinggy.io/blog/top_cli_based_ai_coding_agents/), [scriptbyai](https://www.scriptbyai.com/best-cli-ai-coding-agents/)
- Open-source / local alternatives: [InsiderLLM](https://insiderllm.com/guides/local-alternatives-claude-code-2026/), [vexp](https://vexp.dev/blog/best-open-source-alternative-to-claude-code-2026), [atomicagent](https://atomicagent.io/blog/claude-code-alternatives-open-source/), [agentscamp](https://agentscamp.com/guides/comparisons/best-claude-code-alternatives-2026), [devtoollab](https://devtoollab.com/blog/open-source-alternatives-claude-code)
- Checkpoint, rollback and memory research: [DeltaBox](https://arxiv.org/abs/2605.22781), [AgentRewind](https://arxiv.org/pdf/2608.14380), [Always-On Agents survey](https://arxiv.org/html/2606.30306v1), [Safe to Resume?](https://arxiv.org/pdf/2608.29381)
- Harness engineering: [arXiv survey](https://arxiv.org/pdf/2609.00006), [Faros](https://www.faros.ai/blog/harness-engineering), [awesome-harness-engineering](https://github.com/ai-boost/awesome-harness-engineering), [Empirical study of harness design](https://arxiv.org/pdf/2609.20804)
- Privacy and telemetry: [Arize](https://arize.com/blog/ai-coding-agent-privacy/), [Chaser Systems](https://chasersystems.com/blog/what-data-do-coding-agents-send-and-where-to/), [privacy comparison 2026](https://baeseokjae.github.io/posts/ai-coding-tool-data-privacy-comparison-2026/)
- Go agents: [kincode](https://github.com/LocalKinAI/kincode), [tau](https://github.com/lucasdevco/tau), [gen-code](https://github.com/genai-io/gen-code)
- llms.txt and GEO: [geoclarity](https://geoclarity.io/blog/llms-txt-for-ai-search/), [app-lab](https://app-lab.ai/blog/llms-txt-standard/), [Netzkundig GEO stack](https://netzkundig.com/en/blog/geo-stack-2026-ai-visibility-what-works/)
