package config

import "strings"

// Load parses key=value pairs into a map.
func Load(pairs []string) map[string]string {
	var m map[string]string // BUG: nil map, assignment panics
	for _, p := range pairs {
		k, v, _ := strings.Cut(p, "=")
		m[k] = v
	}
	return m
}
