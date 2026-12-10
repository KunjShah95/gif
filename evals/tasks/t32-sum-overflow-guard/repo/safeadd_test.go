package pkg

import (
	"math"
	"testing"
)

func TestSafeAdd(t *testing.T) {
	if v, ok := SafeAdd(1, 2); !ok || v != 3 {
		t.Fatal(v)
	}
	if _, ok := SafeAdd(math.MaxInt64, 1); ok {
		t.Fatal("overflow")
	}
	if _, ok := SafeAdd(math.MinInt64, -1); ok {
		t.Fatal("underflow")
	}
}
