// Package acp serves GIF to editors over a subset of the Agent Client Protocol
// (https://agentclientprotocol.com): newline-delimited JSON-RPC 2.0 on
// stdin/stdout. An editor starts `gif acp`, creates a session, sends prompts,
// receives streamed updates (message chunks, tool calls with diffs) and
// answers permission requests.
//
// Implemented methods: initialize (with client-capability negotiation),
// session/new (mcpServers), session/load, session/prompt (text + image
// blocks), session/cancel (notification). Agent→client: session/update
// (notification), session/request_permission, fs/read_text_file,
// fs/write_text_file, terminal/create|wait_for_exit|output|kill|release
// (requests, capability-gated). Anything else returns -32601. This is a
// subset written from the protocol description and exercised by scripted
// reference/test clients; it has not been run against a real editor (the
// client in examples/acp/client.py covers the implemented surface).
package acp

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/KunjShah95/gif/internal/audio"
	"github.com/KunjShah95/gif/internal/config"
	"github.com/KunjShah95/gif/internal/llm"
)

const ProtocolVersion = 1

// Session is one editor conversation.
type Session struct {
	ID  string
	Cwd string
	// Mode is "build" (default, coding agent), "plan" (planning only,
	// no edits) or "readonly" (read tools only) ? set via
	// session/set_mode (issue #68; names shared with project.LookupMode).
	Mode string
	// MCPServers are the MCP servers the client passed in session/new or
	// session/load (issue #42); the agent wires them into its runs.
	MCPServers []config.MCPServer
}

// ClientCaps are the client capabilities negotiated in initialize.
type ClientCaps struct {
	FSRead   bool // clientCapabilities.fs.readTextFile
	FSWrite  bool // clientCapabilities.fs.writeTextFile
	Terminal bool // clientCapabilities.terminal
}

// HistMsg is one replayed history message for session/load.
type HistMsg struct {
	Role string // "user" | "assistant"
	Text string
}

// PermissionRequest asks the editor to approve one tool call.
type PermissionRequest struct {
	ToolCallID string
	Title      string
	Kind       string // read | edit | execute | other
	RawInput   string
}

// Sink is what an Agent uses to talk back to the editor during a prompt.
type Sink interface {
	// Update sends a session/update notification payload.
	Update(update map[string]any)
	// Permission blocks until the editor answers; false means rejected.
	Permission(ctx context.Context, req PermissionRequest) (bool, error)
	// Caps reports the negotiated client capabilities.
	Caps() ClientCaps
	// ReadTextFile asks the editor for a file's text (fs/read_text_file):
	// unsaved editor buffers are visible to the agent through this.
	ReadTextFile(ctx context.Context, path string) (string, error)
	// WriteTextFile asks the editor to write a file (fs/write_text_file).
	WriteTextFile(ctx context.Context, path, content string) error
	// TerminalCreate starts a terminal running command in cwd.
	TerminalCreate(ctx context.Context, command, cwd string) (string, error)
	// TerminalWaitForExit blocks until the terminal exits; returns exit code.
	TerminalWaitForExit(ctx context.Context, id string) (int, error)
	// TerminalOutput returns the terminal's captured output.
	TerminalOutput(ctx context.Context, id string) (string, error)
	// TerminalKill terminates the terminal.
	TerminalKill(ctx context.Context, id string) error
	// TerminalRelease frees the terminal.
	TerminalRelease(ctx context.Context, id string) error
}

// Agent runs prompts. Implementations keep their own per-session state keyed
// by Session.ID.
type Agent interface {
	NewSession(ctx context.Context, cwd string, mcp []config.MCPServer) (*Session, error)
	// LoadSession resumes a persisted session by id, returning it plus its
	// history for replay (ACP session/load, issue #42).
	LoadSession(ctx context.Context, id, cwd string, mcp []config.MCPServer) (*Session, []HistMsg, error)
	// Prompt runs one turn. stop is an ACP stopReason: end_turn, cancelled,
	// max_turn_requests or refusal. images carries image prompt blocks
	// (audio blocks have no model-side representation and are dropped).
	Prompt(ctx context.Context, s *Session, text string, images []llm.Image, sink Sink) (stop string, err error)
}

type rpcMsg struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Server is one connection.
type Server struct {
	agent   Agent
	version string

	wmu sync.Mutex
	out *bufio.Writer

	nextID  atomic.Int64
	pmu     sync.Mutex
	pending map[string]chan rpcMsg

	smu      sync.Mutex
	sessions map[string]*Session
	cancels  map[string]context.CancelFunc

	// Client capabilities negotiated in initialize (one client per Server).
	caps          ClientCaps
	clientVersion int
}

func New(agent Agent, version string) *Server {
	return &Server{agent: agent, version: version, pending: map[string]chan rpcMsg{},
		sessions: map[string]*Session{}, cancels: map[string]context.CancelFunc{}}
}

func (s *Server) send(m rpcMsg) {
	m.JSONRPC = "2.0"
	b, _ := json.Marshal(m)
	s.wmu.Lock()
	defer s.wmu.Unlock()
	s.out.Write(b)
	s.out.WriteByte('\n')
	s.out.Flush()
}

func (s *Server) reply(id json.RawMessage, result any) {
	b, _ := json.Marshal(result)
	s.send(rpcMsg{ID: id, Result: b})
}

func (s *Server) fail(id json.RawMessage, code int, msg string) {
	s.send(rpcMsg{ID: id, Error: &rpcError{Code: code, Message: msg}})
}

func (s *Server) notify(method string, params any) {
	b, _ := json.Marshal(params)
	s.send(rpcMsg{Method: method, Params: b})
}

// call sends a request to the editor and waits for its response.
func (s *Server) call(ctx context.Context, method string, params any) (rpcMsg, error) {
	id := s.nextID.Add(1)
	key := fmt.Sprint(id)
	ch := make(chan rpcMsg, 1)
	s.pmu.Lock()
	s.pending[key] = ch
	s.pmu.Unlock()
	defer func() { s.pmu.Lock(); delete(s.pending, key); s.pmu.Unlock() }()
	b, _ := json.Marshal(params)
	raw, _ := json.Marshal(id)
	s.send(rpcMsg{ID: raw, Method: method, Params: b})
	select {
	case r := <-ch:
		if r.Error != nil {
			return r, fmt.Errorf("%s: %s", method, r.Error.Message)
		}
		return r, nil
	case <-ctx.Done():
		return rpcMsg{}, ctx.Err()
	}
}

// Serve reads requests until r closes, handling prompts concurrently so
// cancel notifications and permission responses are never blocked behind one.
func (s *Server) Serve(ctx context.Context, r io.Reader, w io.Writer) error {
	s.out = bufio.NewWriter(w)
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	var wg sync.WaitGroup
	defer wg.Wait()
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var m rpcMsg
		if err := json.Unmarshal(line, &m); err != nil {
			s.fail(nil, -32700, "parse error")
			continue
		}
		switch {
		case m.Method == "" && len(m.ID) > 0: // response to one of our requests
			s.pmu.Lock()
			ch := s.pending[string(m.ID)]
			s.pmu.Unlock()
			if ch != nil {
				ch <- m
			}
		case m.Method == "session/cancel":
			var p struct {
				SessionID string `json:"sessionId"`
			}
			_ = json.Unmarshal(m.Params, &p)
			s.smu.Lock()
			if c := s.cancels[p.SessionID]; c != nil {
				c()
			}
			s.smu.Unlock()
		case m.Method == "session/prompt":
			wg.Add(1)
			go func(m rpcMsg) { defer wg.Done(); s.prompt(ctx, m) }(m)
		default:
			s.handle(ctx, m)
		}
	}
	return sc.Err()
}

func (s *Server) handle(ctx context.Context, m rpcMsg) {
	switch m.Method {
	case "initialize":
		var p struct {
			ProtocolVersion    int `json:"protocolVersion"`
			ClientCapabilities struct {
				FS struct {
					ReadTextFile  *bool `json:"readTextFile"`
					WriteTextFile *bool `json:"writeTextFile"`
				} `json:"fs"`
				Terminal json.RawMessage `json:"terminal"`
			} `json:"clientCapabilities"`
		}
		_ = json.Unmarshal(m.Params, &p)
		s.smu.Lock()
		s.clientVersion = p.ProtocolVersion
		s.caps = ClientCaps{
			FSRead:   p.ClientCapabilities.FS.ReadTextFile != nil && *p.ClientCapabilities.FS.ReadTextFile,
			FSWrite:  p.ClientCapabilities.FS.WriteTextFile != nil && *p.ClientCapabilities.FS.WriteTextFile,
			Terminal: capEnabled(p.ClientCapabilities.Terminal),
		}
		s.smu.Unlock()
		s.reply(m.ID, map[string]any{
			"protocolVersion": ProtocolVersion,
			"agentCapabilities": map[string]any{
				"loadSession":        true,
				"promptCapabilities": map[string]any{"image": true, "audio": false, "embeddedContext": true},
			},
			"agentInfo":   map[string]any{"name": "gif", "title": "GIF", "version": s.version},
			"authMethods": []any{},
		})
	case "session/new":
		var p struct {
			Cwd        string             `json:"cwd"`
			MCPServers []config.MCPServer `json:"mcpServers"`
		}
		_ = json.Unmarshal(m.Params, &p)
		sess, err := s.agent.NewSession(ctx, p.Cwd, p.MCPServers)
		if err != nil {
			s.fail(m.ID, -32000, err.Error())
			return
		}
		s.smu.Lock()
		s.sessions[sess.ID] = sess
		s.smu.Unlock()
		s.reply(m.ID, map[string]any{"sessionId": sess.ID, "modes": sessionModes(), "currentModeId": sessionMode(sess)})
	case "session/load":
		var p struct {
			SessionID  string             `json:"sessionId"`
			Cwd        string             `json:"cwd"`
			MCPServers []config.MCPServer `json:"mcpServers"`
		}
		_ = json.Unmarshal(m.Params, &p)
		sess, hist, err := s.agent.LoadSession(ctx, p.SessionID, p.Cwd, p.MCPServers)
		if err != nil {
			s.fail(m.ID, -32602, err.Error())
			return
		}
		s.smu.Lock()
		s.sessions[sess.ID] = sess
		s.smu.Unlock()
		// Replay history so the editor rebuilds its transcript.
		for _, h := range hist {
			kind := "agent_message_chunk"
			if h.Role == "user" {
				kind = "user_message_chunk"
			}
			s.notify("session/update", map[string]any{
				"sessionId": sess.ID,
				"update":    map[string]any{"sessionUpdate": kind, "content": map[string]any{"type": "text", "text": h.Text}},
			})
		}
		s.reply(m.ID, map[string]any{"modes": sessionModes(), "currentModeId": sessionMode(sess)})
	case "session/set_mode":
		var p struct {
			SessionID string `json:"sessionId"`
			ModeID    string `json:"modeId"`
			Mode      string `json:"mode"`
		}
		_ = json.Unmarshal(m.Params, &p)
		mode := p.ModeID
		if mode == "" {
			mode = p.Mode
		}
		s.smu.Lock()
		sess := s.sessions[p.SessionID]
		if sess != nil && (mode == "plan" || mode == "build" || mode == "readonly") {
			sess.Mode = mode
		}
		s.smu.Unlock()
		switch {
		case sess == nil:
			s.fail(m.ID, -32602, "unknown session "+p.SessionID)
		case mode != "plan" && mode != "build" && mode != "readonly":
			s.fail(m.ID, -32602, fmt.Sprintf("unknown mode %q (want build|plan|readonly)", mode))
		default:
			s.reply(m.ID, map[string]any{"currentModeId": mode})
		}
	default:
		if len(m.ID) > 0 {
			s.fail(m.ID, -32601, "method not found: "+m.Method)
		}
	}
}

// sessionModes advertises the modes session/new and session/load report
// (issue #68): build = full coding agent, plan = planning only,
// readonly = read tools only. Ids match project.LookupMode names.
func sessionModes() []map[string]any {
	return []map[string]any{
		{"id": "build", "name": "Build"},
		{"id": "plan", "name": "Plan"},
		{"id": "readonly", "name": "Read-only"},
	}
}

func sessionMode(s *Session) string {
	if s != nil {
		switch s.Mode {
		case "plan", "readonly":
			return s.Mode
		}
	}
	return "build"
}

type sink struct {
	s   *Server
	sid string
}

func (k sink) Update(update map[string]any) {
	k.s.notify("session/update", map[string]any{"sessionId": k.sid, "update": update})
}

// NotifyExt sends an extension notification (method must start with "_",
// per the ACP extensibility rules): strict clients ignore unknown _
// methods instead of failing to parse an unknown session/update tag
// (issue #68/#66 SDK interop finding).
func (k sink) NotifyExt(method string, params any) {
	if m, ok := params.(map[string]any); ok {
		merged := make(map[string]any, len(m)+1)
		for kk, vv := range m {
			merged[kk] = vv
		}
		merged["sessionId"] = k.sid
		params = merged
	}
	k.s.notify(method, params)
}

func (k sink) Permission(ctx context.Context, req PermissionRequest) (bool, error) {
	resp, err := k.s.call(ctx, "session/request_permission", map[string]any{
		"sessionId": k.sid,
		"toolCall": map[string]any{
			"toolCallId": req.ToolCallID, "title": req.Title, "kind": req.Kind, "status": "pending",
			"rawInput": json.RawMessage(validJSON(req.RawInput)),
		},
		"options": []map[string]any{
			{"optionId": "allow", "name": "Allow", "kind": "allow_once"},
			{"optionId": "reject", "name": "Reject", "kind": "reject_once"},
		},
	})
	if err != nil {
		return false, err
	}
	var out struct {
		Outcome struct {
			Outcome  string `json:"outcome"`
			OptionID string `json:"optionId"`
		} `json:"outcome"`
	}
	if err := json.Unmarshal(resp.Result, &out); err != nil {
		return false, err
	}
	return out.Outcome.Outcome == "selected" && out.Outcome.OptionID == "allow", nil
}

func (k sink) Caps() ClientCaps {
	k.s.smu.Lock()
	defer k.s.smu.Unlock()
	return k.s.caps
}

func (k sink) ReadTextFile(ctx context.Context, path string) (string, error) {
	resp, err := k.s.call(ctx, "fs/read_text_file", map[string]any{"sessionId": k.sid, "path": path})
	if err != nil {
		return "", err
	}
	var out struct {
		Content string `json:"content"`
	}
	if err := json.Unmarshal(resp.Result, &out); err != nil {
		return "", err
	}
	return out.Content, nil
}

func (k sink) WriteTextFile(ctx context.Context, path, content string) error {
	_, err := k.s.call(ctx, "fs/write_text_file", map[string]any{"sessionId": k.sid, "path": path, "content": content})
	return err
}

func (k sink) TerminalCreate(ctx context.Context, command, cwd string) (string, error) {
	params := map[string]any{"sessionId": k.sid, "command": command}
	if cwd != "" {
		params["cwd"] = cwd
	}
	resp, err := k.s.call(ctx, "terminal/create", params)
	if err != nil {
		return "", err
	}
	var out struct {
		TerminalID string `json:"terminalId"`
	}
	if err := json.Unmarshal(resp.Result, &out); err != nil {
		return "", err
	}
	if out.TerminalID == "" {
		return "", fmt.Errorf("terminal/create: client returned no terminalId")
	}
	return out.TerminalID, nil
}

func (k sink) TerminalWaitForExit(ctx context.Context, id string) (int, error) {
	resp, err := k.s.call(ctx, "terminal/wait_for_exit", map[string]any{"sessionId": k.sid, "terminalId": id})
	if err != nil {
		return -1, err
	}
	var out struct {
		ExitCode *int `json:"exitCode"`
	}
	if err := json.Unmarshal(resp.Result, &out); err != nil {
		return -1, err
	}
	if out.ExitCode == nil {
		return 0, nil
	}
	return *out.ExitCode, nil
}

func (k sink) TerminalOutput(ctx context.Context, id string) (string, error) {
	resp, err := k.s.call(ctx, "terminal/output", map[string]any{"sessionId": k.sid, "terminalId": id})
	if err != nil {
		return "", err
	}
	var out struct {
		Output string `json:"output"`
	}
	if err := json.Unmarshal(resp.Result, &out); err != nil {
		return "", err
	}
	return out.Output, nil
}

func (k sink) TerminalKill(ctx context.Context, id string) error {
	_, err := k.s.call(ctx, "terminal/kill", map[string]any{"sessionId": k.sid, "terminalId": id})
	return err
}

func (k sink) TerminalRelease(ctx context.Context, id string) error {
	_, err := k.s.call(ctx, "terminal/release", map[string]any{"sessionId": k.sid, "terminalId": id})
	return err
}

// capEnabled reports whether a capability value (bool or object) is on:
// absent/false = off, anything else (true, {}) = on.
func capEnabled(raw json.RawMessage) bool {
	if len(raw) == 0 || string(raw) == "false" || string(raw) == "null" {
		return false
	}
	return true
}

func validJSON(s string) string {
	if json.Valid([]byte(s)) {
		return s
	}
	b, _ := json.Marshal(s)
	return string(b)
}

func (s *Server) prompt(parent context.Context, m rpcMsg) {
	var p struct {
		SessionID string `json:"sessionId"`
		Prompt    []struct {
			Type      string `json:"type"`
			Text      string `json:"text"`
			Data      string `json:"data"`
			URI       string `json:"uri"`
			Name      string `json:"name"`
			MimeType  string `json:"mimeType"`
			MediaType string `json:"mediaType"`
		} `json:"prompt"`
	}
	if err := json.Unmarshal(m.Params, &p); err != nil {
		s.fail(m.ID, -32602, "invalid params")
		return
	}
	s.smu.Lock()
	sess := s.sessions[p.SessionID]
	if sess != nil && s.cancels[p.SessionID] != nil {
		s.smu.Unlock()
		s.fail(m.ID, -32000, "a prompt is already running in this session")
		return
	}
	ctx, cancel := context.WithCancel(parent)
	if sess != nil {
		s.cancels[p.SessionID] = cancel
	}
	s.smu.Unlock()
	defer cancel()
	if sess == nil {
		s.fail(m.ID, -32602, "unknown session "+p.SessionID)
		return
	}
	defer func() { s.smu.Lock(); delete(s.cancels, p.SessionID); s.smu.Unlock() }()
	text := ""
	addText := func(seg string) {
		if text != "" && seg != "" {
			text += "\n"
		}
		text += seg
	}
	var images []llm.Image
	for _, c := range p.Prompt {
		switch c.Type {
		case "text":
			addText(c.Text)
		case "image":
			mt := c.MimeType
			if mt == "" {
				mt = c.MediaType
			}
			if c.Data != "" {
				images = append(images, llm.Image{MediaType: mt, DataB64: c.Data})
			}
		case "embeddedContext":
			// Passed through as context (issue #68): inline text wins;
			// otherwise fetch the URI through the editor fs sink.
			seg := c.Text
			if seg == "" && c.URI != "" {
				editorSink := sink{s, p.SessionID}
				if content, rerr := editorSink.ReadTextFile(ctx, embeddedContextPath(c.URI)); rerr == nil {
					seg = content
				} else {
					seg = fmt.Sprintf("[embedded context %s unavailable: %v]", c.URI, rerr)
				}
			}
			if seg != "" {
				label := c.URI
				if label == "" {
					label = c.Name
				}
				addText(fmt.Sprintf("[embedded context: %s]\n%s", label, seg))
			}
		case "audio":
			// Via the configured STT provider (issue #68); never silently
			// dropped ? an explicit error beats a missing instruction.
			if c.Data == "" {
				continue
			}
			raw, derr := base64.StdEncoding.DecodeString(c.Data)
			if derr != nil {
				s.fail(m.ID, -32000, "audio prompt block: invalid base64 data")
				return
			}
			mt := c.MimeType
			if mt == "" {
				mt = c.MediaType
			}
			stt, serr := audio.FromEnv(os.Getenv("GIF_STT_PROVIDER"))
			if serr != nil {
				s.fail(m.ID, -32000, fmt.Sprintf("audio prompt blocks unsupported here (no STT provider): %v", serr))
				return
			}
			transcript, terr := stt.Transcribe(ctx, raw, "prompt"+audioExt(mt))
			if terr != nil {
				s.fail(m.ID, -32000, fmt.Sprintf("audio prompt block transcription failed: %v", terr))
				return
			}
			addText("[audio transcript]\n" + transcript)
		}
	}
	stop, err := s.agent.Prompt(ctx, sess, text, images, sink{s, p.SessionID})
	if ctx.Err() != nil && parent.Err() == nil {
		stop, err = "cancelled", nil
	}
	if err != nil {
		s.fail(m.ID, -32000, err.Error())
		return
	}
	s.reply(m.ID, map[string]any{"stopReason": stop})
}

// embeddedContextPath turns an embeddedContext URI into a path for the
// editor fs sink: file:// URIs lose their scheme, anything else passes
// through as-is (the sink/editor resolves it).
func embeddedContextPath(uri string) string {
	if strings.HasPrefix(uri, "file://") {
		p := strings.TrimPrefix(uri, "file://")
		if filepath.IsAbs(p) {
			return p
		}
		return filepath.Clean(p)
	}
	return uri
}

func audioExt(mime string) string {
	switch {
	case strings.Contains(mime, "wav"):
		return ".wav"
	case strings.Contains(mime, "mp3") || strings.Contains(mime, "mpeg"):
		return ".mp3"
	case strings.Contains(mime, "ogg"):
		return ".ogg"
	case strings.Contains(mime, "webm"):
		return ".webm"
	case strings.Contains(mime, "flac"):
		return ".flac"
	}
	return ".wav"
}
