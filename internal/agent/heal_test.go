package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/KunjShah95/gif/internal/llm"
)

type healEvent struct {
	kind   string
	pushed map[string]any
}

func collectHealEvents() (func(string, map[string]any), *[]healEvent) {
	var evs []healEvent
	return func(kind string, p map[string]any) { evs = append(evs, healEvent{kind, p}) }, &evs
}

func healActions(evs []healEvent) []string {
	var out []string
	for _, e := range evs {
		if e.kind == "heal" {
			if a, _ := e.pushed["action"].(string); a != "" {
				out = append(out, a)
			}
		}
	}
	return out
}

func hasAction(evs []healEvent, want string) bool {
	for _, a := range healActions(evs) {
		if a == want {
			return true
		}
	}
	return false
}

// (a) A task failing the checker repeatedly recovers via a critic-revised
// attempt within the reflection bound (issue #77).
func TestCriticTurnRecoversCheckerFailure(t *testing.T) {
	checks := 0
	verify := func(context.Context) bool {
		checks++
		return checks >= 3 // fail, fail, then pass after the critic turn
	}
	client := &llm.Fake{Script: []llm.Response{
		{Text: "first attempt"},                   // checker fail 1
		{Text: "second attempt, same idea"},       // checker fail 2 -> critic
		{Text: "fixed with the revised approach"}, // checker passes
	}}
	reflect := &llm.Fake{Script: []llm.Response{{Text: "revise the parser to handle empty input"}}}
	onEvent, evs := collectHealEvents()
	res, err := RunWithOptions(context.Background(), client, "fix it", Budget{MaxTurns: 6}, Options{
		OnEvent: onEvent, Verify: verify, ReflectClient: reflect,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != StatusDone {
		t.Fatalf("expected recovery via critic turn, got %+v checks=%d", res, checks)
	}
	if !hasAction(*evs, "critic_reflect") || !hasAction(*evs, "critic_advice") {
		t.Fatalf("expected critic_reflect+critic_advice events, got %v", healActions(*evs))
	}
}

// Critic calls go to ReflectClient when configured (per-role routing).
func TestCriticTurnUsesReflectClient(t *testing.T) {
	checks := 0
	verify := func(context.Context) bool { checks++; return checks >= 3 }
	main := &llm.Fake{Script: []llm.Response{{Text: "a1"}, {Text: "a2"}, {Text: "done"}}}
	reflect := &recClientForTest{resp: llm.Response{Text: "try the other file"}}
	onEvent, evs := collectHealEvents()
	res, err := RunWithOptions(context.Background(), main, "fix it", Budget{MaxTurns: 6}, Options{
		OnEvent: onEvent, Verify: verify, ReflectClient: reflect,
	})
	if err != nil || res.Status != StatusDone {
		t.Fatalf("%v %+v", err, res)
	}
	if reflect.calls != 1 {
		t.Fatalf("critic must hit the reflect client once, got %d", reflect.calls)
	}
	if main.Calls() != 3 {
		t.Fatalf("main client must take the 3 coding turns, got %d calls", main.Calls())
	}
	if !hasAction(*evs, "critic_reflect") {
		t.Fatalf("missing critic event: %v", healActions(*evs))
	}
}

type recClientForTest struct {
	resp  llm.Response
	calls int
}

func (c *recClientForTest) Complete(_ context.Context, _ llm.Request) (llm.Response, error) {
	c.calls++
	return c.resp, nil
}

// (b) Different-but-useless calls (different args, identical results) are
// stall-detected where loop-block alone does not fire (issue #77).
func TestStallDetectedOnUselessVariation(t *testing.T) {
	var script []llm.Response
	for i := 0; i < 5; i++ {
		script = append(script, llm.Response{ToolCalls: []llm.ToolCall{{
			Name: "read_file",
			Args: []byte(`{"path":"file` + string(rune('a'+i)) + `.txt"}`),
		}}})
	}
	script = append(script, llm.Response{Text: "giving up"})
	client := &llm.Fake{Script: script}
	tool := func(context.Context, llm.ToolCall) (string, error) { return "identical contents", nil }
	onEvent, evs := collectHealEvents()
	_, err := RunWithOptions(context.Background(), client, "explore", Budget{MaxTurns: 10}, Options{
		OnEvent: onEvent, Tool: tool,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !hasAction(*evs, "stall_detected") {
		t.Fatalf("expected stall_detected, got actions %v", healActions(*evs))
	}
	if hasAction(*evs, "loop_blocked") || hasAction(*evs, "loop_blocked_set") {
		t.Fatalf("loop-block must not be what fires here: %v", healActions(*evs))
	}
}

// (c) The ablation switch disables critic + stall entirely.
func TestHealReflectAblationDisablesCriticAndStall(t *testing.T) {
	checks := 0
	verify := func(context.Context) bool { checks++; return false }
	client := &llm.Fake{Script: []llm.Response{{Text: "a"}, {Text: "b"}, {Text: "c"}, {Text: "d"}}}
	onEvent, evs := collectHealEvents()
	_, err := RunWithOptions(context.Background(), client, "fix it", Budget{MaxTurns: 4}, Options{
		OnEvent: onEvent, Verify: verify, NoHealReflect: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if hasAction(*evs, "critic_reflect") || hasAction(*evs, "stall_detected") {
		t.Fatalf("ablated heal must not fire critic/stall: %v", healActions(*evs))
	}
}

// (d) Plan mode re-plans the remaining steps after a failure instead of an
// immediate partial (bounded by MaxReplans).
func TestRunPlanReplansAfterFailure(t *testing.T) {
	planner := &llm.Fake{Script: []llm.Response{
		{Text: `["step one", "step two", "step three"]`},
		{Text: `["step two revised", "step three"]`},
	}}
	var ran []string
	exec := func(_ context.Context, brief string, idx int) (Result, error) {
		ran = append(ran, brief)
		if strings.Contains(brief, "step two") && !strings.Contains(brief, "revised") {
			return Result{Status: StatusPartial, Turns: 1, Note: "tests still fail"}, nil
		}
		return Result{Status: StatusDone, Turns: 1, Final: "ok"}, nil
	}
	var events []string
	out, err := RunPlanOpts(context.Background(), planner, "big task", exec, PlanOptions{MaxReplans: 2}, func(kind string, p map[string]any) {
		if kind == "plan_replan" {
			events = append(events, kind)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Status != StatusDone {
		t.Fatalf("re-planned run must complete, got %+v ran=%v", out, ran)
	}
	if len(events) != 1 {
		t.Fatalf("expected exactly one plan_replan event, got %v", events)
	}
	joined := strings.Join(ran, "\n")
	if !strings.Contains(joined, "revised") {
		t.Fatalf("revised step never executed:\n%s", joined)
	}
}
