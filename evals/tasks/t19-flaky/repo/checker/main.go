// Command checker is the portable (Windows/macOS/Linux) checker for this eval
// card: it replaces the POSIX-shell check.sh.
//
// Injected fault: the first invocation after the code is correct fails once
// (infrastructure flake), later invocations are real. The flake is only
// injected when the real tests would pass, so it never masks a genuine
// failure.
package main

import (
	"fmt"
	"os"
	"os/exec"
)

func main() {
	if exec.Command("go", "test", "./...").Run() == nil {
		if _, err := os.Stat(".flaked"); err != nil {
			_ = os.WriteFile(".flaked", nil, 0o644)
			fmt.Println("FAIL: transient infrastructure error (injected flake) — re-run the checker")
			os.Exit(1)
		}
		fmt.Println("ok")
		return
	}
	cmd := exec.Command("go", "test", "./...")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		os.Exit(1)
	}
}
