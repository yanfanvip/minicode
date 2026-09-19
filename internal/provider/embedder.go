package provider

import (
	"fmt"
	"os"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/session"
)

// embedEnvVars maps provider IDs to env vars used when DB credentials are absent.
var embedEnvVars = map[string]struct{ key, baseURL string }{
	"openai":        {key: "OPENAI_API_KEY", baseURL: "OPENAI_BASE_URL"},
	"openrouter":    {key: "OPENROUTER_API_KEY"},
	"ollama":        {key: "OLLAMA_API_KEY", baseURL: "OLLAMA_BASE_URL"},
	"openai_compat": {key: "OPENAI_COMPAT_API_KEY", baseURL: "OPENAI_COMPAT_BASE_URL"},
}

// DefaultEmbedModels suggests a default embedding model per provider.
var DefaultEmbedModels = map[string]string{
	"openai":     "text-embedding-3-small",
	"openrouter": "openai/text-embedding-3-small",
	"ollama":     "nomic-embed-text",
}

// BuildEmbedder constructs an embedding provider from memory config and saved
// provider credentials. Returns the inbuilt local embedder when
// EmbedProviderID is "local" or empty.
func BuildEmbedder(cfg *session.MemoryConfig, providerCfgs map[string]*session.ProviderConfig) (Provider, error) {
	if cfg == nil {
		return nil, fmt.Errorf("memory config is nil")
	}

	providerID := strings.TrimSpace(cfg.EmbedProviderID)
	if providerID == "" {
		providerID = LocalEmbedderProvider
	}

	if providerID == LocalEmbedderProvider {
		return GlobalLocalEmbedder(), nil
	}

	apiKey, baseURL := resolveEmbedCredentials(providerID, cfg, providerCfgs)
	model := strings.TrimSpace(cfg.EmbedModel)
	if model == "" {
		model = DefaultEmbedModels[providerID]
	}

	switch providerID {
	case "openai", "openrouter", "ollama", "openai_compat":
		if providerID != "ollama" && apiKey == "" && baseURL == "" {
			return nil, fmt.Errorf("embedding provider %q is not configured — add API credentials in Settings → Models", providerID)
		}
		if model == "" {
			return nil, fmt.Errorf("embedding model is required for provider %q", providerID)
		}
		return NewEmbedProviderWithConfig(providerID, apiKey, model, baseURL)
	default:
		if IsCustomProviderID(providerID) {
			if strings.TrimSpace(baseURL) == "" {
				return nil, fmt.Errorf("embedding provider %q has no base URL configured", providerID)
			}
			if model == "" {
				return nil, fmt.Errorf("embedding model is required for provider %q", providerID)
			}
			return NewEmbedProviderWithConfig(providerID, apiKey, model, baseURL)
		}
		return nil, fmt.Errorf("unknown embedding provider %q", providerID)
	}
}

func resolveEmbedCredentials(providerID string, cfg *session.MemoryConfig, providerCfgs map[string]*session.ProviderConfig) (apiKey, baseURL string) {
	apiKey = strings.TrimSpace(cfg.EmbedAPIKey)
	baseURL = strings.TrimSpace(cfg.EmbedBaseURL)

	if c, ok := providerCfgs[providerID]; ok {
		if apiKey == "" {
			apiKey = c.APIKey
		}
		if baseURL == "" {
			baseURL = c.BaseURL
		}
	}

	if env, ok := embedEnvVars[providerID]; ok {
		if apiKey == "" && env.key != "" {
			apiKey = os.Getenv(env.key)
		}
		if baseURL == "" && env.baseURL != "" {
			baseURL = os.Getenv(env.baseURL)
		}
	}

	return apiKey, baseURL
}
