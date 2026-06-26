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

// ErrSearchAlreadyUsed indicates web_search was already used for this user message.
var ErrSearchAlreadyUsed = fmt.Errorf("web search already used for this request (limit: 1 search per user message)")
