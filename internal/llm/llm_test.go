package llm

import (
	"encoding/json"
	"testing"
)

func TestWeightedTokensAndCacheParsing(t *testing.T) {
	u := Usage{TokensIn: 1000, CachedIn: 800, TokensOut: 100}
	if got := u.Weighted(); got != 200+0.2*800+4*100 {
		t.Fatalf("τ = %v", got)
	}
	if (Usage{TokensIn: 10, CachedIn: 99}).Weighted() != 2 {
		t.Fatal("cached can never exceed input")
	}
	for name, raw := range map[string]string{
		"openai":   `{"prompt_tokens":10,"prompt_tokens_details":{"cached_tokens":7}}`,
		"deepseek": `{"prompt_tokens":10,"prompt_cache_hit_tokens":7}`,
		"gateway":  `{"prompt_tokens":10,"cache_read_input_tokens":7}`,
	} {
		var u oaUsage
		if err := json.Unmarshal([]byte(raw), &u); err != nil || u.cached() != 7 {
			t.Fatalf("%s: %v %d", name, err, u.cached())
		}
	}
}
