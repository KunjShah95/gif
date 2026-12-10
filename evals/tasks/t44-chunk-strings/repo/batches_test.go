package pkg

import (
	"testing"
)

func TestBatches(t *testing.T) {
	got := Batches([]string{"a", "b", "c", "d", "e"}, 2)
	if len(got) != 3 || len(got[2]) != 1 || got[2][0] != "e" {
		t.Fatal(got)
	}
	if Batches([]string{"a"}, 0) != nil {
		t.Fatal("size 0")
	}
}
