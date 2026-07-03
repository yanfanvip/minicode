package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// ValidateCredentials makes a minimal chat request with the given credentials to
// confirm the provider accepts them. It returns nil when the credentials work,
// or an error describing the failure. Used by the settings/onboarding "test key"
// flow. The caller is responsible for any timeout via ctx.
func ValidateCredentials(ctx context.Context, providerID, providerType, apiKey, baseURL string) error {
	var p Provider
	var err error
	if IsCustomProviderID(providerID) {
		if providerType == "" {
			providerType = "openai_compat"
		}
		p, err = NewCustomProvider(providerID, providerType, apiKey, baseURL)
	} else {
		p, err = NewProviderWithConfig(providerID, apiKey, baseURL)
	}
	if err != nil {
		return err
	}

	models := p.Models()
	var usable []ModelInfo
	for _, m := range models {
		if m.ID != "_configure" {
			usable = append(usable, m)
		}
	}
	if len(usable) == 0 {
		return fmt.Errorf("no models available for %s — check your API key or base URL", providerID)
	}

	prompt, _ := json.Marshal("Hi")
	req := StreamRequest{
		Model:     usable[0].ID,
		Messages:  []ModelMessage{{Role: "user", Content: prompt}},
		MaxTokens: 1,
		Abort:     ctx,
	}

	ch, startErr := p.StreamChat(ctx, req)
	if startErr != nil {
		return startErr
	}

	var streamErr string
	for ev := range ch {
		if ev.Type == EventError {
			streamErr = ev.Error
		}
	}
	if streamErr != "" {
		return errors.New(streamErr)
	}
	return nil
}
