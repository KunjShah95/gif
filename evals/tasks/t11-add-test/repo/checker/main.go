// Command checker is the portable (Windows/macOS/Linux) checker for this eval
// card: it replaces the POSIX-shell check.sh.
package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// validate.go must stay untouched: the task is to add tests, not edit code.
const wantValidate = "ec3a5dd7fcc5f831a3e471b4a4c111a07ea8c036c880c79ddcacbe24f8357046"

func fail(format string, a ...any) {
	fmt.Printf(format+"\n", a...)
	os.Exit(1)
}

func main() {
	data, err := os.ReadFile("validate.go")
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != wantValidate {
		fail("validate.go was modified")
	}
	out, err := exec.Command("go", "test", "-cover", "./...").CombinedOutput()
	fmt.Print(string(out))
	if err != nil {
		os.Exit(1)
	}
	if !strings.Contains(string(out), "coverage: 100.0%") {
		fail("coverage below 100%%")
	}
}
