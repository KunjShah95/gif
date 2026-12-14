package toolsearch

// Real-embedder recall eval (issue #44). Env-gated: without GIF_EMBED_MODEL
// it skips with instructions; with an unreachable endpoint it skips too —
// CI never depends on a local model, but a developer machine with Ollama
// (bge-m3 pulled) gets REAL numbers for docs/32, replacing the stand-in.
//
//	GIF_EMBED_MODEL=bge-m3 go test ./internal/toolsearch/ -run RealEmbedder -v -count=1
//
// It also grid-searches the RRF weights/k on a tune split (first 6 servers)
// and reports the winner on the held-out split (remaining 5 servers), so
// adopted defaults are never tuned on the queries they are judged on.

import (
	"context"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/KunjShah95/gif/internal/rag"
)

type timingEmbedder struct {
	inner   Embedder
	texts   int
	totalMs float64
	queryMs []float64
}

func (e *timingEmbedder) Model() string {
	if m, ok := e.inner.(interface{ Model() string }); ok {
		return m.Model()
	}
	return ""
}

func (e *timingEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	start := time.Now()
	out, err := e.inner.Embed(ctx, texts)
	ms := float64(time.Since(start).Microseconds()) / 1000.0
	e.totalMs += ms
	e.texts += len(texts)
	if len(texts) == 1 {
		e.queryMs = append(e.queryMs, ms)
	}
	return out, err
}

func recallSyn(ix *Index, qs []evalQuery, withEmbed bool) (r1, r5 float64) {
	hit1, hit5 := 0, 0
	for _, q := range qs {
		for i, r := range ix.search(q.text, 5, true, withEmbed) {
			if r.Name == q.target {
				hit5++
				if i == 0 {
					hit1++
				}
				break
			}
		}
	}
	n := float64(len(qs))
	return float64(hit1) / n, float64(hit5) / n
}

type rankTriple struct {
	bm25, gram, embed []int
	q                 evalQuery
}

func fusedRecall(ix *Index, triples []rankTriple, k, wB, wG, wE float64) (r1, r5 float64) {
	hit1, hit5 := 0, 0
	for _, t := range triples {
		ranks := [][]int{t.bm25}
		weights := []float64{wB}
		if wG > 0 {
			ranks = append(ranks, t.gram)
			weights = append(weights, wG)
		}
		if wE > 0 {
			ranks = append(ranks, t.embed)
			weights = append(weights, wE)
		}
		for i, idx := range fuse(k, weights, ranks...) {
			if i >= 5 {
				break
			}
			if ix.schemas[idx].Name == t.q.target {
				hit5++
				if i == 0 {
					hit1++
				}
				break
			}
		}
	}
	n := float64(len(triples))
	return float64(hit1) / n, float64(hit5) / n
}

func TestRealEmbedderSynonymEval(t *testing.T) {
	if strings.TrimSpace(os.Getenv("GIF_EMBED_MODEL")) == "" {
		t.Skip("real-embedder eval (issue #44): set GIF_EMBED_MODEL=bge-m3 with a reachable Ollama/OpenAI-compatible endpoint")
	}
	emb := rag.EmbedderFromEnv()
	if emb == nil {
		t.Skip("no embedder from env (GIF_EMBED_MODEL set but EmbedderFromEnv returned nil)")
	}
	probeCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := emb.Embed(probeCtx, []string{"probe"}); err != nil {
		t.Skipf("embedding endpoint unavailable (%v) — lexical results unchanged", err)
	}
	// Cold schema timing: fresh cache dir for this run.
	t.Setenv("GIF_TOOLSEARCH_CACHE_DIR", t.TempDir())

	_, ix := evalCatalog()
	syn := synonymQueries()
	l1, l5 := recallSyn(ix, syn, false)
	t.Logf("synonym queries=%d  lexical hybrid recall@1=%.3f recall@5=%.3f", len(syn), l1, l5)

	timed := &timingEmbedder{inner: emb}
	start := time.Now()
	if err := ix.SetEmbedder(context.Background(), timed); err != nil {
		t.Fatal(err)
	}
	schemaMs := float64(time.Since(start).Microseconds()) / 1000.0
	dim := 0
	if len(ix.vecs) > 0 {
		dim = len(ix.vecs[0])
	}
	e1, e5 := recallSyn(ix, syn, true)
	t.Logf("with REAL embedder (%s, dim=%d): synonym recall@1=%.3f recall@5=%.3f", emb.Model(), dim, e1, e5)
	t.Logf("schema embed: %d texts in %.0fms (%.1fms/text incl. batching)", timed.texts, schemaMs, schemaMs/float64(max(timed.texts, 1)))

	// Paraphrase (cue) set must not regress with the embedder on.
	var cue []evalQuery
	for _, q := range evalQueries() {
		if q.cue {
			cue = append(cue, q)
		}
	}
	cl1, cl5 := recallSyn(ix, cue, false)
	ce1, ce5 := recallSyn(ix, cue, true)
	t.Logf("paraphrase cue queries=%d: lexical recall@5=%.3f -> with embedder recall@5=%.3f (recall@1 %.3f -> %.3f)", len(cue), cl5, ce5, cl1, ce1)

	if len(timed.queryMs) > 0 {
		sorted := append([]float64{}, timed.queryMs...)
		sort.Float64s(sorted)
		p50 := sorted[len(sorted)/2]
		t.Logf("query embed latency: n=%d p50=%.0fms max=%.0fms", len(sorted), p50, sorted[len(sorted)-1])
	}
	base := os.Getenv("GIF_EMBED_BASE_URL")
	if base == "" {
		base = os.Getenv("OLLAMA_HOST")
	}
	if base == "" {
		base = "http://localhost:11434"
	}
	if strings.Contains(base, "localhost") || strings.Contains(base, "127.0.0.1") {
		t.Logf("embed cost: $0 (local endpoint %s)", base)
	} else {
		t.Logf("embed cost: remote endpoint %s — not estimated here (no pricing configured)", base)
	}

	// --- Held-out RRF tuning on the synonym set ---
	var triples []rankTriple
	for _, q := range syn {
		triples = append(triples, rankTriple{bm25: ix.bm25Rank(q.text), gram: ix.gramRank(q.text), embed: ix.embedRank(q.text), q: q})
	}
	tuneServers := map[string]bool{}
	for _, s := range evalServers[:6] {
		tuneServers[s.name] = true
	}
	var tune, held []rankTriple
	for _, tr := range triples {
		server := strings.SplitN(tr.q.target, "__", 2)[0]
		if tuneServers[server] {
			tune = append(tune, tr)
		} else {
			held = append(held, tr)
		}
	}
	type cfg struct {
		k, wB, wG, wE float64
	}
	best := cfg{k: 60, wB: 2, wG: 1, wE: 2}
	bestR5 := -1.0
	for _, k := range []float64{30, 60} {
		for _, wB := range []float64{1, 2, 3} {
			for _, wG := range []float64{0, 1} {
				for _, wE := range []float64{0, 1, 2, 3, 4} {
					_, r5 := fusedRecall(ix, tune, k, wB, wG, wE)
					if r5 > bestR5 {
						bestR5 = r5
						best = cfg{k: k, wB: wB, wG: wG, wE: wE}
					}
				}
			}
		}
	}
	_, defTune5 := fusedRecall(ix, tune, 60, 2, 1, 2)
	_, defHeld5 := fusedRecall(ix, held, 60, 2, 1, 2)
	bTune1, _ := fusedRecall(ix, tune, best.k, best.wB, best.wG, best.wE)
	bHeld1, bHeld5 := fusedRecall(ix, held, best.k, best.wB, best.wG, best.wE)
	t.Logf("RRF tuning: tune=%d queries (6 servers), held-out=%d queries (5 servers)", len(tune), len(held))
	t.Logf("  default (k=60 w=2/1/2): tune recall@5=%.3f held-out recall@5=%.3f", defTune5, defHeld5)
	t.Logf("  best on tune (k=%.0f w=%.0f/%.0f/%.0f): tune recall@1=%.3f recall@5=%.3f | HELD-OUT recall@1=%.3f recall@5=%.3f", best.k, best.wB, best.wG, best.wE, bTune1, bestR5, bHeld1, bHeld5)
	t.Logf("BEST_PARAMS k=%.0f wBM25=%.0f wGram=%.0f wEmbed=%.0f heldout5=%.3f default5=%.3f", best.k, best.wB, best.wG, best.wE, bHeld5, defHeld5)
	// Candidate compromises (e.g. keeping the trigram ranker for typo
	// resilience) scored on the SAME held-out split:
	for _, c := range []cfg{{30, 1, 1, 4}, {30, 2, 1, 2}, {60, 1, 1, 4}, {30, 1, 1, 2}, {60, 2, 1, 4}, {30, 2, 1, 4}, {30, 2, 1, 3}} {
		h1, h5 := fusedRecall(ix, held, c.k, c.wB, c.wG, c.wE)
		t1, t5 := fusedRecall(ix, tune, c.k, c.wB, c.wG, c.wE)
		t.Logf("CANDIDATE k=%.0f w=%.0f/%.0f/%.0f: tune@5=%.3f held@1=%.3f held@5=%.3f", c.k, c.wB, c.wG, c.wE, t5, h1, h5)
		_ = t1
	}

	if len(ix.Search("make a new bug report in github", 5)) == 0 {
		t.Fatal("search with real embedder returned nothing")
	}
}
