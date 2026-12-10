package pkg

import (
	"strings"
)

func Roman(n int) string {
	vals := []int{1000, 500, 100, 50, 10, 5, 1}
	syms := []string{"M", "D", "C", "L", "X", "V", "I"}
	var b strings.Builder
	for i, v := range vals {
		for n >= v {
			b.WriteString(syms[i])
			n -= v
		}
	}
	return b.String()
}
