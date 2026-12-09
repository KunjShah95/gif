// Package usage folds "llm" transcript events into token/cost totals. It is
// the single definition shared by `gif stats`, `/cost` and the TUI status
// chip, so the numbers cannot drift apart.
package usage

import (
	"fmt"
	"math"
)

// Totals is the ledger of a run, session or workspace.
type Totals struct {
	Turns   int
	In      int // prompt tokens (cached + uncached)
	Out     int
	Cached  int // provider-reported prefix-cache hits (subset of In)
	Tau     float64
	CostUSD float64
}

func num(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(math.Round(n))
	}
	return 0
}

// AddLLM folds one llm event payload in.
func (t *Totals) AddLLM(p map[string]any) {
	t.Turns++
	in, out, cached := num(p["tokens_in"]), num(p["tokens_out"]), num(p["cached_in"])
	t.In += in
	t.Out += out
	t.Cached += cached
	if tau, ok := p["tau"].(float64); ok {
		t.Tau += tau
	} else {
		// No provider τ recorded: derive it from the same weights.
		t.Tau += float64(in-cached) + 0.2*float64(cached) + 4*float64(out)
	}
	if c, ok := p["cost_usd"].(float64); ok {
		t.CostUSD += c
	}
}

// Merge adds another ledger.
func (t *Totals) Merge(o Totals) {
	t.Turns += o.Turns
	t.In += o.In
	t.Out += o.Out
	t.Cached += o.Cached
	t.Tau += o.Tau
	t.CostUSD += o.CostUSD
}

// CacheRate is the share of prompt tokens served from the provider cache.
func (t Totals) CacheRate() float64 {
	if t.In == 0 {
		return 0
	}
	return float64(t.Cached) / float64(t.In)
}

func k(n float64) string {
	if n >= 1000 {
		return fmt.Sprintf("%.1fk", n/1000)
	}
	return fmt.Sprintf("%.0f", n)
}

// Chip is the compact status-bar form: "τ 12.3k · cache 41% · $0.0123".
// It is empty before the first LLM turn; cache and cost are omitted when the
// provider reports none (never shown as a misleading 0).
func (t Totals) Chip() string {
	if t.Turns == 0 {
		return ""
	}
	s := "τ " + k(t.Tau)
	if t.Cached > 0 {
		s += fmt.Sprintf(" · cache %.0f%%", t.CacheRate()*100)
	}
	if t.CostUSD > 0 {
		s += fmt.Sprintf(" · $%.4f", t.CostUSD)
	}
	return s
}

// Report is the multi-line /cost text.
func (t Totals) Report() string {
	if t.Turns == 0 {
		return "no model turns yet in this session"
	}
	cost := "n/a (provider reports no price)"
	if t.CostUSD > 0 {
		cost = fmt.Sprintf("$%.4f", t.CostUSD)
	}
	return fmt.Sprintf("session usage: %d turns\n  prompt tokens   %d (cached %d = %.0f%%)\n  output tokens   %d\n  weighted τ      %.0f  (uncached + 0.2·cached + 4·output)\n  est. cost       %s\nworkspace history: gif stats",
		t.Turns, t.In, t.Cached, t.CacheRate()*100, t.Out, t.Tau, cost)
}
