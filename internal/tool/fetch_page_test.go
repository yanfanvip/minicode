package tool

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFetchPageTool_FetchesReadableText(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<html><head><title>Example Page</title></head>
			<body><article><p>This is the readable article body with enough text to pass the minimum length heuristic used by the extractor for picking the right element.</p></article></body></html>`))
	}))
	defer srv.Close()

	args, _ := json.Marshal(map[string]string{"url": srv.URL})
	result, err := FetchPageTool{}.Execute(context.Background(), args, Context{})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if result.Title != "Example Page" {
		t.Fatalf("unexpected title: %q", result.Title)
	}
	if !strings.Contains(result.Output, "readable article body") {
		t.Fatalf("unexpected output: %q", result.Output)
	}
}

func TestFetchPageTool_InvalidURL(t *testing.T) {
	args, _ := json.Marshal(map[string]string{"url": "not-a-url"})
	_, err := FetchPageTool{}.Execute(context.Background(), args, Context{})
	if err == nil {
		t.Fatal("expected an error for an invalid URL")
	}
}

func TestFetchPageTool_ID(t *testing.T) {
	if id := (FetchPageTool{}).ID(); id != "fetch_page" {
		t.Fatalf("expected ID fetch_page, got %q", id)
	}
}
