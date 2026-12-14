package tools

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// A timed-out command's background children must die with it.
func TestTimeoutKillsProcessTree(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	dir := t.TempDir()
	marker := filepath.Join(dir, "marker")
	cmd := "(sleep 3; touch marker) & wait"
	if runtime.GOOS == "windows" {
		cmd = `start /b cmd /c "ping -n 4 127.0.0.1 >NUL & echo x > marker" & ping -n 30 127.0.0.1 >NUL`
	}
	start := time.Now()
	_, err := RunShell(context.Background(), dir, cmd, time.Second)
	if err == nil {
		t.Fatal("expected timeout")
	}
	if el := time.Since(start); el > 8*time.Second {
		t.Fatalf("timed-out call took %s", el)
	}
	time.Sleep(5 * time.Second)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("background child survived the timeout and wrote its marker")
	}
}
