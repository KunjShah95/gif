package packaging

import (
	"encoding/json"
	"strings"
	"testing"
)

func fakeSums() string {
	var b strings.Builder
	n := 0
	for _, a := range []string{"gif_0.9.0_linux_amd64.tar.gz", "gif_0.9.0_linux_arm64.tar.gz", "gif_0.9.0_darwin_amd64.tar.gz",
		"gif_0.9.0_darwin_arm64.tar.gz", "gif_0.9.0_windows_amd64.zip", "gif_0.9.0_windows_arm64.zip", "checksums.txt.sigstore.json"} {
		n++
		b.WriteString(strings.Repeat(string("0123456789abcdef"[n]), 64) + "  " + a + "\n")
	}
	return b.String()
}

func TestRenderAllManifests(t *testing.T) {
	sums, err := ParseChecksums(fakeSums())
	if err != nil {
		t.Fatal(err)
	}
	out, err := Render("v0.9.0", sums)
	if err != nil {
		t.Fatal(err)
	}
	var scoop struct {
		Version      string
		Architecture map[string]struct{ URL, Hash string }
	}
	if err := json.Unmarshal([]byte(out["scoop/gif.json"]), &scoop); err != nil {
		t.Fatalf("scoop manifest must be valid JSON: %v", err)
	}
	if scoop.Version != "0.9.0" || scoop.Architecture["64bit"].Hash != sums["windows_amd64"] || !strings.HasSuffix(scoop.Architecture["64bit"].URL, "gif_0.9.0_windows_amd64.zip") {
		t.Fatalf("%+v", scoop)
	}
	brew := out["homebrew/gif.rb"]
	for _, k := range []string{"darwin_arm64", "darwin_amd64", "linux_arm64", "linux_amd64"} {
		if !strings.Contains(brew, sums[k]) {
			t.Fatalf("formula missing sha for %s", k)
		}
	}
	if strings.Contains(brew, "{{") || strings.Contains(brew, "<no value>") {
		t.Fatal("unrendered placeholder")
	}
	w := out["winget/KunjShah95.Gif.yaml"]
	if !strings.Contains(w, "PackageVersion: 0.9.0") || !strings.Contains(w, strings.ToUpper(sums["windows_arm64"])) {
		t.Fatalf("winget: %s", w)
	}
}

func TestIncompleteOrMalformedReleasesAreRefused(t *testing.T) {
	if _, err := ParseChecksums("abc  gif_0.9.0_linux_amd64.tar.gz\n"); err == nil {
		t.Fatal("short digest must be refused")
	}
	if _, err := ParseChecksums(strings.Repeat("a", 64) + "  gif_0.9.0_linux_amd64.tar.gz\n"); err == nil {
		t.Fatal("missing archives must be refused")
	}
	if _, err := Render("not-a-version", map[string]string{}); err == nil {
		t.Fatal("bad version")
	}
}

func TestWingetManifestIsValidYAMLWithColonInDescription(t *testing.T) {
	sums, _ := ParseChecksums(fakeSums())
	out, err := Render("v0.9.0", sums)
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range out {
		if strings.HasSuffix(name, ".yaml") && strings.Contains(body, "ShortDescription: Go coding agent harness:") {
			t.Fatalf("%s: unquoted ': ' in ShortDescription makes the manifest invalid YAML", name)
		}
	}
}
