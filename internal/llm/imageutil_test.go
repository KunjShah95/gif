package llm

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func pngOf(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 128, 255})
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func TestNormalizeImageSniffsAndShrinks(t *testing.T) {
	mt, out, err := NormalizeImage(pngOf(40, 20))
	if err != nil || mt != "image/png" || !bytes.Equal(out, pngOf(40, 20)) {
		t.Fatalf("small png should pass through untouched: %v %s", err, mt)
	}
	mt, out, err = NormalizeImage(pngOf(4096, 1024))
	if err != nil || mt != "image/png" {
		t.Fatalf("%v %s", err, mt)
	}
	cfg, _, _ := image.DecodeConfig(bytes.NewReader(out))
	if cfg.Width != MaxImageDim || cfg.Height != MaxImageDim/4 {
		t.Fatalf("expected %dx%d, got %dx%d", MaxImageDim, MaxImageDim/4, cfg.Width, cfg.Height)
	}
	if _, _, err := NormalizeImage([]byte("hello, definitely not an image")); err == nil {
		t.Fatal("non-images must be rejected even with an image extension")
	}
	if _, _, err := NormalizeImage(pngOf(4, 4)[:30]); err == nil {
		t.Fatal("truncated image must be rejected")
	}
}
