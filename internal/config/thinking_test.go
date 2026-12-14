package config

import "testing"

func TestThinkingKeyParses(t *testing.T) {
	cfg, err := Parse("model: m\nthinking: high\n")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Thinking != "high" {
		t.Fatalf("Thinking = %q, want high", cfg.Thinking)
	}
}
