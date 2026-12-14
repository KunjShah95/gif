// Package mcp implements a minimal, dependency-free MCP (Model Context
// Protocol) client and server over stdio (newline-delimited JSON-RPC 2.0):
// initialize, tools/list, tools/call, ping. The server exposes the same
// coding tools as the native registry, itself behind the policy guard.
package mcp

import (
	"bufio"
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"sync"

	"github.com/KunjShah95/gif/internal/guard"
	"github.com/KunjShah95/gif/internal/llm"
	"github.com/KunjShah95/gif/internal/sandbox"
	"github.com/KunjShah95/gif/internal/tools"
)

type rpcReq struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResp struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// ToolClient is the transport-independent MCP surface used by the agent:
// both the stdio Client and the HTTPClient implement it.
type ToolClient interface {
	ListTools(ctx context.Context) ([]llm.ToolSchema, error)
	ToolFunc() func(ctx context.Context, call llm.ToolCall) (string, error)
	Close() error
}

// ---- Server ----

type Server struct {
	Reg    tools.Registry
	Policy guard.Policy
}

func (s *Server) handle(ctx context.Context, req rpcReq) rpcResp {
	resp := rpcResp{JSONRPC: "2.0", ID: req.ID}
	switch req.Method {
	case "initialize":
		resp.Result = json.RawMessage(`{"protocolVersion":"2024-11-05","capabilities":{"tools":{}},"serverInfo":{"name":"gif-tools","version":"0.1.0"}}`)
	case "ping":
		resp.Result = json.RawMessage(`{}`)
	case "tools/list":
		b, _ := json.Marshal(map[string]any{"tools": tools.Schemas()})
		resp.Result = b
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			resp.Error = &struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			}{-32602, err.Error()}
			break
		}
		// Policy gate inside the server too (defence in depth): destructive
		// Ask decisions deny here — interactive approval lives client-side.
		dec, reason := s.Policy.Check(p.Name, p.Arguments)
		if dec != guard.Allow {
			b, _ := json.Marshal(map[string]any{
				"content": []map[string]any{{"type": "text", "text": fmt.Sprintf("policy %s: %s", dec, reason)}},
				"isError": true,
			})
			resp.Result = b
			break
		}
		out, err := s.Reg.Call(ctx, llm.ToolCall{Name: p.Name, Args: p.Arguments})
		isErr := err != nil
		if isErr {
			out = out + "\n" + err.Error()
		}
		b, _ := json.Marshal(map[string]any{
			"content": []map[string]any{{"type": "text", "text": out}},
			"isError": isErr,
		})
		resp.Result = b
	default:
		resp.Error = &struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		}{-32601, "method not found: " + req.Method}
	}
	return resp
}

// Serve runs the stdio loop until stdin closes. Logs must go to stderr —
// stdout is the protocol channel.
func (s *Server) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 1024*1024), 4*1024*1024)
	enc := json.NewEncoder(out)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var req rpcReq
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			continue
		}
		if err := enc.Encode(s.handle(ctx, req)); err != nil {
			return err
		}
	}
	return nil
}

// ---- HTTP transport (streamable HTTP, POST JSON-RPC) ----

// HTTPHandler exposes the same MCP server over HTTP. POST carries one
// JSON-RPC message and receives a JSON (or SSE) response; GET is rejected
// because this server never initiates messages.
type HTTPHandler struct {
	Server *Server
	// Token, when non-empty, requires "Authorization: Bearer <Token>" on
	// every request. Set it whenever the listener is reachable beyond
	// loopback: the MCP surface can read/write the workspace and run commands.
	Token string
}

// NewHTTPHandler wraps a Server as an http.Handler for `serve-mcp -http`.
func NewHTTPHandler(s *Server) http.Handler { return &HTTPHandler{Server: s} }

// NewHTTPHandlerToken is NewHTTPHandler with bearer-token authentication.
func NewHTTPHandlerToken(s *Server, token string) http.Handler {
	return &HTTPHandler{Server: s, Token: token}
}

// loopbackOrigin reports whether a browser Origin header names the local
// machine. Anything else is rejected to stop DNS-rebinding attacks against a
// local MCP server (the MCP spec requires Origin validation).
func loopbackOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	switch u.Hostname() {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

func (h *HTTPHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if origin := r.Header.Get("Origin"); origin != "" && !loopbackOrigin(origin) {
		http.Error(w, "forbidden origin", http.StatusForbidden)
		return
	}
	if h.Token != "" {
		const prefix = "Bearer "
		auth := r.Header.Get("Authorization")
		got := strings.TrimPrefix(auth, prefix)
		if !strings.HasPrefix(auth, prefix) ||
			subtle.ConstantTimeCompare([]byte(got), []byte(h.Token)) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="gif-mcp"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "MCP streamable HTTP accepts POST only", http.StatusMethodNotAllowed)
		return
	}
	// Requiring JSON forces a CORS preflight for browser requests (we answer
	// none), so a cross-origin page cannot drive the tool server with a
	// "simple" text/plain POST.
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		http.Error(w, "unsupported content type: application/json required", http.StatusUnsupportedMediaType)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var req rpcReq
	if err := json.Unmarshal(body, &req); err != nil {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(rpcResp{JSONRPC: "2.0", Error: &struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		}{-32700, "parse error: " + err.Error()}})
		return
	}
	if len(req.ID) == 0 { // notification: no response body
		h.Server.handle(r.Context(), req)
		w.WriteHeader(http.StatusAccepted)
		return
	}
	resp := h.Server.handle(r.Context(), req)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// ---- Client (subprocess) ----

type Client struct {
	cmd   *exec.Cmd
	enc   *json.Encoder
	lines chan []byte
	next  int
	mu    sync.Mutex
}

// DialSandboxed dials a stdio MCP server under the sandbox wrapper
// (issue #43): workDir is the only writable tree, network per allowNet.
// Refused with sandbox.ErrUnavailable when the host cannot sandbox, never
// silently unsandboxed. Note the container backend needs the server binary
// inside the image; a host-only binary fails closed at initialize.
func DialSandboxed(ctx context.Context, workDir, exe string, allowNet []string, args ...string) (*Client, error) {
	line, err := sandbox.WrapArgv(workDir, append([]string{exe}, args...), sandbox.WrapOpts{AllowNet: allowNet})
	if err != nil {
		return nil, fmt.Errorf("sandboxed MCP dial refused: %w", err)
	}
	return dialCmd(ctx, sandbox.ShellExec(ctx, line))
}

func Dial(ctx context.Context, exe string, args ...string) (*Client, error) {
	return dialCmd(ctx, exec.CommandContext(ctx, exe, args...))
}

func dialCmd(ctx context.Context, cmd *exec.Cmd) (*Client, error) {
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	c := &Client{cmd: cmd, enc: json.NewEncoder(stdin), lines: make(chan []byte, 64), next: 1}
	go func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 1024*1024), 8*1024*1024)
		for sc.Scan() {
			b := append([]byte(nil), sc.Bytes()...)
			c.lines <- b
		}
		close(c.lines)
	}()
	if _, err := c.call("initialize", map[string]any{}); err != nil {
		_ = cmd.Process.Kill()
		return nil, fmt.Errorf("mcp initialize: %w", err)
	}
	return c, nil
}

func (c *Client) call(method string, params any) (json.RawMessage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	id := c.next
	c.next++
	p, _ := json.Marshal(params)
	req := rpcReq{JSONRPC: "2.0", ID: json.RawMessage(fmt.Sprint(id)), Method: method, Params: p}
	if err := c.enc.Encode(req); err != nil {
		return nil, err
	}
	for line := range c.lines {
		var r rpcResp
		if json.Unmarshal(line, &r) != nil {
			continue
		}
		var got int
		_ = json.Unmarshal(r.ID, &got)
		if got != id {
			continue
		}
		if r.Error != nil {
			return nil, fmt.Errorf("mcp %s error %d: %s", method, r.Error.Code, r.Error.Message)
		}
		return r.Result, nil
	}
	return nil, fmt.Errorf("mcp: server closed connection during %s", method)
}

func (c *Client) ListTools(ctx context.Context) ([]llm.ToolSchema, error) {
	return listTools(c.call)
}

func listTools(call func(string, any) (json.RawMessage, error)) ([]llm.ToolSchema, error) {
	raw, err := call("tools/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Tools []llm.ToolSchema `json:"tools"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	return parsed.Tools, nil
}

// ToolFunc adapts the MCP client to the agent loop's tool interface.
func (c *Client) ToolFunc() func(ctx context.Context, call llm.ToolCall) (string, error) {
	return toolFunc(func(_ context.Context, method string, params any) (json.RawMessage, error) {
		return c.call(method, params)
	})
}

func toolFunc(call func(context.Context, string, any) (json.RawMessage, error)) func(ctx context.Context, tc llm.ToolCall) (string, error) {
	return func(ctx context.Context, tc llm.ToolCall) (string, error) {
		var args json.RawMessage = tc.Args
		if len(args) == 0 {
			args = json.RawMessage(`{}`)
		}
		raw, err := call(ctx, "tools/call", map[string]any{"name": tc.Name, "arguments": args})
		if err != nil {
			return "", err
		}
		var parsed struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		}
		if err := json.Unmarshal(raw, &parsed); err != nil {
			return "", err
		}
		var sb strings.Builder
		for _, item := range parsed.Content {
			sb.WriteString(item.Text)
			sb.WriteString("\n")
		}
		out := strings.TrimRight(sb.String(), "\n")
		if parsed.IsError {
			return out, fmt.Errorf("%s", out)
		}
		return out, nil
	}
}

func (c *Client) Close() error {
	if c.cmd == nil || c.cmd.Process == nil {
		return nil
	}
	_ = c.cmd.Process.Kill()
	return c.cmd.Wait()
}

// ---- Client (HTTP) ----

// HTTPClient talks to a remote MCP server over streamable HTTP. It supports
// the same ListTools/ToolFunc surface as the stdio Client.
type HTTPClient struct {
	URL       string
	Token     string // bearer token sent as Authorization, when set
	SessionID string // Mcp-Session-Id issued by the server at initialize
	HTTP      *http.Client
	next      int
	mu        sync.Mutex
}

// DialHTTP connects to an MCP HTTP endpoint and performs initialize.
func DialHTTP(ctx context.Context, url string) (*HTTPClient, error) {
	return DialHTTPToken(ctx, url, "")
}

// DialHTTPToken is DialHTTP with a bearer token (GIF_MCP_HTTP_TOKEN).
func DialHTTPToken(ctx context.Context, url, token string) (*HTTPClient, error) {
	c := &HTTPClient{URL: strings.TrimRight(url, "/"), Token: token, next: 1}
	params := map[string]any{
		"protocolVersion": "2025-03-26",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "gif", "version": "0.9"},
	}
	if _, err := c.callCtx(ctx, "initialize", params); err != nil {
		return nil, fmt.Errorf("mcp initialize: %w", err)
	}
	// A notification has no id and expects no JSON-RPC response (202).
	if err := c.notify(ctx, "notifications/initialized", map[string]any{}); err != nil {
		return nil, fmt.Errorf("mcp initialized notification: %w", err)
	}
	return c, nil
}

// notify sends a JSON-RPC notification (no id, no response body expected).
func (c *HTTPClient) notify(ctx context.Context, method string, params any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, _ := json.Marshal(params)
	reqBody, _ := json.Marshal(rpcReq{JSONRPC: "2.0", Method: method, Params: p})
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(reqBody))
	if err != nil {
		return err
	}
	hreq.Header.Set("Content-Type", "application/json")
	hreq.Header.Set("Accept", "application/json, text/event-stream")
	if c.Token != "" {
		hreq.Header.Set("Authorization", "Bearer "+c.Token)
	}
	if c.SessionID != "" {
		hreq.Header.Set("Mcp-Session-Id", c.SessionID)
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{}
	}
	resp, err := hc.Do(hreq)
	if err != nil {
		return fmt.Errorf("mcp http %s: %w", method, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusAccepted {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return fmt.Errorf("mcp http %s: status %d: %s", method, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

func (c *HTTPClient) callCtx(ctx context.Context, method string, params any) (json.RawMessage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	id := c.next
	c.next++
	p, _ := json.Marshal(params)
	reqBody, _ := json.Marshal(rpcReq{JSONRPC: "2.0", ID: json.RawMessage(fmt.Sprint(id)), Method: method, Params: p})
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(reqBody))
	if err != nil {
		return nil, err
	}
	hreq.Header.Set("Content-Type", "application/json")
	hreq.Header.Set("Accept", "application/json, text/event-stream")
	if c.Token != "" {
		hreq.Header.Set("Authorization", "Bearer "+c.Token)
	}
	if c.SessionID != "" {
		hreq.Header.Set("Mcp-Session-Id", c.SessionID)
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{}
	}
	resp, err := hc.Do(hreq)
	if err != nil {
		return nil, fmt.Errorf("mcp http %s: %w", method, err)
	}
	defer resp.Body.Close()
	// Streamable-HTTP servers issue a session id at initialize; later
	// requests must echo it or the server rejects them.
	if method == "initialize" {
		if sid := resp.Header.Get("Mcp-Session-Id"); sid != "" {
			c.SessionID = sid
		}
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusAccepted {
		return nil, fmt.Errorf("mcp http %s: status %d: %s", method, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	r, err := decodeRPCResponse(body, id)
	if err != nil {
		return nil, fmt.Errorf("mcp http %s: %w", method, err)
	}
	if r.Error != nil {
		return nil, fmt.Errorf("mcp %s error %d: %s", method, r.Error.Code, r.Error.Message)
	}
	return r.Result, nil
}

// decodeRPCResponse accepts a plain JSON-RPC response or an SSE stream and
// returns the response matching id.
func decodeRPCResponse(body []byte, id int) (rpcResp, error) {
	var r rpcResp
	if err := json.Unmarshal(body, &r); err == nil && (r.ID != nil || r.Result != nil || r.Error != nil) {
		return r, nil
	}
	sc := bufio.NewScanner(bytes.NewReader(body))
	sc.Buffer(make([]byte, 64*1024), 8*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue
		}
		var candidate rpcResp
		if json.Unmarshal([]byte(strings.TrimSpace(data)), &candidate) != nil {
			continue
		}
		var got int
		_ = json.Unmarshal(candidate.ID, &got)
		if got == id {
			return candidate, nil
		}
	}
	return rpcResp{}, fmt.Errorf("no JSON-RPC response for id %d", id)
}

func (c *HTTPClient) ListTools(ctx context.Context) ([]llm.ToolSchema, error) {
	return listTools(func(method string, params any) (json.RawMessage, error) {
		return c.callCtx(ctx, method, params)
	})
}

func (c *HTTPClient) ToolFunc() func(ctx context.Context, call llm.ToolCall) (string, error) {
	return toolFunc(c.callCtx)
}

// Close is a no-op for HTTP (the connection is not owned by the client).
func (c *HTTPClient) Close() error { return nil }
