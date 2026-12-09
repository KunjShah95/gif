package calc

import "testing"

func TestTotal(t *testing.T) {
	if got := Compute([]int{1, 2, 3}); got != 6 {
		t.Fatalf("got %d", got)
	}
	if got := Report([]int{4, 5}); got != "total=9" {
		t.Fatalf("got %q", got)
	}
}
