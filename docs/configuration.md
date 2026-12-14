# Configuration

Every setting follows one precedence order: explicit flag, then environment variable, then `gif.yaml`, then the built-in default.

## `gif.yaml`

Put it in the repository root. A starting point is `gif.yaml.example` in the repo.

```yaml
provider: ollama
model: qwen3.5-coder:latest
checker: go test ./...
max_turns: 30
context_tokens: 120000
approve: false
system_append: Keep changes small and run the tests before finishing.
websearch: duckduckgo
mcp_servers:
  - filesystem: npx -y "@modelcontextprotocol/server-filesystem" .
  - remote: http://127.0.0.1:8765
```

| Key | Meaning |
|---|---|
| `provider`, `model` | Default LLM. |
| `base_url` | Override the OpenAI-compatible endpoint. |
| `checker` | Command whose success ends a run. |
| `max_turns`, `context_tokens` | Turn and context budgets. |
| `approve` | Auto-approve destructive-pattern commands. |
| `system_append` | Extra guidance appended to every run. |
| `websearch` | Opt-in web access: duckduckgo, searxng, brave, tavily or exa. |
| `mcp_servers` | External MCP tool servers, by stdio command or HTTP URL. |

API keys never go in `gif.yaml`. Use environment variables or `gif auth login`.

## Trust model

`gif.yaml` lives in the repository, so whoever wrote the repo controls it. GIF splits its fields accordingly.

| Applies without trust | Needs `-trust-config` or `GIF_TRUST_WORKSPACE_CONFIG=1` |
|---|---|
| `provider`, `model`, `max_turns`, `context_tokens`, `websearch` | `checker`, `base_url`, `mcp_servers`, `system_append`, `approve` |

> [!WARNING]
> Only trust a workspace config you have read. `checker` runs a command, `base_url` could redirect your API key, and `mcp_servers` spawns processes.

`gif doctor` prints which fields were applied and which were ignored, so a missing effect is never a mystery.

## Environment variables

| Variable | Purpose |
|---|---|
| `GIF_PROVIDER`, `GIF_LLM_MODEL` | Provider and model. |
| `GIF_LLM_BASE_URL`, `GIF_LLM_API_KEY` | Custom endpoint and key. |
| `OPENAI_API_KEY`, `DEEPSEEK_API_KEY`, `MISTRAL_API_KEY`, `GEMINI_API_KEY`, `XAI_API_KEY`, `OPENROUTER_API_KEY`, `SARVAM_API_KEY` | Provider keys. |
| `GIF_MAX_USD` | Per-run spend cap. |
| `GIF_WEBSEARCH` | Web search backend. |
| `GIF_TTS_PROVIDER`, `GIF_STT_PROVIDER`, `GIF_TTS_MODEL`, `GIF_STT_MODEL`, `GIF_AUDIO_LANG` | Voice. |
| `GIF_TRUST_WORKSPACE_CONFIG` | Trust workspace `gif.yaml` and hooks. |

## Permissions

Persisted rules live in `~/.gif/settings.json` and `.gif/settings.json`:

```json
{ "permissions": { "allow": ["run_command(go test*)"], "ask": [], "deny": ["run_command(rm *)"] } }
```

Rules are `tool` or `tool(glob)`. Deny beats ask beats allow. An allow rule only pre-approves what the policy would ask about; it never lifts a hard denial such as secrets or a workspace escape. Workspace `allow` rules need `-trust-config`; workspace `ask` and `deny` always apply. Manage them in the TUI with `/permissions`. Details: [Token, attention and leverage parity](/docs/32-token-attention-leverage-parity).

## Hooks

`~/.gif/hooks.json` always loads. `.gif/hooks.json` in a workspace loads only when the workspace is trusted.

## Where data lives

Run `gif privacy` for the authoritative list. See [Local data and privacy](/docs/23-local-data-and-privacy).
