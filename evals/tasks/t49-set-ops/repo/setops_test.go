package pkg

import (
	"testing"
)

func TestIntersect(t *testing.T) {
	got := Intersect([]int{3, 1, 3, 2, 2}, []int{2, 3, 3, 9})
	if len(got) != 2 || got[0] != 2 || got[1] != 3 {
		t.Fatal(got)
	}
}
