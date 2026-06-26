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

// FetchURL retrieves page content. It prefers Lightpanda (system install or
// cached download under data-dir); when unavailable or fetch fails, it falls
// back to plain HTTP extraction.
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

	if markdown, err := fetchWithLightpanda(ctx, rawURL); err == nil {
		return pageContentFromMarkdown(rawURL, markdown), nil
	} else if _, useHTTP := ensureLightpanda(ctx); !useHTTP {
		// Lightpanda is available but this page failed — try HTTP for this URL.
		if page, httpErr := fetchWithHTTP(ctx, rawURL); httpErr == nil {
			return page, nil
		}
		return PageContent{}, err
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

func splitMarkdownTitle(content string) (title, body string) {
	content = strings.TrimSpace(content)
	if !strings.HasPrefix(content, "# ") {
		return "", content
	}
	rest := content[2:]
	if idx := strings.IndexByte(rest, '\n'); idx >= 0 {
		return strings.TrimSpace(rest[:idx]), strings.TrimSpace(rest[idx+1:])
	}
	return strings.TrimSpace(rest), ""
}

func truncateRunes(s string, max int) (string, bool) {
	if utf8.RuneCountInString(s) <= max {
		return s, false
	}
	runes := []rune(s)
	return string(runes[:max]), true
}
