package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// sbItem is one logical entry. render (optional) re-renders the entry for a
// given width — used by width-dependent components such as Diff, whose
// backgrounds span the full row. fold marks a collapsible block.
type sbItem struct {
	text   string
	render func(w int) string
	fold   *fold
}

// fold is one interactive collapsed/expanded transcript block (run_code
// traces, task progress). The marker is drawn by the ScrollBox so every fold
// looks the same; summary and detail supply the styled content.
type fold struct {
	id        string
	collapsed bool
	selected  bool
	summary   func(w int) string
	detail    func(w int) string
}

func (f *fold) view(w int) string {
	mark, st := "▾", fg(theme.Accent2)
	if f.collapsed {
		mark = "▸"
	}
	if f.selected {
		st = fg(theme.Accent).Bold(true)
	}
	head := st.Render(mark) + " " + f.summary(w)
	if f.collapsed {
		return head
	}
	if d := f.detail(w); d != "" {
		return head + "\n" + d
	}
	return head
}

// ScrollBox is OpenTUI's ScrollBoxRenderable (scrollY, stickyScroll,
// stickyStart:"bottom", vertical scrollbar):
//   - while pinned to the bottom, new content keeps the view at the tail;
//   - scrolling away pauses stickiness, scrolling back to the end resumes it;
//   - focused keys: up/down move 1/5 of the viewport, pgup/pgdown 1/2,
//     home/end jump (plus ctrl+u/ctrl+d half pages).
type ScrollBox struct {
	items   []sbItem
	rows    []string
	rowItem []int // row → items index (mouse hit-testing for folds)
	width   int
	height  int
	offset  int
	sel     int // selected fold (-1 = none), index into fold order
	Sticky  bool
	pinned  bool
	Max     int // max retained items (0 = 5000)
}

func NewScrollBox(sticky bool) ScrollBox {
	return ScrollBox{Sticky: sticky, pinned: sticky, width: 80, height: 10, sel: -1}
}

func (s *ScrollBox) contentWidth() int { return max(1, s.width-1) } // last column = scrollbar

func (s *ScrollBox) wrapItem(it sbItem) []string {
	w := s.contentWidth()
	text := it.text
	switch {
	case it.fold != nil:
		text = it.fold.view(w)
	case it.render != nil:
		text = it.render(w)
	}
	var out []string
	for _, ln := range strings.Split(text, "\n") {
		out = append(out, strings.Split(ansi.Wrap(ln, w, " "), "\n")...)
	}
	return out
}

func (s *ScrollBox) rebuild() {
	s.rows = s.rows[:0]
	s.rowItem = s.rowItem[:0]
	for i, it := range s.items {
		rows := s.wrapItem(it)
		s.rows = append(s.rows, rows...)
		for range rows {
			s.rowItem = append(s.rowItem, i)
		}
	}
	s.settle()
}

// settle clamps the offset and applies stickiness.
func (s *ScrollBox) settle() {
	if s.Sticky && s.pinned {
		s.offset = s.maxOffset()
	}
	s.offset = max(0, min(s.offset, s.maxOffset()))
}

func (s *ScrollBox) maxOffset() int { return max(0, len(s.rows)-s.height) }

func (s *ScrollBox) SetSize(w, h int) {
	w, h = max(2, w), max(1, h)
	if w != s.width {
		s.width, s.height = w, h
		s.rebuild()
		return
	}
	s.height = h
	s.settle()
}

func (s *ScrollBox) push(it sbItem) {
	limit := s.Max
	if limit <= 0 {
		limit = 5000
	}
	idx := len(s.items)
	s.items = append(s.items, it)
	if len(s.items) > limit {
		s.items = s.items[len(s.items)-limit:]
		s.rebuild()
		return
	}
	rows := s.wrapItem(it)
	s.rows = append(s.rows, rows...)
	for range rows {
		s.rowItem = append(s.rowItem, idx)
	}
	s.settle()
}

// Append adds text (may contain newlines and ANSI styles).
func (s *ScrollBox) Append(text string) { s.push(sbItem{text: text}) }

// AppendRender adds an entry re-rendered whenever the width changes.
func (s *ScrollBox) AppendRender(fn func(w int) string) { s.push(sbItem{render: fn}) }

// AppendFold adds a collapsible block: summary is the one-line header, detail
// the body shown when expanded.
func (s *ScrollBox) AppendFold(id string, collapsed bool, summary, detail func(w int) string) {
	s.push(sbItem{fold: &fold{id: id, collapsed: collapsed, summary: summary, detail: detail}})
}

// folds returns every fold in transcript order.
func (s *ScrollBox) folds() []*fold {
	var out []*fold
	for _, it := range s.items {
		if it.fold != nil {
			out = append(out, it.fold)
		}
	}
	return out
}

// FoldCount is the number of collapsible blocks.
func (s *ScrollBox) FoldCount() int { return len(s.folds()) }

// ToggleFold flips one block by id; reports whether it existed.
func (s *ScrollBox) ToggleFold(id string) bool {
	for _, f := range s.folds() {
		if f.id == id {
			f.collapsed = !f.collapsed
			s.rebuild()
			return true
		}
	}
	return false
}

// UpdateFold replaces a block's summary/detail in place (preserving its
// collapsed/selected state), for live blocks that report repeatedly under a
// stable id (task progress). Reports whether the block exists.
func (s *ScrollBox) UpdateFold(id string, summary, detail func(w int) string) bool {
	for _, f := range s.folds() {
		if f.id == id {
			f.summary, f.detail = summary, detail
			s.rebuild()
			return true
		}
	}
	return false
}

// ToggleFoldAt flips the block owning a content row (0-based within rows).
func (s *ScrollBox) ToggleFoldAt(row int) bool {
	if row < 0 || row >= len(s.rowItem) {
		return false
	}
	it := s.items[s.rowItem[row]]
	if it.fold == nil {
		return false
	}
	it.fold.collapsed = !it.fold.collapsed
	s.rebuild()
	return true
}

// SetAllFolds collapses (or expands) every block at once.
func (s *ScrollBox) SetAllFolds(collapsed bool) int {
	fs := s.folds()
	for _, f := range fs {
		f.collapsed = collapsed
	}
	if len(fs) > 0 {
		s.rebuild()
	}
	return len(fs)
}

// SelectFold moves the fold cursor by delta, wrapping, highlighting the target
// and scrolling it into view. Returns the selected block's id.
func (s *ScrollBox) SelectFold(delta int) (string, bool) {
	fs := s.folds()
	if len(fs) == 0 {
		return "", false
	}
	if s.sel < 0 || s.sel >= len(fs) {
		if delta < 0 {
			s.sel = len(fs) - 1
		} else {
			s.sel = 0
		}
	} else {
		s.sel = ((s.sel+delta)%len(fs) + len(fs)) % len(fs)
	}
	for i, f := range fs {
		f.selected = i == s.sel
	}
	s.rebuild()
	// Reveal the selected block's first row.
	seen := 0
	for r, idx := range s.rowItem {
		if s.items[idx].fold == nil {
			continue
		}
		if seen == s.sel {
			s.Reveal(r)
			break
		}
		seen++
	}
	return fs[s.sel].id, true
}

// ToggleSelectedFold flips the block under the fold cursor.
func (s *ScrollBox) ToggleSelectedFold() bool {
	fs := s.folds()
	if s.sel < 0 || s.sel >= len(fs) {
		return false
	}
	fs[s.sel].collapsed = !fs[s.sel].collapsed
	s.rebuild()
	return true
}

// UpdateLast replaces the newest entry in place (streaming replies update one
// transcript entry per delta instead of appending a new one per token).
func (s *ScrollBox) UpdateLast(text string) {
	if len(s.items) == 0 {
		s.push(sbItem{text: text})
		return
	}
	s.items[len(s.items)-1] = sbItem{text: text}
	s.rebuild()
}

// Clone returns an independent copy: appending or toggling a fold in one never
// touches the other (a plain struct copy would share the backing arrays and
// the fold state).
func (s ScrollBox) Clone() ScrollBox {
	c := s
	c.items = make([]sbItem, len(s.items))
	for i, it := range s.items {
		if it.fold != nil {
			f := *it.fold
			it.fold = &f
		}
		c.items[i] = it
	}
	c.rows = append([]string(nil), s.rows...)
	c.rowItem = append([]int(nil), s.rowItem...)
	return c
}

func (s *ScrollBox) Clear() {
	s.items, s.rows, s.rowItem, s.offset, s.sel = nil, nil, nil, 0, -1
	s.pinned = s.Sticky
}

func (s *ScrollBox) Len() int       { return len(s.items) }
func (s *ScrollBox) Offset() int    { return s.offset }
func (s *ScrollBox) RowCount() int  { return len(s.rows) }
func (s *ScrollBox) AtBottom() bool { return s.offset >= s.maxOffset() }
func (s *ScrollBox) IsPinned() bool { return s.pinned }
func (s *ScrollBox) PlainText() string {
	var b strings.Builder
	for _, r := range s.rows {
		b.WriteString(ansi.Strip(r) + "\n")
	}
	return b.String()
}

// ScrollBy moves the view; reaching the end re-pins a sticky box.
func (s *ScrollBox) ScrollBy(d int) {
	s.offset = max(0, min(s.offset+d, s.maxOffset()))
	if s.Sticky {
		s.pinned = s.AtBottom()
	}
}

// ScrollTo jumps to a row; a value past the end pins to the bottom
// (OpenTUI: scrollTo(Infinity)).
func (s *ScrollBox) ScrollTo(row int) { s.ScrollBy(row - s.offset) }

// HandleKey applies the focused-ScrollBox keymap; reports whether consumed.
func (s *ScrollBox) HandleKey(k string) bool {
	step, page := max(1, s.height/5), max(1, s.height/2)
	switch k {
	case "up", "k":
		s.ScrollBy(-step)
	case "down", "j":
		s.ScrollBy(step)
	case "pgup", "ctrl+u":
		s.ScrollBy(-page)
	case "pgdown", "ctrl+d", " ":
		s.ScrollBy(page)
	case "home", "g":
		s.ScrollTo(0)
	case "end", "G":
		s.ScrollTo(1 << 30)
	default:
		return false
	}
	return true
}

// View renders exactly width×height cells including the scrollbar column.
func (s *ScrollBox) View() string {
	w := s.contentWidth()
	bar := scrollbar(s.height, len(s.rows), s.height, s.offset)
	out := make([]string, s.height)
	for i := 0; i < s.height; i++ {
		ln := ""
		if r := s.offset + i; r < len(s.rows) {
			ln = s.rows[r]
		}
		out[i] = padRight(ansi.Truncate(ln, w, ""), w) + bar[i]
	}
	return strings.Join(out, "\n")
}

// Find returns the rows whose visible text contains q (case-insensitive).
func (s *ScrollBox) Find(q string) []int {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return nil
	}
	var out []int
	for i, r := range s.rows {
		if strings.Contains(strings.ToLower(ansi.Strip(r)), q) {
			out = append(out, i)
		}
	}
	return out
}

// Reveal scrolls so row sits about a third of the way down the view.
func (s *ScrollBox) Reveal(row int) { s.ScrollTo(max(0, row-s.height/3)) }
