package tool

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBrowserExtractTool_UsesJSRenderedDOMWhenCDPAvailable(t *testing.T) {
	html := `<html><body>
		<ul class="items">
			<li><a class="link" href="/a">Item A</a></li>
			<li><a class="link" href="/b">Item B</a></li>
		</ul>
	</body></html>`
	srv := newFakeCDPServer(t, html)
	t.Setenv("MINICODE_LIGHTPANDA_CDP_URL", srv.URL)
	t.Setenv("MINICODE_BROWSER_SETTLE_MS", "0")

	args, _ := json.Marshal(map[string]any{
		"url":      "https://example.com/",
		"selector": "a.link",
		"attr":     "href",
	})
	result, err := BrowserExtractTool{}.Execute(context.Background(), args, Context{})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.Contains(result.Title, "JS-rendered") {
		t.Fatalf("expected title to note JS-rendered source, got %q", result.Title)
	}

	var matches []extractedElement
	if err := json.Unmarshal([]byte(strings.SplitN(result.Output, "\n\n[", 2)[0]), &matches); err != nil {
		t.Fatalf("output is not valid JSON: %v\n%s", err, result.Output)
	}
	if len(matches) != 2 {
		t.Fatalf("expected 2 matches, got %d: %+v", len(matches), matches)
	}
	if matches[0].Text != "Item A" || matches[0].Attr == nil || *matches[0].Attr != "/a" {
		t.Fatalf("unexpected first match: %+v", matches[0])
	}
	if matches[1].Text != "Item B" || matches[1].Attr == nil || *matches[1].Attr != "/b" {
		t.Fatalf("unexpected second match: %+v", matches[1])
	}
}

func TestBrowserExtractTool_FallsBackToStaticHTMLWithoutCDP(t *testing.T) {
	// No MINICODE_LIGHTPANDA_CDP_URL set, and lightpanda isn't installed on
	// this platform (Windows dev/CI box) — browser.Open must fail and the
	// tool must fall back to a plain HTTP GET + static parse rather than
	// erroring out entirely.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<html><body><p class="price">$19.99</p></body></html>`))
	}))
	defer srv.Close()

	args, _ := json.Marshal(map[string]any{
		"url":      srv.URL,
		"selector": ".price",
	})
	result, err := BrowserExtractTool{}.Execute(context.Background(), args, Context{})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.Contains(result.Title, "static HTML") {
		t.Fatalf("expected title to note the static-HTML fallback, got %q", result.Title)
	}
	if !strings.Contains(result.Output, "$19.99") {
		t.Fatalf("expected extracted price in output, got %q", result.Output)
	}
}

func TestBrowserExtractTool_RequiresSelector(t *testing.T) {
	args, _ := json.Marshal(map[string]any{"url": "https://example.com/"})
	_, err := BrowserExtractTool{}.Execute(context.Background(), args, Context{})
	if err == nil {
		t.Fatal("expected an error when selector is missing")
	}
}

func TestBrowserExtractTool_ID(t *testing.T) {
	if id := (BrowserExtractTool{}).ID(); id != "browser_extract" {
		t.Fatalf("expected ID browser_extract, got %q", id)
	}
}
