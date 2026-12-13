package llm

import (
	"encoding/json"
	"testing"
)

func roles(ms []map[string]any) []string {
	var r []string
	for _, m := range ms {
		r = append(r, m["role"].(string))
	}
	return r
}

func TestWireMessagesLinksToolResultsToCalls(t *testing.T) {
	msgs := []Message{
		{Role: "user", Content: "fix it"},
		{Role: "assistant", Content: "reading", ToolCalls: []ToolCall{
			{ID: "c1", Name: "read_file", Args: json.RawMessage(`{"path":"a.go"}`)},
			{ID: "c2", Name: "list_dir", Args: nil},
		}},
		{Role: "tool", Content: "file a", ToolCallID: "c1"},
		{Role: "tool", Content: "dir", ToolCallID: "c2"},
	}
	w := wireMessages(msgs)
	if got := roles(w); len(got) != 4 || got[1] != "assistant" || got[2] != "tool" || got[3] != "tool" {
		t.Fatalf("roles=%v", got)
	}
	calls := w[1]["tool_calls"].([]map[string]any)
	if len(calls) != 2 || calls[0]["id"] != "c1" {
		t.Fatalf("calls=%v", calls)
	}
	if args := calls[1]["function"].(map[string]any)["arguments"]; args != "{}" {
		t.Fatalf("empty args must be {}: %v", args)
	}
	if w[2]["tool_call_id"] != "c1" || w[3]["tool_call_id"] != "c2" {
		t.Fatalf("ids not linked: %v %v", w[2], w[3])
	}
}

func TestWireMessagesRepairsBrokenHistory(t *testing.T) {
	msgs := []Message{
		{Role: "user", Content: "task"},
		// compaction dropped c1's result: the call must be dropped, text kept
		{Role: "assistant", Content: "thinking", ToolCalls: []ToolCall{{ID: "c1", Name: "x", Args: json.RawMessage(`{}`)}}},
		{Role: "user", Content: "[context compacted]"},
		// orphan tool messages (legacy history, checker nudge) become user messages
		{Role: "tool", Content: "legacy result"},
		{Role: "tool", Content: "stale", ToolCallID: "gone"},
		// assistant with only a dropped call and no text is skipped entirely
		{Role: "assistant", ToolCalls: []ToolCall{{ID: "c9", Name: "y"}}},
		{Role: "user", Content: "next"},
	}
	w := wireMessages(msgs)
	for _, m := range w {
		if m["role"] == "tool" {
			t.Fatalf("no tool message may survive without a live call: %v", w)
		}
		if _, has := m["tool_calls"]; has {
			t.Fatalf("dangling tool_calls survived: %v", m)
		}
	}
	want := []string{"user", "assistant", "user", "user", "user", "user"}
	got := roles(w)
	if len(got) != len(want) {
		t.Fatalf("roles=%v want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("roles=%v want %v", got, want)
		}
	}
	// the orphan content is preserved, never lost
	found := false
	for _, m := range w {
		if m["content"] == "legacy result" {
			found = true
		}
	}
	if !found {
		t.Fatal("orphan tool content lost")
	}
}

func TestAssignCallIDsUniqueAndStable(t *testing.T) {
	calls := []ToolCall{{Name: "a"}, {ID: "provider", Name: "b"}, {Name: "c"}}
	AssignCallIDs(3, calls)
	if calls[0].ID != "call_3_0" || calls[1].ID != "provider" || calls[2].ID != "call_3_2" {
		t.Fatalf("ids=%v", calls)
	}
}
