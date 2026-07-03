package provider

import "strings"

// CustomConfig holds DB-stored credentials for a user-defined endpoint.
type CustomConfig struct {
	ID           string
	ProviderType string
	APIKey       string
	BaseURL      string
}

// BuildCustomProviders registers only custom/* providers from saved configs.
func BuildCustomProviders(configs []CustomConfig) map[string]Provider {
	providers := make(map[string]Provider)
	for _, cfg := range configs {
		if !IsCustomProviderID(cfg.ID) || strings.TrimSpace(cfg.BaseURL) == "" {
			continue
		}
		providerType := cfg.ProviderType
		if providerType == "" {
			providerType = "openai_compat"
		}
		p, err := NewCustomProvider(cfg.ID, providerType, cfg.APIKey, cfg.BaseURL)
		if err != nil {
			continue
		}
		providers[cfg.ID] = p
	}
	return providers
}
