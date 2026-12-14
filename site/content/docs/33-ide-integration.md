# 33 — Editor integration (`gif acp`)

`gif acp` serves GIF to an editor over JSON-RPC 2.0 on stdin/stdout, newline-delimited, using a **subset of the Agent Client Protocol** ([agentclientprotocol.com](https://agentclientprotocol.com)). The editor starts the process, opens a session in a workspace, sends prompts, renders streamed updates (message text, tool calls, file diffs) and answers permission requests.

> Status: written from the protocol description and verified with a scripted reference client (`examples/acp/client.py`) and Go tests. It has **not** been run against a real editor; field-level differences from a given ACP client version are possible.

```
gif acp [-provider P] [-model M] [-base-url U] [-checker CMD] [-max-turns N] [-trust-config]
        [-fake -script script.json]      # deterministic model for testing
```

stdout carries protocol frames only; diagnostics go to stderr.

## Methods

| Direction | Method | Notes |
|---|---|---|
| client → agent | `initialize` | returns `protocolVersion: 1`, `agentCapabilities` (no image/audio/loadSession), `agentInfo` |
| client → agent | `session/new {cwd}` | opens a session rooted at `cwd`; returns `{sessionId}`. History is kept per session (last 40 messages) |
| client → agent | `session/prompt {sessionId, prompt:[{type:"text",text}]}` | runs the agent loop; the response is `{stopReason}` when the turn ends. Only text blocks are used |
| client → agent | `session/cancel {sessionId}` (notification) | cancels the running prompt; it answers `stopReason: "cancelled"` |
| agent → client | `session/update` (notification) | see below |
| agent → client | `session/request_permission` (request) | asks the editor to approve a gated tool call |

Anything else answers JSON-RPC `-32601`. A second prompt in a session that is still running is rejected.

### `session/update` payloads (`params.update.sessionUpdate`)

- `agent_message_chunk` — `{content:{type:"text",text}}`; streamed deltas when the provider streams, otherwise one chunk per model turn.
- `tool_call` — emitted when a tool finishes: `{toolCallId, title, kind: read|edit|execute|other, status: completed|failed, rawInput, content:[…]}`. `write_file` carries a `{type:"diff", path, newText}` block; other results are text (capped at 4 KB). `edit_file` results arrive as text containing a unified diff (not a structured old/new pair). A tool refused by policy or by the human reports `failed`.

### Permissions

Whatever the GIF policy gate would ask a human (destructive or network shell commands, extension tools that look mutating, persisted `ask` rules) becomes `session/request_permission` with options `allow` (`allow_once`) and `reject` (`reject_once`). A rejected call never runs and the agent is told a human denied it. If the connection drops, the call is denied. Persisted `allow`/`deny` rules (`settings.json`, doc 17) still apply before the editor is asked.

## Reference client

`examples/acp/client.py` is a ~80-line client with no dependencies:

```bash
go build -o gif ./cmd/gif
python3 examples/acp/client.py --workspace /tmp/ws -- ./gif acp -fake -script examples/acp/script.json
```

It creates a session, prompts, prints streamed updates and the diff for `hello.txt`, approves the `curl` permission request (`--reject` rejects it) and exits 0 iff `stopReason == "end_turn"`. `cmd/gif/acp_test.go` runs the same flow in-process, plus rejection, cancellation, unknown method and unknown session.

## Not implemented

`session/load`, client-provided file system (`fs/read_text_file`, `fs/write_text_file`: GIF edits the workspace directly), terminals, image/audio prompts, MCP servers passed in `session/new`, `session/set_mode`, and authentication methods.

**Zed verification (issue #66, 2026-12-14):** Zed 1.32.0 (`53049128656d`) launches cleanly with a project `agent_servers` entry for GIF ? no settings/agent errors in `Zed.log`. A full GUI agent-thread pass (selecting GIF in the Agent Panel and prompting) was not driven in this environment; end-to-end protocol evidence is from Zed's official ACP client library: agent-client-protocol SDK 1.1.0 against `gif acp` passes initialize, `session/set_mode` plan/build, fs write through the editor callback, permission requests, terminal create/wait/output, and `session/load` replay + follow-up. That run caught and fixed one protocol bug (live terminal chunks are now `_gif/terminal_output` extension notifications, not an invalid session-update tag). The checker deliberately runs locally via `verifierWithDetail`, never in the editor terminal: it is the harness stop condition and must not depend on editor state.

**GUI drive attempt (2026-12-14, same session):** with GIF registered in user `agent_servers` (pointing at `gif acp -fake -script`), Zed 1.32.0 launched and rendered its first frame on the RTX 4060, but this environment cannot capture GPUI/D3D11 surfaces (GDI `CopyFromScreen` and `PrintWindow` both return blank), UI Automation exposes zero elements, and synthetic keystrokes land inconsistently (one command-palette invocation did create a default-agent thread ? `[agent] Received prompt request` in `Zed.log` ? but reliably selecting the GIF external agent in the thread UI needs pixel-level clicking). The GIF agent-server process was never spawned by Zed in this attempt; no workspace files were written by Zed. User settings were restored byte-for-byte afterwards. The SDK interop above therefore remains the end-to-end protocol evidence, and the literal Zed GUI thread pass is still outstanding.

**GUI drive attempt 2 (2026-12-14):** Zed docs confirm external-agent threads can be started from a keybinding (`agent: new external agent thread`). A `ctrl+alt+g` binding for the GIF server was added (settings/keymap backed up and restored byte-for-byte afterwards, hash-verified), Zed 1.32 launched on the test workspace, and both synthetic-keyboard channels were tried (SendKeys SendInput chords and Win32 PostMessage). One palette invocation created a default-agent thread (`[agent] Received prompt request` in Zed.log), but GPUI/D3D11 surfaces remain uncapturable here (GDI/PrintWindow blank), UI Automation exposes zero elements, and further palette/agent-selection keystrokes landed inconsistently (one attempt opened Settings instead). The GIF agent-server process was never spawned by Zed and no workspace files were written by Zed, so the attempt was stopped rather than risk typing into the user's settings editor. The SDK interop evidence above remains the protocol proof; the literal GUI thread pass is still outstanding.
