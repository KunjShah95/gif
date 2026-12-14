package toolsearch

import (
	"context"
	"strings"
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
