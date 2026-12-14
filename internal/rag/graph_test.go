package rag

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// countEmbedder wraps fakeEmbedder and counts embedded texts.
type countEmbedder struct {
	inner *fakeEmbedder
	model string
	texts int
}

func (c *countEmbedder) Model() string {
	if c.model != "" {
		return c.model
	}
	return c.inner.Model()
}

func (c *countEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	c.texts += len(texts)
	return c.inner.Embed(ctx, texts)
}

func writeRel(t *testing.T, root, rel, body string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestIncrementalBuildReusesEmbeddingsByHash(t *testing.T) {
	root := t.TempDir()
	writeRel(t, root, "a.go", "package demo\nfunc Add(a, b int) int { return a + b }\n")
	writeRel(t, root, "b.go", "package demo\nfunc Greet(s string) string { return s }\n")

	c1 := &countEmbedder{inner: &fakeEmbedder{}}
	_, err := BuildWithEmbedder(root, c1)
	if err != nil {
		t.Fatal(err)
	}
	if c1.texts != 2 {
		t.Fatalf("first build must embed both files, embedded %d texts", c1.texts)
	}
	if _, err := os.Stat(cacheIndexPath(root)); err != nil {
		t.Fatalf("build must persist the incremental cache: %v", err)
	}

	// Unchanged second build: zero embed calls (issue #81 acceptance).
	c2 := &countEmbedder{inner: &fakeEmbedder{}}
	ix2, err := BuildWithEmbedder(root, c2)
	if err != nil {
		t.Fatal(err)
	}
	if c2.texts != 0 {
		t.Fatalf("unchanged rebuild must make zero embed calls, embedded %d texts", c2.texts)
	}
	if len(ix2.Embeddings) != 2 {
		t.Fatalf("reused embeddings = %d, want 2", len(ix2.Embeddings))
	}

	// Change exactly one file: exactly that file is re-embedded.
	writeRel(t, root, "a.go", "package demo\nfunc Add(a, b int) int { return a + b + 1 }\n")
	c3 := &countEmbedder{inner: &fakeEmbedder{}}
	if _, err := BuildWithEmbedder(root, c3); err != nil {
		t.Fatal(err)
	}
	if c3.texts != 1 {
		t.Fatalf("one changed file must re-embed exactly 1 text, got %d", c3.texts)
	}

	// Embed-model change invalidates the cached vectors.
	c4 := &countEmbedder{inner: &fakeEmbedder{}, model: "other-model"}
	if _, err := BuildWithEmbedder(root, c4); err != nil {
		t.Fatal(err)
	}
	if c4.texts != 2 {
		t.Fatalf("embed-model change must re-embed all files, got %d", c4.texts)
	}

	// Deleted files drop out of the index (and its embeddings).
	if err := os.Remove(filepath.Join(root, "b.go")); err != nil {
		t.Fatal(err)
	}
	ix5, err := BuildWithEmbedder(root, &countEmbedder{inner: &fakeEmbedder{}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := ix5.Files["b.go"]; ok {
		t.Fatal("deleted file must drop out of the index")
	}
	if _, ok := ix5.Embeddings["b.go"]; ok {
		t.Fatal("deleted file must drop out of the embeddings")
	}

	// Corrupt cache is ignored safely (full build).
	if err := os.MkdirAll(filepath.Dir(cacheIndexPath(root)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cacheIndexPath(root), []byte("not json{"), 0o644); err != nil {
		t.Fatal(err)
	}
	c6 := &countEmbedder{inner: &fakeEmbedder{}}
	ix6, err := BuildWithEmbedder(root, c6)
	if err != nil {
		t.Fatalf("corrupt cache must degrade to a full build: %v", err)
	}
	if len(ix6.Files) != 1 || c6.texts != 1 {
		t.Fatalf("corrupt-cache build: files=%d texts=%d, want 1/1", len(ix6.Files), c6.texts)
	}
}

func TestNeighbourExpansionSurfacesCausalFile(t *testing.T) {
	root := t.TempDir()
	writeRel(t, root, "go.mod", "module fixture\n\ngo 1.22\n")
	writeRel(t, root, "pkg/causal/causal.go", "package causal\n\n// Tripwire guards the invariant.\nfunc Tripwire() string { return \"tripped\" }\n")
	writeRel(t, root, "pkg/other/other.go", "package other\n\nfunc Unrelated() string { return \"meh\" }\n")
	writeRel(t, root, "cmd/main.go", "package main\n\nimport \"fixture/pkg/causal\"\n\nfunc main() { _ = causal.Tripwire() }\n")

	ix, err := Build(root)
	if err != nil {
		t.Fatal(err)
	}
	// The goal never names Tripwire/causal: the causal file can only
	// surface through the reference edge from the seeded main file.
	pack := strings.ReplaceAll(ix.Query("fix the main entrypoint crash", 8000), "\\", "/")
	if !strings.Contains(pack, "pkg/causal/causal.go") {
		t.Fatalf("neighbour expansion must surface the causal file:\n%s", pack)
	}
	if !strings.Contains(pack, "linked:") || !strings.Contains(pack, "Tripwire") {
		t.Fatalf("pack must cite the graph link with a path:line:\n%s", pack)
	}
	if !strings.Contains(pack, "pkg/causal/causal.go:") {
		t.Fatalf("pack must carry a path:line citation for the causal file:\n%s", pack)
	}
}

func TestNeighbourBoostStaysBelowExactSymbolHit(t *testing.T) {
	ix := &Index{
		Root:   t.TempDir(),
		Module: "fixture",
		Files: map[string]FileIdx{
			"pkg/causal/causal.go": {Path: "pkg/causal/causal.go", Symbols: []Symbol{{Name: "Tripwire", Kind: "func", Path: "pkg/causal/causal.go", Line: 3}}},
			"cmd/main.go":          {Path: "cmd/main.go", Symbols: []Symbol{{Name: "main", Kind: "func", Path: "cmd/main.go", Line: 1}}, Imports: []string{"fixture/pkg/causal"}, Refs: []string{"causal", "tripwire"}},
			"exact.go":             {Path: "exact.go", Symbols: []Symbol{{Name: "Tripwire", Kind: "func", Path: "exact.go", Line: 1}}},
		},
		BySym: map[string][]Symbol{},
	}
	ix.rebuildBySym()
	scores := map[string]int{"exact.go": 10}
	reasons := ix.neighbourBoost(scores)
	if scores["cmd/main.go"] == 0 {
		t.Fatal("importer of a seeded file must be boosted into the pack")
	}
	if scores["cmd/main.go"] >= scores["exact.go"] {
		t.Fatalf("neighbour boost (%d) must stay below an exact symbol hit (%d)", scores["cmd/main.go"], scores["exact.go"])
	}
	if len(reasons["cmd/main.go"]) == 0 {
		t.Fatalf("importer needs a link reason: %v", reasons)
	}
}
