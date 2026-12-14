# Quickstart

This walks from nothing to a finished, verified task. You need a terminal and either [Ollama](https://ollama.com) (free, local) or an API key for a cloud provider.

## 1. Install

```bash
go install github.com/KunjShah95/gif/cmd/gif@latest
gif version
```

No Go toolchain? Download a release archive from the [releases page](https://github.com/KunjShah95/gif/releases), unpack it, and put `gif` on your `PATH`. See [Install and run](/docs/21-install-and-run) for Windows, macOS and Linux details.

## 2. Connect a model

Pick one.

```bash
# Local and offline
ollama serve
ollama pull qwen3.5-coder:latest
```

```bash
# Cloud: store a key once (kept in a 0600 auth file, never in your repo)
gif auth login -provider openai
```

Then verify the connection before you spend a run on it:

```bash
gif doctor -provider ollama -model qwen3.5-coder:latest
```

`gif doctor` exits non-zero on any FAIL and tells you which key, model or server is wrong. Provider details are in [How to connect a provider](/docs/17-providers-how-to-connect).

## 3. Run your first task

```bash
cd your-repo
gif run -tui -provider ollama -model qwen3.5-coder:latest
```

Type a task, for example `the TestParse test is failing, fix it`, and press Enter. GIF reads the code, makes a change, runs the checker, and stops when it passes.

Prefer no TUI?

```bash
gif run -task "the TestParse test is failing, fix it" -checker "go test ./..."
```

> [!TIP]
> Try it with no model at all: `gif run -fake -task "hello"` uses a deterministic fake LLM, so you can see the loop, checkpoints and output without any setup.

## 4. Look at what happened

```bash
gif sessions        # every past run, all stored locally
gif stats           # tokens, cost and token savings across runs
gif restore -run RUNID -seq 3   # roll the workspace back to a checkpoint
```

Resume a run later with `gif run -resume RUNID`.

## 5. Make it yours

Drop a `gif.yaml` in the repo to set defaults:

```yaml
provider: ollama
model: qwen3.5-coder:latest
checker: go test ./...
max_turns: 30
```

Executable fields such as `checker` only apply after you trust the workspace config; see [Configuration](/docs/configuration).

## Next steps

- [Keybindings and slash commands](/docs/28-keybindings) for the TUI.
- [Editor integration](/docs/33-ide-integration) to use GIF from an ACP-capable editor.
- [Web search](/docs/29-web-search), [image paste](/docs/31-image-paste) and [multi-provider setups](/docs/24-multi-provider).
