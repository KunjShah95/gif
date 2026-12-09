package usage

import (
	"strings"
	"testing"
)

func TestFoldChipAndReport(t *testing.T) {
	var tot Totals
	if tot.Chip() != "" || !strings.Contains(tot.Report(), "no model turns") {
		t.Fatal("empty ledger")
	}
	tot.AddLLM(map[string]any{"tokens_in": 1000.0, "tokens_out": 100.0, "cached_in": 600.0, "tau": 1040.0, "cost_usd": 0.01})
	tot.AddLLM(map[string]any{"tokens_in": 500, "tokens_out": 50}) // no τ recorded → derived
	if tot.Turns != 2 || tot.In != 1500 || tot.Out != 150 || tot.Cached != 600 {
		t.Fatalf("%+v", tot)
	}
	if want := 1040.0 + 500 + 200; tot.Tau != want {
		t.Fatalf("τ=%v want %v", tot.Tau, want)
	}
	chip := tot.Chip()
	if !strings.Contains(chip, "τ 1.7k") || !strings.Contains(chip, "cache 40%") || !strings.Contains(chip, "$0.0100") {
		t.Fatal(chip)
	}
	var plain Totals
	plain.AddLLM(map[string]any{"tokens_in": 10, "tokens_out": 1})
	if c := plain.Chip(); strings.Contains(c, "cache") || strings.Contains(c, "$") {
		t.Fatalf("no cache/price data must not show zeros: %q", c)
	}
	var sum Totals
	sum.Merge(tot)
	sum.Merge(plain)
	if sum.Turns != 3 {
		t.Fatal("merge")
	}
}
