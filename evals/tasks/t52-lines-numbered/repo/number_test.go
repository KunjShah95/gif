package pkg

import (
	"testing"
)

func TestNumber(t *testing.T) {
	if got := Number("a\nb\n"); got != "1\ta\n2\tb\n" {
		t.Fatalf("%q", got)
	}
	if got := Number("x"); got != "1\tx" {
		t.Fatalf("%q", got)
	}
}
