package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KunjShah95/gif/internal/guard"
	"github.com/KunjShah95/gif/internal/tools"
)

func TestInitializeNegotiatesProtocolVersion(t *testing.T) {
	s := newTestServer(t)
	call := func(params string) string {
		res := s.handle(context.Background(), rpcReq{JSONRPC: "2.0", ID: json.RawMessage("1"), Method: "initialize", Params: json.RawMessage(params)})
		return string(res.Result)
	}
	if got := call(`{"protocolVersion":"2024-11-05"}`); !strings.Contains(got, `"protocolVersion":"2024-11-05"`) {
		t.Fatalf("supported requested version must be echoed: %s", got)
	}
	if got := call(`{"protocolVersion":"2999-01-01"}`); !strings.Contains(got, `"protocolVersion":"2025-03-26"`) {
		t.Fatalf("unknown version must fall back to latest supported: %s", got)
	}
	if got := call(`{}`); !strings.Contains(got, `"resources"`) || !strings.Contains(got, `"prompts"`) {
		t.Fatalf("capabilities must advertise tools+resources+prompts: %s", got)
	}
}

func resourceServer(t *testing.T) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	abs, _ := filepath.Abs(root)
	write := func(rel, body string) {
		p := filepath.Join(abs, rel)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("hello.txt", "hello resources\n")
	write("pkg/code.go", "package pkg\n\nfunc F() {}\n")
	write(".env", "SECRET=1\n")
	s := &Server{Reg: tools.Registry{Root: abs}, Policy: guard.Policy{Root: abs}}
	return s, abs
}

func TestResourcesListReadAndConfinement(t *testing.T) {
	s, root := resourceServer(t)
	list := s.handle(context.Background(), rpcReq{JSONRPC: "2.0", ID: json.RawMessage("1"), Method: "resources/list", Params: json.RawMessage(`{}`)})
	if list.Error != nil || !strings.Contains(string(list.Result), "hello.txt") || !strings.Contains(string(list.Result), "code.go") {
		t.Fatalf("resources/list = %s err=%v", list.Result, list.Error)
	}
	if strings.Contains(string(list.Result), ".env") {
		t.Fatalf("secret files must not be listed: %s", list.Result)
	}
	read := func(uri string) rpcResp {
		params, _ := json.Marshal(map[string]any{"uri": uri})
		return s.handle(context.Background(), rpcReq{JSONRPC: "2.0", ID: json.RawMessage("2"), Method: "resources/read", Params: params})
	}
	out := read(resourceURI(filepath.Join(root, "hello.txt")))
	if out.Error != nil || !strings.Contains(string(out.Result), "hello resources") {
		t.Fatalf("read hello.txt = %s err=%v", out.Result, out.Error)
	}
	out = read(filepath.Join(root, ".env"))
	if out.Error == nil {
		t.Fatalf("secret resource must be refused, got %s", out.Result)
	}
	outside := filepath.Join(filepath.Dir(root), "outside.txt")
	_ = os.WriteFile(outside, []byte("outside"), 0o644)
	out = read(resourceURI(outside))
	if out.Error == nil || !strings.Contains(out.Error.Message, "outside") {
		t.Fatalf("outside-workspace resource must be refused: %+v", out)
	}
	out = read("https://example.com/x.txt")
	if out.Error == nil {
		t.Fatalf("unsupported scheme must be refused: %s", out.Result)
	}
}

func TestResourcesAndPromptsOverHTTPClient(t *testing.T) {
	s, root := resourceServer(t)
	hs := httptest.NewServer(NewHTTPHandler(s))
	defer hs.Close()
	c, err := DialHTTP(context.Background(), hs.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	res, err := c.ListResources(context.Background())
	if err != nil || len(res) == 0 {
		t.Fatalf("ListResources over HTTP: %v %+v", err, res)
	}
	content, err := c.ReadResource(context.Background(), resourceURI(filepath.Join(root, "hello.txt")))
	if err != nil || !strings.Contains(content.Text, "hello resources") {
		t.Fatalf("ReadResource over HTTP: %v %+v", err, content)
	}
	if _, err := c.ReadResource(context.Background(), resourceURI(filepath.Join(root, ".env"))); err == nil {
		t.Fatal("secret resource read over HTTP must fail")
	}
	prompts, err := c.ListPrompts(context.Background())
	if err != nil || len(prompts) != 2 {
		t.Fatalf("ListPrompts: %v %+v", err, prompts)
	}
	got, err := c.GetPrompt(context.Background(), "explain-code", map[string]string{"path": "hello.txt"})
	if err != nil || len(got.Messages) != 1 || !strings.Contains(got.Messages[0].Content.Text, "hello.txt") {
		t.Fatalf("GetPrompt: %v %+v", err, got)
	}
	if _, err := c.GetPrompt(context.Background(), "nope", nil); err == nil {
		t.Fatal("unknown prompt must error")
	}
}

// TestStrictFakeServerProcess is the fake strict stdio server for
// TestStdioHandshakeWithStrictServer: it refuses tools/list and
// resources/list until notifications/initialized arrives, and demands a
// full initialize (protocolVersion + clientInfo). It runs only as a
// re-executed test binary (env-gated), never in the normal suite.
func TestStrictFakeServerProcess(t *testing.T) {
	if os.Getenv("GIF_MCP_FAKE_STRICT") != "1" {
		return
	}
	logPath := os.Getenv("GIF_MCP_FAKE_LOG")
	log := func(s string) {
		f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err == nil {
			fmt2 := s + "\n"
			_, _ = f.WriteString(fmt2)
			_ = f.Close()
		}
	}
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 1024*1024), 4*1024*1024)
	enc := json.NewEncoder(os.Stdout)
	initialized := false
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal([]byte(line), &req) != nil {
			continue
		}
		log(req.Method)
		reply := func(result string) {
			_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(req.ID), "result": json.RawMessage(result)})
		}
		switch req.Method {
		case "initialize":
			var p struct {
				ProtocolVersion string          `json:"protocolVersion"`
				ClientInfo      json.RawMessage `json:"clientInfo"`
				Capabilities    json.RawMessage `json:"capabilities"`
			}
			_ = json.Unmarshal(req.Params, &p)
			if p.ProtocolVersion == "" || len(p.ClientInfo) == 0 {
				log("BAD_INIT")
			}
			reply(`{"protocolVersion":"2024-11-05","capabilities":{},"serverInfo":{"name":"strict-fake","version":"1"}}`)
		case "notifications/initialized":
			initialized = true
		case "tools/list":
			if !initialized {
				_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(req.ID), "error": map[string]any{"code": -32603, "message": "not initialized"}})
			} else {
				reply(`{"tools":[]}`)
			}
		case "resources/list":
			if !initialized {
				_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(req.ID), "error": map[string]any{"code": -32603, "message": "not initialized"}})
			} else {
				reply(`{"resources":[{"uri":"gif://x.txt","name":"x.txt","mimeType":"text/plain"}]}`)
			}
		default:
			_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(req.ID), "error": map[string]any{"code": -32601, "message": "method not found"}})
		}
	}
	os.Exit(0)
}

func TestStdioHandshakeWithStrictServer(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "seq.log")
	t.Setenv("GIF_MCP_FAKE_STRICT", "1")
	t.Setenv("GIF_MCP_FAKE_LOG", logPath)
	c, err := Dial(context.Background(), os.Args[0], "-test.run=^TestStrictFakeServerProcess$")
	if err != nil {
		t.Fatalf("dial against strict server: %v", err)
	}
	defer c.Close()
	if c.ProtocolVersion() != "2024-11-05" {
		t.Fatalf("negotiated version = %q, want server's 2024-11-05", c.ProtocolVersion())
	}
	if _, err := c.ListTools(context.Background()); err != nil {
		t.Fatalf("tools/list after handshake: %v", err)
	}
	res, err := c.ListResources(context.Background())
	if err != nil || len(res) != 1 {
		t.Fatalf("resources/list after handshake: %v %+v", err, res)
	}
	_ = c.Close()
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	seq := strings.Join(strings.Fields(string(data)), ",")
	if strings.Contains(seq, "BAD_INIT") {
		t.Fatalf("initialize was not full (protocolVersion/clientInfo): %s", seq)
	}
	initAt := strings.Index(seq, "initialize")
	initdAt := strings.Index(seq, "notifications/initialized")
	listAt := strings.Index(seq, "tools/list")
	if !(initAt >= 0 && initdAt > initAt && listAt > initdAt) {
		t.Fatalf("handshake sequence wrong: %s", seq)
	}
}
