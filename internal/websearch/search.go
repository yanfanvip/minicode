package websearch

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

const (
	defaultMaxResults = 5
	defaultTimeout    = 120 * time.Second
)

var (
	searcherMu sync.Mutex
	searcher   *cnSearcher
)

func getSearcher() *cnSearcher {
	searcherMu.Lock()
	defer searcherMu.Unlock()
	if searcher == nil {
		searcher = newCNSearcher()
	}
	return searcher
}

// RunQuery performs an aggregated web search across baidu, sogou, and bing.
func RunQuery(ctx context.Context, query string) (string, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return "", fmt.Errorf("query is required")
	}

	callCtx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()

	output, err := getSearcher().searchAndAggregate(callCtx, query, defaultMaxResults)
	if err != nil {
		return "", fmt.Errorf("web search failed: %w", err)
	}
	if strings.TrimSpace(output) == "" {
		return "Web search returned no results.", nil
	}
	return output, nil
}

// EngineNames returns the configured search engine identifiers.
func EngineNames() []string {
	names := make([]string, len(enginePriority))
	copy(names, enginePriority)
	return names
}
