package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/KunjShah95/gif/internal/config"
)

// models.dev is the community catalog OpenCode and others use for model
// metadata: per-model context/output limits, tool/vision/reasoning support
// and USD pricing for ~300 providers. gif keeps only a small built-in
// catalog, so without this most models have no price and `-max-usd` cannot
// enforce a budget. The catalog is OPT-IN: nothing is fetched in the
// background; `gif catalog refresh` downloads it once to the user config dir
// and lookups use that cache whenever it exists.

// ModelsDevURL can be overridden with GIF_MODELS_URL (mirrors, air-gapped).
const modelsDevURL = "https://models.dev/api.json"

const maxCatalogBytes = 64 << 20

type devModel struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	ToolCall   bool   `json:"tool_call"`
	Reasoning  bool   `json:"reasoning"`
	Modalities struct {
		Input []string `json:"input"`
	} `json:"modalities"`
	Limit struct {
		Context int `json:"context"`
		Output  int `json:"output"`
	} `json:"limit"`
	Cost struct {
		Input  float64 `json:"input"`
		Output float64 `json:"output"`
	} `json:"cost"`
}

type devProvider struct {
	ID     string              `json:"id"`
	Name   string              `json:"name"`
	Env    []string            `json:"env"`
	API    string              `json:"api"`
	NPM    string              `json:"npm"`
	Models map[string]devModel `json:"models"`
}

// devProviderOf maps gif provider names to models.dev provider ids where
// they differ; an unlisted name is looked up as-is.
var devProviderOf = map[string]string{
	"together": "togetherai", "fireworks": "fireworks-ai", "github": "github-models",
	"qwen": "alibaba", "glm": "zhipuai", "kimi": "moonshotai",
}

var (
	devMu     sync.Mutex
	devIdx    map[string]devProvider
	devLoaded bool
)

// CatalogCachePath is where the downloaded models.dev catalog is kept.
func CatalogCachePath() string { return filepath.Join(config.Dir(), "models-dev.json") }

func resetDevCache() {
	devMu.Lock()
	devIdx, devLoaded = nil, false
	devMu.Unlock()
}

func loadDev() map[string]devProvider {
	devMu.Lock()
	defer devMu.Unlock()
	if devLoaded {
		return devIdx
	}
	devLoaded = true
	data, err := os.ReadFile(CatalogCachePath())
	if err != nil {
		return nil
	}
	var idx map[string]devProvider
	if json.Unmarshal(data, &idx) != nil || len(idx) == 0 {
		return nil // a corrupt cache must never break lookups: fall back to built-ins
	}
	devIdx = idx
	return devIdx
}

// devLookup resolves provider+model against the cached catalog.
func devLookup(provider, id string) (ModelInfo, bool) {
	idx := loadDev()
	if idx == nil || provider == "" {
		return ModelInfo{}, false
	}
	pid := provider
	if m, ok := devProviderOf[provider]; ok {
		pid = m
	}
	p, ok := idx[pid]
	if !ok {
		return ModelInfo{}, false
	}
	m, ok := p.Models[id]
	if !ok {
		for k, v := range p.Models { // ids are case-insensitive in practice
			if strings.EqualFold(k, id) {
				m, ok = v, true
				break
			}
		}
	}
	if !ok {
		return ModelInfo{}, false
	}
	info := ModelInfo{
		ID: id, Name: m.Name, Provider: provider,
		Context: m.Limit.Context, Output: m.Limit.Output,
		ToolCall: m.ToolCall, Reasoning: m.Reasoning,
		CostIn: m.Cost.Input, CostOut: m.Cost.Output,
	}
	if info.Name == "" {
		info.Name = id
	}
	for _, in := range m.Modalities.Input {
		if in == "image" {
			info.Vision = true
		}
	}
	return info, true
}

// devProviderFor turns a models.dev provider into a gif Provider when it has
// a plain OpenAI-compatible endpoint (an `api` URL). Providers that need a
// vendor SDK or a templated URL (no api, or ${PLACEHOLDER}) are skipped.
func devProviderFor(name string) (Provider, bool) {
	idx := loadDev()
	if idx == nil {
		return Provider{}, false
	}
	p, ok := idx[name]
	if !ok || p.API == "" || strings.Contains(p.API, "${") ||
		(!strings.HasPrefix(p.API, "https://") && !strings.HasPrefix(p.API, "http://")) {
		return Provider{}, false
	}
	label := p.Name
	if label == "" {
		label = name
	}
	return Provider{
		Name: name, Label: label, Region: "models.dev",
		BaseURL: strings.TrimRight(p.API, "/"), KeyEnvs: p.Env, KeyNeeded: true,
		Notes: "from the models.dev catalog (OpenAI-compatible)",
	}, true
}

// DevProviders lists catalog providers usable as OpenAI-compatible endpoints,
// sorted by id (for `gif catalog providers`).
func DevProviders() []Provider {
	idx := loadDev()
	var out []Provider
	for id := range idx {
		if p, ok := devProviderFor(id); ok {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// CatalogStatus describes the cached catalog (zero values = not fetched).
type CatalogStatus struct {
	Path      string
	Fetched   time.Time
	Providers int
	Models    int
}

func CatalogInfo() CatalogStatus {
	st := CatalogStatus{Path: CatalogCachePath()}
	fi, err := os.Stat(st.Path)
	if err != nil {
		return st
	}
	idx := loadDev()
	if idx == nil {
		return st
	}
	st.Fetched = fi.ModTime()
	st.Providers = len(idx)
	for _, p := range idx {
		st.Models += len(p.Models)
	}
	return st
}

// RefreshCatalog downloads models.dev and replaces the local cache atomically.
// The old cache is kept if the download or validation fails.
func RefreshCatalog(ctx context.Context) (CatalogStatus, error) {
	url := os.Getenv("GIF_MODELS_URL")
	if url == "" {
		url = modelsDevURL
	}
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return CatalogStatus{}, err
	}
	req.Header.Set("User-Agent", "gif-catalog")
	resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
	if err != nil {
		return CatalogStatus{}, fmt.Errorf("fetch %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return CatalogStatus{}, fmt.Errorf("fetch %s: http %d", url, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxCatalogBytes+1))
	if err != nil {
		return CatalogStatus{}, err
	}
	if len(data) > maxCatalogBytes {
		return CatalogStatus{}, fmt.Errorf("catalog larger than %d MB: refusing", maxCatalogBytes>>20)
	}
	var idx map[string]devProvider
	if err := json.Unmarshal(data, &idx); err != nil || len(idx) == 0 {
		return CatalogStatus{}, fmt.Errorf("catalog is not the expected models.dev JSON (cache left unchanged)")
	}
	if err := os.MkdirAll(config.Dir(), 0o700); err != nil {
		return CatalogStatus{}, err
	}
	tmp, err := os.CreateTemp(config.Dir(), "models-dev-*.tmp")
	if err != nil {
		return CatalogStatus{}, err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return CatalogStatus{}, err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return CatalogStatus{}, err
	}
	if err := os.Rename(tmp.Name(), CatalogCachePath()); err != nil {
		os.Remove(tmp.Name())
		return CatalogStatus{}, err
	}
	resetDevCache()
	return CatalogInfo(), nil
}
