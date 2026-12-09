# 17 — How to Connect an LLM Provider (step by step)

Golden rule: **keys live only in environment variables** — never in code,
never in chat. GIF reads them at startup; a missing/wrong key is caught by
`gif doctor` before you waste a run.

## 0. The universal pattern (any cloud provider)

```powershell
# 1) set the key for THIS terminal session (replace with your key)
$env:DEEPSEEK_API_KEY = "sk-..."
# 2) verify the connection (lists models / reports problems)
gif doctor -provider deepseek -model deepseek-chat
# 3) run
gif run -provider deepseek -model deepseek-chat -task "Fix the failing tests"
```

Persistent across terminals (Windows **User** environment):
```powershell
[Environment]::SetEnvironmentVariable("DEEPSEEK_API_KEY", "sk-...", "User")
# then open a NEW terminal tab
```

## 1. Provider table (env var → `-provider` → example `-model`)

| Provider flag | Key env var | Example model | Notes |
|---------------|------------|---------------|-------|
| `deepseek` | `DEEPSEEK_API_KEY` | `deepseek-chat` | China, cheap/strong |
| `qwen` | `DASHSCOPE_API_KEY` | `qwen-coder-plus` (check list) | China (Alibaba) |
| `glm` | `ZHIPU_API_KEY` | check list | China (Zhipu) |
| `kimi` | `MOONSHOT_API_KEY` | check list | China (Moonshot) |
| `openai` | `OPENAI_API_KEY` | `gpt-5-mini` class (check list) | USA |
| `anthropic` | `ANTHROPIC_API_KEY` | check list | USA (compat endpoint) |
| `google` | `GEMINI_API_KEY` | `gemini-…` (check list) | USA (OpenAI-compat endpoint) |
| `xai` | `XAI_API_KEY` | `grok-…` (check list) | USA Grok (`api.x.ai`) |
| `groq` | `GROQ_API_KEY` | check list | USA, very fast |
| `together` | `TOGETHER_API_KEY` | check list | USA open-model hosting |
| `fireworks` | `FIREWORKS_API_KEY` | check list | USA open-model hosting |
| `cerebras` | `CEREBRAS_API_KEY` | check list | USA ultra-fast inference |
| `perplexity` | `PERPLEXITY_API_KEY` | `sonar…` | USA, search-grounded |
| `cohere` | `COHERE_API_KEY` | `command-…` | Compatibility API |
| `github` | `GITHUB_TOKEN` | check list | GitHub Models (many vendors) |
| `huggingface` | `HF_TOKEN` | check list | Inference router |
| `azure` | `AZURE_OPENAI_API_KEY` + `AZURE_OPENAI_ENDPOINT` | your **deployment** name | USA/global; endpoint gets `/openai/v1`, key sent as `api-key` |
| `mistral` | `MISTRAL_API_KEY` | `codestral-latest` class | France/EU |
| `sarvam` | `SARVAM_API_KEY` | check list | India |
| `openrouter` | `OPENROUTER_API_KEY` | `deepseek/deepseek-chat` (vendor/model format) | One key → hundreds of models |
| `ollama` | *(none)* | your local tag, e.g. `qwen3.5-coder:latest` | Local, free (see §2) |
| `lmstudio` | *(none)* | local model id | Local, no key |
| `vllm` | *(none)* | served model id | Local/self-hosted, no key |
| `llamacpp` | *(none)* | served model id | Local `llama-server`, no key |
| `litellm` | `LITELLM_API_KEY` (optional) | proxy model id | Local gateway to any model |
| `custom` | any | any | needs `GIF_LLM_BASE_URL` |

Model **names rotate monthly** — never guess: `gif models -provider <name>`
prints the exact ids your key can use (that's also how `gif doctor` verifies).

## 2. Ollama (local — no key, works offline)

```powershell
ollama serve                                   # only if the server isn't already running
ollama pull qwen3.5-coder:latest               # if not installed (once)
gif models -provider ollama                    # see what's installed
gif doctor -provider ollama -model qwen3.5-coder:latest
gif run -tui -provider ollama -model qwen3.5-coder:latest
```
Non-default host: `$env:OLLAMA_HOST = "192.168.1.50:11434"` (host, host:port, or URL all accepted).
**Never pick embedding models** (`bge-m3`, `nomic-embed-text`) for chat — they
cannot call tools; `gif doctor` flags them as FAIL.

### Azure OpenAI

```powershell
$env:AZURE_OPENAI_ENDPOINT = "https://<your-resource>.openai.azure.com"
$env:AZURE_OPENAI_API_KEY  = "<key>"
gif models -provider azure
gif run -provider azure -model <deployment-name> -task "..."
```

The endpoint is expanded to `…/openai/v1` and the key is sent in the
`api-key` header (not `Authorization: Bearer`). `-model` is the **deployment
name**, not the underlying model id.

## 3. Alternatives to env vars per run

```powershell
$env:GIF_PROVIDER = "deepseek"      # default provider for all runs
$env:GIF_LLM_MODEL = "deepseek-chat"
$env:GIF_LLM_API_KEY = "sk-..."     # overrides the provider-specific var
gif run -task "..."                  # uses the env defaults
```
Any endpoint: `$env:GIF_LLM_BASE_URL = "https://your-gateway/v1"` + `-provider custom`.

## 4. Inside the TUI / REPL (slash commands)

```
/provider deepseek        set provider      /providers   list all
/model deepseek-chat      set model         /models      list ids for current provider
/status                   show current      /run <task>  execute now
```

## 5. Troubleshooting (what `gif doctor` detects)

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| `FAIL api key` | env var missing/misnamed | set the exact env from the table; new terminal if User-scoped |
| `FAIL model … not installed` (Ollama) | tag typo/not pulled | `ollama pull <tag>` or pick from `gif models` |
| `WARN endpoint … unreachable` | server down / wrong base URL / no network | `ollama serve`; check `GIF_LLM_BASE_URL`; check network |
| 401 errors at run time | key for wrong provider, or copied with spaces/quotes | re-copy key only; the key must match `-provider` |
| Model chats but never calls tools / loops | model lacks tool calling (tiny or embedding models) | switch to a coder/instruct model; GIF's loop-block + checker feedback will surface this fast |
| `WARN checker … pass -checker` | not a Go workspace | pass your real test command |

Full check list: `gif doctor -provider <name> -model <id>` exits non-zero on any FAIL.

## gif.yaml trust model

`gif.yaml` lives in the repository, so whoever wrote the repo controls it. GIF therefore splits its fields:

| Applies without trust | Needs `-trust-config` (or `GIF_TRUST_WORKSPACE_CONFIG=1`) |
|---|---|
| `provider`, `model`, `max_turns`, `context_tokens`, `websearch` | `checker` (runs a command), `base_url` (could redirect your API key), `mcp_servers` (spawns processes), `system_append` (prompt injection), `approve` (weakens approvals) |

The same rule covers `.gif/hooks.json` in a workspace: user-level `~/.gif/hooks.json` always loads, workspace hooks only when trusted.

`gif doctor` shows the outcome so a missing effect is never a mystery:

```
[PASS] gif.yaml                 applied: provider, model
[WARN] gif.yaml untrusted       ignored: checker — untrusted (pass -trust-config), mcp_servers — untrusted (pass -trust-config)
```

Run `gif doctor -trust-config` to preview what trust would enable.
