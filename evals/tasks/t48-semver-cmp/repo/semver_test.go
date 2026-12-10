package pkg

import (
	"testing"
)

func TestCompare(t *testing.T) {
	if Compare("1.10.0", "1.9.0") != 1 || Compare("1.2.3", "1.2.3") != 0 || Compare("0.9.9", "1.0.0") != -1 || Compare("1.2", "1.2.0") != 0 {
		t.Fatal("compare")
	}
}
