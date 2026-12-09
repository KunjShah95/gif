# 18 — OpenCode TUI: What We Studied on GitHub and Implemented in GIF

Source inspected: `anomalyco/opencode` (dev branch), `packages/tui/src/`
(TypeScript/Solid on OpenTUI), plus `packages/session-ui`, `packages/theme`.
GIF is Go+Bubble Tea, so these are **pattern equivalents**, not copied code.

## OpenCode structure observed

```
packages/tui/src/
  app.tsx                      root layout / routing / keybinds
  component/
    command-palette.tsx        Ctrl+P palette
    dialog-model/status/mcp/session-list/theme-list/...   modal dialogs
    prompt/index.tsx           prompt editor (78KB)
    prompt/autocomplete.tsx    /commands + @file mentions popup
    prompt/history.tsx         prompt history ↑/↓
    session-frame.tsx          session layout frame
    session-tabs.tsx           session tab rail
    patch-diff.tsx             diff rendering in transcript
    logo.tsx                   splash/welcome logo
    spinner.tsx, shimmer-text.tsx, fade-in-text.tsx
  feature-plugins/
    home/footer.tsx
    prompt/{footer,btw,goal}.tsx
    sidebar/{context,todo,mcp,limit,footer}.tsx     ← sidebar panels
    system/{diff-viewer,stats,notifications}.tsx
  context/{panel,permission,program-status,keymap,theme,...}.tsx
```

## GIF equivalents (internal/tui/*.go)

| OpenCode (TS/OpenTUI) | GIF (Go/Bubble Tea) |
|-----------------------|---------------------|
| `app.tsx` root + keymap | `run.go`/`compose.go` Update loops + global keys (`` ` `` console, `/` search, tab focus) |
| `session-frame` + tabs | Transcript / Changes / Session **TabSelect** + bordered ScrollBoxes |
| `prompt/index` editor | Textarea in titled **Task** box; Output box above with follow/paused state |
| `prompt/autocomplete` | `/` command suggestions overlay above the Task box (tab/enter complete, ↑↓ select) |
| `prompt/history` | ↑/↓ history while box empty/recalled |
| `command-palette` (Ctrl+P) | Picker modal (`overlayPicker`) with filterable model/provider Selects |
| `dialog-model/mcp/status` | Slash commands + Select pickers (`/model` async list, `/provider`, `/status` card) |
| `sidebar/todo` | Session panel **TODO** section from plan/step events (▶ current, ✓ done) |
| `sidebar/context` | Session panel: provider/model/task/elapsed |
| `sidebar/mcp` | Session panel tools/checks/checkpoints counters (RUN) |
| `sidebar/limit` | Session panel progress bar (turns/max) + tokens |
| `sidebar/footer` | Session panel KEYS section |
| `dialog-workspace-file-changes` / system diff-viewer | **FILES** section (changed files from write_file events) + Changes tab with RenderDiff patches |
| `patch-diff.tsx` | `diff.go` RenderDiff + diff.go coloring in transcript |
| `logo.tsx` / splash | `asciifont.go` + welcome view in compose |
| `spinner/shimmer` | Bubbles spinner + waiting state (last-event timer) |
| `program-status` / notifications | Status bar + toast notifications (top-right overlay, TTL) |
| `theme` package | `theme.go` tokens from OpenTUI documented defaults (SelBg, diff Add/Del, accents) |
| dialogs (session list etc.) | *Deliberate non-copy:* GIF is single-run CLI — sessions are run dirs on disk (`gif restore`), views are tabs, not parallel server sessions |

## FormatEvent contract (payload.go)

The run screen is driven by `FormatEvent(kind, payload)`:
tool events become compact heads (`⚙ tool target`) and carry structured
`Code` (read/write file content, syntax-highlighted), `Diff` (unified patches),
`Path/Filetype`; side events (checkpoint saves, passing checks, policy asks)
route to the console via `IsSideEvent`; failures get `errorHint` one-liners
(e.g. Ollama refused → "start it with `ollama serve`"). Plan/step events feed
the TODO panel; write_file events feed FILES — both rendered in the Session
sidebar/tab (`sessionText`), mirroring OpenCode's sidebar feature-plugins.

## Persistent session prompt (gif 0.6.0)

OpenCode's session screen keeps its prompt docked at the bottom forever:
submit → answer streams above → prompt is ready for the next message.
GIF's run screen now works the same way (`session_prompt.go`):

- The **Task box is always visible** — while typing, while a run streams
  (typing queues one pending task), and after Done (focus returns to it).
- Multi-task sessions: each submit is a new run (new run-id/store dir) in
  the same program/transcript; conversational history (last 5 task/answer
  pairs) is carried into subsequent runs (`Options.History`).
- Focus cycles content → tabs → prompt (Tab); Esc in the prompt blurs back
  to content; Ctrl+C quits from anywhere. Slash commands, Ctrl+R dictate,
  Ctrl+T speak, Ctrl+V/drop image attach all work from the docked prompt.
- `gif run -tui` is now this single session program (the old compose
  program is superseded); with `-task` it auto-submits once on start.

## Deliberate differences (documented, not accidental)

- No multi-session server/tabs (GIF: one run per invocation; history on disk).
- No plugin slots yet (doc 08/14 MCP+A2A are GIF's extension points instead).
- Mouse support: wheel scroll + tab clicks (Shift-drag native selection),
  not full OpenTUI pointer event routing.

## Session screen: palette alias and context chip (gif 0.9.x)

- `ctrl+p` now opens the same palette as `ctrl+k` in the session screen
  (GIF's command palette key); the help dialog lists both.
- The session rail shows live context use in the GIF-sidebar style,
  e.g. `12.3k · 12%`: the prompt tokens of the latest LLM turn against the
  harness compaction budget (`GIF_CONTEXT_TOKENS`, default 100k).
- Not done at this point: runtime theme switching (added later, see below).

### Leader chords (`ctrl+x`)

Press `ctrl+x`, then: `n` new session view · `l` sessions dialog · `m` models ·
`t` themes · `s` status dialog · `p` MCP & tools dialog · `g` timeline (jump to
a task/tool milestone) · `f` find in transcript · `c` compact history at the
start of the next task · `x` export transcript to `.gif/exports/*.md` ·
`d` full-screen diff viewer (j/k, ctrl+d/u, g/G, n/p between files) ·
`w` close session tab · `b` toggle sidebar · `a` plan mode · `h` help ·
`u` clear queued tasks · `q` quit. Any other key cancels the leader.

Also: `ctrl+o` opens the recent-sessions menu; picking a session opens it in
its own read-only **session tab** beside `● live` (`alt+↓/↑` or `ctrl+tab`
switch, `ctrl+x w` close) and resumes it as context for the next task. A fresh
session shows a centred **home screen** (logo, rotating prompt suggestions)
until the first task. `c` sets a one-shot flag (`commands.RequestCompact`)
that makes the harness compact the next run's history regardless of budget.

`ctrl+x t` opens a theme picker (also Spotlight: type `theme`). Seven built-in
palettes (`gif`, `tokyonight`, `nord`, `dracula`, `gruvbox`, `catppuccin`,
`solarized`) are original token sets named after common editor themes;
the choice is saved in `tui.json` and restored at startup. Implementation:
`theme` is a mutable palette and `SetTheme` rebuilds the cached styles.
Studied (MIT) `anomalyco/opencode` `packages/tui` keybind and theme config;
no code was copied, the Go implementation is independent.

### Parallel sessions, worktrees, workspaces, editor, `/mcp`

- **Concurrent live sessions:** `ctrl+x n` opens another live session (up to 8)
  that runs in parallel with the others. Each has its own transcript, changes,
  counters, plan, queue, conversation history and run; harness events carry a
  session id and are routed to the right one (`SessionEventMsg`), so a
  background session keeps streaming while you work in another. Tabs show
  `◐` running, `●` idle, `✓` finished in the background; `alt+↑/↓` cycles all
  tabs. Approval prompts from different sessions queue behind each other.
- **Worktree sessions:** `ctrl+x v` opens a session in its own isolated git
  worktree (needs a git repo with a commit), so parallel sessions cannot
  overwrite each other. Closing it (`ctrl+x w`) saves its changes as
  `.gif/exports/<session>-<time>.patch` and removes the worktree. `.gif/` is
  never copied into or diffed from a worktree.
- **Workspaces dialog:** `ctrl+x o` lists each session, its state, changed
  files and the directory it works in (shared workspace or worktree).
- **External editor:** `ctrl+x e` edits the prompt in `$VISUAL`/`$EDITOR`.
- **MCP from the TUI:** `/mcp` opens the dialog, `/mcp add NAME CMD|URL` and
  `/mcp remove NAME` edit `gif.yaml` (applies from the next run).
- Provider prompt caching: Anthropic is reached through its OpenAI-compatible
  endpoint, which ignores explicit cache markers; providers that cache by
  prefix (OpenAI-compatible, Anthropic automatic) benefit from the stable
  system prompt and the append-only history GIF keeps.

### Undo, redo, interrupt

- `ctrl+x u` / `/undo` reverts the file changes of the session's last run that
  changed files (restores the checkpoint GIF took before its first change);
  `ctrl+x r` / `/redo` re-applies them (the pre-undo state is snapshotted
  under `.gif/undo/`). New work clears redo. Undo/redo are per session and run
  inside that session's worktree if it has one. Clearing the queued tasks
  moved to `ctrl+x k`.
- `esc` twice while a task is running interrupts that session's run (the
  first press arms it, the second within 2 s cancels it); the run ends with a
  partial handoff.

### Fork, rename, stash, prompt-cache hint

- `ctrl+x y` / `/fork` copies the foreground session (transcript, changes,
  plan, conversation history) into a new idle live session; the two evolve
  independently (`ScrollBox.Clone` deep-copies, so appends never alias).
- `ctrl+x ,` / `/rename NAME` labels a session tab.
- `ctrl+x z` / `/stash` parks the prompt draft (saved in `tui.json`, newest
  20 kept); on an empty prompt it opens the stash to restore one.
- OpenAI requests carry `prompt_cache_key` (hash of the system prompt) so the
  stable prefix routes to the same cache; other providers never receive it.
- Full key reference: `docs/28-keybindings.md`.
