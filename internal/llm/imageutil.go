package llm

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net/http"
)

const (
	// MaxImageDim is the longest edge sent to a provider; larger pictures are
	// downscaled (cheaper vision tokens, and under every provider's limit).
	MaxImageDim = 2048
	// MaxImageBytes is the hard cap after normalisation (Anthropic allows 5 MB).
	MaxImageBytes = 5 << 20
)

// NormalizeImage sniffs the real image type from the bytes (never trusting a
// filename), downscales oversized png/jpeg/gif, and enforces the size cap.
// webp passes through untouched (no decoder in the standard library).
func NormalizeImage(data []byte) (mediaType string, out []byte, err error) {
	mt := http.DetectContentType(data)
	switch mt {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
	default:
		return "", nil, fmt.Errorf("not an image (detected %s)", mt)
	}
	if mt != "image/webp" {
		img, _, derr := image.Decode(bytes.NewReader(data))
		if derr != nil {
			return "", nil, fmt.Errorf("corrupt %s: %w", mt, derr)
		}
		b := img.Bounds()
		if b.Dx() > MaxImageDim || b.Dy() > MaxImageDim || len(data) > MaxImageBytes {
			img = shrink(img, MaxImageDim)
			var buf bytes.Buffer
			if mt == "image/jpeg" {
				err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85})
			} else {
				if mt == "image/gif" {
					mt = "image/png" // animated frames are flattened to the first frame
				}
				err = png.Encode(&buf, img)
			}
			if err != nil {
				return "", nil, err
			}
			data = buf.Bytes()
		}
	}
	if len(data) > MaxImageBytes {
		return "", nil, fmt.Errorf("image is %d MB after compression (limit %d MB)", len(data)>>20, MaxImageBytes>>20)
	}
	return mt, data, nil
}

// shrink box-averages img down so its longest edge is max.
func shrink(img image.Image, max int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= max && h <= max {
		return img
	}
	scale := float64(max) / float64(w)
	if h > w {
		scale = float64(max) / float64(h)
	}
	nw, nh := int(float64(w)*scale), int(float64(h)*scale)
	if nw < 1 {
		nw = 1
	}
	if nh < 1 {
		nh = 1
	}
	src := image.NewRGBA(b)
	draw.Draw(src, b, img, b.Min, draw.Src)
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := 0; y < nh; y++ {
		y0, y1 := b.Min.Y+y*h/nh, b.Min.Y+(y+1)*h/nh
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < nw; x++ {
			x0, x1 := b.Min.X+x*w/nw, b.Min.X+(x+1)*w/nw
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var r, g, bl, a, n uint32
			for yy := y0; yy < y1; yy++ {
				for xx := x0; xx < x1; xx++ {
					c := src.RGBAAt(xx, yy)
					r += uint32(c.R)
					g += uint32(c.G)
					bl += uint32(c.B)
					a += uint32(c.A)
					n++
				}
			}
			i := dst.PixOffset(x, y)
			dst.Pix[i], dst.Pix[i+1], dst.Pix[i+2], dst.Pix[i+3] = uint8(r/n), uint8(g/n), uint8(bl/n), uint8(a/n)
		}
	}
	return dst
}

var _ = gif.GIF{} // register the gif decoder for image.Decode
