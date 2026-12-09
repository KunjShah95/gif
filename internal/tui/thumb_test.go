package tui

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func writeGradient(t *testing.T, w, h int) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x * 255 / w), uint8(y * 255 / h), 120, 255})
		}
	}
	p := filepath.Join(t.TempDir(), "shot.png")
	f, _ := os.Create(p)
	_ = png.Encode(f, img)
	_ = f.Close()
	return p
}

func TestRenderThumbSizeAndCaption(t *testing.T) {
	p := writeGradient(t, 400, 200)
	lines, cap, err := RenderThumb(p, 32, 8)
	if err != nil || len(lines) == 0 || len(lines) > 8 {
		t.Fatalf("%d lines, %v", len(lines), err)
	}
	for _, ln := range lines {
		if w := ansi.StringWidth(ln); w < 1 || w > 32 {
			t.Fatalf("line width %d out of bounds", w)
		}
	}
	if !strings.Contains(cap, "shot.png") || !strings.Contains(cap, "400×200") {
		t.Fatalf("caption %q", cap)
	}
	// aspect ratio kept: 2:1 image → about 2 cells per row-pair
	if len(lines)*2*2 > ansi.StringWidth(lines[0])+4 {
		t.Fatalf("aspect ratio off: %d rows vs %d cols", len(lines), ansi.StringWidth(lines[0]))
	}
	small, _, _ := RenderThumb(writeGradient(t, 6, 4), 32, 8)
	if ansi.StringWidth(small[0]) != 6 {
		t.Fatalf("small images must not be upscaled: %d", ansi.StringWidth(small[0]))
	}
}

func TestRenderThumbUndecodable(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.webp")
	_ = os.WriteFile(p, []byte("RIFFxxxxWEBP"), 0o644)
	lines, cap, err := RenderThumb(p, 20, 5)
	if err == nil || len(lines) != 0 || !strings.Contains(cap, "preview unavailable") {
		t.Fatalf("%v %q %v", lines, cap, err)
	}
	if txt := ansi.Strip(thumbText(p, 20, 5)); !strings.Contains(txt, "x.webp") {
		t.Fatalf("fallback text must still name the file: %q", txt)
	}
}

func TestAttachShowsThumbnailAndPreviewDialog(t *testing.T) {
	var submits []string
	m := newMultiModel(t, &submits)
	p := writeGradient(t, 120, 60)
	if !m.tryAttachSession(p) {
		t.Fatal("attach failed")
	}
	if !strings.Contains(ansi.Strip(m.View()), "shot.png") {
		t.Fatal("attaching should put a thumbnail + caption in the transcript")
	}
	m.openPreviewDialog(0)
	if m.dlg == nil || !strings.Contains(ansi.Strip(m.View()), "120×60") {
		t.Fatal("/preview dialog should show the image caption")
	}
}
