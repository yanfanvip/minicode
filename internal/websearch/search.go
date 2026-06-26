package websearch

import (
	"fmt"
	"sync"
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

// EngineNames returns the configured search engine identifiers.
func EngineNames() []string {
	names := make([]string, len(enginePriority))
	copy(names, enginePriority)
	return names
}

// ErrSearchAlreadyUsed indicates the session already performed web search.
var ErrSearchAlreadyUsed = fmt.Errorf("web search already used in this session (limit: 1 search per session)")
