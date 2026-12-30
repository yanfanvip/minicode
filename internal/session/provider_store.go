package session

import (
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/prasenjeet-symon/minicode/internal/db"
)

// ProviderConfig holds credentials for a single LLM provider stored in the DB.
type ProviderConfig struct {
	ProviderID   string `json:"providerId"`
	DisplayName  string `json:"displayName,omitempty"`
	ProviderType string `json:"providerType,omitempty"` // openai_compat, or a built-in preset id
	APIKey       string `json:"apiKey"`
	BaseURL      string `json:"baseUrl"`
	// ParamPolicy is the per-provider request body parameter policy as raw
	// JSON (validated by the provider package at the API boundary). Nil means
	// none configured.
	ParamPolicy json.RawMessage `json:"paramPolicy,omitempty"`
	// ReasoningContext controls whether assistant thinking content is echoed
	// back into the request context: "auto" (default, decide by endpoint
	// compatibility), "on" (always include), "off" (never include).
	ReasoningContext string `json:"reasoningContext,omitempty"`
	// ImageCache controls whether images already sent within a turn are kept
	// verbatim for prompt cache-read instead of degraded to text: "off"
	// (default, always degrade), "auto" (keep only when the endpoint has a
	// usable prefix cache), "on" (always keep).
	ImageCache string `json:"imageCache,omitempty"`
	UpdatedAt  int64  `json:"updatedAt"`
}

// Reasoning context tri-state values (see ReasoningContext field).
const (
	ReasoningContextAuto = "auto"
	ReasoningContextOn   = "on"
	ReasoningContextOff  = "off"
)

// NormalizeReasoningContext maps empty/unknown values to "auto" and validates
// the rest. ok is false when the value is non-empty and not a valid mode.
func NormalizeReasoningContext(v string) (string, bool) {
	switch v {
	case "":
		return ReasoningContextAuto, true
	case ReasoningContextAuto, ReasoningContextOn, ReasoningContextOff:
		return v, true
	default:
		return "", false
	}
}

// NormalizeImageCache maps empty/unknown values to "off" (previous behavior:
// always degrade sent images) and validates the rest. ok is false when the
// value is non-empty and not a valid mode.
func NormalizeImageCache(v string) (string, bool) {
	switch v {
	case "":
		return "off", true
	case "off", "auto", "on":
		return v, true
	default:
		return "", false
	}
}

// GetProviderConfig returns the stored config for a provider. Returns a zero-value
// config (empty fields) when no row exists.
func GetProviderConfig(database *db.DB, providerID string) (*ProviderConfig, error) {
	var c ProviderConfig
	var updated int64
	var policyRaw string
	err := database.QueryRow(
		`SELECT provider_id, COALESCE(display_name, ''), COALESCE(provider_type, 'openai_compat'), api_key, base_url, COALESCE(param_policy, ''), COALESCE(reasoning_context, 'auto'), COALESCE(image_cache, 'off'), time_updated FROM provider_config WHERE provider_id = ?`,
		providerID,
	).Scan(&c.ProviderID, &c.DisplayName, &c.ProviderType, &c.APIKey, &c.BaseURL, &policyRaw, &c.ReasoningContext, &c.ImageCache, &updated)
	if err == sql.ErrNoRows {
		return &ProviderConfig{ProviderID: providerID}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get provider config: %w", err)
	}
	c.ParamPolicy = rawParamPolicy(policyRaw)
	c.ReasoningContext, _ = NormalizeReasoningContext(c.ReasoningContext)
	c.ImageCache, _ = NormalizeImageCache(c.ImageCache)
	c.UpdatedAt = updated
	return &c, nil
}

// GetAllProviderConfigs returns stored configs for all providers.
func GetAllProviderConfigs(database *db.DB) ([]*ProviderConfig, error) {
	rows, err := database.Query(`SELECT provider_id, COALESCE(display_name, ''), COALESCE(provider_type, 'openai_compat'), api_key, base_url, COALESCE(param_policy, ''), COALESCE(reasoning_context, 'auto'), COALESCE(image_cache, 'off'), time_updated FROM provider_config`)
	if err != nil {
		return nil, fmt.Errorf("list provider configs: %w", err)
	}
	defer rows.Close()
	var out []*ProviderConfig
	for rows.Next() {
		var c ProviderConfig
		var policyRaw string
		if err := rows.Scan(&c.ProviderID, &c.DisplayName, &c.ProviderType, &c.APIKey, &c.BaseURL, &policyRaw, &c.ReasoningContext, &c.ImageCache, &c.UpdatedAt); err != nil {
			return nil, err
		}
		c.ParamPolicy = rawParamPolicy(policyRaw)
		c.ReasoningContext, _ = NormalizeReasoningContext(c.ReasoningContext)
		c.ImageCache, _ = NormalizeImageCache(c.ImageCache)
		out = append(out, &c)
	}
	return out, rows.Err()
}

// rawParamPolicy converts the stored param_policy column to raw JSON.
// Empty column → nil.
func rawParamPolicy(raw string) json.RawMessage {
	if raw == "" {
		return nil
	}
	return json.RawMessage(raw)
}

// SetProviderConfig upserts a provider config row.
func SetProviderConfig(database *db.DB, c *ProviderConfig) error {
	if c.ProviderType == "" {
		c.ProviderType = "openai_compat"
	}
	if mode, ok := NormalizeReasoningContext(c.ReasoningContext); ok {
		c.ReasoningContext = mode
	} else {
		c.ReasoningContext = ReasoningContextAuto
	}
	if mode, ok := NormalizeImageCache(c.ImageCache); ok {
		c.ImageCache = mode
	} else {
		c.ImageCache = "off"
	}
	policyRaw := string(c.ParamPolicy)
	if policyRaw == "null" {
		policyRaw = ""
	}
	_, err := database.Exec(`
		INSERT INTO provider_config (provider_id, display_name, provider_type, api_key, base_url, param_policy, reasoning_context, image_cache, time_updated)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(provider_id) DO UPDATE SET
			display_name      = excluded.display_name,
			provider_type     = excluded.provider_type,
			api_key           = excluded.api_key,
			base_url          = excluded.base_url,
			param_policy      = excluded.param_policy,
			reasoning_context = excluded.reasoning_context,
			image_cache       = excluded.image_cache,
			time_updated      = excluded.time_updated
	`, c.ProviderID, c.DisplayName, c.ProviderType, c.APIKey, c.BaseURL, policyRaw, c.ReasoningContext, c.ImageCache, Now())
	if err != nil {
		return fmt.Errorf("set provider config: %w", err)
	}
	return nil
}

// DeleteProviderConfig removes a provider config row.
func DeleteProviderConfig(database *db.DB, providerID string) error {
	_, err := database.Exec(`DELETE FROM provider_config WHERE provider_id = ?`, providerID)
	if err != nil {
		return fmt.Errorf("delete provider config: %w", err)
	}
	return nil
}

// MaskedProviderConfig returns a copy with the API key replaced by a sentinel
// so it can be sent to the UI without leaking the real value.
func MaskedProviderConfig(c *ProviderConfig) *ProviderConfig {
	mc := *c
	if mc.APIKey != "" {
		mc.APIKey = "__SET__"
	}
	return &mc
}
