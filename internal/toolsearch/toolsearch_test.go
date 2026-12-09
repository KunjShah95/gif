package toolsearch

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/KunjShah95/gif/internal/llm"
)

func mk(name, desc, params string) llm.ToolSchema {
	return llm.ToolSchema{Name: name, Description: desc, Parameters: json.RawMessage(params)}
}

func many(n int) []llm.ToolSchema {
	var out []llm.ToolSchema
	for i := 0; i < n; i++ {
		out = append(out, mk(fmt.Sprintf("srv%d__tool%d", i%4, i), "does thing number "+fmt.Sprint(i), `{"type":"object","properties":{"x":{"type":"string"}}}`))
	}
	return out
}

func TestPlanDefersByCountAndTokens(t *testing.T) {
	if p := PlanTools(many(10), 128000); len(p.Deferred) != 0 || len(p.Inline) != 10 {
		t.Fatal("small sets stay inline")
	}
	if p := PlanTools(many(65), 1000000); len(p.Deferred) != 65 || len(p.Inline) != 0 {
		t.Fatal("more than 64 tools must defer ALL extension tools together")
	}
	big := []llm.ToolSchema{mk("a__big", strings.Repeat("d", 120000), `{}`)}
	if p := PlanTools(big, 1000000); len(p.Deferred) != 1 {
		t.Fatal("token budget must defer")
	}
	// 0.15×window caps small windows: 10k window → 1.5k tokens
	if p := PlanTools([]llm.ToolSchema{mk("a__x", strings.Repeat("d", 8000), `{}`)}, 10000); len(p.Deferred) != 1 {
		t.Fatal("window-relative cap must defer on small windows")
	}
}

func TestCatalogGroupsAndNeverImpliesMissing(t *testing.T) {
	p := PlanTools(many(80), 1000000)
	c := p.Catalog()
	if !strings.Contains(c, "srv0") || !strings.Contains(c, "tool_search") {
		t.Fatalf("catalog:\n%s", c)
	}
	if len(c)/4 > CatalogTokens {
		t.Fatalf("catalog is %d tokens > %d", len(c)/4, CatalogTokens)
	}
	// each listed server line is either complete or a count: never truncated mid-list
	for _, ln := range strings.Split(c, "\n")[1:] {
		if strings.Contains(ln, "…") {
			t.Fatalf("partial listing: %q", ln)
		}
	}
	if (Plan{}).Catalog() != "" {
		t.Fatal("no deferral → no catalog")
	}
	// Frozen: same input gives byte-identical output.
	if p.Catalog() != PlanTools(many(80), 1000000).Catalog() {
		t.Fatal("catalog must be deterministic")
	}
}

func TestBM25AndRun(t *testing.T) {
	ix := NewIndex([]llm.ToolSchema{
		mk("gh__create_issue", "Create a GitHub issue in a repository", `{"properties":{"title":{"description":"issue title"}}}`),
		mk("gh__list_prs", "List pull requests", `{}`),
		mk("db__run_query", "Execute a SQL query against the database", `{"properties":{"sql":{"description":"statement"}}}`),
	})
	if r := ix.Search("sql database", 3); len(r) == 0 || r[0].Name != "db__run_query" {
		t.Fatalf("%v", r)
	}
	if r := ix.Search("issueTitle", 3); len(r) == 0 || r[0].Name != "gh__create_issue" {
		t.Fatal("camelCase query should match param words")
	}
	if out := ix.Run("gh__list_prs", 5); !strings.Contains(out, "schema:") || strings.Count(out, "\n") != 1 {
		t.Fatalf("exact name returns exactly that tool:\n%s", out)
	}
	if out := ix.Run("gh", 5); !strings.Contains(out, "create_issue") || !strings.Contains(out, "list_prs") || strings.Contains(out, "run_query") {
		t.Fatalf("server listing:\n%s", out)
	}
	if out := ix.Run("zzz nothing", 5); !strings.Contains(out, "no deferred tool matches") {
		t.Fatal(out)
	}
	if !ix.Has("db__run_query") || ix.Has("nope") {
		t.Fatal("Has")
	}
}

func TestCoerce(t *testing.T) {
	schema := json.RawMessage(`{"properties":{"n":{"type":"integer"},"f":{"type":"boolean"},"tags":{"type":"array","items":{"type":"string"}},"o":{"type":"object"},"s":{"type":"string"},"nums":{"type":"array","items":{"type":"number"}}}}`)
	in := json.RawMessage(`{"n":"42","f":"TRUE","tags":"solo","o":"{\"a\":1}","s":7,"nums":{"items":[1,2]}}`)
	var got map[string]any
	if err := json.Unmarshal(Coerce(in, schema), &got); err != nil {
		t.Fatal(err)
	}
	if got["n"] != float64(42) || got["f"] != true || got["s"] != "7" {
		t.Fatalf("%v", got)
	}
	if a, _ := got["tags"].([]any); len(a) != 1 || a[0] != "solo" {
		t.Fatalf("scalar→array: %v", got["tags"])
	}
	if o, _ := got["o"].(map[string]any); o["a"] != float64(1) {
		t.Fatalf("json string→object: %v", got["o"])
	}
	if a, _ := got["nums"].([]any); len(a) != 2 {
		t.Fatalf("object-wrapped array: %v", got["nums"])
	}
	// lossless: non-integral stays, garbage stays, valid input untouched
	if string(Coerce(json.RawMessage(`{"n":"1.5"}`), schema)) != `{"n":"1.5"}` {
		t.Fatal("must not truncate 1.5 to an integer")
	}
	ok := json.RawMessage(`{"n":3,"tags":["a"]}`)
	if string(Coerce(ok, schema)) != string(ok) {
		t.Fatal("valid arguments must pass through byte-identical")
	}
	if string(Coerce(json.RawMessage(`not json`), schema)) != "not json" {
		t.Fatal("unparseable args are left for the validator")
	}
}
