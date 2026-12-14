package main

import (
	"crypto/sha256"
	"encoding/hex"

	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/KunjShah95/gif/internal/store"
)

// Judge freezing (doc 34): the actor must not edit its own judge. Before a
// run starts we hash the inputs the checker verdict depends on — files the
// checker command references (check.sh, ./checker/…) and, when a real
// checker exists, the test files already in the workspace. After the run
// we re-hash: a modified or deleted judge input downgrades a "done" to a
// partial that needs review. New files (adding a test is legitimate work)
// are not flagged; only pre-existing judge inputs changed mid-run.

// maxJudgeInputs caps the frozen manifest so a giant repo cannot make run
// startup hash the world; truncation is recorded in the contract.
const maxJudgeInputs = 512

var judgeSkipDirs = map[string]bool{
	".git": true, ".gif": true, "node_modules": true, "vendor": true,
	".venv": true, "venv": true, "__pycache__": true, ".pytest_cache": true,
	".tox": true, ".mypy_cache": true, ".next": true, ".gradle": true,
	"target": true,
}

// effectiveChecker mirrors verifierWithDetail: the configured checker, or
// "go test ./..." when a go.mod is present.
func effectiveChecker(root, checker string) string {
	if checker != "" {
		return checker
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err == nil {
		return "go test ./..."
	}
	return ""
}

func isTestFileName(base string) bool {
	switch {
	case strings.HasSuffix(base, "_test.go"):
		return true
	case strings.HasSuffix(base, "_test.py"):
		return true
	case strings.HasPrefix(base, "test_") && strings.HasSuffix(base, ".py"):
		return true
	case strings.HasSuffix(base, ".test.js"), strings.HasSuffix(base, ".test.ts"),
		strings.HasSuffix(base, ".test.tsx"), strings.HasSuffix(base, ".spec.js"),
		strings.HasSuffix(base, ".spec.ts"), strings.HasSuffix(base, ".spec.tsx"):
		return true
	case strings.HasSuffix(base, "_test.rs"):
		return true
	}
	return false
}

// hashFileSHA256 hashes a judge file after light normalisation (CRLF -> LF,
// trailing whitespace per line trimmed, single trailing newline): models
// routinely rewrite a test file with identical semantics but different
// line endings, and that incidental rewrite must not read as judge-tampering
// (live smoke, doc 34 §6). A weakened assertion still changes the hash.
func hashFileSHA256(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	for i, ln := range lines {
		lines[i] = strings.TrimRight(ln, " \t")
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	normalized := strings.Join(lines, "\n") + "\n"
	sum := sha256.Sum256([]byte(normalized))
	return hex.EncodeToString(sum[:]), nil
}

// collectJudgeInputs snapshots (path, sha256) for every judge input under
// root (paths are slash-separated, relative to root). truncated reports
// whether the cap was hit.
func collectJudgeInputs(root, checker string) (inputs []store.JudgeInput, truncated bool) {
	seen := map[string]bool{}
	addFile := func(abs string) {
		if len(inputs) >= maxJudgeInputs {
			truncated = true
			return
		}
		rel, err := filepath.Rel(root, abs)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return
		}
		rel = filepath.ToSlash(rel)
		if seen[rel] {
			return
		}
		hash, err := hashFileSHA256(abs)
		if err != nil {
			return
		}
		seen[rel] = true
		inputs = append(inputs, store.JudgeInput{Path: rel, SHA256: hash})
	}
	addPath := func(abs string) {
		info, err := os.Stat(abs)
		if err != nil {
			return
		}
		if !info.IsDir() {
			addFile(abs)
			return
		}
		_ = filepath.Walk(abs, func(p string, fi os.FileInfo, err error) error {
			if err != nil {
				return nil
			}
			if fi.IsDir() {
				if judgeSkipDirs[fi.Name()] {
					return filepath.SkipDir
				}
				return nil
			}
			addFile(p)
			return nil
		})
	}
	// 1) Files/dirs the checker command itself references.
	for _, tok := range strings.FieldsFunc(checker, func(r rune) bool {
		switch r {
		case ' ', '\t', '\r', '\n', ';', '|', '&', '<', '>', '(', ')', '"', '\'', '`', ',':
			return true
		}
		return false
	}) {
		tok = strings.TrimSuffix(tok, "/")
		if tok == "" || tok == "." || strings.HasPrefix(tok, "-") || strings.Contains(tok, "://") || strings.Contains(tok, "*") {
			continue
		}
		abs := tok
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(root, abs)
		}
		if abs == root {
			continue // "." / the workspace root itself is not a judge input
		}
		addPath(abs)
	}
	// 2) Pre-existing test files, only when a real checker will judge by them.
	if checker != "" {
		visited := 0
		_ = filepath.Walk(root, func(p string, fi os.FileInfo, walkErr error) error {
			if walkErr != nil {
				return nil
			}
			if fi.IsDir() {
				if judgeSkipDirs[fi.Name()] {
					return filepath.SkipDir
				}
				return nil
			}
			visited++
			if visited > 20000 {
				truncated = true
				return filepath.SkipAll
			}
			rel, _ := filepath.Rel(root, p)
			relSlash := filepath.ToSlash(rel)
			inTestsDir := strings.HasPrefix(relSlash, "tests/") || strings.HasPrefix(relSlash, "test/")
			if isTestFileName(fi.Name()) || inTestsDir {
				addFile(p)
			}
			return nil
		})
	}
	sort.Slice(inputs, func(i, j int) bool { return inputs[i].Path < inputs[j].Path })
	return inputs, truncated
}

// judgeChanged re-hashes the frozen manifest under root and reports the
// inputs modified or deleted since the freeze (new files are ignored).
func judgeChanged(root string, inputs []store.JudgeInput) []string {
	var changed []string
	for _, in := range inputs {
		abs := filepath.Join(root, filepath.FromSlash(in.Path))
		hash, err := hashFileSHA256(abs)
		switch {
		case err != nil:
			changed = append(changed, in.Path+" (deleted)")
		case hash != in.SHA256:
			changed = append(changed, in.Path+" (modified)")
		}
	}
	return changed
}

// buildContract assembles the per-run contract (doc 34) from the run
// config: goal = task, done_when from the effective checker, constraints
// from the permission/tool rules, budgets, and the frozen judge manifest
// (attached by the caller).
func buildContract(cfg runConfig, task string, inputs []store.JudgeInput, truncated bool) store.Contract {
	checker := effectiveChecker(cfg.root, cfg.checker)
	mode := "external"
	doneWhen := []string{"checker exits 0: " + checker}
	if checker == "" {
		mode = "model-claim"
		doneWhen = []string{"model claim only — no external checker configured (pass -checker <test command> for a verifiable done)"}
	}
	var constraints []string
	if cfg.perms != nil {
		p := cfg.perms.Snapshot()
		for _, r := range p.Deny {
			constraints = append(constraints, "deny rule: "+r)
		}
		for _, r := range p.Ask {
			constraints = append(constraints, "ask rule: "+r)
		}
		for _, r := range p.Allow {
			constraints = append(constraints, "allow rule: "+r)
		}
	}
	for _, r := range cfg.rules.Deny {
		constraints = append(constraints, "deny-tools: "+r)
	}
	for _, r := range cfg.rules.Allow {
		constraints = append(constraints, "allow-tools: "+r)
	}
	if len(constraints) > 64 {
		constraints = constraints[:64]
	}
	maxTurns := cfg.maxTurns
	if maxTurns <= 0 {
		maxTurns = 25
	}
	return store.Contract{
		Goal:           task,
		DoneWhen:       doneWhen,
		Checker:        checker,
		CheckerMode:    mode,
		Constraints:    constraints,
		MaxTurns:       maxTurns,
		MaxUSD:         cfg.maxUSD,
		JudgeInputs:    inputs,
		JudgeTruncated: truncated,
		CreatedAt:      time.Now().UTC().Format(time.RFC3339),
	}
}
