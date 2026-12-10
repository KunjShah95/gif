package pkg

import (
	"testing"
)

func TestGCD(t *testing.T) {
	for _, c := range [][3]int{{12, 18, 6}, {-12, 18, 6}, {0, 5, 5}, {0, 0, 0}, {7, -7, 7}} {
		if got := GCD(c[0], c[1]); got != c[2] {
			t.Fatalf("GCD(%d,%d)=%d", c[0], c[1], got)
		}
	}
}
