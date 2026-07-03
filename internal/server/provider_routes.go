package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/prasenjeet-symon/minicode/internal/provider"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

// providerEnvVars maps each built-in provider ID to env vars for key/base URL.
var providerEnvVars = map[string]struct{ key, baseURL string }{
	"anthropic":     {key: "ANTHROPIC_API_KEY"},
	"openai":        {key: "OPENAI_API_KEY", baseURL: "OPENAI_BASE_URL"},
	"openrouter":    {key: "OPENROUTER_API_KEY"},
	"ollama":        {key: "OLLAMA_API_KEY", baseURL: "OLLAMA_BASE_URL"},
	"openai_compat": {key: "OPENAI_COMPAT_API_KEY", baseURL: "OPENAI_COMPAT_BASE_URL"},
}

// providerConfigResponse extends ProviderConfig with env-sourced status flags.
type providerConfigResponse struct {
	ProviderID    string `json:"providerId"`
	DisplayName   string `json:"displayName,omitempty"`
	ProviderType  string `json:"providerType,omitempty"`
	APIKey        string `json:"apiKey"` // "__SET__" if stored in DB, "" otherwise
	BaseURL       string `json:"baseUrl"`
	UpdatedAt     int64  `json:"updatedAt"`
	EnvKeySet     bool   `json:"envKeySet"`
	EnvBaseURLSet bool   `json:"envBaseURLSet"`
	IsCustom      bool   `json:"isCustom"`
	OpenAICompat  bool   `json:"openaiCompat"`
}

func providerDisplayName(id, stored string) string {
	if stored != "" {
		return stored
	}
	switch id {
	case "anthropic":
		return "Anthropic"
	case "openai":
		return "OpenAI"
	case "openrouter":
		return "OpenRouter"
	case "ollama":
		return "Ollama"
	case "openai_compat":
		return "OpenAI Compatible"
	default:
		if provider.IsCustomProviderID(id) {
			return strings.TrimPrefix(id, "custom/")
		}
		return id
	}
}

func providerTypeForResponse(id, stored string) string {
	if stored != "" {
		return stored
	}
	switch id {
	case "ollama":
		return "ollama"
	case "anthropic":
		return "anthropic_compat"
	case "openai", "openrouter", "openai_compat":
		return "openai_compat"
	default:
		return "openai_compat"
	}
}

// providerConfigIDFromRequest resolves the full provider id from the request path.
// Custom ids contain a slash (custom/foo). Chi wildcard routes expose the tail as "*".
func providerConfigIDFromRequest(r *http.Request) string {
	if wild := chi.URLParam(r, "*"); wild != "" {
		wild = strings.TrimPrefix(wild, "/")
		if vIdx := strings.Index(wild, "/validate"); vIdx >= 0 {
			wild = wild[:vIdx]
		}
		wild = strings.Trim(wild, "/")
		if decoded, err := url.PathUnescape(wild); err == nil && decoded != "" {
			wild = decoded
		}
		if wild != "" {
			return wild
		}
	}

	const marker = "/providers/config/"
	idx := strings.Index(r.URL.Path, marker)
	if idx >= 0 {
		tail := r.URL.Path[idx+len(marker):]
		if vIdx := strings.Index(tail, "/validate"); vIdx >= 0 {
			tail = tail[:vIdx]
		}
		tail = strings.Trim(tail, "/")
		if tail != "" {
			if decoded, err := url.PathUnescape(tail); err == nil && decoded != "" {
				tail = decoded
			}
			return tail
		}
	}
	return chi.URLParam(r, "id")
}

// handleProviderConfigWildcardPost routes POST /providers/config/* to set or validate.
func (s *Server) handleProviderConfigWildcardPost(w http.ResponseWriter, r *http.Request) {
	if strings.HasSuffix(strings.TrimSuffix(r.URL.Path, "/"), "/validate") {
		s.handleValidateProviderConfig(w, r)
		return
	}
	s.handleSetProviderConfig(w, r)
}

func (s *Server) listProviderIDs() []string {
	seen := make(map[string]bool)
	var ids []string
	for _, id := range provider.BuiltinProviderIDs {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	cfgs, _ := session.GetAllProviderConfigs(s.globalDB)
	for _, c := range cfgs {
		if provider.IsCustomProviderID(c.ProviderID) && !seen[c.ProviderID] {
			seen[c.ProviderID] = true
			ids = append(ids, c.ProviderID)
		}
	}
	return ids
}

// handleGetProviderConfigs returns masked credentials for all known providers,
// including whether each is configured via environment variable.
func (s *Server) handleGetProviderConfigs(w http.ResponseWriter, r *http.Request) {
	var out []providerConfigResponse
	for _, id := range s.listProviderIDs() {
		cfg, err := session.GetProviderConfig(s.globalDB, id)
		if err != nil {
			http.Error(w, "failed to read provider config", http.StatusInternalServerError)
			return
		}
		masked := session.MaskedProviderConfig(cfg)

		envVars := providerEnvVars[id]
		resp := providerConfigResponse{
			ProviderID:    masked.ProviderID,
			DisplayName:   providerDisplayName(id, masked.DisplayName),
			ProviderType:  providerTypeForResponse(id, masked.ProviderType),
			APIKey:        masked.APIKey,
			BaseURL:       masked.BaseURL,
			UpdatedAt:     masked.UpdatedAt,
			EnvKeySet:     envVars.key != "" && os.Getenv(envVars.key) != "",
			EnvBaseURLSet: envVars.baseURL != "" && os.Getenv(envVars.baseURL) != "",
			IsCustom:      provider.IsCustomProviderID(id),
			OpenAICompat:  id == "openai_compat" || provider.IsCustomProviderID(id),
		}
		out = append(out, resp)
	}
	writeJSON(w, http.StatusOK, out)
}

// handleSetProviderConfig upserts credentials for a single provider.
func (s *Server) handleSetProviderConfig(w http.ResponseWriter, r *http.Request) {
	id := providerConfigIDFromRequest(r)

	var incoming session.ProviderConfig
	if err := json.NewDecoder(r.Body).Decode(&incoming); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	incoming.ProviderID = id

	if id == "openai_compat" || provider.IsCustomProviderID(id) {
		if strings.TrimSpace(incoming.BaseURL) == "" {
			http.Error(w, "baseUrl is required for OpenAI-compatible providers", http.StatusBadRequest)
			return
		}
	}

	// Preserve existing API key when the sentinel is sent.
	existing, err := session.GetProviderConfig(s.globalDB, id)
	if err != nil {
		http.Error(w, "failed to read provider config", http.StatusInternalServerError)
		return
	}
	if incoming.APIKey == "__SET__" {
		incoming.APIKey = existing.APIKey
	}
	if incoming.DisplayName == "" {
		incoming.DisplayName = existing.DisplayName
	}
	if incoming.ProviderType == "" {
		incoming.ProviderType = existing.ProviderType
	}
	if incoming.ProviderType == "" {
		incoming.ProviderType = providerTypeForResponse(id, "")
	}

	if err := session.SetProviderConfig(s.globalDB, &incoming); err != nil {
		http.Error(w, "failed to save provider config", http.StatusInternalServerError)
		return
	}
	s.reloadProviders()
	writeJSON(w, http.StatusOK, session.MaskedProviderConfig(&incoming))
}

// handleDeleteProviderConfig removes a custom OpenAI-compatible provider.
func (s *Server) handleDeleteProviderConfig(w http.ResponseWriter, r *http.Request) {
	id := providerConfigIDFromRequest(r)
	if !provider.IsCustomProviderID(id) {
		http.Error(w, "only custom providers can be deleted", http.StatusBadRequest)
		return
	}
	if err := session.DeleteProviderConfig(s.globalDB, id); err != nil {
		http.Error(w, "failed to delete provider config", http.StatusInternalServerError)
		return
	}
	s.reloadProviders()
	w.WriteHeader(http.StatusNoContent)
}

// handleValidateProviderConfig tests whether the supplied credentials work by
// making a minimal request to the provider. It never persists anything.
func (s *Server) handleValidateProviderConfig(w http.ResponseWriter, r *http.Request) {
	id := providerConfigIDFromRequest(r)

	var incoming session.ProviderConfig
	if err := json.NewDecoder(r.Body).Decode(&incoming); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	apiKey := incoming.APIKey
	if apiKey == "__SET__" {
		existing, err := session.GetProviderConfig(s.globalDB, id)
		if err != nil {
			http.Error(w, "failed to read provider config", http.StatusInternalServerError)
			return
		}
		apiKey = existing.APIKey
	}
	providerType := incoming.ProviderType
	if providerType == "" {
		if existing, err := session.GetProviderConfig(s.globalDB, id); err == nil {
			providerType = existing.ProviderType
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	if err := provider.ValidateCredentials(ctx, id, providerType, apiKey, incoming.BaseURL); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleCreateCustomProvider registers a new OpenAI-compatible endpoint.
func (s *Server) handleCreateCustomProvider(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Name         string `json:"name"`
		BaseURL      string `json:"baseUrl"`
		APIKey       string `json:"apiKey"`
		ProviderType string `json:"providerType"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	name := strings.TrimSpace(input.Name)
	baseURL := strings.TrimSpace(input.BaseURL)
	if name == "" {
		http.Error(w, "name is required", http.StatusBadRequest)
		return
	}
	if baseURL == "" {
		http.Error(w, "baseUrl is required", http.StatusBadRequest)
		return
	}
	providerType := strings.TrimSpace(input.ProviderType)
	if providerType == "" {
		providerType = "openai_compat"
	}
	switch providerType {
	case "ollama", "openai_compat", "anthropic_compat":
	default:
		http.Error(w, "providerType must be ollama, openai_compat, or anthropic_compat", http.StatusBadRequest)
		return
	}
	slug := strings.ToLower(name)
	slug = strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			return r
		case r == '-' || r == '_':
			return r
		default:
			return '-'
		}
	}, slug)
	slug = strings.Trim(slug, "-")
	if slug == "" {
		http.Error(w, "name must contain at least one letter or digit", http.StatusBadRequest)
		return
	}
	id := "custom/" + slug

	cfg := &session.ProviderConfig{
		ProviderID:   id,
		DisplayName:  name,
		ProviderType: providerType,
		APIKey:       strings.TrimSpace(input.APIKey),
		BaseURL:      baseURL,
	}
	if err := session.SetProviderConfig(s.globalDB, cfg); err != nil {
		http.Error(w, "failed to save provider config", http.StatusInternalServerError)
		return
	}
	s.reloadProviders()
	writeJSON(w, http.StatusCreated, session.MaskedProviderConfig(cfg))
}
