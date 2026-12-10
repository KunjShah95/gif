package pkg

import (
	"testing"
)

func TestMedian(t *testing.T) {
	in := []float64{3, 1, 2, 4}
	if got := Median(in); got != 2.5 {
		t.Fatal(got)
	}
	if in[0] != 3 || in[1] != 1 {
		t.Fatal("input was mutated")
	}
	if Median([]float64{5, 1, 3}) != 3 {
		t.Fatal("odd")
	}
}
