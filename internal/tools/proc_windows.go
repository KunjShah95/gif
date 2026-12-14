//go:build windows

package tools

import (
	"os/exec"
	"strconv"
)

// killTreeOnCancel makes context cancellation (timeout, abort) kill the
// command's whole process tree (taskkill /T), so children it spawned do not
// outlive it; falls back to killing the shell alone.
func killTreeOnCancel(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		if err := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run(); err != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
}
