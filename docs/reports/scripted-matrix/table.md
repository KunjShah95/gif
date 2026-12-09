| mode | configuration | pass | pass rate (95% CI) | turns/task | tokens | τ (weighted) | cached in | USD | recovered | $/success | Δ pass vs baseline |
|---|---|---|---|---|---|---|---|---|---|---|---|
| scripted | baseline | 24/24 | 100% (86–100%) | 1.1 | 43628 | 43628 | 0 | $0.0000 | 3 | — | — |
| scripted | −heal | 24/24 | 100% (86–100%) | 1.1 | 43628 | 43628 | 0 | $0.0000 | 3 | — | 0 (null) |
| scripted | −retry | 24/24 | 100% (86–100%) | 1.1 | 43628 | 43628 | 0 | $0.0000 | 3 | — | 0 (null) |
| scripted | −loopblock | 24/24 | 100% (86–100%) | 1.1 | 43628 | 43628 | 0 | $0.0000 | 3 | — | 0 (null) |
| scripted | −detail | 24/24 | 100% (86–100%) | 1.1 | 43628 | 43628 | 0 | $0.0000 | 3 | — | 0 (null) |
| scripted | −memory | 24/24 | 100% (86–100%) | 1.1 | 43628 | 43628 | 0 | $0.0000 | 3 | — | 0 (null) |
| scripted | −rag | 24/24 | 100% (86–100%) | 1.1 | 43628 | 43628 | 0 | $0.0000 | 3 | — | 0 (null) |
| scripted | −tool_search | 24/24 | 100% (86–100%) | 1.1 | 248396 | 248396 | 0 | $0.0000 | 3 | — | 0 (null) |
| scripted | −ptc | 24/24 | 100% (86–100%) | 1.1 | 29183 | 29183 | 0 | $0.0000 | 3 | — | 0 (null) |
| scripted | −compaction | 24/24 | 100% (86–100%) | 1.1 | 43551 | 43551 | 0 | $0.0000 | 3 | — | 0 (null) |
| scripted | −coord | 24/24 | 100% (86–100%) | 1.1 | 37985 | 37985 | 0 | $0.0000 | 3 | — | 0 (null) |

Non-inferiority gate (mechanism ON must not lower pass rate by more than 5 points):
- tool_search  on 24/24 vs off 24/24: PASS
- ptc          on 24/24 vs off 24/24: PASS
- compaction   on 24/24 vs off 24/24: PASS
- coord        on 24/24 vs off 24/24: PASS
