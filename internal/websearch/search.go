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
