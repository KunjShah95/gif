package llm

import (
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/KunjShah95/gif/internal/config"
)

// Provider describes an OpenAI-compatible chat endpoint. Almost every
// current vendor (US frontier, China open tier, France/EU, India, and
// OpenAI-compatible aggregators/local runtimes) exposes /chat/completions
// with the same request shape, so one HTTPClient serves them all.
type Provider struct {
	Name      string   // canonical id used with -provider
	Label     string   // display name
	Region    string   // US / China / France-EU / India / Global / Local
	BaseURL   string   // OpenAI-compatible base (no /chat/completions suffix)
	KeyEnvs   []string // env vars checked in order for the API key
	KeyNeeded bool
	Notes     string
	// EndpointEnvs are env vars that may supply the endpoint instead of
	// BaseURL (e.g. AZURE_OPENAI_ENDPOINT). The first non-empty value wins
	// and EndpointSuffix is appended.
	EndpointEnvs   []string
	EndpointSuffix string
	// AuthHeader, when set, carries the key in that header instead of
	// "Authorization: Bearer" (Azure OpenAI uses "api-key").
	AuthHeader string
}

// Providers is the built-in registry. Override any BaseURL with
// GIF_LLM_BASE_URL; override the key with GIF_LLM_API_KEY.
var Providers = []Provider{
	{Name: "openai", Label: "OpenAI", Region: "USA", BaseURL: "https://api.openai.com/v1", KeyEnvs: []string{"OPENAI_API_KEY"}, KeyNeeded: true, Notes: "GPT frontier + Codex-class models"},
	{Name: "openrouter", Label: "OpenRouter", Region: "USA (aggregator)", BaseURL: "https://openrouter.ai/api/v1", KeyEnvs: []string{"OPENROUTER_API_KEY"}, KeyNeeded: true, Notes: "One key, hundreds of models incl. China/EU open weights"},
	{Name: "anthropic", Label: "Anthropic Claude", Region: "USA", BaseURL: "https://api.anthropic.com/v1", KeyEnvs: []string{"ANTHROPIC_API_KEY"}, KeyNeeded: true, Notes: "Via Anthropic's OpenAI-compatible endpoint"},
	{Name: "google", Label: "Google Gemini", Region: "USA", BaseURL: "https://generativelanguage.googleapis.com/v1beta/openai", KeyEnvs: []string{"GEMINI_API_KEY", "GOOGLE_API_KEY"}, KeyNeeded: true, Notes: "Gemini via OpenAI-compatible endpoint"},
	{Name: "xai", Label: "xAI Grok", Region: "USA", BaseURL: "https://api.x.ai/v1", KeyEnvs: []string{"XAI_API_KEY"}, KeyNeeded: true, Notes: "Grok models"},
	{Name: "groq", Label: "Groq", Region: "USA (inference)", BaseURL: "https://api.groq.com/openai/v1", KeyEnvs: []string{"GROQ_API_KEY"}, KeyNeeded: true, Notes: "Very fast inference, open models"},
	{Name: "together", Label: "Together AI", Region: "USA (hosting)", BaseURL: "https://api.together.xyz/v1", KeyEnvs: []string{"TOGETHER_API_KEY"}, KeyNeeded: true, Notes: "Open-weight model hosting"},
	{Name: "fireworks", Label: "Fireworks AI", Region: "USA (hosting)", BaseURL: "https://api.fireworks.ai/inference/v1", KeyEnvs: []string{"FIREWORKS_API_KEY"}, KeyNeeded: true, Notes: "Fast open-model inference"},
	{Name: "cerebras", Label: "Cerebras", Region: "USA (inference)", BaseURL: "https://api.cerebras.ai/v1", KeyEnvs: []string{"CEREBRAS_API_KEY"}, KeyNeeded: true, Notes: "Wafer-scale ultra-fast inference"},
	{Name: "perplexity", Label: "Perplexity", Region: "USA", BaseURL: "https://api.perplexity.ai", KeyEnvs: []string{"PERPLEXITY_API_KEY"}, KeyNeeded: true, Notes: "Search-grounded Sonar models"},
	{Name: "cohere", Label: "Cohere", Region: "Canada / Global", BaseURL: "https://api.cohere.ai/compatibility/v1", KeyEnvs: []string{"COHERE_API_KEY"}, KeyNeeded: true, Notes: "Command models via the compatibility API"},
	{Name: "github", Label: "GitHub Models", Region: "USA (aggregator)", BaseURL: "https://models.github.ai/inference", KeyEnvs: []string{"GITHUB_TOKEN", "GH_TOKEN"}, KeyNeeded: true, Notes: "Many vendors behind a GitHub token"},
	{Name: "huggingface", Label: "Hugging Face", Region: "Global (hosting)", BaseURL: "https://router.huggingface.co/v1", KeyEnvs: []string{"HF_TOKEN", "HUGGINGFACE_API_KEY"}, KeyNeeded: true, Notes: "Inference router for hosted open models"},
	{Name: "azure", Label: "Azure OpenAI", Region: "Global (cloud)", KeyEnvs: []string{"AZURE_OPENAI_API_KEY"}, KeyNeeded: true, EndpointEnvs: []string{"AZURE_OPENAI_ENDPOINT"}, EndpointSuffix: "/openai/v1", AuthHeader: "api-key", Notes: "Set AZURE_OPENAI_ENDPOINT; -model is your deployment name"},
	{Name: "mistral", Label: "Mistral AI", Region: "France / EU", BaseURL: "https://api.mistral.ai/v1", KeyEnvs: []string{"MISTRAL_API_KEY"}, KeyNeeded: true, Notes: "Codestral/Devstral (France), EU sovereign option"},
	{Name: "deepseek", Label: "DeepSeek", Region: "China", BaseURL: "https://api.deepseek.com", KeyEnvs: []string{"DEEPSEEK_API_KEY"}, KeyNeeded: true, Notes: "Cheap strong coder models"},
	{Name: "qwen", Label: "Alibaba Qwen", Region: "China", BaseURL: "https://dashscope-intl.aliyuncs.com/compatible-mode/v1", KeyEnvs: []string{"DASHSCOPE_API_KEY", "QWEN_API_KEY"}, KeyNeeded: true, Notes: "Qwen-Coder family; intl endpoint shown"},
	{Name: "glm", Label: "Zhipu GLM", Region: "China", BaseURL: "https://open.bigmodel.cn/api/paas/v4", KeyEnvs: []string{"ZHIPU_API_KEY", "GLM_API_KEY"}, KeyNeeded: true, Notes: "GLM coder/agent models"},
	{Name: "kimi", Label: "Moonshot Kimi", Region: "China", BaseURL: "https://api.moonshot.ai/v1", KeyEnvs: []string{"MOONSHOT_API_KEY", "KIMI_API_KEY"}, KeyNeeded: true, Notes: "Kimi long-context models"},
	{Name: "zai", Label: "Z.AI (GLM)", Region: "China", BaseURL: "https://api.z.ai/api/paas/v4", KeyEnvs: []string{"ZAI_API_KEY"}, KeyNeeded: true, Notes: "GLM coding-plan endpoint (international)"},
	{Name: "minimax", Label: "MiniMax", Region: "China", BaseURL: "https://api.minimax.io/v1", KeyEnvs: []string{"MINIMAX_API_KEY"}, KeyNeeded: true, Notes: "MiniMax-M coding models"},
	{Name: "sarvam", Label: "Sarvam AI", Region: "India", BaseURL: "https://api.sarvam.ai/v1", KeyEnvs: []string{"SARVAM_API_KEY"}, KeyNeeded: true, Notes: "Indian sovereign models; also GIF's Hindi/Indian-language TTS+STT default"},
	{Name: "ollama", Label: "Ollama (local)", Region: "Local", BaseURL: "http://localhost:11434/v1", Notes: "Local models, no key"},
	{Name: "lmstudio", Label: "LM Studio (local)", Region: "Local", BaseURL: "http://localhost:1234/v1", Notes: "Local models, no key"},
	{Name: "vllm", Label: "vLLM (local)", Region: "Local", BaseURL: "http://localhost:8000/v1", Notes: "Self-hosted OpenAI-compatible server, no key"},
	{Name: "llamacpp", Label: "llama.cpp (local)", Region: "Local", BaseURL: "http://localhost:8080/v1", Notes: "llama-server OpenAI-compatible endpoint"},
	{Name: "litellm", Label: "LiteLLM proxy (local)", Region: "Local", BaseURL: "http://localhost:4000/v1", KeyEnvs: []string{"LITELLM_API_KEY"}, Notes: "Gateway in front of any model; key optional"},
	{Name: "custom", Label: "Custom OpenAI-compatible", Region: "Any", Notes: "Any base URL via GIF_LLM_BASE_URL (key: GIF_LLM_API_KEY or gif auth login)"},
}

var aliases = map[string]string{
	"gpt": "openai", "chatgpt": "openai",
	"claude": "anthropic",
	"gemini": "google", "google-gemini": "google",
	"grok":      "xai",
	"dashscope": "qwen", "alibaba": "qwen",
	"zhipu":             "glm",
	"moonshot":          "kimi",
	"mistralai":         "mistral",
	"local":             "ollama",
	"hf":                "huggingface",
	"gh":                "github",
	"azure-openai":      "azure",
	"openai-compatible": "custom", "compatible": "custom",
	"llama.cpp": "llamacpp", "llama-cpp": "llamacpp", "llama": "llamacpp",
	"lm-studio": "lmstudio", "lm_studio": "lmstudio",
}

var (
	regMu      sync.RWMutex
	registered []Provider // custom providers from gif.yaml (user-level or trusted workspace)
)

// RegisterProvider adds a custom OpenAI-compatible provider. It refuses to
// shadow a built-in name or alias, so a config file can never silently
// redirect "openai" (and its key) to another host. Re-registering the same
// custom name replaces it.
func RegisterProvider(p Provider) error {
	p.Name = strings.ToLower(strings.TrimSpace(p.Name))
	if p.Name == "" {
		return fmt.Errorf("provider needs a name")
	}
	if !strings.HasPrefix(p.BaseURL, "http://") && !strings.HasPrefix(p.BaseURL, "https://") {
		return fmt.Errorf("provider %q: base URL must be http(s)", p.Name)
	}
	if _, isAlias := aliases[p.Name]; isAlias {
		return fmt.Errorf("provider %q: name is a built-in alias", p.Name)
	}
	for _, b := range Providers {
		if b.Name == p.Name {
			return fmt.Errorf("provider %q: name is a built-in provider and cannot be redefined", p.Name)
		}
	}
	if p.Label == "" {
		p.Label = p.Name
	}
	if p.Region == "" {
		p.Region = "Custom"
	}
	regMu.Lock()
	defer regMu.Unlock()
	for i := range registered {
		if registered[i].Name == p.Name {
			registered[i] = p
			return nil
		}
	}
	registered = append(registered, p)
	return nil
}

// RegisterDefs registers gif.yaml provider definitions; bad entries are
// reported and skipped, never fatal.
func RegisterDefs(defs []config.ProviderDef) []error {
	var errs []error
	for _, d := range defs {
		err := RegisterProvider(Provider{
			Name: d.Name, BaseURL: d.BaseURL, KeyEnvs: d.KeyEnvs,
			KeyNeeded: !d.NoKey, AuthHeader: d.AuthHeader,
			Notes: "custom provider from gif.yaml",
		})
		if err != nil {
			errs = append(errs, err)
		}
	}
	return errs
}

// resetRegistered clears custom providers (tests).
func resetRegistered() {
	regMu.Lock()
	registered = nil
	regMu.Unlock()
}

// AllProviders lists built-in providers followed by registered custom ones.
func AllProviders() []Provider {
	regMu.RLock()
	defer regMu.RUnlock()
	out := append([]Provider{}, Providers...)
	return append(out, registered...)
}

// Lookup finds a provider by canonical name or alias: built-ins first, then
// custom providers from gif.yaml, then (when `gif catalog refresh` has been
// run) any OpenAI-compatible provider listed in models.dev.
func Lookup(name string) (Provider, bool) {
	n := strings.ToLower(strings.TrimSpace(name))
	if canon, ok := aliases[n]; ok {
		n = canon
	}
	for _, p := range Providers {
		if p.Name == n {
			return p, true
		}
	}
	regMu.RLock()
	for _, p := range registered {
		if p.Name == n {
			regMu.RUnlock()
			return p, true
		}
	}
	regMu.RUnlock()
	return devProviderFor(n)
}

// globalKeyApplies reports whether GIF_LLM_API_KEY may be used for p. It is
// scoped so switching vendors never sends one vendor's key to another: it
// applies only to the provider selected via GIF_PROVIDER (default openai),
// to "custom", or when GIF_LLM_BASE_URL explicitly redirects the endpoint.
func globalKeyApplies(p Provider) bool {
	if os.Getenv("GIF_LLM_API_KEY") == "" {
		return false
	}
	if p.Name == "custom" || os.Getenv("GIF_LLM_BASE_URL") != "" {
		return true
	}
	sel := os.Getenv("GIF_PROVIDER")
	if sel == "" {
		sel = "openai"
	}
	if sp, ok := Lookup(sel); ok {
		return sp.Name == p.Name
	}
	return false
}

func providerKey(p Provider) string {
	if globalKeyApplies(p) {
		return config.CleanKey(os.Getenv("GIF_LLM_API_KEY"))
	}
	for _, e := range p.KeyEnvs {
		if v := config.CleanKey(os.Getenv(e)); v != "" {
			return v
		}
	}
	// Auth store (`gif auth login` or TUI /connect) is the last resort.
	return config.AuthKey(p.Name)
}

// KeySource reports where a provider's key would come from, for display
// (doctor/providers/auth list). Empty means no key configured. The key
// itself is never returned here.
func KeySource(p Provider) string {
	if globalKeyApplies(p) {
		return "env GIF_LLM_API_KEY"
	}
	for _, e := range p.KeyEnvs {
		if config.CleanKey(os.Getenv(e)) != "" {
			return "env " + e
		}
	}
	if config.AuthKey(p.Name) != "" {
		return "auth store (gif auth login)"
	}
	return ""
}

// resolveBase returns the endpoint for a provider: explicit
// GIF_LLM_BASE_URL wins, then a provider-specific endpoint env, then the
// registry default. Ollama's OLLAMA_HOST is honoured as before.
func resolveBase(p Provider) (base string, overridden bool) {
	if v := os.Getenv("GIF_LLM_BASE_URL"); v != "" {
		return strings.TrimRight(v, "/"), true
	}
	for _, e := range p.EndpointEnvs {
		if v := os.Getenv(e); v != "" {
			return strings.TrimRight(v, "/") + p.EndpointSuffix, false
		}
	}
	base = p.BaseURL
	if p.Name == "ollama" {
		if h := os.Getenv("OLLAMA_HOST"); h != "" {
			if compat, _, err := ollamaBases(h); err == nil {
				base = compat
			}
		}
	}
	return base, false
}

// ResolveClient builds an HTTPClient for providerName (or GIF_PROVIDER env),
// a model, with explicit base/key overrides taking precedence. An entirely
// custom endpoint works via GIF_LLM_BASE_URL + GIF_LLM_MODEL.
func ResolveClient(providerName, model string) (*HTTPClient, Provider, error) {
	return ResolveClientWithBase(providerName, model, "")
}

// ResolveClientWithBase is ResolveClient with an explicit endpoint override
// (used by gif.yaml base_url). An empty baseOverride falls back to env and
// the registry.
func ResolveClientWithBase(providerName, model, baseOverride string) (*HTTPClient, Provider, error) {
	if providerName == "" {
		providerName = os.Getenv("GIF_PROVIDER")
	}
	if providerName == "" {
		providerName = "openai"
	}
	p, ok := Lookup(providerName)
	if !ok {
		return nil, p, fmt.Errorf("unknown provider %q (try: gif providers)", providerName)
	}
	base, overridden := resolveBase(p)
	if baseOverride != "" {
		base, overridden = strings.TrimRight(baseOverride, "/"), true
	}
	if base == "" {
		return nil, p, fmt.Errorf("provider %s has no base URL: set GIF_LLM_BASE_URL", p.Name)
	}
	key := providerKey(p)
	if p.KeyNeeded && key == "" && !overridden {
		hint := "gif auth login -provider " + p.Name + " (or /connect in the TUI)"
		if len(p.KeyEnvs) > 0 {
			hint = "set " + strings.Join(p.KeyEnvs, " or ") + ", run " + hint
		}
		return nil, p, fmt.Errorf("no API key for %s: %s", p.Label, hint)
	}
	c := &HTTPClient{BaseURL: base, APIKey: key, Model: model, Provider: p.Name}
	if p.AuthHeader != "" && key != "" {
		c.Headers = map[string]string{p.AuthHeader: key}
		c.APIKey = "" // don't also send Authorization: Bearer
	}
	if p.Name == "openrouter" {
		if c.Headers == nil {
			c.Headers = map[string]string{}
		}
		c.Headers["X-Title"] = "GIF coding agent"
	}
	return c, p, nil
}
