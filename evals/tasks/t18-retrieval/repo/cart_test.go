package cart

import "testing"

func TestTotal(t *testing.T) {
	if got := Total([]int{100, 100}, 10); got != 180 {
		t.Fatalf("Total=%d, want 180", got)
	}
	if got := Total([]int{100, 100}, 0); got != 200 {
		t.Fatalf("Total(no discount)=%d, want 200", got)
	}
	if Money(180) != "$1.80" {
		t.Fatal("Money")
	}
}
