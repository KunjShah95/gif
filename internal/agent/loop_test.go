package agent

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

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
		// Distinct detail per call: an identical SAW now triggers the stall
		// exit (doc 34) before the budget, which has its own tests below.
		VerifyDetail: func(context.Context) (bool, string) { calls++; return false, fmt.Sprintf("compile boom %d", calls) },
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

// parallelTurnScript drives one turn with n tool calls, then a verified stop.
func parallelTurnScript(n int) []llm.Response {
	calls := make([]llm.ToolCall, n)
	for i := range calls {
		calls[i] = llm.ToolCall{Name: fmt.Sprintf("read_%d", i), Args: []byte(fmt.Sprintf(`{"i":%d}`, i))}
	}
	return []llm.Response{{ToolCalls: calls}, {Text: "done"}}
}

func TestParallelReadOnlyToolsRunConcurrently(t *testing.T) {
	var cur, peak int32
	tool := func(_ context.Context, call llm.ToolCall) (string, error) {
		n := atomic.AddInt32(&cur, 1)
		for {
			p := atomic.LoadInt32(&peak)
			if n <= p || atomic.CompareAndSwapInt32(&peak, p, n) {
				break
			}
		}
		time.Sleep(40 * time.Millisecond)
		atomic.AddInt32(&cur, -1)
		return "out:" + call.Name, nil
	}
	var toolOrder []string
	res, _ := RunWithOptions(context.Background(), &llm.Fake{Script: parallelTurnScript(4)}, "task", Budget{MaxTurns: 3}, Options{
		Tool:         tool,
		Verify:       func(context.Context) bool { return true },
		ParallelSafe: func(llm.ToolCall) bool { return true },
		OnEvent: func(kind string, p map[string]any) {
			if kind == "tool" {
				name, _ := p["tool"].(string)
				result, _ := p["result"].(string)
				if result != "out:"+name {
					t.Errorf("tool %s got result %q (results crossed between calls)", name, result)
				}
				toolOrder = append(toolOrder, name)
			}
		},
	})
	if res.Status != StatusDone {
		t.Fatalf("res=%+v want done", res)
	}
	if got := atomic.LoadInt32(&peak); got < 2 {
		t.Fatalf("peak concurrency = %d, want >= 2 (calls did not overlap)", got)
	}
	// Results must be recorded in the model's original call order.
	want := []string{"read_0", "read_1", "read_2", "read_3"}
	if strings.Join(toolOrder, ",") != strings.Join(want, ",") {
		t.Fatalf("tool order = %v, want %v", toolOrder, want)
	}
}

func TestSequentialWhenParallelNotAllowed(t *testing.T) {
	var cur, peak int32
	tool := func(context.Context, llm.ToolCall) (string, error) {
		n := atomic.AddInt32(&cur, 1)
		if n > atomic.LoadInt32(&peak) {
			atomic.StoreInt32(&peak, n)
		}
		time.Sleep(10 * time.Millisecond)
		atomic.AddInt32(&cur, -1)
		return "ok", nil
	}
	_, _ = RunWithOptions(context.Background(), &llm.Fake{Script: parallelTurnScript(3)}, "task", Budget{MaxTurns: 3}, Options{
		Tool:   tool,
		Verify: func(context.Context) bool { return true },
		// ParallelSafe nil: strict sequential execution.
	})
	if got := atomic.LoadInt32(&peak); got != 1 {
		t.Fatalf("peak concurrency = %d, want 1 without ParallelSafe", got)
	}
}

func TestOneUnsafeCallKeepsTurnSequential(t *testing.T) {
	var cur, peak int32
	tool := func(context.Context, llm.ToolCall) (string, error) {
		n := atomic.AddInt32(&cur, 1)
		if n > atomic.LoadInt32(&peak) {
			atomic.StoreInt32(&peak, n)
		}
		time.Sleep(10 * time.Millisecond)
		atomic.AddInt32(&cur, -1)
		return "ok", nil
	}
	_, _ = RunWithOptions(context.Background(), &llm.Fake{Script: parallelTurnScript(3)}, "task", Budget{MaxTurns: 3}, Options{
		Tool:         tool,
		Verify:       func(context.Context) bool { return true },
		ParallelSafe: func(c llm.ToolCall) bool { return c.Name != "read_1" },
	})
	if got := atomic.LoadInt32(&peak); got != 1 {
		t.Fatalf("peak concurrency = %d, want 1 when any call is unsafe", got)
	}
}

func TestParallelPreservesToolEventOrder(t *testing.T) {
	var mu sync.Mutex
	var order []string
	_, _ = RunWithOptions(context.Background(), &llm.Fake{Script: parallelTurnScript(3)}, "task", Budget{MaxTurns: 3}, Options{
		Tool: func(_ context.Context, c llm.ToolCall) (string, error) {
			// Later calls finish sooner; order must still follow the request.
			time.Sleep(time.Duration(30-len(c.Name)) * time.Millisecond)
			return c.Name, nil
		},
		Verify:       func(context.Context) bool { return true },
		ParallelSafe: func(llm.ToolCall) bool { return true },
		OnEvent: func(kind string, p map[string]any) {
			if kind == "tool" {
				mu.Lock()
				order = append(order, p["tool"].(string))
				mu.Unlock()
			}
		},
	})
	if strings.Join(order, ",") != "read_0,read_1,read_2" {
		t.Fatalf("event order = %v, want request order", order)
	}
}

// --- doc 34: structured checker feedback + same-SAW stall exit ---

type captureClient struct{ reqs []llm.Request }

func (c *captureClient) Complete(_ context.Context, req llm.Request) (llm.Response, error) {
	cp := req
	cp.Messages = append([]llm.Message{}, req.Messages...)
	c.reqs = append(c.reqs, cp)
	return llm.Response{Text: "attempt"}, nil
}

func TestCheckerFeedbackIsStructuredExpectedSawDeadEnds(t *testing.T) {
	details := []string{
		"FAIL: TestAdd got 0 want 1\nsecond line of first failure",
		"FAIL: TestSub got 9 want 7\nsecond line of second failure",
	}
	calls := 0
	client := &captureClient{}
	res, _ := RunWithOptions(context.Background(), client, "fix it", Budget{MaxTurns: 3}, Options{
		DoneWhen:      []string{"checker exits 0: go test ./..."},
		NoHealReflect: true, // a non-Fake client would otherwise earn a critic request
		VerifyDetail: func(context.Context) (bool, string) {
			calls++
			if calls <= len(details) {
				return false, details[calls-1]
			}
			return true, ""
		},
	})
	if res.Status != StatusDone {
		t.Fatalf("res=%+v want done on third check", res)
	}
	if len(client.reqs) != 3 {
		t.Fatalf("captured %d requests, want 3", len(client.reqs))
	}
	// Turn 2's request carries the first feedback; turn 3's carries the
	// second feedback WITH the first failure named as a dead end.
	second := client.reqs[2].Messages[len(client.reqs[2].Messages)-1].Content
	for _, want := range []string{
		"EXPECTED: checker exits 0: go test ./...",
		"SAW: FAIL: TestSub got 9 want 7",
		"DEAD ENDS (already tried, do not repeat): FAIL: TestAdd got 0 want 1",
		"checker output:",
		"second line of second failure",
	} {
		if !strings.Contains(second, want) {
			t.Fatalf("turn-3 feedback missing %q:\n%s", want, second)
		}
	}
}

func TestStallExitOnSameCheckerOutputTwice(t *testing.T) {
	// Whitespace variation between identical failures must not disguise the
	// repeat: normalisation collapses it.
	details := []string{"FAIL:  x\n  got 0", "FAIL: x got 0"}
	calls := 0
	onEvent, evs := collectHealEvents()
	res, _ := RunWithOptions(context.Background(), &llm.Fake{Script: []llm.Response{{Text: "done"}}}, "task", Budget{MaxTurns: 10}, Options{
		OnEvent:  onEvent,
		DoneWhen: []string{"checker exits 0: go test ./..."},
		VerifyDetail: func(context.Context) (bool, string) {
			d := details[min(calls, len(details)-1)]
			calls++
			return false, d
		},
	})
	if res.Status != StatusPartial || res.Turns != 2 {
		t.Fatalf("res=%+v want stall-exit partial at turn 2", res)
	}
	if !strings.Contains(res.Note, "stalled") || !strings.Contains(res.Note, "EXPECTED:") || !strings.Contains(res.Note, "SAW:") {
		t.Fatalf("note missing escalation fields: %q", res.Note)
	}
	if !hasAction(*evs, "stall_exit") {
		t.Fatalf("missing stall_exit heal event: %v", healActions(*evs))
	}
}

func TestStallExitOnOscillationABA(t *testing.T) {
	seq := []string{"boom A", "boom B", "boom A"}
	calls := 0
	res, _ := RunWithOptions(context.Background(), &llm.Fake{Script: []llm.Response{{Text: "trying"}}}, "task", Budget{MaxTurns: 10}, Options{
		VerifyDetail: func(context.Context) (bool, string) {
			d := seq[min(calls, len(seq)-1)]
			calls++
			return false, d
		},
	})
	if res.Status != StatusPartial || res.Turns != 3 || !strings.Contains(res.Note, "boom A") {
		t.Fatalf("res=%+v want A-B-A stall exit at turn 3 naming boom A", res)
	}
}

func TestNoStallExitRunsToBudget(t *testing.T) {
	res, _ := RunWithOptions(context.Background(), &llm.Fake{Script: []llm.Response{{Text: "again"}}}, "task", Budget{MaxTurns: 4}, Options{
		NoStallExit:  true,
		VerifyDetail: func(context.Context) (bool, string) { return false, "same boom" },
	})
	if res.Status != StatusPartial || res.Turns != 4 || !strings.Contains(res.Note, "turn budget exhausted") {
		t.Fatalf("res=%+v want budget-exhausted partial at turn 4", res)
	}
}
