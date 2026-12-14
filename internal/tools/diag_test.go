package tools

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// OpenCode-style LSP feedback: after editing a Go file, gopls diagnostics
// (when gopls is on PATH) are appended to the tool result. Fake gopls via
// PATH script (Unix only).
func TestGoplsDiagnosticsAppendedAfterGoEdit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake gopls is a POSIX shell script")
	}
	binDir := t.TempDir()
	fake := "#!/bin/sh\necho 'fake.go:3:1: undefined: Missing'\n"
	if err := os.WriteFile(filepath.Join(binDir, "gopls"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	root := t.TempDir()
	r := Registry{Root: root}
	got := call(t, r, "write_file", `{"path":"fake.go","content":"package x\n"}`)
	if !strings.Contains(got, "undefined: Missing") {
		t.Fatalf("gopls diagnostics must be appended after Go write: %q", got)
	}
	got = call(t, r, "write_file", `{"path":"note.txt","content":"hi"}`)
	if strings.Contains(got, "undefined: Missing") {
		t.Fatalf("non-Go files must not get diagnostics: %q", got)
	}
}
