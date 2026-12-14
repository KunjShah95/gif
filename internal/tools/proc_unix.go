//go:build !windows

package tools

import (
	"os/exec"
	"syscall"
)

// killTreeOnCancel puts the shell in its own process group and makes
// context cancellation (timeout, abort) kill the whole group, so children
// the command spawned (test binaries, servers) do not outlive it.
func killTreeOnCancel(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
