package pkg

import (
	"testing"
)

func TestPadLeft(t *testing.T) {
	if PadLeft("7", 3, '0') != "007" || PadLeft("abcd", 2, ' ') != "abcd" || PadLeft("é", 3, '*') != "**é" {
		t.Fatal("pad")
	}
}
