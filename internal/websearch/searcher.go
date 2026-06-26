package websearch

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/liliang-cn/mcp-websearch-server/extraction"
	wsearch "github.com/liliang-cn/mcp-websearch-server/search"
)

// Supported engines: baidu, sogou, bing (in priority order).
var enginePriority = []string{"baidu", "sogou", "bing"}

type searchResult struct {
	Title       string
	URL         string
	Snippet     string
	Content     string
	Engine      string
	ExtractedAt time.Time
}

type searchEngine interface {
	Name() string
	Search(ctx context.Context, query string, maxResults int) ([]searchResult, error)
}

type bingAdapter struct {
	inner wsearch.SearchEngine
}

func (b *bingAdapter) Name() string { return b.inner.Name() }

func (b *bingAdapter) Search(ctx context.Context, query string, maxResults int) ([]searchResult, error) {
	raw, err := b.inner.Search(ctx, query, maxResults)
	if err != nil {
		return nil, err
	}
	out := make([]searchResult, 0, len(raw))
	for _, r := range raw {
		out = append(out, searchResult{
			Title:   r.Title,
			URL:     r.URL,
			Snippet: r.Snippet,
			Engine:  r.Engine,
		})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("bing returned zero results")
	}
	return out, nil
}

type cnSearcher struct {
	engines   map[string]searchEngine
	extractor *extraction.HybridExtractor
}

func newCNSearcher() *cnSearcher {
	return &cnSearcher{
		engines: map[string]searchEngine{
			"baidu": newBaiduEngine(),
			"sogou": newSogouEngine(),
			"bing":  &bingAdapter{inner: wsearch.NewBingGoQueryEngine()},
		},
		extractor: extraction.NewHybridExtractor(),
	}
}

func (s *cnSearcher) searchAndAggregate(ctx context.Context, query string, maxResults int) (string, error) {
	results, err := s.search(ctx, query, maxResults, true)
	if err != nil {
		return "", err
	}

	var aggregated strings.Builder
	fmt.Fprintf(&aggregated, "# Search Results for: %s\n\n", query)
	for i, result := range results {
		fmt.Fprintf(&aggregated, "## %d. %s\n", i+1, result.Title)
		fmt.Fprintf(&aggregated, "**Source:** %s\n", result.URL)
		fmt.Fprintf(&aggregated, "**Engine:** %s\n\n", result.Engine)
		if result.Snippet != "" {
			fmt.Fprintf(&aggregated, "**Snippet:** %s\n\n", result.Snippet)
		}
		if result.Content != "" {
			content := result.Content
			if len(content) > 1500 {
				content = content[:1500] + "..."
			}
			fmt.Fprintf(&aggregated, "**Extracted Content:**\n%s", content)
		}
		aggregated.WriteString("\n\n---\n\n")
	}
	return aggregated.String(), nil
}

func (s *cnSearcher) search(ctx context.Context, query string, maxResults int, extractContent bool) ([]searchResult, error) {
	if maxResults < 1 {
		maxResults = 5
	}

	searchCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	results, err := s.deepSearch(searchCtx, query, maxResults)
	if err != nil {
		// Fall back to single-engine search.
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

	if extractContent {
		s.extractContent(searchCtx, results)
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

	perEngine := maxResults / len(engines)
	if perEngine < 1 {
		perEngine = 1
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

func (s *cnSearcher) extractContent(ctx context.Context, results []searchResult) {
	var wg sync.WaitGroup
	sem := make(chan struct{}, 2)
	for i := range results {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			content, err := s.extractor.ExtractSummary(ctx, results[idx].URL, 3000)
			if err == nil {
				results[idx].Content = content
				results[idx].ExtractedAt = time.Now()
			}
		}(i)
	}
	wg.Wait()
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
