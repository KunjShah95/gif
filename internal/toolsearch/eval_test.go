package toolsearch

import (
	"context"
	"fmt"
	"github.com/KunjShah95/gif/internal/llm"
	"strings"
	"testing"
)

// Synthetic recall eval (issue #32): 220 tools across 11 "servers", queried
// with paraphrases that deliberately avoid the tool's own verb wording.
// It measures retrieval only — no model is involved.

type evalServer struct {
	name  string
	nouns []string
}

var evalServers = []evalServer{
	{"github", []string{"issue", "pull request", "branch", "release", "gist"}},
	{"jira", []string{"ticket", "sprint", "epic", "board", "comment"}},
	{"slack", []string{"channel", "message", "reminder", "emoji", "workspace"}},
	{"gdrive", []string{"document", "folder", "spreadsheet", "permission", "revision"}},
	{"postgres", []string{"table", "index", "schema", "role", "backup"}},
	{"s3", []string{"bucket", "object", "policy", "lifecycle rule", "replica"}},
	{"calendar", []string{"event", "invite", "calendar", "attendee", "reminder alert"}},
	{"stripe", []string{"customer", "invoice", "subscription", "refund", "coupon"}},
	{"k8s", []string{"pod", "deployment", "namespace", "secret", "ingress"}},
	{"notion", []string{"page", "database", "block", "template", "workspace member"}},
	{"mail", []string{"draft", "label", "thread", "filter", "attachment"}},
}

type evalVerb struct {
	name      string
	desc      string   // used in the tool description
	paraphase []string // used in queries (never the tool's own wording)
}

var evalVerbs = []evalVerb{
	{"create", "Open a brand new %s", []string{"make a new", "add a", "set up a"}},
	{"list", "Enumerate every %s", []string{"show me all my", "browse the", "get an overview of"}},
	{"delete", "Permanently remove a %s", []string{"get rid of a", "erase a", "trash a"}},
	{"update", "Modify the fields of an existing %s", []string{"change a", "edit an", "tweak the"}},
}

func evalCatalog() (tools []string, idx *Index) {
	var ts = []struct{ name, desc string }{}
	for _, s := range evalServers {
		for _, n := range s.nouns {
			for _, v := range evalVerbs {
				name := s.name + "__" + v.name + "_" + strings.ReplaceAll(n, " ", "_")
				ts = append(ts, struct{ name, desc string }{name, fmt.Sprintf(v.desc, n) + " via the " + s.name + " service"})
			}
		}
	}
	var schemas = make([]string, 0, len(ts))
	for _, t := range ts {
		schemas = append(schemas, t.name)
	}
	var out = []struct{}{}
	_ = out
	list := make([]struct{ name, desc string }, len(ts))
	copy(list, ts)
	var all = make([]toolDef, len(list))
	for i, t := range list {
		all[i] = toolDef{t.name, t.desc}
	}
	return schemas, NewIndex(toSchemas(all))
}

type toolDef struct{ name, desc string }

func toSchemas(ds []toolDef) (out []llm.ToolSchema) {
	for _, d := range ds {
		out = append(out, mk(d.name, d.desc, `{"type":"object","properties":{"id":{"type":"string"}}}`))
	}
	return
}

type evalQuery struct {
	text   string
	target string // exact tool name (cue queries) or "verb_noun" suffix
	cue    bool
}

func evalQueries() []evalQuery {
	var qs []evalQuery
	for _, s := range evalServers {
		for ni, n := range s.nouns {
			for vi, v := range evalVerbs {
				p := v.paraphase[(ni+vi)%len(v.paraphase)]
				suffix := v.name + "_" + strings.ReplaceAll(n, " ", "_")
				qs = append(qs, evalQuery{text: fmt.Sprintf("%s %s in %s", p, n, s.name), target: s.name + "__" + suffix, cue: true})
				p2 := v.paraphase[(ni+vi+1)%len(v.paraphase)]
				qs = append(qs, evalQuery{text: fmt.Sprintf("%s %s", p2, n), target: suffix, cue: false})
			}
		}
	}
	return qs
}

func recall(ix *Index, qs []evalQuery, k int, grams bool) (float64, float64) {
	hit1, hitk := 0, 0
	for _, q := range qs {
		res := ix.search(q.text, k, grams, false)
		ok := func(name string) bool {
			if q.cue {
				return name == q.target
			}
			return strings.HasSuffix(name, "__"+q.target)
		}
		for i, r := range res {
			if ok(r.Name) {
				if i == 0 {
					hit1++
				}
				hitk++
				break
			}
		}
	}
	n := float64(len(qs))
	return float64(hit1) / n, float64(hitk) / n
}

func TestToolSearchRecallEval(t *testing.T) {
	names, ix := evalCatalog()
	if len(names) < 200 {
		t.Fatalf("catalog too small: %d", len(names))
	}
	qs := evalQueries()
	b1, b5 := recall(ix, qs, 5, false)
	h1, h5 := recall(ix, qs, 5, true)
	t.Logf("catalog=%d tools, queries=%d", len(names), len(qs))
	t.Logf("BM25 only        recall@1=%.3f recall@5=%.3f", b1, b5)
	t.Logf("BM25 + trigram   recall@1=%.3f recall@5=%.3f", h1, h5)
	if h5 < b5 {
		t.Fatalf("hybrid must not regress recall@5: %.3f < %.3f", h5, b5)
	}
	if h5 < 0.85 {
		t.Fatalf("hybrid recall@5 %.3f below the 0.85 floor", h5)
	}
}

// Harder set: queries name the object with a synonym the tool text never uses
// ("bug report" for issue). Lexical rankers cannot bridge this; it is what an
// embedding model is for, and the number below is the honest lexical floor.
var nounSynonyms = map[string]string{
	"issue": "bug report", "pull request": "code review request", "ticket": "support case", "sprint": "iteration",
	"channel": "chat room", "message": "chat post", "document": "text file", "folder": "directory",
	"table": "data grid", "backup": "snapshot copy", "bucket": "storage container", "object": "stored blob",
	"event": "appointment", "invite": "meeting request", "customer": "client account", "invoice": "bill",
	"refund": "money back", "pod": "container instance", "deployment": "rollout", "secret": "credential",
	"page": "wiki entry", "draft": "unsent email", "label": "tag", "thread": "conversation",
}

func synonymQueries() []evalQuery {
	var qs []evalQuery
	for _, s := range evalServers {
		for _, n := range s.nouns {
			syn, ok := nounSynonyms[n]
			if !ok {
				continue
			}
			for vi, v := range evalVerbs {
				p := v.paraphase[vi%len(v.paraphase)]
				qs = append(qs, evalQuery{text: fmt.Sprintf("%s %s in %s", p, syn, s.name), target: s.name + "__" + v.name + "_" + strings.ReplaceAll(n, " ", "_"), cue: true})
			}
		}
	}
	return qs
}

func TestToolSearchSynonymRecallIsReportedHonestly(t *testing.T) {
	_, ix := evalCatalog()
	qs := synonymQueries()
	b1, b5 := recall(ix, qs, 5, false)
	h1, h5 := recall(ix, qs, 5, true)
	t.Logf("synonym queries=%d (server named, object paraphrased)", len(qs))
	t.Logf("BM25 only        recall@1=%.3f recall@5=%.3f", b1, b5)
	t.Logf("BM25 + trigram   recall@1=%.3f recall@5=%.3f", h1, h5)
	if h5 < b5-0.03 {
		t.Fatalf("hybrid regressed beyond noise (3 pts): %.3f < %.3f", h5, b5)
	}
}

// typo(w) drops the second-to-last letter of words longer than 5 characters.
func typo(s string) string {
	f := strings.Fields(s)
	for i, w := range f {
		if len(w) > 5 {
			f[i] = w[:len(w)-2] + w[len(w)-1:]
		}
	}
	return strings.Join(f, " ")
}

func TestTrigramRankerRescuesTypos(t *testing.T) {
	_, ix := evalCatalog()
	var qs []evalQuery
	for _, q := range evalQueries() {
		if q.cue {
			q.text = typo(q.text)
			qs = append(qs, q)
		}
	}
	_, b5 := recall(ix, qs, 5, false)
	_, h5 := recall(ix, qs, 5, true)
	t.Logf("typo queries=%d  BM25 recall@5=%.3f  BM25+trigram recall@5=%.3f", len(qs), b5, h5)
	if h5 <= b5 {
		t.Fatalf("trigram ranker must rescue typos: %.3f <= %.3f", h5, b5)
	}
}

// conceptEmbedder is a stand-in for a real embedding model: it maps words to
// shared concept dimensions, so it can bridge synonyms. It verifies the
// fusion/wiring only; it says nothing about a real model's quality.
type conceptEmbedder struct{ fail bool }

var concepts = [][]string{
	{"issue", "bug", "report"}, {"pull", "request", "review", "code"}, {"ticket", "support", "case"}, {"channel", "chat", "room"},
	{"container", "pod", "instance"}, {"bucket", "storage"}, {"customer", "client", "account"}, {"invoice", "bill"},
	{"secret", "credential"}, {"folder", "directory"}, {"create", "open", "make", "add"}, {"delete", "remove", "erase", "rid", "trash"},
	{"list", "enumerate", "show", "browse", "overview"}, {"update", "modify", "change", "edit", "tweak"},
}

func (e conceptEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	if e.fail {
		return nil, fmt.Errorf("embedding backend down")
	}
	out := make([][]float32, len(texts))
	for i, tx := range texts {
		v := make([]float32, len(concepts))
		for _, tok := range tokenize(tx) {
			for ci, group := range concepts {
				for _, w := range group {
					if tok == stem(w) {
						v[ci]++
					}
				}
			}
		}
		out[i] = v
	}
	return out, nil
}

func TestEmbedderFusionLiftsSynonymRecallAndDegradesGracefully(t *testing.T) {
	_, ix := evalCatalog()
	qs := synonymQueries()
	_, before := recall(ix, qs, 5, true)
	if err := ix.SetEmbedder(context.Background(), conceptEmbedder{}); err != nil {
		t.Fatal(err)
	}
	hit := 0
	for _, q := range qs {
		for _, r := range ix.Search(q.text, 5) {
			if r.Name == q.target {
				hit++
				break
			}
		}
	}
	after := float64(hit) / float64(len(qs))
	t.Logf("synonym recall@5: lexical hybrid %.3f -> with (stand-in) embedder %.3f", before, after)
	if after <= before {
		t.Fatalf("embedding ranker should lift synonym recall: %.3f -> %.3f", before, after)
	}
	// a failing embedder must not break search
	_, ix2 := evalCatalog()
	if err := ix2.SetEmbedder(context.Background(), conceptEmbedder{fail: true}); err == nil {
		t.Fatal("expected the embedder error to be reported")
	}
	if len(ix2.Search("create issue in github", 5)) == 0 {
		t.Fatal("search must still work lexically when embeddings fail")
	}
}
