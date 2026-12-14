#!/usr/bin/env python3
"""Reference client for `gif acp` (Agent Client Protocol subset, issue #42).

Starts the agent, creates (or loads) a session, sends one prompt, prints
streamed updates, approves (or, with --reject, rejects) permission requests,
serves fs/* and terminal/* agent->client requests when the matching
capabilities are opted into, and exits non-zero if the run does not end
with stopReason "end_turn".

    python3 examples/acp/client.py --workspace /tmp/ws -- ./gif acp -fake -script examples/acp/script.json
    python3 examples/acp/client.py --workspace /tmp/ws --fs --terminal --image shot.png -- ./gif acp -fake -script script.json
    python3 examples/acp/client.py --workspace /tmp/ws --load sess_1 -- ./gif acp
"""
import argparse, base64, json, mimetypes, os, subprocess, sys, threading

ap = argparse.ArgumentParser()
ap.add_argument("--workspace", required=True)
ap.add_argument("--prompt", default="write a greeting file")
ap.add_argument("--reject", action="store_true", help="reject every permission request")
ap.add_argument("--fs", action="store_true", help="advertise fs/read_text_file + fs/write_text_file and serve them from disk")
ap.add_argument("--terminal", action="store_true", help="advertise the terminal capability and run terminal/* commands locally")
ap.add_argument("--image", help="attach this image file to the prompt as an image block")
ap.add_argument("--load", metavar="SESSION_ID", help="session/load this persisted session instead of session/new")
ap.add_argument("--mcp", action="append", default=[], metavar="NAME=URL", help="MCP server to pass in session/new (repeatable)")
ap.add_argument("agent", nargs=argparse.REMAINDER, help="-- <agent command...>")
args = ap.parse_args()
cmd = [a for a in args.agent if a != "--"]
proc = subprocess.Popen(cmd, stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True, bufsize=1)
next_id = 0
lock = threading.Lock()
terminals = {}  # id -> (output, exit_code)
term_seq = 0

def send(msg):
    msg["jsonrpc"] = "2.0"
    with lock:
        proc.stdin.write(json.dumps(msg) + "\n")
        proc.stdin.flush()

def request(method, params):
    global next_id
    next_id += 1
    send({"id": next_id, "method": method, "params": params})
    return next_id

def read():
    line = proc.stdout.readline()
    if not line:
        sys.exit("agent closed the connection")
    return json.loads(line)

def handle_agent_request(m):
    """Answer an agent->client request (permission, fs, terminal)."""
    method, params = m.get("method"), m.get("params", {})
    if method == "session/request_permission":
        tc = params["toolCall"]
        choice = "reject_once" if args.reject else "allow_once"
        # Note: the server matches optionId "allow"/"reject"; send those.
        choice = "reject" if args.reject else "allow"
        print(f"permission for {tc['title']!r} ({tc['kind']}) -> {choice}")
        send({"id": m["id"], "result": {"outcome": {"outcome": "selected", "optionId": choice}}})
    elif method == "fs/read_text_file":
        path = params["path"]
        try:
            with open(path, encoding="utf-8") as f:
                content = f.read()
        except OSError as e:
            send({"id": m["id"], "error": {"code": -32000, "message": str(e)}})
            return
        print(f"fs/read_text_file {path} ({len(content)} chars)")
        send({"id": m["id"], "result": {"content": content}})
    elif method == "fs/write_text_file":
        path, content = params["path"], params.get("content", "")
        os.makedirs(os.path.dirname(path) or ".", exist_ok=True)
        with open(path, "w", encoding="utf-8") as f:
            f.write(content)
        print(f"fs/write_text_file {path} ({len(content)} chars)")
        send({"id": m["id"], "result": {}})
    elif method == "terminal/create":
        global term_seq
        term_seq += 1
        tid = f"term_{term_seq}"
        command, cwd = params.get("command", ""), params.get("cwd") or args.workspace
        print(f"terminal/create {tid}: {command!r} (cwd={cwd})")
        run = subprocess.run(command, shell=True, cwd=cwd, capture_output=True, text=True, timeout=120)
        terminals[tid] = (run.stdout + run.stderr, run.returncode)
        send({"id": m["id"], "result": {"terminalId": tid}})
    elif method == "terminal/wait_for_exit":
        _, code = terminals.get(params.get("terminalId"), ("", -1))
        send({"id": m["id"], "result": {"exitCode": code}})
    elif method == "terminal/output":
        out, _ = terminals.get(params.get("terminalId"), ("", -1))
        send({"id": m["id"], "result": {"output": out, "truncated": False}})
    elif method in ("terminal/kill", "terminal/release"):
        terminals.pop(params.get("terminalId"), None)
        send({"id": m["id"], "result": {}})
    else:
        send({"id": m["id"], "error": {"code": -32601, "message": f"unsupported: {method}"}})

def wait_for(rid):
    """Read frames until the response to rid arrives, handling notifications
    and agent->client requests on the way."""
    while True:
        m = read()
        if m.get("method") == "session/update":
            u = m["params"]["update"]
            kind = u.get("sessionUpdate")
            if kind == "agent_message_chunk":
                print("agent:", u["content"]["text"])
            elif kind == "user_message_chunk":
                print("you (replayed):", u["content"]["text"])
            elif kind == "tool_call":
                print(f"tool [{u['status']}] {u['title']}")
                for c in u.get("content", []):
                    if c.get("type") == "diff":
                        old = c.get("oldText")
                        print(f"  diff {c['path']}: +{len(c['newText'].splitlines())} lines" + (f", old {len(old.splitlines())} lines" if old is not None else ""))
        elif m.get("method"):
            handle_agent_request(m)
        elif m.get("id") == rid:
            if "error" in m:
                sys.exit("error: " + m["error"]["message"])
            return m["result"]

caps = {}
if args.fs:
    caps["fs"] = {"readTextFile": True, "writeTextFile": True}
if args.terminal:
    caps["terminal"] = True
info = wait_for(request("initialize", {"protocolVersion": 1, "clientCapabilities": caps}))
print("connected to", info["agentInfo"]["name"], info["agentInfo"]["version"])
print("agentCapabilities:", info.get("agentCapabilities"))
mcp_servers = []
for spec in args.mcp:
    name, _, url = spec.partition("=")
    mcp_servers.append({"name": name, "url": url})
if args.load:
    wait_for(request("session/load", {"sessionId": args.load, "cwd": args.workspace, "mcpServers": mcp_servers}))
    sid = args.load
    print("loaded session", sid)
else:
    sid = wait_for(request("session/new", {"cwd": args.workspace, "mcpServers": mcp_servers}))["sessionId"]
    print("session", sid)
blocks = [{"type": "text", "text": args.prompt}]
if args.image:
    mime = mimetypes.guess_type(args.image)[0] or "image/png"
    with open(args.image, "rb") as f:
        blocks.append({"type": "image", "mimeType": mime, "data": base64.b64encode(f.read()).decode()})
    print("attached image", args.image, mime)
res = wait_for(request("session/prompt", {"sessionId": sid, "prompt": blocks}))
print("stopReason:", res["stopReason"])
proc.stdin.close()
proc.wait(timeout=10)
sys.exit(0 if res["stopReason"] == "end_turn" else 1)