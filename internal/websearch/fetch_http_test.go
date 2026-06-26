package websearch

import (
	"strings"
	"testing"
)

func TestLightpandaAssetForPlatform(t *testing.T) {
	asset, ok := lightpandaAssetForPlatform()
	switch {
	case ok:
		if asset.url == "" || asset.sha256 == "" || asset.fileName == "" {
			t.Fatalf("incomplete asset: %+v", asset)
		}
	case asset != (lightpandaAsset{}):
		t.Fatalf("expected zero asset when unsupported, got %+v", asset)
	}
}

func TestExtractReadableText(t *testing.T) {
	html := `<!DOCTYPE html><html><head><title>Hello</title></head><body>
<nav>skip</nav><article><p>` + strings.Repeat("正文内容。", 30) + `</p></article></body></html>`
	doc, err := parseHTML(html)
	if err != nil {
		t.Fatal(err)
	}
	text := extractReadableText(doc)
	if !strings.Contains(text, "正文内容") {
		t.Fatalf("expected article text, got %q", text)
	}
	if strings.Contains(text, "skip") {
		t.Fatalf("nav text should be removed: %q", text)
	}
}

func TestPageContentFromMarkdown(t *testing.T) {
	page := pageContentFromMarkdown("https://example.com", "# Title\n\nBody text")
	if page.Title != "Title" || page.Text != "Body text" {
		t.Fatalf("unexpected page: %+v", page)
	}
}
