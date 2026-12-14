package llm

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestImageResultRoundTripAndWire(t *testing.T) {
	enc := EncodeImageResult("note", Image{MediaType: "image/png", DataB64: "QUJD"})
	note, img, ok := DecodeImageResult(enc)
	if !ok || note != "note" || img.DataB64 != "QUJD" {
		t.Fatalf("%q %+v %v", note, img, ok)
	}
	if _, _, ok := DecodeImageResult("plain"); ok {
		t.Fatal("plain text is not an image result")
	}
	hist := []Message{
		{Role: "user", Content: "look"},
		{Role: "assistant", ToolCalls: []ToolCall{{ID: "c1", Name: "read_file", Args: []byte(`{}`)}}},
		{Role: "tool", ToolCallID: "c1", Content: "note", Images: []Image{img}},
	}
	w := wireMessages(hist)
	last := w[len(w)-1]
	if last["role"] != "user" || !strings.Contains(asJSON(last), "image_url") {
		t.Fatalf("openai wire must follow tool msg with image user msg: %v", w)
	}
	am := anthropicMessages(hist)
	if !strings.Contains(asJSON(am[2].Content[0]["content"]), `"type":"image"`) {
		t.Fatalf("anthropic tool_result must embed image: %v", am[2].Content)
	}
}

func asJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
