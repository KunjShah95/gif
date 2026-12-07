package tui

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

var hunkRe = regexp.MustCompile(`^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@`)

// IsUnifiedDiff reports whether text contains a unified-diff hunk.
func IsUnifiedDiff(text string) bool {
	for _, ln := range strings.Split(text, "\n") {
		if hunkRe.MatchString(strings.TrimSpace(ln)) {
			return true
		}
	}
	return false
}

// countDiffLines counts added/removed lines the same way RenderDiff sees
// them: only inside a hunk, by first character. File headers (--- / +++)
// outside hunks are not counted, but an added source line beginning with
// "++" (rendered "+++…") or a removed line beginning with "--" inside a
// hunk IS counted — the hunk state, not the first three characters,
// decides.
func countDiffLines(patch string) (add, del int) {
	inHunk := false
	for _, ln := range strings.Split(strings.TrimRight(patch, "\n"), "\n") {
		switch {
		case hunkRe.MatchString(ln):
			inHunk = true
		case inHunk && strings.HasPrefix(ln, "+"):
			add++
		case inHunk && strings.HasPrefix(ln, "-"):
			del++
		case inHunk && (strings.HasPrefix(ln, " ") || ln == "" || strings.HasPrefix(ln, `\`)):
			// context / "\ No newline" marker: still inside the hunk
		default:
			// File headers (--- / +++) and anything else ends the hunk.
			// Checked AFTER the hunk cases: inside a hunk, "--- x" is a
			// removed line whose content starts with "--", not a header.
			inHunk = false
		}
	}
	return add, del
}

// RenderDiff is OpenTUI's DiffRenderable (view:"unified", showLineNumbers):
// an old/new line-number gutter, a sign column, and full-row added/removed
// backgrounds using OpenTUI's default colors. Non-diff lines around the
// patch are passed through muted. w <= 0 skips background padding.
func RenderDiff(patch string, w int) string {
	gut := fg(theme.Gutr)
	addRow := lipgloss.NewStyle().Background(theme.AddBg).Foreground(theme.Text)
	delRow := lipgloss.NewStyle().Background(theme.DelBg).Foreground(theme.Text)
	addSign := lipgloss.NewStyle().Background(theme.AddBg).Foreground(theme.AddSign).Bold(true)
	delSign := lipgloss.NewStyle().Background(theme.DelBg).Foreground(theme.DelSign).Bold(true)
	file := lipgloss.NewStyle().Foreground(theme.Accent).Bold(true)
	hunk := fg(theme.Hunk)
	muted := fg(theme.Muted)

	num := func(n int) string {
		if n <= 0 {
			return "    "
		}
		return fmt.Sprintf("%4d", n)
	}
	fill := func(s string, used int) string {
		if w <= 0 {
			return s
		}
		return padRight(ansi.Truncate(s, max(0, w-used), "…"), max(0, w-used))
	}

	var out []string
	oldN, newN, inHunk := 0, 0, false
	for _, ln := range strings.Split(strings.TrimRight(patch, "\n"), "\n") {
		switch {
		case strings.HasPrefix(ln, "--- "):
			inHunk = false // old-file header: the +++ line names the file
		case strings.HasPrefix(ln, "+++ "):
			name := strings.TrimPrefix(strings.TrimPrefix(ln, "+++ "), "b/")
			out = append(out, file.Render("▍ "+name))
		case hunkRe.MatchString(ln):
			m := hunkRe.FindStringSubmatch(ln)
			oldN, _ = strconv.Atoi(m[1])
			newN, _ = strconv.Atoi(m[2])
			inHunk = true
			out = append(out, hunk.Render(ln))
		case inHunk && strings.HasPrefix(ln, "+"):
			g := gut.Render(num(0)+" "+num(newN)) + " "
			out = append(out, g+addSign.Render("+")+addRow.Render(fill(" "+ln[1:], 11)))
			newN++
		case inHunk && strings.HasPrefix(ln, "-"):
			g := gut.Render(num(oldN)+" "+num(0)) + " "
			out = append(out, g+delSign.Render("-")+delRow.Render(fill(" "+ln[1:], 11)))
			oldN++
		case inHunk && (strings.HasPrefix(ln, " ") || ln == ""):
			body := ln
			if body != "" {
				body = body[1:]
			}
			out = append(out, gut.Render(num(oldN)+" "+num(newN))+"   "+body)
			oldN++
			newN++
		case strings.HasPrefix(ln, `\`):
			out = append(out, muted.Render(ln))
		default:
			inHunk = false
			out = append(out, ln)
		}
	}
	return strings.Join(out, "\n")
}
