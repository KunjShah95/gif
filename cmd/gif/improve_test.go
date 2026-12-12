package main

import (
	"fmt"
	"testing"
)

func TestTallyRepeatsCountsEveryTrial(t *testing.T) {
	r := func(pass bool, turns int) evalResult {
		return evalResult{Pass: pass, Turns: turns, TokensIn: 10, TokensOut: 5}
	}
	runs := map[string][]evalResult{
		"stable":  {r(true, 1), r(true, 1)},
		"flaky":   {r(true, 2), r(false, 3)},
		"broken":  {r(false, 4), r(false, 4)},
		"skipped": {{Skip: "no sandbox"}},
	}
	sc, fails, flaky := tallyRepeats(
		[]string{"stable", "flaky", "broken", "skipped"}, runs,
		func(r evalResult) string { return fmt.Sprintf("turns=%d", r.Turns) },
	)
	// Stable 2/2, flaky 1/2, broken 0/2: the half-passing card is half a pass.
	if sc.Total != 6 || sc.Passed != 3 {
		t.Fatalf("score = %+v, want 3/6", sc)
	}
	if sc.Turns != 15 {
		t.Fatalf("turns = %d, want 15 (all trials counted)", sc.Turns)
	}
	if len(fails) != 2 || fails[0].ID != "flaky" || fails[1].ID != "broken" {
		t.Fatalf("failures = %+v (order must follow the suite)", fails)
	}
	if fails[0].Note != "turns=3" {
		t.Fatalf("failure note should describe the last failing run: %q", fails[0].Note)
	}
	if len(flaky) != 1 || flaky[0] != "flaky" {
		t.Fatalf("flaky = %v", flaky)
	}
}

func TestTallyRepeatsSingleRun(t *testing.T) {
	runs := map[string][]evalResult{
		"a": {{Pass: true}},
		"b": {{Pass: false}},
	}
	sc, fails, flaky := tallyRepeats([]string{"a", "b"}, runs, func(evalResult) string { return "" })
	if sc.Total != 2 || sc.Passed != 1 || len(fails) != 1 || len(flaky) != 0 {
		t.Fatalf("%+v %+v %v", sc, fails, flaky)
	}
}
