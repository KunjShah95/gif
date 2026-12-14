package sandbox

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestContainerBackendActuallyIsolates is the behavioral regression test
// for the Windows container backend (issue #43): the wrapped command must
// run inside the container (inner write lands) while an outside write is
// blocked. It exercises the same build() the self-test uses, so a mount
// quoting regression (e.g. "too many colons" on Windows paths) fails here
// instead of silently degrading every Windows sandbox to unavailable.
func TestContainerBackendActuallyIsolates(t *testing.T) {
	work := t.TempDir()
	outDir := t.TempDir()
	target := filepath.Join(outDir, "probe-outside")
	line, err := build(work, "echo ok > inner.txt && echo x > "+quote(target))
	if err != nil {
		t.Skipf("sandbox backend unavailable on this host: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cmd := shellExec(ctx, line)
	cmd.Dir = work
	out, _ := cmd.CombinedOutput()
	t.Logf("sandbox output: %s", out)
	if _, err := os.Stat(filepath.Join(work, "inner.txt")); err != nil {
		t.Fatalf("sandboxed command did not run inside the work dir: %v (line: %s)", err, line)
	}
	if _, err := os.Stat(target); err == nil {
		t.Fatalf("outside write was NOT blocked by the sandbox (target %s exists)", target)
	}
}
