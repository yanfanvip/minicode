package websearch

import (
	"sort"
	"strings"
	"unicode"
)

const (
	// SearchResultCount is how many ranked SERP entries to return.
	SearchResultCount = 20
	// FetchTopCount is how many top-ranked pages to fetch in full.
	FetchTopCount = 3
)

type rankedResult struct {
	searchResult
	Score int
	Rank  int
}

func rankResults(query string, results []searchResult) []rankedResult {
	terms := queryTerms(query)
	ranked := make([]rankedResult, 0, len(results))
	for _, r := range results {
		ranked = append(ranked, rankedResult{
			searchResult: r,
			Score:        scoreResult(query, terms, r),
		})
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].Score != ranked[j].Score {
			return ranked[i].Score > ranked[j].Score
		}
		return ranked[i].Title < ranked[j].Title
	})
	for i := range ranked {
		ranked[i].Rank = i + 1
	}
	return ranked
}

func queryTerms(query string) []string {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return nil
	}
	seen := map[string]struct{}{query: {}}
	var terms []string
	terms = append(terms, query)

	appendTerm := func(t string) {
		t = strings.TrimSpace(t)
		if len(t) < 2 {
			return
		}
		if _, ok := seen[t]; ok {
			return
		}
		seen[t] = struct{}{}
		terms = append(terms, t)
	}

	var buf strings.Builder
	flush := func() {
		if buf.Len() > 0 {
			appendTerm(buf.String())
			buf.Reset()
		}
	}

	for _, r := range query {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			buf.WriteRune(unicode.ToLower(r))
			continue
		}
		flush()
	}
	flush()

	for _, field := range strings.Fields(query) {
		appendTerm(field)
	}
	return terms
}

func scoreResult(query string, terms []string, r searchResult) int {
	title := strings.ToLower(r.Title)
	snippet := strings.ToLower(r.Snippet)
	url := strings.ToLower(r.URL)
	q := strings.ToLower(strings.TrimSpace(query))

	score := 0
	if q != "" {
		if strings.Contains(title, q) {
			score += 20
		}
		if strings.Contains(snippet, q) {
			score += 8
		}
	}

	for _, term := range terms {
		if len(term) < 2 {
			continue
		}
		if strings.Contains(title, term) {
			score += 10
		}
		if strings.Contains(snippet, term) {
			score += 4
		}
		if strings.Contains(url, term) {
			score += 1
		}
	}

	switch r.Engine {
	case "baidu":
		score += 2
	case "bing-cn":
		score += 1
	}
	return score
}
