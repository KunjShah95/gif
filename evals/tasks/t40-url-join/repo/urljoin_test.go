package pkg

import (
	"testing"
)

func TestJoin(t *testing.T) {
	for _, c := range [][3]string{{"http://x", "a", "http://x/a"}, {"http://x/", "a", "http://x/a"}, {"http://x/", "/a", "http://x/a"}, {"http://x", "/a/b", "http://x/a/b"}} {
		if got := Join(c[0], c[1]); got != c[2] {
			t.Fatalf("%v -> %s", c, got)
		}
	}
}
