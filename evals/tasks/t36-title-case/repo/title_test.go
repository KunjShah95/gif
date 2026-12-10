package pkg

import (
	"testing"
)

func TestTitle(t *testing.T) {
	if got := Title("hello WORLD  foo"); got != "Hello World Foo" {
		t.Fatal(got)
	}
	if Title("") != "" {
		t.Fatal("empty")
	}
}
