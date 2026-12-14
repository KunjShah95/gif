// Package toolsearch implements deferred tool declarations (MiniMax Code
// report §3.2). User-connected MCP servers and plugins inject full JSON
// Schemas into every request; past a budget their schemas are withheld and
// the model discovers them on demand with tool_search (BM25 over names,
// descriptions and parameters) and runs them with mcp_invoke, which applies
// lossless argument repair before the host's normal validation, hooks and
// permission gates.
package toolsearch

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/KunjShah95/gif/internal/llm"
)

const (
	// MaxInlineTokens / MaxInlineTools: extension tools stay inline while
	// their schemas total at most this many estimated tokens and tools.
	MaxInlineTokens = 27500
	MaxInlineTools  = 64
	// WindowFraction caps inline schema tokens on small windows (0.15×window).
	WindowFraction = 0.15
	// CatalogTokens is the per-request server-grouped catalog budget.
	CatalogTokens = 2000
)

// EstTokens estimates a schema's prompt footprint.
func EstTokens(s llm.ToolSchema) int {
	return (len(s.Name)+len(s.Description)+len(s.Parameters))/4 + 8
}

// Plan is the frozen split of extension tools for one compaction window.
type Plan struct {
	Inline   []llm.ToolSchema // extension tools declared in full
	Deferred []llm.ToolSchema // withheld; discoverable via tool_search
}

// PlanTools decides whether extension tools are deferred. Core tools are
// never deferred (callers pass only extension tools here). Deferral is
// all-or-nothing, as in the report: beyond either cap, all extension tools
// are deferred together so the prefix stays stable.
func PlanTools(ext []llm.ToolSchema, windowTokens int) Plan {
	if windowTokens <= 0 {
		windowTokens = 128000
	}
	budget := MaxInlineTokens
	if w := int(WindowFraction * float64(windowTokens)); w < budget {
		budget = w
	}
	total := 0
	for _, s := range ext {
		total += EstTokens(s)
	}
	if len(ext) > MaxInlineTools || total > budget {
		return Plan{Deferred: ext}
	}
	return Plan{Inline: ext}
}

// Group returns the server a tool belongs to ("srv__tool" → "srv").
func Group(name string) string {
	if i := strings.Index(name, "__"); i > 0 {
		return strings.TrimPrefix(name[:i], "mcp")
	}
	return "other"
}

// Catalog renders the ≤CatalogTokens server-grouped overview carried by every
// request. A server is listed in full or as a one-line count, so a partial
// listing never implies the missing tools do not exist.
func (p Plan) Catalog() string {
	if len(p.Deferred) == 0 {
		return ""
	}
	groups := map[string][]string{}
	var order []string
	for _, s := range p.Deferred {
		g := Group(s.Name)
		if _, ok := groups[g]; !ok {
			order = append(order, g)
		}
		groups[g] = append(groups[g], s.Name)
	}
	sort.Strings(order)
	var b strings.Builder
	b.WriteString("Deferred tools — schemas are not loaded. Call tool_search(query) to get a schema, then mcp_invoke(name, arguments):\n")
	budget := CatalogTokens*4 - b.Len()
	for _, g := range order {
		names := groups[g]
		sort.Strings(names)
		full := fmt.Sprintf("- %s (%d): %s\n", g, len(names), strings.Join(names, ", "))
		line := full
		if len(full) > budget || len(full) > 600 {
			line = fmt.Sprintf("- %s: %d tools (tool_search \"%s\" lists them)\n", g, len(names), g)
		}
		if len(line) > budget {
			break
		}
		b.WriteString(line)
		budget -= len(line)
	}
	return strings.TrimRight(b.String(), "\n")
}

// Schemas are the two discovery tools that replace deferred declarations.
func Schemas() []llm.ToolSchema {
	return []llm.ToolSchema{
		{Name: "tool_search", Description: "Find deferred tools. Query by name (exact name returns its full schema), by capability keywords (BM25 ranked), or by server name (lists that server's tools).",
			Parameters: json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"},"limit":{"type":"integer"}},"required":["query"]}`)},
		{Name: "mcp_invoke", Description: "Run a deferred tool by exact name with its arguments (get the schema first via tool_search). Same permissions and validation as a direct call.",
			Parameters: json.RawMessage(`{"type":"object","properties":{"name":{"type":"string"},"arguments":{"type":"object"}},"required":["name"]}`)},
	}
}

// IsDiscoveryTool reports whether name is tool_search or mcp_invoke.
func IsDiscoveryTool(name string) bool { return name == "tool_search" || name == "mcp_invoke" }

// ---- BM25 -----------------------------------------------------------------

func tokenize(s string) []string {
	var out []string
	var cur []rune
	flush := func() {
		if len(cur) > 1 {
			out = append(out, stem(strings.ToLower(string(cur))))
		}
		cur = cur[:0]
	}
	for _, r := range s {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			// split camelCase boundaries
			if unicode.IsUpper(r) && len(cur) > 0 && unicode.IsLower(cur[len(cur)-1]) {
				flush()
			}
			cur = append(cur, r)
		default:
			flush()
		}
	}
	flush()
	return out
}

// stem strips common English suffixes so "creating"/"creates"/"created" meet
// "create". Deliberately light: it only needs to be consistent between index
// and query.
func stem(w string) string {
	if len(w) <= 4 {
		return w
	}
	for _, suf := range []string{"ing", "ies", "ed", "es", "s"} {
		if strings.HasSuffix(w, suf) && len(w)-len(suf) >= 3 {
			base := w[:len(w)-len(suf)]
			if suf == "ies" {
				return base + "y"
			}
			if (suf == "ing" || suf == "ed") && len(base) >= 2 && base[len(base)-1] == base[len(base)-2] {
				base = base[:len(base)-1] // "committing" -> "commit"
			}
			if (suf == "ing" || suf == "ed") && !strings.HasSuffix(base, "e") && needsE(base) {
				base += "e"
			}
			return base
		}
	}
	return w
}

// needsE restores the silent e for the common "creat(ing)" / "delet(ed)" shape
// (consonant + a/i/o/u... + t/v/k/g/c/l/z ending), so create/creating agree.
func needsE(b string) bool {
	if len(b) < 4 {
		return false
	}
	last := b[len(b)-1]
	prev := b[len(b)-2]
	return strings.ContainsRune("tvkgczl", rune(last)) && strings.ContainsRune("aiou", rune(prev)) &&
		!strings.ContainsRune("aeiou", rune(b[len(b)-3]))
}

// Index ranks deferred schemas with BM25 over name, description and
// parameter names/descriptions.
type Index struct {
	schemas []llm.ToolSchema
	tf      []map[string]int
	df      map[string]int
	dl      []int
	avg     float64
	grams   []map[string]float64 // normalised char-trigram vectors (fuzzy ranker)
	gdf     map[string]int
	emb     Embedder
	vecs    [][]float32
	// Fusion weights (BM25, trigram, embedding) and the RRF constant.
	// Defaults are the tuned values from the real-embedder eval (issue #44,
	// docs/32); SetWeights/SetRRFK override per index (eval grid search).
	wBM25, wGram, wEmbed float64
	rrfK                 float64
}

// defaultWeights/defaultRRFK are tuned on the real-embedder synonym eval
// (bge-m3 via Ollama, 2026-12-13; numbers in docs/32): grid-searched on a
// 6-server tune split, validated on the held-out 5 servers. The tune winner
// (1/0/4, k=30) zeroed the trigram ranker; (1/1/4, k=30) matched its
// held-out recall@5 (0.958) while keeping trigram typo resilience, so the
// compromise was (1/1/4); the finally adopted (2/1/4, k=30) keeps the
// lexical BM25:trigram ratio at 2:1 (1:1 measurably regressed the
// no-embedder path) at held-out recall@5 0.938 (tune 0.979).
var defaultWeights = [3]float64{2, 1, 4}

var defaultRRFK = 30.0

// SetWeights overrides the fusion weights (BM25, trigram, embedding).
func (ix *Index) SetWeights(bm25, gram, embed float64) {
	ix.wBM25, ix.wGram, ix.wEmbed = bm25, gram, embed
}

// SetRRFK overrides the RRF constant (k in w/(k+rank)).
func (ix *Index) SetRRFK(k float64) { ix.rrfK = k }

// NewIndex builds the index.
func NewIndex(ts []llm.ToolSchema) *Index {
	ix := &Index{schemas: ts, df: map[string]int{}, gdf: map[string]int{},
		wBM25: defaultWeights[0], wGram: defaultWeights[1], wEmbed: defaultWeights[2], rrfK: defaultRRFK}
	total := 0
	for _, s := range ts {
		text := s.Name + " " + s.Name + " " + s.Description + " " + paramText(s.Parameters)
		toks := tokenize(text)
		tf := map[string]int{}
		for _, t := range toks {
			tf[t]++
		}
		for t := range tf {
			ix.df[t]++
		}
		ix.tf = append(ix.tf, tf)
		ix.dl = append(ix.dl, len(toks))
		total += len(toks)
	}
	if len(ts) > 0 {
		ix.avg = float64(total) / float64(len(ts))
	}
	ix.buildGrams()
	return ix
}

func paramText(raw json.RawMessage) string {
	var p struct {
		Properties map[string]struct {
			Description string `json:"description"`
		} `json:"properties"`
	}
	if json.Unmarshal(raw, &p) != nil {
		return ""
	}
	var b strings.Builder
	for k, v := range p.Properties {
		b.WriteString(k + " " + v.Description + " ")
	}
	return b.String()
}

// bm25Rank returns schema indices ranked by BM25 (k1=1.2, b=0.75), best first.
func (ix *Index) bm25Rank(query string) []int {
	q := tokenize(query)
	type hit struct {
		i int
		s float64
	}
	var hits []hit
	N := float64(len(ix.schemas))
	for i := range ix.schemas {
		score := 0.0
		for _, t := range q {
			f := float64(ix.tf[i][t])
			if f == 0 {
				continue
			}
			idf := math.Log(1 + (N-float64(ix.df[t])+0.5)/(float64(ix.df[t])+0.5))
			score += idf * f * 2.2 / (f + 1.2*(0.25+0.75*float64(ix.dl[i])/math.Max(ix.avg, 1)))
		}
		if score > 0 {
			hits = append(hits, hit{i, score})
		}
	}
	sort.Slice(hits, func(a, b int) bool {
		if hits[a].s != hits[b].s {
			return hits[a].s > hits[b].s
		}
		return ix.schemas[hits[a].i].Name < ix.schemas[hits[b].i].Name
	})
	out := make([]int, len(hits))
	for i, h := range hits {
		out[i] = h.i
	}
	return out
}

// Run answers a tool_search call: an exact name returns that tool's full
// schema; a server name pages that server's tools; otherwise BM25 results.
func (ix *Index) Run(query string, limit int) string {
	q := strings.TrimSpace(query)
	for _, s := range ix.schemas {
		if strings.EqualFold(s.Name, q) {
			return describe(s)
		}
	}
	var group []llm.ToolSchema
	for _, s := range ix.schemas {
		if strings.EqualFold(Group(s.Name), strings.TrimPrefix(q, "mcp__")) {
			group = append(group, s)
		}
	}
	res := group
	if len(res) == 0 {
		res = ix.Search(q, limit)
	} else if limit > 0 && len(res) > limit {
		res = res[:limit]
	}
	if len(res) == 0 {
		return "no deferred tool matches " + strconv.Quote(q) + " — try other keywords or a server name from the catalog"
	}
	var b strings.Builder
	for _, s := range res {
		b.WriteString(describe(s) + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func describe(s llm.ToolSchema) string {
	return fmt.Sprintf("%s — %s\nschema: %s", s.Name, s.Description, string(s.Parameters))
}

// Has reports whether name is a deferred tool.
func (ix *Index) Has(name string) bool {
	for _, s := range ix.schemas {
		if s.Name == name {
			return true
		}
	}
	return false
}

// Schema returns the deferred tool's schema.
func (ix *Index) Schema(name string) (llm.ToolSchema, bool) {
	for _, s := range ix.schemas {
		if s.Name == name {
			return s, true
		}
	}
	return llm.ToolSchema{}, false
}

// ---- lossless argument repair --------------------------------------------

// Coerce repairs argument types that models commonly get wrong when a schema
// is not inline: numeric/boolean strings, scalars where arrays are expected,
// object-wrapped arrays ({"items":[…]} or {"0":…,"1":…}), and JSON-encoded
// objects/arrays passed as strings. Anything it cannot repair losslessly is
// left untouched for the normal validator to reject.
func Coerce(args json.RawMessage, schema json.RawMessage) json.RawMessage {
	var sch struct {
		Properties map[string]struct {
			Type  string `json:"type"`
			Items struct {
				Type string `json:"type"`
			} `json:"items"`
		} `json:"properties"`
	}
	var in map[string]json.RawMessage
	if json.Unmarshal(schema, &sch) != nil || json.Unmarshal(args, &in) != nil {
		return args
	}
	changed := false
	for k, p := range sch.Properties {
		raw, ok := in[k]
		if !ok {
			continue
		}
		if nv, ok := coerceOne(raw, p.Type, p.Items.Type); ok {
			in[k] = nv
			changed = true
		}
	}
	if !changed {
		return args
	}
	out, err := json.Marshal(in)
	if err != nil {
		return args
	}
	return out
}

func coerceOne(raw json.RawMessage, typ, itemType string) (json.RawMessage, bool) {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return nil, false
	}
	enc := func(x any) (json.RawMessage, bool) {
		b, err := json.Marshal(x)
		return b, err == nil
	}
	switch typ {
	case "number", "integer":
		if s, ok := v.(string); ok {
			if f, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil {
				if typ == "integer" && f != math.Trunc(f) {
					return nil, false
				}
				return enc(f)
			}
		}
	case "boolean":
		if s, ok := v.(string); ok {
			switch strings.ToLower(strings.TrimSpace(s)) {
			case "true":
				return enc(true)
			case "false":
				return enc(false)
			}
		}
	case "string":
		switch t := v.(type) {
		case float64, bool:
			return enc(fmt.Sprint(t))
		}
	case "array":
		switch t := v.(type) {
		case []any:
			return nil, false
		case string:
			var arr []any
			if json.Unmarshal([]byte(t), &arr) == nil {
				return enc(arr)
			}
			if itemType == "string" || itemType == "" {
				return enc([]any{t})
			}
		case map[string]any:
			if inner, ok := t["items"].([]any); ok && len(t) == 1 {
				return enc(inner)
			}
			if arr, ok := indexedObject(t); ok {
				return enc(arr)
			}
		default:
			return enc([]any{t})
		}
	case "object":
		if s, ok := v.(string); ok {
			var m map[string]any
			if json.Unmarshal([]byte(s), &m) == nil {
				return enc(m)
			}
		}
	}
	return nil, false
}

// indexedObject turns {"0":a,"1":b} into [a,b].
func indexedObject(m map[string]any) ([]any, bool) {
	if len(m) == 0 {
		return nil, false
	}
	out := make([]any, len(m))
	for k, v := range m {
		i, err := strconv.Atoi(k)
		if err != nil || i < 0 || i >= len(m) {
			return nil, false
		}
		out[i] = v
	}
	return out, true
}

// ---- hybrid retrieval ---------------------------------------------------------

// Embedder turns text into vectors (structurally compatible with rag.Embedder,
// e.g. a local Ollama bge-m3). Optional: without one, search fuses BM25 with a
// character-trigram ranker, which needs no model.
type Embedder interface {
	Embed(ctx context.Context, texts []string) ([][]float32, error)
}

// SetEmbedder embeds every deferred schema once. On any failure the index keeps
// working lexically and the error is returned for logging.
func (ix *Index) SetEmbedder(ctx context.Context, e Embedder) error {
	if e == nil || len(ix.schemas) == 0 {
		return nil
	}
	// Disk cache (issues #44/#71): keyed by endpoint-aware embedder
	// identity + schema hash. A hit skips every schema embed call; query
	// embeds still happen per search.
	if modelID := embedderID(e); modelID != "" {
		dir := embedCacheDir()
		key := schemasKey(modelID, ix.schemas)
		if vecs, ok := loadVecCache(dir, modelID, key, len(ix.schemas)); ok {
			ix.emb, ix.vecs = e, vecs
			return nil
		}
		defer func() {
			if len(ix.vecs) == len(ix.schemas) {
				storeVecCache(dir, modelID, key, ix.vecs)
			}
		}()
	}
	texts := make([]string, len(ix.schemas))
	for i, s := range ix.schemas {
		texts[i] = schemaText(s)
	}
	var vecs [][]float32
	for start := 0; start < len(texts); start += 64 {
		end := start + 64
		if end > len(texts) {
			end = len(texts)
		}
		v, err := e.Embed(ctx, texts[start:end])
		if err != nil {
			return fmt.Errorf("tool search embeddings disabled: %w", err)
		}
		if len(v) != end-start {
			return fmt.Errorf("tool search embeddings disabled: got %d vectors for %d tools", len(v), end-start)
		}
		vecs = append(vecs, v...)
	}
	ix.emb, ix.vecs = e, vecs
	return nil
}

func schemaText(s llm.ToolSchema) string {
	return strings.ReplaceAll(s.Name, "__", " ") + ". " + s.Description + " " + paramText(s.Parameters)
}

func trigrams(s string) map[string]float64 {
	s = " " + strings.Join(tokenize(s), " ") + " "
	out := map[string]float64{}
	r := []rune(s)
	for i := 0; i+3 <= len(r); i++ {
		out[string(r[i:i+3])]++
	}
	return out
}

func (ix *Index) buildGrams() {
	ix.grams = make([]map[string]float64, len(ix.schemas))
	for i, s := range ix.schemas {
		g := trigrams(schemaText(s))
		ix.grams[i] = g
		for k := range g {
			ix.gdf[k]++
		}
	}
	N := float64(len(ix.schemas))
	for i, g := range ix.grams {
		norm := 0.0
		for k, f := range g {
			w := (1 + math.Log(f)) * math.Log(1+N/float64(ix.gdf[k]))
			g[k] = w
			norm += w * w
		}
		norm = math.Sqrt(norm)
		if norm > 0 {
			for k := range g {
				g[k] /= norm
			}
		}
		ix.grams[i] = g
	}
}

// gramRank ranks by tf-idf cosine over character trigrams: tolerant of
// morphology, typos and partial words that BM25's exact tokens miss.
func (ix *Index) gramRank(query string) []int {
	qg := trigrams(query)
	N := float64(len(ix.schemas))
	norm := 0.0
	for k, f := range qg {
		idf := math.Log(1 + N/float64(ix.gdf[k]+1))
		qg[k] = (1 + math.Log(f)) * idf
		norm += qg[k] * qg[k]
	}
	norm = math.Sqrt(norm)
	type hit struct {
		i int
		s float64
	}
	var hits []hit
	for i, g := range ix.grams {
		dot := 0.0
		for k, w := range qg {
			dot += w * g[k]
		}
		if norm > 0 && dot/norm > 0.05 {
			hits = append(hits, hit{i, dot / norm})
		}
	}
	sort.Slice(hits, func(a, b int) bool {
		if hits[a].s != hits[b].s {
			return hits[a].s > hits[b].s
		}
		return ix.schemas[hits[a].i].Name < ix.schemas[hits[b].i].Name
	})
	out := make([]int, len(hits))
	for i, h := range hits {
		out[i] = h.i
	}
	return out
}

func (ix *Index) embedRank(query string) []int {
	if ix.emb == nil || len(ix.vecs) != len(ix.schemas) {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	qv, err := ix.emb.Embed(ctx, []string{query})
	if err != nil || len(qv) != 1 {
		return nil // degrade to lexical for this query
	}
	type hit struct {
		i int
		s float64
	}
	hits := make([]hit, 0, len(ix.vecs))
	for i, v := range ix.vecs {
		hits = append(hits, hit{i, cosine32(qv[0], v)})
	}
	sort.Slice(hits, func(a, b int) bool {
		if hits[a].s != hits[b].s {
			return hits[a].s > hits[b].s
		}
		return ix.schemas[hits[a].i].Name < ix.schemas[hits[b].i].Name
	})
	out := make([]int, len(hits))
	for i, h := range hits {
		out[i] = h.i
	}
	return out
}

func cosine32(a, b []float32) float64 {
	var dot, na, nb float64
	for i := 0; i < len(a) && i < len(b); i++ {
		dot += float64(a[i] * b[i])
		na += float64(a[i] * a[i])
		nb += float64(b[i] * b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

// fuse combines rankings with reciprocal-rank fusion: robust to the
// rankers' incomparable score scales. Weights and k are the tuned values
// (issue #44): BM25 counts double so exact matches are not diluted.
func fuse(k float64, weights []float64, ranks ...[]int) []int {
	score := map[int]float64{}
	for ri, r := range ranks {
		for pos, idx := range r {
			score[idx] += weights[ri] / (k + float64(pos+1))
		}
	}
	type kv struct {
		i int
		s float64
	}
	var all []kv
	for i, s := range score {
		all = append(all, kv{i, s})
	}
	sort.Slice(all, func(a, b int) bool {
		if all[a].s != all[b].s {
			return all[a].s > all[b].s
		}
		return all[a].i < all[b].i
	})
	out := make([]int, len(all))
	for i, k := range all {
		out[i] = k.i
	}
	return out
}

// Search returns up to n schemas: BM25, trigram and (when configured)
// embedding rankings fused by reciprocal rank.
func (ix *Index) Search(query string, n int) []llm.ToolSchema {
	return ix.search(query, n, true, true)
}

// search lets the eval toggle individual rankers.
func (ix *Index) search(query string, n int, useGrams, useEmbed bool) []llm.ToolSchema {
	if n <= 0 {
		n = 5
	}
	ranks := [][]int{ix.bm25Rank(query)}
	weights := []float64{ix.wBM25}
	if useGrams {
		ranks = append(ranks, ix.gramRank(query))
		weights = append(weights, ix.wGram)
	}
	if useEmbed {
		if er := ix.embedRank(query); er != nil {
			ranks = append(ranks, er)
			weights = append(weights, ix.wEmbed)
		}
	}
	var out []llm.ToolSchema
	for _, i := range fuse(ix.rrfK, weights, ranks...) {
		if len(out) == n {
			break
		}
		out = append(out, ix.schemas[i])
	}
	return out
}
