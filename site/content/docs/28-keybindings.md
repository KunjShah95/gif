# 28 — Keybindings and slash commands (session screen)

Everything below works in `gif run -tui`. The leader key is `ctrl+x`: press it,
then one more key (any unknown key cancels). `?` opens the same list in-app.

## Global

| Key | Action |
|-----|--------|
| `enter` | run task / confirm |
| `tab` / `shift+tab` | cycle focus: content → tabs → prompt |
| `[` `]` | switch Transcript / Changes / Session tab |
| `/` | find in transcript (`n`/`N` next/prev) |
| `{` `}` | select a collapsible block (run_code trace, task progress) |
| `z` | toggle the selected block (or click it) |
| `e` / `w` | expand / collapse all blocks |
| `ctrl+p` or `ctrl+k` | command palette: commands, files, models, sessions, themes |
| `ctrl+o` | open menu: recent sessions |
| `alt+↑/↓` or `ctrl+tab` | switch session tab (live sessions, then past runs) |
| `esc` ×2 | interrupt the running task of this session |
| `ctrl+r` / `ctrl+t` | dictate / speak |
| `ctrl+v` | paste an image path |
| `` ` `` | debug console |
| `?` | help |
| `ctrl+c` | quit |

## Leader chords (`ctrl+x` then…)

| Key | Action |
|-----|--------|
| `n` | new live session (runs in parallel) |
| `v` | new live session in its own git worktree |
| `y` | fork this session (copy of transcript + history) |
| `,` | rename this session (prefills `/rename `) |
| `w` | close this session (worktree sessions save a patch) |
| `l` | sessions dialog |
| `m` | model picker |
| `t` | theme picker |
| `s` | status dialog |
| `p` | MCP and tools dialog |
| `o` | workspaces dialog (per-session directory, state, changes) |
| `g` | timeline: jump to a task/tool milestone |
| `f` | find in transcript |
| `d` | full-screen diff viewer (`j/k`, `ctrl+d/u`, `g/G`, `n/p` file) |
| `x` | export transcript to `.gif/exports/*.md` |
| `e` | edit the prompt in `$VISUAL` / `$EDITOR` |
| `z` | stash the prompt draft; on an empty prompt, restore one |
| `c` | compact history at the start of the next task |
| `u` / `r` | undo / redo the last run's file changes |
| `a` | toggle plan mode |
| `b` | toggle sidebar |
| `k` | clear queued tasks |
| `h` | help |
| `q` | quit |

## Slash commands

`/help /provider /providers /model /models /attach /image /speak /tts /voice
/tools /status /clear /plan /sessions /resume /run /exit` plus:

| Command | Action |
|---------|--------|
| `/mcp` | MCP dialog; `/mcp add NAME CMD\|URL`, `/mcp remove NAME` edit `gif.yaml` |
| `/undo`, `/redo` | revert / re-apply the last run's file changes |
| `/fork` | fork this session |
| `/rename NAME` | rename this session's tab |
| `/stash` | stash the draft, or open the stash when the prompt is empty |

## CLI companions

`gif stats` (token, cost, savings), `gif mcp list|add|remove`, `gif sessions`,
`gif eval -sleep-delta`, `gif restore`.
