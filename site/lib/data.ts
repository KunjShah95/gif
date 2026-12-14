export type TerminalTone = "cmd" | "dim" | "fail" | "ok" | "heal" | "base";

export type TerminalLine = {
  text: string;
  tone: TerminalTone;
};

export const terminalScript: TerminalLine[] = [
  { text: "gif · go.mod · checker: go test ./...", tone: "dim" },
  { text: "plan 3 steps", tone: "dim" },
  { text: "  1 reproduce the handler", tone: "dim" },
  { text: "  2 patch the loop guard", tone: "dim" },
  { text: "  3 verify with the checker", tone: "dim" },
  { text: "exec go test ./...", tone: "base" },
  { text: "  FAIL loop_test.go:118", tone: "fail" },
  { text: "  expected 3 turns, got 5", tone: "fail" },
  { text: "heal loop detected · restore checkpoint 04", tone: "heal" },
  { text: "  re-plan · +1 lesson queued", tone: "dim" },
  { text: "exec go test ./...", tone: "base" },
  { text: "  ok github.com/KunjShah95/gif", tone: "ok" },
  { text: "done verified · checker passed", tone: "ok" },
  { text: "sleep queued · lessons pending", tone: "dim" },
];

export type HealingLevel = {
  level: string;
  title: string;
  body: string;
  tag: string;
};

export const healingLevels: HealingLevel[] = [
  {
    level: "L0",
    title: "Harness retry",
    body: "Transient 429s, timeouts and flakes get backoff with jitter. No model turn is spent on a network hiccup.",
    tag: "0 tokens",
  },
  {
    level: "L1",
    title: "In-loop recovery",
    body: "A structured tool error comes back with a hint, so the next turn can correct itself instead of repeating the mistake.",
    tag: "1 turn",
  },
  {
    level: "L2",
    title: "Reflection + retry",
    body: "A critic pass diagnoses why the step failed and revises the plan. Capped at three reflections per step.",
    tag: "capped",
  },
  {
    level: "L3",
    title: "Checkpoint restore",
    body: "Roll the workspace back to the last good git snapshot and re-plan from evidence, not from a polluted context.",
    tag: "milliseconds",
  },
  {
    level: "L4",
    title: "Strategy switch",
    body: "The supervisor changes files, changes approach, or routes the work to another worker when the plan itself is wrong.",
    tag: "re-plan",
  },
  {
    level: "L5",
    title: "Graceful escalation",
    body: "A partial handoff: what is done, what remains, what is blocking. The run never dies silently with your work inside it.",
    tag: "human",
  },
];

export type SleepStep = { num: string; title: string; body: string };

export const sleepSteps: SleepStep[] = [
  { num: "01", title: "Replay", body: "Read recent traces. No LLM calls yet." },
  { num: "02", title: "Extract", body: "Each failed step becomes a lesson: pattern, context, fix, evidence." },
  { num: "03", title: "Consolidate", body: "Merge duplicates. Score by outcome. Prune what stopped working." },
  { num: "04", title: "Re-index", body: "Refresh the code graph for files that changed." },
  { num: "05", title: "Probe", body: "Run cheap self-tests and log the deltas." },
  { num: "06", title: "Report", body: "Lessons added or pruned, index stats, probe results." },
];

export const providers = [
  "OpenAI",
  "Anthropic",
  "Google Gemini",
  "xAI",
  "Groq",
  "Mistral",
  "DeepSeek",
  "Qwen",
  "Zhipu GLM",
  "Moonshot Kimi",
  "MiniMax",
  "Sarvam",
  "Ollama",
  "Azure",
  "GitHub Models",
  "Hugging Face",
  "Together",
  "Fireworks",
  "Cerebras",
  "Perplexity",
  "Cohere",
  "vLLM",
  "llama.cpp",
  "LM Studio",
  "LiteLLM",
  "OpenRouter",
];

export type CodeSegment = { text: string; tone?: "cm" | "hl" | "dim" };
export type CodeLine = CodeSegment[];

export type InstallTab = {
  id: string;
  label: string;
  lines: CodeLine[];
  foot: { left: string; right: string };
};

export const installTabs: InstallTab[] = [
  {
    id: "go",
    label: "Go install",
    lines: [
      [{ text: "# one command, if you already have Go", tone: "cm" }],
      [{ text: "go install github.com/KunjShah95/gif/cmd/gif@latest" }],
      [],
      [{ text: "# verify keys, models, checker and TTY", tone: "cm" }],
      [{ text: "gif doctor" }],
      [],
      [{ text: "# start a session in any repository", tone: "cm" }],
      [{ text: "gif run -tui" }],
    ],
    foot: { left: "offline tests · deterministic fake LLM", right: "no API key required" },
  },
  {
    id: "release",
    label: "Release binary",
    lines: [
      [{ text: "# download the archive for your OS from Releases,", tone: "cm" }],
      [{ text: "# unzip, then put gif (gif.exe on Windows) on PATH", tone: "cm" }],
      [],
      [{ text: "gif doctor" }],
      [
        { text: "gif run -tui " },
        { text: "-provider", tone: "dim" },
        { text: " ollama " },
        { text: "-model", tone: "dim" },
        { text: " qwen3.5-coder:latest" },
      ],
      [],
      [{ text: "# later: update in place, sha256-verified against the release", tone: "cm" }],
      [{ text: "gif update" }],
    ],
    foot: { left: "single static binary", right: "Windows · macOS · Linux" },
  },
  {
    id: "source",
    label: "From source",
    lines: [
      [{ text: "git clone https://github.com/KunjShah95/gif" }],
      [{ text: "cd", tone: "hl" }, { text: " gif" }],
      [{ text: "go build -o gif ./cmd/gif" }],
      [],
      [{ text: "# build, vet, test, then run the golden suite", tone: "cm" }],
      [{ text: "go build ./... && go vet ./... && go test ./..." }],
      [{ text: "./gif eval -tasks evals/tasks" }],
    ],
    foot: { left: "Go ≥ 1.27", right: "MIT" },
  },
];
