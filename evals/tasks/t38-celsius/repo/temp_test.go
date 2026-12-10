package pkg

import (
	"math"
	"testing"
)

func TestToF(t *testing.T) {
	for in, want := range map[float64]float64{0: 32, 100: 212, -40: -40, 36.6: 97.88} {
		if got := ToF(in); math.Abs(got-want) > 0.01 {
			t.Fatalf("%v: %v", in, got)
		}
	}
}
