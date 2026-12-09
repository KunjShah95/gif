package agent

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/KunjShah95/gif/internal/llm"
)

func TestVerifiedStop(t *testing.T) {
	fake := &llm.Fake{Script: []llm.Response{{Text: "done"}}}
	res, err := Run(context.Background(), fake, "task", Budget{MaxTurns: 5},
		func(context.Context) bool { return true }, nil)
	if err != nil || res.Status != StatusDone {
		t.Fatalf("got %+v err=%v, want done", res, err)
	}
}

func TestUnverifiedClaimDoesNotStop(t *testing.T) {
	fake := &llm.Fake{Script: []llm.Response{{Text: "all done!"}}}
	res, _ := Run(context.Background(), fake, "task", Budget{MaxTurns: 3},
		func(context.Context) bool { return false }, nil)
	if res.Status != StatusPartial {
		t.Fatalf("got %+v, want partial (model claim is not a stop condition)", res)
	}
}

func TestVerifyDetailCalledEachUnverifiedTurn(t *testing.T) {
	calls := 0
	fake := &llm.Fake{Script: []llm.Response{{Text: "done"}}}
	res, _ := RunWithOptions(context.Background(), fake, "task", Budget{MaxTurns: 3}, Options{
		VerifyDetail: func(context.Context) (bool, string) { calls++; return false, "compile boom" },
	})
	if res.Status != StatusPartial || calls != 3 {
		t.Fatalf("res=%+v detailCalls=%d want partial/3", res, calls)
	}
}

func TestLoopEscalationBlocksRepeatedCall(t *testing.T) {
	execs := 0
	fake := &llm.Fake{Script: []llm.Response{{ToolCalls: []llm.ToolCall{{Name: "read_file", Args: []byte(`{"path":"add.go"}`)}}}}}
	tool := func(context.Context, llm.ToolCall) (string, error) { execs++; return "contents", nil }
	heals := 0
	res, _ := RunWithOptions(context.Background(), fake, "task", Budget{MaxTurns: 5}, Options{
		Tool: tool,
		OnEvent: func(kind string, p map[string]any) {
			if kind == "heal" {
				heals++
			}
		},
	})
	// t1 executes, t2 warned, t3 blocked-set, t4/t5 blocked: exactly 1 exec.
	if execs != 1 {
		t.Fatalf("tool execs=%d want 1 (loop escalation failed), res=%+v heals=%d", execs, res, heals)
	}
	if heals == 0 {
		t.Fatal("expected heal events")
	}
}

func TestCheckAfterTurnsStopsLoopingSuccess(t *testing.T) {
	// Model keeps calling tools forever, but the checker passes after turn 1:
	// the run must stop DONE immediately (live-verified need, doc 15).
	fake := &llm.Fake{Script: []llm.Response{{ToolCalls: []llm.ToolCall{{Name: "write_file", Args: []byte(`{"path":"x"}`)}}}}}
	res, _ := RunWithOptions(context.Background(), fake, "task", Budget{MaxTurns: 5}, Options{
		Tool:            func(context.Context, llm.ToolCall) (string, error) { return "ok", nil },
		Verify:          func(context.Context) bool { return true },
		CheckAfterTurns: true,
	})
	if res.Status != StatusDone || res.Turns != 1 {
		t.Fatalf("res=%+v want done at turn 1", res)
	}
}

type flakyClient struct {
	fails int
	calls int
}

func (f *flakyClient) Complete(context.Context, llm.Request) (llm.Response, error) {
	f.calls++
	if f.calls <= f.fails {
		return llm.Response{}, fmt.Errorf("429 too many requests")
	}
	return llm.Response{Text: "ok"}, nil
}

func TestTransientLLMRetrySucceeds(t *testing.T) {
	c := &flakyClient{fails: 2}
	res, _ := Run(context.Background(), c, "task", Budget{MaxTurns: 3},
		func(context.Context) bool { return true }, nil)
	if res.Status != StatusDone || c.calls != 3 {
		t.Fatalf("res=%+v calls=%d want done/3", res, c.calls)
	}
}

func TestEmptyResponseGuard(t *testing.T) {
	fake := &llm.Fake{Script: []llm.Response{{Text: ""}}}
	res, _ := RunWithOptions(context.Background(), fake, "task", Budget{MaxTurns: 10}, Options{
		Verify: func(context.Context) bool { return false },
	})
	if res.Status != StatusPartial || res.Turns != 3 || !strings.Contains(res.Note, "empty") {
		t.Fatalf("res=%+v want partial at turn 3 with empty note", res)
	}
}

func TestCompactionFiresOnLargeHistory(t *testing.T) {
	var script []llm.Response
	for i := 0; i < 12; i++ {
		script = append(script, llm.Response{ToolCalls: []llm.ToolCall{{
			Name: "read_file", Args: []byte(fmt.Sprintf(`{"path":"f%d.go"}`, i)),
		}}})
	}
	compactions := 0
	res, _ := RunWithOptions(context.Background(), &llm.Fake{Script: script}, "task", Budget{MaxTurns: 12}, Options{
		MaxContextTokens: 200,
		Tool: func(context.Context, llm.ToolCall) (string, error) {
			return strings.Repeat("x", 5000), nil
		},
		OnEvent: func(kind string, p map[string]any) {
			if kind == "heal" && p["action"] == "compaction" {
				compactions++
			}
		},
	})
	if compactions < 1 {
		t.Fatalf("expected >=1 compaction, res=%+v", res)
	}
}

func TestBudgetCeilingIsGracefulPartial(t *testing.T) {
	fake := &llm.Fake{Script: []llm.Response{{ToolCalls: []llm.ToolCall{{Name: "noop"}}}}}
	res, _ := Run(context.Background(), fake, "task", Budget{MaxTurns: 2}, nil, nil)
	if res.Status != StatusPartial || res.Turns != 2 {
		t.Fatalf("got %+v, want partial at turn 2", res)
	}
}

func TestPruneOldToolOutputs(t *testing.T) {
	big := strings.Repeat("x", 40000) // ~10k tokens each
	msgs := []llm.Message{
		{Role: "user", Content: "task"},
		{Role: "tool", Content: "first\n" + big},
		{Role: "assistant", Content: "thinking"},
		{Role: "tool", Content: "second\n" + big},
		{Role: "tool", Content: "third\n" + big},
	}
	var events []string
	opts := Options{PruneProtectTokens: 5000, OnEvent: func(kind string, p map[string]any) {
		if a, _ := p["action"].(string); kind == "heal" {
			events = append(events, a)
		}
	}}
	out := pruneOldToolOutputs(msgs, opts, 3)
	if strings.HasPrefix(out[4].Content, prunedMarker) {
		t.Fatal("most recent tool output must stay verbatim")
	}
	if !strings.HasPrefix(out[1].Content, prunedMarker+"first") || !strings.HasPrefix(out[3].Content, prunedMarker+"second") {
		t.Fatalf("older tool outputs should be stubbed: %q / %q", out[1].Content[:40], out[3].Content[:40])
	}
	if out[0].Content != "task" || out[2].Content != "thinking" {
		t.Fatal("non-tool messages must be untouched")
	}
	if msgs[1].Content == out[1].Content {
		t.Fatal("input slice must not be mutated")
	}
	if len(events) != 1 || events[0] != "prune" {
		t.Fatalf("expected one prune heal event, got %v", events)
	}
	// Idempotent and disableable.
	if again := pruneOldToolOutputs(out, opts, 4); len(events) != 1 || again[1].Content != out[1].Content {
		t.Fatal("second pass must be a no-op")
	}
	if off := pruneOldToolOutputs(msgs, Options{NoPrune: true}, 3); off[1].Content != msgs[1].Content {
		t.Fatal("NoPrune must disable pruning")
	}
	// Small histories are left alone (below minPruneSavings).
	small := []llm.Message{{Role: "tool", Content: "a"}, {Role: "tool", Content: "b"}}
	if got := pruneOldToolOutputs(small, Options{PruneProtectTokens: 1}, 1); got[0].Content != "a" {
		t.Fatal("tiny savings must not trigger pruning")
	}
}
