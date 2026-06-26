package websearch

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

const pipelineTimeout = 240 * time.Second

type fetchedPage struct {
	Rank      int
	Title     string
	URL       string
	Text      string
	Error     string
	Truncated bool
}

// SearchResearch searches once (up to SearchResultCount hits), ranks by relevance,
// and fetches the top FetchTopCount pages.
func SearchResearch(ctx context.Context, query string) (string, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return "", fmt.Errorf("query is required")
	}

	callCtx, cancel := context.WithTimeout(ctx, pipelineTimeout)
	defer cancel()

	raw, err := getSearcher().search(callCtx, query, SearchResultCount)
	if err != nil {
		return "", fmt.Errorf("web search failed: %w", err)
	}
	if len(raw) == 0 {
		return "No results found.", nil
	}

	ranked := rankResults(query, raw)
	pages := fetchTopPages(callCtx, ranked, FetchTopCount)

	var sb strings.Builder
	fmt.Fprintf(&sb, "# Web research: %s\n\n", query)
	fmt.Fprintf(&sb, "## Ranked search results (top %d)\n\n", min(len(ranked), SearchResultCount))
	for i, r := range ranked {
		if i >= SearchResultCount {
			break
		}
		fmt.Fprintf(&sb, "%d. **%s** (relevance: %d)\n", r.Rank, r.Title, r.Score)
		fmt.Fprintf(&sb, "   URL: %s\n", r.URL)
		if r.Snippet != "" {
			fmt.Fprintf(&sb, "   %s\n", r.Snippet)
		}
		if r.Engine != "" {
			fmt.Fprintf(&sb, "   Engine: %s\n", r.Engine)
		}
		sb.WriteString("\n")
	}

	sb.WriteString("## Fetched pages (top 3 by relevance)\n\n")
	if len(pages) == 0 {
		sb.WriteString("_No pages could be fetched._\n")
	} else {
		for _, p := range pages {
			fmt.Fprintf(&sb, "### #%d %s\n", p.Rank, p.Title)
			fmt.Fprintf(&sb, "URL: %s\n\n", p.URL)
			if p.Error != "" {
				fmt.Fprintf(&sb, "_Fetch failed: %s_\n\n", p.Error)
				continue
			}
			sb.WriteString(p.Text)
			if p.Truncated {
				sb.WriteString("\n\n[content truncated at 14,000 characters]")
			}
			sb.WriteString("\n\n---\n\n")
		}
	}

	return sb.String(), nil
}

func fetchTopPages(ctx context.Context, ranked []rankedResult, n int) []fetchedPage {
	if n <= 0 || len(ranked) == 0 {
		return nil
	}
	if n > len(ranked) {
		n = len(ranked)
	}

	out := make([]fetchedPage, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			r := ranked[idx]
			out[idx] = fetchedPage{Rank: r.Rank, Title: r.Title, URL: r.URL}
			page, err := FetchURL(ctx, r.URL)
			if err != nil {
				out[idx].Error = err.Error()
				return
			}
			out[idx].Title = page.Title
			out[idx].Text = page.Text
			out[idx].Truncated = page.Truncated
		}(i)
	}
	wg.Wait()
	return out
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
