# Token, attention and leverage layers + Claude Code parity

GIF implements the mechanisms of the MiniMax Code technical report (token efficiency, attention management, leverage) and the everyday workflow features of Claude Code. Everything below is tested offline with scripted models; **none of it has been benchmarked against a real model here**, so the report's headline numbers (−23% tokens, −26% cost, …) are *not* claimed for GIF.

## Token layer

| Mechanism | How GIF does it |
|---|---|
| Tool Search | Past `min(27.5k tokens, 15% of window)` or 64 tools, extension tool schemas are withheld; the model sees `tool_search` + `mcp_invoke` and a frozen catalog. Calls are rewritten into the real tool **before** the policy gate. Arguments are repaired losslessly (`"3"`→3, scalar→array). `GIF_TOOL_SEARCH=off` disables. |
| Programmatic tool calling | `run_code` runs a JS body in a pure-Go interpreter. `tools.read_file({...})` returns `{ok, result \| error}` (never throws), `tools.parallel([...])` batches. No fs/net/process; 200 calls, 120 s, 20 k chars. Every inner call passes the same policy/approval/checkpoint gate. `GIF_PTC=off` disables. |
| Prefix freezing | System prompt + tool list are byte-identical within a run; `gif eval` reports prefix changes (must be 0). |
| Compaction + retrieval | Compacts at 60% of the window (`GIF_COMPACT_SOFT`), keeps a ≤500-token ledger of user constraints, archives removed turns for `history_search`. |
| Weighted tokens τ | `uncached + 0.2·cached + 4·output`, from provider cache fields (OpenAI, DeepSeek, Anthropic). |
| Skill catalog budget | All skill names always listed; descriptions fit `min(2% window, 5000)` tokens ranked by relevance × usage decay. |

### run_code ergonomics

- **Typed signatures:** `run_code`'s description renders each tool's JSON Schema as a TypeScript-style type: enums become literal unions (`env: "dev"|"prod"`), arrays `string[]`, nested objects inline (to depth 3, then `object`), `oneOf`/`anyOf`/nullable unions.
- **Inner-call trace:** every program's tool calls are recorded; the TUI shows a `⧉ run_code · N call(s)` block with per-call ✓/✗. The block is collapsed by default: `{`/`}` select a block, `z` toggles it (or click it), `e`/`w` expand/collapse all, and the expanded view lists every call with its args, duration and error (nothing is counted away).
- **Dry run:** `run_code {dry_run: true}` executes read-only tools (`read_file`, `list_dir`, `search`, `code_context`, `git_diff`, `git_status`) but only *lists* every other call (`[WOULD RUN] write_file …`) with stub results. Control flow after a stubbed call can differ from a real run.

### Tool Search retrieval quality

`tool_search` fuses three rankers with reciprocal-rank fusion: BM25 (with light stemming), a character-trigram tf-idf cosine (typo/morphology tolerant), and — only when `GIF_EMBED_MODEL` is set (Ollama / OpenAI-compatible, same settings as `gif index`) — embedding cosine. Embedding failure degrades silently to lexical ranking.

Synthetic recall eval (`go test ./internal/toolsearch -v`): 220 tools over 11 servers, queries paraphrase the verb so they never reuse the tool's wording.

| Query set | BM25 only | BM25 + trigram |
|---|---|---|
| Paraphrased verb, 440 queries, recall@5 | 0.995 | 1.000 |
| Paraphrased verb, recall@1 | 0.325 | 0.332 |
| Typos in the query (220), recall@5 | 0.445 | 0.709 |
| Object paraphrased to a synonym (96), recall@5 | 0.500 | 0.490 |

Honest reading: the lexical rankers saturate recall@5 on easy queries and are weak on synonym queries (≈0.5) — that gap is what the embedding ranker exists for. The embedder path is tested only with a stand-in concept embedder (0.49 → 0.99), which proves the fusion wiring, **not** a real model's quality; no real embedding model was run here.

## Attention layer

`task` delegates to an isolated sub-agent with a fresh context and returns a bounded `<task-report>` (head+tail truncation). With `-coord` the async family is available: `task_create`, `task_list`, `task_report`, `task_cancel`, `task_retry`, `task_review`.

- FIFO queue: ≤3 running, ≤20 queued. Cancelling one task never touches the others.
- Task sessions cannot delegate (depth 1) and see the ledger (`id [status] title`) in their prompt.
- State lives in `.gif/coord/tasks.json`; after a crash running tasks become `interrupted` (retry with `task_retry`) and finished reports are delivered **exactly once** (watermark).
- `task_review` starts an independent reviewer that must verify claims against the workspace and answer PASS/FAIL; the coordinator decides closure.
- `-worker-model M` routes task sessions to a different (cheaper) model than the coordinator.
- `isolate: true` (on `task` / `task_create`) runs the task in its own temporary git worktree. Its changes come back as a patch; `task_apply <id>` checks it (`git apply --check`) and merges it, or reports the conflict and leaves the workspace untouched. When two isolated tasks change the same file the later report carries an `overlap warning`. Outside a git repo the task falls back to the shared workspace and says so.
- Live progress: the ledger shows each running task's turn, last tool and checker state (`t1 [running turn 4, last run_command, checks failing]`); the TUI gets collapsible `task_progress` blocks (same `{ }` / `z` / `e` / `w` keys as the run_code trace). `task_message <id> <text>` steers one queued/running task (read before its next model call); finished tasks refuse it, and `task_cancel` stays per-task.
- Caveat: non-isolated background tasks share the workspace; give them disjoint files or read-only briefs.

## Leverage layer: plugin packages

A package is a directory with `gif-package.json`:

```json
{"name":"acme-deploy","version":"1.0.0","description":"Deploy helpers",
 "skills":["skills/deploy"],"commands":["commands/ship.md"],"hooks":"hooks.json",
 "mcp_servers":[{"name":"deployer","command":"deployer-mcp"}]}
```

```bash
gif package validate DIR        # deterministic, offline; refuses injections, secrets, path escapes, symlinks
gif package install DIR|NAME    # [-user] [-catalog index.json|https://…]
gif package list | remove NAME
gif package cost [-delta 800]   # holding cost per turn + break-even report
```

### Catalogs, versions, integrity and signing

```bash
gif package -catalog index.json catalog [query]           # list entries ([signed] marks signed ones)
gif package -catalog index.json install acme-kit@^1.2     # constraint: 1.2.3, ^1.2.0, ~1.2.0, ">=1.0.0 <2.0.0"
gif package -catalog index.json -trusted-keys keys.txt install acme-kit   # require a valid signature
gif package update [NAME]                                  # newest version satisfying the recorded constraint
gif package digest DIR | keygen | sign -key priv.txt DIR   # publisher tooling
```

An index is a JSON array (or `{"packages":[...]}`) of `{name, version, description, source, sha256, sig}`; `source` is a directory or an https git URL. The **tree digest** (`sha256`) is mandatory for catalog installs: GIF fetches the package, recomputes the digest and refuses on any mismatch, on a manifest that disagrees with the entry, or (with `-trusted-keys`) on a missing/invalid ed25519 signature over `gif-package:<name>@<version>:<digest>`. `update` verifies the same way, keeps the old version when verification or install fails, and rolls back a failed install. Installing straight from a URL or directory is allowed for local directories only.

### Pruning and promotion

`gif package prune` plans removals from the holding-cost data (dry-run by default; nothing is proposed with fewer than 50 observed turns). `-apply` moves items to `.gif/trash/<stamp>` (reversible), and `-gate DIR` runs an eval suite before/after and rolls everything back if the pass count drops. `gif package promote` lists learned skills with ≥3 uses and ≥80% success; `promote -name N -desc D SKILL…` scaffolds a validated package from them (usage counters stay local). The gate with scripted cards cannot see skill effects: use `-real` for a meaningful gate.

Skills are materialised into `.gif/skills` (so catalog budgeting and usage accounting apply), commands appear as `/<package>:<name>`, hooks and MCP servers activate in the user scope always and in the workspace only with `-trust-config`. An existing skill of the same name blocks the install.

`gif package cost` prints each package's holding cost *h* (tokens always in context: skill catalog lines plus an assumed 400 tokens per inline MCP server) and the report's break-even use rate **r\* = α_c·h/Δ** (α_c = 0.2). Δ is an assumption you supply (`-delta`); the observed rate is skill loads per agent turn from this workspace. Packages used less often than r\* are flagged `REVIEW`.

## Claude Code parity

| Claude Code | GIF |
|---|---|
| `CLAUDE.md` / memory files | `AGENTS.md`, `CLAUDE.md`, `GIF.md` from `~/.gif`, `~/.claude`, and every directory from the git root down; `@path` imports (depth 3); 24 KB cap |
| Hooks | `PreToolUse` (exit 2 blocks, stderr is the reason), `PostToolUse`, `Stop` in `~/.gif/hooks.json` or `.gif/hooks.json` (**workspace hooks need `-trust-config`**); matcher is a tool-name regexp |
| Custom slash commands | `.gif/commands/**/*.md` with `$ARGUMENTS`, `$1..$9`, front-matter `description`; `dir/name.md` → `/dir:name` |
| `/compact /init /review /cost` | built in (`/cost` points at `gif stats`) |
| Subagents | `task` tool (above) plus named definitions in `.gif/agents/*.md` / `~/.gif/agents` (workspace wins): front-matter `name`, `description` (required: it is how the model decides to delegate), `tools` (allow-list of `tool` / `tool(glob)` rules), `model`, `max_turns`; the body is the subagent's system prompt. The scope is enforced by the policy gate **and** the other tools are hidden; `model` routes that subagent to its own client; invalid files are skipped with a warning |
| Headless | `gif run -p "…" -output-format text\|json\|stream-json` |
| Persisted permissions | `~/.gif/settings.json` and `.gif/settings.json`: `{"permissions":{"allow":[],"ask":[],"deny":[]}}`, rules are `tool` or `tool(glob)`. deny > ask > allow; allow only pre-approves what the policy would *ask* about and never lifts a hard denial (secrets, workspace escape). Workspace `allow` rules need `-trust-config`; workspace `ask`/`deny` always apply. `/permissions [allow\|ask\|deny\|remove RULE] [workspace]`; the approval dialog's `a` key saves a user-level rule (e.g. `run_command(go test*)`; compound shell commands are never generalised). `gif doctor` lists active and ignored rules |
| Allowed / disallowed tools | `-allow-tools a,b` / `-deny-tools "run_command(rm *),write_file"` (name, optional argument glob) |
| Checkpoints / rewind | `/undo`, `/redo`, `/restore <run-id> [seq]` |
| `/cost` + status line | session header shows `τ · cache % · $`; `/cost` prints real totals; `gif stats` uses the same fold |
| MCP | `gif mcp`, `gif.yaml`, package servers |

Not at parity yet: IDE extensions, a plugin marketplace service (only static catalogs), and real-model validation of any of the above.
