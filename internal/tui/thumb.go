package tui

import (
	"fmt"
	"image"
	_ "image/gif"  // register decoders
	_ "image/jpeg" //
	_ "image/png"  //
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// RenderThumb draws an image as terminal "pixels": each cell is a half block
// (▀) whose foreground is the upper pixel and background the lower one, so a
// cell shows two vertically stacked pixels (square-ish). It needs no terminal
// graphics protocol; lipgloss downgrades colours on 256/16-colour terminals.
// It returns the lines plus a one-line caption (name · WxH · size).
func RenderThumb(path string, maxCols, maxRows int) (lines []string, caption string, err error) {
	fi, serr := os.Stat(path)
	if serr != nil {
		return nil, "", serr
	}
	caption = fmt.Sprintf("%s · %d KB", filepath.Base(path), (fi.Size()+1023)/1024)
	f, err := os.Open(path)
	if err != nil {
		return nil, caption, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, caption + " · preview unavailable (" + strings.ToLower(filepath.Ext(path)) + ")", err
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	caption = fmt.Sprintf("%s · %d×%d · %d KB", filepath.Base(path), w, h, (fi.Size()+1023)/1024)
	if w == 0 || h == 0 || maxCols < 1 || maxRows < 1 {
		return nil, caption, nil
	}
	scale := min(float64(maxCols)/float64(w), float64(maxRows*2)/float64(h), 1)
	tw, th := max(1, int(float64(w)*scale)), max(2, int(float64(h)*scale))
	if th%2 == 1 {
		th++
	}
	px := func(x, y int) (r, g, bl uint32) { // box average of the source area
		x0, x1 := b.Min.X+x*w/tw, b.Min.X+(x+1)*w/tw
		y0, y1 := b.Min.Y+y*h/th, b.Min.Y+(y+1)*h/th
		if x1 <= x0 {
			x1 = x0 + 1
		}
		if y1 <= y0 {
			y1 = y0 + 1
		}
		var n uint32
		for yy := y0; yy < y1 && yy < b.Max.Y; yy++ {
			for xx := x0; xx < x1 && xx < b.Max.X; xx++ {
				cr, cg, cb, ca := img.At(xx, yy).RGBA()
				// composite over a dark background so transparency stays readable
				r += (cr*ca/0xffff + 0x1000*(0xffff-ca)/0xffff) >> 8
				g += (cg*ca/0xffff + 0x1100*(0xffff-ca)/0xffff) >> 8
				bl += (cb*ca/0xffff + 0x1700*(0xffff-ca)/0xffff) >> 8
				n++
			}
		}
		if n == 0 {
			return 0, 0, 0
		}
		return r / n, g / n, bl / n
	}
	hex := func(r, g, b uint32) lipgloss.Color { return lipgloss.Color(fmt.Sprintf("#%02x%02x%02x", r, g, b)) }
	for y := 0; y < th; y += 2 {
		var sb strings.Builder
		for x := 0; x < tw; x++ {
			tr, tg, tb := px(x, y)
			br, bg, bb := px(x, y+1)
			sb.WriteString(lipgloss.NewStyle().Foreground(hex(tr, tg, tb)).Background(hex(br, bg, bb)).Render("▀"))
		}
		lines = append(lines, sb.String())
	}
	return lines, caption, nil
}

// thumbText is a transcript-ready block: thumbnail lines + dim caption.
func thumbText(path string, cols, rows int) string {
	lines, cap, err := RenderThumb(path, cols, rows)
	if len(lines) == 0 {
		_ = err
		return fg(theme.Muted).Render("🖼 " + cap)
	}
	return strings.Join(lines, "\n") + "\n" + fg(theme.Muted).Render("🖼 "+cap)
}
