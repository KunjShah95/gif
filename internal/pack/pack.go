// Package pack is the leverage layer from the MiniMax Code report (§5):
// versioned plugin packages that bundle skills, slash commands, hooks and MCP
// servers behind one manifest, with a deterministic validator, install /
// list / remove, and a holding-cost report (what a package costs in context
// every turn versus what it saves when used).
//
// A package is a directory with gif-package.json:
//
//	{"name":"acme-deploy","version":"1.0.0","description":"...",
//	 "skills":["skills/deploy"],"commands":["commands/ship.md"],
//	 "hooks":"hooks.json","mcp_servers":[{"name":"x","command":"x-mcp"}]}
package pack

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/KunjShah95/gif/internal/learn"
)

const ManifestName = "gif-package.json"

const maxPackageBytes = 1 << 20

var (
	nameRE   = regexp.MustCompile(`^[a-z][a-z0-9-]{1,40}$`)
	semverRE = regexp.MustCompile(`^\d+\.\d+\.\d+([-+][0-9A-Za-z.-]+)?$`)
)

type MCPServer struct {
	Name    string   `json:"name"`
	Command string   `json:"command,omitempty"`
	Args    []string `json:"args,omitempty"`
	URL     string   `json:"url,omitempty"`
}

// Manifest describes a package.
type Manifest struct {
	Name        string      `json:"name"`
	Version     string      `json:"version"`
	Description string      `json:"description"`
	Skills      []string    `json:"skills,omitempty"`   // directories containing SKILL.md
	Commands    []string    `json:"commands,omitempty"` // .md prompt templates
	Hooks       string      `json:"hooks,omitempty"`    // hooks.json
	MCPServers  []MCPServer `json:"mcp_servers,omitempty"`
}

// Installed records where a package came from and what it put where.
type Installed struct {
	Manifest
	Source    string    `json:"source"`
	Scope     string    `json:"scope"` // workspace | user
	Installed time.Time `json:"installed"`
	// SkillNames are the .gif/skills entries this package owns (removed with it).
	SkillNames []string `json:"skill_names,omitempty"`
	// Set for catalog installs so `gif package update` can find newer versions.
	Catalog    string `json:"catalog,omitempty"`
	Constraint string `json:"constraint,omitempty"`
	Digest     string `json:"digest,omitempty"`
}

// Root returns the packages directory for a scope root (workspace or home).
func Root(base string) string { return filepath.Join(base, ".gif", "packages") }

func within(base, rel string) (string, error) {
	if rel == "" || filepath.IsAbs(rel) || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, `\`) || filepath.VolumeName(rel) != "" {
		return "", fmt.Errorf("path %q must be relative", rel)
	}
	p := filepath.Join(base, filepath.FromSlash(rel))
	r, err := filepath.Rel(base, p)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path %q escapes the package", rel)
	}
	return p, nil
}

// LoadManifest reads and validates dir/gif-package.json. The check is
// deterministic and offline: it never executes anything from the package.
func LoadManifest(dir string) (Manifest, []string) {
	var m Manifest
	data, err := os.ReadFile(filepath.Join(dir, ManifestName))
	if err != nil {
		return m, []string{"missing " + ManifestName}
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return m, []string{ManifestName + ": " + err.Error()}
	}
	var errs []string
	bad := func(f string, a ...any) { errs = append(errs, fmt.Sprintf(f, a...)) }
	if !nameRE.MatchString(m.Name) {
		bad("name %q must match %s", m.Name, nameRE)
	}
	if !semverRE.MatchString(m.Version) {
		bad("version %q is not semver (x.y.z)", m.Version)
	}
	if strings.TrimSpace(m.Description) == "" || len(m.Description) > 200 {
		bad("description is required and must be ≤200 chars")
	}
	if len(m.Skills)+len(m.Commands)+len(m.MCPServers) == 0 && m.Hooks == "" {
		bad("package contributes nothing (no skills, commands, hooks or mcp_servers)")
	}
	var total int64
	_ = filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			total += info.Size()
			if info.Mode()&os.ModeSymlink != 0 {
				bad("symlink %s is not allowed", p)
			}
		}
		return nil
	})
	if total > maxPackageBytes {
		bad("package is %d bytes; limit %d", total, maxPackageBytes)
	}
	seen := map[string]bool{}
	for _, s := range m.Skills {
		p, err := within(dir, s)
		if err != nil {
			bad("skill %v", err)
			continue
		}
		name := filepath.Base(p)
		if seen[name] {
			bad("duplicate skill %q", name)
		}
		seen[name] = true
		body, rerr := os.ReadFile(filepath.Join(p, "SKILL.md"))
		if rerr != nil {
			bad("skill %s has no SKILL.md", s)
			continue
		}
		if verr := learn.ValidateText(string(body)); verr != nil {
			bad("skill %s: %v", s, verr)
		}
		// full parse check through the real loader in a scratch workspace
		scratch, _ := os.MkdirTemp("", "gif-pack-validate-*")
		dst := filepath.Join(scratch, ".gif", "skills", name)
		_ = os.MkdirAll(dst, 0o755)
		_ = os.WriteFile(filepath.Join(dst, "SKILL.md"), body, 0o644)
		if _, lerr := learn.LoadSkill(scratch, name); lerr != nil {
			bad("skill %s: %v", s, lerr)
		}
		_ = os.RemoveAll(scratch)
	}
	for _, c := range m.Commands {
		p, err := within(dir, c)
		if err != nil {
			bad("command %v", err)
			continue
		}
		if !strings.HasSuffix(c, ".md") {
			bad("command %s must be a .md file", c)
		} else if b, rerr := os.ReadFile(p); rerr != nil {
			bad("command %s: %v", c, rerr)
		} else if verr := learn.ValidateText(string(b)); verr != nil {
			bad("command %s: %v", c, verr)
		}
	}
	if m.Hooks != "" {
		if p, err := within(dir, m.Hooks); err != nil {
			bad("hooks %v", err)
		} else if b, rerr := os.ReadFile(p); rerr != nil {
			bad("hooks: %v", rerr)
		} else {
			var h map[string]json.RawMessage
			if json.Unmarshal(b, &h) != nil {
				bad("hooks file is not valid JSON")
			}
			for k := range h {
				if k != "PreToolUse" && k != "PostToolUse" && k != "Stop" {
					bad("hooks: unknown event %q", k)
				}
			}
		}
	}
	names := map[string]bool{}
	for _, s := range m.MCPServers {
		if !nameRE.MatchString(s.Name) {
			bad("mcp server name %q invalid", s.Name)
		}
		if names[s.Name] {
			bad("duplicate mcp server %q", s.Name)
		}
		names[s.Name] = true
		if (s.Command == "") == (s.URL == "") {
			bad("mcp server %q needs exactly one of command or url", s.Name)
		}
		if s.URL != "" && !strings.HasPrefix(s.URL, "https://") && !strings.HasPrefix(s.URL, "http://127.0.0.1") && !strings.HasPrefix(s.URL, "http://localhost") {
			bad("mcp server %q url must be https (or loopback)", s.Name)
		}
	}
	sort.Strings(errs)
	return m, errs
}

// CopyTree copies a directory tree (files only, mode 0644).
func CopyTree(src, dst string) error { return copyTree(src, dst) }

func copyTree(src, dst string) error {
	return filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		t := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(t, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(t, b, 0o644)
	})
}

// Install validates src and installs it under base's .gif (base is the
// workspace root, or the user's home for scope "user"). Skills are
// materialised into .gif/skills so the existing catalog, budget and usage
// accounting apply unchanged; an existing skill of the same name blocks the
// install rather than being overwritten.
func Install(src, base, scope string) (Installed, error) {
	m, errs := LoadManifest(src)
	if len(errs) > 0 {
		return Installed{}, fmt.Errorf("invalid package:\n  - %s", strings.Join(errs, "\n  - "))
	}
	dest := filepath.Join(Root(base), m.Name)
	if _, err := os.Stat(dest); err == nil {
		return Installed{}, fmt.Errorf("%s is already installed; remove it first (or use update)", m.Name)
	}
	var owned []string
	for _, s := range m.Skills {
		name := filepath.Base(filepath.FromSlash(s))
		if _, err := os.Stat(filepath.Join(base, ".gif", "skills", name)); err == nil {
			return Installed{}, fmt.Errorf("skill %q already exists in this scope; refusing to overwrite", name)
		}
		owned = append(owned, name)
	}
	if err := copyTree(src, dest); err != nil {
		_ = os.RemoveAll(dest)
		return Installed{}, err
	}
	for i, s := range m.Skills {
		from, _ := within(dest, s)
		if err := copyTree(from, filepath.Join(base, ".gif", "skills", owned[i])); err != nil {
			_ = Remove(base, m.Name)
			return Installed{}, err
		}
	}
	rec := Installed{Manifest: m, Source: src, Scope: scope, Installed: time.Now().UTC(), SkillNames: owned}
	data, _ := json.MarshalIndent(rec, "", "  ")
	if err := os.WriteFile(filepath.Join(dest, "installed.json"), data, 0o644); err != nil {
		_ = Remove(base, m.Name)
		return Installed{}, err
	}
	return rec, nil
}

// Remove uninstalls a package and the skills it put in .gif/skills.
func Remove(base, name string) error {
	if !nameRE.MatchString(name) {
		return fmt.Errorf("invalid package name %q", name)
	}
	dest := filepath.Join(Root(base), name)
	data, err := os.ReadFile(filepath.Join(dest, "installed.json"))
	if err == nil {
		var rec Installed
		if json.Unmarshal(data, &rec) == nil {
			for _, s := range rec.SkillNames {
				if nameRE.MatchString(s) || regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,40}$`).MatchString(s) {
					_ = os.RemoveAll(filepath.Join(base, ".gif", "skills", s))
				}
			}
		}
	} else if _, serr := os.Stat(dest); serr != nil {
		return fmt.Errorf("package %q is not installed", name)
	}
	return os.RemoveAll(dest)
}

// List returns installed packages in a scope, sorted by name.
func List(base string) []Installed {
	ents, _ := os.ReadDir(Root(base))
	var out []Installed
	for _, e := range ents {
		data, err := os.ReadFile(filepath.Join(Root(base), e.Name(), "installed.json"))
		if err != nil {
			continue
		}
		var rec Installed
		if json.Unmarshal(data, &rec) == nil {
			out = append(out, rec)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Contributions are the runtime pieces installed packages add.
type Contributions struct {
	Commands   []CommandRef
	HookFiles  []string
	MCPServers []MCPServer
}

// CommandRef is one packaged prompt template; it is exposed as /<pkg>:<name>.
type CommandRef struct{ Package, Name, Path string }

// Resolve gathers what installed packages in base contribute.
func Resolve(base string) Contributions {
	var c Contributions
	for _, p := range List(base) {
		dir := filepath.Join(Root(base), p.Name)
		for _, cmd := range p.Commands {
			if f, err := within(dir, cmd); err == nil {
				c.Commands = append(c.Commands, CommandRef{Package: p.Name, Name: strings.TrimSuffix(filepath.Base(f), ".md"), Path: f})
			}
		}
		if p.Hooks != "" {
			if f, err := within(dir, p.Hooks); err == nil {
				c.HookFiles = append(c.HookFiles, f)
			}
		}
		c.MCPServers = append(c.MCPServers, p.MCPServers...)
	}
	return c
}

// Annotate records catalog provenance on an installed package.
func Annotate(base, name, catalog, constraint, digest string) error {
	p := filepath.Join(Root(base), name, "installed.json")
	data, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	var rec Installed
	if err := json.Unmarshal(data, &rec); err != nil {
		return err
	}
	rec.Catalog, rec.Constraint, rec.Digest = catalog, constraint, digest
	out, _ := json.MarshalIndent(rec, "", "  ")
	return os.WriteFile(p, out, 0o644)
}
