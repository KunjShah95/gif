package pkg

import (
	"testing"
)

func TestFuncs(t *testing.T) {
	fs := Funcs(3)
	for i, f := range fs {
		if f() != i {
			t.Fatalf("closure %d returned %d", i, f())
		}
	}
}
