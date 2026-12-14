# 23 — Local data, privacy and sessions

GIF is built to keep everything on the machine it runs on. There is no
account, no telemetry, no analytics SDK, no crash upload and no cloud sync
in the codebase.

## What is stored, and where

Everything is written under the workspace you pass with `-workspace`
(default: the current directory):

```
<workspace>/.gif/
  runs/<run-id>/meta.json       task text, start time
  runs/<run-id>/events.jsonl    transcript: LLM text, tool calls + results
  runs/<run-id>/audit.jsonl     policy decisions for every tool call
  runs/<run-id>/checkpoints/    workspace snapshots taken before mutations
  index.json                   code index used by RAG-lite (gif index)
  lessons.json                 sleep-time consolidation notes (gif sleep)
```

TUI preferences (last provider/model, task history) live in the OS user
config directory: `%AppData%\gif\tui.json` on Windows,
`~/.config/gif/tui.json` on Linux, `~/Library/Application Support/gif/` on
macOS. API keys are never written there.

Inspect all of it with:

```powershell
gif privacy            # where data lives + what leaves the device
gif sessions           # past runs in this workspace (add -json for scripts)
```

`.gif/` is git-ignored by default. Delete the folder to erase every local
run, index, lesson and checkpoint.

## What leaves the device

Only the request you asked for:

- the selected **LLM provider** receives your prompts, message history,
  file excerpts and tool results as part of normal chat-completions calls;
- an optional **TTS/STT provider** receives text or audio when you enable
  `-speak`/`-voice` or the voice slash commands;
- `gif serve-a2a` / `gif delegate` send A2A requests only when you invoke
  them explicitly.

Nothing else is transmitted. Choosing a local provider (`ollama`,
`lmstudio`, `vllm`, `llamacpp`) keeps everything on-device, including the
model calls.

## Secrets

API keys come from environment variables (`GIF_LLM_API_KEY` or the
provider-specific variable listed by `gif providers`). `gif.yaml` may name
provider/model/endpoint but never needs a key. Transcripts are additionally
redacted on write: key-shaped strings and `Authorization` values are stored
as `***redacted***`.

## Sessions and resume

Every run is append-only JSONL, so it can be listed and continued later:

```powershell
gif sessions                                   # newest first
gif run -resume 20261206-101500-ab12cd34        # continue with past context
gif run -resume <id> -task "now add a test"     # same, with an explicit next step
gif run -resume <id> -tui                       # resume inside the TUI session
```

`-resume` rebuilds conversational history from the run's own transcript
(the last 20 assistant/tool messages) and starts a **new** run, so the old
transcript is never overwritten.

## Per-repository profiles

An optional `gif.yaml` in the workspace root sets defaults (see
`gif.yaml.example`). Precedence is always:

```
explicit command-line flag > environment variable > gif.yaml > built-in default
```

```yaml
provider: ollama
model: qwen3.5-coder:latest
checker: go test ./...
max_turns: 30
context_tokens: 120000
approve: false
```

Keys are deliberately not supported in the file.

## Workspace trust

Anything in a cloned repository that can run code or redirect traffic (`gif.yaml` executable fields, `.gif/hooks.json`) is ignored until you pass `-trust-config`. See "gif.yaml trust model" in [17-providers-how-to-connect.md](17-providers-how-to-connect.md); `gif doctor` lists what was ignored.
