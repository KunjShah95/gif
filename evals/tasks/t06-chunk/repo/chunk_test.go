package chunk

import (
	"reflect"
	"testing"
)

func TestChunk(t *testing.T) {
	cases := []struct {
		in   []int
		n    int
		want [][]int
	}{
		{[]int{1, 2, 3, 4, 5}, 2, [][]int{{1, 2}, {3, 4}, {5}}},
		{[]int{1, 2, 3}, 3, [][]int{{1, 2, 3}}},
		{[]int{1}, 5, [][]int{{1}}},
		{[]int{}, 2, nil},
		{[]int{1, 2}, 0, nil},
		{[]int{1, 2}, -1, nil},
	}
	for _, c := range cases {
		if got := Chunk(c.in, c.n); !reflect.DeepEqual(got, c.want) {
			t.Errorf("Chunk(%v, %d) = %v, want %v", c.in, c.n, got, c.want)
		}
	}
}
