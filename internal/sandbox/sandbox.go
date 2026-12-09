// Package sandbox wraps a shell command so it runs with the network off and
// the filesystem read-only except for one working directory. It is used to
// run checkers of untrusted eval task repos (docs/25): a task's checker is
// arbitrary code, and must not read-write the host or phone home.
//
// Linux: unshare(1) with user+mount+net namespaces (no root, no container
// runtime needed). macOS: sandbox-exec with a deny-network, deny-write
// profile. Elsewhere (and when the primitives are missing or disabled, e.g.
// unprivileged user namespaces off) Wrap returns ErrUnavailable and callers
// report SKIP, never FAIL.
package sandbox

import (
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
)

// ErrUnavailable means no usable sandbox primitive exists on this host.
var ErrUnavailable = errors.New("sandbox unavailable")

const linuxScript = `set -e
W="$1"; CMD="$2"
mount --rbind / / 2>/dev/null || true
for m in $(awk '{print $5}' /proc/self/mountinfo | sort -u); do
  mount -o remount,bind,ro "$m" 2>/dev/null || true
done
mount --bind "$W" "$W"
mount -o remount,bind,rw "$W"
mkdir -p "$W/.sandbox/home" "$W/.sandbox/tmp" "$W/.sandbox/gocache"
export HOME="$W/.sandbox/home" TMPDIR="$W/.sandbox/tmp" GOCACHE="$W/.sandbox/gocache"
cd "$W"
exec sh -c "$CMD"`

const macProfile = `(version 1)
(allow default)
(deny network*)
(deny file-write*)
(allow file-write* (subpath "%s") (subpath "/private/tmp") (subpath "/private/var/folders") (literal "/dev/null"))`

func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// Wrap returns a shell command line that runs cmd inside the sandbox with
// workDir writable. It probes the primitive first so a host that cannot
// sandbox is reported as unavailable instead of failing every card.
func Wrap(workDir, cmd string) (string, error) {
	switch runtime.GOOS {
	case "linux":
		if _, err := exec.LookPath("unshare"); err != nil {
			return "", fmt.Errorf("%w: unshare not installed", ErrUnavailable)
		}
		if err := exec.Command("unshare", "-rmn", "true").Run(); err != nil {
			return "", fmt.Errorf("%w: unprivileged user namespaces are disabled", ErrUnavailable)
		}
		return "unshare -rmn sh -c " + quote(linuxScript) + " sandbox " + quote(workDir) + " " + quote(cmd), nil
	case "darwin":
		if _, err := exec.LookPath("sandbox-exec"); err != nil {
			return "", fmt.Errorf("%w: sandbox-exec not found", ErrUnavailable)
		}
		prof := fmt.Sprintf(macProfile, strings.ReplaceAll(workDir, `"`, ""))
		return "cd " + quote(workDir) + " && sandbox-exec -p " + quote(prof) + " sh -c " + quote(cmd), nil
	}
	return "", fmt.Errorf("%w: no sandbox primitive on %s", ErrUnavailable, runtime.GOOS)
}
