# 24 — Multi-Provider Support, OpenCode-Grade (gif 0.8.0)

Benchmark: OpenCode's provider system (75+ providers via models.dev, auth
store, per-provider options, model catalog with limits/cost/capabilities,
fuzzy model picker). GIF now implements the same *shape* in Go:

## Registry (28 built-in providers)

US/aggregators: openai, openrouter, anthropic, google, xai, groq, together,
fireworks, cerebras, perplexity, github (GitHub Models), huggingface, azure
(api-key header + `AZURE_OPENAI_ENDPOINT`). Canada/Global: cohere.
France/EU: mistral. China: deepseek, qwen, glm, zai, kimi, minimax.
India: sarvam. Local: ollama (native `/api/chat`), lmstudio, vllm,
llamacpp, litellm proxy, custom (any OpenAI-compatible base URL).
`gif providers` lists them all with regions and key env names.

## Key resolution order (first hit wins)

1. `GIF_LLM_API_KEY` env
2. Provider env var (e.g. `DEEPSEEK_API_KEY`, `DASHSCOPE_API_KEY`)
3. **Auth store** — `gif auth login -provider <name>` saves to
   `<UserConfigDir>/gif/auth.json` (0600, never printed; `GIF_CONFIG_DIR`
   overrides the directory). `gif auth list` shows sources, `gif auth logout`
   removes. Env vars always beat the store, so CI keys win over saved ones.

`gif doctor` reports the exact source (`found via env …, via auth store …`)
and fails with the fix (`gif auth login -provider …`) when nothing is set.

## Model catalog

`llm.ListModelInfos` merges the provider's **live** model list with a
curated catalog (context/output limits, tool_call/vision/reasoning flags,
USD per-1M pricing where known, family-prefix rules otherwise; embedding
models are detected and marked non-chat). `gif models -provider <name>`
prints the enriched table; the TUI `/models` picker lists the same ids.
Catalog metadata is approximate — the live endpoint always wins for ids.

## Config (gif.yaml, per-repo)

Optional workspace `gif.yaml` (see `gif.yaml.example`): provider, model,
base_url, checker, max_turns, context_tokens, approve, system_append.
Precedence: flag > env > gif.yaml > default. Keys are **never** read from
gif.yaml (auth store / env only — docs/23 privacy model).
`ResolveClientWithBase` applies the profile's base_url override.

## Endpoint overrides per provider

`GIF_LLM_BASE_URL` wins globally; provider-specific endpoint envs
(e.g. Azure) and `OLLAMA_HOST` (any form: host, host:port, URL ±/v1)
normalise automatically. Custom gateways: `-provider custom` +
`GIF_LLM_BASE_URL=https://your-gateway/v1`.

## Verify a connection (any provider)

```powershell
gif auth login -provider deepseek          # or set $env:DEEPSEEK_API_KEY
gif doctor -provider deepseek -model deepseek-chat   # key + endpoint + model checks
gif models -provider deepseek              # exact ids + catalog columns
gif run -tui -provider deepseek -model deepseek-chat # session prompt; /provider /model switch live
```

Deliberate non-goals vs OpenCode: no OAuth flows for subscription plans
(ChatGPT Pro/Claude Pro/Copilot device auth) and no npm provider plugins —
keys are BYOK env/auth-store only, which keeps GIF usable with every
provider above including fully-local ones.
