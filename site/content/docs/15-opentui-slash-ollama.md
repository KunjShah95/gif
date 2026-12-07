# 15 — OpenTUI Patterns, Slash Commands & Ollama (gif 0.3.0)

## 1. OpenTUI (opentui.com/docs) → GIF implementation

OpenTUI is a Zig native renderer with TypeScript/Rust bindings (Flexbox/Yoga
layout, component tree, cell-diff rendering; powers OpenCode v2). GIF is a Go
binary, so we implement the same **components and interactions** on the
Bubble Tea/Charm stack instead of embedding Zig+Node:

| OpenTUI concept (docs v0.9) | GIF implementation (`internal/tui`) |
|-----------------------------|-------------------------------------|
| Renderer + component tree | Bubble Tea Model-View-Update; every screen renders an exact w×h cell grid (tests assert no row over/underflows) |
| `Box` (`border`, `borderStyle` single/rounded/double/heavy, `title`/`titleAlignment`, `bottomTitle`/`bottomTitleAlignment`) | `box.go` `Box()` — titles inset in the border, focus swaps border color; `Overlay()` = `position:"absolute"` + zIndex for modals |
| Flexbox layout (column/row, `flexGrow`, `justifyContent: space-between`) | Header bar / flex-grow middle / docked Task box / status bar; run screen: TabSelect + content Box + 34-col Session sidebar ≥110 cols; bars clip instead of wrapping |
| `ScrollBox` (`stickyScroll`, `stickyStart:"bottom"`, scrollbar) | `scrollbox.go` — pinned while at the tail, scrolling away pauses, `end` resumes; keys ↑↓ = 1/5 view, pgup/pgdown = 1/2, home/end; proportional scrollbar; width-aware re-render of entries |
| `Textarea` | Bubbles `textarea` inside a titled "Task" Box (grows 3→6 rows; the flex area shrinks) |
| `Select` (`name`+`description`, ↑↓/j/k, shift+↑↓ `fastScrollStep` 5, `wrapSelection`, scroll indicator) | `selectbox.go` `Select` — used by `/provider` picker and the **Ctrl+P** palette (type-to-filter) as centred modal Boxes |
| `TabSelect` (←/`[`, →/`]`, enter, underline, scroll arrows) | `selectbox.go` `TabSelect` — run screen tabs **Transcript · Changes · Session** |
| `Diff` (`view:"unified"`, `showLineNumbers`, `addedBg #1a4d1a`, `removedBg #4d1a1a`, sign colors) | `diff.go` `RenderDiff()` — old/new line-number gutter, sign column, full-row backgrounds; tool results carrying a patch render in Transcript and are collected in the Changes tab |
| `Code` (`filetype`, `syntaxStyle`) + `LineNumber` (fg #888888, minWidth 3, signs) | `code.go` — per-language lexer (Go, TS/JS, Python, Rust, Zig, shell) keeping block-comment/raw-string state across lines, `SyntaxStyle` scopes (keyword/string/comment/number/function/type), line-number gutter; `read_file`/`write_file` results render as framed code blocks (writes also land in Changes) |
| `Markdown` (`conceal`, tables `style:"columns"`, task markers, code blocks) | `markdown.go` — headings, **bold**/*italic*/~~strike~~/`code`/links with markers concealed, bullets, ☐/☑ task items, ordered lists, quotes, rules, column tables, fenced blocks via Code+LineNumber; used for the agent's final answer and inline in LLM turn lines |
| `ASCIIFont` (`font:"block"`, color bands) | `asciifont.go` — "GIF" welcome banner on the compose empty state |
| Console overlay (`console-overlay`, position BOTTOM, `sizePercent` 30, toggle cycle, +/- resize, ctrl+s save `_console_<ts>.log`, `OTUI_USE_CONSOLE`, `SHOW_CONSOLE`) | `console.go` — `` ` `` (or F12) toggles hidden → focused → blurred → hidden; captures the std `log` package plus every agent event, levelled DEBUG/INFO/WARN/ERROR |
| Focus model (one focused renderable, no automatic Tab traversal, global keys first) | Explicit focus: compose Task ↔ Output, run screen tabs ↔ content via Tab; focused Box border turns accent; global keys (ctrl+c, console toggle) run before the focused component |
| Colors (`#RRGGBB` per renderable, no global theme object) | `theme.go` tokens passed to each component; Diff/Select use OpenTUI's documented defaults |
| `TextTable` | `gif providers` / `gif models` aligned tables (+ `/providers`, `/models` in chat) |
| `Image` | Attachments list in compose; dropped/pasted images become attached-file rows (sent to vision models as data URIs) |
| Clipboard API | Ctrl+V path paste via OS clipboard tools; bracketed-paste/drop path detection |
| Audio capture / streaming audio | Ctrl+R mic dictation (ffmpeg) + Ctrl+T / `-speak` TTS playback (doc 14) |
| In-memory testing | `internal/tui/*_test.go` drive `Update`/`View` without a TTY (components, focus, stickiness, grid size) |

Not ported: Tree-sitter grammars (the lexer covers the agent's common languages),
`Slider`, `Video`, QR and embedded terminal — not needed by a coding-agent UI.

### Keys

| Screen | Keys |
|--------|------|
| Compose | type the task · ↑/↓ in an empty box recalls previous tasks · `/model` (no arg) or `/models` opens a model picker · enter run · ctrl+j or alt+enter newline · ctrl+p palette · `/` autocomplete (↑↓ select, tab complete, enter run) · tab focus Task/Output · ctrl+r dictate · ctrl+t speak · ctrl+v paste path · `` ` ``/F12 console (any other key returns to the Task box) · esc quit (or back to Task) |
| Run | `/` or ctrl+f find (live, n/N next/prev) · mouse wheel scroll · click tabs · y copy final answer (after DONE) · `[` `]` tabs · tab focus tabs/content · ↑↓ pgup/pgdown home/end scroll · `` ` `` console · q quit (cancels a live run) · after DONE the screen stays open: q/esc/enter exit |

Provider, model and the last 50 tasks are remembered between sessions in
`<user config dir>/gif/tui.json` (flags and `GIF_PROVIDER` still take precedence).
Confirmations appear as top-right toasts.


## 2. Slash commands (identical in TUI compose, Ctrl+P palette, and plain REPL)

`gif run` with no `-task` opens the REPL: type a task to run it, or:

| Command | Effect |
|---------|--------|
| `/help` | list commands |
| `/provider [name]` | show/set provider (no arg opens Select in TUI) |
| `/providers` | provider table (US/China/EU/India/local) |
| `/model [name]` | show/set model for the session |
| `/models` | list models from current provider (Ollama tags when local) |
| `/attach <path>` / `/image` | attach vision image |
| `/speak [text]` / `/tts` | speak aloud |
| `/voice` | dictate by microphone (REPL uses Enter start/stop; TUI uses Ctrl+R) |
| `/tools` | list native+MCP tools |
| `/status` | provider/model/mcp/speak/images/task summary |
| `/clear` | clear output area |
| `/run <task>` | run agent now |
| `/exit` | quit REPL / TUI |

Registry lives in `internal/commands` — one implementation, three surfaces.

## 3. Ollama support (verified live against Ollama 0.40.21 on this machine)

- `gif run -provider ollama -model <tag>` — chat over Ollama's OpenAI-compatible
  `/v1` endpoint; address from `OLLAMA_HOST` (`host`, `host:port`, or full URL
  with/without `/v1` all normalise) else `http://localhost:11434/v1`.
- `gif models -provider ollama` — native `GET /api/tags` lists installed models
  (this machine: qwen3.5-coder, ornith-1.5:9b, qwen2.5:0.5b, bonsai-2:9b,
  LFM3-1.7B, inkling-2-mini, bge-m3, nomic-embed-text at time of writing).
- In-session: `/provider ollama`, `/model qwen3.5-coder:latest`, `/models`.
- `llm.PullOllamaModel` wraps `POST /api/pull` for programmatic installs
  (CLI pull stays `ollama pull <model>`).
- Small local models may not tool-call reliably — that's a finding to measure
  with the eval harness (doc 09), not a bug to hide. Tip: coder-tuned tags
  (`qwen3.5-coder`) behave far better than tiny general models.

### Live evidence (this machine, demo-fixadd repo, checker `go test ./...`)

| Transport + model | Outcome | Lesson that changed the harness |
|-------------------|---------|---------------------------------|
| Compat `/v1`, qwen2.5:0.5b | 8 turns, **zero** tool calls, chat only → partial | Compat tool format unreliable locally → native `/api/chat` client (above) |
| Native, qwen2.5:0.5b | Tool call works, but wrote a wrong `package main` program; never recovered → partial | Checker **output** is now injected on failure (was bool-only) |
| Native, qwen3.5-coder | Identical `read_file` loop ×3 → loop-block forced `write_file` (turn 4, correct fix) but model kept looping tools → would have been partial | Loop escalation: warn → **block identical call 2 turns** |
| Native, qwen3.5-coder (final) | Same loop → blocked → write → **DONE at turn 4** via verify-after-turn (`status=done`) | Verify **after every turn**, not only when the model stops |

Each harness mechanism in doc 06 (loop detection, checker feedback,
verifiable stop) was hardened by an observed live failure of a real local model —
this is the evaluation story for the thesis results chapter.
