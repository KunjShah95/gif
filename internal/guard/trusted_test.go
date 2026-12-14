package guard

import (
	"encoding/json"
	"testing"
)

func TestTrustedToolsAllowByName(t *testing.T) {
	args := json.RawMessage(`{"n":21}`)
	p := Policy{Root: t.TempDir(), TrustedTools: map[string]bool{"double": true}}
	dec, _ := p.Check("double", args)
	if dec != Allow {
		t.Fatalf("trusted extension tool must allow, got %v", dec)
	}
	// Without the trust mark, the same name Asks (untrusted external tool).
	p2 := Policy{Root: t.TempDir(), ExtraTools: map[string]bool{"double": true}}
	dec, _ = p2.Check("double", args)
	if dec != Ask {
		t.Fatalf("untrusted external tool must ask, got %v", dec)
	}
}
