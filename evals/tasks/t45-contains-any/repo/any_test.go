package pkg

import (
	"testing"
)

func TestContainsAny(t *testing.T) {
	if !ContainsAny("Hello World", []string{"xyz", "WORLD"}) {
		t.Fatal("case")
	}
	if ContainsAny("abc", nil) || ContainsAny("abc", []string{""}) {
		t.Fatal("empty")
	}
}
