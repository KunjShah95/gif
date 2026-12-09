package pack

import (
	"fmt"
	"sort"
	"strings"

	"github.com/KunjShah95/gif/internal/learn"
	"github.com/KunjShah95/gif/internal/llm"
)

// mcpSchemaEstimate is the assumed context cost of one MCP server's tool
// schemas when they are advertised inline (real cost varies; deferred tools
// cost only their catalog line, see internal/toolsearch).
const mcpSchemaEstimate = 400

// CostLine is the always-on context cost of one package and its observed use.
type CostLine struct {
	Package       string
	Version       string
	HoldingTokens int // tokens in context every turn (skill catalog lines + MCP schemas)
	Skills        int
	Commands      int
	Hooks         bool
	MCPServers    int
	Uses          int // times its skills were loaded (learn usage accounting)
}

func tokens(s string) int { return (len(s) + 3) / 4 }

// Cost reports the holding cost h_c of each installed package in base.
func Cost(base string) []CostLine {
	var out []CostLine
	for _, p := range List(base) {
		cl := CostLine{Package: p.Name, Version: p.Version, Skills: len(p.SkillNames), Commands: len(p.Commands),
			Hooks: p.Hooks != "", MCPServers: len(p.MCPServers)}
		for _, n := range p.SkillNames {
			if sk, err := learn.LoadSkill(base, n); err == nil {
				cl.HoldingTokens += tokens("- "+sk.Name+": "+sk.Description) + 2
				cl.Uses += sk.Uses
			}
		}
		cl.HoldingTokens += p.MCPServersCost()
		out = append(out, cl)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].HoldingTokens > out[j].HoldingTokens })
	return out
}

// MCPServersCost is the assumed inline schema cost of the package's servers.
func (i Installed) MCPServersCost() int { return len(i.MCPServers) * mcpSchemaEstimate }

// BreakEven is the report's r* = α_c·h_c/Δ: the minimum number of uses per
// turn at which holding the package (cached at weight α_c) pays for itself
// when each use saves Δ weighted tokens.
func BreakEven(holding int, delta float64) float64 {
	if delta <= 0 {
		return 0
	}
	return llm.WeightCached * float64(holding) / delta
}

// RenderCost prints the holding-cost table with a keep/review verdict per
// package. totalTurns is the number of agent turns observed in this
// workspace, delta the assumed tokens saved per use.
func RenderCost(lines []CostLine, totalTurns int, delta float64) string {
	if len(lines) == 0 {
		return "no packages installed"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Assumed saving per use Δ = %.0f tokens; α_c = %.1f (cached-prefix weight); %d agent turns observed\n", delta, llm.WeightCached, totalTurns)
	b.WriteString("package            ver     hold(tok/turn) skills cmds hooks mcp  uses  r*(uses/turn)  observed  verdict\n")
	total := 0
	for _, l := range lines {
		total += l.HoldingTokens
		rStar := BreakEven(l.HoldingTokens, delta)
		obs := 0.0
		if totalTurns > 0 {
			obs = float64(l.Uses) / float64(totalTurns)
		}
		verdict := "keep"
		switch {
		case l.HoldingTokens == 0:
			verdict = "free (no always-on cost)"
		case totalTurns == 0:
			verdict = "no data yet"
		case obs < rStar:
			verdict = "REVIEW: used less often than break-even"
		}
		hooks := "-"
		if l.Hooks {
			hooks = "yes"
		}
		fmt.Fprintf(&b, "%-18s %-7s %-14d %-6d %-4d %-5s %-4d %-5d %-14.4f %-9.4f %s\n",
			l.Package, l.Version, l.HoldingTokens, l.Skills, l.Commands, hooks, l.MCPServers, l.Uses, rStar, obs, verdict)
	}
	fmt.Fprintf(&b, "total holding cost: %d tokens/turn (≈%.0f weighted tokens/turn)\n", total, llm.WeightCached*float64(total))
	return strings.TrimRight(b.String(), "\n")
}
