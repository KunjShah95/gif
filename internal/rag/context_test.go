package rag

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// blockingEmbedder waits for cancellation, proving the caller's context is
// threaded into embedding.
type blockingEmbedder struct{ calls int }

func (e *blockingEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	e.calls++
	<-ctx.Done()
	return nil, ctx.Err()
}
func (e *blockingEmbedder) Model() string { return "blocking" }

func TestQueryContextStopsEmbeddingOnCancel(t *testing.T) {
	ix := &Index{
		Root:       t.TempDir(),
		Files:      map[string]FileIdx{"a.go": {Path: "a.go"}},
		BySym:      map[string][]Symbol{},
		Embeddings: map[string][]float32{"a.go": {1}},
		EmbedModel: "blocking",
		Embedder:   &blockingEmbedder{},
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan string, 1)
	go func() { done <- ix.QueryContext(ctx, "some query", 1000) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("QueryContext ignored cancellation")
	}
}

func TestBuildContextStopsEmbeddingOnCancel(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("package demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	ix, err := BuildWithEmbedderContext(ctx, dir, &blockingEmbedder{})
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("BuildWithEmbedderContext ignored cancellation")
	}
	if ix.EmbedError == "" {
		t.Fatal("expected the cancellation to be recorded as EmbedError")
	}
	if len(ix.Files) != 1 {
		t.Fatalf("lexical index lost: %+v", ix.Files)
	}
}
