package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/KunjShah95/gif/internal/llm"
)

func TestCompactionUsesSummarizer(t *testing.T) {
	var gotTranscript string
	opts := Options{MaxContextTokens: 3000, Summarize: func(_ context.Context, transcript string) (string, error) {
		gotTranscript = transcript
		return "## Goal\nfix the parser\n## Next steps\nedit parse.go", nil
	}}
	out := maybeCompact(context.Background(), convo(12), opts, 1)
	summary := out[2].Content
	if !strings.HasPrefix(summary, "[context compacted") || !strings.Contains(summary, "edit parse.go") {
		t.Fatalf("LLM summary not used:\n%s", summary)
	}
	if !strings.Contains(summary, "never touch vendor/") {
		t.Fatalf("ledger must still be appended:\n%s", summary)
	}
	if !strings.Contains(gotTranscript, "reading file 0") {
		t.Fatalf("summarizer must see the removed messages: %.200s", gotTranscript)
	}
}

func TestCompactionSummarizerFailureFallsBack(t *testing.T) {
	opts := Options{MaxContextTokens: 3000, Summarize: func(context.Context, string) (string, error) {
		return "", errors.New("boom")
	}}
	out := maybeCompact(context.Background(), convo(12), opts, 1)
	if !strings.Contains(out[2].Content, "Tool results so far") {
		t.Fatalf("deterministic fallback expected:\n%s", out[2].Content)
	}
}

func TestCompactionTailStartsAtTurnBoundary(t *testing.T) {
	msgs := []llm.Message{{Role: "user", Content: "task"}, {Role: "assistant", Content: "ok"}}
	for i := 0; i < 20; i++ {
		msgs = append(msgs,
			llm.Message{Role: "assistant", Content: "calling", ToolCalls: []llm.ToolCall{{ID: "a", Name: "read_file"}, {ID: "b", Name: "read_file"}, {ID: "c", Name: "read_file"}}},
			llm.Message{Role: "tool", ToolCallID: "a", Content: strings.Repeat("x ", 400)},
			llm.Message{Role: "tool", ToolCallID: "b", Content: strings.Repeat("y ", 400)},
			llm.Message{Role: "tool", ToolCallID: "c", Content: strings.Repeat("z ", 400)},
		)
	}
	out := maybeCompact(context.Background(), msgs, Options{MaxContextTokens: 3000}, 1)
	if len(out) >= len(msgs) {
		t.Fatal("expected compaction")
	}
	if out[3].Role == "tool" {
		t.Fatalf("kept tail must not start with an orphaned tool result: %+v", out[3])
	}
}

func TestLLMSummarizerPrompt(t *testing.T) {
	f := &recordClient{text: "## Goal\nx"}
	s := LLMSummarizer(f)
	got, err := s(context.Background(), "user: do x")
	if err != nil || got != "## Goal\nx" {
		t.Fatalf("got %q %v", got, err)
	}
	if !strings.Contains(f.req.System, "Next steps") || len(f.req.Tools) != 0 {
		t.Fatalf("summary request malformed: %+v", f.req)
	}
	if _, err := LLMSummarizer(&recordClient{text: "  "})(context.Background(), "x"); err == nil {
		t.Fatal("empty summary must be an error (fallback)")
	}
}

type recordClient struct {
	text string
	req  llm.Request
}

func (c *recordClient) Complete(_ context.Context, req llm.Request) (llm.Response, error) {
	c.req = req
	return llm.Response{Text: c.text}, nil
}

func TestSystemOverrideReplacesPreamble(t *testing.T) {
	c := &recordClient{text: "done"}
	_, _ = RunWithOptions(context.Background(), c, "task", Budget{MaxTurns: 1}, Options{SystemOverride: "CUSTOM PROMPT", SystemAppend: "extra"})
	if !strings.HasPrefix(c.req.System, "CUSTOM PROMPT") || strings.Contains(c.req.System, "You are GIF") || !strings.Contains(c.req.System, "extra") {
		t.Fatalf("system = %q", c.req.System)
	}
}

func TestUserInboxSteersRun(t *testing.T) {
	c := &recordClient{text: "ok"}
	sent := false
	_, _ = RunWithOptions(context.Background(), c, "task", Budget{MaxTurns: 1}, Options{UserInbox: func() []string {
		if sent {
			return nil
		}
		sent = true
		return []string{"use the v2 API"}
	}})
	last := c.req.Messages[len(c.req.Messages)-1]
	if last.Role != "user" || !strings.Contains(last.Content, "Message from the user") || !strings.Contains(last.Content, "use the v2 API") {
		t.Fatalf("steer not delivered: %+v", c.req.Messages)
	}
}

func TestImageToolResultAttachedAndReadFileNotCut(t *testing.T) {
	big := strings.Repeat("a", 20000)
	f := &scriptClient{script: []llm.Response{
		{ToolCalls: []llm.ToolCall{{ID: "1", Name: "read_file", Args: []byte(`{"path":"p.png"}`)}, {ID: "2", Name: "read_file", Args: []byte(`{"path":"big"}`)}}},
		{Text: "done"},
	}}
	var got []llm.Message
	tool := func(_ context.Context, c llm.ToolCall) (string, error) {
		if strings.Contains(string(c.Args), "png") {
			return llm.EncodeImageResult("[image p.png attached]", llm.Image{MediaType: "image/png", DataB64: strings.Repeat("Q", 30000)}), nil
		}
		return big, nil
	}
	_, _ = RunWithOptions(context.Background(), f, "t", Budget{MaxTurns: 3}, Options{Tool: tool, OnEvent: func(string, map[string]any) {}, History: nil})
	got = f.last
	var img, txt *llm.Message
	for i := range got {
		if got[i].ToolCallID == "1" {
			img = &got[i]
		}
		if got[i].ToolCallID == "2" {
			txt = &got[i]
		}
	}
	if img == nil || len(img.Images) != 1 || len(img.Images[0].DataB64) != 30000 || img.Content != "[image p.png attached]" {
		t.Fatalf("image result not attached intact: %+v", img)
	}
	if txt == nil || len(txt.Content) != 20000 {
		t.Fatalf("read_file output must not be cut at 10000: %d", len(txt.Content))
	}
}

type scriptClient struct {
	script []llm.Response
	last   []llm.Message
}

func (c *scriptClient) Complete(_ context.Context, req llm.Request) (llm.Response, error) {
	c.last = req.Messages
	if len(c.script) == 0 {
		return llm.Response{Text: "done"}, nil
	}
	r := c.script[0]
	c.script = c.script[1:]
	return r, nil
}

func TestForceCompactIsOneShot(t *testing.T) {
	var hist []llm.Message
	for i := 0; i < 10; i++ {
		hist = append(hist, llm.Message{Role: "user", Content: fmt.Sprintf("q%d", i)}, llm.Message{Role: "assistant", Content: fmt.Sprintf("a%d", i)})
	}
	calls := 0
	c := &scriptClient{script: []llm.Response{
		{ToolCalls: []llm.ToolCall{{ID: "1", Name: "read_file", Args: []byte(`{}`)}}},
		{ToolCalls: []llm.ToolCall{{ID: "2", Name: "read_file", Args: []byte(`{}`)}}},
		{Text: "done"},
	}}
	_, _ = RunWithOptions(context.Background(), c, "task", Budget{MaxTurns: 3}, Options{
		History: hist, ForceCompact: true, MaxContextTokens: 1_000_000,
		Tool:      func(context.Context, llm.ToolCall) (string, error) { return "ok", nil },
		Summarize: func(context.Context, string) (string, error) { calls++; return "## Goal\nx", nil },
	})
	if calls != 1 {
		t.Fatalf("forced compaction must summarize exactly once, got %d", calls)
	}
	if len(c.last) > 14 {
		t.Fatalf("history not compacted: %d msgs", len(c.last))
	}
}
