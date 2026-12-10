package pkg

import (
	"errors"
	"testing"
)

func TestLoad(t *testing.T) {
	_, err := Load("x", map[string]string{})
	if !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if v, err := Load("a", map[string]string{"a": "1"}); err != nil || v != "1" {
		t.Fatal(v, err)
	}
}
