package pkg

import (
	"testing"
)

func TestPrepend(t *testing.T) {
	orig := make([]int, 3, 8)
	copy(orig, []int{1, 2, 3})
	got := Prepend(orig, 0)
	if len(got) != 4 || got[0] != 0 || got[3] != 3 {
		t.Fatal(got)
	}
	if orig[0] != 1 || orig[2] != 3 {
		t.Fatal("input modified", orig)
	}
}
