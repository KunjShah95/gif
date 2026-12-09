package learn

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
)

const (
	bundleFormat   = "gif-skills/1"
	maxBundleBytes = 2 << 20
	maxBundleCount = 200
)

// BundleSkill is a skill as shared between projects: content only, never the
// local track record (stats are earned per project).
type BundleSkill struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Body        string `json:"body"`
}

// Bundle is a portable skill pack. The checksum detects corruption and
// accidental edits; it is NOT a signature, so imports are re-validated and
// treated as untrusted input.
type Bundle struct {
	Format string        `json:"format"`
	Skills []BundleSkill `json:"skills"`
	SHA256 string        `json:"sha256"`
}

func sum(skills []BundleSkill) string {
	b, _ := json.Marshal(skills)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// Export packs the named skills (all when names is empty) as JSON.
func Export(ws string, names []string) ([]byte, error) {
	want := map[string]bool{}
	for _, n := range names {
		want[n] = true
	}
	var out []BundleSkill
	for _, s := range ListSkills(ws) {
		if len(want) == 0 || want[s.Name] {
			out = append(out, BundleSkill{Name: s.Name, Description: s.Description, Body: s.Body})
			delete(want, s.Name)
		}
	}
	if len(want) > 0 {
		var missing []string
		for n := range want {
			missing = append(missing, n)
		}
		sort.Strings(missing)
		return nil, fmt.Errorf("no such skill(s): %v", missing)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no skills to export")
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return json.MarshalIndent(Bundle{Format: bundleFormat, Skills: out, SHA256: sum(out)}, "", "  ")
}

// ImportResult says what happened to each skill in a bundle.
type ImportResult struct {
	Imported []string
	Updated  []string
	Skipped  []string // already present (use overwrite)
	Refused  []string // failed validation (secrets, injection, bad name…)
}

// Import adds skills from a bundle through the same validators as the agent's
// own tools. Existing skills are kept unless overwrite is set (the previous
// version is archived, so it is reversible with `gif skills rollback`).
func Import(ws string, data []byte, overwrite bool) (ImportResult, error) {
	var res ImportResult
	if len(data) > maxBundleBytes {
		return res, fmt.Errorf("bundle too large (%d > %d bytes)", len(data), maxBundleBytes)
	}
	var b Bundle
	if err := json.Unmarshal(data, &b); err != nil {
		return res, fmt.Errorf("not a skill bundle: %w", err)
	}
	if b.Format != bundleFormat {
		return res, fmt.Errorf("unsupported bundle format %q", b.Format)
	}
	if len(b.Skills) == 0 || len(b.Skills) > maxBundleCount {
		return res, fmt.Errorf("bundle must hold 1-%d skills", maxBundleCount)
	}
	if sum(b.Skills) != b.SHA256 {
		return res, fmt.Errorf("checksum mismatch: bundle was modified or corrupted")
	}
	for _, s := range b.Skills {
		_, lerr := LoadSkill(ws, s.Name)
		exists := lerr == nil
		switch {
		case exists && !overwrite:
			res.Skipped = append(res.Skipped, s.Name)
		case exists:
			if err := EditSkill(ws, s.Name, s.Description, s.Body); err != nil {
				res.Refused = append(res.Refused, s.Name+": "+err.Error())
			} else {
				res.Updated = append(res.Updated, s.Name)
			}
		default:
			if err := CreateSkill(ws, Skill{Name: s.Name, Description: s.Description, Body: s.Body}); err != nil {
				res.Refused = append(res.Refused, s.Name+": "+err.Error())
			} else {
				res.Imported = append(res.Imported, s.Name)
			}
		}
	}
	return res, nil
}
