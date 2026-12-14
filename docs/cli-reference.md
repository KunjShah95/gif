# CLI reference

All commands are subcommands of the single `gif` binary. Run `gif help` for the live list and `gif <command> -h` for every flag.

## Running tasks

| Command | Purpose |
|---|---|
| `gif run -task "..."` | Run one task non-interactively. |
| `gif run` | Interactive REPL with slash commands (`/help`, `/provider`, `/model`, `/attach`, `/run`, `/exit`). |
| `gif run -tui` | Full Bubble Tea session screen. |
| `gif run -plan -task "..."` | Plan-and-execute: a planner splits the task, workers run each step. |
| `gif run -p "..." -output-format json` | Headless mode for scripts and CI. |
| `gif run -resume RUNID` | Continue a past run from its local transcript. |
| `gif run -agent-mode plan` | Modes: `build` (default), `plan` (no edits), `readonly` (read tools only). Also `GIF_AGENT_MODE`. |

### `gif run` flags

| Flag | Meaning |
|---|---|
| `-workspace DIR` | Workspace root (default `.`). |
| `-provider NAME`, `-model NAME` | Choose the LLM. Providers: openai, openrouter, anthropic, google, xai, mistral, deepseek, qwen, glm, kimi, sarvam, ollama, custom. |
| `-checker "CMD"` | Verifiable stop condition. Defaults to `go test ./...` when `go.mod` exists. |
| `-max-turns N` | Turn budget (default 25). |
| `-max-usd X` | Stop when estimated spend passes X (also `GIF_MAX_USD`). |
| `-approve` | Auto-approve destructive-pattern commands. Still audited and checkpointed. |
| `-allow-tools`, `-deny-tools` | Restrict tools, e.g. `-allow-tools read_file,list_dir,grep` for read-only review, or `-deny-tools "run_command(rm *)"`. |
| `-sandbox` | Run shell tools with network off and a read-only filesystem outside the workspace (Linux and macOS; refused where unsupported). |
| `-coord` | Coordinator mode: background task sessions with a queue and restart recovery. |
| `-worker-model NAME` | Cheaper model for delegated task sessions. |
| `-mcp`, `-mcp-http URL` | Execute tools through an MCP subprocess or a remote MCP server. |
| `-image FILE` | Attach an image (repeatable). |
| `-speak`, `-voice` | Speak the answer, or dictate the task. |
| `-ablate LIST` | Switch off mechanisms (heal, retry, loopblock, detail, memory, rag) for experiments. |
| `-extension FILE` | Load a JavaScript extension (repeatable). Workspace extensions need `-trust-config`. See [JavaScript extensions](/docs/35-extensions). |
| `-trust-config` | Trust executable fields in the workspace `gif.yaml`. |
| `-fake`, `-script FILE` | Deterministic fake LLM for demos and tests. |

## Sessions and data

| Command | Purpose |
|---|---|
| `gif sessions [-json]` | List past runs. |
| `gif replay RUNID` | Re-run a recorded run offline in a disposable copy and diff it. |
| `gif stats [-json]` | Token, cost and token-savings totals. |
| `gif restore -run RUNID -seq N` | Restore the workspace to a checkpoint. |
| `gif privacy` | Show where data is stored and what leaves the device. |

## Providers and diagnostics

| Command | Purpose |
|---|---|
| `gif providers` | List supported providers. |
| `gif models [-provider NAME]` | List model ids (Ollama: local tags). |
| `gif doctor [-provider NAME -model ID]` | Diagnose keys, model, server, voice and terminal. |
| `gif auth login\|list\|logout` | Manage stored API keys. |
| `gif catalog [refresh\|info]` | Opt-in models.dev catalog with real limits and prices for budgets. |
| `gif update [-check] [-y] [-force]` | Check for and install the latest release. |

## Learning and skills

| Command | Purpose |
|---|---|
| `gif sleep` | Consolidate lessons from past runs. |
| `gif skills list\|view\|rm\|rollback\|curate\|export\|import` | Manage skills the agent learned. |
| `gif improve -real [-rounds N] [-evolve]` | Gated recursive self-improvement. |
| `gif index [-query "..."]` | Build the code index and a context pack. |

## Integration

| Command | Purpose |
|---|---|
| `gif serve-mcp` | Serve GIF's tools over MCP. |
| `gif mcp list\|add\|remove` | Manage external MCP servers in `gif.yaml`. |
| `gif acp` | Editor integration over the Agent Client Protocol. See [Editor integration](/docs/33-ide-integration). |
| `gif serve-api [-port N]` | Token-protected loopback HTTP API with an OpenAPI spec: start runs, stream events. |
| `gif rpc` | Newline-JSON RPC over stdin/stdout (prompt, abort). |
| `gif attach [-task ... \| -run ID \| -list]` | Thin client for `gif serve-api`. |
| `gif serve-a2a`, `gif a2a-card`, `gif delegate` | Agent-to-agent serving and delegation. |
| `gif package validate\|install\|list\|remove\|cost\|catalog` | Plugin packages: skills, commands, hooks and MCP servers. |

## Evaluation and release

| Command | Purpose |
|---|---|
| `gif eval [-tasks DIR]` | Run the golden-task suite. See [Harness and evals](/docs/25-harness-evals-selflearning). |
| `gif evaltable -o table.md reports/*.json` | Merge eval reports into an ablation table. |
| `gif packaging -version X.Y.Z -checksums FILE -out DIR` | Render Homebrew, Scoop and Winget manifests. |

## Voice

`gif tts -text "..." [-out f.mp3] [-play]` and `gif stt -file recording.wav`.
