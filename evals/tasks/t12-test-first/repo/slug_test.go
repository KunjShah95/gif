package slug

import "testing"

func TestLower(t *testing.T) {
	if Slugify("ABC") != "abc" {
		t.Fatal("lower")
	}
}
