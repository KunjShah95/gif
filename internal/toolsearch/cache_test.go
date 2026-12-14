package toolsearch

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// countingEmbedder counts embedded texts and reports a model id so the
// disk cache engages.
type countingEmbedder struct {
	inner Embedder
	texts int
	calls int
}

func (c *countingEmbedder) Model() string { return "count-test-model" }

func (c *countingEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	c.texts += len(texts)
	c.calls++
	return c.inner.Embed(ctx, texts)
}

func TestVectorCacheSkipsSchemaEmbedsOnHit(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GIF_TOOLSEARCH_CACHE_DIR", dir)
	_, ix := evalCatalog()

	c1 := &countingEmbedder{inner: conceptEmbedder{}}
	if err := ix.SetEmbedder(context.Background(), c1); err != nil {
		t.Fatal(err)
	}
	if c1.texts == 0 {
		t.Fatal("first SetEmbedder must embed schemas")
	}

	_, ix2 := evalCatalog()
	c2 := &countingEmbedder{inner: conceptEmbedder{}}
	if err := ix2.SetEmbedder(context.Background(), c2); err != nil {
		t.Fatal(err)
	}
	if c2.texts != 0 {
		t.Fatalf("cache hit must make ZERO schema embed calls, got %d texts", c2.texts)
	}
	// Search still works off cached vectors (query embed via stand-in).
	res := ix2.Search("make a new bug report in github", 5)
	if len(res) == 0 {
		t.Fatal("search with cached vectors returned nothing")
	}
	_ = strings.Contains
}

// endpointEmbedder reports a fixed endpoint so cache identity is
// endpoint-aware (issue #71).
type endpointEmbedder struct {
	inner    Embedder
	model    string
	endpoint string
	texts    int
}

func (c *endpointEmbedder) Model() string    { return c.model }
func (c *endpointEmbedder) Endpoint() string { return c.endpoint }
func (c *endpointEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	c.texts += len(texts)
	return c.inner.Embed(ctx, texts)
}

func TestVecCacheSeparatesEndpointsWithSameModel(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GIF_TOOLSEARCH_CACHE_DIR", dir)
	_, ix := evalCatalog()

	c1 := &endpointEmbedder{inner: conceptEmbedder{}, model: "bge-m3", endpoint: "http://127.0.0.1:11434"}
	if err := ix.SetEmbedder(context.Background(), c1); err != nil {
		t.Fatal(err)
	}
	if c1.texts == 0 {
		t.Fatal("first endpoint must embed schemas")
	}
	// Same model name, DIFFERENT endpoint: must not hit c1's cache entry.
	_, ix2 := evalCatalog()
	c2 := &endpointEmbedder{inner: conceptEmbedder{}, model: "bge-m3", endpoint: "https://embeddings.example.com/v1"}
	if err := ix2.SetEmbedder(context.Background(), c2); err != nil {
		t.Fatal(err)
	}
	if c2.texts == 0 {
		t.Fatal("different endpoint with same model must miss the cache (issue #71)")
	}
	// Same model + same endpoint again: hit, zero embeds.
	_, ix3 := evalCatalog()
	c3 := &endpointEmbedder{inner: conceptEmbedder{}, model: "bge-m3", endpoint: "http://127.0.0.1:11434/"}
	if err := ix3.SetEmbedder(context.Background(), c3); err != nil {
		t.Fatal(err)
	}
	if c3.texts != 0 {
		t.Fatalf("same model+endpoint must hit cache, embedded %d texts", c3.texts)
	}
}

func TestVecCacheEvictionCapsEntries(t *testing.T) {
	dir := t.TempDir()
	old := vecCacheMaxEntries
	vecCacheMaxEntries = 3
	defer func() { vecCacheMaxEntries = old }()

	for i := 0; i < 8; i++ {
		storeVecCache(dir, fmt.Sprintf("model-%d", i), fmt.Sprintf("key-%d", i), [][]float32{{1, 2}})
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	jsons := 0
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".json") {
			jsons++
		}
	}
	if jsons > 3 {
		t.Fatalf("cache holds %d entries after eviction, want <= 3", jsons)
	}
	// The newest entry must survive pruning.
	if _, ok := loadVecCache(dir, "model-7", "key-7", 1); !ok {
		t.Fatal("newest cache entry must survive eviction")
	}
}

func TestVecCacheParallelStoresDoNotCorrupt(t *testing.T) {
	dir := t.TempDir()
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				storeVecCache(dir, "shared-model", fmt.Sprintf("key-%d", i), [][]float32{{float32(i), 2}})
			}
		}(i)
	}
	wg.Wait()
	for i := 0; i < 16; i++ {
		vecs, ok := loadVecCache(dir, "shared-model", fmt.Sprintf("key-%d", i), 1)
		if !ok || len(vecs) != 1 || vecs[0][0] != float32(i) {
			t.Fatalf("entry %d corrupted/lost: ok=%v vecs=%v", i, ok, vecs)
		}
	}
}

// TestFusionDefaultsPinned is the CI-visible synthetic regression guard for
// the tuned fusion defaults (issue #71): the real-embedder eval that chose
// these numbers is env-gated (docs/32, issue #44), so a silent edit here
// must fail loudly instead of rotting unnoticed.
func TestFusionDefaultsPinned(t *testing.T) {
	if defaultWeights != [3]float64{2, 1, 4} {
		t.Fatalf("defaultWeights = %v, want [2 1 4] (tuned in docs/32 issue #44; update docs/32 + this pin together)", defaultWeights)
	}
	if defaultRRFK != 30 {
		t.Fatalf("defaultRRFK = %v, want 30 (tuned in docs/32 issue #44; update docs/32 + this pin together)", defaultRRFK)
	}
	_ = filepath.Separator
}
