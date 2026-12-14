package llm

import (
	"encoding/json"
	"fmt"
)

// wireMessages converts gif's message history into valid OpenAI-style chat
// messages. Strict providers (OpenAI, OpenRouter, Azure, Mistral, ...) require
// that every assistant tool_call is answered by a tool message carrying the
// same tool_call_id, and that a tool message only follows the assistant
// message that made the call. gif's history does not always satisfy that
// (context compaction can drop one side of a pair, resumed sessions and the
// checker nudge carry id-less "tool" messages), so this repairs any shape:
//
//   - an assistant tool_call without a matching tool result is dropped;
//   - a tool message without a matching preceding call is sent as a user
//     message, so its content is never lost;
//   - an assistant message left with neither text nor calls is skipped.
func wireMessages(msgs []Message) []map[string]any {
	var out []map[string]any
	for i := 0; i < len(msgs); i++ {
		m := msgs[i]
		switch {
		case m.Role == "assistant" && len(m.ToolCalls) > 0:
			// The contiguous run of tool messages right after this assistant.
			end := i + 1
			for end < len(msgs) && msgs[end].Role == "tool" {
				end++
			}
			answered := map[string]bool{}
			for _, tm := range msgs[i+1 : end] {
				if tm.ToolCallID != "" {
					answered[tm.ToolCallID] = true
				}
			}
			var calls []map[string]any
			keep := map[string]bool{}
			for _, tc := range m.ToolCalls {
				if tc.ID == "" || !answered[tc.ID] || keep[tc.ID] {
					continue
				}
				keep[tc.ID] = true
				args := string(tc.Args)
				if args == "" || !json.Valid(tc.Args) {
					args = "{}"
				}
				calls = append(calls, map[string]any{
					"id": tc.ID, "type": "function",
					"function": map[string]any{"name": tc.Name, "arguments": args},
				})
			}
			if len(calls) > 0 {
				out = append(out, map[string]any{"role": "assistant", "content": m.Content, "tool_calls": calls})
			} else if m.Content != "" {
				out = append(out, map[string]any{"role": "assistant", "content": m.Content})
			}
			var toolImages []Image
			for _, tm := range msgs[i+1 : end] {
				if keep[tm.ToolCallID] {
					out = append(out, map[string]any{"role": "tool", "tool_call_id": tm.ToolCallID, "content": tm.Content})
					toolImages = append(toolImages, tm.Images...)
				} else {
					out = append(out, contentMessage(Message{Role: "user", Content: tm.Content, Images: tm.Images}))
				}
			}
			if len(toolImages) > 0 {
				// OpenAI-style tool messages are text-only: images a tool
				// returned follow as one user message.
				out = append(out, contentMessage(Message{Role: "user", Content: "Image(s) returned by the tool calls above:", Images: toolImages}))
			}
			i = end - 1
		case m.Role == "tool":
			// orphan: no assistant call in front of it
			out = append(out, map[string]any{"role": "user", "content": m.Content})
		case m.Role == "assistant" && m.Content == "":
			// nothing to say and no calls
		default:
			out = append(out, contentMessage(m))
		}
	}
	return out
}

// contentMessage builds a plain text (or text+image) message.
func contentMessage(m Message) map[string]any {
	if len(m.Images) == 0 {
		return map[string]any{"role": m.Role, "content": m.Content}
	}
	parts := []any{map[string]any{"type": "text", "text": m.Content}}
	for _, im := range m.Images {
		parts = append(parts, map[string]any{
			"type":      "image_url",
			"image_url": map[string]any{"url": im.DataURI()},
		})
	}
	return map[string]any{"role": m.Role, "content": parts}
}

// AssignCallIDs gives every call that lacks a provider-assigned id a stable,
// unique one (call_<turn>_<index>) so its result can be linked back to it.
func AssignCallIDs(turn int, calls []ToolCall) {
	for i := range calls {
		if calls[i].ID == "" {
			calls[i].ID = fmt.Sprintf("call_%d_%d", turn, i)
		}
	}
}
