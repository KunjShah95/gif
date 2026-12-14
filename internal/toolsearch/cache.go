// Disk cache for tool-search schema vectors (issue #44). Embedding every
// deferred schema on each run costs a model call per tool; the vectors only
// depend on (embedder model, schema text), so they are cached on disk keyed
// by sha256(model ‖ schema texts). A cache hit makes zero schema embed calls
// (query embedding still happens per search). Cache misses and write errors
// degrade silently to recomputation — the cache is never load-bearing.
package toolsearch

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/KunjShah95/gif/internal/llm"
)

// embedCacheDir resolves the cache directory: GIF_TOOLSEARCH_CACHE_DIR
// wins, then the per-user cache dir, then the temp dir.
func embedCacheDir() string {
	if d := strings.TrimSpace(os.Getenv("GIF_TOOLSEARCH_CACHE_DIR")); d != "" {
		return d
	}
	if d, err := os.UserCacheDir(); err == nil && d != "" {
		return filepath.Join(d, "gif", "toolsearch")
	}
	return filepath.Join(os.TempDir(), "gif-toolsearch-cache")
}

// modelIDof extracts a stable model identity from an embedder (rag.Embedder
// has Model()). Embedders without one (test stand-ins) get no disk cache.
func modelIDof(e Embedder) string {
	if m, ok := e.(interface{ Model() string }); ok {
		return strings.TrimSpace(m.Model())
	}
	return ""
}

// schemasKey hashes the embedder model plus every schema's embedded text,
// in order. Any schema change (or model change) is a different key.
func schemasKey(modelID string, schemas []llm.ToolSchema) string {
	h := sha256.New()
	h.Write([]byte(modelID))
	for _, s := range schemas {
		h.Write([]byte{0})
		h.Write([]byte(schemaText(s)))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func cachePath(dir, modelID, key string) string {
	safe := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			return r
		default:
			return '_'
		}
	}, modelID)
	if len(safe) > 60 {
		sum := sha256.Sum256([]byte(modelID))
		safe = hex.EncodeToString(sum[:8])
	}
	return filepath.Join(dir, safe+"-"+key+".json")
}

func loadVecCache(dir, modelID, key string, n int) ([][]float32, bool) {
	data, err := os.ReadFile(cachePath(dir, modelID, key))
	if err != nil {
		return nil, false
	}
	var vecs [][]float32
	if json.Unmarshal(data, &vecs) != nil || len(vecs) != n {
		return nil, false
	}
	dim := -1
	for _, v := range vecs {
		if len(v) == 0 {
			return nil, false
		}
		if dim == -1 {
			dim = len(v)
		} else if len(v) != dim {
			return nil, false // dimension mismatch = treat as miss
		}
	}
	return vecs, true
}

func storeVecCache(dir, modelID, key string, vecs [][]float32) {
	data, err := json.Marshal(vecs)
	if err != nil {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, "vecs-*.tmp")
	if err != nil {
		return
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmp.Name())
		return
	}
	_ = os.Rename(tmp.Name(), cachePath(dir, modelID, key))
}
