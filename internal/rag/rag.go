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
}

type Index struct {
	Root    string              `json:"root"`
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
func BuildWithEmbedderContext(ctx context.Context, root string, emb Embedder) (*Index, error) {
	idx := &Index{Root: root, Files: map[string]FileIdx{}, BySym: map[string][]Symbol{}}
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
		fi := FileIdx{Path: rel, Hash: hex.EncodeToString(sum[:8])}
		if strings.HasSuffix(path, ".go") {
			fi.Symbols, fi.Imports = goSymbols(rel, data)
		} else {
			fi.Symbols = genericSymbols(rel, string(data))
		}
		idx.Files[rel] = fi
		for _, s := range fi.Symbols {
			idx.BySym[strings.ToLower(s.Name)] = append(idx.BySym[strings.ToLower(s.Name)], s)
		}
		return nil
	})
	idx.Embedder = emb
	if err == nil && emb != nil {
		if eerr := idx.embedFiles(ctx, emb); eerr != nil {
			// Embedding is optional: keep the lexical index and return
			// promptly even when the context is cancelled.
			idx.EmbedError = eerr.Error()
		}
	}
	return idx, err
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
		data, err := os.ReadFile(filepath.Join(ix.Root, rel))
		if err != nil {
			continue
		}
		text := strings.ToLower(string(data))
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
		data, err := os.ReadFile(filepath.Join(ix.Root, r.path))
		if err != nil {
			continue
		}
		lines := strings.Split(string(data), "\n")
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
