import { getGroups } from "@/lib/docs";
import { FAQS, FITS, REPO_URL, SITE_DESCRIPTION, SITE_URL, UPDATED, VERSION } from "@/lib/site";

export const dynamic = "force-static";

// llms.txt (llmstxt.org): a plain-markdown map of the site for AI assistants.
export function GET() {
  const groups = getGroups();

  const body = `# GIF (Go Intelligent Fixer)

> ${SITE_DESCRIPTION}

GIF is an MIT-licensed AI coding agent for the terminal, version ${VERSION}, last updated ${UPDATED}. It is written from scratch in Go and ships as one static binary for Windows, macOS and Linux. Source: ${REPO_URL}

Key facts:
- Checkpoints the workspace with git before every file-changing tool call, and restores it when a step fails.
- Six healing levels, cheapest first: harness retry, in-loop recovery, reflection, checkpoint restore, strategy switch, graceful escalation.
- \`gif sleep\` consolidates lessons from past runs offline; no model weights change and every lesson is reversible.
- MCP client and server over stdio and streamable HTTP (\`gif serve-mcp\`).
- 28 model providers plus any OpenAI-compatible endpoint; local models through Ollama, vLLM, llama.cpp and LM Studio.
- No telemetry. Runs, audit logs, checkpoints, indexes and lessons are plain files under .gif/; \`gif privacy\` lists what can leave the machine.
- Token-efficient: Tool Search defers extension schemas behind \`tool_search\`, \`run_code\` batches tool calls, and usage is reported in cache-aware weighted tokens (τ).
- Golden-task evaluation harness with ablations (\`gif eval\`); portable checkers run on Windows, macOS and Linux, flaky cards are quarantined, and held-out cards never feed learning.
- Self-improvement is eval-gated (\`gif improve\`); with \`auto_learn\` enabled the model-free half runs locally after each run, with no model calls.
- Optional sandbox (\`-sandbox\`) with network off; where no operating-system sandbox exists, a Docker/Podman container fallback takes over.
- \`gif update\` installs the latest release in place, verifying its sha256 against the release checksums.

## Install

- [Quickstart](${SITE_URL}/docs/quickstart) and [Install and run](${SITE_URL}/docs/21-install-and-run): \`go install github.com/KunjShah95/gif/cmd/gif@latest\`, then \`gif doctor\` and \`gif run -tui\`.

## Docs

${groups
  .map(
    (group) =>
      `### ${group.title}\n\n${group.docs
        .map((doc) => `- [${doc.title}](${SITE_URL}/docs/${doc.slug})${doc.summary ? `: ${doc.summary}` : ""}`)
        .join("\n")}`,
  )
  .join("\n\n")}

## FAQ

${FAQS.map((item) => `### ${item.q}\n\n${item.a}`).join("\n\n")}

## When to choose which terminal agent

${FITS.map((fit) => `- **${fit.name}**: choose it when ${fit.pick}`).join("\n")}

## Optional

- [Full text of every doc](${SITE_URL}/llms-full.txt)
- [Source code](${REPO_URL})
- [Releases](${REPO_URL}/releases)
`;

  return new Response(body, {
    headers: { "Content-Type": "text/plain; charset=utf-8" },
  });
}
