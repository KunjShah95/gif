package tools

import (
	"strings"
	"testing"

	"github.com/KunjShah95/gif/internal/llm"
)

func TestReadFileImage(t *testing.T) {
	root := t.TempDir()
	writeParityFile(t, root, "pic.png", "\x89PNG\r\n\x1a\nfake")
	r := Registry{Root: root}
	got := call(t, r, "read_file", `{"path":"pic.png"}`)
	if !strings.Contains(got, "cannot view images") {
		t.Fatalf("no-vision read = %q", got)
	}
	r.Vision = true
	got = call(t, r, "read_file", `{"path":"pic.png"}`)
	note, img, ok := llm.DecodeImageResult(got)
	if !ok || img.MediaType != "image/png" || img.DataB64 == "" || !strings.Contains(note, "pic.png") {
		t.Fatalf("vision read = %q %+v %v", note, img.MediaType, ok)
	}
}
