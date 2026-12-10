package pkg

import (
	"testing"
)

func TestTruncate(t *testing.T) {
	if Truncate("hello", 10) != "hello" {
		t.Fatal("short")
	}
	if got := Truncate("hello world", 6); got != "hello…" {
		t.Fatal(got)
	}
	if got := Truncate("héllo wörld", 6); got != "héllo…" {
		t.Fatal(got)
	}
}
