package websearch

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
)

const (
	browserUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"
)

func newSearchHTTPClient() *http.Client {
	return &http.Client{Timeout: 15 * time.Second}
}

func fetchSearchPage(ctx context.Context, client *http.Client, pageURL string, acceptLanguage string) (string, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if err != nil {
		return "", 0, err
	}
	req.Header.Set("User-Agent", browserUserAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", acceptLanguage)

	resp, err := client.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", resp.StatusCode, err
	}
	return string(body), resp.StatusCode, nil
}

func validateSearchHTML(engine string, statusCode int, body string) error {
	if statusCode != http.StatusOK {
		return fmt.Errorf("%s returned status %d", engine, statusCode)
	}
	lower := strings.ToLower(body)
	blockMarkers := []string{
		"please solve the challenge below to continue",
		`id="turnstile-widget"`,
		"cf-turnstile-wrapper",
		"验证码",
		"安全验证",
	}
	for _, marker := range blockMarkers {
		if strings.Contains(lower, marker) {
			return fmt.Errorf("%s returned a challenge page", engine)
		}
	}
	return nil
}

func parseHTML(body string) (*goquery.Document, error) {
	return goquery.NewDocumentFromReader(strings.NewReader(body))
}

func trimText(s string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if t := trimText(v); t != "" {
			return t
		}
	}
	return ""
}

func appendResult(results *[]searchResult, max int, title, link, snippet, engine string) {
	if len(*results) >= max || link == "" || title == "" {
		return
	}
	*results = append(*results, searchResult{
		Title:   title,
		URL:     link,
		Snippet: snippet,
		Engine:  engine,
	})
}
