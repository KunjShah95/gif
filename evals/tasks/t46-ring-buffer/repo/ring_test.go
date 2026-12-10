package pkg

import (
	"testing"
)

func TestRing(t *testing.T) {
	r := NewRing(3)
	for i := 1; i <= 5; i++ {
		r.Add(i)
	}
	v := r.Values()
	if len(v) != 3 || v[0] != 3 || v[2] != 5 {
		t.Fatal(v)
	}
}
