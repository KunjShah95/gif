package pkg

import (
	"testing"
)

func TestExpand(t *testing.T) {
	v := map[string]string{"A": "1", "AB": "2"}
	if got := Expand("$A-${AB}-$NOPE-x", v); got != "1-2--x" {
		t.Fatalf("%q", got)
	}
}
