package learn

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// stateFiles returns every learned file's content keyed by a display name.
func stateFiles(ws string) map[string]string {
	out := map[string]string{}
	root := filepath.Join(ws, ".gif")
	_ = filepath.WalkDir(filepath.Join(root, "skills"), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && filepath.Base(p) == "SKILL.md" {
			if b, e := os.ReadFile(p); e == nil {
				rel, _ := filepath.Rel(root, p)
				out[filepath.ToSlash(rel)] = string(b)
			}
		}
		return nil
	})
	for _, f := range trackedFiles(ws) {
		if b, err := os.ReadFile(f); err == nil {
			name := filepath.Base(f)
			if strings.HasSuffix(f, "user.md") {
				name = "user.md (shared)"
			}
			out[name] = string(b)
		}
	}
	return out
}

// lineDiff returns unified-style +/- lines (LCS based; inputs are small).
func lineDiff(a, b string) []string {
	x, y := strings.Split(strings.TrimRight(a, "\n"), "\n"), strings.Split(strings.TrimRight(b, "\n"), "\n")
	if a == "" {
		x = nil
	}
	if b == "" {
		y = nil
	}
	dp := make([][]int, len(x)+1)
	for i := range dp {
		dp[i] = make([]int, len(y)+1)
	}
	for i := len(x) - 1; i >= 0; i-- {
		for j := len(y) - 1; j >= 0; j-- {
			if x[i] == y[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	var out []string
	i, j := 0, 0
	for i < len(x) && j < len(y) {
		switch {
		case x[i] == y[j]:
			i++
			j++
		case dp[i+1][j] >= dp[i][j+1]:
			out = append(out, "-"+x[i])
			i++
		default:
			out = append(out, "+"+y[j])
			j++
		}
	}
	for ; i < len(x); i++ {
		out = append(out, "-"+x[i])
	}
	for ; j < len(y); j++ {
		out = append(out, "+"+y[j])
	}
	return out
}

// PreviewDiff shows what applying p would change, without changing anything:
// it applies the proposal, diffs the learned files, then restores them.
func PreviewDiff(ws string, p Proposal) (diff string, applied, refused []string) {
	before := stateFiles(ws)
	restore := snapshot(ws)
	applied, refused = Apply(ws, p)
	after := stateFiles(ws)
	_ = restore()
	names := map[string]bool{}
	for k := range before {
		names[k] = true
	}
	for k := range after {
		names[k] = true
	}
	var sorted []string
	for k := range names {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)
	var b strings.Builder
	for _, n := range sorted {
		if before[n] == after[n] {
			continue
		}
		switch {
		case before[n] == "":
			fmt.Fprintf(&b, "--- /dev/null\n+++ %s (new)\n", n)
		case after[n] == "":
			fmt.Fprintf(&b, "--- %s\n+++ /dev/null (removed)\n", n)
		default:
			fmt.Fprintf(&b, "--- %s\n+++ %s\n", n, n)
		}
		for _, ln := range lineDiff(before[n], after[n]) {
			b.WriteString(ln + "\n")
		}
	}
	for _, r := range refused {
		fmt.Fprintf(&b, "! refused: %s\n", r)
	}
	if b.Len() == 0 {
		return "(no changes)\n", applied, refused
	}
	return b.String(), applied, refused
}
