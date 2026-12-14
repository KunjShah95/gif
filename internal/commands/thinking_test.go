package commands

import (
	"context"
	"strings"
	"testing"
)

func TestThinkingSlashCycleAndSet(t *testing.T) {
	st := &State{}
	cb := Callbacks{}
	next := func(line string) string {
		t.Helper()
		res, err := Execute(context.Background(), st, cb, line)
		if err != nil {
			t.Fatal(err)
		}
		return res.Output
	}
	if out := next("/thinking"); !strings.Contains(out, "thinking: off") || st.Thinking != "off" {
		t.Fatalf("cycle from unset: %q state=%q", out, st.Thinking)
	}
	if out := next("/thinking"); !strings.Contains(out, "thinking: minimal") {
		t.Fatalf("second cycle: %q", out)
	}
	if out := next("/thinking high"); !strings.Contains(out, "thinking set: high") || st.Thinking != "high" {
		t.Fatalf("set high: %q state=%q", out, st.Thinking)
	}
	if out := next("/thinking bogus"); !strings.Contains(out, "invalid level") || st.Thinking != "high" {
		t.Fatalf("invalid must not change state: %q state=%q", out, st.Thinking)
	}
	if out := next("/status"); !strings.Contains(out, "thinking=high") {
		t.Fatalf("status must show thinking: %q", out)
	}
	if got := NextThinking("max"); got != "off" {
		t.Fatalf("NextThinking(max) = %q, want off", got)
	}
	if got := NextThinking("bogus"); got != "off" {
		t.Fatalf("NextThinking(bogus) = %q, want off", got)
	}
}
