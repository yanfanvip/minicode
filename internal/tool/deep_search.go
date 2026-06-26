package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// DeepSearchFunc runs a web research query via the built-in web search library.
type DeepSearchFunc func(ctx context.Context, query, dir, model string) (string, error)

// deepSearchTimeout bounds the total time a deep search can run. This prevents
// a misbehaving search agent from burning tokens forever. The search agent is
// designed to complete in ~2 LLM rounds (search + fetch + synthesise), but
// realistic timings are: ~15s LLM inference × 3 rounds + ~10s searches + ~30s
// parallel fetches (bridged, may queue) = ~85s on a good day. Slow models (Claude
// Opus, o3) or queued bridge requests can push this well past 90s. 180s gives
// comfortable headroom while still preventing runaway sessions.
const deepSearchTimeout = 180 * time.Second

// DeepSearchTool lets any agent delegate a research query to the built-in web search engine.
type DeepSearchTool struct {
	Run DeepSearchFunc
}

func (DeepSearchTool) ID() string { return "deep_search" }
func (DeepSearchTool) Description() string {
	return "Delegate a research query to the built-in web search engine. Returns aggregated results with current web information."
}
func (DeepSearchTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"query": {
				"type": "string",
				"description": "The research question or topic to investigate"
			},
			"context": {
				"type": "string",
				"description": "Optional: extra context to help the search agent focus (e.g. language, framework, constraints)"
			}
		},
		"required": ["query"]
	}`)
}

func (t DeepSearchTool) Execute(ctx context.Context, args json.RawMessage, tctx Context) (Result, error) {
	var input struct {
		Query   string `json:"query"`
		Context string `json:"context"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return Result{}, fmt.Errorf("parse args: %w", err)
	}
	if input.Query == "" {
		return Result{Output: "query is required"}, nil
	}

	fullQuery := input.Query
	if input.Context != "" {
		fullQuery = input.Query + "\n\nAdditional context: " + input.Context
	}

	// Bound the search session with its own timeout so it doesn't inherit an
	// unbounded context from the parent loop. A well-structured search completes
	// in ~2 tool-call rounds (~30-60s for LLM + ~5s for search/fetch), so 90s
	// is generous.
	searchCtx, cancel := context.WithTimeout(ctx, deepSearchTimeout)
	defer cancel()

	answer, err := t.Run(searchCtx, fullQuery, tctx.SessionDir, tctx.Model)
	if err != nil {
		return Result{Output: fmt.Sprintf("Search agent error: %s", err)}, nil
	}

	return Result{
		Title:  input.Query,
		Output: answer,
	}, nil
}