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
	"testing"
)

// TestMain doubles as a fake container runtime: when SBX_FAKE_LOG is set the
// test binary is re-executed as `docker` and just records its arguments.
func TestMain(m *testing.M) {
	if logPath := os.Getenv("SBX_FAKE_LOG"); logPath != "" {
		f, _ := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if f != nil {
			fmt.Fprintln(f, strings.Join(os.Args[1:], " "))
			_ = f.Close()
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// fakeRuntime puts an executable named docker on PATH that records its args.
func fakeRuntime(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	name := "docker"
	if runtime.GOOS == "windows" {
		name = "docker.exe"
	}
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o755); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(dir, "args.log")
	t.Setenv("SBX_FAKE_LOG", logPath)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return logPath
}

func run(t *testing.T, work, cmd string) (string, error) {
	t.Helper()
	line, err := Wrap(work, cmd)
	if err != nil {
		if errors.Is(err, ErrUnavailable) {
			t.Skip(err)
		}
		t.Fatal(err)
	}
	out, rerr := shellExec(context.Background(), line).CombinedOutput()
	return string(out), rerr
}

func TestContainerBuildIsolatesAndQuotes(t *testing.T) {
	logPath := fakeRuntime(t)
	t.Setenv("GIF_SANDBOX_IMAGE", "example/tool:1")
	work := t.TempDir()
	// Exercise the container backend directly: build() dispatches to a
	// native primitive where one exists (unshare on Linux, sandbox-exec
	// on macOS) and only falls through to containerBuild otherwise.
	line, err := containerBuild(work, "echo hello")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--network none", "--read-only", ":/work", "example/tool:1", "sh /sandbox/check.sh"} {
		if !strings.Contains(line, want) {
			t.Fatalf("missing %q in %s", want, line)
		}
	}
	if runtime.GOOS != "windows" && !strings.Contains(line, work+":"+work) {
		t.Fatalf("work dir must also be mounted at its host path (argv wraps reference it): %s", line)
	}
	if out, err := shellExec(context.Background(), line).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	logged, _ := os.ReadFile(logPath)
	got := string(logged)
	for _, want := range []string{"run", "--network none", ":/work", "example/tool:1", "/sandbox/check.sh:ro"} {
		if !strings.Contains(got, want) {
			t.Fatalf("the runtime did not receive %q; args were:\n%s", want, got)
		}
	}
}

func TestMacNativeBuildUsesSandboxExecProfile(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("native macOS backend only")
	}
	if _, err := exec.LookPath("sandbox-exec"); err != nil {
		t.Skip("sandbox-exec not available")
	}
	line, err := build(t.TempDir(), "echo hello")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"sandbox-exec -p", "(deny network*)", "(deny file-write*)"} {
		if !strings.Contains(line, want) {
			t.Fatalf("missing %q in %s", want, line)
		}
	}
}

func TestCheckerScriptKeepsCommandSemantics(t *testing.T) {
	s := checkerScript("echo x > /nope; echo ok > inside.txt")
	if strings.Contains(s, "set -e") {
		t.Fatalf("the container script must not abort after a blocked step:\n%s", s)
	}
	if !strings.Contains(s, "echo ok > inside.txt") {
		t.Fatalf("command lost:\n%s", s)
	}
}

func TestContainerRuntimeUnavailable(t *testing.T) {
	dir := t.TempDir()
	name := "docker"
	body := "#!/bin/sh\nexit 1\n"
	if runtime.GOOS == "windows" {
		name, body = "docker.cmd", "@echo off\r\nexit /b 1\r\n"
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir) // the fake must be the only runtime visible
	if _, err := containerBuild(t.TempDir(), "true"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("a dead runtime must be ErrUnavailable, got %v", err)
	}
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

// --- issue #43 ---

func TestNetworkAllowlistRefusedOffMac(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("macOS backend supports the allowlist (profile-level)")
	}
	_, err := WrapWithOpts(t.TempDir(), "true", WrapOpts{AllowNet: []string{"example.com:443"}})
	if err == nil || !strings.Contains(err.Error(), "network allowlist") {
		t.Fatalf("allowlist must be refused off macOS, got %v", err)
	}
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable wrap, got %v", err)
	}
}

func TestWrapArgvQuotesAndWraps(t *testing.T) {
	line, err := WrapArgv(t.TempDir(), []string{"echo", "hello world"}, WrapOpts{})
	if err != nil {
		if errors.Is(err, ErrUnavailable) {
			t.Skip(err)
		}
		t.Fatal(err)
	}
	if strings.Contains(line, "/sandbox/check.sh") {
		// Container backend: the quoted argv lives in the mounted script
		// file, not on the docker command line.
		b, rerr := os.ReadFile(containerScriptPath(t, line))
		if rerr != nil {
			t.Fatal(rerr)
		}
		if !strings.Contains(string(b), "echo") || !strings.Contains(string(b), "hello world") {
			t.Fatalf("container script lost the quoted argv: %s", b)
		}
		return
	}
	if !strings.Contains(line, "'echo'") && !strings.Contains(line, "echo") {
		t.Fatalf("wrapped argv line missing program: %s", line)
	}
	if !strings.Contains(line, "hello world") {
		t.Fatalf("wrapped argv line lost the spaced arg: %s", line)
	}
}

// containerScriptPath extracts the host path of the generated check script
// from a container-backend wrapped line (-v '<path>':/sandbox/check.sh:ro).
func containerScriptPath(t *testing.T, line string) string {
	t.Helper()
	idx := strings.Index(line, ":/sandbox/check.sh:ro")
	if idx < 0 {
		t.Fatalf("no container script mount in line: %s", line)
	}
	head := line[:idx]
	for _, q := range []string{"'", "\""} {
		if start := strings.LastIndex(head, "-v "+q); start >= 0 {
			if p := strings.Trim(head[start+len("-v "+q):], q); p != "" {
				return p
			}
		}
	}
	t.Fatalf("cannot parse container script path from line: %s", line)
	return ""
}
