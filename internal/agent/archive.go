package agent

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode"

	"github.com/KunjShah95/gif/internal/llm"
)

// Archive keeps the messages compaction removed from the context window so
// the model can pull exact details back on demand (history_search) instead of
// relying on a lossy summary. In the MiniMax Code report this retrieval is
// what keeps quality after aggressive compaction (0.47 → 0.65 on BEAM-1M at a
// lower compaction line). It lives in memory for the run; the full transcript
// stays in the run store regardless.
type Archive struct {
	chunks []archived
}

type archived struct {
	role  string
	text  string
	terms map[string]int
	n     int
}

func terms(s string) map[string]int {
	out := map[string]int{}
	for _, f := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_')
	}) {
		if len(f) > 2 {
			out[f]++
		}
	}
	return out
}

// Add stores removed messages.
func (a *Archive) Add(msgs []llm.Message) {
	for _, m := range msgs {
		if strings.TrimSpace(m.Content) == "" {
			continue
		}
		// long tool outputs are split so a hit returns the relevant part
		text := m.Content
		for len(text) > 0 {
			part := text
			if len(part) > 1500 {
				part = part[:1500]
			}
			text = text[len(part):]
			a.chunks = append(a.chunks, archived{role: m.Role, text: part, terms: terms(part), n: len(part)})
		}
	}
}

// Len is the number of archived chunks.
func (a *Archive) Len() int {
	if a == nil {
		return 0
	}
	return len(a.chunks)
}

// Search returns the best-matching archived snippets (BM25-style scoring).
func (a *Archive) Search(query string, limit int) string {
	if a == nil || len(a.chunks) == 0 {
		return "nothing has been compacted yet — everything is still in your context"
	}
	if limit <= 0 || limit > 8 {
		limit = 4
	}
	q := terms(query)
	df := map[string]int{}
	total := 0
	for _, c := range a.chunks {
		for t := range c.terms {
			df[t]++
		}
		total += c.n
	}
	avg := float64(total) / float64(len(a.chunks))
	type hit struct {
		i int
		s float64
	}
	var hits []hit
	N := float64(len(a.chunks))
	for i, c := range a.chunks {
		sc := 0.0
		for t := range q {
			f := float64(c.terms[t])
			if f == 0 {
				continue
			}
			idf := math.Log(1 + (N-float64(df[t])+0.5)/(float64(df[t])+0.5))
			sc += idf * f * 2.2 / (f + 1.2*(0.25+0.75*float64(c.n)/math.Max(avg, 1)))
		}
		if sc > 0 {
			hits = append(hits, hit{i, sc})
		}
	}
	if len(hits) == 0 {
		return "no earlier message matches " + fmt.Sprintf("%q", query)
	}
	sort.Slice(hits, func(x, y int) bool { return hits[x].s > hits[y].s })
	var b strings.Builder
	for i, h := range hits {
		if i == limit {
			break
		}
		c := a.chunks[h.i]
		fmt.Fprintf(&b, "[%s #%d]\n%s\n\n", c.role, h.i, c.text)
	}
	return strings.TrimSpace(b.String())
}

// SearchSchema is the tool advertised when compaction is active.
func SearchSchema() llm.ToolSchema {
	return llm.ToolSchema{
		Name:        "history_search",
		Description: "Search earlier conversation and tool output that was compacted out of your context. Use it when the summary lacks an exact detail (a path, an error message, a value, an earlier instruction).",
		Parameters:  json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"},"limit":{"type":"integer"}},"required":["query"]}`),
	}
}

// ledgerBudgetTokens caps the constraint ledger carried through compaction.
const ledgerBudgetTokens = 500

// ledger extracts the user's own words from removed messages (instructions,
// corrections, constraints) so compaction cannot silently drop them. The
// report keeps these in a persistent ledger of ≤500 tokens injected on every
// rebuild; verbatim user text is the safest representation of a constraint.
func ledger(removed []llm.Message) string {
	var parts []string
	used := 0
	for i := len(removed) - 1; i >= 0; i-- { // newest first: recent corrections win
		m := removed[i]
		if m.Role != "user" {
			continue
		}
		t := strings.TrimSpace(m.Content)
		if strings.HasPrefix(t, "[context compacted") {
			// A previous summary is being compacted away: carry its ledger forward.
			const open = "[constraints you were given earlier — still binding: "
			if j := strings.Index(t, open); j >= 0 {
				t = strings.TrimSuffix(strings.TrimSpace(t[j+len(open):]), "]")
				if k := strings.Index(t, "]\n"); k >= 0 {
					t = t[:k]
				}
			} else {
				continue
			}
		}
		if t == "" {
			continue
		}
		cost := len(t)/4 + 1
		if used+cost > ledgerBudgetTokens {
			t = truncateStr(t, (ledgerBudgetTokens-used)*4)
			cost = ledgerBudgetTokens - used
		}
		if cost <= 0 {
			break
		}
		parts = append([]string{t}, parts...)
		used += cost
	}
	return strings.Join(parts, " | ")
}
