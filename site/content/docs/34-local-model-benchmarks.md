# 34 — Local model benchmarks

First real-model pass on the small local models that fit a laptop GPU. These
are smoke-level numbers, not a leaderboard: five cards, one run each.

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

| Model | Family | Pass | Turns | Tokens (in+out) | τ (weighted) | Wall time |
|---|---|---|---|---|---|---|
| `hf.co/LiquidAI/LFM3-1.7B-GGUF:Q4_K_M` | Liquid AI LFM3, 1.7B Q4 | **5/5** | 29 | 126,700 | 269,518 | 18m 18s |
| `qwen3.5-coder:latest` | Qwen 3.5 Coder | **5/5** | 13 | 42,362 | 54,848 | 7m 58s |
| `bonsai-2:9b` | Bonsai, 9B | **5/5** | 23 | 76,594 | 92,716 | 2m 19s |
| `ornith-1.5:9b` | Ornith, 9B | **5/5** | 30 | 98,349 | 109,920 | 4m 21s |
| `inkling-2-mini:q2` | Inkling, 9B class, Q2 | **0/5** | 37 | 125,412 | 133,443 | 9m 47s |
| `qwen2.5:0.5b` | Qwen 2.5, 0.5B | **0/5** | 36 | 133,944 | 168,366 | 25m 19s |

τ is GIF's cache-aware weighted token count (`uncached + 0.2×cached +
4×output`); it is the cost proxy here because local models report no USD
price.

## Reading it honestly

- **The subset saturates for the capable models.** LFM3-1.7B, Qwen 3.5 Coder,
  Bonsai-2:9b and Ornith-1.5:9b all pass everything, so the interesting
  difference is efficiency - and parameter count predicts neither cost nor
  capability: the 1.7B LFM was slower than every 9B (18m 18s, τ 269k), Bonsai
  was the fastest (2m 19s), Qwen 3.5 Coder the most token-efficient (13 turns,
  τ 55k), and `inkling-2-mini:q2` - a 9B-class model at Q2 - failed all five
  cards (9m 47s, 37 turns). Quantization and tool-calling ability matter more
  than the parameter count on this subset.
- **`qwen2.5:0.5b` is below the capability floor.** It kept calling tools
  without converging; two of its cards hit the 600 s per-task cap (the turns
  and τ above include those timeouts). This matches the earlier 0/7 result in
  [25-harness-evals-selflearning.md](25-harness-evals-selflearning.md).
- **No intervals worth quoting.** With 5 cards and one repeat, a Wilson 95%
  interval is roughly 57–100% for 5/5 and 0–43% for 0/5. Treat the table as
  "does it work at all", not as a score.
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
