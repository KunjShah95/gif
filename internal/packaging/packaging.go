// Package packaging renders the Homebrew formula, Scoop manifest and Winget
// manifest for a release from its signed checksums.txt, so the package
// managers always point at the exact archives the release workflow built.
package packaging

import (
	"bytes"
	"embed"
	"fmt"
	"regexp"
	"strings"
	"text/template"
)

//go:embed templates/*.tmpl
var tmplFS embed.FS

// Files maps output file name → template.
var Files = map[string]string{
	"homebrew/gif.rb":            "templates/gif.rb.tmpl",
	"scoop/gif.json":             "templates/gif.json.tmpl",
	"winget/KunjShah95.Gif.yaml": "templates/winget.yaml.tmpl",
}

var archiveRe = regexp.MustCompile(`^gif_[0-9][^_]*_(linux|darwin|windows)_(amd64|arm64)\.(?:tar\.gz|zip)$`)
var shaRe = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)

// ParseChecksums reads goreleaser's checksums.txt ("<sha256>  <file>") into
// {"linux_amd64": sha, ...}. Every one of the six archives must be present
// with a well-formed digest, otherwise the release is incomplete.
func ParseChecksums(text string) (map[string]string, error) {
	out := map[string]string{}
	for _, ln := range strings.Split(text, "\n") {
		f := strings.Fields(ln)
		if len(f) != 2 {
			continue
		}
		m := archiveRe.FindStringSubmatch(f[1])
		if m == nil {
			continue
		}
		if !shaRe.MatchString(f[0]) {
			return nil, fmt.Errorf("malformed sha256 for %s", f[1])
		}
		out[m[1]+"_"+m[2]] = strings.ToLower(f[0])
	}
	for _, k := range []string{"linux_amd64", "linux_arm64", "darwin_amd64", "darwin_arm64", "windows_amd64", "windows_arm64"} {
		if out[k] == "" {
			return nil, fmt.Errorf("checksums.txt has no archive for %s", k)
		}
	}
	return out, nil
}

// Render returns file name → rendered content for a version (no leading v).
func Render(version string, sums map[string]string) (map[string]string, error) {
	version = strings.TrimPrefix(version, "v")
	if !regexp.MustCompile(`^\d+\.\d+\.\d+([-+][0-9A-Za-z.-]+)?$`).MatchString(version) {
		return nil, fmt.Errorf("version %q is not semver", version)
	}
	upper := map[string]string{}
	for k, v := range sums {
		upper[k] = strings.ToUpper(v)
	}
	data := map[string]any{"Version": version, "SHA": sums, "SHA256Upper": upper}
	out := map[string]string{}
	for name, path := range Files {
		raw, err := tmplFS.ReadFile(path)
		if err != nil {
			return nil, err
		}
		t, err := template.New(name).Option("missingkey=error").Parse(string(raw))
		if err != nil {
			return nil, err
		}
		var b bytes.Buffer
		if err := t.Execute(&b, data); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		out[name] = b.String()
	}
	return out, nil
}
