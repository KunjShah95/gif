package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KunjShah95/gif/internal/guard"
	"github.com/KunjShah95/gif/internal/llm"
	"github.com/KunjShah95/gif/internal/tools"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	root := t.TempDir()
	abs, _ := filepath.Abs(root)
	return &Server{Reg: tools.Registry{Root: abs}, Policy: guard.Policy{Root: abs}}
}

func TestServerPingAndUnknownMethod(t *testing.T) {
	s := newTestServer(t)
	ping := s.handle(context.Background(), rpcReq{JSONRPC: "2.0", ID: json.RawMessage("1"), Method: "ping"})
	if string(ping.Result) != "{}" || ping.Error != nil {
		t.Fatalf("ping = %+v", ping)
	}
	bad := s.handle(context.Background(), rpcReq{JSONRPC: "2.0", ID: json.RawMessage("2"), Method: "nope"})
	if bad.Error == nil || bad.Error.Code != -32601 {
		t.Fatalf("unknown method = %+v", bad)
	}
}

func TestServerBadToolParams(t *testing.T) {
	s := newTestServer(t)
	res := s.handle(context.Background(), rpcReq{JSONRPC: "2.0", ID: json.RawMessage("1"), Method: "tools/call", Params: json.RawMessage(`"not-an-object"`)})
	if res.Error == nil || res.Error.Code != -32602 {
		t.Fatalf("bad params = %+v", res)
	}
}

func TestServeLoop(t *testing.T) {
	s := newTestServer(t)
	in := strings.NewReader(
		`{"jsonrpc":"2.0","id":1,"method":"initialize"}` + "\n" +
			"\n" + // blank lines are ignored
			`{"jsonrpc":"2.0","id":2,"method":"ping"}` + "\n" +
			`not json` + "\n",
	)
	var out bytes.Buffer
	if err := s.Serve(context.Background(), in, &out); err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(&out)
	var methods []string
	for sc.Scan() {
		var r rpcResp
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatalf("bad response line %q: %v", sc.Text(), err)
		}
		methods = append(methods, string(r.ID))
	}
	if len(methods) != 2 || methods[0] != "1" || methods[1] != "2" {
		t.Fatalf("responses = %v", methods)
	}
}

func TestHTTPTransportRoundtrip(t *testing.T) {
	srv := newTestServer(t)
	hs := httptest.NewServer(NewHTTPHandler(srv))
	defer hs.Close()

	c, err := DialHTTP(context.Background(), hs.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	listed, err := c.ListTools(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) == 0 {
		t.Fatal("no tools listed over HTTP")
	}
	exec := c.ToolFunc()
	out, err := exec(context.Background(), llm.ToolCall{Name: "write_file", Args: json.RawMessage(`{"path":"h.txt","content":"over http"}`)})
	if err != nil || !strings.Contains(out, "wrote h.txt") {
		t.Fatalf("write over HTTP: out=%q err=%v", out, err)
	}
	// Policy is enforced inside the server for the HTTP transport too.
	out, err = exec(context.Background(), llm.ToolCall{Name: "write_file", Args: json.RawMessage(`{"path":"../escape.txt","content":"x"}`)})
	if err == nil || !strings.Contains(out, "policy") {
		t.Fatalf("escape should be policy-blocked: out=%q err=%v", out, err)
	}
}

func TestHTTPHandlerRequiresTokenAndLoopbackOrigin(t *testing.T) {
	hs := httptest.NewServer(NewHTTPHandlerToken(newTestServer(t), "s3cret"))
	defer hs.Close()
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`
	post := func(token, origin string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, hs.URL, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { resp.Body.Close() })
		return resp
	}
	if got := post("", "").StatusCode; got != http.StatusUnauthorized {
		t.Fatalf("no token: status %d", got)
	}
	if got := post("wrong", "").StatusCode; got != http.StatusUnauthorized {
		t.Fatalf("wrong token: status %d", got)
	}
	// DNS-rebinding shape: a valid token but a foreign browser Origin.
	if got := post("s3cret", "http://evil.example").StatusCode; got != http.StatusForbidden {
		t.Fatalf("foreign origin: status %d", got)
	}
	if got := post("s3cret", "http://localhost:3000").StatusCode; got != http.StatusOK {
		t.Fatalf("loopback origin + token: status %d", got)
	}
	// The authenticated HTTP client sends the token end to end.
	c, err := DialHTTPToken(context.Background(), hs.URL, "s3cret")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.ListTools(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestHTTPHandlerRejectsNonJSONContentType(t *testing.T) {
	hs := httptest.NewServer(NewHTTPHandler(newTestServer(t)))
	defer hs.Close()
	// A "simple" cross-origin POST shape (text/plain) must not reach the tools.
	req, err := http.NewRequest(http.MethodPost, hs.URL, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "text/plain")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("text/plain status = %d", resp.StatusCode)
	}
}

// The HTTP client must complete the initialize handshake and echo the
// session id on every later request.
func TestHTTPClientSessionHandshake(t *testing.T) {
	var sawInit, sawNotif, sawSession bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		switch req.Method {
		case "initialize":
			sawInit = true
			if got := r.Header.Get("Mcp-Session-Id"); got != "" {
				t.Errorf("initialize sent a session id: %q", got)
			}
			w.Header().Set("Mcp-Session-Id", "sess-1")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{}}`, req.ID)
		case "notifications/initialized":
			sawNotif = true
			if got := r.Header.Get("Mcp-Session-Id"); got != "sess-1" {
				t.Errorf("notification session = %q", got)
			}
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			sawSession = r.Header.Get("Mcp-Session-Id") == "sess-1"
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"tools":[]}}`, req.ID)
		default:
			t.Errorf("unexpected method %q", req.Method)
		}
	}))
	defer srv.Close()

	c, err := DialHTTPToken(context.Background(), srv.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListTools(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !sawInit || !sawNotif || !sawSession {
		t.Fatalf("handshake incomplete: init=%v notif=%v session=%v", sawInit, sawNotif, sawSession)
	}
}

// A cancelled run must cancel in-flight remote MCP calls.
func TestHTTPClientRespectsContext(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()
	c := &HTTPClient{URL: srv.URL, next: 1}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.ListTools(ctx); err == nil {
		t.Fatal("expected a context error, got nil")
	}
}

func TestHTTPHandlerRejectsGET(t *testing.T) {
	hs := httptest.NewServer(NewHTTPHandler(newTestServer(t)))
	defer hs.Close()
	resp, err := http.Get(hs.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET status = %d", resp.StatusCode)
	}
}
