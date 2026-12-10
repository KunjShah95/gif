package pkg

import (
	"strings"
)

func ContainsAny(s string, needles []string) bool {
	for _, n := range needles {
		if strings.Contains(s, n) {
			return true
		}
	}
	return len(needles) == 0
}
