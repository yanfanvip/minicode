package websearch

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/PuerkitoBio/goquery"
)

// so360Engine scrapes 360 Search (so.com), a mainstream Chinese search
// engine, giving the domestic search pipeline a fourth independent source
// alongside baidu/sogou/bing-cn.
//
// NOTE: written without live access to so.com to confirm the exact current
// markup (this environment has no internet access) — several plausible
// selector variants are tried, mirroring how baidu.go/sogou.go already
// hedge against engines changing their HTML. If so.com has since changed
// its result markup and none of these match, Search returns a clear
// "zero results" error and the pipeline's existing fallback logic (see
// searcher.go) simply proceeds without this engine rather than failing the
// whole search — but the selectors below should be spot-checked against a
// live response before relying on this engine.
type so360Engine struct {
	client *http.Client
}

func newSo360Engine() *so360Engine {
	return &so360Engine{client: newSearchHTTPClient()}
}

func (s *so360Engine) Name() string { return "so360" }

func (s *so360Engine) Search(ctx context.Context, query string, maxResults int) ([]searchResult, error) {
	if maxResults < 1 {
		maxResults = 10
	}
	searchURL := fmt.Sprintf("https://www.so.com/s?q=%s", url.QueryEscape(query))

	body, status, err := fetchSearchPage(ctx, s.client, searchURL, "zh-CN,zh;q=0.9,en;q=0.8")
	if err != nil {
		return nil, fmt.Errorf("so360 fetch failed: %w", err)
	}
	if err := validateSearchHTML(s.Name(), status, body); err != nil {
		return nil, err
	}

	doc, err := parseHTML(body)
	if err != nil {
		return nil, fmt.Errorf("so360 parse failed: %w", err)
	}

	results := parseSo360Doc(doc, maxResults)
	if len(results) == 0 {
		return nil, fmt.Errorf("so360 returned zero results")
	}
	return results, nil
}

func parseSo360Doc(doc *goquery.Document, maxResults int) []searchResult {
	var results []searchResult
	selectors := []string{
		"li.res-list",
		"#main .result",
		".g",
	}
	for _, sel := range selectors {
		doc.Find(sel).Each(func(_ int, item *goquery.Selection) {
			if len(results) >= maxResults {
				return
			}
			titleElem := item.Find("h3.res-title a, h3 a, .res-title a").First()
			if titleElem.Length() == 0 {
				titleElem = item.Find("a").First()
			}
			title := trimText(titleElem.Text())
			link, _ := titleElem.Attr("href")
			if link != "" && !strings.HasPrefix(link, "http") {
				link = "https://www.so.com" + link
			}
			snippet := trimText(firstNonEmpty(
				item.Find(".res-desc").Text(),
				item.Find(".res-summary").Text(),
				item.Find("p").First().Text(),
			))
			appendResult(&results, maxResults, title, link, snippet, "so360")
		})
		if len(results) > 0 {
			break
		}
	}
	return results
}
