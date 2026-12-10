package pkg

import (
	"strings"
)

func Parse(s string) map[string]string {
	m := map[string]string{}
	for _, ln := range strings.Split(s, "\n") {
		parts := strings.Split(ln, "=")
		if len(parts) >= 2 {
			m[strings.TrimSpace(parts[0])] = strings.TrimSpace(parts[1])
		}
	}
	return m
}
