package config

import "testing"

func TestFormatterKeyParses(t *testing.T) {
	cfg, err := Parse("formatter: gofmt -w {file}\n")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Formatter != "gofmt -w {file}" {
		t.Fatalf("Formatter = %q", cfg.Formatter)
	}
}
