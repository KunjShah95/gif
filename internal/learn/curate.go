package learn

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// CurateReport lists what the curator retired and why.
type CurateReport struct {
	Retired []string // "name: reason"
}

func jaccard(a, b map[string]bool) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	inter := 0
	for k := range a {
		if b[k] {
			inter++
		}
	}
	return float64(inter) / float64(len(a)+len(b)-inter)
}

// Curate keeps the skill library lean (Hermes' "curator"): it retires skills
// that keep failing despite being used, and the weaker of near-duplicate
// pairs. Retired skills move to .gif/skills-archive/ (never deleted), so the
// call is reversible. dry=true only reports.
func Curate(ws string, dry bool) (CurateReport, error) {
	var rep CurateReport
	skills := ListSkills(ws)
	gone := map[string]bool{}
	retire := func(s Skill, why string) error {
		gone[s.Name] = true
		rep.Retired = append(rep.Retired, s.Name+": "+why)
		if dry {
			return nil
		}
		dst := filepath.Join(ws, ".gif", "skills-archive")
		if err := os.MkdirAll(dst, 0o755); err != nil {
			return err
		}
		target := filepath.Join(dst, s.Name)
		_ = os.RemoveAll(target)
		return os.Rename(filepath.Join(skillsDir(ws), s.Name), target)
	}
	for _, s := range skills {
		if s.Uses >= 3 && s.Failures > s.Successes {
			if err := retire(s, fmt.Sprintf("kept failing (✓%d ✗%d)", s.Successes, s.Failures)); err != nil {
				return rep, err
			}
		}
	}
	// ListSkills is best-score-first, so for a duplicate pair the later one is weaker.
	sort.SliceStable(skills, func(i, j int) bool { return skills[i].Score() > skills[j].Score() })
	for i := range skills {
		if gone[skills[i].Name] {
			continue
		}
		wi := words(skills[i].Name + " " + skills[i].Description)
		for j := i + 1; j < len(skills); j++ {
			if gone[skills[j].Name] {
				continue
			}
			wj := words(skills[j].Name + " " + skills[j].Description)
			if jaccard(wi, wj) >= 0.7 {
				if err := retire(skills[j], "near-duplicate of "+skills[i].Name); err != nil {
					return rep, err
				}
			}
		}
	}
	return rep, nil
}
