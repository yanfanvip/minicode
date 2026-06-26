package websearch

import "testing"

func TestRankResults(t *testing.T) {
	results := []searchResult{
		{Title: "Unrelated page", URL: "https://a.com", Snippet: "nothing here"},
		{Title: "Go 1.22 release notes", URL: "https://b.com", Snippet: "Go 1.22 features"},
		{Title: "Generic blog", URL: "https://c.com", Snippet: "Go programming tips"},
	}
	ranked := rankResults("Go 1.22 release", results)
	if len(ranked) != 3 {
		t.Fatalf("expected 3 results, got %d", len(ranked))
	}
	if ranked[0].Title != "Go 1.22 release notes" {
		t.Fatalf("expected top match first, got %q", ranked[0].Title)
	}
	if ranked[0].Rank != 1 || ranked[0].Score <= ranked[1].Score {
		t.Fatalf("unexpected ranking: %+v", ranked[0])
	}
}

func TestQueryTerms(t *testing.T) {
	terms := queryTerms("Go 1.22 发布")
	if len(terms) < 2 {
		t.Fatalf("expected multiple terms, got %v", terms)
	}
}
