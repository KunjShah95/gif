// Package acp serves GIF to editors over a subset of the Agent Client Protocol
// (https://agentclientprotocol.com): newline-delimited JSON-RPC 2.0 on
// stdin/stdout. An editor starts `gif acp`, creates a session, sends prompts,
// receives streamed updates (message chunks, tool calls with diffs) and
// answers permission requests.
//
// Implemented methods: initialize, session/new, session/prompt,
// session/cancel (notification). Agent→client: session/update (notification)
// and session/request_permission (request). Anything else returns
// -32601. This is a subset written from the protocol description and
// exercised by a scripted reference client; it has not been run against a
// real editor.
package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
)

const ProtocolVersion = 1

// Session is one editor conversation.
type Session struct {
	ID  string
	Cwd string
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
}

// Agent runs prompts. Implementations keep their own per-session state keyed
// by Session.ID.
type Agent interface {
	NewSession(ctx context.Context, cwd string) (*Session, error)
	// Prompt runs one turn. stop is an ACP stopReason: end_turn, cancelled,
	// max_turn_requests or refusal.
	Prompt(ctx context.Context, s *Session, text string, sink Sink) (stop string, err error)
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
		s.reply(m.ID, map[string]any{
			"protocolVersion":   ProtocolVersion,
			"agentCapabilities": map[string]any{"loadSession": false, "promptCapabilities": map[string]any{"image": false, "audio": false, "embeddedContext": false}},
			"agentInfo":         map[string]any{"name": "gif", "title": "GIF", "version": s.version},
			"authMethods":       []any{},
		})
	case "session/new":
		var p struct {
			Cwd string `json:"cwd"`
		}
		_ = json.Unmarshal(m.Params, &p)
		sess, err := s.agent.NewSession(ctx, p.Cwd)
		if err != nil {
			s.fail(m.ID, -32000, err.Error())
			return
		}
		s.smu.Lock()
		s.sessions[sess.ID] = sess
		s.smu.Unlock()
		s.reply(m.ID, map[string]any{"sessionId": sess.ID})
	default:
		if len(m.ID) > 0 {
			s.fail(m.ID, -32601, "method not found: "+m.Method)
		}
	}
}

type sink struct {
	s   *Server
	sid string
}

func (k sink) Update(update map[string]any) {
	k.s.notify("session/update", map[string]any{"sessionId": k.sid, "update": update})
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
			Type string `json:"type"`
			Text string `json:"text"`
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
	for _, c := range p.Prompt {
		if c.Type == "text" {
			if text != "" {
				text += "\n"
			}
			text += c.Text
		}
	}
	stop, err := s.agent.Prompt(ctx, sess, text, sink{s, p.SessionID})
	if ctx.Err() != nil && parent.Err() == nil {
		stop, err = "cancelled", nil
	}
	if err != nil {
		s.fail(m.ID, -32000, err.Error())
		return
	}
	s.reply(m.ID, map[string]any{"stopReason": stop})
}
