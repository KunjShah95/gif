package llm

import (
	"context"
	"sort"
	"strconv"
	"strings"
)

// ModelInfo is catalog metadata for a model id: context/output limits,
// capabilities and per-1M-token USD pricing (0 = unknown). The catalog is a
// curated seed merged with the provider's live model list at query time
// (like models.dev); unknown ids fall back to family rules below, then to
// conservative defaults. Verify against the provider before billing decisions.
type ModelInfo struct {
	ID        string
	Name      string
	Provider  string
	Context   int
	Output    int
	ToolCall  bool
	Vision    bool
	Reasoning bool
	CostIn    float64 // USD per 1M input tokens, 0 = unknown
	CostOut   float64 // USD per 1M output tokens, 0 = unknown
}

var modelCatalog = []ModelInfo{
	// OpenAI
	{ID: "gpt-4o", Name: "GPT-4o", Provider: "openai", Context: 128000, Output: 16384, ToolCall: true, Vision: true, CostIn: 2.50, CostOut: 10.00},
	{ID: "gpt-4o-mini", Name: "GPT-4o mini", Provider: "openai", Context: 128000, Output: 16384, ToolCall: true, Vision: true, CostIn: 0.15, CostOut: 0.60},
	{ID: "gpt-4.1", Name: "GPT-4.1", Provider: "openai", Context: 1047576, Output: 32768, ToolCall: true, Vision: true, CostIn: 2.00, CostOut: 8.00},
	{ID: "gpt-4.1-mini", Name: "GPT-4.1 mini", Provider: "openai", Context: 1047576, Output: 32768, ToolCall: true, Vision: true, CostIn: 0.40, CostOut: 1.60},
	// Anthropic (family rules below carry most entries)
	{ID: "claude-3-5-sonnet", Name: "Claude 3.5 Sonnet", Provider: "anthropic", Context: 200000, Output: 8192, ToolCall: true, Vision: true, CostIn: 3.00, CostOut: 15.00},
	{ID: "claude-3-5-haiku", Name: "Claude 3.5 Haiku", Provider: "anthropic", Context: 200000, Output: 8192, ToolCall: true, Vision: true, CostIn: 0.80, CostOut: 4.00},
	// Google
	{ID: "gemini-2.5-pro", Name: "Gemini 2.5 Pro", Provider: "google", Context: 1048576, Output: 65536, ToolCall: true, Vision: true, Reasoning: true, CostIn: 1.25, CostOut: 10.00},
	{ID: "gemini-2.5-flash", Name: "Gemini 2.5 Flash", Provider: "google", Context: 1048576, Output: 65536, ToolCall: true, Vision: true, CostIn: 0.30, CostOut: 2.50},
	{ID: "gemini-2.0-flash", Name: "Gemini 2.0 Flash", Provider: "google", Context: 1048576, Output: 8192, ToolCall: true, Vision: true, CostIn: 0.10, CostOut: 0.40},
	// DeepSeek
	{ID: "deepseek-chat", Name: "DeepSeek Chat (V3)", Provider: "deepseek", Context: 64000, Output: 8192, ToolCall: true, CostIn: 0.27, CostOut: 1.10},
	{ID: "deepseek-reasoner", Name: "DeepSeek Reasoner (R1)", Provider: "deepseek", Context: 64000, Output: 8192, Reasoning: true, CostIn: 0.55, CostOut: 2.19},
	// Mistral
	{ID: "codestral-latest", Name: "Codestral", Provider: "mistral", Context: 256000, Output: 8192, ToolCall: true, CostIn: 0.30, CostOut: 0.90},
}

// vendorProvider maps the vendor segment of an aggregator model id to the
// built-in provider name used by the catalog rules.
var vendorProvider = map[string]string{
	"openai": "openai", "anthropic": "anthropic", "google": "google",
	"x-ai": "xai", "deepseek": "deepseek", "mistralai": "mistral",
	"moonshotai": "kimi", "z-ai": "zai", "zhipuai": "glm",
}

type catalogRule struct {
	prefix    string
	provider  string // "" = any
	context   int
	output    int
	toolCall  bool
	vision    bool
	reasoning bool
}

var catalogRules = []catalogRule{
	{"claude-opus", "anthropic", 200000, 32000, true, true, true},
	{"claude-sonnet", "anthropic", 200000, 64000, true, true, false},
	{"claude-haiku", "anthropic", 200000, 64000, true, true, false},
	{"claude-", "anthropic", 200000, 8192, true, true, false},
	{"gpt-5", "openai", 400000, 128000, true, true, true},
	{"gpt-4", "openai", 128000, 16384, true, true, false},
	{"o4-mini", "openai", 200000, 100000, true, false, true},
	{"gemini-", "google", 1048576, 65536, true, true, false},
	{"grok-", "xai", 131072, 16384, true, true, false},
	{"qwen3-coder", "", 262144, 65536, true, false, false},
	{"qwen2.5-coder", "", 131072, 8192, true, false, false},
	{"qwen3", "", 131072, 32768, true, false, false},
	{"qwen2.5-vl", "", 131072, 8192, true, true, false},
	{"qwen", "", 131072, 8192, true, false, false},
	{"glm-", "glm", 131072, 16384, true, false, false},
	{"glm-", "zai", 131072, 16384, true, false, false},
	{"kimi-k2", "kimi", 262144, 16384, true, false, false},
	{"kimi-", "kimi", 131072, 8192, true, false, false},
	{"deepseek-", "deepseek", 64000, 8192, true, false, false},
	{"devstral", "mistral", 131072, 8192, true, false, false},
	{"mistral-", "mistral", 128000, 8192, true, false, false},
	{"llama", "", 131072, 8192, true, false, false},
	{"lfm", "", 262144, 8192, true, false, false},
}

// CatalogLookup finds metadata for a model id: embedding models are
// recognised first (they cannot chat), then exact catalog entries, then
// the longest matching family prefix rule.
func CatalogLookup(provider, id string) (ModelInfo, bool) {
	lower := strings.ToLower(id)
	prov := strings.ToLower(provider)
	if strings.Contains(lower, "/lfm") || strings.HasPrefix(lower, "lfm") {
		return ModelInfo{ID: id, Name: id, Provider: prov, Context: 262144, Output: 8192, ToolCall: true}, true
	}
	if strings.Contains(lower, "embed") || strings.Contains(lower, "bge-") || strings.Contains(lower, "nomic-") {
		return ModelInfo{ID: id, Provider: prov, Context: 8192, ToolCall: false, Name: id}, true
	}
	// The opt-in models.dev cache (`gif catalog refresh`) is authoritative when
	// it knows the model: real limits and pricing. Looked up with the original
	// provider and full id, before aggregator ids are split below.
	if info, ok := devLookup(prov, id); ok {
		return info, true
	}
	// Aggregators (OpenRouter, Together, GitHub Models, ...) list models as
	// "vendor/model". Match on the bare model name and treat the vendor as the
	// provider, so "openai/gpt-4o-mini" resolves like "gpt-4o-mini".
	bare := lower
	if i := strings.LastIndex(lower, "/"); i > 0 {
		bare = lower[i+1:]
		prov = vendorProvider[lower[:strings.Index(lower, "/")]] // "" when unknown
	}
	best := ModelInfo{}
	bestLen := -1
	for _, m := range modelCatalog {
		if strings.EqualFold(m.ID, bare) && (m.Provider == prov || prov == "") {
			out := m
			out.Provider = provOr(m.Provider, prov)
			return out, true
		}
	}
	for _, r := range catalogRules {
		if r.provider != "" && prov != "" && r.provider != prov {
			continue
		}
		if strings.HasPrefix(bare, r.prefix) && len(r.prefix) > bestLen {
			bestLen = len(r.prefix)
			best = ModelInfo{
				ID: id, Name: id, Provider: provOr(r.provider, prov),
				Context: r.context, Output: r.output,
				ToolCall: r.toolCall, Vision: r.vision, Reasoning: r.reasoning,
			}
		}
	}
	if bestLen >= 0 {
		return best, true
	}
	return ModelInfo{}, false
}

func provOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// ListModelInfos lists a provider's live models enriched with catalog
// metadata (context, capabilities, pricing where known), sorted by id.
func ListModelInfos(ctx context.Context, providerName string) ([]ModelInfo, error) {
	ids, err := ListModelsFor(ctx, providerName)
	if err != nil {
		return nil, err
	}
	p, _ := Lookup(providerName)
	if providerName == "" {
		providerName = p.Name
	}
	out := make([]ModelInfo, 0, len(ids))
	for _, id := range ids {
		if info, ok := CatalogLookup(p.Name, id); ok {
			if info.Provider == "" {
				info.Provider = p.Name
			}
			out = append(out, info)
		} else {
			out = append(out, ModelInfo{ID: id, Name: id, Provider: p.Name})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// ContextStr formats a context window compactly (0 = unknown).
func (m ModelInfo) ContextStr() string {
	switch {
	case m.Context == 0:
		return "—"
	case m.Context >= 1000000:
		return strconv.FormatFloat(float64(m.Context)/1000000, 'f', 0, 64) + "M"
	case m.Context >= 1000:
		return strconv.FormatFloat(float64(m.Context)/1000, 'f', 0, 64) + "k"
	default:
		return strconv.Itoa(m.Context)
	}
}
