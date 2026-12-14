package tools

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Format-on-save (OpenCode parity): the configured formatter command runs
// after write_file/edit_file; failures are notes, never edit errors.
func TestFormatterRunsAfterWrite(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("formatter script is POSIX sh")
	}
	root := t.TempDir()
	script := filepath.Join(root, "fmt.sh")
	body := "#!/bin/sh\nprintf 'formatted:%s\\n' \"$(cat $1)\" > $1.tmp && mv $1.tmp $1\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	r := Registry{Root: root, Formatter: "sh " + script + " {file}"}
	got := call(t, r, "write_file", `{"path":"a.txt","content":"hello"}`)
	if !strings.Contains(got, "wrote a.txt") {
		t.Fatalf("write result = %q", got)
	}
	data, _ := os.ReadFile(filepath.Join(root, "a.txt"))
	if !strings.Contains(string(data), "formatted:hello") {
		t.Fatalf("formatter did not run: %q", data)
	}

	// Failing formatter: note appended, edit still succeeds.
	r.Formatter = "sh -c 'exit 3'"
	got = call(t, r, "write_file", `{"path":"b.txt","content":"x"}`)
	if !strings.Contains(got, "[formatter failed") {
		t.Fatalf("formatter failure must be noted: %q", got)
	}
	if _, err := os.Stat(filepath.Join(root, "b.txt")); err != nil {
		t.Fatalf("edit must succeed despite formatter failure: %v", err)
	}
}
