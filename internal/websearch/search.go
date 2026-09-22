package websearch

import (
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
