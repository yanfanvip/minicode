package session

import (
	"database/sql"

	"github.com/prasenjeet-symon/minicode/internal/db"
)

func modelStore() *ModelPreferenceStore {
	return &ModelPreferenceStore{}
}

type ModelPreferenceStore struct{}

// GetModelPreferences returns all model preference overrides from the database.
func GetModelPreferences(database *db.DB) ([]*ModelPreference, error) {
	rows, err := database.Query(
		`SELECT id, enabled, provider_id, display_name, is_custom, request_params,
		        COALESCE(context_window_tokens, 0), time_created, time_updated
		 FROM model_preference ORDER BY time_created ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var prefs []*ModelPreference
	for rows.Next() {
		p, err := scanModelPreference(rows)
		if err != nil {
			return nil, err
		}
		prefs = append(prefs, p)
	}
	return prefs, nil
}

// GetModelPreference returns a single preference by model id.
func GetModelPreference(database *db.DB, id string) (*ModelPreference, bool, error) {
	row := database.QueryRow(
		`SELECT id, enabled, provider_id, display_name, is_custom, request_params,
		        COALESCE(context_window_tokens, 0), time_created, time_updated
		 FROM model_preference WHERE id = ?`,
		id,
	)
	p, err := scanModelPreference(row)
	if err == sql.ErrNoRows {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return p, true, nil
}

type preferenceScanner interface {
	Scan(dest ...any) error
}

func scanModelPreference(row preferenceScanner) (*ModelPreference, error) {
	var p ModelPreference
	var enabled int
	var isCustom int
	var requestParams string
	if err := row.Scan(&p.ID, &enabled, &p.ProviderID, &p.DisplayName, &isCustom, &requestParams, &p.ContextWindowTokens, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return nil, err
	}
	p.Enabled = enabled == 1
	p.IsCustom = isCustom == 1
	params, err := ParseRequestParamsJSON(requestParams)
	if err != nil {
		return nil, err
	}
	p.RequestParams = params
	return &p, nil
}

// SetModelPreference upserts a model preference into the database.
// RequestParams is always written (nil/empty clears the column).
func SetModelPreference(database *db.DB, p *ModelPreference) error {
	enabled := 0
	if p.Enabled {
		enabled = 1
	}
	isCustom := 0
	if p.IsCustom {
		isCustom = 1
	}
	raw, err := MarshalRequestParamsJSON(p.RequestParams)
	if err != nil {
		return err
	}
	_, err = database.Exec(
		`INSERT OR REPLACE INTO model_preference
		 (id, enabled, provider_id, display_name, is_custom, request_params, context_window_tokens, time_created, time_updated)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, enabled, p.ProviderID, p.DisplayName, isCustom, raw, p.ContextWindowTokens, p.CreatedAt, p.UpdatedAt,
	)
	return err
}

// DeleteModelPreference removes a model preference from the database.
func DeleteModelPreference(database *db.DB, id string) error {
	_, err := database.Exec(`DELETE FROM model_preference WHERE id = ?`, id)
	return err
}

// GetModelCapability returns the persisted capability record for a model.
// The second return value is false when no record exists (not yet probed).
func GetModelCapability(database *db.DB, modelID string) (*ModelCapability, bool, error) {
	row := database.QueryRow(
		`SELECT model_id, supports_images, probed_at,
		        COALESCE(context_window_tokens, 0),
		        COALESCE(context_window_source, ''),
		        COALESCE(context_window_probed_at, 0)
		 FROM model_capability WHERE model_id = ?`,
		modelID,
	)
	var c ModelCapability
	var supportsImages int
	if err := row.Scan(&c.ModelID, &supportsImages, &c.ProbedAt, &c.ContextWindowTokens, &c.ContextWindowSource, &c.ContextWindowProbedAt); err != nil {
		if err == sql.ErrNoRows {
			return nil, false, nil
		}
		return nil, false, err
	}
	c.SupportsImages = supportsImages == 1
	return &c, true, nil
}

// SetModelCapability upserts a probed capability record for a model.
func SetModelCapability(database *db.DB, c *ModelCapability) error {
	supportsImages := 0
	if c.SupportsImages {
		supportsImages = 1
	}
	_, err := database.Exec(
		`INSERT OR REPLACE INTO model_capability
		 (model_id, supports_images, probed_at, context_window_tokens, context_window_source, context_window_probed_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		c.ModelID, supportsImages, c.ProbedAt, c.ContextWindowTokens, c.ContextWindowSource, c.ContextWindowProbedAt,
	)
	return err
}

// DeleteModelCapability clears a model's cached capability so it is re-probed on
// next use. An empty modelID clears every cached capability. Used by the
// manual-refresh path.
func DeleteModelCapability(database *db.DB, modelID string) error {
	if modelID == "" {
		_, err := database.Exec(`DELETE FROM model_capability`)
		return err
	}
	_, err := database.Exec(`DELETE FROM model_capability WHERE model_id = ?`, modelID)
	return err
}
