// Information architecture for /docs. Order here is reading order.
// `title` overrides the markdown H1 where the H1 carries a version tag or number.
export type NavItem = { slug: string; title?: string };
export type NavGroup = { id: string; title: string; blurb: string; items: NavItem[] };

export const NAV: NavGroup[] = [
  {
    id: "get-started",
    title: "Get started",
    blurb: "Install GIF, connect a model and finish your first verified task.",
    items: [
      { slug: "introduction" },
      { slug: "quickstart" },
      { slug: "21-install-and-run", title: "Install and run" },
      { slug: "17-providers-how-to-connect", title: "Connect a provider" },
    ],
  },
  {
    id: "guides",
    title: "Guides",
    blurb: "Task-focused how-tos for everyday use.",
    items: [
      { slug: "28-keybindings", title: "Keybindings and slash commands" },
      { slug: "24-multi-provider", title: "Multiple providers" },
      { slug: "29-web-search", title: "Web search" },
      { slug: "31-image-paste", title: "Image paste and vision" },
      { slug: "33-ide-integration", title: "Editor integration" },
      { slug: "35-extensions", title: "JavaScript extensions" },
      { slug: "23-local-data-and-privacy", title: "Local data and privacy" },
      { slug: "14-providers-voice-vision", title: "Voice, vision and the TUI" },
    ],
  },
  {
    id: "concepts",
    title: "Concepts",
    blurb: "How the agent thinks, heals and learns.",
    items: [
      { slug: "05-agent-loop-and-patterns", title: "Agent loop and patterns" },
      { slug: "06-self-healing-improving-efficiency", title: "Self-healing" },
      { slug: "07-rai-guardrails-security", title: "Guardrails and security" },
      { slug: "08-rag-and-graphrag", title: "Code retrieval (RAG)" },
      { slug: "30-self-improvement", title: "Self-improvement" },
      { slug: "32-token-attention-leverage-parity", title: "Token, attention and leverage" },
      { slug: "16-rag-sleep-a2a-plan", title: "Sleep, planning and A2A" },
    ],
  },
  {
    id: "reference",
    title: "Reference",
    blurb: "Exact commands, flags and configuration.",
    items: [
      { slug: "cli-reference", title: "CLI reference" },
      { slug: "configuration", title: "Configuration" },
      { slug: "15-opentui-slash-ollama", title: "Slash commands and Ollama" },
      { slug: "28-staging-spotlight-queue", title: "Staging, spotlight and queue" },
    ],
  },
  {
    id: "evaluation",
    title: "Evaluation",
    blurb: "How GIF is measured, and what the numbers do and do not show.",
    items: [
      { slug: "09-evaluation-and-observability", title: "Evaluation and observability" },
      { slug: "25-harness-evals-selflearning", title: "Harness and evals" },
      { slug: "11-golden-tasks", title: "Golden tasks" },
      { slug: "34-local-model-benchmarks", title: "Local model benchmarks" },
      { slug: "19-liquid-model-tests", title: "Small-model live test" },
    ],
  },
  {
    id: "design",
    title: "Design and research",
    blurb: "Requirements, architecture and the landscape GIF sits in.",
    items: [
      { slug: "01-ideation-and-proposal", title: "Proposal" },
      { slug: "02-requirements-srs", title: "Requirements" },
      { slug: "03-hld", title: "High-level design" },
      { slug: "04-lld", title: "Low-level design" },
      { slug: "12-landscape-positioning", title: "Landscape and positioning" },
      { slug: "13-terminal-agents-survey", title: "Terminal agents survey" },
      { slug: "18-opencode-ui-inspirations", title: "OpenCode UI study" },
    ],
  },
  {
    id: "project",
    title: "Project",
    blurb: "Roadmaps, history and notes.",
    items: [
      { slug: "10-roadmap-risks-timeline", title: "Roadmap and risks" },
      { slug: "20-roadmap-improvements", title: "Improvement roadmap" },
      { slug: "26-opencode-tui-refinement", title: "TUI refinement" },
      { slug: "27-opencode-tui-parity", title: "TUI parity" },
      { slug: "22-motionlaunch", title: "MotionLaunch" },
    ],
  },
];
