package session

import (
	"database/sql"
	"fmt"

	"github.com/prasenjeet-symon/minicode/internal/db"
)

const maskedSecret = "__SET__"

// MemoryConfig holds agentic-memory settings stored in the global config DB.
type MemoryConfig struct {
	Enabled         bool   `json:"enabled"`
	EmbedProviderID string `json:"embedProviderId"`
	EmbedModel      string `json:"embedModel"`
	EmbedAPIKey     string `json:"embedApiKey"`  // masked as __SET__ in responses
	EmbedBaseURL    string `json:"embedBaseUrl"` // optional override
	UpdatedAt       int64  `json:"updatedAt"`
}

// GetMemoryConfig returns the stored agentic-memory config.
//
// Memory is always enabled (forced on). The only reason it may be inactive at
// runtime is if the embedding provider cannot be initialized (e.g. local model
// not yet downloaded). The config stores the chosen embed provider/model so
// users can switch from the built-in local embedder to a remote one.
func GetMemoryConfig(database *db.DB) (*MemoryConfig, error) {
	var c MemoryConfig
	var enabled int
	var updated int64
	err := database.QueryRow(`
			SELECT enabled, embed_provider_id, embed_model, embed_api_key, embed_base_url, time_updated
			FROM memory_config WHERE id = 1
		`).Scan(&enabled, &c.EmbedProviderID, &c.EmbedModel, &c.EmbedAPIKey, &c.EmbedBaseURL, &updated)
	if err == sql.ErrNoRows {
		return &MemoryConfig{Enabled: true, EmbedProviderID: "local"}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get memory config: %w", err)
	}
	c.Enabled = true // memory is always forced on
	if c.EmbedProviderID == "" {
		c.EmbedProviderID = "local"
	}
	c.UpdatedAt = updated
	return &c, nil
}

// SetMemoryConfig upserts the agentic-memory config row (id is always 1).
func SetMemoryConfig(database *db.DB, c *MemoryConfig) error {
	enabled := 1 // always forced on
	providerID := c.EmbedProviderID
	if providerID == "" {
		providerID = "local"
	}
	_, err := database.Exec(`
			INSERT INTO memory_config (id, enabled, embed_provider_id, embed_model, embed_api_key, embed_base_url,
			                           chat_provider_id, chat_model, chat_api_key, chat_base_url, time_updated)
			VALUES (1, ?, ?, ?, ?, ?, '', '', '', '', ?)
			ON CONFLICT(id) DO UPDATE SET
				enabled = excluded.enabled,
				embed_provider_id = excluded.embed_provider_id,
				embed_model = excluded.embed_model,
				embed_api_key = excluded.embed_api_key,
				embed_base_url = excluded.embed_base_url,
				time_updated = excluded.time_updated
	`, enabled, providerID, c.EmbedModel, c.EmbedAPIKey, c.EmbedBaseURL, Now())
	if err != nil {
		return fmt.Errorf("set memory config: %w", err)
	}
	return nil
}

// MaskedMemoryConfig returns a copy with secrets redacted for API responses.
func MaskedMemoryConfig(c *MemoryConfig) *MemoryConfig {
	mc := *c
	mc.Enabled = true // always forced on
	if mc.EmbedAPIKey != "" {
		mc.EmbedAPIKey = maskedSecret
	}
	return &mc
}
