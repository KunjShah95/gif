package sandbox

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func run(t *testing.T, work, cmd string) (string, error) {
	t.Helper()
	line, err := Wrap(work, cmd)
	if err != nil {
		if errors.Is(err, ErrUnavailable) {
			t.Skip(err)
		}
		t.Fatal(err)
	}
	out, rerr := exec.Command("sh", "-c", line).CombinedOutput()
	return string(out), rerr
}

func TestWritesInsideWorkAllowedOutsideBlocked(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip()
	}
	work := t.TempDir()
	outside := t.TempDir()
	target := filepath.Join(outside, "pwned.txt")
	out, err := run(t, work, "echo ok > inside.txt && echo bad > '"+target+"'")
	if err == nil {
		t.Fatalf("a checker that writes outside its directory must fail: %s", out)
	}
	if _, serr := os.Stat(target); serr == nil {
		t.Fatal("the outside write must have been blocked")
	}
	if b, _ := os.ReadFile(filepath.Join(work, "inside.txt")); strings.TrimSpace(string(b)) != "ok" {
		t.Fatalf("writes inside the work dir must work: %q", b)
	}
}

func TestExitCodeAndQuoting(t *testing.T) {
	work := t.TempDir()
	if out, err := run(t, work, `echo "it's fine" && exit 0`); err != nil || !strings.Contains(out, "it's fine") {
		t.Fatalf("%q %v", out, err)
	}
	if _, err := run(t, work, "exit 3"); err == nil {
		t.Fatal("non-zero exit must propagate")
	}
}

func TestNetworkIsOff(t *testing.T) {
	work := t.TempDir()
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("no curl")
	}
	if out, err := run(t, work, "curl -m 3 -s -o /dev/null http://127.0.0.1:1 || curl -m 3 -s -o /dev/null https://example.com"); err == nil {
		t.Fatalf("network must be unreachable: %s", out)
	}
}
