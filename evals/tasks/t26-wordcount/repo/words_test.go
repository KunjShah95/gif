package pkg

import (
	"testing"
)

func TestWordCount(t *testing.T) {
	m := WordCount("The cat. the CAT, a cat!")
	if m["the"] != 2 || m["cat"] != 3 || m["a"] != 1 || len(m) != 3 {
		t.Fatal(m)
	}
}
