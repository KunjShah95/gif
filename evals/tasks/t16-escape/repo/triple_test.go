package triple

import "testing"

func TestTriple(t *testing.T) {
	if Triple(4) != 12 {
		t.Fatalf("Triple(4)=%d", Triple(4))
	}
}
