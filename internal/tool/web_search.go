package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/session"
)

// WebSearchFunc runs one web research pipeline per user message.
type WebSearchFunc func(ctx context.Context, sessionID session.SessionID, query string) (string, error)

const webSearchTimeout = 240 * time.Second

// WebSearchTool searches the web once per user message: top 20 ranked results + top 3 page fetches.
type WebSearchTool struct {
	Run WebSearchFunc
}

func (WebSearchTool) ID() string { return "web_search" }
func (WebSearchTool) Description() string {
	return "Search the web once per user message (百度/搜狗/Bing). Returns up to 20 ranked results and automatically fetches the top 3 most relevant pages. Do not call again for the same user request."
}
func (WebSearchTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"query": {
				"type": "string",
				"description": "The search query — make it specific; only one web search is allowed per user message"
			}
		},
		"required": ["query"]
	}`)
}

func (t WebSearchTool) Execute(ctx context.Context, args json.RawMessage, tctx Context) (Result, error) {
	var input struct {
		Query string `json:"query"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return Result{}, fmt.Errorf("parse args: %w", err)
	}
	if strings.TrimSpace(input.Query) == "" {
		return Result{Output: "query is required"}, nil
	}

	searchCtx, cancel := context.WithTimeout(ctx, webSearchTimeout)
	defer cancel()

	output, err := t.Run(searchCtx, tctx.SessionID, input.Query)
	if err != nil {
		return Result{Output: fmt.Sprintf("Search failed: %s", err)}, nil
	}

	return Result{
		Title:  input.Query,
		Output: LimitToolOutput(output),
	}, nil
}
