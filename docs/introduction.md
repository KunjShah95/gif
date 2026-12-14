# Introduction

GIF (Go Intelligent Fixer) is an open-source coding agent for your terminal. It reads your repository, edits files, runs your tests, and keeps going until a verifiable check passes. When a step fails, it restores the workspace to the last good checkpoint and tries a different approach instead of piling more changes on top of a broken state.

It ships as one static Go binary for Windows, macOS and Linux. There is no daemon, no account, and no telemetry.

## What makes it different

| Idea | What it means in practice |
|---|---|
| Checkpoint before every change | Each file-changing tool call is preceded by a git checkpoint. A failed step rolls back; it does not accumulate damage. |
| Verified completion | A run ends when your checker (`go test ./...`, `npm test`, anything) passes, not when the model says it is done. |
| Six healing levels | Retry, in-loop recovery, reflection, checkpoint restore, strategy switch, then graceful escalation, cheapest first. |
| Sleep-time learning | `gif sleep` distils lessons from past runs into a local file. No model weights change, and every lesson is reversible. |
| Any model | 28 providers plus any OpenAI-compatible endpoint. Local models work through Ollama, vLLM and llama.cpp. |
| Local by default | Sessions, traces and lessons live in local SQLite. `gif privacy` lists exactly what can leave the machine. |

## How a run works

1. You give GIF a task, in the TUI, the REPL, or `gif run -task "..."`.
2. The agent loop plans, calls tools (read, search, edit, run commands, MCP tools) and observes the results.
3. Every mutating call is checkpointed. Destructive shell commands are gated by the permission policy.
4. After each attempt the checker runs. Green ends the run; red feeds the failure back into the loop.
5. If the same approach keeps failing, GIF restores the checkpoint and switches strategy, then escalates to you with a precise summary rather than looping forever.

## Where to go next

- [Quickstart](/docs/quickstart): install, connect a model, and fix a failing test in about five minutes.
- [Install and run](/docs/21-install-and-run): every install path, including from source.
- [CLI reference](/docs/cli-reference): every command and flag.
- [Configuration](/docs/configuration): `gif.yaml`, environment variables, permissions and the trust model.
- [Agent loop and patterns](/docs/05-agent-loop-and-patterns): how the loop is built.

> [!NOTE]
> GIF is young. The design documents under **Design and research** describe decisions and measurements, including what has and has not been validated against real models.
