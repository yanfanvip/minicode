package provider

import "strings"

// CustomConfig holds DB-stored credentials for a user-defined endpoint.
type CustomConfig struct {
	ID               string
	ProviderType     string
	APIKey           string
	BaseURL          string
	ParamPolicy      *ParamPolicy
	ReasoningContext string // "auto" | "on" | "off"; empty means auto
}

// BuildCustomProviders registers only custom/* providers from saved configs.
func BuildCustomProviders(configs []CustomConfig) map[string]Provider {
	providers := make(map[string]Provider)
	for _, cfg := range configs {
		if !IsCustomProviderID(cfg.ID) {
			continue
		}
		providerType := cfg.ProviderType
		if providerType == "" {
			providerType = WireOpenAICompat
		}
		_, resolvedURL, _ := ResolveProviderConfig(providerType, cfg.BaseURL, "")
		if strings.TrimSpace(resolvedURL) == "" {
			continue
		}
		p, err := NewCustomProvider(cfg.ID, providerType, cfg.APIKey, resolvedURL)
		if err != nil {
			continue
		}
		if setter, ok := p.(ParamPolicySetter); ok {
			setter.SetParamPolicy(cfg.ParamPolicy)
		}
		if setter, ok := p.(ReasoningContextSetter); ok {
			setter.SetReasoningContext(cfg.ReasoningContext)
		}
		providers[cfg.ID] = p
	}
	return providers
}
