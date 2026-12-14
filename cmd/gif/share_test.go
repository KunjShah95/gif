package main

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/KunjShah95/gif/internal/store"
)

func TestGistArgsPrivateByDefault(t *testing.T) {
	args := gistArgs(false, "/tmp/x.html")
	if strings.Join(args, " ") != "gist create /tmp/x.html" {
		t.Fatalf("private gist args = %v", args)
	}
	args = gistArgs(true, "/tmp/x.html")
	if strings.Join(args, " ") != "gist create --public /tmp/x.html" {
		t.Fatalf("public gist args = %v", args)
	}
}

func TestShareRequiresYes(t *testing.T) {
	ws := t.TempDir()
	st, _ := store.Open(ws)
	id, _ := st.NewRun("secret task")
	err := cmdSessionsShare([]string{"-workspace", ws, id})
	if err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("share without --yes must refuse: %v", err)
	}
}

func TestShareWithFakeGh(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake gh is a POSIX shell script")
	}
	ws := t.TempDir()
	st, _ := store.Open(ws)
	id, _ := st.NewRun("share me")
	_ = st.Event(id, "llm", map[string]any{"turn": 1, "text": "hi"})
	binDir := t.TempDir()
	fake := "#!/bin/sh\necho https://gist.github.com/test/abc123\n"
	if err := os.WriteFile(filepath.Join(binDir, "gh"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	err := cmdSessionsShare([]string{"-workspace", ws, "--yes", id})
	_ = w.Close()
	os.Stdout = old
	out, _ := io.ReadAll(r)
	if err != nil {
		t.Fatalf("share with fake gh: %v", err)
	}
	if !strings.Contains(string(out), "https://gist.github.com/test/abc123") {
		t.Fatalf("share must print the gist URL, got %q", out)
	}
}
