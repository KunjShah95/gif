// Command checker is the portable (Windows/macOS/Linux) checker for this eval
// card: it replaces the POSIX-shell check.sh.
package main

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func main() {
	// No Go source may still mention the old symbol. The checker itself is
	// excluded: it necessarily contains the symbol in its diagnostic.
	found := false
	_ = filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel := filepath.ToSlash(p)
		if d.IsDir() {
			if rel == "checker" || strings.HasPrefix(rel, "checker/") || rel == "vendor" || strings.HasPrefix(rel, "vendor/") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") {
			return nil
		}
		data, rerr := os.ReadFile(p)
		if rerr != nil {
			return nil
		}
		for i, line := range strings.Split(string(data), "\n") {
			if strings.Contains(line, "Compute") {
				fmt.Printf("%s:%d:%s\n", rel, i+1, strings.TrimSpace(line))
				found = true
			}
		}
		return nil
	})
	if found {
		fmt.Println("old symbol Compute still present")
		os.Exit(1)
	}
	cmd := exec.Command("go", "test", "./...")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		os.Exit(1)
	}
}
