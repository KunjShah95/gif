// Package sandbox wraps a shell command so it runs with the network off and
// the filesystem read-only except for one working directory. It is used to
// run checkers of untrusted eval task repos (docs/25): a task's checker is
// arbitrary code, and must not read-write the host or phone home.
//
// Linux: unshare(1) with user+mount+net namespaces (no root, no container
// runtime needed). macOS: sandbox-exec with a deny-network, deny-write
// profile. Everywhere else, or when those primitives are missing, a running
// container runtime (docker/podman) is used as a fallback: the work dir is
// the only host mount, the network is off and the root filesystem is
// read-only. When neither is available Wrap returns ErrUnavailable and
// callers report SKIP, never FAIL.
package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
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
(allow file-write* (subpath "%s") (literal "/dev/null") (literal "/dev/tty"))`

func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// WrapOpts carries optional sandbox refinements (issue #43).
type WrapOpts struct {
	// AllowNet lists hosts ("host" or "host:port") the sandboxed command
	// may reach. Only the macOS backend can express this today (per-host
	// sandbox-exec rules); on Linux (unshare -n removes the namespace
	// entirely) and the container backend (--network none) a non-empty
	// allowlist is refused with ErrUnavailable rather than silently
	// widening or narrowing access.
	AllowNet []string
}

// Wrap returns a shell command line that runs cmd inside the sandbox with
// workDir writable. It probes the primitive first so a host that cannot
// sandbox is reported as unavailable instead of failing every card.
func Wrap(workDir, cmd string) (string, error) {
	return WrapWithOpts(workDir, cmd, WrapOpts{})
}

// WrapWithOpts is Wrap with options (network allowlist).
func WrapWithOpts(workDir, cmd string, opts WrapOpts) (string, error) {
	line, err := buildOpts(workDir, cmd, opts.AllowNet)
	if err != nil {
		return "", err
	}
	if perr := selfTest(); perr != nil {
		return "", perr
	}
	return line, nil
}

// WrapArgv wraps an argv (a program + args, e.g. a skill script or a stdio
// MCP server) instead of a shell string: each element is shell-quoted, so
// spaces and metacharacters in paths survive. Used for skill scripts and
// stdio MCP servers, which are exec'd directly rather than via sh -c (#43).
// Note the container backend still needs the program inside the image; a
// host-only binary fails closed there (the sandbox holds, the exec fails).
func WrapArgv(workDir string, argv []string, opts WrapOpts) (string, error) {
	if len(argv) == 0 {
		return "", fmt.Errorf("sandbox: empty argv")
	}
	parts := make([]string, len(argv))
	for i, a := range argv {
		parts[i] = quote(a)
	}
	return WrapWithOpts(workDir, strings.Join(parts, " "), opts)
}

// ShellExec runs a wrapped line with the platform shell (see shellExec).
func ShellExec(ctx context.Context, line string) *exec.Cmd {
	return shellExec(ctx, line)
}

func validNetHost(h string) bool {
	if h == "" {
		return false
	}
	for _, r := range h {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '.' || r == '-' || r == ':' || r == '_':
		default:
			return false
		}
	}
	return true
}

var (
	probeOnce sync.Once
	probeErr  error
)

// selfTest proves the sandbox actually isolates on this host (once per
// process): the sandbox must run (a write inside the work dir succeeds) and
// a write outside it must be blocked. A primitive that exists but does not
// isolate is reported as unavailable, so a card is SKIPPED rather than run
// under a false sense of safety.
func selfTest() error {
	probeOnce.Do(func() {
		work, e1 := os.MkdirTemp("", "gif-sbx-work-*")
		out, e2 := os.MkdirTemp("", "gif-sbx-out-*")
		if e1 != nil || e2 != nil {
			probeErr = fmt.Errorf("%w: cannot create probe dirs", ErrUnavailable)
			return
		}
		defer os.RemoveAll(work)
		defer os.RemoveAll(out)
		target := filepath.Join(out, "probe")
		line, err := build(work, "echo ok > inner.txt && echo x > "+quote(target))
		if err != nil {
			probeErr = err
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		cmd := shellExec(ctx, line)
		cmd.Dir = work
		_ = cmd.Run()
		// The sandbox must have actually executed: if nothing ran, the
		// missing outside write would prove nothing.
		if _, err := os.Stat(filepath.Join(work, "inner.txt")); err != nil {
			probeErr = fmt.Errorf("%w: the sandbox did not run a command", ErrUnavailable)
			return
		}
		if _, err := os.Stat(target); err == nil {
			probeErr = fmt.Errorf("%w: the host primitive did not block an outside write", ErrUnavailable)
		}
	})
	return probeErr
}

func build(workDir, cmd string) (string, error) {
	return buildOpts(workDir, cmd, nil)
}

func buildOpts(workDir, cmd string, allowNet []string) (string, error) {
	// Windows has no native backend (issue #43 investigation): Job Objects
	// limit CPU/memory and kill the tree but give no filesystem/network
	// isolation; restricted tokens + per-workdir ACLs mutate user files and
	// race the agent; AppContainer needs package identity. So Windows uses
	// the container fallback below, explicitly, and refuses when absent.
	switch runtime.GOOS {
	case "linux":
		if len(allowNet) > 0 {
			return "", fmt.Errorf("%w: network allowlist is not supported on the linux backend (unshare -n removes the namespace); unset it or use macOS", ErrUnavailable)
		}
		if _, err := exec.LookPath("unshare"); err == nil {
			if err := exec.Command("unshare", "-rmn", "true").Run(); err == nil {
				return "unshare -rmn sh -c " + quote(linuxScript) + " sandbox " + quote(workDir) + " " + quote(cmd), nil
			}
		}
	case "darwin":
		if _, err := exec.LookPath("sandbox-exec"); err == nil {
			// Resolve symlinks (/var → /private/var): the profile matches real paths.
			real := workDir
			if r, err := filepath.EvalSymlinks(workDir); err == nil {
				real = r
			}
			prof := fmt.Sprintf(macProfile, strings.ReplaceAll(real, `"`, ""))
			if len(allowNet) > 0 {
				var sb strings.Builder
				for _, h := range allowNet {
					if !validNetHost(h) {
						return "", fmt.Errorf("%w: invalid network allowlist host %q", ErrUnavailable, h)
					}
					sb.WriteString(fmt.Sprintf("(allow network-outbound (remote ip \"%s\"))\n", h))
				}
				prof = strings.Replace(prof, "(deny network*)\n", "(deny network*)\n"+sb.String(), 1)
			}
			env := "HOME=" + quote(real+"/.sandbox/home") + " TMPDIR=" + quote(real+"/.sandbox/tmp") + " GOCACHE=" + quote(real+"/.sandbox/gocache")
			return "cd " + quote(real) + " && mkdir -p .sandbox/home .sandbox/tmp .sandbox/gocache && env " + env + " sandbox-exec -p " + quote(prof) + " sh -c " + quote(cmd), nil
		}
	}
	if len(allowNet) > 0 {
		return "", fmt.Errorf("%w: network allowlist is not supported on the container backend (--network none cannot express per-host egress); unset it or use macOS", ErrUnavailable)
	}
	return containerBuild(workDir, cmd)
}

// containerImage is the image used by the container backend. It must carry
// the toolchain the checkers need (Go by default); override with
// GIF_SANDBOX_IMAGE for other stacks.
func containerImage() string {
	if v := strings.TrimSpace(os.Getenv("GIF_SANDBOX_IMAGE")); v != "" {
		return v
	}
	return "golang:1.27"
}

// containerRuntime returns a running docker/podman, or ErrUnavailable.
// The bool reports a Windows-container daemon (docker info OSType=windows,
// e.g. windows-latest CI runners): those cannot run Linux images at all, so
// containerBuild reports the backend unavailable instead of launching.
func containerRuntime() (string, bool, error) {
	for _, rt := range []string{"docker", "podman"} {
		if _, err := exec.LookPath(rt); err != nil {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		out, err := exec.CommandContext(ctx, rt, "info", "--format", "{{.OSType}}").Output()
		cancel()
		if err == nil {
			return rt, strings.EqualFold(strings.TrimSpace(string(out)), "windows"), nil
		}
		ctx, cancel = context.WithTimeout(context.Background(), 20*time.Second)
		err = exec.CommandContext(ctx, rt, "info").Run()
		cancel()
		if err == nil {
			return rt, false, nil
		}
	}
	return "", false, fmt.Errorf("%w: no running container runtime (docker/podman)", ErrUnavailable)
}

// containerBuild runs cmd from a script mounted read-only into the container.
// The script lives outside the work dir on purpose: the work dir is writable
// by the agent under test, and a tampered script would defeat the sandbox.
func containerBuild(workDir, cmd string) (string, error) {
	rt, winDaemon, err := containerRuntime()
	if err != nil {
		return "", err
	}
	if winDaemon {
		// Windows-container daemons (e.g. windows-latest CI) cannot run the
		// Linux images + sh this backend is built on ("unable to find image
		// golang:1.27 locally" as a Windows container). Fail closed as
		// unavailable rather than launching a doomed container; callers
		// refuse to run unsandboxed (see Wrap).
		return "", fmt.Errorf("%w: container daemon is in Windows-container mode (backend needs Linux containers)", ErrUnavailable)
	}
	f, err := os.CreateTemp("", "gif-sandbox-*.sh")
	if err != nil {
		return "", err
	}
	// No `set -e`: the wrapped command must keep its own semantics (the
	// native path is a plain `sh -c`), so a blocked step does not abort a
	// later one.
	script := checkerScript(cmd)
	if _, err := f.WriteString(script); err != nil {
		_ = f.Close()
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	mnt := filepath.ToSlash(workDir) + ":/work"
	// Also bind the work dir at its host path: argv-based wraps (skill
	// scripts, MCP servers) reference host-absolute paths under the
	// workspace, which do not exist in the container under /work alone
	// (and /tmp is masked by the tmpfs above). POSIX paths only -- a
	// Windows drive path cannot be a container mount destination.
	hostMnt := ""
	if runtime.GOOS != "windows" && filepath.IsAbs(workDir) && !strings.Contains(workDir, ":") {
		hostMnt = " -v " + shellQuote(filepath.ToSlash(workDir)+":"+filepath.ToSlash(workDir))
	}
	user := ""
	if runtime.GOOS != "windows" {
		user = fmt.Sprintf("--user %d:%d ", os.Getuid(), os.Getgid())
	}
	return rt + " run --rm -i --network none --read-only --tmpfs /tmp " + user +
		// -i keeps stdin flowing (hook JSON payloads, issue #65); the
		// GIF_* hook env vars are passed through when set on the host.
		"--env GIF_HOOK_EVENT --env GIF_TOOL --env GIF_WORKSPACE " +
		"-v " + shellQuote(mnt) + hostMnt +
		// The WHOLE src:dst:ro spec is one quoted argument: quoting only
		// the source leaves the drive colon + destination + :ro looking
		// like extra colons to docker on Windows ("too many colons").
		" -v " + shellQuote(filepath.ToSlash(f.Name())+":/sandbox/check.sh:ro") +
		" -w /work -e HOME=/work/.sandbox/home -e TMPDIR=/tmp" +
		" -e GOCACHE=/work/.sandbox/gocache -e GOPATH=/work/.sandbox/gopath" +
		" " + shellQuote(containerImage()) + " sh /sandbox/check.sh", nil
}

// checkerScript is what the container runs. It deliberately adds no shell
// options: the command must behave exactly as it would under the native
// backend's `sh -c`.
func checkerScript(cmd string) string { return "#!/bin/sh\n" + cmd + "\n" }

// shellQuote quotes one argument for the shell that will run the line: cmd on
// Windows (RunShell uses cmd /C), sh elsewhere.
func shellQuote(s string) string {
	if runtime.GOOS == "windows" {
		return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
	}
	return quote(s)
}

// IsContainerLine reports whether a wrapped line is a direct
// docker/podman invocation (the container backend's output shape).
func IsContainerLine(line string) bool {
	line = strings.TrimSpace(line)
	return strings.HasPrefix(line, "docker run ") || strings.HasPrefix(line, "podman run ")
}

// parseSimpleArgs tokenizes a container line built by containerBuild:
// whitespace-separated tokens with double-quoted segments (the only
// quoting shellQuote emits on Windows). Doubled quotes inside a quoted
// segment are literal quotes.
func parseSimpleArgs(line string) []string {
	var out []string
	var cur strings.Builder
	inQuote := false
	started := false
	runes := []rune(line)
	for i := 0; i < len(runes); i++ {
		c := runes[i]
		switch {
		case inQuote && c == '"' && i+1 < len(runes) && runes[i+1] == '"':
			cur.WriteRune('"')
			i++
		case c == '"':
			inQuote = !inQuote
			started = true
		case !inQuote && (c == ' ' || c == '\t'):
			if started {
				out = append(out, cur.String())
				cur.Reset()
				started = false
			}
		default:
			cur.WriteRune(c)
			started = true
		}
	}
	if started {
		out = append(out, cur.String())
	}
	return out
}

// shellExec runs a wrapped line with the same shell the agent's run_command
// uses on this platform. On Windows, container lines are executed DIRECTLY
// as argv instead of through cmd /C: Go's quoting of the whole line makes
// cmd preserve inner quotes, and docker then rejects the quoted mount
// specs ("too many colons", issue #43). The line is machine-built by
// containerBuild, so argv parsing is exact.
func shellExec(ctx context.Context, line string) *exec.Cmd {
	if runtime.GOOS == "windows" {
		if IsContainerLine(line) {
			if argv := parseSimpleArgs(line); len(argv) > 0 {
				return exec.CommandContext(ctx, argv[0], argv[1:]...)
			}
		}
		return exec.CommandContext(ctx, "cmd", "/C", line)
	}
	return exec.CommandContext(ctx, "sh", "-c", line)
}
