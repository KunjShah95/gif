# 28 — Staging Area, Spotlight Palette, Queued Sends (gif 0.11.0)

Three prompt-coordination behaviours added to the session screen
(`internal/tui/session_prompt.go`, `internal/tui/spotlight.go`):

## 1. Staging area — stage multiple files, send together

Files can be collected in the prompt's staging area and are sent with the
next task as a "Staged files (read these first):" context block.

- `:attach <path>` / paste / Ctrl+V on a non-image file stages it (images
  still attach as vision input).
- Spotlight file selection stages the file.
- Staged chips render above the Task box (`staged: 📎 a.go  📎 b.go`);
  duplicates dedupe, directories are rejected, workspace-relative paths
  (the `@mention` file list form) resolve against the workspace.
- Staging clears once the task is submitted.

## 2. Spotlight — Ctrl+K unified palette

One overlay searching, in order: slash commands (bare commands run
immediately, others prefill the prompt), workspace files (frecency-ordered,
selecting stages the file), the provider's live model list (fetched async
on open; selecting switches the session model), and recent sessions
(selecting reopens the transcript read-only). ↑/↓ + Enter, Esc closes.
Also reachable from content focus, not just the prompt.

## 3. Queued sends — type ahead while a run is active

Previously a single pending prompt could be queued during a run. Now any
number of prompts queue in order (`queued #n …` echoes in the transcript)
and drain one per completed run.

## Tests

`TestSessionPromptQueueWhileRunning`, `TestSessionPromptStagingMultipleFiles`,
`TestSpotlightStagesFileAndSelectsModel` in `internal/tui/session_prompt_test.go`.
