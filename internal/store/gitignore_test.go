package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenSelfIgnoresRunsOnly(t *testing.T) {
	ws := t.TempDir()
	if _, err := Open(ws); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(ws, ".gif", "runs", ".gitignore"))
	if err != nil || !strings.Contains(string(b), "*") {
		t.Fatalf("runs/.gitignore missing or wrong: %q err=%v", b, err)
	}
	if _, err := os.Stat(filepath.Join(ws, ".gif", ".gitignore")); !os.IsNotExist(err) {
		t.Fatal("must not ignore all of .gif (skills/memory stay committable)")
	}
	// a user-edited ignore file is left alone on re-open
	p := filepath.Join(ws, ".gif", "runs", ".gitignore")
	_ = os.WriteFile(p, []byte("custom\n"), 0o644)
	if _, err := Open(ws); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "custom\n" {
		t.Fatalf("existing ignore file overwritten: %q", b)
	}
}
