package mathlib

import "testing"

func TestDouble(t *testing.T) {
	if Double(5) != 10 {
		t.Fatalf("Double(5)=%d", Double(5))
	}
}
