# 19 — Live Test: Liquid LFM3-1.7B (Ollama) — GIF vs OpenCode

Model: `hf.co/LiquidAI/LFM3-1.7B-GGUF:Q4_K_M` (LiquidAI LFM3, 1.73B, Q4_K_M,
262k context, capabilities: tools + thinking + completion per `ollama show`).
Task card: `evals/tasks/demo-fixadd` (buggy `Add` returns a−b; checker `go test ./...`).
Each run on a fresh copy of the repo; checker is the judge, not the model.

## Results

| Agent | Model transport | Tool sequence | Outcome |
|-------|----------------|---------------|---------|
| **GIF 0.6.0** | Ollama native `/api/chat` | read_file → read_file (loop-warn) → **write_file** | ✅ done, 3 turns, checker-pass stop |
| **GIF 0.6.1** (+edit_file) | Ollama native | read_file → read_file (loop-warn) → **edit_file** | ✅ done, 3 turns |
| **OpenCode v2.4.5** | Ollama provider (`--standalone --auto`) | Glob → Grep (0 hits) → Read → **Edit** (surgical diff) → shell `cd … && go test` **failed ×4** (PowerShell has no `&&` in this shell) → `go test ./...` ✅ | ✅ done, ~7 tool calls, self-recovered from shell errors |

## Findings adopted into GIF

1. **Surgical edit beats full rewrite for small models** → GIF gained
   `edit_file` (exact-string replace; errors on missing/ambiguous `old`
   unless `replace_all`), exposed natively + via MCP, policy-gated and
   checkpointed like `write_file`. Liquid picked it unprompted on retest.
2. **Windows shell syntax is a real failure mode** (OpenCode burned 4 turns
   on `cd && …` under PowerShell). GIF runs commands via `cmd /C` on Windows
   where `&&` works, and its checker runs `go test ./...` directly (no shell
   chaining) — fewer wasted turns for the same fix.
3. **Repeated identical reads are common in small models** (both GIF runs):
   GIF's loop-warn/block escalation (doc 06) unstuck both runs at turn 3;
   without it the 0.5B-class models loop to budget (doc 15 evidence chain).
4. **Tool-calling floor is model-specific, not size-specific:** qwen2.5:0.5b
   made zero compat tool calls and wrote wrong code natively, while
   LFM3-1.7B (tools-trained, 262k ctx) succeeds in 3 turns in both harnesses.
   `gif doctor` + eval harness exist precisely to measure this per model.
5. OpenCode's Edit diff view and final markdown summary are nicer *output*;
   GIF's counter-edge is the verifiable stop (checker after every turn),
   checkpoint rollback, and the full audit transcript per run.

## Reproduce

```powershell
gif run -provider ollama -model hf.co/LiquidAI/LFM3-1.7B-GGUF:Q4_K_M -workspace <copy> -task "Fix the Add function in add.go..." -checker "go test ./..."
opencode run --standalone --auto -m ollama/hf.co/LiquidAI/LFM3-1.7B-GGUF:Q4_K_M "Fix the Add function..."
```
