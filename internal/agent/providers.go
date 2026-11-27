package agent

import (
	"os"
	"strings"
	"sync"
)

// Provider is an API endpoint for the native kernel. Two wire protocols cover them all:
// Anthropic Messages, and OpenAI chat completions (OpenAI, Gemini's OpenAI endpoint, DeepSeek,
// GLM, OpenRouter, relays and local servers).
type Provider struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Protocol string `json:"protocol"` // anthropic | openai
	BaseURL  string `json:"base_url"`
	KeyEnv   string `json:"key_env"`
	// Context window assumed when the model listing does not say.
	Context int  `json:"context,omitempty"`
	Custom  bool `json:"custom,omitempty"`
}

var builtinProviders = []Provider{
	{ID: "anthropic", Name: "Anthropic API", Protocol: "anthropic", BaseURL: "https://api.anthropic.com", KeyEnv: "ANTHROPIC_API_KEY", Context: 200000},
	{ID: "openai", Name: "OpenAI API", Protocol: "openai", BaseURL: "https://api.openai.com/v1", KeyEnv: "OPENAI_API_KEY", Context: 200000},
	{ID: "gemini", Name: "Gemini API", Protocol: "openai", BaseURL: "https://generativelanguage.googleapis.com/v1beta/openai", KeyEnv: "GEMINI_API_KEY", Context: 1000000},
	{ID: "deepseek", Name: "DeepSeek API", Protocol: "openai", BaseURL: "https://api.deepseek.com", KeyEnv: "DEEPSEEK_API_KEY", Context: 128000},
	{ID: "glm", Name: "GLM (bigmodel.cn)", Protocol: "openai", BaseURL: "https://open.bigmodel.cn/api/paas/v4", KeyEnv: "ZHIPU_API_KEY", Context: 128000},
	{ID: "openrouter", Name: "OpenRouter", Protocol: "openai", BaseURL: "https://openrouter.ai/api/v1", KeyEnv: "OPENROUTER_API_KEY", Context: 128000},
}

var (
	provMu    sync.RWMutex
	custom    []Provider
	keyLookup func(id string) string
)

// Configure sets the user's custom endpoints and where saved keys come from.
func Configure(customProviders []Provider, keys func(id string) string) {
	provMu.Lock()
	defer provMu.Unlock()
	custom, keyLookup = customProviders, keys
}

// Providers are the built-in endpoints followed by the user's.
func Providers() []Provider {
	provMu.RLock()
	defer provMu.RUnlock()
	out := append([]Provider{}, builtinProviders...)
	for _, c := range custom {
		c.Custom = true
		out = append(out, c)
	}
	return out
}

func provider(id string) (Provider, bool) {
	for _, p := range Providers() {
		if p.ID == id {
			return p, true
		}
	}
	return Provider{}, false
}

// Key returns the API key for a provider: a saved one, else its environment variable.
func Key(id string) string {
	provMu.RLock()
	f := keyLookup
	provMu.RUnlock()
	if f != nil {
		if k := strings.TrimSpace(f(id)); k != "" {
			return k
		}
	}
	if p, ok := provider(id); ok && p.KeyEnv != "" {
		return strings.TrimSpace(os.Getenv(p.KeyEnv))
	}
	return ""
}
