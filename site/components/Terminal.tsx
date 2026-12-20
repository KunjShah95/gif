"use client";

import { useReducedMotion } from "framer-motion";
import { useCallback, useEffect, useRef, useState, type KeyboardEvent } from "react";
import { terminalScript, type TerminalTone } from "@/lib/data";

type TermLine = {
  id: number;
  kind: "command" | "output";
  text: string;
  tone?: TerminalTone;
};

type OutLine = Omit<TermLine, "id">;

const PROMPT = "~/gif";
const VISIBLE_LINES = 15;

const toneClass: Record<TerminalTone, string> = {
  cmd: "c-cmd",
  dim: "c-dim",
  fail: "c-fail",
  ok: "c-ok",
  heal: "c-heal",
  base: "",
};

const bootCommand: OutLine = { kind: "command", text: "gif run -tui" };
const bootLines: OutLine[] = [
  bootCommand,
  ...terminalScript.map((line) => ({
    kind: "output" as const,
    text: line.text,
    tone: line.tone,
  })),
];

const helpLines: OutLine[] = [
  { kind: "output", text: "GIF 0.13.0 · Go Intelligent Fixer", tone: "ok" },
  { kind: "output", text: "", tone: "dim" },
  { kind: "output", text: "  gif run -tui     start an interactive session", tone: "base" },
  { kind: "output", text: "  gif doctor       check provider, model, checker, TTY", tone: "base" },
  { kind: "output", text: "  gif providers    list registered providers", tone: "base" },
  { kind: "output", text: "  gif models       browse the model catalog", tone: "base" },
  { kind: "output", text: "  gif privacy      what stays local, what leaves", tone: "base" },
  { kind: "output", text: "  gif sleep        consolidate lessons offline", tone: "base" },
  { kind: "output", text: "  gif improve      self-improve, gated by evals", tone: "base" },
  { kind: "output", text: "  gif skills       inspect what it has learned", tone: "base" },
  { kind: "output", text: "  gif acp          serve the agent to an editor", tone: "base" },
  { kind: "output", text: "  gif update       install latest release, checksum-verified", tone: "base" },
  { kind: "output", text: "  clear            clear the screen", tone: "dim" },
  { kind: "output", text: "  ls · pwd         inspect this workspace", tone: "dim" },
];

const doctorLines: OutLine[] = [
  { kind: "output", text: "gif doctor · relayops", tone: "ok" },
  { kind: "output", text: "  provider   ollama (local)" },
  { kind: "output", text: "  endpoint   http://localhost:11434   ✓ reachable" },
  { kind: "output", text: "  model      qwen3.5-coder:latest     ✓ loaded" },
  { kind: "output", text: "  checker    go test ./...            ✓ go.mod found" },
  { kind: "output", text: "  tty        interactive             ✓" },
  { kind: "output", text: "  workspace  C:\\RELAYOPS              ✓ writable" },
  { kind: "output", text: "  binary     gif 0.13.0               ✓ current" },
  { kind: "output", text: "all checks passed", tone: "ok" },
];

const providerLines: OutLine[] = [
  { kind: "output", text: "provider registry · 28 registered", tone: "ok" },
  { kind: "output", text: "  US       openai · anthropic · gemini · groq · xai" },
  { kind: "output", text: "  China    deepseek · qwen · glm · kimi · minimax" },
  { kind: "output", text: "  Europe   mistral" },
  { kind: "output", text: "  India    sarvam" },
  { kind: "output", text: "  Local    ollama · vllm · llama.cpp · lmstudio" },
  { kind: "output", text: "gif models to browse the catalog", tone: "dim" },
];

const modelLines: OutLine[] = [
  { kind: "output", text: "model catalog", tone: "ok" },
  { kind: "output", text: "  ollama     qwen3.5-coder:latest" },
  { kind: "output", text: "  deepseek   deepseek-chat" },
  { kind: "output", text: "  openai     gpt-5-codex" },
  { kind: "output", text: "  anthropic  claude-sonnet" },
  { kind: "output", text: "gif models -provider ollama to filter", tone: "dim" },
];

const privacyLines: OutLine[] = [
  { kind: "output", text: "data stays on this machine", tone: "ok" },
  { kind: "output", text: "  sessions · traces · lessons   .gif/ plain files, local" },
  { kind: "output", text: "  config                        gif.yaml" },
  { kind: "output", text: "leaves the device" },
  { kind: "output", text: "  only the prompts and file context you send to your provider" },
  { kind: "output", text: "  no telemetry · no analytics", tone: "dim" },
];

const sleepLines: OutLine[] = [
  { kind: "output", text: "sleep cycle", tone: "ok" },
  { kind: "output", text: "  replay       recent traces" },
  { kind: "output", text: "  extract      lessons from failed steps" },
  { kind: "output", text: "  consolidate  merge · score · prune" },
  { kind: "output", text: "  re-index     refresh the code graph" },
  { kind: "output", text: "  probe        cheap self-tests" },
  { kind: "output", text: "  report       next run injects the top lessons" },
  { kind: "output", text: "  auto-learn   same, after each run · no model calls", tone: "dim" },
];

const improveLines: OutLine[] = [
  { kind: "output", text: "gif improve · dry run", tone: "ok" },
  { kind: "output", text: "  needs       mined from real usage" },
  { kind: "output", text: "  propose     tighten the loop-guard skill" },
  { kind: "output", text: "  evaluate    dev split · held-out never trained on" },
  { kind: "output", text: "  decision    keep on a real improvement only" },
  { kind: "output", text: "  write       nothing applied in dry run", tone: "dim" },
];

const skillLines: OutLine[] = [
  { kind: "output", text: "skills · .gif/skills", tone: "ok" },
  { kind: "output", text: "  go-test-timeout     ✓ kept" },
  { kind: "output", text: "  loop-guard          ✓ kept" },
  { kind: "output", text: "  mcp-tool-repair     ⚠ failing" },
  { kind: "output", text: "gif skills view go-test-timeout", tone: "dim" },
];

const evalLines: OutLine[] = [
  { kind: "output", text: "eval · golden tasks", tone: "ok" },
  { kind: "output", text: "  cards       60 · checkers run on Windows/macOS/Linux" },
  { kind: "output", text: "  split       dev (held-out never feeds learning)" },
  { kind: "output", text: "  repeat      pass@1/pass@k per card" },
  { kind: "output", text: "  flaky       quarantined to evals/quarantine.txt" },
  { kind: "output", text: "  report      JSON written to evals/reports", tone: "dim" },
];

const updateLines: OutLine[] = [
  { kind: "output", text: "gif update", tone: "ok" },
  { kind: "output", text: "  latest      gif 0.13.0 (current)" },
  { kind: "output", text: "  check       sha256 verified against checksums.txt" },
  { kind: "output", text: "  install     binary replaced in place · -check to only look", tone: "dim" },
];

const shellCompletions = ["gif", "help", "clear", "ls", "pwd"];
const gifCompletions = [
  "gif run -tui",
  "gif doctor",
  "gif providers",
  "gif models",
  "gif privacy",
  "gif sleep",
  "gif improve",
  "gif skills",
  "gif eval",
  "gif acp",
  "gif update",
  "gif --version",
];

export function Terminal() {
  const reduce = useReducedMotion();
  const [lines, setLines] = useState<TermLine[]>(() => [{ ...bootCommand, id: 0 }]);
  const [input, setInput] = useState("");
  const [history, setHistory] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);

  const idRef = useRef(bootLines.length);
  const interacted = useRef(false);
  const inputRef = useRef<HTMLInputElement>(null);
  const timers = useRef<number[]>([]);
  const historyIndex = useRef(-1);
  const draft = useRef("");

  const append = useCallback((line: OutLine) => {
    setLines((prev) => [...prev, { ...line, id: idRef.current++ }]);
  }, []);

  const clearTimers = useCallback(() => {
    timers.current.forEach((timer) => window.clearTimeout(timer));
    timers.current = [];
  }, []);

  useEffect(() => clearTimers, [clearTimers]);

  // Autoplay the boot script line by line, then loop it. Stops as soon as the
  // visitor takes over by running a command (or pressing Ctrl+C).
  useEffect(() => {
    if (reduce) {
      setLines(bootLines.map((line, index) => ({ ...line, id: index })));
      return;
    }
    const playBoot = () => {
      if (interacted.current) return;
      setLines([{ ...bootCommand, id: idRef.current++ }]);
      setBusy(true);
      terminalScript.forEach((line, index) => {
        const timer = window.setTimeout(
          () => {
            if (interacted.current) return;
            append({ kind: "output", text: line.text, tone: line.tone });
            if (index === terminalScript.length - 1) setBusy(false);
          },
          500 + index * 430,
        );
        timers.current.push(timer);
      });
      const restart = window.setTimeout(playBoot, 500 + terminalScript.length * 430 + 7000);
      timers.current.push(restart);
    };
    playBoot();
    return clearTimers;
  }, [append, clearTimers, reduce]);

  const play = useCallback(
    (output: OutLine[], gap = 55) => {
      clearTimers();
      if (!output.length) {
        setBusy(false);
        return;
      }

      if (reduce) {
        output.forEach(append);
        setBusy(false);
        return;
      }

      setBusy(true);
      output.forEach((line, index) => {
        const timer = window.setTimeout(() => {
          append(line);
          if (index === output.length - 1) setBusy(false);
        }, index * gap);
        timers.current.push(timer);
      });
    },
    [append, clearTimers, reduce],
  );

  const run = useCallback(
    (raw: string) => {
      const command = raw.trim().replace(/\s+/g, " ");
      if (!command) return;
      interacted.current = true;

      append({ kind: "command", text: command });
      setHistory((prev) => [command, ...prev.filter((item) => item !== command)].slice(0, 50));
      setInput("");
      historyIndex.current = -1;
      draft.current = "";

      const key = command.toLowerCase();

      if (key === "clear") {
        clearTimers();
        setLines([]);
        setBusy(false);
        return;
      }

      if (key === "gif run -tui" || key === "gif run") {
        play(
          terminalScript.map((line) => ({
            kind: "output" as const,
            text: line.text,
            tone: line.tone,
          })),
          60,
        );
        return;
      }

      if (key === "gif doctor") return play(doctorLines, 45);
      if (key === "gif providers") return play(providerLines, 45);
      if (key === "gif models") return play(modelLines, 45);
      if (key === "gif privacy") return play(privacyLines, 45);
      if (key === "gif sleep") return play(sleepLines, 45);
      if (key === "gif improve" || key === "gif improve -dry-run") return play(improveLines, 45);
      if (key === "gif skills") return play(skillLines, 45);
      if (key === "gif eval") return play(evalLines, 45);
      if (key === "gif update" || key === "gif update -check") return play(updateLines, 45);
      if (key === "gif acp") {
        return play(
          [
            { kind: "output", text: "gif acp · Agent Client Protocol on stdio", tone: "ok" },
            { kind: "output", text: "  initialize   protocol v1" },
            { kind: "output", text: "  session      workspace opened" },
            { kind: "output", text: "  waiting for the editor to send a prompt", tone: "dim" },
          ],
          45,
        );
      }
      if (key === "gif --version" || key === "gif -v") {
        return play([{ kind: "output", text: "gif 0.13.0 · go1.27.4 windows/amd64", tone: "ok" }]);
      }

      if (key === "help" || key === "gif" || key === "gif --help") return play(helpLines, 30);

      if (key === "ls") {
        return play([
          {
            kind: "output",
            text: "CHANGELOG.md  LICENSE  README.md  cmd/  docs/  evals/  gif.yaml.example  go.mod  go.sum  internal/",
          },
        ]);
      }

      if (key === "pwd") return play([{ kind: "output", text: "C:\\RELAYOPS" }]);
      if (key === "whoami") return play([{ kind: "output", text: "kunj" }]);

      play(
        [
          { kind: "output", text: `gif: unknown command "${command.split(" ")[0]}"`, tone: "fail" },
          { kind: "output", text: "hint: type help for available commands", tone: "dim" },
        ],
        60,
      );
    },
    [append, clearTimers, play],
  );

  const takeOver = () => {
    if (interacted.current) return;
    interacted.current = true;
    clearTimers();
    setBusy(false);
  };

  const complete = () => {
    const parts = input.split(" ");
    if (parts.length === 1) {
      const matches = shellCompletions.filter((item) => item.startsWith(parts[0]));
      if (matches.length === 1) setInput(`${matches[0]} `);
      else if (matches.length > 1) append({ kind: "output", text: matches.join("  "), tone: "dim" });
      return;
    }

    if (parts[0] === "gif") {
      const matches = gifCompletions.filter((item) => item.startsWith(input));
      if (matches.length === 1) setInput(matches[0]);
      else if (matches.length > 1) {
        append({
          kind: "output",
          text: matches.map((item) => item.replace("gif ", "")).join("  "),
          tone: "dim",
        });
      }
    }
  };

  const onKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key === "Enter") {
      takeOver();
      // run even if we were mid-autoplay (state update is async)
      run(input);
      return;
    }

    if (event.key === "Tab") {
      event.preventDefault();
      takeOver();
      complete();
      return;
    }

    if (event.key === "ArrowUp") {
      event.preventDefault();
      if (!history.length) return;
      if (historyIndex.current === -1) draft.current = input;
      historyIndex.current = Math.min(historyIndex.current + 1, history.length - 1);
      setInput(history[historyIndex.current]);
      return;
    }

    if (event.key === "ArrowDown") {
      event.preventDefault();
      if (historyIndex.current <= 0) {
        historyIndex.current = -1;
        setInput(draft.current);
        return;
      }
      historyIndex.current -= 1;
      setInput(history[historyIndex.current]);
      return;
    }

    if (event.ctrlKey && event.key.toLowerCase() === "c") {
      event.preventDefault();
      setInput("");
      interacted.current = true;
      if (busy) {
        clearTimers();
        append({ kind: "output", text: "^C", tone: "dim" });
        setBusy(false);
      }
      return;
    }

    if (event.ctrlKey && event.key.toLowerCase() === "l") {
      event.preventDefault();
      setLines([]);
    }
  };

  return (
    <div className="term-wrap">
      <div className="term" onClick={() => inputRef.current?.focus()}>
        <div className="term-head" aria-hidden="true">
          <span className="term-title">gif / interactive session</span>
          <span className="term-head-right">ollama · qwen3.5-coder</span>
        </div>
        <div
          className="term-body"
          role="log"
          aria-live="polite"
          aria-label="GIF terminal session"
        >
          {lines.slice(-VISIBLE_LINES).map((line) =>
            line.kind === "command" ? (
              <span key={line.id} className="tl term-command">
                <span className="term-ps1">{PROMPT}</span>
                <span className="term-sigil"> $ </span>
                {line.text}
              </span>
            ) : (
              <span key={line.id} className={`tl ${line.tone ? toneClass[line.tone] : ""}`.trim()}>
                {line.text || "\u00a0"}
              </span>
            ),
          )}
        </div>

        <div className="term-prompt-bar">
          <span className="term-ps1">{PROMPT}</span>
          <span className="term-sigil">$</span>
          <input
            ref={inputRef}
            className="term-input"
            value={input}
            onChange={(event) => {
              takeOver();
              setInput(event.target.value);
            }}
            onFocus={takeOver}
            onKeyDown={onKeyDown}
            aria-label="Terminal command"
            autoComplete="off"
            autoCapitalize="off"
            autoCorrect="off"
            spellCheck={false}
            placeholder={busy ? "running ? ctrl+c to cancel" : "type a command ? tab completes"}
          />
        </div>
      </div>
    </div>
  );
}
