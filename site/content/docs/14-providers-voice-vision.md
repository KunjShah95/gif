# 14 — Providers, Voice (TTS/STT), Vision, and the Bubble Tea TUI

Implemented in gif 0.2.0. Code: `internal/llm/providers.go`, `internal/audio/`,
`internal/tui/`, `cmd/gif` flags `-provider -tui -image -speak -voice`.

## 1. Model providers (any OpenAI-compatible endpoint)

One `HTTPClient` (`POST /chat/completions`) serves the registry; `-provider`
or `GIF_PROVIDER` selects, keys come from provider envs or `GIF_LLM_API_KEY`,
`GIF_LLM_BASE_URL` overrides any endpoint (custom gateways included).

| Provider | Region | Endpoint basis | Key env |
|----------|--------|---------------|---------|
| openai | USA | api.openai.com/v1 | OPENAI_API_KEY |
| openrouter | USA aggregator | openrouter.ai/api/v1 | OPENROUTER_API_KEY |
| anthropic | USA | api.anthropic.com/v1 (compat) | ANTHROPIC_API_KEY |
| google (Gemini) | USA | generativelanguage.googleapis.com/v1beta/openai | GEMINI_API_KEY |
| xai (Grok) | USA | api.x-ai.com/v1 | XAI_API_KEY |
| groq | USA inference | api.groq.com/openai/v1 | GROQ_API_KEY |
| mistral | France/EU | api.mistral.ai/v1 | MISTRAL_API_KEY |
| deepseek | China | api.deepseek.com | DEEPSEEK_API_KEY |
| qwen | China | dashscope intl compatible-mode | DASHSCOPE_API_KEY |
| glm | China | open.bigmodel.cn/api/paas/v4 | ZHIPU_API_KEY |
| kimi | China | api.moonshot.ai/v1 | MOONSHOT_API_KEY |
| sarvam | India | api.sarvam.ai/v1 | SARVAM_API_KEY |
| ollama / lmstudio | Local | localhost:11434 / 1234 | — |
| custom | Any | GIF_LLM_BASE_URL | any |

```powershell
$env:GIF_LLM_MODEL="deepseek-chat"; $env:DEEPSEEK_API_KEY="..."
gif run -tui -task "Fix the failing tests"
gif providers   # list registry
```

Model *names* are never hard-coded (they rotate monthly); `-model` is yours.

## 2. Voice

| Direction | Backend | Env | Notes |
|-----------|---------|-----|-------|
| **TTS out** (`-speak`, `gif tts`, TUI ctrl+t) | OpenAI-compat `/audio/speech` (OpenAI/Groq/Mistral…) or Sarvam Bulbul | GIF_TTS_PROVIDER/MODEL/VOICE | Windows WAV playback via SoundPlayer when ffplay absent; audio always saved to a file path that is printed |
| **STT in** (`-voice`, `gif stt`, TUI ctrl+r) | OpenAI-compat `/audio/transcriptions` (Whisper/Voxtral…) or Sarvam Saarika | GIF_STT_PROVIDER/MODEL, GIF_AUDIO_LANG (e.g. hi-IN) | Mic capture via ffmpeg (present here: 6.1.1); Windows dshow `Microphone`, macOS avfoundation, Linux pulse; override with GIF_RECORD_CMD / GIF_PLAY_CMD |

Sarvam is the Indian-language path: set `GIF_TTS_PROVIDER=sarvsam` (i.e.
`sarvam`) and `GIF_AUDIO_LANG=hi-IN` for Hindi (22 languages upstream).

## 3. Vision (images in chat)

Three attach paths, one format (OpenAI `image_url` data URIs, png/jpg/gif/webp):
1. CLI: `gif run -image shot.png -image diagram.jpg -task "explain/fix from screenshot"`
2. TUI compose: type `:attach <path>` + Enter; **drag-and-drop** the file onto
   the terminal (arrives as pasted path); **Ctrl+V** pastes a clipboard path
   (Win/macOS/Linux clipboard tools, no cgo).
3. TUI run screen: drop/paste during a run logs the attach for the next run.

Non-vision models will reject image parts upstream — pick a vision-capable
model (most frontier/China VL coders qualify).

## 4. TUI (OpenCode framework)

Bubble Tea (Elm architecture) + Bubbles (viewport/spinner/textinput) +
Lipgloss — the same Charmbracelet stack as OpenCode's Go TUI and Crush.

- **Compose screen** (`gif run -tui` with no/-task): type, dictate (ctrl+r),
  hear draft (ctrl+t), attach images, Enter runs.
- **Run screen:** live transcript (turns, tool calls, heal/policy/checker
  events, token counters), spinner, pgup/pgdn scroll, q/ctrl+c cancels
  (context) and checkpoints already taken remain restorable.
- Known v1 limits: policy approvals inside the TUI deny-by-default (use
  `-approve` or the plain terminal for prompts); mid-run image injection
  lands next run; clipboard *binary image* paste depends on terminal/OS —
  path attach is the portable path.
