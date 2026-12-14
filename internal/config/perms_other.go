//go:build !windows

package config

// restrictPath is a no-op: 0600/0700 modes already restrict access.
func restrictPath(string) {}
