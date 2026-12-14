package project

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestSystemFilesOverrideAndAppend(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	if o, a := SystemFiles(root, home); o != "" || a != "" {
		t.Fatalf("no files: got %q %q", o, a)
	}
	must := func(p, s string) {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	must(filepath.Join(home, ".gif", "SYSTEM.md"), "home system")
	must(filepath.Join(home, ".gif", "APPEND_SYSTEM.md"), "home append")
	o, a := SystemFiles(root, home)
	if o != "home system" || a != "home append" {
		t.Fatalf("home only: %q %q", o, a)
	}
	must(filepath.Join(root, ".gif", "SYSTEM.md"), "project system")
	must(filepath.Join(root, ".gif", "APPEND_SYSTEM.md"), "project append")
	o, a = SystemFiles(root, home)
	if o != "project system" {
		t.Fatalf("project SYSTEM.md must win: %q", o)
	}
	if a != "home append\n\nproject append" {
		t.Fatalf("appends must stack home→project: %q", a)
	}
}

func TestEnvironmentBlock(t *testing.T) {
	root := t.TempDir()
	env := Environment(root, time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC))
	for _, want := range []string{runtime.GOOS, root, "2026-12-14", "Git repository: no"} {
		if !strings.Contains(env, want) {
			t.Fatalf("missing %q in:\n%s", want, env)
		}
	}
	if runtime.GOOS == "windows" && !strings.Contains(env, "cmd.exe") {
		t.Fatalf("windows shell hint missing:\n%s", env)
	}
	_ = os.Mkdir(filepath.Join(root, ".git"), 0o755)
	sub := filepath.Join(root, "a", "b")
	_ = os.MkdirAll(sub, 0o755)
	if !strings.Contains(Environment(sub, time.Now()), "Git repository: yes") {
		t.Fatal("git root above workspace must be detected")
	}
}

func TestRenderPiArgs(t *testing.T) {
	c := Command{Body: "first=$1 all=$@ rest=${@:2} one=${@:2:1}"}
	got := c.Render(`a "b c" d`)
	want := `first=a all=a "b c" d rest=b c d one=b c`
	if got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	if got := (Command{Body: "x ${@:5}"}).Render("a"); got != "x" {
		t.Fatalf("out of range slice = %q", got)
	}
}
