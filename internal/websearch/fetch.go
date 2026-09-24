package websearch

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxFetchChars = 14000
	fetchTimeout  = 90 * time.Second
)

// PageContent is extracted readable text from a URL.
type PageContent struct {
	URL       string
	Title     string
	Text      string
	Truncated bool
}

// FetchURL retrieves a page's readable text via a plain HTTP GET + static
// HTML extraction (see fetch_http.go). It cannot see content a client-side
// script renders — there is no headless-browser fallback for that.
func FetchURL(ctx context.Context, rawURL string) (PageContent, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return PageContent{}, fmt.Errorf("url is required")
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return PageContent{}, fmt.Errorf("invalid url: %q", rawURL)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return PageContent{}, fmt.Errorf("unsupported url scheme: %s", parsed.Scheme)
	}

	return fetchWithHTTP(ctx, rawURL)
}

// LooksLikeURL reports whether text is a direct http(s) URL (not a search query).
func LooksLikeURL(text string) bool {
	text = strings.TrimSpace(text)
	if text == "" {
		return false
	}
	if idx := strings.IndexAny(text, " \n\t\r"); idx > 0 {
		text = text[:idx]
	}
	u, err := url.Parse(text)
	if err != nil {
		return false
	}
	return (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// ExtractURLFromText returns the first http(s) URL in text, if any.
func ExtractURLFromText(text string) (string, bool) {
	text = strings.TrimSpace(text)
	if LooksLikeURL(text) {
		if idx := strings.IndexAny(text, " \n\t\r"); idx > 0 {
			return text[:idx], true
		}
		return text, true
	}
	for _, field := range strings.Fields(text) {
		field = strings.Trim(field, "<>\"'(),[]")
		if LooksLikeURL(field) {
			return field, true
		}
	}
	return "", false
}

func truncateRunes(s string, max int) (string, bool) {
	if utf8.RuneCountInString(s) <= max {
		return s, false
	}
	runes := []rune(s)
	return string(runes[:max]), true
}
