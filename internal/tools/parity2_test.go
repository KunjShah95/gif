package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestReadFileOffsetLimit(t *testing.T) {
	root := t.TempDir()
	var b strings.Builder
	for i := 1; i <= 50; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	writeParityFile(t, root, "f.txt", b.String())
	r := Registry{Root: root}

	// Small file, no args: content returned verbatim (no notice appended).
	writeParityFile(t, root, "small.txt", "a\nb\n")
	if got := call(t, r, "read_file", `{"path":"small.txt"}`); got != "a\nb\n" {
		t.Fatalf("small read = %q", got)
	}

	got := call(t, r, "read_file", `{"path":"f.txt","offset":10,"limit":3}`)
	if !strings.HasPrefix(got, "line 10\nline 11\nline 12\n") || strings.Contains(got, "line 13\n") {
		t.Fatalf("window = %q", got)
	}
	if !strings.Contains(got, "lines 10-12 of 50") || !strings.Contains(got, "offset=13") {
		t.Fatalf("continuation hint missing: %q", got)
	}
	// Offset past EOF is an error the model can recover from.
	if _, err := r.Call(context.Background(), toolCallRaw("read_file", `{"path":"f.txt","offset":99}`)); err == nil {
		t.Fatal("offset beyond EOF must error")
	}
}

func TestReadFileLargeNotHeadTailTruncated(t *testing.T) {
	root := t.TempDir()
	var b strings.Builder
	for i := 1; i <= 3000; i++ {
		fmt.Fprintf(&b, "row %04d\n", i)
	}
	writeParityFile(t, root, "big.txt", b.String())
	r := Registry{Root: root}
	got := call(t, r, "read_file", `{"path":"big.txt"}`)
	if strings.Contains(got, "row 3000") {
		t.Fatalf("expected first window only, got tail")
	}
	if !strings.Contains(got, "row 0001") || !strings.Contains(got, "of 3000") || !strings.Contains(got, "offset=") {
		t.Fatalf("expected head window + hint: %.200s ... %.200s", got, got[len(got)-200:])
	}
}

func TestReadFileBinary(t *testing.T) {
	root := t.TempDir()
	writeParityFile(t, root, "x.bin", "ab\x00cd")
	r := Registry{Root: root}
	got := call(t, r, "read_file", `{"path":"x.bin"}`)
	if !strings.Contains(got, "binary") {
		t.Fatalf("binary read = %q", got)
	}
}

func TestEditMultiEditsAtomicWithDiff(t *testing.T) {
	root := t.TempDir()
	writeParityFile(t, root, "m.go", "a := 1\nb := 2\nc := 3\n")
	r := Registry{Root: root}
	got := call(t, r, "edit_file", `{"path":"m.go","edits":[{"old":"a := 1","new":"a := 10"},{"oldText":"c := 3","newText":"c := 30"}]}`)
	data, _ := os.ReadFile(filepath.Join(root, "m.go"))
	if string(data) != "a := 10\nb := 2\nc := 30\n" {
		t.Fatalf("multi edit = %q", data)
	}
	if !strings.Contains(got, "-a := 1") || !strings.Contains(got, "+c := 30") {
		t.Fatalf("diff missing from result: %q", got)
	}
	// One failing edit: nothing is written.
	_, err := r.Call(context.Background(), toolCallRaw("edit_file", `{"path":"m.go","edits":[{"old":"b := 2","new":"b := 20"},{"old":"nope","new":"x"}]}`))
	if err == nil || !strings.Contains(err.Error(), "edit 2") {
		t.Fatalf("want edit 2 error, got %v", err)
	}
	data, _ = os.ReadFile(filepath.Join(root, "m.go"))
	if !strings.Contains(string(data), "b := 2\n") {
		t.Fatalf("atomicity broken: %q", data)
	}
}

func TestSearchOptions(t *testing.T) {
	root := t.TempDir()
	writeParityFile(t, root, "a.go", "x\nHello World\ny\n")
	writeParityFile(t, root, "b.txt", "hello world\n")
	writeParityFile(t, root, "bin.dat", "hello\x00world")
	writeParityFile(t, root, ".gitignore", "ignored/\n*.log\n")
	writeParityFile(t, root, "ignored/c.go", "hello world\n")
	writeParityFile(t, root, "d.log", "hello world\n")
	r := Registry{Root: root}

	got := call(t, r, "search", `{"query":"hello","ignore_case":true,"glob":"*.go"}`)
	if !strings.Contains(got, "a.go:2") || strings.Contains(got, "b.txt") {
		t.Fatalf("glob+ignore_case = %q", got)
	}
	if strings.Contains(got, "ignored/") {
		t.Fatalf(".gitignore dir not honoured: %q", got)
	}
	got = call(t, r, "search", `{"query":"hello"}`)
	if strings.Contains(got, "bin.dat") || strings.Contains(got, "d.log") {
		t.Fatalf("binary/ignored file matched: %q", got)
	}
	got = call(t, r, "search", `{"query":"Hello","context":1}`)
	if !strings.Contains(got, "a.go-1-x") || !strings.Contains(got, "a.go-3-y") {
		t.Fatalf("context lines missing: %q", got)
	}
	got = call(t, r, "search", `{"query":"a.go","literal":true}`)
	if strings.Contains(got, "a.go:") {
		t.Fatalf("literal search matched regex-dot: %q", got)
	}
	var many strings.Builder
	for i := 0; i < 30; i++ {
		many.WriteString("hit\n")
	}
	writeParityFile(t, root, "many.txt", many.String())
	got = call(t, r, "search", `{"query":"hit","limit":5}`)
	if strings.Count(got, "many.txt:") != 5 || !strings.Contains(got, "limit") {
		t.Fatalf("limit notice = %q", got)
	}
}

func TestListDirLimit(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 12; i++ {
		writeParityFile(t, root, fmt.Sprintf("f%02d.txt", i), "x")
	}
	r := Registry{Root: root}
	got := call(t, r, "list_dir", `{"limit":5}`)
	if strings.Count(got, ".txt") != 5 || !strings.Contains(got, "12 entries") {
		t.Fatalf("list_dir limit = %q", got)
	}
}

func TestRunCommandTimeoutArg(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	root := t.TempDir()
	r := Registry{Root: root}
	cmd := "sleep 3"
	if isWindows() {
		cmd = "ping -n 4 127.0.0.1 >NUL"
	}
	_, err := r.Call(context.Background(), toolCallRaw("run_command", fmt.Sprintf(`{"command":%q,"timeout":1}`, cmd)))
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("timeout arg not honoured: %v", err)
	}
}

func isWindows() bool { return runtime.GOOS == "windows" }

func TestReviewFixes(t *testing.T) {
	root := t.TempDir()
	writeParityFile(t, root, ".gitignore", "/build\n")
	writeParityFile(t, root, "build/a.go", "needle\n")
	writeParityFile(t, root, "src/build/b.go", "needle\n")
	writeParityFile(t, root, "empty.txt", "")
	r := Registry{Root: root}
	got := call(t, r, "search", `{"query":"needle"}`)
	if strings.Contains(got, "build/a.go") || !strings.Contains(got, "src/build/b.go") {
		t.Fatalf("anchored /build must hide only the root dir: %q", got)
	}
	if got := call(t, r, "read_file", `{"path":"empty.txt","limit":10}`); got != "" {
		t.Fatalf("empty file with limit = %q", got)
	}
}
