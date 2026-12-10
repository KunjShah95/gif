package pkg

import (
	"fmt"
	"strings"
)

func Number(s string) string {
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = fmt.Sprintf("%d\t%s", i, lines[i])
	}
	return strings.Join(lines, "\n")
}
