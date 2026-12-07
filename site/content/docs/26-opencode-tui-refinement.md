# 26 — TUI Refinement Toward OpenCode (gif 0.9.1)

Studied again: `anomalyco/opencode` `packages/tui/src` (app.tsx,
component/{prompt,session-frame,session-tabs,command-palette,dialog-*,
patch-diff,logo,spinner}, feature-plugins/{sidebar,prompt,home,system},
context/{panel,keymap,program-status,theme}) and OpenTUI docs components.
GIF equivalents live in `internal/tui` (Bubble Tea). This round closed the
visible gaps vs OpenCode's session screen:

| OpenCode behaviour | GIF now |
|--------------------|---------|
| Home screen: logo, centered prompt, tips | Welcome: GIF block logo centered; **Task box narrower (≤76 cols) and centered** only in the welcome state, full-width once output exists; provider · model shown in the prompt box footer |
| Prompt footer shows agent · model (and attachments) | Task box BottomTitle: `🖼 n attached · mcp · <provider> · <model>` (compose) and same in the session dock |
| User messages are tinted full-width blocks | User task rendered as a SelBg-tinted full-width block (`❯ …`) in both the initial task card and session submits |
| Footer status: cwd left, model/version right | Run footer left segment appends the **workspace basename** chip; provider·model already in the header right |
| Sidebar: context / todo / mcp / files / usage | Session panel: SESSION + RUN (progress bar, tokens, checks) + **TODO** (plan steps ▶/✓) + **FILES with diff stats (+add −del)** + KEYS; width-adaptive (≥90 cols) |
| Tabs: Transcript / Changes / Session | Already: TabSelect + `[`/`]` switching, click tabs, Tab focus cycle content→tabs→prompt |
| Prompt stays docked; submit keeps you in session | Already (0.6.0/0.9.x): persistent Task box, queue-while-running, focus returns after Done, history ↑/↓ |
| `/` autocomplete, @… mentions, Ctrl+P palette, dialogs | Already: suggestions overlay, palette modal, model/provider pickers, approval dialog, toasts, console (`` ` ``), search (`/`, Ctrl+F) |

Remaining deliberate differences: single-session CLI (no multi-session
server tabs like OpenCode v2), no plugin-slot UI, mouse is wheel+click-tabs
(Shift-drag for native text selection), and streaming shimmer is minimal.
