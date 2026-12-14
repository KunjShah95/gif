//go:build windows

package config

import (
	"os"
	"os/exec"
	"os/user"
	"strings"
)

// restrictPath limits a file or directory to the current user (Windows
// ignores 0600). Best effort: icacls missing or failing leaves the default
// per-user ACL of the config dir in place.
func restrictPath(path string) {
	u, err := user.Current()
	if err != nil || u.Username == "" {
		return
	}
	grant := u.Username + ":(F)"
	if fi, err := os.Stat(path); err == nil && fi.IsDir() {
		grant = u.Username + ":(OI)(CI)F"
	}
	// /inheritance:r drops inherited ACEs (Users, Everyone, ...).
	cmd := exec.Command("icacls", path, "/inheritance:r", "/grant:r", grant)
	cmd.Stdout, cmd.Stderr = nil, nil
	if err := cmd.Run(); err != nil {
		_ = strings.TrimSpace(err.Error())
	}
}
