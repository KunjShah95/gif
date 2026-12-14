package main

import (
	"context"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KunjShah95/gif/internal/llm"
	"github.com/KunjShah95/gif/internal/store"
)

// blockingClient blocks its first Complete until release closes; later
// calls return immediately.
type blockingClient struct {
	mu      sync.Mutex
	calls   int
	release chan struct{}
}

func (c *blockingClient) Complete(ctx context.Context, req llm.Request) (llm.Response, error) {
	c.mu.Lock()
	c.calls++
	first := c.calls == 1
	c.mu.Unlock()
	if first {
		select {
		case <-c.release:
		case <-ctx.Done():
			return llm.Response{}, ctx.Err()
		}
	}
	return llm.Response{Text: "done"}, nil
}

func TestRPCLoopPromptAbortAndState(t *testing.T) {
	ws := t.TempDir()
	st, err := store.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	client := &blockingClient{release: make(chan struct{})}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	opts := rpcOptions{root: ws, st: st, client: client, maxTurns: 5}
	loopDone := make(chan error, 1)
	go func() { loopDone <- runRPCLoop(context.Background(), inR, outW, opts) }()

	lines := make(chan string, 64)
	go func() {
		buf := make([]byte, 4096)
		partial := ""
		for {
			n, rerr := outR.Read(buf)
			if n > 0 {
				partial += string(buf[:n])
				for {
					i := strings.Index(partial, "\n")
					if i < 0 {
						break
					}
					lines <- partial[:i]
					partial = partial[i+1:]
				}
			}
			if rerr != nil {
				close(lines)
				return
			}
		}
	}()
	next := func(want string) string {
		t.Helper()
		deadline := time.After(30 * time.Second)
		for {
			select {
			case line, ok := <-lines:
				if !ok {
					t.Fatalf("rpc output closed waiting for %q", want)
				}
				if strings.Contains(line, want) {
					return line
				}
			case <-deadline:
				t.Fatalf("timeout waiting for rpc line containing %q", want)
			}
		}
	}
	write := func(s string) {
		t.Helper()
		if _, err := inW.Write([]byte(s + "\n")); err != nil {
			t.Fatal(err)
		}
	}

	write(`{"id":"s1","type":"get_state"}`)
	if line := next(`"command":"get_state"`); !strings.Contains(line, `"messages":0`) {
		t.Fatalf("initial state: %s", line)
	}

	// Prompt 1 rounds-trips through the blocking client.
	write(`{"id":"p1","type":"prompt","message":"first task"}`)
	close(client.release)
	if line := next(`"command":"prompt"`); !strings.Contains(line, `"stopReason":"end_turn"`) {
		t.Fatalf("prompt response: %s", line)
	}

	// State now holds user+assistant from prompt 1.
	write(`{"id":"s2","type":"get_state"}`)
	if line := next(`"command":"get_state"`); !strings.Contains(line, `"messages":2`) {
		t.Fatalf("state after prompt: %s", line)
	}

	// New session resets history.
	write(`{"id":"n1","type":"new_session"}`)
	if line := next(`"command":"new_session"`); !strings.Contains(line, "rpc-1") {
		t.Fatalf("new_session: %s", line)
	}
	write(`{"id":"s3","type":"get_state"}`)
	if line := next(`"command":"get_state"`); !strings.Contains(line, `"messages":0`) {
		t.Fatalf("state after new_session: %s", line)
	}

	write(`{"id":"x","type":"shutdown"}`)
	_ = next(`"command":"shutdown"`)
	select {
	case err := <-loopDone:
		if err != nil {
			t.Fatalf("rpc loop: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("rpc loop did not exit on shutdown")
	}
	_ = inW.Close()
}
