package pkg

import (
	"testing"
)

func TestParseBool(t *testing.T) {
	for in, want := range map[string]bool{"TRUE": true, " yes ": true, "On": true, "off": false, "0": false} {
		if got, err := ParseBool(in); err != nil || got != want {
			t.Fatalf("%q: %v %v", in, got, err)
		}
	}
	if _, err := ParseBool("maybe"); err == nil {
		t.Fatal("want error")
	}
}
