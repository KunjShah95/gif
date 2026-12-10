package pkg

import (
	"testing"
)

func TestSearch(t *testing.T) {
	xs := []int{1, 3, 5, 7, 9}
	for i, v := range xs {
		if Search(xs, v) != i {
			t.Fatalf("%d", v)
		}
	}
	if Search(xs, 4) != -1 || Search(nil, 1) != -1 || Search([]int{2}, 2) != 0 {
		t.Fatal("edge")
	}
}
