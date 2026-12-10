package pkg

import (
	"testing"
)

func TestTranspose(t *testing.T) {
	got := Transpose([][]int{{1, 2, 3}, {4, 5, 6}})
	if len(got) != 3 || len(got[0]) != 2 || got[2][1] != 6 || got[1][0] != 2 {
		t.Fatal(got)
	}
	if Transpose(nil) != nil {
		t.Fatal("nil")
	}
}
