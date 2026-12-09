package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"

	"github.com/KunjShah95/gif/internal/store"
	usagepkg "github.com/KunjShah95/gif/internal/usage"
)

// runUsage is the token ledger of one run, rebuilt from its local transcript.
type runUsage struct {
	ID          string  `json:"id"`
	Task        string  `json:"task"`
	Turns       int     `json:"turns"`
	TokensIn    int     `json:"tokens_in"`
	TokensOut   int     `json:"tokens_out"`
	CostUSD     float64 `json:"cost_usd"`
	CachedIn    int     `json:"cached_in_tokens"`
	Tau         float64 `json:"tau_weighted_tokens"`
	PrunedSaved int     `json:"pruned_tokens_saved_est"`
	Compactions int     `json:"compactions"`
	Retries     int     `json:"llm_retries"`
}

// usageOf folds a run's events into its ledger.
func usageOf(info store.RunInfo, evs []store.Event) runUsage {
	u := runUsage{ID: info.ID, Task: info.Task}
	for _, ev := range evs {
		switch ev.Kind {
		case "llm":
			var t usagepkg.Totals
			t.AddLLM(ev.Payload) // same fold the TUI chip and /cost use
			u.Turns += t.Turns
			u.TokensIn += t.In
			u.TokensOut += t.Out
			u.CachedIn += t.Cached
			u.Tau += t.Tau
			u.CostUSD += t.CostUSD
		case "heal":
			switch ev.Payload["action"] {
			case "prune":
				u.PrunedSaved += numVal(ev.Payload["saved_tokens_est"])
			case "compaction":
				u.Compactions++
			case "llm_retry":
				u.Retries++
			}
		}
	}
	return u
}

// cmdStats prints token, cost and savings totals across the workspace's local
// runs (everything is read from .gif/runs; nothing leaves the machine).
func cmdStats(args []string) error {
	fs := flag.NewFlagSet("stats", flag.ExitOnError)
	ws := fs.String("workspace", ".", "workspace root")
	asJSON := fs.Bool("json", false, "machine-readable output")
	top := fs.Int("top", 5, "most expensive runs to list (0 = none)")
	_ = fs.Parse(args)
	root, err := absRoot(*ws)
	if err != nil {
		return err
	}
	st, err := store.Open(root)
	if err != nil {
		return err
	}
	runs, err := st.ListRuns()
	if err != nil {
		return err
	}
	var all []runUsage
	var tot runUsage
	for _, r := range runs {
		evs, _ := st.ReadEvents(r.ID)
		u := usageOf(r, evs)
		if u.Turns == 0 {
			continue
		}
		all = append(all, u)
		tot.Turns += u.Turns
		tot.TokensIn += u.TokensIn
		tot.TokensOut += u.TokensOut
		tot.CostUSD += u.CostUSD
		tot.CachedIn += u.CachedIn
		tot.Tau += u.Tau
		tot.PrunedSaved += u.PrunedSaved
		tot.Compactions += u.Compactions
		tot.Retries += u.Retries
	}
	sort.Slice(all, func(i, j int) bool {
		return all[i].TokensIn+all[i].TokensOut > all[j].TokensIn+all[j].TokensOut
	})
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(map[string]any{"runs": len(all), "total": tot, "top": topN(all, *top)})
	}
	if len(all) == 0 {
		fmt.Println("no model usage recorded yet (run `gif run` first)")
		return nil
	}
	spent := tot.TokensIn + tot.TokensOut
	fmt.Printf("usage in %s\n", root)
	fmt.Printf("  runs           %d (%d model turns)\n", len(all), tot.Turns)
	fmt.Printf("  tokens         %d in · %d out · %d total\n", tot.TokensIn, tot.TokensOut, spent)
	fmt.Printf("  weighted τ     %.0f (cached %d tokens = %.0f%% of prompt)\n", tot.Tau, tot.CachedIn, pct(tot.CachedIn, tot.TokensIn))
	fmt.Printf("  est. cost      $%.4f\n", tot.CostUSD)
	fmt.Printf("  tokens saved   ~%d by output pruning", tot.PrunedSaved)
	if spent+tot.PrunedSaved > 0 {
		fmt.Printf(" (%.0f%% of what would have been sent)", 100*float64(tot.PrunedSaved)/float64(spent+tot.PrunedSaved))
	}
	fmt.Println()
	fmt.Printf("  compactions    %d · LLM retries absorbed %d\n", tot.Compactions, tot.Retries)
	if n := len(topN(all, *top)); n > 0 {
		fmt.Printf("\nmost token-heavy runs:\n")
		for _, u := range topN(all, *top) {
			fmt.Printf("  %-26s %7d tok  $%.4f  %s\n", u.ID, u.TokensIn+u.TokensOut, u.CostUSD, trunc(u.Task, 48))
		}
	}
	return nil
}

func topN(all []runUsage, n int) []runUsage {
	if n <= 0 {
		return nil
	}
	if len(all) > n {
		return all[:n]
	}
	return all
}

func trunc(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

func pct(a, b int) float64 {
	if b == 0 {
		return 0
	}
	return 100 * float64(a) / float64(b)
}
