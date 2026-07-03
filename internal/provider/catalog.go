package provider

// BuiltinProviderIDs is the stable set of first-party provider identifiers.
var BuiltinProviderIDs = []string{"anthropic", "openai", "openrouter", "ollama", "openai_compat"}

// IsCustomProviderID reports whether id is a user-defined OpenAI-compatible endpoint.
func IsCustomProviderID(id string) bool {
	return len(id) > 7 && id[:7] == "custom/"
}

// AllCatalogModels returns the static model catalog for every built-in provider,
// regardless of whether credentials are configured. Used by the settings UI so
// users can browse models before saving API keys.
func AllCatalogModels() []ModelInfo {
	var out []ModelInfo
	for _, id := range BuiltinProviderIDs {
		switch id {
		case "openai_compat":
			out = append(out, openAICompatFallback(id)...)
		case "ollama":
			out = append(out, OllamaStaticCatalog()...)
		default:
			p, err := NewProviderWithConfig(id, "", "")
			if err != nil {
				continue
			}
			out = append(out, p.Models()...)
		}
	}
	return out
}
