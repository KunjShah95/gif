# 35 — JavaScript extensions

GIF loads embeddable JavaScript extensions (pi parity, issue #87): small
`.js` files that register custom tools the model can call, executed in
an embedded goja VM (the same pure-Go JS engine behind `run_code` — no
Node dependency, single static binary).

## Loading and trust

Extensions are code, so discovery follows the same trust gate as hooks:

- **User level** `~/.gif/extensions/*.js` — always loads.
- **Workspace** `<workspace>/.gif/extensions/*.js` — loads only when the
  workspace is trusted (`-trust-config` / `GIF_TRUST_WORKSPACE_CONFIG`).
- **Explicit** `-extension <path>` (repeatable; file or directory) on
  `gif run` — loads because you asked for it.

Load failures (syntax errors, bad `registerTool` calls) are warnings on
stderr (`[extensions] ...`); one bad file never bricks startup. A
missing explicit `-extension` path is fatal.

## API

```js
gif.extension({ name: "mine" });            // optional metadata
gif.log("hello");                            // collected; load logs print as warnings,
                                             // execute logs prefix the tool result
gif.registerTool({
  name: "double",
  description: "double a number",
  parameters: { type: "object", properties: { n: { type: "number" } }, required: ["n"] },
  execute: (args) => String(args.n * 2),     // string | async () => string
});
gif.registerTool({
  name: "summarize_file",
  description: "read a file via the host tools and report its size",
  parameters: { type: "object", properties: { path: { type: "string" } }, required: ["path"] },
  execute: async (args) => {
    const text = gif.tools.read_file({ path: args.path });   // throws on error
    return args.path + ": " + text.length + " chars";
  },
});
```

- `gif.tools.<name>(args)` and `gif.tools.call(name, args)` call host
  tools (the native catalogue) through the **same policy gate,
  checkpoints and hooks** as model tool calls — an extension cannot
  bypass approvals by calling `write_file` through the bridge.
  Bridge errors throw in JS (use try/catch).
- `execute` may be synchronous or `async` (it may `await`
  `gif.tools.*` calls). It must return a string (or a JSON-serialisable
  value, which is marshalled). Per-call timeout defaults to 2 minutes
  and interrupts the VM.
- The VM has no `require`/`import`, no filesystem/network/process
  access — `gif.tools` is the only host capability, plus `gif.log` and
  `console.log`.
- Tool-name collisions with native or earlier extension tools are
  advertised as `<extension>__<tool>`; the model sees the advertised
  name.
- Extension tools face the same approval policy as MCP/plugin tools:
  names without a recognised read-only token Ask before running (and
  can be pre-approved with `/permissions allow ...`). Their bridge
  calls are gated individually as well.

## Limits (v1)

- Registered in `gif run` (including REPL and TUI session submits via
  the shared run config). `gif rpc`, `gif acp`, `gif serve-api` and
  eval do not load extensions yet.
- One VM per extension file; calls into one extension are serialized.
- No TypeScript compilation — write plain JS (goja is ES2020-ish).

## Example

`.gif/extensions/greet.js`:

```js
gif.registerTool({
  name: "greet",
  description: "write a greeting file using the host write tool",
  parameters: { type: "object", properties: { who: { type: "string" } }, required: ["who"] },
  execute: (args) => {
    gif.tools.write_file({ path: "greeting.txt", content: "hello " + args.who + "\n" });
    return "greeted " + args.who;
  },
});
```

With `-trust-config`, the model can then call `greet` like any native
tool.
