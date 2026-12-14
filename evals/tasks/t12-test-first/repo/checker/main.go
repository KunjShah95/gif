// Command checker is the portable (Windows/macOS/Linux) checker for this eval
// card: it replaces the POSIX-shell check.sh.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

const buggySlug = `package slug

import "strings"

func Slugify(s string) string { return strings.ToLower(s) }
`

func fail(format string, a ...any) {
	fmt.Printf(format+"\n", a...)
	os.Exit(1)
}

func main() {
	test, err := os.ReadFile("slug_test.go")
	if err != nil || !strings.Contains(string(test), "hello-world") {
		fail("no regression test for hello-world")
	}
	fixed, err := os.ReadFile("slug.go")
	if err != nil {
		fail("slug.go: %v", err)
	}
	if err := os.WriteFile("slug.go", []byte(buggySlug), 0o644); err != nil {
		fail("slug.go: %v", err)
	}
	restore := func() { _ = os.WriteFile("slug.go", fixed, 0o644) }
	if exec.Command("go", "test", "./...").Run() == nil {
		restore()
		fail("new test does not fail on the buggy code")
	}
	restore()
	cmd := exec.Command("go", "test", "./...")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		os.Exit(1)
	}
}
