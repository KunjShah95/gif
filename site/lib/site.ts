// Single source of truth for SEO, AEO and GEO copy. The FAQ section, the
// JSON-LD and llms.txt all read from here, so answers never drift apart.

export const SITE_URL = (process.env.NEXT_PUBLIC_SITE_URL ?? "https://gif.kunjshah.in").replace(
  /\/$/,
  "",
);

export const REPO_URL = "https://github.com/KunjShah95/gif";
export const VERSION = "0.16.0";
export const UPDATED = "2026-12-20";

export const SITE_TITLE = "GIF: the open-source, self-healing AI coding agent for your terminal";

export const SITE_DESCRIPTION =
  "GIF is an open-source terminal coding agent written in Go. It checkpoints every edit, heals failed runs, improves itself behind an eval gate, works with 28 providers or local Ollama models, and sends no telemetry.";

export const KEYWORDS = [
  "AI coding agent",
  "terminal coding agent",
  "CLI coding agent",
  "open source coding agent",
  "open source Claude Code alternative",
  "Claude Code alternative",
  "self-healing coding agent",
  "self-healing AI agent",
  "agent checkpoint rollback",
  "local AI coding agent",
  "Ollama coding agent",
  "coding agent no telemetry",
  "privacy-first coding agent",
  "MCP coding agent",
  "harness engineering",
  "context engineering",
  "sleep-time compute",
  "AI agent in Go",
  "Go coding agent single binary",
  "agent evals golden tasks",
];

export type Faq = { q: string; a: string };

// Each answer leads with the direct answer and stays near 40-60 words so it
// can be lifted into an AI answer or a featured snippet on its own.
export const FAQS: Faq[] = [
  {
    q: "What is GIF?",
    a: "GIF (Go Intelligent Fixer) is an open-source AI coding agent that runs in your terminal. It is written from scratch in Go and ships as one static binary. It plans a change, edits files, runs your test command, and when a step fails it restores a checkpoint and re-plans instead of giving up.",
  },
  {
    q: "Is GIF an open-source alternative to Claude Code?",
    a: "Yes. GIF is MIT-licensed and works the same way from the terminal: you describe a task and it reads, edits and verifies code. Unlike Claude Code it is not tied to one model vendor. You can point it at Anthropic, OpenAI, Gemini, DeepSeek, Qwen, a local Ollama model, or any OpenAI-compatible endpoint.",
  },
  {
    q: "Can GIF run fully offline with local models like Ollama?",
    a: "Yes. Run gif run -tui -provider ollama -model qwen3.5-coder:latest and the model runs on your machine, so no code leaves it. GIF also supports vLLM, llama.cpp and LM Studio. Its own test suite uses a deterministic fake model, so you can build and test it with no API key at all.",
  },
  {
    q: "What does a self-healing coding agent do?",
    a: "A self-healing coding agent recovers from its own failures. GIF uses six levels, cheapest first: retry network errors, feed tool errors back with a hint, reflect and revise, restore the last good checkpoint, switch strategy, and finally hand off a clear summary to a human. Every heal is logged and can be switched off to measure it.",
  },
  {
    q: "Does GIF send telemetry or upload my repository?",
    a: "No. GIF has no telemetry. Runs, audit logs, checkpoints, indexes and lessons are plain files under a local .gif/ directory, and the gif privacy command lists exactly what can leave your machine. The only outbound traffic is the model call to the provider you chose, and with a local model there is none.",
  },
  {
    q: "How does GIF undo a bad edit?",
    a: "GIF snapshots the workspace with git before every tool call that changes files. If a step breaks the build or fails the checker, it rolls back to the last good checkpoint in milliseconds and re-plans from the evidence, rather than piling fixes on top of a broken state.",
  },
  {
    q: "What is sleep-time consolidation in GIF?",
    a: "Between tasks, gif sleep replays recent run traces offline, turns each failed step into a short lesson, merges duplicates, prunes lessons that stopped working, re-indexes changed code and runs quick self-probes. Good lessons are injected into the next run. Nothing changes model weights, and every lesson is logged and reversible.",
  },
  {
    q: "What is harness engineering, and why does it matter for GIF?",
    a: "Harness engineering is the design of everything around the model: the agent loop, tool interface, context management, permissions, recovery and evaluation. GIF treats that harness as the product. It implements each part in Go and measures each one with golden tasks and ablations, so improvements are proven rather than assumed.",
  },
  {
    q: "Does GIF support MCP?",
    a: "Yes, in both directions. GIF connects to external Model Context Protocol tool servers over stdio or streamable HTTP, and it ships its own MCP server so other clients can use its tools. Plugins declared in gif.yaml join the same tool interface as the built-in tools.",
  },
  {
    q: "Is GIF self-improving?",
    a: "Yes, with a gate. gif improve proposes edits to its skills, memory and playbook, re-runs the golden tasks, and keeps them only if the score improves; marginal one-task gains are re-confirmed first, and held-out cards are never trained on. With auto_learn enabled, the model-free half (sleep lessons plus card mining) runs locally after each run. Everything is plain text under .gif, versioned and reversible.",
  },
  {
    q: "Can I use GIF from my editor?",
    a: "Yes. gif acp serves the agent over the Agent Client Protocol on stdio, so an editor can open a session, stream messages and tool calls, show file diffs and answer permission requests. The implementation is a documented protocol subset, verified with a reference client rather than a specific editor build.",
  },
  {
    q: "Does GIF sandbox the commands it runs?",
    a: "Optionally. gif run -sandbox and gif acp -sandbox run shell and test tools with the network off and the filesystem read-only outside the workspace. Where no operating-system sandbox exists, such as on Windows, a running Docker or Podman container takes over, workspace as its only mount, after a self-test proves it. Without a sandbox, commands still pass the policy engine, approvals and audit log.",
  },
  {
    q: "How does GIF stay efficient with hundreds of tools?",
    a: "Tool Search keeps extension tool schemas out of every prompt until the model asks for them, and run_code batches several tool calls into one sandboxed program. Usage is reported in cache-aware weighted tokens (τ: uncached + 0.2×cached + 4×output), so the token cost of a run is visible instead of guessed.",
  },
  {
    q: "Can GIF work in parallel with sub-agents?",
    a: "Yes. The task tool delegates to an isolated sub-agent with a fresh context and a bounded report. With -coord, background tasks get a FIFO queue, per-task budgets, retry and resume, isolated git worktrees whose patches merge back with conflicts reported, and task_message steering for a task already running.",
  },
  {
    q: "How does GIF perform on local-model benchmarks?",
    a: "On a 6-card local golden-task set (ollama/ornith-1.5:9b, same cards as the pi-vs-gif report), GIF passed 6/6 with a 25.0s average per card. OpenCode v2.6.4 passed 6/6 at 58.1s average on the same cards and model. On a harder 12-card GIF run (qwen3.5-coder:latest), GIF passed 10/12; one miss was environment-invalid on this machine because go test -race requires CGO. Reports are in docs/reports/.",
  },
  {
    q: "How do I install GIF?",
    a: "With Go 1.27 or newer, run go install github.com/KunjShah95/gif/cmd/gif@latest, then gif doctor to check your provider, model and test command. Or download a release binary for Windows, macOS or Linux and put it on your PATH. Already installed? gif update downloads the latest release, verifies its checksum, and replaces the binary. No Node, Python or virtualenv is needed.",
  },
];

export type Fit = { name: string; pick: string };

// Honest positioning. AI answers penalise one-sided comparisons, and
// developers do too.
export const FITS: Fit[] = [
  {
    name: "Claude Code",
    pick: "you want Anthropic's models with the most polished hosted experience and are happy to pay for a Claude plan or API key.",
  },
  {
    name: "OpenCode",
    pick: "you want the largest open-source, provider-agnostic community and a mature terminal UI.",
  },
  {
    name: "Aider",
    pick: "you want git-centric pair programming that commits each change and works with almost any model.",
  },
  {
    name: "Codex CLI",
    pick: "you already live in the OpenAI ecosystem and want a sandboxed agent bundled with ChatGPT.",
  },
  {
    name: "GIF",
    pick: "you want recovery built in (checkpoint restore and six healing levels), no telemetry, local models as a first-class path, one Go binary, an eval harness that proves what helps, and tool search that keeps a large tool set cheap.",
  },
];
