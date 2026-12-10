package pkg

import (
	"strings"
)

func PadLeft(s string, width int, pad rune) string {
	if len(s) > width {
		return s[:width]
	}
	return strings.Repeat(string(pad), width-len(s)) + s
}
