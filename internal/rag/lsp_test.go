package rag

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLSPBoostsRanking(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "hidden.go"), []byte("package demo\n\nfunc Alpha() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ix, err := BuildWithEmbedder(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	old := lspSymbolQuery
	lspSymbolQuery = func(context.Context, string, string) ([]Symbol, error) {
		return []Symbol{{Name: "Alpha", Kind: "lsp", Path: "hidden.go", Line: 3}}, nil
	}
	defer func() { lspSymbolQuery = old }()

	// "zzz-nothing" has no lexical match anywhere: only gopls can surface it.
	pack := ix.Query("zzz-nothing", 2000)
	if !strings.Contains(pack, "hidden.go") {
		t.Fatalf("LSP symbols did not boost the file:\n%s", pack)
	}
	if !strings.Contains(pack, "gopls") {
		t.Fatalf("expected the gopls ranking note:\n%s", pack)
	}
}

func TestLSPResultsAreCached(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("package demo\nfunc Alpha() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ix, err := BuildWithEmbedder(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	old := lspSymbolQuery
	lspSymbolQuery = func(context.Context, string, string) ([]Symbol, error) {
		calls++
		return nil, nil
	}
	defer func() { lspSymbolQuery = old }()

	ix.Query("alpha beta", 2000)
	first := calls
	if first == 0 {
		t.Fatal("gopls was never called")
	}
	ix.Query("alpha beta", 2000)
	if calls != first {
		t.Fatalf("gopls called again for a cached query: %d -> %d", first, calls)
	}
}

func TestLSPUnindexedPathNotBoosted(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("package demo\nfunc Alpha() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ix, err := BuildWithEmbedder(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	old := lspSymbolQuery
	lspSymbolQuery = func(context.Context, string, string) ([]Symbol, error) {
		return []Symbol{{Name: "Dep", Kind: "lsp", Path: "dep/outside.go", Line: 1}}, nil
	}
	defer func() { lspSymbolQuery = old }()

	pack := ix.Query("alpha", 2000)
	if strings.Contains(pack, "dep/outside.go") {
		t.Fatalf("unindexed gopls path took a context slot:\n%s", pack)
	}
}

func TestLSPTimeoutDisablesFurtherQueries(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("package demo\nfunc Alpha() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ix, err := BuildWithEmbedder(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	old := lspSymbolQuery
	lspSymbolQuery = func(context.Context, string, string) ([]Symbol, error) {
		calls++
		return nil, context.DeadlineExceeded
	}
	defer func() { lspSymbolQuery = old }()

	ix.Query("alpha", 2000)
	first := calls
	ix.Query("beta", 2000)
	if calls != first {
		t.Fatalf("gopls kept being called after a timeout: %d -> %d", first, calls)
	}
}

func TestParseGoplsSymbols(t *testing.T) {
	root := t.TempDir()
	abs := filepath.ToSlash(filepath.Join(root, "sub", "a.go"))
	out := abs + ":12:3-9: func Alpha\n" + "text/x.go:1:1: Widget\n"
	syms := parseGoplsSymbols(root, out)
	if len(syms) != 2 {
		t.Fatalf("symbols = %+v", syms)
	}
	if syms[0].Path != "sub/a.go" || syms[0].Line != 12 || syms[0].Name != "Alpha" {
		t.Fatalf("first symbol = %+v", syms[0])
	}
	if syms[1].Path != "text/x.go" || syms[1].Name != "Widget" {
		t.Fatalf("second symbol = %+v", syms[1])
	}
}

func TestGoplsQueryDisabled(t *testing.T) {
	t.Setenv("GIF_LSP", "off")
	syms, err := goplsSymbolQuery(context.Background(), t.TempDir(), "Anything")
	if err != nil || syms != nil {
		t.Fatalf("syms=%v err=%v", syms, err)
	}
}
