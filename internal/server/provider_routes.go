package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/prasenjeet-symon/minicode/internal/provider"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

// providerConfigResponse extends ProviderConfig with env-sourced status flags.
type providerConfigResponse struct {
	ProviderID       string          `json:"providerId"`
	DisplayName      string          `json:"displayName,omitempty"`
	ProviderType     string          `json:"providerType,omitempty"`
	APIKey           string          `json:"apiKey"` // "__SET__" if stored in DB, "" otherwise
	BaseURL          string          `json:"baseUrl"`
	ParamPolicy      json.RawMessage `json:"paramPolicy,omitempty"`
	ReasoningContext string          `json:"reasoningContext,omitempty"` // auto|on|off
	ImageCache       string          `json:"imageCache,omitempty"`       // off|auto|on
	UpdatedAt        int64           `json:"updatedAt"`
	EnvKeySet        bool            `json:"envKeySet"`
	EnvBaseURLSet    bool            `json:"envBaseURLSet"`
	IsCustom         bool            `json:"isCustom"`
	OpenAICompat     bool            `json:"openaiCompat"`
}

func providerDisplayName(id, stored string) string {
	if stored != "" {
		return stored
	}
	if provider.IsCustomProviderID(id) {
		return strings.TrimPrefix(id, "custom/")
	}
	return id
}

func providerTypeForResponse(id, stored string) string {
	if stored != "" {
		return stored
	}
	return "openai_compat"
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
	cfgs, _ := session.GetAllProviderConfigs(s.globalDB)
	seen := make(map[string]bool)
	var ids []string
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

		resp := providerConfigResponse{
			ProviderID:       masked.ProviderID,
			DisplayName:      providerDisplayName(id, masked.DisplayName),
			ProviderType:     providerTypeForResponse(id, masked.ProviderType),
			APIKey:           masked.APIKey,
			BaseURL:          masked.BaseURL,
			ParamPolicy:      masked.ParamPolicy,
			ReasoningContext: masked.ReasoningContext,
			ImageCache:       masked.ImageCache,
			UpdatedAt:        masked.UpdatedAt,
			IsCustom:         true,
			OpenAICompat:     true,
		}
		out = append(out, resp)
	}
	writeJSON(w, http.StatusOK, out)
}

// handleSetProviderConfig upserts credentials for a single provider.
func (s *Server) handleSetProviderConfig(w http.ResponseWriter, r *http.Request) {
	id := providerConfigIDFromRequest(r)
	if !provider.IsCustomProviderID(id) {
		http.Error(w, "only custom providers can be configured", http.StatusBadRequest)
		return
	}

	var incoming session.ProviderConfig
	if err := json.NewDecoder(r.Body).Decode(&incoming); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	incoming.ProviderID = id

	providerType := incoming.ProviderType
	if providerType == "" {
		if existing, err := session.GetProviderConfig(s.globalDB, id); err == nil {
			providerType = existing.ProviderType
		}
	}
	if providerType == "" {
		providerType = providerTypeForResponse(id, "")
	}
	_, resolvedURL, resolvedName := provider.ResolveProviderConfig(providerType, incoming.BaseURL, incoming.DisplayName)

	// Preserve existing API key when the sentinel is sent.
	existing, err := session.GetProviderConfig(s.globalDB, id)
	if err != nil {
		http.Error(w, "failed to read provider config", http.StatusInternalServerError)
		return
	}
	if incoming.APIKey == "__SET__" {
		incoming.APIKey = existing.APIKey
	}
	// Preserve the existing param policy when absent (JSON null); an explicit
	// object (even an empty one) replaces it, so {} clears the policy.
	if len(incoming.ParamPolicy) == 0 || string(incoming.ParamPolicy) == "null" {
		incoming.ParamPolicy = existing.ParamPolicy
	} else {
		var policy provider.ParamPolicy
		if err := json.Unmarshal(incoming.ParamPolicy, &policy); err != nil {
			http.Error(w, "invalid paramPolicy", http.StatusBadRequest)
			return
		}
		normalized, err := provider.NormalizeParamPolicy(&policy)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		raw, err := provider.MarshalParamPolicyJSON(normalized)
		if err != nil {
			http.Error(w, "invalid paramPolicy", http.StatusBadRequest)
			return
		}
		if raw == "" {
			incoming.ParamPolicy = nil
		} else {
			incoming.ParamPolicy = json.RawMessage(raw)
		}
	}
	// Preserve the existing reasoning context when omitted; an explicit
	// "auto"/"on"/"off" replaces it.
	if strings.TrimSpace(incoming.ReasoningContext) == "" {
		incoming.ReasoningContext = existing.ReasoningContext
	} else if mode, ok := session.NormalizeReasoningContext(strings.TrimSpace(incoming.ReasoningContext)); ok {
		incoming.ReasoningContext = mode
	} else {
		http.Error(w, "invalid reasoningContext", http.StatusBadRequest)
		return
	}
	if incoming.ReasoningContext == "" {
		incoming.ReasoningContext = session.ReasoningContextAuto
	}
	// Preserve the existing image-cache mode when omitted; an explicit
	// "off"/"auto"/"on" replaces it.
	if strings.TrimSpace(incoming.ImageCache) == "" {
		incoming.ImageCache = existing.ImageCache
	} else if mode, ok := session.NormalizeImageCache(strings.TrimSpace(incoming.ImageCache)); ok {
		incoming.ImageCache = mode
	} else {
		http.Error(w, "invalid imageCache", http.StatusBadRequest)
		return
	}
	if incoming.ImageCache == "" {
		incoming.ImageCache = "off"
	}
	if resolvedName == "" {
		resolvedName = existing.DisplayName
	}
	if resolvedURL == "" {
		resolvedURL = existing.BaseURL
	}
	if resolvedURL == "" && !provider.IsPresetType(providerType) {
		http.Error(w, "baseUrl is required", http.StatusBadRequest)
		return
	}
	if resolvedURL == "" {
		http.Error(w, "baseUrl is required", http.StatusBadRequest)
		return
	}

	incoming.DisplayName = resolvedName
	incoming.BaseURL = resolvedURL
	incoming.ProviderType = providerType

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
	if !provider.IsCustomProviderID(id) {
		http.Error(w, "only custom providers can be validated", http.StatusBadRequest)
		return
	}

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

	_, resolvedURL, _ := provider.ResolveProviderConfig(providerType, incoming.BaseURL, "")
	if resolvedURL == "" {
		if existing, err := session.GetProviderConfig(s.globalDB, id); err == nil {
			resolvedURL = existing.BaseURL
		}
	}

	if err := provider.ValidateCredentials(ctx, id, providerType, apiKey, resolvedURL); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleCreateCustomProvider registers a new provider (preset or custom endpoint).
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
	providerType := strings.TrimSpace(input.ProviderType)
	if providerType == "" {
		providerType = provider.WireOpenAICompat
	}
	if !provider.IsValidProviderType(providerType) {
		http.Error(w, "invalid providerType", http.StatusBadRequest)
		return
	}

	var id, name, baseURL string
	if preset := provider.GetPreset(providerType); preset != nil {
		id = "custom/" + preset.ID
		name = preset.Label
		baseURL = preset.BaseURL
		if strings.TrimSpace(input.BaseURL) != "" {
			baseURL = strings.TrimSpace(input.BaseURL)
		}
	} else {
		name = strings.TrimSpace(input.Name)
		baseURL = strings.TrimSpace(input.BaseURL)
		if name == "" {
			http.Error(w, "name is required", http.StatusBadRequest)
			return
		}
		if baseURL == "" {
			http.Error(w, "baseUrl is required", http.StatusBadRequest)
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
		id = "custom/" + slug
	}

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
