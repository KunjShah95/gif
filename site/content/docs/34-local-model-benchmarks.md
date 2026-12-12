# 34 — Local model benchmarks

First real-model pass on the local models installed via Ollama on this
machine, from 0.5B to 26B. These are smoke-level numbers, not a leaderboard:
five cards, one run each.

## Setup

- **Machine:** Windows, RTX 4060 Laptop (8 GB), i7-14650HX, 16 GB RAM.
- **Runner:** Ollama, `gif eval -real -provider ollama -model <tag>`.
- **Cards (5):** `demo-add-file`, `demo-fixsub`, `t01-pagination`,
  `t02-nilconfig`, `t07-lru` — two demo cards and three golden cards mixing
  file creation, bug fixing and multi-turn debugging.
- **Pass** = the card's checker exited 0. One run per card (`-repeat 1`), no
  `-learn`, default turn budget.
- Reports are written under `docs/reports/local-models/` (local, git-ignored).

## Results

Ranked by pass rate, then wall time. Parameters and quantization are what
Ollama reports for each tag (`ollama show`).

| # | Model | Params | Quant | Pass | Turns | Tokens (in+out) | τ (weighted) | Wall time |
|---|---|---|---|---|---|---|---|---|
| 1 | `bonsai-2:9b` | 9.0B | Q2_0 | **5/5** | 23 | 76,594 | 92,716 | 2m 19s |
| 2 | `ornith-1.5:9b` | 9.0B | Q4_K_M | **5/5** | 30 | 98,349 | 109,920 | 4m 21s |
| 3 | `qwen3.5-coder:latest` | 9.7B | Q4_K_M | **5/5** | 13 | 42,362 | 54,848 | 7m 58s |
| 4 | `hf.co/LiquidAI/LFM3-1.7B-GGUF:Q4_K_M` | 1.73B | Q4_K_M | **5/5** | 29 | 126,700 | 269,518 | 18m 18s |
| 5 | `inkling-2-mini:q2` | 26.1B | Q2_K | **0/5** | 37 | 125,412 | 133,443 | 9m 47s |
| 6 | `qwen2.5:0.5b` | 494M | Q4_K_M | **0/5** | 36 | 133,944 | 168,366 | 25m 19s |

τ is GIF's cache-aware weighted token count (`uncached + 0.2×cached +
4×output`); it is the cost proxy here because local models report no USD
price.

## Reading it honestly

- **The subset saturates for the capable models.** Four of six pass
  everything, so the differences are efficiency, not capability: Bonsai-2:9b
  is fastest (2m 19s), Qwen 3.5 Coder the most token-efficient (13 turns,
  τ 55k), and LFM3-1.7B - the smallest model - the slowest passer (18m 18s,
  τ 269k).
- **Parameter count predicts neither cost nor capability.** The 1.73B LFM was
  slower than every 9B, and `inkling-2-mini:q2` is the *largest* model here
  (26.1B) yet failed all five cards.
- **Why `inkling-2-mini:q2` failed.** It is 26.1B squeezed into Q2_K. Its
  transcripts show working tool calls (`list_dir`, `read_file`, `run_command`)
  but no convergence: it explores and re-reads until the card's turn budget
  runs out, ending `partial` without making the edit. No crash, no tool error
  - it needs more turns (and a better quant) than these cards allow.
- **Why `qwen2.5:0.5b` failed.** It is below the capability floor at 494M
  parameters: it often replies with no tool call at all, so the loop keeps
  re-prompting it, and two cards hit the 600 s per-task cap (the turns and τ
  above include those timeouts). This matches the earlier 0/7 result in
  [25-harness-evals-selflearning.md](25-harness-evals-selflearning.md).
- **One ornith run was invalid.** The first attempt scored 0/5 with 0 tokens in
  0.1 s per card because the Ollama server was down; after restarting it,
  Ornith passed 5/5. The invalid run is excluded.
- **No intervals worth quoting.** With 5 cards and one repeat, a Wilson 95%
  interval is roughly 57–100% for 5/5 and 0–43% for 0/5. Treat the places as
  guidance, not a definitive ranking.
- **$0.00 cost is by construction**, not a finding: Ollama does not bill.

## Reproduce

```powershell
gif eval -real -provider ollama -model qwen3.5-coder:latest `
  -only demo-add-file,demo-fixsub,t01-pagination,t02-nilconfig,t07-lru `
  -out docs/reports/local-models/ollama-qwen3.5-coder.json
```

For intervals and flaky-card detection, add `-repeat 3 -fail-flaky`; for the
whole suite drop `-only` (60 cards, hours on a laptop GPU).

## Next

Higher-capability models and the full suite are deliberately deferred; the
same command scales to them. `bge-m3` and `nomic-embed-text` are installed, so
the Tool Search embedding recall eval can run locally once its harness lands
(see [32-token-attention-leverage-parity.md](32-token-attention-leverage-parity.md)).
