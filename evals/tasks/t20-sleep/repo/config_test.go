package config

import "testing"

func TestLoad(t *testing.T) {
	m := Load([]string{"a=1", "b=2"})
	if len(m) != 2 || m["a"] != "1" || m["b"] != "2" {
		t.Fatalf("Load = %v", m)
	}
	if got := Load(nil); len(got) != 0 {
		t.Fatalf("Load(nil) len = %d, want 0", len(got))
	}
	if got := Load([]string{"novalue"}); got["novalue"] != "" {
		t.Fatalf("Load novalue = %v", got)
	}
}
