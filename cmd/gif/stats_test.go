package main

import (
	"testing"

	"github.com/KunjShah95/gif/internal/store"
)

func TestUsageOfFoldsEvents(t *testing.T) {
	evs := []store.Event{
		{Kind: "llm", Payload: map[string]any{"tokens_in": float64(100), "tokens_out": float64(20), "cost_usd": 0.01}},
		{Kind: "llm", Payload: map[string]any{"tokens_in": float64(50), "tokens_out": float64(5)}},
		{Kind: "heal", Payload: map[string]any{"action": "prune", "saved_tokens_est": float64(3000)}},
		{Kind: "heal", Payload: map[string]any{"action": "prune", "saved_tokens_est": float64(500)}},
		{Kind: "heal", Payload: map[string]any{"action": "compaction"}},
		{Kind: "heal", Payload: map[string]any{"action": "llm_retry"}},
		{Kind: "tool", Payload: map[string]any{"tool": "read_file"}},
	}
	u := usageOf(store.RunInfo{ID: "r1", Task: "t"}, evs)
	if u.Turns != 2 || u.TokensIn != 150 || u.TokensOut != 25 || u.CostUSD != 0.01 {
		t.Fatalf("llm totals wrong: %+v", u)
	}
	if u.PrunedSaved != 3500 || u.Compactions != 1 || u.Retries != 1 {
		t.Fatalf("heal totals wrong: %+v", u)
	}
}

func TestTopNAndTrunc(t *testing.T) {
	all := []runUsage{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	if len(topN(all, 2)) != 2 || len(topN(all, 0)) != 0 || len(topN(all, 9)) != 3 {
		t.Fatal("topN bounds wrong")
	}
	if trunc("abcdef", 3) != "abc…" || trunc("ab", 3) != "ab" {
		t.Fatal("trunc wrong")
	}
}
