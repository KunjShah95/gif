// Embeddings for hybrid retrieval (issue #6): optional, local-first.
// When GIF_EMBED_MODEL is set (e.g. bge-m3 pulled in Ollama), the index stores
// one vector per file and Query blends cosine similarity into the lexical
// score. No embeddings -> the existing lexical ranking is unchanged.
package rag

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Embedder turns text batches into vectors. Implementations must return one
// vector per input, in order.
type Embedder interface {
	Embed(ctx context.Context, texts []string) ([][]float32, error)
	Model() string
}

// OllamaEmbedder calls a local Ollama server (`/api/embed`, falling back to
// the OpenAI-compatible `/v1/embeddings`).
type OllamaEmbedder struct {
	BaseURL string // e.g. http://localhost:11434
	ModelID string
	// APIKey, when set, is sent as a Bearer token — this is what makes the
	// OpenAI-compatible path work against hosted embedding APIs (issue #44),
	// not just a local Ollama. From GIF_EMBED_API_KEY; env only, never yaml.
	APIKey string
	Client *http.Client
}

func (e *OllamaEmbedder) Model() string { return e.ModelID }

// Endpoint() is the normalized embedder base URL (issue #71): the same model
// name served from a different endpoint must not share cache entries.
func (e *OllamaEmbedder) Endpoint() string {
	base := strings.TrimRight(e.BaseURL, "/")
	base = strings.TrimSuffix(base, "/v1")
	return strings.TrimRight(base, "/")
}

func (e *OllamaEmbedder) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}
	return &http.Client{Timeout: 2 * time.Minute}
}

func (e *OllamaEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	base := strings.TrimRight(strings.TrimSuffix(strings.TrimRight(e.BaseURL, "/"), "/v1"), "/")
	payload, _ := json.Marshal(map[string]any{"model": e.ModelID, "input": texts})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/embed", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if e.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+e.APIKey)
	}
	resp, err := e.client().Do(req)
	if err != nil {
		return nil, fmt.Errorf("embed via ollama %s: %w", base, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if resp.StatusCode == http.StatusNotFound {
		return e.embedOpenAICompat(ctx, base, texts)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("embed http %d: %s", resp.StatusCode, trunc(string(body), 300))
	}
	var parsed struct {
		Embeddings [][]float32 `json:"embeddings"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("decode ollama embeddings: %w", err)
	}
	if len(parsed.Embeddings) != len(texts) {
		return nil, fmt.Errorf("embedder returned %d vectors for %d inputs", len(parsed.Embeddings), len(texts))
	}
	return parsed.Embeddings, nil
}

func (e *OllamaEmbedder) embedOpenAICompat(ctx context.Context, base string, texts []string) ([][]float32, error) {
	payload, _ := json.Marshal(map[string]any{"model": e.ModelID, "input": texts})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/embeddings", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if e.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+e.APIKey)
	}
	resp, err := e.client().Do(req)
	if err != nil {
		return nil, fmt.Errorf("embed via %s/v1/embeddings: %w", base, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("embed http %d: %s", resp.StatusCode, trunc(string(body), 300))
	}
	var parsed struct {
		Data []struct {
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("decode embeddings: %w", err)
	}
	out := make([][]float32, 0, len(parsed.Data))
	for _, d := range parsed.Data {
		out = append(out, d.Embedding)
	}
	if len(out) != len(texts) {
		return nil, fmt.Errorf("embedder returned %d vectors for %d inputs", len(out), len(texts))
	}
	return out, nil
}

// EmbedderFromEnv returns an Ollama embedder when GIF_EMBED_MODEL is set.
// GIF_EMBED_BASE_URL (or OLLAMA_HOST) overrides the endpoint.
func EmbedderFromEnv() Embedder {
	model := strings.TrimSpace(os.Getenv("GIF_EMBED_MODEL"))
	if model == "" {
		return nil
	}
	base := os.Getenv("GIF_EMBED_BASE_URL")
	if base == "" {
		base = os.Getenv("OLLAMA_HOST")
	}
	if base == "" {
		base = "http://localhost:11434"
	}
	if !strings.Contains(base, "://") {
		base = "http://" + base
	}
	return &OllamaEmbedder{BaseURL: base, ModelID: model, APIKey: strings.TrimSpace(os.Getenv("GIF_EMBED_API_KEY"))}
}

// maxEmbedFiles caps how many files are embedded at build time so `gif index`
// stays fast on large repositories (0 disables the cap).
func maxEmbedFiles() int {
	if v := strings.TrimSpace(os.Getenv("GIF_EMBED_MAX_FILES")); v != "" {
		n := 0
		_, _ = fmt.Sscanf(v, "%d", &n)
		if n >= 0 {
			return n
		}
	}
	return 500
}

// embedFiles fills Embeddings for up to maxEmbedFiles indexed files.
func (ix *Index) embedFiles(ctx context.Context, emb Embedder) error {
	if emb == nil || len(ix.Files) == 0 {
		return nil
	}
	paths := make([]string, 0, len(ix.Files))
	for p := range ix.Files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	if limit := maxEmbedFiles(); limit > 0 && len(paths) > limit {
		paths = paths[:limit]
	}
	// Incremental reuse (issue #81): paths whose cached vector is still
	// valid (same embed model, unchanged file entry carried by Build)
	// are not re-embedded; only missing/changed files cost embed calls.
	vecs := make(map[string][]float32, len(paths))
	var missing []string
	for _, p := range paths {
		if v, ok := ix.reuseEmbeddings[p]; ok && len(v) > 0 {
			vecs[p] = v
		} else {
			missing = append(missing, p)
		}
	}
	const batch = 16
	for start := 0; start < len(missing); start += batch {
		if err := ctx.Err(); err != nil {
			return err
		}
		end := min(start+batch, len(missing))
		texts := make([]string, 0, end-start)
		for _, p := range missing[start:end] {
			texts = append(texts, ix.fileSummary(p))
		}
		got, err := emb.Embed(ctx, texts)
		if err != nil {
			return err
		}
		for i, p := range missing[start:end] {
			vecs[p] = normalize(got[i])
		}
	}
	ix.Embeddings = vecs
	ix.EmbedModel = emb.Model()
	return nil
}

func (ix *Index) fileSummary(rel string) string {
	f := ix.Files[rel]
	var b strings.Builder
	b.WriteString(rel)
	for _, s := range f.Symbols {
		b.WriteString(" " + s.Kind + " " + s.Name)
	}
	data, err := os.ReadFile(filepath.Join(ix.Root, rel))
	if err == nil {
		b.WriteString("\n")
		text := string(data)
		if len(text) > 1500 {
			text = text[:1500]
		}
		b.WriteString(text)
	}
	return b.String()
}

// semanticScores adds cosine similarity to the lexical score map.
func (ix *Index) semanticScores(ctx context.Context, query string, scores map[string]int) bool {
	if len(ix.Embeddings) == 0 {
		return false
	}
	emb := ix.Embedder
	if emb == nil {
		if ix.EmbedModel == "" {
			return false
		}
		emb = EmbedderFromEnv()
		if emb == nil {
			return false
		}
	}
	got, err := emb.Embed(ctx, []string{query})
	if err != nil || len(got) != 1 {
		return false
	}
	q := normalize(got[0])
	used := false
	for p, v := range ix.Embeddings {
		sim := cosine(q, v)
		if sim > 0.15 {
			scores[p] += int(math.Round(sim * 25))
			used = true
		}
	}
	return used
}

func normalize(v []float32) []float32 {
	var sum float64
	for _, x := range v {
		sum += float64(x) * float64(x)
	}
	if sum == 0 {
		return v
	}
	n := float32(math.Sqrt(sum))
	out := make([]float32, len(v))
	for i, x := range v {
		out[i] = x / n
	}
	return out
}

func cosine(a, b []float32) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	var dot float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
	}
	return dot
}

func trunc(s string, n int) string {
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}
