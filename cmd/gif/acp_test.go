package main

import (
	"bufio"
	"context"
	"encoding/json"
	"github.com/KunjShah95/gif/internal/guard"
	"github.com/KunjShah95/gif/internal/sandbox"
	"github.com/KunjShah95/gif/internal/store"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KunjShah95/gif/internal/acp"
	"github.com/KunjShah95/gif/internal/llm"
)

// acpClient is a tiny scripted editor: it speaks JSON-RPC over pipes.
type acpClient struct {
	t   *testing.T
	in  io.Writer
	out *bufio.Scanner
	id  int
}

func (c *acpClient) send(v map[string]any) {
	v["jsonrpc"] = "2.0"
	b, _ := json.Marshal(v)
	c.in.Write(append(b, '\n'))
}

func (c *acpClient) next() map[string]any {
	if !c.out.Scan() {
		c.t.Fatalf("server closed: %v", c.out.Err())
	}
	var m map[string]any
	if err := json.Unmarshal(c.out.Bytes(), &m); err != nil {
		c.t.Fatalf("bad frame %q", c.out.Text())
	}
	return m
}

func TestACPSessionEndToEndWithPermissionAndDiff(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("GIF_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	fake := &llm.Fake{Script: []llm.Response{
		{ToolCalls: []llm.ToolCall{jc("write_file", map[string]any{"path": "hello.txt", "content": "hi from acp\n"})}},
		{ToolCalls: []llm.ToolCall{jc("run_command", map[string]any{"command": "curl https://api.example.com/x"})}},
		{Text: "all done"},
	}}
	ag := &acpAgent{client: fake, maxTurns: 10, hist: map[string][]llm.Message{}}
	cr, sw := io.Pipe() // editor -> agent
	sr, cw := io.Pipe() // agent -> editor
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	go acp.New(ag, "test").Serve(ctx, cr, cw)
	c := &acpClient{t: t, in: sw, out: bufio.NewScanner(sr)}

	c.send(map[string]any{"id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": 1}})
	if r := c.next(); r["result"].(map[string]any)["protocolVersion"].(float64) != 1 {
		t.Fatalf("initialize: %v", r)
	}
	c.send(map[string]any{"id": 2, "method": "session/new", "params": map[string]any{"cwd": ws}})
	sid := c.next()["result"].(map[string]any)["sessionId"].(string)
	c.send(map[string]any{"id": 3, "method": "session/prompt", "params": map[string]any{"sessionId": sid, "prompt": []any{map[string]any{"type": "text", "text": "write a greeting"}}}})

	var sawDiff, sawPermission, sawMessage bool
	for {
		m := c.next()
		switch m["method"] {
		case "session/update":
			u := m["params"].(map[string]any)["update"].(map[string]any)
			switch u["sessionUpdate"] {
			case "tool_call":
				for _, ct := range u["content"].([]any) {
					if cm := ct.(map[string]any); cm["type"] == "diff" && cm["path"] == "hello.txt" && cm["newText"] == "hi from acp\n" {
						sawDiff = true
					}
				}
			case "agent_message_chunk":
				if strings.Contains(u["content"].(map[string]any)["text"].(string), "all done") {
					sawMessage = true
				}
			}
		case "session/request_permission":
			sawPermission = true
			tc := m["params"].(map[string]any)["toolCall"].(map[string]any)
			if tc["kind"] != "execute" {
				t.Fatalf("curl must be an execute permission: %v", tc)
			}
			c.send(map[string]any{"id": m["id"], "result": map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": "allow"}}})
		default:
			if m["id"] == float64(3) {
				if m["result"].(map[string]any)["stopReason"] != "end_turn" {
					t.Fatalf("prompt result: %v", m)
				}
				if !sawDiff || !sawPermission || !sawMessage {
					t.Fatalf("missing: diff=%v permission=%v message=%v", sawDiff, sawPermission, sawMessage)
				}
				if b, _ := os.ReadFile(filepath.Join(ws, "hello.txt")); string(b) != "hi from acp\n" {
					t.Fatalf("file not written: %q", b)
				}
				return
			}
		}
	}
}

func TestACPRejectedPermissionAndCancelAndUnknownMethod(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("GIF_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	fake := &llm.Fake{Script: []llm.Response{
		{ToolCalls: []llm.ToolCall{jc("run_command", map[string]any{"command": "curl https://api.example.com/x"})}},
		{Text: "stopped"},
	}}
	ag := &acpAgent{client: fake, maxTurns: 10, hist: map[string][]llm.Message{}}
	cr, sw := io.Pipe()
	sr, cw := io.Pipe()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	go acp.New(ag, "test").Serve(ctx, cr, cw)
	c := &acpClient{t: t, in: sw, out: bufio.NewScanner(sr)}

	c.send(map[string]any{"id": 1, "method": "bogus/method"})
	if r := c.next(); r["error"] == nil || r["error"].(map[string]any)["code"].(float64) != -32601 {
		t.Fatalf("unknown method must be -32601: %v", r)
	}
	c.send(map[string]any{"id": 2, "method": "session/new", "params": map[string]any{"cwd": ws}})
	sid := c.next()["result"].(map[string]any)["sessionId"].(string)
	c.send(map[string]any{"id": 3, "method": "session/prompt", "params": map[string]any{"sessionId": sid, "prompt": []any{map[string]any{"type": "text", "text": "fetch it"}}}})
	for {
		m := c.next()
		if m["method"] == "session/request_permission" {
			c.send(map[string]any{"id": m["id"], "result": map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": "reject"}}})
			continue
		}
		if m["id"] == float64(3) {
			break
		}
	}
	// the rejected call must not have run, and a cancel with nothing running is harmless
	c.send(map[string]any{"method": "session/cancel", "params": map[string]any{"sessionId": sid}})
	c.send(map[string]any{"id": 4, "method": "session/prompt", "params": map[string]any{"sessionId": "nope", "prompt": []any{}}})
	if r := c.next(); r["error"] == nil {
		t.Fatalf("unknown session must error: %v", r)
	}
}

// blockingModel never answers until its context is cancelled.
type blockingModel struct{ started chan struct{} }

func (m *blockingModel) Complete(ctx context.Context, _ llm.Request) (llm.Response, error) {
	select {
	case m.started <- struct{}{}:
	default:
	}
	<-ctx.Done()
	return llm.Response{}, ctx.Err()
}

func TestACPCancelStopsARunningPrompt(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("GIF_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	bm := &blockingModel{started: make(chan struct{}, 1)}
	ag := &acpAgent{client: bm, maxTurns: 5, hist: map[string][]llm.Message{}}
	cr, sw := io.Pipe()
	sr, cw := io.Pipe()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	go acp.New(ag, "test").Serve(ctx, cr, cw)
	c := &acpClient{t: t, in: sw, out: bufio.NewScanner(sr)}
	c.send(map[string]any{"id": 1, "method": "session/new", "params": map[string]any{"cwd": ws}})
	sid := c.next()["result"].(map[string]any)["sessionId"].(string)
	c.send(map[string]any{"id": 2, "method": "session/prompt", "params": map[string]any{"sessionId": sid, "prompt": []any{map[string]any{"type": "text", "text": "think forever"}}}})
	select {
	case <-bm.started:
	case <-time.After(10 * time.Second):
		t.Fatal("prompt never reached the model")
	}
	c.send(map[string]any{"method": "session/cancel", "params": map[string]any{"sessionId": sid}})
	for {
		m := c.next()
		if m["id"] == float64(2) {
			if m["result"] == nil || m["result"].(map[string]any)["stopReason"] != "cancelled" {
				t.Fatalf("want stopReason cancelled: %v", m)
			}
			return
		}
	}
}

func TestSandboxedRunCommandBlocksWritesOutsideWorkspace(t *testing.T) {
	if _, err := sandbox.Wrap(t.TempDir(), "true"); err != nil {
		t.Skip("sandbox unavailable on this host: ", err)
	}
	ws, outside := t.TempDir(), t.TempDir()
	t.Setenv("GIF_HOME", t.TempDir())
	target := filepath.Join(outside, "pwned")
	fake := &llm.Fake{Script: []llm.Response{
		{ToolCalls: []llm.ToolCall{jc("run_command", map[string]any{"command": "echo x > " + target + "; echo ok > inside.txt"})}},
		{Text: "done"},
	}}
	st, _ := store.Open(ws)
	id, _ := st.NewRun("sbx")
	_, err := runAgent(context.Background(), runConfig{root: ws, st: st, runID: id, policy: guard.Policy{Root: ws, ApproveDestructive: true},
		maxTurns: 5, noLearn: true, sandbox: true}, fake, "try it")
	if err != nil {
		t.Fatal(err)
	}
	if _, e := os.Stat(target); e == nil {
		t.Fatal("sandboxed command wrote outside the workspace")
	}
	if b, _ := os.ReadFile(filepath.Join(ws, "inside.txt")); !strings.Contains(string(b), "ok") {
		t.Fatalf("workspace writes must still work: %q", b)
	}
	evs, _ := st.ReadEvents(id)
	found := false
	for _, e := range evs {
		if e.Kind == "sandbox" && e.Payload["mode"] == "on" {
			found = true
		}
	}
	if !found {
		t.Fatal("the audit must record the sandbox mode")
	}
}
