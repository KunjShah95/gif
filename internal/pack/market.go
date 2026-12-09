package pack

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// ---- semver + constraints ----

// Version is a parsed x.y.z (pre-release suffixes sort below the release).
type Version struct {
	Major, Minor, Patch int
	Pre                 string
}

func ParseVersion(s string) (Version, error) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	m := regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?(?:\+[0-9A-Za-z.-]+)?$`).FindStringSubmatch(s)
	if m == nil {
		return Version{}, fmt.Errorf("%q is not semver", s)
	}
	a, _ := strconv.Atoi(m[1])
	b, _ := strconv.Atoi(m[2])
	c, _ := strconv.Atoi(m[3])
	return Version{a, b, c, m[4]}, nil
}

// Cmp returns -1, 0 or 1.
func (v Version) Cmp(o Version) int {
	for _, p := range [][2]int{{v.Major, o.Major}, {v.Minor, o.Minor}, {v.Patch, o.Patch}} {
		if p[0] != p[1] {
			if p[0] < p[1] {
				return -1
			}
			return 1
		}
	}
	switch {
	case v.Pre == o.Pre:
		return 0
	case v.Pre == "":
		return 1
	case o.Pre == "":
		return -1
	case v.Pre < o.Pre:
		return -1
	}
	return 1
}

func (v Version) String() string {
	s := fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
	if v.Pre != "" {
		s += "-" + v.Pre
	}
	return s
}

// Satisfies evaluates a constraint: "" or "*" (any), exact "1.2.3", "^1.2.3"
// (same major), "~1.2.3" (same minor), and space-separated comparisons
// (">=1.0.0 <2.0.0"). Pre-releases only satisfy constraints that name one.
func Satisfies(version, constraint string) (bool, error) {
	v, err := ParseVersion(version)
	if err != nil {
		return false, err
	}
	constraint = strings.TrimSpace(constraint)
	if constraint == "" || constraint == "*" {
		return v.Pre == "", nil
	}
	allowPre := strings.Contains(constraint, "-")
	if v.Pre != "" && !allowPre {
		return false, nil
	}
	for _, part := range strings.Fields(constraint) {
		op, rest := "=", part
		for _, o := range []string{">=", "<=", ">", "<", "^", "~", "="} {
			if strings.HasPrefix(part, o) {
				op, rest = o, strings.TrimPrefix(part, o)
				break
			}
		}
		c, err := ParseVersion(rest)
		if err != nil {
			return false, fmt.Errorf("constraint %q: %w", part, err)
		}
		cmp := v.Cmp(c)
		ok := false
		switch op {
		case "=":
			ok = cmp == 0
		case ">":
			ok = cmp > 0
		case ">=":
			ok = cmp >= 0
		case "<":
			ok = cmp < 0
		case "<=":
			ok = cmp <= 0
		case "^":
			ok = cmp >= 0 && v.Major == c.Major
		case "~":
			ok = cmp >= 0 && v.Major == c.Major && v.Minor == c.Minor
		}
		if !ok {
			return false, nil
		}
	}
	return true, nil
}

// ---- catalog index ----

// Entry is one published package version.
type Entry struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
	Source      string `json:"source"`           // directory or https git URL
	SHA256      string `json:"sha256,omitempty"` // tree digest (see Digest)
	Sig         string `json:"sig,omitempty"`    // base64 ed25519 over SignedText
}

// Index is the catalog file: either a bare JSON array of entries or
// {"packages":[...]}.
type Index struct{ Packages []Entry }

func ParseIndex(data []byte) (Index, error) {
	var arr []Entry
	if json.Unmarshal(data, &arr) == nil {
		return Index{arr}, nil
	}
	var obj struct {
		Packages []Entry `json:"packages"`
	}
	if err := json.Unmarshal(data, &obj); err != nil {
		return Index{}, fmt.Errorf("catalog is neither an array nor {\"packages\":[...]}: %w", err)
	}
	return Index{obj.Packages}, nil
}

// Select picks the highest version of name satisfying constraint.
func (ix Index) Select(name, constraint string) (Entry, error) {
	var best Entry
	var bestV Version
	found := false
	for _, e := range ix.Packages {
		if e.Name != name {
			continue
		}
		ok, err := Satisfies(e.Version, constraint)
		if err != nil || !ok {
			continue
		}
		v, _ := ParseVersion(e.Version)
		if !found || v.Cmp(bestV) > 0 {
			best, bestV, found = e, v, true
		}
	}
	if !found {
		return Entry{}, fmt.Errorf("no version of %q satisfies %q in the catalog", name, constraint)
	}
	return best, nil
}

// ---- integrity ----

// Digest is the deterministic tree digest of a package directory: sha256
// over the sorted "<path>\0<sha256(file)>\n" lines. .git and installed.json
// are excluded so a clone and an installed copy digest the same.
func Digest(dir string) (string, error) {
	var lines []string
	err := filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		if info.IsDir() {
			if rel == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if rel == "installed.json" {
			return nil
		}
		b, rerr := os.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		h := sha256.Sum256(b)
		lines = append(lines, rel+"\x00"+hex.EncodeToString(h[:])+"\n")
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "")))
	return hex.EncodeToString(sum[:]), nil
}

// SignedText is what a publisher signs.
func SignedText(name, version, digest string) []byte {
	return []byte("gif-package:" + name + "@" + version + ":" + digest)
}

// Verify checks a fetched package directory against its catalog entry: the
// tree digest must match, the manifest must agree with the entry's name and
// version, and — when trustedKeys is non-empty — the entry must carry a valid
// ed25519 signature from one of them.
func Verify(dir string, e Entry, trustedKeys []ed25519.PublicKey) error {
	if e.SHA256 == "" {
		return fmt.Errorf("catalog entry %s@%s has no sha256: refusing unverifiable package", e.Name, e.Version)
	}
	got, err := Digest(dir)
	if err != nil {
		return err
	}
	if !strings.EqualFold(got, e.SHA256) {
		return fmt.Errorf("integrity check failed for %s@%s: digest %s does not match catalog %s", e.Name, e.Version, got, e.SHA256)
	}
	m, errs := LoadManifest(dir)
	if len(errs) > 0 {
		return fmt.Errorf("invalid package: %s", strings.Join(errs, "; "))
	}
	if m.Name != e.Name || m.Version != e.Version {
		return fmt.Errorf("manifest says %s@%s but catalog entry is %s@%s", m.Name, m.Version, e.Name, e.Version)
	}
	if len(trustedKeys) > 0 {
		sig, derr := base64.StdEncoding.DecodeString(e.Sig)
		if derr != nil || len(sig) != ed25519.SignatureSize {
			return fmt.Errorf("%s@%s is not signed (a trusted key was supplied, so a signature is required)", e.Name, e.Version)
		}
		ok := false
		for _, k := range trustedKeys {
			if ed25519.Verify(k, SignedText(e.Name, e.Version, got), sig) {
				ok = true
				break
			}
		}
		if !ok {
			return fmt.Errorf("signature on %s@%s does not match any trusted key", e.Name, e.Version)
		}
	}
	return nil
}

// ParseKeys reads base64 ed25519 public keys (one per line, '#' comments).
func ParseKeys(text string) ([]ed25519.PublicKey, error) {
	var out []ed25519.PublicKey
	for _, ln := range strings.Split(text, "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" || strings.HasPrefix(ln, "#") {
			continue
		}
		b, err := base64.StdEncoding.DecodeString(ln)
		if err != nil || len(b) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("bad public key %q", ln)
		}
		out = append(out, ed25519.PublicKey(b))
	}
	return out, nil
}
