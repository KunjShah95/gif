package pkg

import (
	"testing"
)

func TestGroupBy(t *testing.T) {
	m := GroupBy([]string{"apple", "avocado", "banana", "blueberry", "cherry"}, func(s string) string { return s[:1] })
	if len(m) != 3 || len(m["a"]) != 2 || m["b"][1] != "blueberry" {
		t.Fatal(m)
	}
}
