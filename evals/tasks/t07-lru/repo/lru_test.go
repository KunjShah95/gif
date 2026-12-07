package lru

import "testing"

func TestLRUEviction(t *testing.T) {
	c := New(2)
	c.Put("a", "1")
	c.Put("b", "2")
	if v, ok := c.Get("a"); !ok || v != "1" {
		t.Fatalf("a = %q %v", v, ok)
	}
	c.Put("c", "3") // b is now the least recently used
	if _, ok := c.Get("b"); ok {
		t.Error("b should have been evicted")
	}
	if v, ok := c.Get("a"); !ok || v != "1" {
		t.Error("a was evicted early")
	}
	if v, ok := c.Get("c"); !ok || v != "3" {
		t.Error("c missing")
	}
	c.Put("a", "9") // update, no new entry
	if c.Len() != 2 {
		t.Fatalf("len = %d", c.Len())
	}
	if v, _ := c.Get("a"); v != "9" {
		t.Fatalf("a = %q", v)
	}
	z := New(0)
	z.Put("x", "y")
	if z.Len() != 0 {
		t.Fatalf("zero-capacity len = %d", z.Len())
	}
}
