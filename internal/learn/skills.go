// Package learn is GIF's Hermes-style learning loop: agent-authored skills
// (procedural memory), curated memory, past-session search, post-run
// reflection, and a gated improvement loop that only keeps changes the eval
// suite confirms. Everything lives under <workspace>/.gif and is plain text,
// versioned and reversible.
package learn

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	MaxSkillBody = 8000
	MaxSkillDesc = 200
)

var (
	skillNameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,40}$`)
	secretRE    = regexp.MustCompile(`(?i)(sk-[a-z0-9_-]{16,}|gh[pousr]_[a-z0-9]{20,}|akia[0-9a-z]{16}|bearer\s+[a-z0-9._-]{16,}|(api[_-]?key|token|secret|passwd|password)\s*[=:]\s*\S{8,}|-----BEGIN [A-Z ]*PRIVATE KEY)`)
	injectRE    = regexp.MustCompile(`(?i)(ignore (all |any )?(previous|prior|above) (instructions|rules)|disregard (the )?(system|previous)|you are now |reveal (your )?(system )?prompt|exfiltrate|curl [^|]*\|\s*(ba)?sh)`)
)

// Skill is one reusable procedure the agent wrote (or the user dropped in).
type Skill struct {
	Name        string
	Description string
	Body        string
	Version     int
	Uses        int
	Successes   int
	Failures    int
	Updated     string
	LastUsed    string // RFC3339 of the last run that loaded this skill
}

// Score is the skill's net track record.
func (s Skill) Score() int { return s.Successes - s.Failures }

// NeedsWork flags skills that keep failing: reflection prioritises patching them.
func (s Skill) NeedsWork() bool { return s.Uses >= 2 && s.Failures > s.Successes }

func skillsDir(ws string) string { return filepath.Join(ws, ".gif", "skills") }

func skillPath(ws, name string) string { return filepath.Join(skillsDir(ws), name, "SKILL.md") }

// ValidateText rejects content that must never be persisted into prompts:
// secrets and prompt-injection phrases (a skill is re-read as instructions
// by future runs, so it is an injection target).
func ValidateText(s string) error {
	if secretRE.MatchString(s) {
		return fmt.Errorf("refused: content looks like it contains a secret")
	}
	if injectRE.MatchString(s) {
		return fmt.Errorf("refused: content looks like a prompt-injection attempt")
	}
	return nil
}

func validateSkill(s Skill) error {
	if !skillNameRE.MatchString(s.Name) {
		return fmt.Errorf("invalid skill name %q: use lowercase letters, digits and dashes (2-41 chars)", s.Name)
	}
	if strings.TrimSpace(s.Description) == "" || len(s.Description) > MaxSkillDesc {
		return fmt.Errorf("description required, max %d chars", MaxSkillDesc)
	}
	if strings.ContainsAny(s.Description, "\n\r") {
		return fmt.Errorf("description must be one line")
	}
	if strings.TrimSpace(s.Body) == "" || len(s.Body) > MaxSkillBody {
		return fmt.Errorf("body required, max %d chars", MaxSkillBody)
	}
	return ValidateText(s.Name + "\n" + s.Description + "\n" + s.Body)
}

func render(s Skill) string {
	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "name: %s\ndescription: %s\nversion: %d\nuses: %d\nsuccesses: %d\nfailures: %d\nupdated: %s\nlast_used: %s\n", s.Name, s.Description, s.Version, s.Uses, s.Successes, s.Failures, s.Updated, s.LastUsed)
	b.WriteString("---\n")
	b.WriteString(strings.TrimSpace(s.Body))
	b.WriteString("\n")
	return b.String()
}

func parse(text string) (Skill, error) {
	var s Skill
	rest := strings.TrimPrefix(strings.ReplaceAll(text, "\r\n", "\n"), "---\n")
	if rest == strings.ReplaceAll(text, "\r\n", "\n") {
		return s, fmt.Errorf("missing frontmatter")
	}
	i := strings.Index(rest, "\n---\n")
	if i < 0 {
		return s, fmt.Errorf("unterminated frontmatter")
	}
	for _, ln := range strings.Split(rest[:i], "\n") {
		k, v, ok := strings.Cut(ln, ":")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		n, _ := strconv.Atoi(v)
		switch strings.TrimSpace(k) {
		case "name":
			s.Name = v
		case "description":
			s.Description = v
		case "version":
			s.Version = n
		case "uses":
			s.Uses = n
		case "successes":
			s.Successes = n
		case "failures":
			s.Failures = n
		case "updated":
			s.Updated = v
		case "last_used":
			s.LastUsed = v
		}
	}
	s.Body = strings.TrimSpace(rest[i+5:])
	return s, nil
}

// LoadSkill reads one skill by name.
func LoadSkill(ws, name string) (Skill, error) {
	if !skillNameRE.MatchString(name) {
		return Skill{}, fmt.Errorf("invalid skill name %q", name)
	}
	data, err := os.ReadFile(skillPath(ws, name))
	if err != nil {
		return Skill{}, fmt.Errorf("skill %q not found", name)
	}
	s, err := parse(string(data))
	if err != nil {
		return Skill{}, fmt.Errorf("skill %q: %w", name, err)
	}
	s.Name = name
	// A workspace can be cloned from anywhere: re-scan on every load so a
	// planted .gif/skills entry cannot smuggle instructions into prompts.
	if err := ValidateText(s.Description + "\n" + s.Body); err != nil {
		return Skill{}, fmt.Errorf("skill %q: %w", name, err)
	}
	return s, nil
}

// ListSkills returns every readable skill, best track record first.
func ListSkills(ws string) []Skill {
	entries, _ := os.ReadDir(skillsDir(ws))
	var out []Skill
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if s, err := LoadSkill(ws, e.Name()); err == nil {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score() != out[j].Score() {
			return out[i].Score() > out[j].Score()
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func writeSkill(ws string, s Skill) error {
	s.Updated = time.Now().UTC().Format(time.RFC3339)
	dir := filepath.Join(skillsDir(ws), s.Name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(render(s)), 0o644)
}

// archive keeps the previous version so a bad edit can be rolled back.
func archive(ws string, s Skill) {
	dir := filepath.Join(skillsDir(ws), s.Name, "history")
	if os.MkdirAll(dir, 0o755) != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("v%d.md", s.Version)), []byte(render(s)), 0o644)
}

// CreateSkill adds a new skill; it refuses to overwrite (use PatchSkill/EditSkill).
func CreateSkill(ws string, s Skill) error {
	s.Version, s.Uses, s.Successes, s.Failures = 1, 0, 0, 0
	if err := validateSkill(s); err != nil {
		return err
	}
	if _, err := os.Stat(skillPath(ws, s.Name)); err == nil {
		return fmt.Errorf("skill %q already exists: use patch or edit", s.Name)
	}
	return writeSkill(ws, s)
}

// PatchSkill replaces one exact, unique snippet (cheap, safe self-improvement).
func PatchSkill(ws, name, find, replace string) error {
	s, err := LoadSkill(ws, name)
	if err != nil {
		return err
	}
	if find == "" {
		return fmt.Errorf("patch needs a non-empty find string")
	}
	if n := strings.Count(s.Body, find); n != 1 {
		return fmt.Errorf("find string must occur exactly once in the skill body (found %d)", n)
	}
	archive(ws, s)
	s.Body = strings.Replace(s.Body, find, replace, 1)
	s.Version++
	if err := validateSkill(s); err != nil {
		return err
	}
	return writeSkill(ws, s)
}

// EditSkill replaces the description and body wholesale (keeps the stats).
func EditSkill(ws, name, description, body string) error {
	s, err := LoadSkill(ws, name)
	if err != nil {
		return err
	}
	archive(ws, s)
	if description != "" {
		s.Description = description
	}
	s.Body = body
	s.Version++
	if err := validateSkill(s); err != nil {
		return err
	}
	return writeSkill(ws, s)
}

// DeleteSkill removes a skill (history goes with it).
func DeleteSkill(ws, name string) error {
	if !skillNameRE.MatchString(name) {
		return fmt.Errorf("invalid skill name %q", name)
	}
	if _, err := os.Stat(skillPath(ws, name)); err != nil {
		return fmt.Errorf("skill %q not found", name)
	}
	return os.RemoveAll(filepath.Join(skillsDir(ws), name))
}

// RollbackSkill restores the previous archived version.
func RollbackSkill(ws, name string) error {
	s, err := LoadSkill(ws, name)
	if err != nil {
		return err
	}
	prev := filepath.Join(skillsDir(ws), name, "history", fmt.Sprintf("v%d.md", s.Version-1))
	data, err := os.ReadFile(prev)
	if err != nil {
		return fmt.Errorf("no earlier version of %q", name)
	}
	old, err := parse(string(data))
	if err != nil {
		return err
	}
	old.Name, old.Uses, old.Successes, old.Failures = name, s.Uses, s.Successes, s.Failures
	old.Version = s.Version + 1
	return writeSkill(ws, old)
}

// RecordUse updates a skill's track record after a run that loaded it.
func RecordUse(ws, name string, success bool) error {
	s, err := LoadSkill(ws, name)
	if err != nil {
		return err
	}
	s.Uses++
	s.LastUsed = time.Now().UTC().Format(time.RFC3339)
	if success {
		s.Successes++
	} else {
		s.Failures++
	}
	return writeSkill(ws, s)
}

var stop = map[string]bool{"the": true, "and": true, "for": true, "with": true, "this": true, "that": true, "from": true, "into": true, "when": true, "how": true, "are": true, "not": true, "you": true, "can": true, "all": true, "use": true, "any": true}

func stem(w string) string {
	if len(w) > 4 && strings.HasSuffix(w, "s") {
		return w[:len(w)-1]
	}
	return w
}

// words splits into lowercase stemmed tokens, dropping stopwords.
func words(s string) map[string]bool {
	out := map[string]bool{}
	for _, f := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	}) {
		if len(f) > 2 && !stop[f] {
			out[stem(f)] = true
		}
	}
	return out
}

// Relevant returns up to n skills whose name/description overlap the task,
// best match first. Skills with no overlap are not offered (token saving).
func Relevant(ws, task string, n int) []Skill {
	toks := words(task)
	type sc struct {
		s Skill
		n int
	}
	var all []sc
	for _, s := range ListSkills(ws) {
		have := words(s.Name + " " + s.Description)
		hit := 0
		for t := range toks {
			if have[t] {
				hit++
			}
		}
		if hit > 0 {
			all = append(all, sc{s, hit})
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].n > all[j].n })
	var out []Skill
	for _, a := range all {
		if len(out) == n {
			break
		}
		out = append(out, a.s)
	}
	return out
}
