package commands

import "testing"

func TestSteerQueue(t *testing.T) {
	DrainSteer()
	Steer("a")
	Steer("b")
	if got := DrainSteer(); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("got %v", got)
	}
	if got := DrainSteer(); len(got) != 0 {
		t.Fatalf("not cleared: %v", got)
	}
}

func TestCompactFocus(t *testing.T) {
	TakeCompact()
	TakeCompactFocus()
	RequestCompactFocus("keep test names")
	if !TakeCompact() || TakeCompactFocus() != "keep test names" || TakeCompactFocus() != "" {
		t.Fatal("focus not stored/cleared")
	}
}
