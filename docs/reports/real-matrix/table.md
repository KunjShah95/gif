| mode | configuration | pass | pass rate (95% CI) | turns/task | s/task | tokens | τ (weighted) | cached in | USD | recovered | $/success | failures cap/harness/policy/budget | loop | policy blk | wrong-file | Δ pass vs baseline |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| real: qwen2.5:0.5b | baseline | 0/4 | 0% (0–49%) | 4.8 | 177.0 | 62267 | 64478 | 0 | $0.0000 | 0 | — | 2/0/0/2 | 6 | 0 | 0 | — |
| real: qwen2.5:0.5b | −tool_search | 0/4 | 0% (0–49%) | 7.5 | 185.3 | 360837 | 371496 | 0 | $0.0000 | 0 | — | 0/0/0/4 | 0 | 0 | 0 | 0 (null) |
| real: qwen2.5:0.5b | −ptc | 0/4 | 0% (0–49%) | 7.8 | 58.1 | 129970 | 141643 | 0 | $0.0000 | 0 | — | 1/0/0/3 | 2 | 0 | 0 | 0 (null) |
| real: qwen2.5:0.5b | −compaction | 0/4 | 0% (0–49%) | 4.2 | 10.1 | 59696 | 61919 | 0 | $0.0000 | 0 | — | 3/0/0/1 | 8 | 0 | 0 | 0 (null) |
| real: qwen3.5-coder:latest | baseline | 4/4 | 100% (51–100%) | 2.8 | 19.5 | 43271 | 46286 | 0 | $0.0000 | 4 | — | 0/0/0/0 | 0 | 0 | 0 | — |
| real: qwen3.5-coder:latest | −tool_search | 4/4 | 100% (51–100%) | 3.0 | 23.2 | 154724 | 157919 | 0 | $0.0000 | 4 | — | 0/0/0/0 | 0 | 0 | 0 | 0 (null) |
| real: qwen3.5-coder:latest | −ptc | 4/4 | 100% (51–100%) | 2.8 | 25.5 | 36374 | 39296 | 0 | $0.0000 | 4 | — | 0/0/0/0 | 0 | 0 | 0 | 0 (null) |
| real: qwen3.5-coder:latest | −compaction | 4/4 | 100% (51–100%) | 2.8 | 22.1 | 43271 | 46286 | 0 | $0.0000 | 4 | — | 0/0/0/0 | 0 | 0 | 0 | 0 (null) |

> 4 tasks per configuration: intervals are wide; a difference of a few tasks is not significant.

Non-inferiority gate (mechanism ON must not lower pass rate by more than 5 points):
- [real: qwen2.5:0.5b] tool_search  on 0/4 vs off 0/4: PASS — passes, but 4 tasks cannot establish non-inferiority at this margin
- [real: qwen2.5:0.5b] ptc          on 0/4 vs off 0/4: PASS — passes, but 4 tasks cannot establish non-inferiority at this margin
- [real: qwen2.5:0.5b] compaction   on 0/4 vs off 0/4: PASS — passes, but 4 tasks cannot establish non-inferiority at this margin
- [real: qwen3.5-coder:latest] tool_search  on 4/4 vs off 4/4: PASS — passes, but 4 tasks cannot establish non-inferiority at this margin
- [real: qwen3.5-coder:latest] ptc          on 4/4 vs off 4/4: PASS — passes, but 4 tasks cannot establish non-inferiority at this margin
- [real: qwen3.5-coder:latest] compaction   on 4/4 vs off 4/4: PASS — passes, but 4 tasks cannot establish non-inferiority at this margin
