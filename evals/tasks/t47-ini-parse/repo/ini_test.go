package pkg

import (
	"testing"
)

func TestParse(t *testing.T) {
	m := Parse("# c\n; d\n\na = 1\nurl = http://x?q=1\n#b=2")
	if len(m) != 2 || m["a"] != "1" || m["url"] != "http://x?q=1" {
		t.Fatal(m)
	}
}
