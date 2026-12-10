package pkg

import (
	"testing"
)

func TestDigitSum(t *testing.T) {
	for in, want := range map[int]int{0: 0, 123: 6, -123: 6, 9: 9} {
		if got := DigitSum(in); got != want {
			t.Fatalf("%d: %d", in, got)
		}
	}
}
