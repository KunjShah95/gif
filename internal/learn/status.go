package learn

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Status renders a one-screen, read-only view of what the harness has
// learned and how the self-improvement loop is doing. It never changes state.
func Status(ws string) string {
	var b strings.Builder
	meta := loadMeta(ws)
	cur := meta.Versions[meta.Current]
	fmt.Fprintf(&b, "self-improvement status · %s\n", ws)
	fmt.Fprintf(&b, "proposer instructions: v%d · tried %d · accepted %d", meta.Current, cur.Tried, cur.Accepted)
	if cur.Tried > 0 {
		fmt.Fprintf(&b, " (%.0f%%)", cur.rate()*100)
	}
	if len(meta.Versions) > 1 {
		fmt.Fprintf(&b, " · %d version(s) evolved", len(meta.Versions)-1)
	}
	b.WriteString("\n")

	j := ReadJournal(ws)
	accepted := 0
	for _, e := range j {
		if e.Accepted {
			accepted++
		}
	}
	fmt.Fprintf(&b, "journal: %d attempt(s) · %d accepted · %d rejected\n", len(j), accepted, len(j)-accepted)
	if len(j) > 0 {
		last := j[len(j)-1]
		verdict := "REJECTED"
		if last.Accepted {
			verdict = "ACCEPTED"
		}
		fmt.Fprintf(&b, "  last: %s · %s\n", verdict, last.Reason)
	}

	skills := ListSkills(ws)
	needsWork := 0
	for _, s := range skills {
		if s.NeedsWork() {
			needsWork++
		}
	}
	fmt.Fprintf(&b, "skills: %d", len(skills))
	if needsWork > 0 {
		fmt.Fprintf(&b, " (%d need work)", needsWork)
	}
	b.WriteString("\n")

	n := MineNeeds(ws)
	fmt.Fprintf(&b, "usage: %d run(s) / %d event(s) · %d sleep lesson(s)", n.Runs, n.Events, n.Lessons)
	if len(n.NetNeg) > 0 {
		fmt.Fprintf(&b, " · %d net-negative", len(n.NetNeg))
	}
	b.WriteString("\n")
	if pats := topCounts(n.Patterns, 3); len(pats) > 0 {
		fmt.Fprintf(&b, "  top failures: %s\n", strings.Join(pats, "; "))
	}

	cards := minedCardCount(ws)
	fmt.Fprintf(&b, "mined golden cards: %d (%s)\n", cards, filepath.Join(ws, ".gif", "mined-cards"))

	if next := NextRun(ws, 24*time.Hour); !next.IsZero() {
		fmt.Fprintf(&b, "next scheduled improve (24h): %s\n", next.Format(time.RFC3339))
	} else {
		b.WriteString("no improve run recorded yet\n")
	}
	return b.String()
}

// minedCardCount counts mined cards without mining anything.
func minedCardCount(ws string) int {
	dir := filepath.Join(ws, ".gif", "mined-cards")
	ents, _ := os.ReadDir(dir)
	n := 0
	for _, e := range ents {
		if e.IsDir() {
			if _, err := os.Stat(filepath.Join(dir, e.Name(), "task.yaml")); err == nil {
				n++
			}
		}
	}
	return n
}
