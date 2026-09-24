package websearch

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Supported engines: baidu, sogou, so360, bing-cn (in priority order).
var enginePriority = []string{"baidu", "sogou", "so360", "bing-cn"}

type searchResult struct {
	Title   string
	URL     string
	Snippet string
	Engine  string
}

type searchEngine interface {
	Name() string
	Search(ctx context.Context, query string, maxResults int) ([]searchResult, error)
}

type cnSearcher struct {
	engines map[string]searchEngine
}

func newCNSearcher() *cnSearcher {
	return &cnSearcher{
		engines: map[string]searchEngine{
			"baidu":   newBaiduEngine(),
			"sogou":   newSogouEngine(),
			"so360":   newSo360Engine(),
			"bing-cn": newBingEngine(),
		},
	}
}

func (s *cnSearcher) search(ctx context.Context, query string, maxResults int) ([]searchResult, error) {
	if maxResults < 1 {
		maxResults = 5
	}

	searchCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	results, err := s.deepSearch(searchCtx, query, maxResults)
	if err != nil {
		engine := s.selectEngine(nil)
		if engine == nil {
			return nil, err
		}
		results, err = engine.Search(searchCtx, query, maxResults)
		if err != nil {
			results, err = s.fallbackSearch(searchCtx, query, maxResults, engine.Name())
		}
		if err != nil {
			return nil, err
		}
	}

	if len(results) > maxResults {
		results = results[:maxResults]
	}
	return results, nil
}

func (s *cnSearcher) deepSearch(ctx context.Context, query string, maxResults int) ([]searchResult, error) {
	engines := s.listEngines(nil)
	if len(engines) == 0 {
		return nil, fmt.Errorf("no search engines available")
	}

	// A floor keeps each engine's request from asking for too few results
	// (poor ranking material), but 10 forced ~2x over-fetch across 4 engines
	// for a typical maxResults=20 request. 5 still gives dedup/ranking enough
	// raw candidates per engine without doubling the scrape volume.
	perEngine := maxResults / len(engines)
	if perEngine < 5 {
		perEngine = 5
	}

	var (
		mu         sync.Mutex
		wg         sync.WaitGroup
		allResults []searchResult
		errs       []error
	)

	for _, engine := range engines {
		wg.Add(1)
		go func(eng searchEngine) {
			defer wg.Done()
			results, err := eng.Search(ctx, query, perEngine)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", eng.Name(), err))
				return
			}
			allResults = append(allResults, results...)
		}(engine)
	}
	wg.Wait()

	if len(allResults) == 0 {
		if len(errs) > 0 {
			return nil, fmt.Errorf("all search engines failed: %w", errors.Join(errs...))
		}
		return nil, fmt.Errorf("no results from any search engine")
	}

	return dedupeResults(allResults, maxResults), nil
}

func (s *cnSearcher) selectEngine(preferred []string) searchEngine {
	if len(preferred) > 0 {
		for _, name := range preferred {
			if engine, ok := s.engines[name]; ok {
				return engine
			}
		}
	}
	for _, name := range enginePriority {
		if engine, ok := s.engines[name]; ok {
			return engine
		}
	}
	return nil
}

func (s *cnSearcher) fallbackSearch(ctx context.Context, query string, maxResults int, failed string) ([]searchResult, error) {
	// Try each engine in priority order, skipping the one that already failed.
	var errs []error
	for _, name := range enginePriority {
		if name == failed {
			continue
		}
		engine, ok := s.engines[name]
		if !ok {
			continue
		}
		results, err := engine.Search(ctx, query, maxResults)
		if err == nil {
			return results, nil
		}
		errs = append(errs, err)
	}

	// All other engines also failed — give the first failed engine one more
	// chance: the initial failure may have been transient (e.g. challenge page
	// triggered by concurrent requests, network hiccup).
	retryEngine, ok := s.engines[failed]
	if ok {
		results, err := retryEngine.Search(ctx, query, maxResults)
		if err == nil {
			return results, nil
		}
		errs = append(errs, err)
	}

	if len(errs) == 0 {
		return nil, fmt.Errorf("all fallback engines failed")
	}
	return nil, fmt.Errorf("all fallback engines failed: %w", errors.Join(errs...))
}

func (s *cnSearcher) listEngines(names []string) []searchEngine {
	if len(names) == 0 {
		names = enginePriority
	}
	out := make([]searchEngine, 0, len(names))
	for _, name := range names {
		if engine, ok := s.engines[name]; ok {
			out = append(out, engine)
		}
	}
	return out
}

func dedupeResults(results []searchResult, max int) []searchResult {
	seen := make(map[string]struct{}, len(results))
	out := make([]searchResult, 0, max)
	for _, r := range results {
		key := normalizeResultURL(r.URL)
		if key == "" {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, r)
		if len(out) >= max {
			break
		}
	}
	return out
}

func normalizeResultURL(raw string) string {
	raw = strings.TrimSpace(strings.ToLower(raw))
	raw = strings.TrimRight(raw, "/")
	return raw
}
