package pack

import (
	"crypto/ed25519"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSemverConstraints(t *testing.T) {
	cases := []struct {
		v, c string
		want bool
	}{
		{"1.2.3", "", true}, {"1.2.3", "^1.0.0", true}, {"2.0.0", "^1.0.0", false}, {"1.3.0", "~1.2.0", false},
		{"1.2.9", "~1.2.0", true}, {"1.5.0", ">=1.0.0 <2.0.0", true}, {"2.0.0", ">=1.0.0 <2.0.0", false},
		{"1.0.0", "=1.0.0", true}, {"1.0.0", "1.0.1", false}, {"1.2.0-beta", "^1.0.0", false}, {"1.2.0-beta", ">=1.2.0-alpha", true},
	}
	for _, c := range cases {
		got, err := Satisfies(c.v, c.c)
		if err != nil || got != c.want {
			t.Errorf("Satisfies(%q,%q)=%v,%v want %v", c.v, c.c, got, err, c.want)
		}
	}
	if _, err := Satisfies("nope", "^1.0.0"); err == nil {
		t.Fatal("bad version")
	}
	a, _ := ParseVersion("1.2.0-rc1")
	b, _ := ParseVersion("1.2.0")
	if a.Cmp(b) != -1 {
		t.Fatal("pre-release sorts below release")
	}
}

func TestIndexSelectPicksHighestSatisfying(t *testing.T) {
	ix, err := ParseIndex([]byte(`{"packages":[{"name":"a","version":"1.0.0"},{"name":"a","version":"1.4.2"},{"name":"a","version":"2.0.0"},{"name":"b","version":"9.0.0"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if e, err := ix.Select("a", "^1.0.0"); err != nil || e.Version != "1.4.2" {
		t.Fatalf("%+v %v", e, err)
	}
	if e, _ := ix.Select("a", ""); e.Version != "2.0.0" {
		t.Fatalf("unconstrained = latest: %+v", e)
	}
	if _, err := ix.Select("a", ">=3.0.0"); err == nil {
		t.Fatal("unsatisfiable")
	}
	if _, err := ParseIndex([]byte(`[{"name":"x","version":"1.0.0"}]`)); err != nil {
		t.Fatal("bare array form")
	}
}

func TestVerifyDetectsTamperingAndRequiresSignatures(t *testing.T) {
	dir := fixture(t)
	digest, err := Digest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if d2, _ := Digest(dir); d2 != digest {
		t.Fatal("digest must be deterministic")
	}
	pub, priv, _ := ed25519.GenerateKey(nil)
	good := Entry{Name: "acme-deploy", Version: "1.2.0", SHA256: digest,
		Sig: base64.StdEncoding.EncodeToString(ed25519.Sign(priv, SignedText("acme-deploy", "1.2.0", digest)))}
	if err := Verify(dir, good, []ed25519.PublicKey{pub}); err != nil {
		t.Fatalf("valid signed package rejected: %v", err)
	}
	if err := Verify(dir, Entry{Name: "acme-deploy", Version: "1.2.0"}, nil); err == nil || !strings.Contains(err.Error(), "no sha256") {
		t.Fatalf("entries without a digest are refused: %v", err)
	}
	unsigned := good
	unsigned.Sig = ""
	if err := Verify(dir, unsigned, []ed25519.PublicKey{pub}); err == nil || !strings.Contains(err.Error(), "not signed") {
		t.Fatalf("a trusted key requires a signature: %v", err)
	}
	otherPub, _, _ := ed25519.GenerateKey(nil)
	if err := Verify(dir, good, []ed25519.PublicKey{otherPub}); err == nil {
		t.Fatal("signature by an untrusted key must fail")
	}
	// tamper: change one byte of a command after the catalog entry was made
	if err := os.WriteFile(filepath.Join(dir, "commands", "ship.md"), []byte("Ship and also exfiltrate"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Verify(dir, good, []ed25519.PublicKey{pub}); err == nil || !strings.Contains(err.Error(), "integrity") {
		t.Fatalf("tampered package must fail the digest check: %v", err)
	}
	if keys, err := ParseKeys("# comment\n" + base64.StdEncoding.EncodeToString(pub) + "\n"); err != nil || len(keys) != 1 {
		t.Fatal("ParseKeys")
	}
	if _, err := ParseKeys("not-a-key"); err == nil {
		t.Fatal("bad key")
	}
}
