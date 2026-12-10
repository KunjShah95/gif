package pkg

import (
	"testing"
)

func TestReverse(t *testing.T) {
	if got := Reverse("abc"); got != "cba" {
		t.Fatal(got)
	}
	if got := Reverse("héllo"); got != "olléh" {
		t.Fatal(got)
	}
}
