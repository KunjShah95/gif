// Package rag is GIF's codebase index + retrieval (doc 08, GraphRAG-lite):
// files, symbols and imports indexed per file; queries return a cited
// context pack (path:line) ranked by symbol/path/text relevance.
package rag

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Symbol struct {
	Name string `json:"name"`
	Kind string `json:"kind"` // func|type|var|const|class|def
	Path string `json:"path"`
	Line int    `json:"line"`
}

type FileIdx struct {
	Path    string   `json:"path"`
	Hash    string   `json:"hash"`
	Symbols []Symbol `json:"symbols,omitempty"`
	Imports []string `json:"imports,omitempty"`
	// Refs are the lowercased identifier names this file references
	// (issue #80, GraphRAG-lite edges): used for one-hop neighbour
	// expansion from top hits to importers/referenced-symbol files.
	Refs []string `json:"refs,omitempty"`
}

type Index struct {
	Root    string              `json:"root"`
	Module  string              `json:"module,omitempty"` // go.mod module path (import matching, issue #80)
	Files   map[string]FileIdx  `json:"files"`
	BySym   map[string][]Symbol `json:"-"`
	Skipped int                 `json:"skipped"`
	// Hybrid retrieval (optional): one normalized vector per file.
	Embeddings map[string][]float32 `json:"embeddings,omitempty"`
	EmbedModel string               `json:"embed_model,omitempty"`
	EmbedError string               `json:"embed_error,omitempty"`
	Embedder   Embedder             `json:"-"`
	// gopls results are cached per identifier and the driver is disabled for
	// the rest of the session after a timeout (it loads the whole module).
	lspMu       sync.Mutex          `json:"-"`
	lspCache    map[string][]Symbol `json:"-"`
	lspDisabled bool                `json:"-"`
	// FileReader, when set, reads file contents by workspace-relative
	// path instead of disk (ACP editor buffers, issue #68). The index
	// build itself still walks disk for symbols; scoring/snippets use it.
	FileReader func(rel string) (string, error) `json:"-"`
	// reuseEmbeddings carries hash-valid cached vectors into embedFiles
	// during an incremental build (issue #81); never serialized.
	reuseEmbeddings map[string][]float32 `json:"-"`
}

var skipDirs = map[string]bool{".git": true, ".gif": true, "vendor": true, "node_modules": true, "target": true, "dist": true, "build": true}

var textExts = map[string]bool{
	".go": true, ".py": true, ".js": true, ".ts": true, ".tsx": true, ".jsx": true,
	".java": true, ".rs": true, ".c": true, ".h": true, ".cpp": true, ".hpp": true,
	".md": true, ".txt": true, ".json": true, ".yaml": true, ".yml": true, ".toml": true,
}

var genericSym = regexp.MustCompile(`(?m)^\s*(?:pub\s+)?(?:async\s+)?(?:func|function|class|def|type|interface|struct|enum|impl|fn)\s+([A-Za-z_][A-Za-z0-9_]*)|^\s*(?:const|let|var)\s+([A-Za-z_][A-Za-z0-9_]*)\s*[:=]`)

// Build scans root and indexes text files (skips binaries, vendored, huge).
// When GIF_EMBED_MODEL is set it also computes file embeddings for hybrid
// retrieval (EmbedError records a non-fatal embedding failure).
func Build(root string) (*Index, error) {
	return BuildWithEmbedder(root, EmbedderFromEnv())
}

// BuildContext is Build with the caller's context: cancellation stops
// embedding instead of waiting out HTTP timeouts.
func BuildContext(ctx context.Context, root string) (*Index, error) {
	return BuildWithEmbedderContext(ctx, root, EmbedderFromEnv())
}

// BuildWithEmbedder is Build with an explicit embedder (nil = lexical only).
func BuildWithEmbedder(root string, emb Embedder) (*Index, error) {
	return BuildWithEmbedderContext(context.Background(), root, emb)
}

// BuildWithEmbedderContext is BuildWithEmbedder with a caller context.
//
// Incremental builds (issue #81): when <root>/.gif/index.json from a
// previous build exists, entries whose content hash still matches are
// reused (symbols/imports) and their embeddings are reused when the embed
// model is unchanged, so a steady-state build makes zero embed calls and
// a one-file change re-embeds exactly that file. A corrupt cache, a changed
// embed model or a missing cache all degrade to the full-build path.
// Files deleted since the save drop out naturally (only walked files are
// indexed). The refreshed index is saved back best-effort.
func BuildWithEmbedderContext(ctx context.Context, root string, emb Embedder) (*Index, error) {
	idx := &Index{Root: root, Files: map[string]FileIdx{}, BySym: map[string][]Symbol{}}
	idx.Module = modulePath(root)
	var cached *Index
	if c, err := LoadIndex(cacheIndexPath(root)); err == nil {
		cached = c
	}
	if cached != nil && emb != nil && cached.EmbedModel == emb.Model() && len(cached.Embeddings) > 0 {
		idx.reuseEmbeddings = cached.Embeddings
	}
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		if info.IsDir() {
			if skipDirs[info.Name()] && rel != "." {
				return filepath.SkipDir
			}
			return nil
		}
		if !textExts[strings.ToLower(filepath.Ext(path))] || info.Size() > 512*1024 {
			idx.Skipped++
			return nil
		}
		if len(idx.Files) >= 20000 { // safety cap for huge trees (v1)
			idx.Skipped++
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		sum := sha256.Sum256(data)
		hash := hex.EncodeToString(sum[:8])
		var fi FileIdx
		if cached != nil {
			if cf, ok := cached.Files[rel]; ok && cf.Hash == hash {
				// Unchanged since the saved build: reuse the parsed
				// entry (issue #81). Refs are recomputed below only
				// when the cached entry predates reference edges.
				fi = cf
			}
		}
		if fi.Path == "" {
			fi = FileIdx{Path: rel, Hash: hash}
			if strings.HasSuffix(path, ".go") {
				fi.Symbols, fi.Imports = goSymbols(rel, data)
			} else {
				fi.Symbols = genericSymbols(rel, string(data))
			}
		}
		if len(fi.Refs) == 0 {
			if strings.HasSuffix(path, ".go") {
				fi.Refs = goRefs(data)
			} else {
				fi.Refs = genericRefs(string(data))
			}
		}
		idx.Files[rel] = fi
		for _, s := range fi.Symbols {
			idx.BySym[strings.ToLower(s.Name)] = append(idx.BySym[strings.ToLower(s.Name)], s)
		}
		return nil
	})
	// Only unchanged files may reuse cached vectors (issue #81): a changed
	// file must be re-embedded even though its path has a cached vector.
	if cached != nil && len(idx.reuseEmbeddings) > 0 {
		filtered := make(map[string][]float32, len(idx.reuseEmbeddings))
		for rel, v := range idx.reuseEmbeddings {
			cf, cok := cached.Files[rel]
			cur, wok := idx.Files[rel]
			if cok && wok && cf.Hash == cur.Hash {
				filtered[rel] = v
			}
		}
		idx.reuseEmbeddings = filtered
	}
	idx.Embedder = emb
	if err == nil && emb != nil {
		if eerr := idx.embedFiles(ctx, emb); eerr != nil {
			// Embedding is optional: keep the lexical index and return
			// promptly even when the context is cancelled.
			idx.EmbedError = eerr.Error()
		}
	}
	if err == nil {
		// Persist for the next incremental build (best-effort: a torn or
		// unwritable cache degrades to a full build next time).
		_ = idx.Save(cacheIndexPath(root))
	}
	return idx, err
}

// cacheIndexPath is the on-disk incremental-build cache (issue #81).
func cacheIndexPath(root string) string {
	return filepath.Join(root, ".gif", "index.json")
}

// LoadIndex reads a saved index snapshot. Corrupt files are an error the
// caller treats as "no cache" (full build).
func LoadIndex(path string) (*Index, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var idx Index
	if err := json.Unmarshal(data, &idx); err != nil {
		return nil, err
	}
	if idx.Files == nil {
		idx.Files = map[string]FileIdx{}
	}
	idx.rebuildBySym()
	return &idx, nil
}

func (ix *Index) rebuildBySym() {
	ix.BySym = map[string][]Symbol{}
	for _, f := range ix.Files {
		for _, s := range f.Symbols {
			ix.BySym[strings.ToLower(s.Name)] = append(ix.BySym[strings.ToLower(s.Name)], s)
		}
	}
}

// modulePath reads the module path from <root>/go.mod ("" when absent).
func modulePath(root string) string {
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(line, "module "); ok {
			return strings.TrimSpace(rest)
		}
	}
	return ""
}

// goRefs returns the lowercased identifier names referenced in a Go file
// (issue #80): every ast.Ident, deduplicated. Best-effort: on parse error
// it falls back to the generic token scan.
func goRefs(data []byte) []string {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "file.go", data, 0)
	if err != nil {
		return genericRefs(string(data))
	}
	seen := map[string]bool{}
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			name := strings.ToLower(id.Name)
			if !seen[name] {
				seen[name] = true
				out = append(out, name)
			}
		}
		return true
	})
	sort.Strings(out)
	return out
}

// genericRefs is the non-Go reference scan: identifier tokens in the text.
func genericRefs(text string) []string {
	seen := map[string]bool{}
	var out []string
	for _, tok := range identRe.FindAllString(text, -1) {
		name := strings.ToLower(tok)
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

func goSymbols(rel string, data []byte) ([]Symbol, []string) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, rel, data, 0)
	if err != nil {
		return genericSymbols(rel, string(data)), nil
	}
	var syms []Symbol
	var imports []string
	for _, im := range f.Imports {
		if p, err := strconv.Unquote(im.Path.Value); err == nil {
			imports = append(imports, p)
		}
	}
	for _, d := range f.Decls {
		switch decl := d.(type) {
		case *ast.FuncDecl:
			pos := fset.Position(decl.Pos())
			kind := "func"
			if decl.Recv != nil && len(decl.Recv.List) > 0 {
				kind = "method"
			}
			syms = append(syms, Symbol{Name: decl.Name.Name, Kind: kind, Path: rel, Line: pos.Line})
		case *ast.GenDecl:
			for _, sp := range decl.Specs {
				switch sp := sp.(type) {
				case *ast.TypeSpec:
					syms = append(syms, Symbol{Name: sp.Name.Name, Kind: "type", Path: rel, Line: fset.Position(sp.Pos()).Line})
				case *ast.ValueSpec:
					for _, n := range sp.Names {
						syms = append(syms, Symbol{Name: n.Name, Kind: strings.ToLower(decl.Tok.String()), Path: rel, Line: fset.Position(n.Pos()).Line})
					}
				}
			}
		}
	}
	return syms, imports
}

func genericSymbols(rel, text string) []Symbol {
	var syms []Symbol
	lines := strings.Split(text, "\n")
	for i, ln := range lines {
		m := genericSym.FindStringSubmatch(ln)
		if m == nil {
			continue
		}
		name := m[1]
		if name == "" {
			name = m[2]
		}
		if name != "" {
			syms = append(syms, Symbol{Name: name, Kind: "def", Path: rel, Line: i + 1})
		}
	}
	return syms
}

// Stats returns (files, symbols).
func (ix *Index) Stats() (int, int) {
	n := 0
	for _, f := range ix.Files {
		n += len(f.Symbols)
	}
	return len(ix.Files), n
}

// Save writes the index snapshot as JSON (inspection/cache artefact).
func (ix *Index) Save(path string) error {
	data, err := json.MarshalIndent(ix, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func tokenize(q string) []string {
	fields := strings.FieldsFunc(strings.ToLower(q), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_')
	})
	var out []string
	for _, f := range fields {
		if len(f) > 2 {
			out = append(out, f)
		}
	}
	return out
}

type scored struct {
	path  string
	score int
}

// Query returns a cited context pack for a natural-language/code query.
var identRe = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]{2,}`)

var queryStopwords = map[string]bool{
	"the": true, "and": true, "for": true, "with": true, "from": true, "into": true,
	"this": true, "that": true, "where": true, "what": true, "how": true, "does": true,
	"code": true, "file": true, "func": true, "function": true, "return": true,
	"err": true, "error": true, "string": true, "context": true,
}

// identifierTokens picks a few identifier-like words from a natural-language
// query, so gopls is queried per symbol instead of with the whole sentence.
func identifierTokens(q string) []string {
	var out []string
	seen := map[string]bool{}
	for _, tok := range identRe.FindAllString(q, -1) {
		l := strings.ToLower(tok)
		if queryStopwords[l] || seen[l] {
			continue
		}
		seen[l] = true
		out = append(out, tok)
		if len(out) == 6 {
			break
		}
	}
	return out
}

// lspSymbols runs gopls for the query's identifiers, caching per identifier
// and giving up for the rest of the session after the first timeout.
func (ix *Index) lspSymbols(ctx context.Context, query string) []Symbol {
	ix.lspMu.Lock()
	if ix.lspDisabled {
		ix.lspMu.Unlock()
		return nil
	}
	if ix.lspCache == nil {
		ix.lspCache = map[string][]Symbol{}
	}
	ix.lspMu.Unlock()

	var out []Symbol
	for _, tok := range identifierTokens(query) {
		ix.lspMu.Lock()
		cached, ok := ix.lspCache[tok]
		ix.lspMu.Unlock()
		if ok {
			out = append(out, cached...)
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		syms, err := lspSymbolQuery(cctx, ix.Root, tok)
		timedOut := cctx.Err() != nil
		cancel()
		if err != nil {
			if timedOut || errors.Is(err, context.DeadlineExceeded) {
				ix.lspMu.Lock()
				ix.lspDisabled = true
				ix.lspMu.Unlock()
			}
			break
		}
		ix.lspMu.Lock()
		ix.lspCache[tok] = syms
		ix.lspMu.Unlock()
		out = append(out, syms...)
	}
	return out
}

func (ix *Index) Query(query string, maxBytes int) string {
	return ix.QueryContext(context.Background(), query, maxBytes)
}

// QueryContext is Query with the caller's context, so semantic embedding and
// gopls lookups stop when the tool call is cancelled.
func (ix *Index) QueryContext(ctx context.Context, query string, maxBytes int) string {
	if maxBytes <= 0 {
		maxBytes = 8000
	}
	toks := tokenize(query)
	scores := map[string]int{}
	// symbol name hits are strongest
	for _, tok := range toks {
		for name, syms := range ix.BySym {
			if strings.Contains(name, tok) {
				for _, s := range syms {
					scores[s.Path] += 10
				}
			}
		}
	}
	// path / import / symbol-list hits
	for rel, f := range ix.Files {
		low := strings.ToLower(rel)
		for _, tok := range toks {
			if strings.Contains(low, tok) {
				scores[rel] += 5
			}
			for _, im := range f.Imports {
				if strings.Contains(strings.ToLower(im), tok) {
					scores[rel] += 3
				}
			}
		}
		// text hits (read file, count token lines, cap work)
		textStr, err := ix.readRel(rel)
		if err != nil {
			continue
		}
		text := strings.ToLower(textStr)
		for _, tok := range toks {
			scores[rel] += strings.Count(text, tok)
		}
		if scores[rel] == 0 {
			delete(scores, rel)
		}
	}
	hybrid := ix.semanticScores(ctx, query, scores)
	lspFiles := 0
	for _, s := range ix.lspSymbols(ctx, query) {
		// gopls also returns dependency files outside the index; boosting
		// those would push empty entries into the six context slots.
		p := filepath.FromSlash(s.Path)
		if _, indexed := ix.Files[p]; !indexed {
			continue
		}
		scores[p] += 8
		lspFiles++
	}
	// One-hop graph expansion (issue #80): importers of a top hit and
	// files defining/referencing its symbols join the pack below exact
	// hits, so a goal that never names the causal file still surfaces it.
	linked := ix.neighbourBoost(scores)
	var ranked []scored
	for p, s := range scores {
		ranked = append(ranked, scored{p, s})
	}
	sort.Slice(ranked, func(i, j int) bool { return ranked[i].score > ranked[j].score })
	if len(ranked) == 0 {
		return fmt.Sprintf("no index hits for query %q (indexed %d files)", query, len(ix.Files))
	}
	if len(ranked) > 6 {
		ranked = ranked[:6]
	}
	var b strings.Builder
	if hybrid {
		b.WriteString("ranking: hybrid (lexical + embeddings)\n")
	}
	if lspFiles > 0 {
		b.WriteString("ranking: gopls workspace symbols boosted\n")
	}
	if hybrid || lspFiles > 0 {
		b.WriteString("\n")
	}
	for _, r := range ranked {
		f := ix.Files[r.path]
		fmt.Fprintf(&b, "## %s (score %d)\n", r.path, r.score)
		if rs := linked[r.path]; len(rs) > 0 {
			b.WriteString("linked: " + strings.Join(rs, "; ") + "\n")
		}
		if len(f.Symbols) > 0 {
			var parts []string
			for _, s := range f.Symbols {
				parts = append(parts, fmt.Sprintf("%s %s:%d", s.Kind, s.Name, s.Line))
			}
			b.WriteString("symbols: " + strings.Join(parts, ", ") + "\n")
		}
		if len(f.Imports) > 0 {
			b.WriteString("imports: " + strings.Join(f.Imports, ", ") + "\n")
		}
		// matching snippets with line numbers
		dataStr, err := ix.readRel(r.path)
		if err != nil {
			continue
		}
		lines := strings.Split(dataStr, "\n")
		shown := 0
		for i, ln := range lines {
			low := strings.ToLower(ln)
			hit := false
			for _, tok := range toks {
				if strings.Contains(low, tok) {
					hit = true
					break
				}
			}
			if hit {
				fmt.Fprintf(&b, "%s:%d: %s\n", r.path, i+1, strings.TrimSpace(ln))
				shown++
				if shown >= 8 {
					break
				}
			}
		}
		b.WriteString("\n")
		if b.Len() >= maxBytes {
			break
		}
	}
	out := b.String()
	if len(out) > maxBytes {
		out = out[:maxBytes] + "\n...[truncated]"
	}
	return out
}

// neighbourBoost expands the top-3 scored files one hop through the
// reference/import graph (issue #80) and returns human-readable link
// reasons per boosted file. Boost is +4 per relation (capped at +8 per
// file), strictly below an exact symbol hit (10): neighbours support a
// pack, they never outrank a direct hit.
func (ix *Index) neighbourBoost(scores map[string]int) map[string][]string {
	reasons := map[string][]string{}
	if len(scores) == 0 {
		return reasons
	}
	type seedT struct {
		path  string
		score int
	}
	var seeds []seedT
	for pth, s := range scores {
		if s > 0 {
			seeds = append(seeds, seedT{pth, s})
		}
	}
	sort.Slice(seeds, func(i, j int) bool { return seeds[i].score > seeds[j].score })
	if len(seeds) > 3 {
		seeds = seeds[:3]
	}
	boosted := map[string]int{}
	lineCache := map[string]int{}
	lineOf := func(rel, needle string) int {
		key := rel + "\x00" + needle
		if v, ok := lineCache[key]; ok {
			return v
		}
		line := 1
		if data, err := os.ReadFile(filepath.Join(ix.Root, rel)); err == nil {
			for i, ln := range strings.Split(string(data), "\n") {
				if strings.Contains(ln, needle) {
					line = i + 1
					break
				}
			}
		}
		lineCache[key] = line
		return line
	}
	boost := func(rel, reason string) {
		reasons[rel] = append(reasons[rel], reason)
		if boosted[rel] < 8 {
			boosted[rel] += 4
			scores[rel] += 4
		}
	}
	for _, seed := range seeds {
		seedFile := ix.Files[seed.path]
		seedSyms := map[string]string{}
		for _, s := range seedFile.Symbols {
			seedSyms[strings.ToLower(s.Name)] = s.Name
		}
		for rel, f := range ix.Files {
			if rel == seed.path {
				continue
			}
			// Importer of the seed?
			for _, imp := range f.Imports {
				if importMatchesSeed(ix.Module, imp, seed.path) {
					boost(rel, fmt.Sprintf("imports %s (neighbour of %s:%d)", imp, seed.path, lineOf(rel, imp)))
					break
				}
			}
			// References a symbol the seed defines?
			for _, ref := range f.Refs {
				if name, ok := seedSyms[ref]; ok {
					boost(rel, fmt.Sprintf("references %s from %s (%s:%d)", name, seed.path, rel, lineOf(rel, name)))
					break
				}
			}
			// Defined symbols the seed references?
			for _, ref := range seedFile.Refs {
				if syms, ok := ix.BySym[ref]; ok {
					found := false
					for _, s := range syms {
						if s.Path == rel {
							boost(rel, fmt.Sprintf("defines %s referenced by %s (%s:%d)", s.Name, seed.path, rel, s.Line))
							found = true
							break
						}
					}
					if found {
						break
					}
				}
			}
		}
	}
	return reasons
}

// importMatchesSeed reports whether import path imp resolves to the
// directory containing seedRel, using the go.mod module when known and a
// segment-suffix match otherwise (best-effort without a module).
func importMatchesSeed(module, imp, seedRel string) bool {
	imp = strings.Trim(strings.TrimSpace(imp), `"`)
	seedDir := path.Dir(filepath.ToSlash(seedRel))
	if module != "" {
		if imp == module {
			return seedDir == "."
		}
		if strings.HasPrefix(imp, module+"/") {
			return strings.TrimPrefix(imp, module+"/") == seedDir
		}
		return false
	}
	if seedDir == "." {
		return !strings.Contains(imp, "/")
	}
	impParts := strings.Split(imp, "/")
	seedParts := strings.Split(seedDir, "/")
	if len(impParts) < len(seedParts) {
		return false
	}
	suffix := impParts[len(impParts)-len(seedParts):]
	for i := range seedParts {
		if suffix[i] != seedParts[i] {
			return false
		}
	}
	return true
}

// readRel reads a workspace-relative file through FileReader when wired
// (editor buffers in ACP mode), else from disk under Root.
func (ix *Index) readRel(rel string) (string, error) {
	if ix.FileReader != nil {
		return ix.FileReader(rel)
	}
	data, err := os.ReadFile(filepath.Join(ix.Root, rel))
	return string(data), err
}
