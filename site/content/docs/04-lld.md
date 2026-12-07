# 04 — Low-Level Design (LLD)

> The Go skeleton in this repo implements §2–§4 interfaces as compiled stubs.
> This doc is the contract; code that violates it needs an ADR explaining why.

## 1. Package layout

```
cmd/GIF/main.go            CLI dispatch (run/resume/eval/sleep/replay/serve-mcp)
internal/
  agent/    loop.go (ReAct core) · supervisor.go · worker.go · patterns.go (plan-execute, reflect)
  llm/      client.go (interface) · fake.go (deterministic) · http.go (provider adapter slot)
  mcp/      client.go · server.go · tools.go (coding tools exposed as MCP tools)
  a2a/      card.go (Agent Card) · delegate.go
  tools/    tools.go (native impls behind same Tool interface) · sandbox.go
  context/  manager.go (truncate/compact) · scratchpad.go · memory.go (lessons)
  rag/      indexer.go · graph.go (code graph) · retriever.go
  guard/    policy.go (allow/approve/deny) · redact.go (secrets) · audit.go
  heal/     checkpoint.go · retry.go (classification+backoff) · sleep.go (consolidation)
  eval/     runner.go (golden tasks) · metrics.go · ablate.go (flags)
  obs/      log.go (run_id structured logging) · trace.go
  store/    store.go (SQLite: runs, events, checkpoints, lessons, index)
evals/tasks/<id>/  task.yaml + repo/ + check.sh|check.go (verifiable success)
```

## 2. Core interfaces (Go)

```go
// llm/client.go — loop depends only on this
type Client interface {
    Complete(ctx context.Context, req Request) (Response, error)
}
type Request struct {
    System   string        // stable prefix — byte-identical across turns (cache)
    Messages []Message     // task + compacted history + recent turns
    Tools    []ToolSchema  // discovered via MCP tools/list when available
    Budget   Budget        // max tokens / USD for this call
}
type Response struct {
    Text      string
    ToolCalls []ToolCall  // empty => model believes it is done (NOT a stop by itself)
    Usage     Usage       // tokens in/out, cost estimate
}

// tools/tools.go — native and MCP tools share this shape
type Tool interface {
    Schema() ToolSchema
    Call(ctx context.Context, args json.RawMessage) (Result, error)
}
type Result struct {
    Output    string // pre-truncated at source (cap ~10KB, tail for logs)
    Truncated bool
    Mutating  bool   // true => checkpoint before execution
}

// mcp/client.go
type MCPClient interface {
    ListTools(ctx context.Context) ([]ToolSchema, error)
    CallTool(ctx context.Context, name string, args json.RawMessage) (Result, error)
}

// guard/policy.go — every tool call passes here
type Decision int
const ( Deny Decision = iota; AskHuman; Allow )
type Policy interface {
    Check(call ToolCall, ws Workspace) Decision // + reason string for audit
}

// heal/checkpoint.go
type Checkpointer interface {
    Snapshot(runID string) error                 // git stash/commit or file copy of workspace diff
    Restore(runID string) error
}

// context/manager.go
type Manager interface {
    BuildMessages(state RunState) []llm.Message  // system + task + summary + recent turns
    Observe(turn Turn) error                     // append, truncate, maybe compact
    CompactNow(summary string) error
}
```

## 3. Agent loop state machine

```
            ┌─────────────┐  tool_calls==∅ AND verify OK
            │   PLANNING  ├──────────────────────────────► DONE
            └──────┬──────┘
                   ▼
            ┌─────────────┐  budget/turns exhausted
            │  REASONING  ├──────────────────────────────► PARTIAL (handoff note)
            └──────┬──────┘
                   ▼ tool_calls present
            ┌─────────────┐  policy=Deny ──► error-result to model (loop continues)
            │   GATING    ├─ policy=Ask ───► human approve/deny (timeout => Deny)
            └──────┬──────┘
                   ▼ Allow
            ┌─────────────┐  mutating? ──► CHECKPOINT ──► EXECUTE (timeout, cap)
            │  EXECUTING  ├─ error: transient? ──► harness retry (no model turn)
            └──────┬──────┘   └─ reasoning? ──► structured error-result to model
                   ▼
            ┌─────────────┐  same call ×2 / same error ×3 / no state change ×N
            │  OBSERVING  ├──────────────────────────────► PLAN-REVISION (inject hint)
            └──────┬──────┘
                   └──► back to REASONING        verify(task) each turn ──► DONE?
```

**Stop = verifiable signal** (tests pass / file exists / checker exit 0),
never the model's claim alone. Ceilings always produce a partial handoff.

## 4. Key algorithms

### 4.1 Loop/stall detection
Hash `(tool_name + canonical_args)`. Same hash twice consecutively, or same
error text 3×, or N=4 turns with zero workspace diff → inject intervention
message naming the repetition → force plan-revision turn. (§05)

### 4.2 Context compaction
When estimated tokens > 65% of window: keep verbatim = system prompt, original
task, last K turns; summarise the middle into
`{goal, decisions, files_touched, test_state, next_step, open_errors}`;
raw turns remain in the run store (never deleted, just out of context).

### 4.3 Retry classification (healing L0/L1)
| Class | Examples | Handler |
|-------|----------|---------|
| Transient | 429, timeout, flaky test once | Harness retry, exponential backoff + jitter, ≤3, no model turn |
| Recoverable-reasoning | ENOENT, syntax error, wrong path | Return structured error + hint as tool result; model self-corrects |
| Policy | Denied command, out-of-workspace path | Return denial reason; never retry same call |
| Fatal | Auth revoked, disk full, budget gone | Exit loop with partial handoff + report |

### 4.4 Retrieval query → context pack
Query = task goal + current file + last error. Rank: symbol/exact-match >
import-graph neighbours > embedding similarity. Pack ≤ fixed token slice,
always with `path:line` citations so the verifier (and examiner) can check grounding.

## 5. Storage schema (SQLite, abbreviated)

```sql
runs(run_id PK, task, repo_path, config_json, started_at, status,   -- running|done|partial|failed
     turns, tokens_in, tokens_out, cost_usd, wall_ms)
events(id PK, run_id FK, seq, ts, kind,          -- llm|tool|policy|checkpoint|heal|system
       payload_json)                              -- full transcript, secret-redacted
checkpoints(id PK, run_id FK, seq, git_ref, note, created_at)
lessons(id PK, scope, pattern, outcome, evidence_run_id, uses, successes, created_at, sleep_cycle)
code_index(path PK, symbols_json, imports_json, hash, updated_at)   -- freshness via hash
audit(id PK, run_id FK, seq, tool, args_redacted, decision, reason, actor)  -- human|policy
```

## 6. Configuration (single YAML/JSON per run, stored in `runs.config_json`)

```yaml
model: { planner: strong, worker: main, summarise: cheap }
budget: { max_turns: 50, max_tokens: 200000, max_usd: 2.00 }
ablations: { healing: true, memory: true, multi_agent: true, rag: true, compaction: true }
policy: { workspace_root: ".", network: deny, destructive: ask }
```

Ablations are first-class config — the eval harness flips exactly one flag at a
time (§09). If a mechanism shows no gain, the thesis reports that honestly.
