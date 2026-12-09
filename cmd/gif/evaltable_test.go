package main

import (
	"context"
	"fmt"
	"github.com/KunjShah95/gif/internal/guard"
	"github.com/KunjShah95/gif/internal/store"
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

func rep(ablate string, pass, total int) evalReport {
	r := evalReport{Ablate: ablate, Model: "m", Total: total}
	for i := 0; i < total; i++ {
		r.Results = append(r.Results, evalResult{ID: fmt.Sprint(i), Pass: i < pass, CachedIn: 10})
	}
	r.Passed = pass
	return r
}

func TestWilsonInterval(t *testing.T) {
	lo, hi := wilson(8, 10)
	if lo < 0.48 || lo > 0.50 || hi < 0.94 || hi > 0.96 {
		t.Fatalf("wilson(8,10) = %.3f–%.3f, want ≈0.49–0.94", lo, hi)
	}
	if lo, hi := wilson(0, 0); lo != 0 || hi != 0 {
		t.Fatal("no trials → empty interval")
	}
}

func TestNonInferiorityGate(t *testing.T) {
	reports := []evalReport{rep("", 8, 10), rep("tool_search", 8, 10), rep("ptc", 9, 10), rep("compaction", 10, 10), rep("heal", 3, 10)}
	gate := noninferiority(reports, 0.05)
	got := map[string]gateRow{}
	for _, g := range gate {
		got[g.Mechanism] = g
	}
	if len(got) != 3 {
		t.Fatalf("only the four report mechanisms are gated, not healing layers: %+v", got)
	}
	if !got["tool_search"].OK {
		t.Fatal("equal pass rate is non-inferior")
	}
	if got["ptc"].OK { // on=8/10 vs off=9/10: 10pp drop > 5pp margin
		t.Fatal("a 10-point drop with the mechanism on must fail a 5-point margin")
	}
	if got["compaction"].OK {
		t.Fatal("20-point drop must fail")
	}
	if !strings.Contains(renderGate(gate), "cannot establish non-inferiority") && !strings.Contains(renderGate(gate), "FAIL") {
		t.Fatal("gate text must explain small-sample limits or failures")
	}
	table := renderTable(reports)
	if !strings.Contains(table, "95% CI") || !strings.Contains(table, "intervals are wide") {
		t.Fatalf("table must carry confidence caveats:\n%s", table)
	}
}

func TestMechanismAblationTogglesApply(t *testing.T) {
	var cfg runConfig
	cfg.maxContextTokens = 5000
	applyAblate(&cfg, parseAblate("tool_search,ptc,compaction,coord"), 0)
	if !cfg.noToolSearch || !cfg.noPTC || !cfg.noCoord || cfg.maxContextTokens != 0 {
		t.Fatalf("toggles not applied: %+v", cfg)
	}
	var on runConfig
	on.maxContextTokens = 5000
	applyAblate(&on, parseAblate(""), 0)
	if on.noToolSearch || on.noPTC || on.noCoord || on.maxContextTokens != 5000 {
		t.Fatal("baseline must leave mechanisms on")
	}
}

func TestToolSearchAblationChangesWhatTheModelSees(t *testing.T) {
	names := func(noTS bool) []string {
		ws := t.TempDir()
		t.Setenv("GIF_HOME", t.TempDir())
		st, _ := store.Open(ws)
		id, _ := st.NewRun("x")
		m := &routeModel{}
		_, err := runAgent(context.Background(), runConfig{root: ws, st: st, runID: id, policy: guard.Policy{Root: ws},
			maxTurns: 3, noLearn: true, bloatTools: 70, noToolSearch: noTS}, m, "hi")
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, sc := range m.reqs[0].Tools {
			out = append(out, sc.Name)
		}
		return out
	}
	has := func(ns []string, want string) bool {
		for _, n := range ns {
			if n == want {
				return true
			}
		}
		return false
	}
	on, off := names(false), names(true)
	if !has(on, "tool_search") || has(on, "ext0__op_0") {
		t.Fatalf("tool search ON must defer the bloat behind tool_search: %v", on)
	}
	if has(off, "tool_search") || !has(off, "ext0__op_0") {
		t.Fatalf("tool search OFF must declare every tool inline: %d tools", len(off))
	}
	if len(off) <= len(on) {
		t.Fatal("ablation must increase the declared tool count")
	}
}
