# 21 — Install & Run: How Users Use GIF (Go binary distribution plan)

GIF is a single static Go binary (`CGO_ENABLED=0` release builds). End users
never need the Go toolchain; developers optionally build from source.

## 1. Who runs it, how

| Audience | Path | Needs |
|----------|------|-------|
| **End user** (no Go) | Download release archive → put `gif`/`gif.exe` on PATH → run | Binary + (Ollama **or** API key) |
| **Developer** | `go install github.com/KunjShah95/gif/cmd/gif@latest` or clone + `go build` | Go ≥ 1.27 |
| **Evaluator / viva demo** | Prebuilt binary + `--fake` or local Ollama | Works fully offline (fake LLM / local models) |

Optional extras (only for voice features): `ffmpeg` (dictation capture),
`ffplay` (playback). Everything else is contained in the one binary.

## 2. Install

### A. Release binary (recommended for end users)

From [Releases](https://github.com/KunjShah95/gif/releases) download the
archive for your OS/arch (`gif_<version>_windows_amd64.zip`,
`gif_<version>_linux_amd64.tar.gz`, `gif_<version>_darwin_arm64.tar.gz`, …;
verify with `checksums.txt`), unzip, and put the `gif`/`gif.exe` file
somewhere on your `PATH`:

```powershell
# Windows (PowerShell): user-writable folder already on most PATHs
Expand-Archive .\gif_0.7.0_windows_amd64.zip -DestinationPath .
Move-Item .\gif.exe $env:LOCALAPPDATA\Programs\gif\gif.exe -Force   # create folder first if needed
# then add that folder once (User env):
[Environment]::SetEnvironmentVariable("Path", $env:Path + ";$env:LOCALAPPDATA\Programs\gif", "User")
```
```bash
# macOS / Linux
tar -xzf gif_0.7.0_linux_amd64.tar.gz
sudo install -m755 gif /usr/local/bin/gif        # or ~/bin if on PATH
```

### B. `go install` (Go users, one command)

```bash
go install github.com/KunjShah95/gif/cmd/gif@latest
# binary lands in $(go env GOPATH)/bin — ensure that dir is on PATH, then:
gif version
```

### C. From source (contributors)

```powershell
git clone https://github.com/KunjShah95/gif.git
cd gif
go test ./...                 # full suite, offline (fake LLM)
go build -o gif.exe ./cmd/gif # Windows; on macOS/Linux: go build -o gif ./cmd/gif
.\gif.exe doctor -provider ollama -model qwen3.5-coder:latest
```

## 3. First run (5 minutes, any path)

```powershell
# 1) Pick a brain: local Ollama (free/offline) or a cloud key (docs/17)
ollama serve                                   # if not already running
ollama pull qwen3.5-coder:latest               # once

# 2) Verify the connection before your first task (catches keys/models/server)
gif doctor -provider ollama -model qwen3.5-coder:latest

# 3) Check exact model ids available
gif models -provider ollama

# 4) Go to YOUR repo and start the session TUI
cd C:\path\to\your-repo
gif run -tui -provider ollama -model qwen3.5-coder:latest
#    type a task -> Enter -> watch it work -> type the next task -> Enter ...
#    keys: [ ] tabs · / search · ctrl+p palette · ctrl+r dictate · ctrl+t speak · esc blur · ctrl+c quit
```

Plain-terminal equivalents (no TUI): `gif run -task "…"`, or `gif run` alone
for the REPL (`/help`, `/provider`, `/model`, `/attach`, `/run`, `/exit`).

## 4. Configuration (environment by default, optional `gif.yaml`)

Environment variables always work. An optional `gif.yaml` in the repo root
can set per-repository defaults instead of retyping flags (see
`gif.yaml.example` and docs/23). Precedence:
**explicit flag > environment variable > gif.yaml > built-in default**.

| Variable | Purpose |
|----------|---------|
| `GIF_PROVIDER`, `GIF_LLM_MODEL` | Default provider/model (`gif providers` lists all) |
| `GIF_LLM_API_KEY`, `GIF_LLM_BASE_URL` | Universal key / custom OpenAI-compatible endpoint override |
| `<PROVIDER>_API_KEY` | Per-provider keys — table in docs/17 |
| `AZURE_OPENAI_ENDPOINT` | Azure OpenAI resource endpoint (with `AZURE_OPENAI_API_KEY`) |
| `OLLAMA_HOST` | Ollama address override (`host`, `host:port`, or URL) |
| `GIF_CONTEXT_TOKENS` | Compaction budget (default 100000, `0` = off) |
| `GIF_EMBED_MODEL`, `GIF_EMBED_BASE_URL`, `GIF_EMBED_MAX_FILES` | Optional local embeddings (e.g. `bge-m3` via Ollama) for hybrid `code_context`; off unless the model is set |
| `GIF_LSP` | Set to `off` to disable gopls workspace-symbol context (used automatically when gopls is installed) |
| `GIF_TTS_PROVIDER/MODEL/VOICE`, `GIF_STT_PROVIDER/MODEL`, `GIF_AUDIO_LANG` | Voice setup (docs/14) |
| `GIF_RECORD_CMD`, `GIF_PLAY_CMD` | Custom mic/player commands (ffmpeg defaults) |

## 5. Updating & verifying your install

```powershell
gif version                                   # what is running?
gif doctor -provider ollama -model <tag>      # also flags a stale binary vs ./gif.exe in a repo checkout
# update: re-download the release binary, or `go install ...@latest`, or `git pull && go build`
```

## 6. Release process (maintainers)

`.goreleaser.yaml` + `.github/workflows/release.yml`: pushing a tag
`vX.Y.Z` builds Linux/macOS/Windows × amd64/arm64 archives + `checksums.txt`
and attaches them to a GitHub Release. `ci.yml` runs `go vet` + `go test` on
every push/PR. Snapshot builds are produced for pre-releases.

Every archive and `checksums.txt` is signed keyless with cosign after the
release is published; the `.sigstore.json` bundles are uploaded next to the
artifacts. Verify one with:

```powershell
cosign verify-blob `
  --bundle gif_0.8.0_windows_amd64.zip.sigstore.json `
  --certificate-identity-regexp '^https://github.com/KunjShah95/gif/.github/workflows/release.yml@refs/tags/v' `
  --certificate-oidc-issuer https://token.actions.githubusercontent.com `
  gif_0.8.0_windows_amd64.zip
```

The identity/issuer constraints are required for keyless verification: they
pin the signature to this repository's release workflow instead of any
OIDC-issued certificate.

Installed users can ask for updates without leaving the terminal:
`gif update -check` (compares against the latest GitHub release; it never
installs anything by itself).

### Package managers (Homebrew, Scoop, Winget)

Each release also publishes rendered manifests as release assets
(`gif.rb`, `gif.json`, `KunjShah95.Gif.yaml`). They are generated by
`gif packaging -version X.Y.Z -checksums dist/checksums.txt` from the signed
release's `checksums.txt`, so their URLs and SHA-256 digests are exactly the
archives the workflow built and cosign-signed (the command refuses a release
that lacks any of the six archives).

```bash
# Homebrew (use the gif.rb asset from the release in your tap)
brew install KunjShah95/tap/gif
# Scoop
scoop install https://github.com/KunjShah95/gif/releases/latest/download/gif.json
# Winget (after the manifest is accepted into winget-pkgs)
winget install KunjShah95.Gif
```

Publishing to a tap/bucket or submitting to winget-pkgs is a manual step of
the release owner (they need their own tap repository and a winget PR).

### Cutting a release

Run the **Release cut** workflow (Actions → Release cut → Run workflow) with the version. With `dry_run` on (default) it moves `## Unreleased` into a dated version heading in the runner's checkout, runs the tests, builds a GoReleaser snapshot, renders the Homebrew/Scoop/Winget manifests and verifies them with `scripts/verify-packaging.sh` (formula parses as Ruby, Scoop is valid JSON, Winget is valid YAML, every sha256 appears in `checksums.txt`) — nothing is pushed. With `dry_run` off it then commits the changelog, tags `vX.Y.Z`, pushes both and dispatches the Release workflow (which signs, uploads and attaches the manifests). `brew audit` and `scoop checkver` are not run: they need a tap/bucket repository. Publishing to the tap, bucket and the winget-pkgs PR stays manual.

`gif doctor` does not call the network for update checks, so it stays fast and
offline-safe.
