package llm

import "testing"

func TestCatalogLookupVendorPrefixedIDs(t *testing.T) {
	cases := []struct {
		prov, id   string
		wantCtx    int
		wantTools  bool
		wantCostIn float64
	}{
		{"openrouter", "openai/gpt-4o-mini", 128000, true, 0.15},
		{"openrouter", "openai/gpt-4o-mini:free", 128000, true, 0},
		{"openrouter", "anthropic/claude-sonnet-4", 200000, true, 0},
		{"openrouter", "google/gemini-2.5-flash", 1048576, true, 0.30},
		{"openrouter", "x-ai/grok-4", 131072, true, 0},
		{"huggingface", "Qwen/Qwen2.5-Coder-32B-Instruct", 131072, true, 0},
	}
	for _, c := range cases {
		info, ok := CatalogLookup(c.prov, c.id)
		if !ok || info.Context != c.wantCtx || info.ToolCall != c.wantTools {
			t.Errorf("%s %s: ok=%v ctx=%d tools=%v", c.prov, c.id, ok, info.Context, info.ToolCall)
		}
		if c.wantCostIn > 0 && info.CostIn != c.wantCostIn {
			t.Errorf("%s %s: costIn=%v want %v", c.prov, c.id, info.CostIn, c.wantCostIn)
		}
	}
}

func TestCatalogLookupPlainIDsUnchanged(t *testing.T) {
	if info, ok := CatalogLookup("openai", "gpt-4o"); !ok || info.CostIn != 2.50 {
		t.Fatalf("plain id regressed: %+v ok=%v", info, ok)
	}
	if _, ok := CatalogLookup("ollama", "qwen2.5-coder:7b"); !ok {
		t.Fatal("ollama tag id should still resolve")
	}
}
