# 03 — High-Level Design (HLD)

## 1. System context

```mermaid
flowchart LR
    U[Developer / Examiner] --> CLI[GIF CLI]
    CLI --> SUP[Supervisor Agent]
    SUP --> W1[Coder Worker]
    SUP --> W2[Tester / Reviewer Worker]
    SUP -. A2A-lite .-> EXT[External Agent]
    W1 --> LOOP[Agent Loop / ReAct Core]
    LOOP --> LLM[LLM Provider<br/>real API or FakeLLM]
    LOOP --> MCPc[MCP Client]
    MCPc -->|JSON-RPC| MCPs[MCP Coding-Tools Server]
    LOOP --> CTX[Context Manager<br/>scratchpad + compaction]
    LOOP --> RAG[Retrieval<br/>code index + graph]
    LOOP --> GUARD[Policy / Guardrails]
    GUARD --> TOOLS[Sandboxed Tools<br/>fs · shell · tests · git]
    LOOP --> STORE[(Run Store<br/>SQLite: traces, checkpoints, lessons)]
    SLEEP[Sleep-Time Consolidation<br/>background job] --> STORE
    SLEEP --> RAG
    EVAL[Eval Harness] --> CLI
    EVAL --> STORE
```

**Design rule:** the LLM never touches tools, disk, or shell directly. It proposes;
the harness (loop + policy + sandbox) disposes. All intelligence that improves
reliability lives in the harness — that is the thesis.

## 2. Containers (deployable units)

| Container | Implementation | Notes |
|-----------|----------------|-------|
| `GIF` CLI (primary) | Go binary, `cmd/GIF` | Runs agents in-process; subcommands: `run`, `resume`, `eval`, `sleep`, `replay`, `serve-mcp` |
| MCP tools server | same binary, `serve-mcp` mode (stdio JSON-RPC) | Separation proves MCP is a real protocol boundary, not function calls in disguise |
| Run store | SQLite file in workspace `.GIF/` | Zero-install; portable for viva demo |
| Optional A2A peer | same binary, HTTP mode (Phase 3) | Agent Card at `/.well-known/agent-card.json` |

## 3. Component responsibilities

| Component | Responsibility | Must NOT do |
|-----------|---------------|-------------|
| Supervisor | Plan, delegate self-contained briefs, integrate worker summaries, own stop/budget decisions | Micro-manage worker turns; absorb worker transcripts |
| Worker agents | Execute a bounded brief (code / test / review), return summary + evidence (diff, test output) | Talk to user; exceed brief scope |
| Agent loop (ReAct core) | Turn cycle, stop conditions, loop/stall detection, parallel tool calls, error surfacing to model | Decide policy; execute tools itself |
| Context manager | Truncation, scratchpad files, compaction, stable-prefix caching | Silently drop the original task or system prompt |
| MCP client/server | Tool discovery (`tools/list`), schema-validated calls, resources for repo files | Bypass policy engine — server-side tools still pass through guard |
| Policy/guard | Allow/approve/deny per call; secret redaction; audit log | Be optional — no code path reaches tools without it |
| Retrieval | Index + query code graph/chunks; freshness on file change | Inject unbounded content into context |
| Healing engine | Retry classification, checkpoint/restore, plan-revision triggers | Retry reasoning failures blindly (model turns are for reasoning) |
| Sleep consolidator | Offline replay of traces → lessons, pruning, re-index, probes, report | Modify code or prompts without a logged, reversible change |
| Eval harness | Golden tasks, metrics, ablations, transcript replay | Use the real LLM in unit tests (cost/flakiness) |
| Observability | Structured logs with `run_id`, traces, per-run stats | Log secrets |

## 4. Protocols

- **MCP:** JSON-RPC 2.0. Client → server: `initialize`, `tools/list`, `tools/call`,
  `resources/list|read`. Stdio transport for v1 (subprocess server); streamable
  HTTP as stretch. Tool schemas are JSON Schema generated from Go structs.
- **A2A-lite:** Agent Card JSON (name, description, skills[], endpoint) +
  task delegation message `{task_id, brief, context_refs[]}` → result
  `{status, summary, artifacts[]}`. Semantics borrowed from A2A; federation
  across machines is Tier 3.
- **Inter-agent (in-process):** Go interfaces + channels. Workers receive a
  `Brief` value, return a `Result` value. No shared mutable context — shared
  state goes through files (scratchpad) and the run store.

## 5. Data flow (one coding task)

```mermaid
sequenceDiagram
    participant U as User
    participant S as Supervisor
    participant L as Agent Loop
    participant M as LLM
    participant P as Policy
    participant T as Tools (via MCP)
    participant R as Run Store
    U->>S: goal + repo path
    S->>R: load lessons (relevant)
    S->>L: brief (steps, budget, stop = tests pass)
    loop until verifiable stop / budget
        L->>M: messages (stable prefix + task + recent turns)
        M-->>L: tool calls (or final answer)
        L->>P: gate each call
        P-->>L: allow / approve / deny
        L->>T: execute (timeout, output cap)
        T-->>L: result or structured error
        L->>R: checkpoint (if mutating) + trace
        L->>M: tool results appended
    end
    L-->>S: summary + evidence (tests, diff)
    S-->>U: result or partial handoff note
```

## 6. Technology choices (with alternatives rejected)

| Decision | Choice | Why / rejected alternative |
|----------|--------|----------------------------|
| Language | Go 1.22+ | Concurrency, static typing, single binary. Python rejected: portability + "framework wrapper" optics |
| MCP SDK | Official Go SDK if stable at build time; else hand-rolled JSON-RPC over stdio (thin enough, and hand-rolling is itself thesis evidence) | Decide by spike in Phase 1 (doc 10) |
| LLM providers | Own `LLMClient` interface; adapters for HTTP APIs + `FakeLLM` | Never couple loop to one vendor |
| Persistence | SQLite (pure-Go driver) | Zero-install demo; rejected Postgres (setup burden for viva) |
| Retrieval v1 | Keyword + symbol index + embeddings behind one interface; graph = files/symbols/imports edges in SQLite | Full GraphRAG/community summaries = Tier 3 |
| Sandbox v1 | Workspace allowlist + command policy + timeouts + read-only-by-default secrets paths | Containers = documented future work (honest limit) |
| Tracing | Structured JSON logs + optional OpenTelemetry spans interface | No heavy observability stack required to demo |

## 7. Deployment

Single binary + `.GIF/` state dir inside the target workspace.
Demo machine needs only Go (to build) or the prebuilt binary; API keys via env
(`GIF_LLM_API_KEY`); **offline demo mode** (`--fake`) runs the full pipeline
deterministically with `FakeLLM` — use this in the viva if the venue network fails.
