package learn

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

const (
	// CatalogBudgetFraction / CatalogBudgetMax bound the skill catalog:
	// min(2% of the window, 5000) tokens for descriptions (report §3.4).
	CatalogBudgetFraction = 0.02
	CatalogBudgetMax      = 5000
	// UsageHalfLifeDays decays a skill's usage score: recent use outranks old.
	UsageHalfLifeDays = 30.0
	maxDescChars      = 1024
)

// UsageScore is the 30-day-half-life decayed use count: a skill used once
// today scores 1, once 30 days ago 0.5. Never-used skills score 0.
func UsageScore(s Skill, now time.Time) float64 {
	if s.Uses == 0 {
		return 0
	}
	t, err := time.Parse(time.RFC3339, s.LastUsed)
	if err != nil {
		return float64(s.Uses) * 0.25
	}
	days := now.Sub(t).Hours() / 24
	if days < 0 {
		days = 0
	}
	return float64(s.Uses) * math.Pow(0.5, days/UsageHalfLifeDays)
}

// Catalog renders <available_skills>: EVERY enabled skill appears by name
// (so discovery never depends on description budget), and whole descriptions
// fill a bounded token budget in priority order — relevance to the task, then
// decayed usage, then track record. A skill that does not fit costs only its
// name, which caps the marginal holding cost of installing more skills
// (report §5.2: cost of an idle capability = its name).
func Catalog(ws, task string, windowTokens int, now time.Time) string {
	skills := ListSkills(ws)
	if len(skills) == 0 {
		return ""
	}
	if windowTokens <= 0 {
		windowTokens = 128000
	}
	budget := int(CatalogBudgetFraction * float64(windowTokens))
	if budget > CatalogBudgetMax {
		budget = CatalogBudgetMax
	}
	toks := words(task)
	type ranked struct {
		s     Skill
		rel   int
		usage float64
	}
	rs := make([]ranked, len(skills))
	for i, s := range skills {
		have := words(s.Name + " " + s.Description)
		rel := 0
		for t := range toks {
			if have[t] {
				rel++
			}
		}
		rs[i] = ranked{s, rel, UsageScore(s, now)}
	}
	sort.SliceStable(rs, func(i, j int) bool {
		if rs[i].rel != rs[j].rel {
			return rs[i].rel > rs[j].rel
		}
		if rs[i].usage != rs[j].usage {
			return rs[i].usage > rs[j].usage
		}
		if rs[i].s.Score() != rs[j].s.Score() {
			return rs[i].s.Score() > rs[j].s.Score()
		}
		return rs[i].s.Name < rs[j].s.Name
	})
	withDesc := map[string]bool{}
	used := 0
	for _, r := range rs {
		d := r.s.Description
		if len(d) > maxDescChars {
			d = d[:maxDescChars]
		}
		cost := len(d)/4 + 1
		if used+cost > budget {
			continue
		}
		used += cost
		withDesc[r.s.Name] = true
	}
	// Render in a stable order (name) so the block is byte-identical for a
	// given skill set — prefix-cache safe.
	sort.Slice(skills, func(i, j int) bool { return skills[i].Name < skills[j].Name })
	var b strings.Builder
	b.WriteString("<available_skills> (call skill_view <name> to load one)\n")
	for _, s := range skills {
		flag := ""
		if s.NeedsWork() {
			flag = " ⚠ has failed before"
		}
		if withDesc[s.Name] {
			fmt.Fprintf(&b, "- %s: %s%s\n", s.Name, s.Description, flag)
		} else {
			fmt.Fprintf(&b, "- %s%s\n", s.Name, flag)
		}
	}
	b.WriteString("</available_skills>")
	return b.String()
}
