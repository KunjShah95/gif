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
  trigger: string;
  next: string;
  log: string;
};

export const healingLevels: HealingLevel[] = [
  {
    level: "L0",
    title: "Harness retry",
    body: "Transient 429s, timeouts and flakes get backoff with jitter. No model turn is spent on a network hiccup.",
    tag: "0 tokens",
    trigger: "a 429, timeout or flake",
    next: "escalates to L1 if it is still failing after 3 tries",
    log: "heal · llm_retry · attempt 2 · 429",
  },
  {
    level: "L1",
    title: "In-loop recovery",
    body: "A structured tool error comes back with a hint, so the next turn can correct itself instead of repeating the mistake.",
    tag: "1 turn",
    trigger: "a tool returns a structured error",
    next: "escalates to L2 if the checker still fails",
    log: "heal · loop_blocked · read_file · hint sent",
  },
  {
    level: "L2",
    title: "Reflection + retry",
    body: "A critic pass diagnoses why the step failed and revises the plan. Capped at three reflections per step.",
    tag: "max 3",
    trigger: "the checker keeps failing",
    next: "escalates to L3 if a loop or stall is detected",
    log: "heal · critic_reflect · attempt 1 of 3",
  },
  {
    level: "L3",
    title: "Checkpoint restore",
    body: "Roll the workspace back to the last good git snapshot and re-plan from evidence, not from a polluted context.",
    tag: "milliseconds",
    trigger: "a bad edit pollutes the workspace",
    next: "escalates to L4 if the strategy itself is wrong",
    log: "heal · checkpoint restored · seq 04",
  },
  {
    level: "L4",
    title: "Strategy switch",
    body: "The supervisor changes files, changes approach, or routes the work to another worker when the plan itself is wrong.",
    tag: "re-plan",
    trigger: "the plan itself is wrong",
    next: "escalates to L5 on a fatal error, budget or policy limit",
    log: "plan_replan · attempt 1 · new approach",
  },
  {
    level: "L5",
    title: "Graceful escalation",
    body: "A partial handoff: what is done, what remains, what is blocking. The run never dies silently with your work inside it.",
    tag: "human",
    trigger: "a fatal error, budget or policy limit",
    next: "ends the run with a handoff: done · remaining · blocker",
    log: "handoff · partial note kept · run stopped",
  },
];

export type SleepStep = { num: string; title: string; body: string; tag: string; log: string };

export const sleepSteps: SleepStep[] = [
  {
    num: "01",
    title: "Replay",
    body: "Read recent traces from .gif/runs. No LLM calls yet.",
    tag: "12 runs",
    log: "sleep · scanned 12 runs / 431 events",
  },
  {
    num: "02",
    title: "Extract",
    body: "Each failed step becomes a lesson: pattern, context, fix, evidence.",
    tag: "to lesson",
    log: "lesson · test-failure → use go test -short",
  },
  {
    num: "03",
    title: "Consolidate",
    body: "Merge duplicates, count evidence once per run, prune what stopped working. Capped at 100.",
    tag: "≤ 100",
    log: "lessons · +2 new · 1 reinforced · 1 pruned",
  },
  {
    num: "04",
    title: "Re-index",
    body: "Refresh the code graph for files that changed.",
    tag: "changed files",
    log: "index · 14 files refreshed · graph rebuilt",
  },
  {
    num: "05",
    title: "Probe",
    body: "Run cheap self-tests and log the deltas.",
    tag: "self-test",
    log: "probe · 3 of 3 passed · delta +2",
  },
  {
    num: "06",
    title: "Report",
    body: "Lessons added or pruned, index stats, probe results. The next run starts ahead.",
    tag: "next run",
    log: "report · top 5 lessons queued for the next run",
  },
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
