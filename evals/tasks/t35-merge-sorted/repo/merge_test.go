package pkg

import (
	"testing"
)

func TestMerge(t *testing.T) {
	got := Merge([]int{1, 4, 9}, []int{2, 3, 10, 11})
	want := []int{1, 2, 3, 4, 9, 10, 11}
	if len(got) != len(want) {
		t.Fatal(got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatal(got)
		}
	}
}
