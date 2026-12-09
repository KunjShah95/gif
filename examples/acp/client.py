#!/usr/bin/env python3
"""Reference client for `gif acp` (Agent Client Protocol subset).

Starts the agent, creates a session, sends one prompt, prints streamed
updates, approves (or, with --reject, rejects) permission requests, and exits
non-zero if the run does not end with stopReason "end_turn".

    python3 examples/acp/client.py --workspace /tmp/ws -- ./gif acp -fake -script examples/acp/script.json
"""
import argparse, json, subprocess, sys, threading

ap = argparse.ArgumentParser()
ap.add_argument("--workspace", required=True)
ap.add_argument("--prompt", default="write a greeting file")
ap.add_argument("--reject", action="store_true", help="reject every permission request")
ap.add_argument("agent", nargs=argparse.REMAINDER, help="-- <agent command...>")
args = ap.parse_args()
cmd = [a for a in args.agent if a != "--"]
proc = subprocess.Popen(cmd, stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True, bufsize=1)
next_id = 0
lock = threading.Lock()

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

def wait_for(rid):
    """Read frames until the response to rid arrives, handling notifications
    and agent->client requests (permissions) on the way."""
    while True:
        m = read()
        if m.get("method") == "session/update":
            u = m["params"]["update"]
            kind = u.get("sessionUpdate")
            if kind == "agent_message_chunk":
                print("agent:", u["content"]["text"])
            elif kind == "tool_call":
                print(f"tool [{u['status']}] {u['title']}")
                for c in u.get("content", []):
                    if c.get("type") == "diff":
                        print(f"  diff {c['path']}: +{len(c['newText'].splitlines())} lines")
        elif m.get("method") == "session/request_permission":
            tc = m["params"]["toolCall"]
            choice = "reject" if args.reject else "allow"
            print(f"permission for {tc['title']!r} ({tc['kind']}) -> {choice}")
            send({"id": m["id"], "result": {"outcome": {"outcome": "selected", "optionId": choice}}})
        elif m.get("id") == rid:
            if "error" in m:
                sys.exit("error: " + m["error"]["message"])
            return m["result"]

info = wait_for(request("initialize", {"protocolVersion": 1, "clientCapabilities": {}}))
print("connected to", info["agentInfo"]["name"], info["agentInfo"]["version"])
sid = wait_for(request("session/new", {"cwd": args.workspace, "mcpServers": []}))["sessionId"]
res = wait_for(request("session/prompt", {"sessionId": sid, "prompt": [{"type": "text", "text": args.prompt}]}))
print("stopReason:", res["stopReason"])
proc.stdin.close()
proc.wait(timeout=10)
sys.exit(0 if res["stopReason"] == "end_turn" else 1)
