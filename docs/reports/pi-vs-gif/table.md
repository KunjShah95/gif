# Pi vs GIF head-to-head (local benchmarks, 2026-12-14)

Model: `ollama/qwen3.5-coder:latest` for both. Same 6 golden-task cards, same checker per card, sequential runs.
GIF via `gif eval -real` (checker-feedback loop active); Pi via `pi --print --mode json --no-session` in a fresh copy of each card repo, checker run externally afterwards.

| card | gif pass | gif s | gif turns | gif tokens | pi pass | pi s | pi tools | pi in+out |
|---|---|---|---|---|---|---|---|---|
| demo-fixadd | PASS | 19.9 | 4 | 13190 | PASS | 36 | 3 | 3992 |
| demo-fixsub | PASS | 12.1 | 2 | 6514 | PASS | 12 | 2 | 3724 |
| demo-add-file | PASS | 19.5 | 3 | 10380 | PASS | 30 | 7 | 7698 |
| demo-edit-greet | PASS | 12.2 | 2 | 6610 | PASS | 41 | 8 | 10604 |
| t01-pagination | PASS | 23.3 | 4 | 13396 | PASS | 18 | 2 | 5306 |
| t02-nilconfig | PASS | 20.6 | 4 | 13276 | PASS | 22 | 2 | 4762 |
| **total** | **6/6** | **17.9s mean** | | **10561 mean** | **6/6** | **26.6s mean** | | **6014 mean** |

Caveats: token accounting differs (Pi reports cache reads separately and summing them double-counts the cumulative prefix — omitted here; GIF tokens include full prompt+schema per turn). GIF receives checker output during its loop; Pi receives only the goal. Pi demo-edit-greet's first automated attempt failed at invocation (cmd /c quoting of embedded quotes in the goal) and passed on rerun with the exact goal (marked in report.json). n=6: directional only.
