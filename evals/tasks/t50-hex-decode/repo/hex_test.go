package pkg

import (
	"testing"
)

func TestIsHex(t *testing.T) {
	for in, want := range map[string]bool{"deadBEEF09": true, "xyz": false, "": false, "12g4": false} {
		if IsHex(in) != want {
			t.Fatal(in)
		}
	}
}
