# 08 — RAG & GraphRAG-lite over a Codebase

## 1. Why retrieval (B10)

An agent that greps blindly edits the wrong file and misses callers. Retrieval
grounds edits in the actual codebase — and every retrieved chunk carries
`path:line` citations so grounding is checkable.

## 2. Index (built by indexer, refreshed by sleep cycle)

Per file: cleaned source chunks (by symbol/function where parseable, else windowed),
symbol table (defs), import edges, symbol→file map, content hash (freshness).
Stored in SQLite `code_index` (§04.5). Go-aware parsing via `go/parser` for Go
repos; regex/heuristic symbol extraction as language-agnostic fallback.

## 3. Code graph (GraphRAG-lite)

Nodes = files, symbols. Edges = imports, defines, references (best-effort static).
Query expansion: task mentions `parseConfig` → include its file, its importers,
and symbols it references. This is the honest v1 of "GraphRAG": graph-guided
retrieval context packs today; community-summary GraphRAG = Tier 3 future work,
named as such.

## 4. Retrieval → context pack

```
rank: exact symbol match > graph neighbours > keyword > embedding similarity
pack: ≤ N tokens (config), each item cited path:line, deduped, freshest-first
inject: as context at planning time + on-demand tool `code.search` / MCP resource
```

## 5. Evaluation hook

Ablation `--ablate no-rag` on golden tasks (§09, §11): if grounded retrieval
doesn't improve success or wrong-file edits fall, report the number either way.
