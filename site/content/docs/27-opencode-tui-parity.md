# 27 — TUI Parity Tranche: Session Rail, Picker Dialogs, @Mentions, Help (gif 0.10.0)

Continued behavioural cloning of OpenCode's TUI (`packages/tui/src`:
session-tabs rail, prompt autocomplete/mentions/history, dialog-model,
keybinds) inside GIF's Go/Bubble Tea screens.

## What landed

| OpenCode behaviour | GIF equivalent now |
|--------------------|--------------------|
| `session-tabs.tsx` rail: session identity strip above content | **Session rail** row (session mode only): `▣ session · <workspace> · task #n` left, provider · model right |
| `dialog-model.tsx` / `dialog-agent.tsx` modal Selects | **Picker dialog in the run screen**: `/models` (async fetch → picker) and bare `/provider` open a centered modal Select (filterable when long); Enter applies to the live session state, Esc cancels |
| `prompt/mention.ts` + frecency (`prompt/frecency.tsx`) | **@file mentions in the session prompt**: suggestions line above the Task box, ↑/↓ navigate, Tab/Enter completes, usage counts boost frecency ordering |
| Keybinds discovery (`config/keybind.ts`, help dialogs) | **`?` opens a Keybindings dialog** (content focus); Esc/? closes |
| Prompt docked forever (session prompt) | Already (0.6.0+): Task box visible during runs (queue-while-running), focus returns after Done |
| Sidebar todo/files/context (feature-plugins/sidebar) | Already (0.9.1): TODO plan panel, FILES + diff stats, SESSION/RUN counters, progress bar |

## Deliberate remaining gaps

- True multi-session tabs (parallel live sessions with per-session
  transcripts) — GIF sessions are sequential runs in one program; the rail
  is identity/status, not switchable parallel sessions.
- `@` mentions/complete in the *compose* screen beyond slash commands
  (session prompt has full mention support).
- Theme picker dialog and plugin-slot UI (roadmap P2 in docs/20).
