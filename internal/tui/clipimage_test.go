package tui

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func tinyPNG() []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 3, 3)))
	return b.Bytes()
}

func TestSavePasteSniffsType(t *testing.T) {
	PasteRoot = t.TempDir()
	defer func() { PasteRoot = "" }()
	p, err := SavePaste(tinyPNG())
	if err != nil || filepath.Ext(p) != ".png" || !strings.Contains(p, filepath.Join(".gif", "pastes")) {
		t.Fatalf("%q %v", p, err)
	}
	if _, err := SavePaste([]byte("not an image")); err == nil {
		t.Fatal("non-image clipboard data must be refused")
	}
}

func TestImageFromTextForms(t *testing.T) {
	PasteRoot = t.TempDir()
	defer func() { PasteRoot = "" }()
	img := filepath.Join(PasteRoot, "my pic.png")
	_ = os.WriteFile(img, tinyPNG(), 0o644)
	if got := ImageFromText(strings.ReplaceAll(img, " ", `\ `)); got != img {
		t.Fatalf("escaped-space drop: %q", got)
	}
	if runtime.GOOS != "windows" {
		if got := ImageFromText("file://" + strings.ReplaceAll(img, " ", "%20")); got != img {
			t.Fatalf("file URI: %q", got)
		}
	}
	uri := "data:image/png;base64," + base64.StdEncoding.EncodeToString(tinyPNG())
	if p := ImageFromText(uri); p == "" || filepath.Ext(p) != ".png" {
		t.Fatalf("data URI not saved: %q", p)
	}
	if ImageFromText("data:image/png;base64,@@@") != "" || ImageFromText("just words") != "" {
		t.Fatal("garbage must not attach")
	}
}

func TestClipboardImageLinuxTools(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("linux clipboard tools")
	}
	old := clipRun
	defer func() { clipRun = old }()
	png := tinyPNG()
	var calls []string
	clipRun = func(name string, args ...string) ([]byte, error) {
		calls = append(calls, name+" "+strings.Join(args, " "))
		switch {
		case name == "wl-paste" && args[0] == "--list-types":
			return []byte("text/plain\nimage/png\n"), nil
		case name == "wl-paste" && args[0] == "--type":
			return png, nil
		}
		return nil, fmt.Errorf("not installed")
	}
	got, err := ClipboardImage()
	if err != nil || !bytes.Equal(got, png) {
		t.Fatalf("wl-paste path: %v %v", err, calls)
	}
	// wl-paste missing, xclip advertises a jpeg target.
	clipRun = func(name string, args ...string) ([]byte, error) {
		if name == "xclip" && args[len(args)-2] == "TARGETS" {
			return []byte("TARGETS\nimage/jpeg\n"), nil
		}
		if name == "xclip" && args[3] == "image/jpeg" {
			return []byte("JPEGDATA"), nil
		}
		return nil, fmt.Errorf("not installed")
	}
	if got, err := ClipboardImage(); err != nil || string(got) != "JPEGDATA" {
		t.Fatalf("xclip path: %q %v", got, err)
	}
	clipRun = func(string, ...string) ([]byte, error) { return nil, fmt.Errorf("none") }
	if _, err := ClipboardImage(); err == nil {
		t.Fatal("no tools → error, not a panic")
	}
}

func TestParseOsascriptData(t *testing.T) {
	got, err := parseOsascriptData("«data PNGf89504E47»")
	if err != nil || !bytes.Equal(got, []byte{0x89, 0x50, 0x4e, 0x47}) {
		t.Fatalf("%x %v", got, err)
	}
	if _, err := parseOsascriptData("nothing"); err == nil {
		t.Fatal("no data → error")
	}
}
