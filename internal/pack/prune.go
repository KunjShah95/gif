package pack

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/KunjShah95/gif/internal/learn"
)

// MinTurnsForPrune is the observation window below which no pruning is
// proposed: a rate measured over a handful of turns is noise.
const MinTurnsForPrune = 50

// PruneItem is something whose always-on context cost exceeds what its use
// justifies (observed use rate < break-even r* = α_c·h/Δ).
type PruneItem struct {
	Kind    string // "package" | "skill"
	Name    string
	Holding int
	Uses    int
	Rate    float64 // observed uses per turn
	RStar   float64
	Reason  string
}

func ownedSkills(base string) map[string]bool {
	owned := map[string]bool{}
	for _, p := range List(base) {
		for _, s := range p.SkillNames {
			owned[s] = true
		}
	}
	return owned
}

// PlanPrune proposes removals from the holding-cost data. It never proposes
// anything while there is too little usage data (returned in note).
func PlanPrune(base string, totalTurns int, delta float64) (items []PruneItem, note string) {
	if totalTurns < MinTurnsForPrune {
		return nil, fmt.Sprintf("only %d agent turns observed (need ≥%d): no pruning proposed", totalTurns, MinTurnsForPrune)
	}
	for _, c := range Cost(base) {
		if c.HoldingTokens == 0 {
			continue
		}
		rate, rStar := float64(c.Uses)/float64(totalTurns), BreakEven(c.HoldingTokens, delta)
		if rate < rStar {
			items = append(items, PruneItem{Kind: "package", Name: c.Package, Holding: c.HoldingTokens, Uses: c.Uses, Rate: rate, RStar: rStar,
				Reason: fmt.Sprintf("used %.4f/turn, break-even %.4f/turn", rate, rStar)})
		}
	}
	owned := ownedSkills(base)
	for _, s := range learn.ListSkills(base) {
		if owned[s.Name] {
			continue // judged with its package
		}
		h := tokens("- "+s.Name+": "+s.Description) + 2
		rate, rStar := float64(s.Uses)/float64(totalTurns), BreakEven(h, delta)
		if rate < rStar {
			items = append(items, PruneItem{Kind: "skill", Name: s.Name, Holding: h, Uses: s.Uses, Rate: rate, RStar: rStar,
				Reason: fmt.Sprintf("used %.4f/turn, break-even %.4f/turn", rate, rStar)})
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Holding > items[j].Holding })
	return items, ""
}

// PromoteItem is a learned skill that has earned a place in a shareable package.
type PromoteItem struct {
	Skill       string
	Uses        int
	SuccessRate float64
}

// PlanPromote lists learned (non-package) skills used ≥3 times with ≥80%
// success.
func PlanPromote(base string) []PromoteItem {
	owned := ownedSkills(base)
	var out []PromoteItem
	for _, s := range learn.ListSkills(base) {
		if owned[s.Name] || s.Uses < 3 {
			continue
		}
		rate := float64(s.Successes) / float64(s.Uses)
		if rate >= 0.8 {
			out = append(out, PromoteItem{Skill: s.Name, Uses: s.Uses, SuccessRate: rate})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Uses > out[j].Uses })
	return out
}

// Promote scaffolds a package in outDir/<name> from learned skills and
// validates it with the same validator install uses. Skills are copied
// without their usage counters, which are local history.
func Promote(base, outDir, name, version, desc string, skills []string) (string, error) {
	dir := filepath.Join(outDir, name)
	if _, err := os.Stat(dir); err == nil {
		return "", fmt.Errorf("%s already exists", dir)
	}
	m := Manifest{Name: name, Version: version, Description: desc}
	for _, sk := range skills {
		s, err := learn.LoadSkill(base, sk)
		if err != nil {
			return "", fmt.Errorf("skill %s: %w", sk, err)
		}
		rel := "skills/" + sk
		if err := os.MkdirAll(filepath.Join(dir, "skills", sk), 0o755); err != nil {
			return "", err
		}
		body := fmt.Sprintf("---\nname: %s\ndescription: %s\nversion: 1\n---\n%s\n", s.Name, s.Description, strings.TrimSpace(s.Body))
		if err := os.WriteFile(filepath.Join(dir, "skills", sk, "SKILL.md"), []byte(body), 0o644); err != nil {
			return "", err
		}
		m.Skills = append(m.Skills, rel)
	}
	data, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, ManifestName), data, 0o644); err != nil {
		return "", err
	}
	if _, errs := LoadManifest(dir); len(errs) > 0 {
		_ = os.RemoveAll(dir)
		return "", fmt.Errorf("scaffolded package is invalid:\n  - %s", strings.Join(errs, "\n  - "))
	}
	return dir, nil
}

// ApplyPrune moves the items to .gif/trash/<stamp>/ (reversible) and
// returns that directory.
func ApplyPrune(base string, items []PruneItem) (string, error) {
	trash := filepath.Join(base, ".gif", "trash", time.Now().UTC().Format("20060102-150405"))
	if err := os.MkdirAll(trash, 0o755); err != nil {
		return "", err
	}
	for _, it := range items {
		switch it.Kind {
		case "skill":
			src := filepath.Join(base, ".gif", "skills", it.Name)
			if err := os.Rename(src, filepath.Join(trash, "skill-"+it.Name)); err != nil {
				return trash, err
			}
		case "package":
			src := filepath.Join(Root(base), it.Name)
			if err := copyTree(src, filepath.Join(trash, "package-"+it.Name)); err != nil {
				return trash, err
			}
			if err := Remove(base, it.Name); err != nil {
				return trash, err
			}
		}
	}
	return trash, nil
}

// RestoreTrash puts a pruned set back (used when the eval gate regresses).
func RestoreTrash(base, trash string) error {
	ents, _ := os.ReadDir(trash)
	for _, e := range ents {
		switch {
		case strings.HasPrefix(e.Name(), "skill-"):
			name := strings.TrimPrefix(e.Name(), "skill-")
			if err := os.Rename(filepath.Join(trash, e.Name()), filepath.Join(base, ".gif", "skills", name)); err != nil {
				return err
			}
		case strings.HasPrefix(e.Name(), "package-"):
			if _, err := Install(filepath.Join(trash, e.Name()), base, "workspace"); err != nil {
				// installed.json carries the original manifest; re-install needs the manifest file
				return err
			}
		}
	}
	return nil
}
