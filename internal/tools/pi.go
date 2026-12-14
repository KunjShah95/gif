package tools

// Tool ergonomics modelled on the pi coding agent's built-in tools
// (read with offset/limit windows, multi-edit with a diff, grep with
// glob/case/context/limit, .gitignore-aware walking). Kept apart from
// tools.go so the registry switch stays readable.

import (
	"bufio"
	"context"
	"encoding/base64"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/KunjShah95/gif/internal/guard"
	"github.com/KunjShah95/gif/internal/llm"
)

const (
	readMaxLines = 2000
	readMaxBytes = 32 * 1024
)

// readWindow returns the requested window of a text file. A file that fits
// the caps with no offset/limit is returned verbatim; otherwise the window
// ends with a notice naming the lines shown and the offset to continue from,
// so the model pages instead of losing the middle of a large file.
func readWindow(data string, offset, limit int) (string, error) {
	if looksBinary(data) {
		return fmt.Sprintf("[binary file, %d bytes — not shown; inspect it with run_command if needed]", len(data)), nil
	}
	if offset <= 1 && limit <= 0 && len(data) <= readMaxBytes && strings.Count(data, "\n") <= readMaxLines {
		return data, nil
	}
	lines := strings.SplitAfter(data, "\n")
	if n := len(lines); n > 0 && lines[n-1] == "" {
		lines = lines[:n-1]
	}
	total := len(lines)
	if total == 0 {
		return "", nil
	}
	if offset < 1 {
		offset = 1
	}
	if offset > total {
		return "", fmt.Errorf("offset %d is beyond the end of the file (%d lines)", offset, total)
	}
	maxLines := readMaxLines
	if limit > 0 && limit < maxLines {
		maxLines = limit
	}
	var b strings.Builder
	end := offset - 1
	for end < total && end-(offset-1) < maxLines {
		l := lines[end]
		if b.Len()+len(l) > readMaxBytes {
			if b.Len() == 0 { // one enormous line: show its head
				cut := readMaxBytes
				for cut > 0 && !utf8.RuneStart(l[cut]) {
					cut--
				}
				b.WriteString(l[:cut])
				b.WriteString("…[line truncated]\n")
				end++
			}
			break
		}
		b.WriteString(l)
		end++
	}
	if end < total || offset > 1 {
		if !strings.HasSuffix(b.String(), "\n") {
			b.WriteString("\n")
		}
		if end < total {
			fmt.Fprintf(&b, "[showing lines %d-%d of %d — read again with offset=%d to continue]", offset, end, total, end+1)
		} else {
			fmt.Fprintf(&b, "[showing lines %d-%d of %d — end of file]", offset, end, total)
		}
	}
	return b.String(), nil
}

func looksBinary(s string) bool {
	head := s
	if len(head) > 8192 {
		head = head[:8192]
	}
	return strings.IndexByte(head, 0) >= 0
}

type editOp struct {
	old, new string
	all      bool
}

// editList accepts either the single-edit form (old/new/replace_all) or an
// edits array; pi and Claude Code spellings of the keys are both accepted.
func editList(m map[string]any) ([]editOp, error) {
	var ops []editOp
	if raw, ok := m["edits"].([]any); ok {
		for i, it := range raw {
			em, _ := it.(map[string]any)
			if em == nil {
				return nil, fmt.Errorf("edit_file: edits[%d] is not an object", i)
			}
			op := editOp{old: strArg(em, "old", "oldText", "old_string"), new: strArg(em, "new", "newText", "new_string"), all: boolArg(em, "replace_all")}
			if op.old == "" {
				return nil, fmt.Errorf("edit_file: edits[%d] has an empty old string", i)
			}
			ops = append(ops, op)
		}
	}
	if old := strArg(m, "old", "oldText", "old_string"); old != "" {
		ops = append([]editOp{{old: old, new: strArg(m, "new", "newText", "new_string", "content"), all: boolArg(m, "replace_all")}}, ops...)
	}
	if len(ops) == 0 {
		return nil, fmt.Errorf("edit_file: empty old string (give old/new or edits:[{old,new}])")
	}
	return ops, nil
}

// lineDiff renders a compact unified-style diff of the changed line range
// (common prefix/suffix stripped), capped at maxLines lines, so the model
// sees exactly what landed without re-reading the file.
func lineDiff(before, after string, maxLines int) string {
	a := strings.Split(strings.ReplaceAll(before, "\r\n", "\n"), "\n")
	b := strings.Split(strings.ReplaceAll(after, "\r\n", "\n"), "\n")
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		pre++
	}
	suf := 0
	for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf] == b[len(b)-1-suf] {
		suf++
	}
	var out []string
	out = append(out, fmt.Sprintf("@@ line %d @@", pre+1))
	for _, l := range a[pre : len(a)-suf] {
		out = append(out, "-"+l)
	}
	for _, l := range b[pre : len(b)-suf] {
		out = append(out, "+"+l)
	}
	if len(out) > maxLines+1 {
		hidden := len(out) - maxLines - 1
		out = append(out[:maxLines+1], fmt.Sprintf("…[%d more diff lines]", hidden))
	}
	return strings.Join(out, "\n")
}

type searchOpts struct {
	query, sub, glob    string
	ignoreCase, literal bool
	context, limit      int
}

// search is the grep tool: regex (literal fallback when the pattern does not
// compile, or when literal is set), optional glob filter, case folding and
// context lines; skips binaries, secrets, vendored and .gitignore'd paths.
func (r Registry) search(ctx context.Context, o searchOpts) (string, error) {
	if o.query == "" {
		return "", fmt.Errorf("search: empty query")
	}
	root, err := r.resolve(o.sub)
	if err != nil {
		return "", err
	}
	pat := o.query
	if o.literal {
		pat = regexp.QuoteMeta(pat)
	}
	if o.ignoreCase {
		pat = "(?i)" + pat
	}
	re, rerr := regexp.Compile(pat)
	if rerr != nil { // invalid regex: literal fallback
		lit := regexp.QuoteMeta(o.query)
		if o.ignoreCase {
			lit = "(?i)" + lit
		}
		re = regexp.MustCompile(lit)
	}
	glob := strings.TrimPrefix(strings.ReplaceAll(o.glob, "\\", "/"), "./")
	ign := loadGitignore(r.Root)
	var out []string
	matches := 0
	truncated := false
	err = filepath.Walk(root, func(p string, info fs.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rel, rerr := filepath.Rel(r.Root, p)
		if rerr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if info.IsDir() {
			if p != root && (skipDirs[info.Name()] || ign.ignored(rel, true)) {
				return filepath.SkipDir
			}
			return nil
		}
		if !info.Mode().IsRegular() || info.Size() > 1<<20 {
			return nil
		}
		// Defence in depth: the policy denies direct access to secret-looking
		// files; a directory walk must not read them either.
		if guard.IsSecret(info.Name()) || ign.ignored(rel, false) {
			return nil
		}
		if glob != "" {
			under, _ := filepath.Rel(root, p)
			if !matchGlob(glob, rel) && !matchGlob(glob, filepath.ToSlash(under)) {
				return nil
			}
		}
		// Editor-backed when FSRead is wired (issue #68): search sees
		// unsaved buffers, not stale disk contents.
		data, err := r.readText(ctx, p)
		if err != nil || looksBinary(data) {
			return nil
		}
		lines := strings.Split(data, "\n")
		lastShown := -1
		for i, line := range lines {
			if !re.MatchString(line) {
				continue
			}
			if matches >= o.limit {
				truncated = true
				return fs.SkipAll
			}
			matches++
			lo := max(i-o.context, lastShown+1)
			if o.context > 0 && lastShown >= 0 && lo > lastShown+1 {
				out = append(out, "--")
			}
			for j := lo; j < i; j++ {
				out = append(out, fmt.Sprintf("%s-%d-%s", rel, j+1, clipLine(lines[j])))
			}
			out = append(out, fmt.Sprintf("%s:%d:%s", rel, i+1, clipLine(line)))
			lastShown = i
			for j := i + 1; j <= i+o.context && j < len(lines); j++ {
				if re.MatchString(lines[j]) {
					break // the next match prints itself (and its context)
				}
				out = append(out, fmt.Sprintf("%s-%d-%s", rel, j+1, clipLine(lines[j])))
				lastShown = j
			}
		}
		return nil
	})
	if err != nil && err != fs.SkipAll {
		return "", err
	}
	if matches == 0 {
		return "no matches for " + o.query, nil
	}
	res := strings.Join(out, "\n")
	if truncated {
		res += fmt.Sprintf("\n...[match limit %d reached — narrow the query, path or glob, or raise limit]", o.limit)
	}
	return capOut(res), nil
}

func clipLine(s string) string {
	s = strings.TrimRight(s, "\r")
	if len(s) > 300 {
		return strings.TrimSpace(s[:300]) + "…"
	}
	return strings.TrimSpace(s)
}

// gitignore is a deliberately small .gitignore matcher for the workspace
// root file: comments, negation (!), directory-only (trailing /), anchored
// (leading or inner /) and ** patterns. Good enough to keep build output
// and caches out of search/find; not a full git implementation.
type gitignore struct{ rules []ignRule }

type ignRule struct {
	pat              string
	neg, dir, anchor bool
}

func loadGitignore(root string) gitignore {
	f, err := os.Open(filepath.Join(root, ".gitignore"))
	if err != nil {
		return gitignore{}
	}
	defer f.Close()
	var g gitignore
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		var r ignRule
		if strings.HasPrefix(l, "!") {
			r.neg, l = true, l[1:]
		}
		if strings.HasSuffix(l, "/") {
			r.dir, l = true, strings.TrimSuffix(l, "/")
		}
		if strings.Contains(l, "/") {
			r.anchor = true
			l = strings.TrimPrefix(l, "/")
		}
		if l == "" {
			continue
		}
		r.pat = l
		g.rules = append(g.rules, r)
	}
	return g
}

func (g gitignore) ignored(rel string, isDir bool) bool {
	if len(g.rules) == 0 || rel == "." || rel == "" {
		return false
	}
	ign := false
	for _, r := range g.rules {
		if r.dir && !isDir {
			continue
		}
		var hit bool
		if r.anchor { // relative to the root only: no basename fallback
			hit, _ = path.Match(r.pat, rel)
			if !hit && strings.Contains(r.pat, "**") {
				hit = matchSegments(strings.Split(r.pat, "/"), strings.Split(rel, "/"))
			}
		} else {
			hit, _ = path.Match(r.pat, path.Base(rel))
		}
		if hit {
			ign = !r.neg
		}
	}
	return ign
}

func intArg(m map[string]any, key string, def int) int {
	switch v := m[key].(type) {
	case float64:
		return int(v)
	case string:
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil {
			return n
		}
	}
	return def
}

func boolArg(m map[string]any, keys ...string) bool {
	for _, k := range keys {
		switch v := m[k].(type) {
		case bool:
			if v {
				return true
			}
		case string:
			if v == "true" {
				return true
			}
		}
	}
	return false
}

func clampInt(v, lo, hi int) int {
	return min(max(v, lo), hi)
}

const maxImageBytes = 5 << 20

func imageMediaType(p string) string {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	}
	return ""
}

// readImage returns an image file to a vision model (encoded for the loop
// to attach), or a short description when the model cannot see images.
func (r Registry) readImage(abs, rel, mt string) (string, error) {
	st, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	if !r.Vision {
		return fmt.Sprintf("[image file %s (%s, %d bytes) — the current model cannot view images]", rel, mt, st.Size()), nil
	}
	if st.Size() > maxImageBytes {
		return fmt.Sprintf("[image file %s is %d bytes, over the %d-byte limit for viewing]", rel, st.Size(), maxImageBytes), nil
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return "", err
	}
	note := fmt.Sprintf("[image %s (%s, %d bytes) attached]", rel, mt, len(data))
	return llm.EncodeImageResult(note, llm.Image{MediaType: mt, DataB64: base64.StdEncoding.EncodeToString(data)}), nil
}
