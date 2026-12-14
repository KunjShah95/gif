package commands

import (
	"context"
	"testing"
)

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

func TestThinkingCommand(t *testing.T) {
	defer SetThinking("")
	st := &State{}
	if r, _ := Execute(context.Background(), st, Callbacks{}, "/thinking high"); Thinking() != "high" {
		t.Fatalf("set failed: %+v", r)
	}
	if r, _ := Execute(context.Background(), st, Callbacks{}, "/thinking turbo"); Thinking() != "high" || r.Output == "" {
		t.Fatal("invalid level must not change the setting")
	}
	Execute(context.Background(), st, Callbacks{}, "/thinking default")
	if Thinking() != "" {
		t.Fatal("default must clear")
	}
}

func TestPublishSelection(t *testing.T) {
	PublishSelection("anthropic", "claude-opus-5-5")
	if s := Selected(); s.Provider != "anthropic" || s.Model != "claude-opus-5-5" {
		t.Fatalf("%+v", s)
	}
}
