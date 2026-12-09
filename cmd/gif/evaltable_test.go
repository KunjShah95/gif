package main

import (
	"strings"
	"testing"
)

func TestRenderTableLabelsModesAndNullResults(t *testing.T) {
	mk := func(ablate string, fake bool, pass int) evalReport {
		r := evalReport{Ablate: ablate, Fake: fake, Model: "m"}
		for i := 0; i < 4; i++ {
			r.Results = append(r.Results, evalResult{ID: "t", Pass: i < pass, Turns: 2, TokensIn: 100, TokensOut: 10, Tau: 150, CostUSD: 0.01})
		}
		r.Results = append(r.Results, evalResult{ID: "skipped", Skip: "no sandbox"})
		return r
	}
	tbl := renderTable([]evalReport{mk("heal", true, 4), mk("", true, 4), mk("", false, 4), mk("heal", false, 2)})
	for _, want := range []string{"| scripted | baseline | 4/4 |", "| scripted | −heal | 4/4 |", "0 (null)", "| real: m | −heal | 2/4 |", "-2", "$0.0100"} {
		if !strings.Contains(tbl, want) {
			t.Fatalf("missing %q in\n%s", want, tbl)
		}
	}
	if strings.Contains(tbl, "5") && strings.Contains(tbl, "/5") {
		t.Fatalf("skipped cards must not count as tasks:\n%s", tbl)
	}
	if strings.Index(tbl, "| baseline") > strings.Index(tbl, "−heal") {
		t.Fatal("baseline must come first within a mode")
	}
}
