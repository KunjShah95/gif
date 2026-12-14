// Package mcp implements a dependency-free MCP (Model Context Protocol)
// client and server over stdio and streamable HTTP (JSON-RPC 2.0):
// initialize (version-negotiated), ping, tools/list|call, resources/list|read
// (workspace-confined) and prompts/list|get. The server exposes the same
// coding tools as the native registry, itself behind the policy guard.
package mcp

import (
	"bufio"
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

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

// SupportedProtocolVersions are the MCP revisions this build speaks, in
// preference order (issue #74): initialize negotiates the client's
// requested version when supported, else replies with the first entry.
var SupportedProtocolVersions = []string{"2025-03-26", "2024-11-05"}

const (
	mcpClientName    = "gif"
	mcpClientVersion = "0.1.0"
)

func negotiateProtocolVersion(requested string) string {
	for _, v := range SupportedProtocolVersions {
		if requested == v {
			return v
		}
	}
	return SupportedProtocolVersions[0]
}

type rpcErrorBody struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func errResp(id json.RawMessage, code int, msg string) rpcResp {
	return rpcResp{JSONRPC: "2.0", ID: id, Error: &struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}{code, msg}}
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
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &p)
		resp.Result, _ = json.Marshal(map[string]any{
			"protocolVersion": negotiateProtocolVersion(p.ProtocolVersion),
			"capabilities":    map[string]any{"tools": map[string]any{}, "resources": map[string]any{}, "prompts": map[string]any{}},
			"serverInfo":      map[string]any{"name": "gif-tools", "version": "0.1.0"},
		})
	case "ping":
		resp.Result = json.RawMessage(`{}`)
	case "resources/list":
		res, rerr := s.listResources()
		if rerr != nil {
			return errResp(req.ID, -32603, rerr.Error())
		}
		b, _ := json.Marshal(map[string]any{"resources": res})
		resp.Result = b
	case "resources/read":
		var p struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil || p.URI == "" {
			return errResp(req.ID, -32602, "resources/read needs a uri")
		}
		content, rerr := s.readResource(p.URI)
		if rerr != nil {
			return errResp(req.ID, -32602, rerr.Error())
		}
		b, _ := json.Marshal(map[string]any{"contents": []ResourceContent{content}})
		resp.Result = b
	case "prompts/list":
		b, _ := json.Marshal(map[string]any{"prompts": gifPrompts()})
		resp.Result = b
	case "prompts/get":
		var p struct {
			Name      string            `json:"name"`
			Arguments map[string]string `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return errResp(req.ID, -32602, err.Error())
		}
		text, desc, found := renderPrompt(p.Name, p.Arguments)
		if !found {
			return errResp(req.ID, -32602, "unknown prompt: "+p.Name)
		}
		b, _ := json.Marshal(map[string]any{
			"description": desc,
			"messages": []map[string]any{{
				"role":    "user",
				"content": map[string]any{"type": "text", "text": text},
			}},
		})
		resp.Result = b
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
		content := []map[string]any{{"type": "text", "text": out}}
		if note, img, ok := llm.DecodeImageResult(out); ok {
			content = []map[string]any{{"type": "text", "text": note}, {"type": "image", "data": img.DataB64, "mimeType": img.MediaType}}
		}
		b, _ := json.Marshal(map[string]any{
			"content": content,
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

// ---- Resources & prompts (issue #74) ----

// Resource is one MCP resource advertised by a server.
type Resource struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
}

// ResourceContent is one read resource: Text for UTF-8 content, Blob
// (base64) otherwise.
type ResourceContent struct {
	URI      string `json:"uri"`
	MimeType string `json:"mimeType,omitempty"`
	Text     string `json:"text,omitempty"`
	Blob     string `json:"blob,omitempty"`
}

// Prompt is one advertised MCP prompt template.
type Prompt struct {
	Name        string           `json:"name"`
	Description string           `json:"description,omitempty"`
	Arguments   []PromptArgument `json:"arguments,omitempty"`
}

// PromptArgument is one prompt template argument.
type PromptArgument struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

// PromptResult is a rendered prompt (issue #74).
type PromptResult struct {
	Description string          `json:"description,omitempty"`
	Messages    []PromptMessage `json:"messages"`
}

// PromptMessage is one message of a rendered prompt.
type PromptMessage struct {
	Role    string `json:"role"`
	Content struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
}

var resourceExts = map[string]bool{
	".go": true, ".py": true, ".js": true, ".ts": true, ".tsx": true, ".jsx": true,
	".java": true, ".rs": true, ".c": true, ".h": true, ".cpp": true, ".hpp": true,
	".md": true, ".txt": true, ".json": true, ".yaml": true, ".yml": true, ".toml": true,
}

var resourceSkipDirs = map[string]bool{".git": true, ".gif": true, "node_modules": true, "vendor": true, "target": true, "dist": true, "build": true}

const maxResourceBytes = 512 * 1024
const maxListedResources = 200

func (s *Server) resourceRoot() (string, error) {
	if s.Reg.Root == "" {
		return "", fmt.Errorf("server has no workspace root")
	}
	return filepath.Abs(s.Reg.Root)
}

func resourceURI(abs string) string {
	return "file://" + filepath.ToSlash(abs)
}

func resourceMime(path string) string {
	if mt := mime.TypeByExtension(filepath.Ext(path)); mt != "" {
		return mt
	}
	return "text/plain"
}

func (s *Server) listResources() ([]Resource, error) {
	root, err := s.resourceRoot()
	if err != nil {
		return nil, err
	}
	out := []Resource{}
	walkErr := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		rel, rerr := filepath.Rel(root, path)
		if rerr != nil {
			return nil
		}
		if info.IsDir() {
			if rel != "." && resourceSkipDirs[info.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !resourceExts[strings.ToLower(filepath.Ext(path))] || info.Size() > maxResourceBytes {
			return nil
		}
		if guard.IsSecret(filepath.Base(path)) {
			return nil
		}
		out = append(out, Resource{
			URI:      resourceURI(path),
			Name:     filepath.ToSlash(rel),
			MimeType: resourceMime(path),
		})
		return nil
	})
	if walkErr != nil {
		return nil, walkErr
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	if len(out) > maxListedResources {
		out = out[:maxListedResources]
	}
	return out, nil
}

// resolveResource maps a resource URI to a confined absolute path: file://
// URIs and bare workspace-relative paths both work, and the result must
// stay inside the workspace root and pass the same policy as read_file
// (secret-looking and outside paths refused, issue #74).
func (s *Server) resolveResource(uri string) (abs, rel string, err error) {
	root, err := s.resourceRoot()
	if err != nil {
		return "", "", err
	}
	raw := strings.TrimSpace(uri)
	if u, perr := url.Parse(raw); perr == nil && u.Scheme != "" {
		switch strings.ToLower(u.Scheme) {
		case "file":
			raw = u.Path
			if runtime.GOOS == "windows" && len(raw) >= 3 && raw[0] == '/' && raw[2] == ':' {
				raw = raw[1:]
			}
			if u.Host != "" && u.Host != "localhost" {
				raw = filepath.Join(u.Host, raw)
			}
		case "gif":
			raw = filepath.Join(u.Host, u.Path)
		default:
			return "", "", fmt.Errorf("unsupported resource scheme %q", u.Scheme)
		}
	}
	if !filepath.IsAbs(raw) {
		raw = filepath.Join(root, raw)
	}
	abs = filepath.Clean(raw)
	rel, err = filepath.Rel(root, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", "", fmt.Errorf("resource %q is outside the workspace", uri)
	}
	args, _ := json.Marshal(map[string]any{"path": filepath.ToSlash(rel)})
	if dec, reason := s.Policy.Check("read_file", args); dec != guard.Allow {
		return "", "", fmt.Errorf("resource %q refused by policy (%s: %s)", uri, dec, reason)
	}
	return abs, rel, nil
}

func (s *Server) readResource(uri string) (ResourceContent, error) {
	abs, _, err := s.resolveResource(uri)
	if err != nil {
		return ResourceContent{}, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return ResourceContent{}, err
	}
	if info.IsDir() || info.Size() > maxResourceBytes {
		return ResourceContent{}, fmt.Errorf("resource %q is not a readable file (dir or >%d bytes)", uri, maxResourceBytes)
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return ResourceContent{}, err
	}
	content := ResourceContent{URI: resourceURI(abs), MimeType: resourceMime(abs)}
	if utf8.Valid(data) {
		content.Text = string(data)
	} else {
		content.Blob = base64.StdEncoding.EncodeToString(data)
	}
	return content, nil
}

func gifPrompts() []Prompt {
	return []Prompt{
		{
			Name:        "fix-failing-tests",
			Description: "Diagnose and fix failing tests in a package",
			Arguments: []PromptArgument{
				{Name: "package", Description: "Go package or directory to test (default ./...)", Required: false},
			},
		},
		{
			Name:        "explain-code",
			Description: "Explain a file or symbol in this workspace",
			Arguments: []PromptArgument{
				{Name: "path", Description: "Workspace-relative file to explain", Required: true},
			},
		},
	}
}

func renderPrompt(name string, args map[string]string) (text, description string, found bool) {
	switch name {
	case "fix-failing-tests":
		pkg := args["package"]
		if pkg == "" {
			pkg = "./..."
		}
		return fmt.Sprintf("Run the tests for %s, diagnose each failure from the checker output, fix the underlying cause with the smallest correct change, and re-run until the package passes. Report what was wrong and what you changed.", pkg),
			"Diagnose and fix failing tests in a package", true
	case "explain-code":
		p := args["path"]
		if p == "" {
			p = "(no path given)"
		}
		return fmt.Sprintf("Read %s and explain what it does: its main symbols, how control flows through it, and anything surprising or fragile a maintainer should know.", p),
			"Explain a file or symbol in this workspace", true
	}
	return "", "", false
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
	// ProtocolVersion is the negotiated revision from initialize (#74).
	protocolVersion string
}

// ProtocolVersion reports the negotiated MCP protocol version ("" before
// initialize completes).
func (c *Client) ProtocolVersion() string { return c.protocolVersion }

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
	// Full stdio handshake (issue #74): protocolVersion + clientInfo +
	// capabilities, version negotiated from the server reply, then the
	// notifications/initialized notification strict servers require
	// before tools/list (the HTTP client already did both).
	raw, err := c.call("initialize", map[string]any{
		"protocolVersion": SupportedProtocolVersions[0],
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": mcpClientName, "version": mcpClientVersion},
	})
	if err != nil {
		_ = cmd.Process.Kill()
		return nil, fmt.Errorf("mcp initialize: %w", err)
	}
	c.protocolVersion = SupportedProtocolVersions[0]
	var initResult struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if json.Unmarshal(raw, &initResult) == nil && initResult.ProtocolVersion != "" {
		c.protocolVersion = initResult.ProtocolVersion
	}
	if err := c.notify("notifications/initialized", map[string]any{}); err != nil {
		_ = cmd.Process.Kill()
		return nil, fmt.Errorf("mcp initialized notification: %w", err)
	}
	return c, nil
}

// notify sends a JSON-RPC notification over stdio (no id, no response).
func (c *Client) notify(method string, params any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, _ := json.Marshal(params)
	return c.enc.Encode(rpcReq{JSONRPC: "2.0", Method: method, Params: p})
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
		"protocolVersion": SupportedProtocolVersions[0],
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": mcpClientName, "version": mcpClientVersion},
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

// ---- Resources & prompts client surface (issue #74) ----
// Both transports implement these; the agent may surface resource names
// in its system prompt, contents are fetched on demand by the caller.

func listResources(call func(string, any) (json.RawMessage, error)) ([]Resource, error) {
	raw, err := call("resources/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Resources []Resource `json:"resources"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	return parsed.Resources, nil
}

func readResourceCall(call func(string, any) (json.RawMessage, error), uri string) (ResourceContent, error) {
	raw, err := call("resources/read", map[string]any{"uri": uri})
	if err != nil {
		return ResourceContent{}, err
	}
	var parsed struct {
		Contents []ResourceContent `json:"contents"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return ResourceContent{}, err
	}
	if len(parsed.Contents) == 0 {
		return ResourceContent{}, fmt.Errorf("mcp resources/read: empty contents")
	}
	return parsed.Contents[0], nil
}

func listPrompts(call func(string, any) (json.RawMessage, error)) ([]Prompt, error) {
	raw, err := call("prompts/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Prompts []Prompt `json:"prompts"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	return parsed.Prompts, nil
}

func getPromptCall(call func(string, any) (json.RawMessage, error), name string, args map[string]string) (PromptResult, error) {
	if args == nil {
		args = map[string]string{}
	}
	raw, err := call("prompts/get", map[string]any{"name": name, "arguments": args})
	if err != nil {
		return PromptResult{}, err
	}
	var parsed PromptResult
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return PromptResult{}, err
	}
	return parsed, nil
}

// ListResources lists server resources (stdio client).
func (c *Client) ListResources(ctx context.Context) ([]Resource, error) {
	return listResources(func(method string, params any) (json.RawMessage, error) { return c.call(method, params) })
}

// ReadResource reads one resource by URI (stdio client).
func (c *Client) ReadResource(ctx context.Context, uri string) (ResourceContent, error) {
	return readResourceCall(func(method string, params any) (json.RawMessage, error) { return c.call(method, params) }, uri)
}

// ListPrompts lists server prompt templates (stdio client).
func (c *Client) ListPrompts(ctx context.Context) ([]Prompt, error) {
	return listPrompts(func(method string, params any) (json.RawMessage, error) { return c.call(method, params) })
}

// GetPrompt renders one prompt template (stdio client).
func (c *Client) GetPrompt(ctx context.Context, name string, args map[string]string) (PromptResult, error) {
	return getPromptCall(func(method string, params any) (json.RawMessage, error) { return c.call(method, params) }, name, args)
}

// ListResources lists server resources (HTTP client).
func (c *HTTPClient) ListResources(ctx context.Context) ([]Resource, error) {
	return listResources(func(method string, params any) (json.RawMessage, error) { return c.callCtx(ctx, method, params) })
}

// ReadResource reads one resource by URI (HTTP client).
func (c *HTTPClient) ReadResource(ctx context.Context, uri string) (ResourceContent, error) {
	return readResourceCall(func(method string, params any) (json.RawMessage, error) { return c.callCtx(ctx, method, params) }, uri)
}

// ListPrompts lists server prompt templates (HTTP client).
func (c *HTTPClient) ListPrompts(ctx context.Context) ([]Prompt, error) {
	return listPrompts(func(method string, params any) (json.RawMessage, error) { return c.callCtx(ctx, method, params) })
}

// GetPrompt renders one prompt template (HTTP client).
func (c *HTTPClient) GetPrompt(ctx context.Context, name string, args map[string]string) (PromptResult, error) {
	return getPromptCall(func(method string, params any) (json.RawMessage, error) { return c.callCtx(ctx, method, params) }, name, args)
}
