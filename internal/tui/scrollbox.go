package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// sbItem is one logical entry. render (optional) re-renders the entry for a
// given width — used by width-dependent components such as Diff, whose
// backgrounds span the full row.
type sbItem struct {
	text   string
	render func(w int) string
}

// ScrollBox is OpenTUI's ScrollBoxRenderable (scrollY, stickyScroll,
// stickyStart:"bottom", vertical scrollbar):
//   - while pinned to the bottom, new content keeps the view at the tail;
//   - scrolling away pauses stickiness, scrolling back to the end resumes it;
//   - focused keys: up/down move 1/5 of the viewport, pgup/pgdown 1/2,
//     home/end jump (plus ctrl+u/ctrl+d half pages).
type ScrollBox struct {
	items  []sbItem
	rows   []string
	width  int
	height int
	offset int
	Sticky bool
	pinned bool
	Max    int // max retained items (0 = 5000)
}

func NewScrollBox(sticky bool) ScrollBox {
	return ScrollBox{Sticky: sticky, pinned: sticky, width: 80, height: 10}
}

func (s *ScrollBox) contentWidth() int { return max(1, s.width-1) } // last column = scrollbar

func (s *ScrollBox) wrapItem(it sbItem) []string {
	w := s.contentWidth()
	text := it.text
	if it.render != nil {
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
	for _, it := range s.items {
		s.rows = append(s.rows, s.wrapItem(it)...)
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
	s.items = append(s.items, it)
	if len(s.items) > limit {
		s.items = s.items[len(s.items)-limit:]
		s.rebuild()
		return
	}
	s.rows = append(s.rows, s.wrapItem(it)...)
	s.settle()
}

// Append adds text (may contain newlines and ANSI styles).
func (s *ScrollBox) Append(text string) { s.push(sbItem{text: text}) }

// AppendRender adds an entry re-rendered whenever the width changes.
func (s *ScrollBox) AppendRender(fn func(w int) string) { s.push(sbItem{render: fn}) }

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

// Clone returns an independent copy: appending to one never touches the other
// (a plain struct copy would share the backing arrays).
func (s ScrollBox) Clone() ScrollBox {
	c := s
	c.items = append([]sbItem(nil), s.items...)
	c.rows = append([]string(nil), s.rows...)
	return c
}

func (s *ScrollBox) Clear() {
	s.items, s.rows, s.offset = nil, nil, 0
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
