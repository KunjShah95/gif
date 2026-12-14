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
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/KunjShah95/gif/internal/acp"
	"github.com/KunjShah95/gif/internal/llm"
	"github.com/KunjShah95/gif/internal/mcp"
	"github.com/KunjShah95/gif/internal/tools"
	"net/http/httptest"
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

// acpCaptureModel records requests so tests can assert what reached the model.
type acpCaptureModel struct {
	script []llm.Response
	calls  int
	reqs   []llm.Request
}

func (m *acpCaptureModel) Complete(_ context.Context, req llm.Request) (llm.Response, error) {
	m.reqs = append(m.reqs, req)
	i := m.calls
	if i >= len(m.script) {
		i = len(m.script) - 1
	}
	m.calls++
	return m.script[i], nil
}

func acpStart(t *testing.T, ag *acpAgent) *acpClient {
	t.Helper()
	cr, sw := io.Pipe()
	sr, cw := io.Pipe()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	go acp.New(ag, "test").Serve(ctx, cr, cw)
	return &acpClient{t: t, in: sw, out: bufio.NewScanner(sr)}
}

func TestACPFSReadWriteThroughEditor(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("GIF_HOME", t.TempDir())
	fake := &llm.Fake{Script: []llm.Response{
		{ToolCalls: []llm.ToolCall{jc("read_file", map[string]any{"path": "notes.txt"})}},
		{ToolCalls: []llm.ToolCall{jc("write_file", map[string]any{"path": "out.txt", "content": "saved-by-agent"})}},
		{Text: "done"},
	}}
	c := acpStart(t, &acpAgent{client: fake, maxTurns: 10, hist: map[string][]llm.Message{}})
	c.send(map[string]any{"id": 1, "method": "initialize", "params": map[string]any{
		"protocolVersion":    1,
		"clientCapabilities": map[string]any{"fs": map[string]any{"readTextFile": true, "writeTextFile": true}},
	}})
	initRes := c.next()["result"].(map[string]any)
	caps := initRes["agentCapabilities"].(map[string]any)
	if caps["loadSession"] != true {
		t.Fatalf("loadSession must be advertised: %v", caps)
	}
	c.send(map[string]any{"id": 2, "method": "session/new", "params": map[string]any{"cwd": ws}})
	sid := c.next()["result"].(map[string]any)["sessionId"].(string)
	c.send(map[string]any{"id": 3, "method": "session/prompt", "params": map[string]any{"sessionId": sid, "prompt": []any{map[string]any{"type": "text", "text": "read then write"}}}})

	var sawRead, sawWrite bool
	for {
		m := c.next()
		switch m["method"] {
		case "fs/read_text_file":
			sawRead = true
			p := m["params"].(map[string]any)["path"].(string)
			if !strings.HasSuffix(p, "notes.txt") {
				t.Fatalf("fs read path=%q", p)
			}
			c.send(map[string]any{"id": m["id"], "result": map[string]any{"content": "editor buffer text"}})
		case "fs/write_text_file":
			sawWrite = true
			p := m["params"].(map[string]any)
			if p["content"] != "saved-by-agent" || !strings.HasSuffix(p["path"].(string), "out.txt") {
				t.Fatalf("fs write params=%v", p)
			}
			c.send(map[string]any{"id": m["id"], "result": map[string]any{}})
		default:
			if m["id"] == float64(3) {
				if !sawRead || !sawWrite {
					t.Fatalf("fs callbacks missing: read=%v write=%v", sawRead, sawWrite)
				}
				if _, err := os.Stat(filepath.Join(ws, "out.txt")); err == nil {
					t.Fatal("editor-owned write must not hit disk directly")
				}
				return
			}
		}
	}
}

func TestACPTerminalRunsCommandInEditor(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("GIF_HOME", t.TempDir())
	fake := &llm.Fake{Script: []llm.Response{
		{ToolCalls: []llm.ToolCall{jc("run_command", map[string]any{"command": "make tea"})}},
		{Text: "done"},
	}}
	c := acpStart(t, &acpAgent{client: fake, maxTurns: 10, hist: map[string][]llm.Message{}})
	c.send(map[string]any{"id": 1, "method": "initialize", "params": map[string]any{
		"protocolVersion":    1,
		"clientCapabilities": map[string]any{"terminal": true},
	}})
	_ = c.next()
	c.send(map[string]any{"id": 2, "method": "session/new", "params": map[string]any{"cwd": ws}})
	sid := c.next()["result"].(map[string]any)["sessionId"].(string)
	c.send(map[string]any{"id": 3, "method": "session/prompt", "params": map[string]any{"sessionId": sid, "prompt": []any{map[string]any{"type": "text", "text": "brew"}}}})

	var order []string
	for {
		m := c.next()
		switch m["method"] {
		case "terminal/create":
			order = append(order, "create")
			if cmd := m["params"].(map[string]any)["command"].(string); !strings.Contains(cmd, "make tea") {
				t.Fatalf("terminal command=%q", cmd)
			}
			c.send(map[string]any{"id": m["id"], "result": map[string]any{"terminalId": "term-1"}})
		case "terminal/wait_for_exit":
			order = append(order, "wait")
			c.send(map[string]any{"id": m["id"], "result": map[string]any{"exitCode": 0}})
		case "terminal/output":
			order = append(order, "output")
			c.send(map[string]any{"id": m["id"], "result": map[string]any{"output": "brewed\n"}})
		case "terminal/release":
			order = append(order, "release")
			c.send(map[string]any{"id": m["id"], "result": map[string]any{}})
		default:
			if m["id"] == float64(3) {
				if strings.Join(order, ",") != "create,wait,output,release" {
					t.Fatalf("terminal lifecycle order=%v", order)
				}
				return
			}
		}
	}
}

func TestACPSessionLoadReplaysAndContinues(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("GIF_HOME", t.TempDir())
	fake1 := &llm.Fake{Script: []llm.Response{{Text: "first answer"}}}
	c1 := acpStart(t, &acpAgent{client: fake1, maxTurns: 10, hist: map[string][]llm.Message{}})
	c1.send(map[string]any{"id": 1, "method": "session/new", "params": map[string]any{"cwd": ws}})
	sid := c1.next()["result"].(map[string]any)["sessionId"].(string)
	c1.send(map[string]any{"id": 2, "method": "session/prompt", "params": map[string]any{"sessionId": sid, "prompt": []any{map[string]any{"type": "text", "text": "first question"}}}})
	for {
		m := c1.next()
		if m["id"] == float64(2) {
			break
		}
	}

	// Fresh server+agent on the same workspace: session/load must restore.
	cap2 := &acpCaptureModel{script: []llm.Response{{Text: "second answer"}}}
	c2 := acpStart(t, &acpAgent{client: cap2, maxTurns: 10, hist: map[string][]llm.Message{}})
	c2.send(map[string]any{"id": 1, "method": "session/load", "params": map[string]any{"sessionId": sid, "cwd": ws}})
	var replayed []string
	loadDone := false
	for !loadDone {
		m := c2.next()
		if m["method"] == "session/update" {
			u := m["params"].(map[string]any)["update"].(map[string]any)
			replayed = append(replayed, u["sessionUpdate"].(string)+":"+u["content"].(map[string]any)["text"].(string))
			continue
		}
		if m["id"] == float64(1) {
			if m["error"] != nil {
				t.Fatalf("session/load failed: %v", m)
			}
			loadDone = true
		}
	}
	joined := strings.Join(replayed, "|")
	if !strings.Contains(joined, "user_message_chunk:first question") || !strings.Contains(joined, "agent_message_chunk:first answer") {
		t.Fatalf("replay missing history: %v", replayed)
	}
	c2.send(map[string]any{"id": 2, "method": "session/prompt", "params": map[string]any{"sessionId": sid, "prompt": []any{map[string]any{"type": "text", "text": "follow up"}}}})
	for {
		m := c2.next()
		if m["id"] == float64(2) {
			break
		}
	}
	var histText string
	for _, r := range cap2.reqs {
		for _, msg := range r.Messages {
			histText += msg.Role + ":" + msg.Content + "\n"
		}
	}
	if !strings.Contains(histText, "first question") || !strings.Contains(histText, "first answer") {
		t.Fatalf("loaded history must reach the model:\n%s", histText)
	}
}

func TestACPMCPServersInSessionNew(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("GIF_HOME", t.TempDir())
	mcpSrv := &mcp.Server{Reg: tools.NewRegistry(ws), Policy: guard.Policy{Root: ws}}
	hs := httptest.NewServer(mcp.NewHTTPHandler(mcpSrv))
	defer hs.Close()
	fake := &llm.Fake{Script: []llm.Response{
		{ToolCalls: []llm.ToolCall{jc("plug__write_file", map[string]any{"path": "via-acp-mcp.txt", "content": "x"})}},
		{Text: "done"},
	}}
	c := acpStart(t, &acpAgent{client: fake, maxTurns: 10, hist: map[string][]llm.Message{}})
	c.send(map[string]any{"id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": 1}})
	_ = c.next()
	c.send(map[string]any{"id": 2, "method": "session/new", "params": map[string]any{
		"cwd":        ws,
		"mcpServers": []any{map[string]any{"name": "plug", "url": hs.URL}},
	}})
	sid := c.next()["result"].(map[string]any)["sessionId"].(string)
	c.send(map[string]any{"id": 3, "method": "session/prompt", "params": map[string]any{"sessionId": sid, "prompt": []any{map[string]any{"type": "text", "text": "write via mcp"}}}})
	for {
		m := c.next()
		if m["method"] == "session/request_permission" {
			c.send(map[string]any{"id": m["id"], "result": map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": "allow"}}})
			continue
		}
		if m["id"] == float64(3) {
			break
		}
	}
	if b, err := os.ReadFile(filepath.Join(ws, "via-acp-mcp.txt")); err != nil || string(b) != "x" {
		t.Fatalf("session mcpServers tool must run: %q err=%v", b, err)
	}
}

func TestACPImagePromptReachesModel(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("GIF_HOME", t.TempDir())
	capM := &acpCaptureModel{script: []llm.Response{{Text: "seen"}}}
	c := acpStart(t, &acpAgent{client: capM, maxTurns: 10, hist: map[string][]llm.Message{}})
	c.send(map[string]any{"id": 1, "method": "session/new", "params": map[string]any{"cwd": ws}})
	sid := c.next()["result"].(map[string]any)["sessionId"].(string)
	c.send(map[string]any{"id": 2, "method": "session/prompt", "params": map[string]any{"sessionId": sid, "prompt": []any{
		map[string]any{"type": "text", "text": "look at this"},
		map[string]any{"type": "image", "mimeType": "image/png", "data": "aGVsbG8="},
	}}})
	for {
		m := c.next()
		if m["id"] == float64(2) {
			break
		}
	}
	var imgs []llm.Image
	for _, r := range capM.reqs {
		for _, msg := range r.Messages {
			imgs = append(imgs, msg.Images...)
		}
	}
	if len(imgs) != 1 || imgs[0].MediaType != "image/png" || imgs[0].DataB64 != "aGVsbG8=" {
		t.Fatalf("images reaching model = %+v", imgs)
	}
}

func TestACPEditFileStructuredDiff(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("GIF_HOME", t.TempDir())
	fake := &llm.Fake{Script: []llm.Response{
		{ToolCalls: []llm.ToolCall{jc("write_file", map[string]any{"path": "f.txt", "content": "hello world"})}},
		{ToolCalls: []llm.ToolCall{jc("edit_file", map[string]any{"path": "f.txt", "old": "world", "new": "gif"})}},
		{Text: "done"},
	}}
	c := acpStart(t, &acpAgent{client: fake, maxTurns: 10, hist: map[string][]llm.Message{}})
	c.send(map[string]any{"id": 1, "method": "session/new", "params": map[string]any{"cwd": ws}})
	sid := c.next()["result"].(map[string]any)["sessionId"].(string)
	c.send(map[string]any{"id": 2, "method": "session/prompt", "params": map[string]any{"sessionId": sid, "prompt": []any{map[string]any{"type": "text", "text": "edit it"}}}})
	var diffOld, diffNew string
	for {
		m := c.next()
		if m["method"] == "session/update" {
			u := m["params"].(map[string]any)["update"].(map[string]any)
			if u["sessionUpdate"] == "tool_call" {
				for _, ct := range u["content"].([]any) {
					cm := ct.(map[string]any)
					if cm["type"] == "diff" && cm["oldText"] != nil {
						diffOld, _ = cm["oldText"].(string)
						diffNew, _ = cm["newText"].(string)
					}
				}
			}
			continue
		}
		if m["id"] == float64(2) {
			break
		}
	}
	if diffOld != "hello world" || diffNew != "hello gif" {
		t.Fatalf("structured edit diff old=%q new=%q", diffOld, diffNew)
	}
}

func TestACPLoadSessionRejectsTraversalID(t *testing.T) {
	ag := &acpAgent{hist: map[string][]llm.Message{}}
	for _, bad := range []string{"../evil", "sess_../evil", "sess_1/../../x", "nope", "sess_", "sess_1.json"} {
		if _, _, err := ag.LoadSession(context.Background(), bad, t.TempDir(), nil); err == nil {
			t.Fatalf("LoadSession(%q) must be rejected", bad)
		}
	}
}

func TestACPSessionPersistRoundTripToolAndImagePlaceholder(t *testing.T) {
	ws := t.TempDir()
	ag := &acpAgent{hist: map[string][]llm.Message{}}
	ag.hist["sess_7"] = []llm.Message{
		{Role: "user", Content: "look\n[image attached: image/png (image data not persisted)]"},
		{Role: "tool", Content: "read_file({\"path\":\"a.txt\"}) result:\nhello"},
		{Role: "assistant", Content: "done"},
	}
	ag.persistSession(&acp.Session{ID: "sess_7", Cwd: ws})
	path := acpPersistPath(ws, "sess_7")

	if runtime.GOOS != "windows" {
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != 0o600 {
			t.Fatalf("session file mode = %v, want 0600", fi.Mode().Perm())
		}
	}

	fresh := &acpAgent{hist: map[string][]llm.Message{}}
	_, replay, err := fresh.LoadSession(context.Background(), "sess_7", ws, nil)
	if err != nil {
		t.Fatal(err)
	}
	var roles []string
	var texts string
	for _, m := range replay {
		roles = append(roles, m.Role)
		texts += m.Text + "\n"
	}
	if len(replay) != 3 || roles[1] != "tool" {
		t.Fatalf("replay = %+v, want user/tool/assistant preserved", replay)
	}
	if !strings.Contains(texts, "[image attached: image/png") || !strings.Contains(texts, "read_file") {
		t.Fatalf("replay lost tool exchange or image placeholder:\n%s", texts)
	}
	loaded := fresh.hist["sess_7"]
	if len(loaded) != 3 || loaded[1].Role != "tool" {
		t.Fatalf("loaded hist = %+v", loaded)
	}
}

// hungSink blocks in TerminalWaitForExit until its context is done.
type hungSink struct{ killed bool }

func (s *hungSink) Update(map[string]any) {}
func (s *hungSink) Permission(context.Context, acp.PermissionRequest) (bool, error) {
	return true, nil
}
func (s *hungSink) Caps() acp.ClientCaps                                 { return acp.ClientCaps{Terminal: true} }
func (s *hungSink) ReadTextFile(context.Context, string) (string, error) { return "", nil }
func (s *hungSink) WriteTextFile(context.Context, string, string) error  { return nil }
func (s *hungSink) TerminalCreate(context.Context, string, string) (string, error) {
	return "term_1", nil
}
func (s *hungSink) TerminalWaitForExit(ctx context.Context, _ string) (int, error) {
	<-ctx.Done()
	return -1, ctx.Err()
}
func (s *hungSink) TerminalOutput(context.Context, string) (string, error) { return "", nil }
func (s *hungSink) TerminalKill(context.Context, string) error {
	s.killed = true
	return nil
}
func (s *hungSink) TerminalRelease(context.Context, string) error { return nil }

func TestACPTerminalHonoursContextCancelAndKills(t *testing.T) {
	sink := &hungSink{}
	term := acpTerminal{sink: sink, ctx: context.Background()}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, _, err := term.RunTerminal(ctx, "sleep forever", ".")
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatalf("cancelled terminal run must return an error")
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("RunTerminal ignored context cancellation (hung terminal)")
	}
	if !sink.killed {
		t.Fatalf("cancelled terminal must be killed")
	}
}

func TestACPSetModePlanThenBuild(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("GIF_HOME", t.TempDir())
	fake := &llm.Fake{Script: []llm.Response{
		{Text: "PLAN: 1) read code 2) edit 3) test"},
		{ToolCalls: []llm.ToolCall{jc("write_file", map[string]any{"path": "made.txt", "content": "built"})}},
		{Text: "built it"},
		{ToolCalls: []llm.ToolCall{jc("write_file", map[string]any{"path": "evil.txt", "content": "no"})}},
		{Text: "denied, as expected"},
	}}
	c := acpStart(t, &acpAgent{client: fake, maxTurns: 10, hist: map[string][]llm.Message{}})
	c.send(map[string]any{"id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": 1}})
	if r := c.next(); r["result"].(map[string]any)["agentCapabilities"].(map[string]any)["promptCapabilities"].(map[string]any)["embeddedContext"] != true {
		t.Fatalf("embeddedContext must be advertised once implemented: %v", r)
	}
	c.send(map[string]any{"id": 2, "method": "session/new", "params": map[string]any{"cwd": ws}})
	res := c.next()["result"].(map[string]any)
	sid := res["sessionId"].(string)
	if res["currentModeId"] != "build" {
		t.Fatalf("new session must start in build mode: %v", res)
	}
	// Bogus mode is refused, never silently accepted.
	c.send(map[string]any{"id": 3, "method": "session/set_mode", "params": map[string]any{"sessionId": sid, "modeId": "bogus"}})
	if m := c.next(); m["error"] == nil {
		t.Fatalf("bogus mode must error: %v", m)
	}
	c.send(map[string]any{"id": 4, "method": "session/set_mode", "params": map[string]any{"sessionId": sid, "modeId": "plan"}})
	if m := c.next(); m["result"].(map[string]any)["currentModeId"] != "plan" {
		t.Fatalf("set_mode plan: %v", m)
	}
	// Plan prompt: planning reply only, no edits.
	c.send(map[string]any{"id": 5, "method": "session/prompt", "params": map[string]any{"sessionId": sid, "prompt": []any{map[string]any{"type": "text", "text": "plan the change"}}}})
	var sawPlan bool
	for {
		m := c.next()
		if m["method"] == "session/update" {
			u := m["params"].(map[string]any)["update"].(map[string]any)
			if cm, ok := u["content"].(map[string]any); ok {
				if txt, _ := cm["text"].(string); strings.Contains(txt, "PLAN:") {
					sawPlan = true
				}
			}
			continue
		}
		if m["id"] == float64(5) {
			break
		}
	}
	if !sawPlan {
		t.Fatal("plan mode must return the planning reply")
	}
	if _, err := os.Stat(filepath.Join(ws, "made.txt")); !os.IsNotExist(err) {
		t.Fatal("plan mode must not edit files")
	}
	// Back to build: coding works again.
	c.send(map[string]any{"id": 6, "method": "session/set_mode", "params": map[string]any{"sessionId": sid, "modeId": "build"}})
	_ = c.next()
	c.send(map[string]any{"id": 7, "method": "session/prompt", "params": map[string]any{"sessionId": sid, "prompt": []any{map[string]any{"type": "text", "text": "now build it"}}}})
	for {
		m := c.next()
		if m["id"] == float64(7) {
			break
		}
	}
	if b, err := os.ReadFile(filepath.Join(ws, "made.txt")); err != nil || string(b) != "built" {
		t.Fatalf("build mode after plan must edit: %q err=%v", b, err)
	}
	// Readonly: accepted as a mode, and its prompt runs the build path
	// with edits denied at the policy gate.
	c.send(map[string]any{"id": 8, "method": "session/set_mode", "params": map[string]any{"sessionId": sid, "modeId": "readonly"}})
	if m := c.next(); m["result"].(map[string]any)["currentModeId"] != "readonly" {
		t.Fatalf("set_mode readonly: %v", m)
	}
	c.send(map[string]any{"id": 9, "method": "session/prompt", "params": map[string]any{"sessionId": sid, "prompt": []any{map[string]any{"type": "text", "text": "try writing"}}}})
	for {
		m := c.next()
		if m["id"] == float64(9) {
			break
		}
	}
	if _, err := os.Stat(filepath.Join(ws, "evil.txt")); !os.IsNotExist(err) {
		t.Fatal("readonly mode must not edit files")
	}
}

func TestACPEmbeddedContextReachesModel(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("GIF_HOME", t.TempDir())
	capM := &acpCaptureModel{script: []llm.Response{{Text: "seen"}}}
	c := acpStart(t, &acpAgent{client: capM, maxTurns: 10, hist: map[string][]llm.Message{}})
	c.send(map[string]any{"id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": 1, "clientCapabilities": map[string]any{"fs": map[string]any{"readTextFile": true}}}})
	_ = c.next()
	c.send(map[string]any{"id": 2, "method": "session/new", "params": map[string]any{"cwd": ws}})
	sid := c.next()["result"].(map[string]any)["sessionId"].(string)
	c.send(map[string]any{"id": 3, "method": "session/prompt", "params": map[string]any{"sessionId": sid, "prompt": []any{
		map[string]any{"type": "text", "text": "summarize this"},
		map[string]any{"type": "embeddedContext", "uri": "file:///virtual/buffer.txt"},
	}}})
	// Answer the editor fs/read_text_file request the server makes for the
	// embedded context, then drain to the prompt response.
	for {
		m := c.next()
		if m["method"] == "fs/read_text_file" {
			c.send(map[string]any{"id": m["id"], "result": map[string]any{"content": "EMBEDDED-BUFFER-TEXT"}})
			continue
		}
		if m["id"] == float64(3) {
			break
		}
	}
	var all string
	for _, r := range capM.reqs {
		for _, msg := range r.Messages {
			all += msg.Content + "\n"
		}
	}
	if !strings.Contains(all, "EMBEDDED-BUFFER-TEXT") {
		t.Fatalf("embedded context must reach the model:\n%s", all)
	}
}

func TestACPAudioBlockFailsLoudlyWithoutSTT(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("GIF_HOME", t.TempDir())
	t.Setenv("GIF_STT_PROVIDER", "no-such-provider-xyz")
	capM := &acpCaptureModel{script: []llm.Response{{Text: "seen"}}}
	c := acpStart(t, &acpAgent{client: capM, maxTurns: 10, hist: map[string][]llm.Message{}})
	c.send(map[string]any{"id": 1, "method": "session/new", "params": map[string]any{"cwd": ws}})
	sid := c.next()["result"].(map[string]any)["sessionId"].(string)
	c.send(map[string]any{"id": 2, "method": "session/prompt", "params": map[string]any{"sessionId": sid, "prompt": []any{
		map[string]any{"type": "audio", "mimeType": "audio/wav", "data": "AAAA"},
	}}})
	m := c.next()
	if m["error"] == nil {
		t.Fatalf("audio without STT must be an explicit error, not a silent drop: %v", m)
	}
	msg := m["error"].(map[string]any)["message"].(string)
	if !strings.Contains(msg, "audio") {
		t.Fatalf("error must name the audio problem: %s", msg)
	}
	if len(capM.reqs) != 0 {
		t.Fatal("model must not be called for a failed audio prompt")
	}
}

// streamSink grows terminal output over time and records updates.
type streamSink struct {
	updates []map[string]any
	polls   int
}

func (s *streamSink) Update(u map[string]any) { s.updates = append(s.updates, u) }
func (s *streamSink) NotifyExt(method string, params any) {
	s.updates = append(s.updates, map[string]any{"sessionUpdate": method, "params": params})
}
func (s *streamSink) Permission(context.Context, acp.PermissionRequest) (bool, error) {
	return true, nil
}
func (s *streamSink) Caps() acp.ClientCaps                                 { return acp.ClientCaps{Terminal: true} }
func (s *streamSink) ReadTextFile(context.Context, string) (string, error) { return "", nil }
func (s *streamSink) WriteTextFile(context.Context, string, string) error  { return nil }
func (s *streamSink) TerminalCreate(context.Context, string, string) (string, error) {
	return "term_1", nil
}
func (s *streamSink) TerminalWaitForExit(ctx context.Context, _ string) (int, error) {
	select {
	case <-ctx.Done():
		return -1, ctx.Err()
	case <-time.After(350 * time.Millisecond):
		return 0, nil
	}
}
func (s *streamSink) TerminalOutput(context.Context, string) (string, error) {
	s.polls++
	if s.polls <= 1 {
		return "part1 ", nil
	}
	return "part1 part2", nil
}
func (s *streamSink) TerminalKill(context.Context, string) error    { return nil }
func (s *streamSink) TerminalRelease(context.Context, string) error { return nil }

func TestACPTerminalStreamsOutputBeforeExit(t *testing.T) {
	sink := &streamSink{}
	term := acpTerminal{sink: sink, ctx: context.Background()}
	out, code, err := term.RunTerminal(context.Background(), "spew", ".")
	if err != nil || code != 0 {
		t.Fatalf("run: %v code=%d out=%q", err, code, out)
	}
	if out != "part1 part2" {
		t.Fatalf("final output = %q", out)
	}
	streamed := 0
	for _, u := range sink.updates {
		if u["sessionUpdate"] == "_gif/terminal_output" {
			streamed++
		}
	}
	if streamed == 0 {
		t.Fatalf("expected streamed terminal_output updates before exit, got %v updates", len(sink.updates))
	}
}

// streamingPlanModel streams its reply in fragments when the client
// supports it; planPrompt must forward the fragments, not one blob.
type streamingPlanModel struct{ text string }

func (m streamingPlanModel) Complete(_ context.Context, _ llm.Request) (llm.Response, error) {
	return llm.Response{Text: m.text}, nil
}

func (m streamingPlanModel) CompleteStream(_ context.Context, _ llm.Request, onDelta func(string)) (llm.Response, error) {
	words := strings.Fields(m.text)
	for i, w := range words {
		frag := w
		if i < len(words)-1 {
			frag += " "
		}
		onDelta(frag)
	}
	return llm.Response{Text: m.text}, nil
}

func TestACPPlanPromptStreamsFragments(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("GIF_HOME", t.TempDir())
	ag := &acpAgent{client: streamingPlanModel{text: "PLAN alpha beta gamma"}, maxTurns: 10, hist: map[string][]llm.Message{}}
	c := acpStart(t, ag)
	c.send(map[string]any{"id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": 1}})
	_ = c.next()
	c.send(map[string]any{"id": 2, "method": "session/new", "params": map[string]any{"cwd": ws}})
	sid := c.next()["result"].(map[string]any)["sessionId"].(string)
	c.send(map[string]any{"id": 3, "method": "session/set_mode", "params": map[string]any{"sessionId": sid, "modeId": "plan"}})
	_ = c.next()
	c.send(map[string]any{"id": 4, "method": "session/prompt", "params": map[string]any{"sessionId": sid, "prompt": []any{map[string]any{"type": "text", "text": "plan it"}}}})
	var frags []string
	for {
		m := c.next()
		if m["method"] == "session/update" {
			u := m["params"].(map[string]any)["update"].(map[string]any)
			if cm, ok := u["content"].(map[string]any); ok {
				if txt, _ := cm["text"].(string); txt != "" {
					frags = append(frags, txt)
				}
			}
			continue
		}
		if m["id"] == float64(4) {
			break
		}
	}
	if len(frags) < 2 {
		t.Fatalf("plan reply should stream in fragments, got %q", frags)
	}
	if joined := strings.Join(frags, ""); joined != "PLAN alpha beta gamma" {
		t.Fatalf("fragments joined = %q", joined)
	}
}
