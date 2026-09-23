package tool

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/session"
)

func TestBrowserSearchTool_EmptyQueryRejected(t *testing.T) {
	tool := BrowserSearchTool{Run: func(ctx context.Context, sid session.SessionID, query string) (string, error) {
		t.Fatal("Run should not be called for an empty query")
		return "", nil
	}}
	args, _ := json.Marshal(map[string]string{"query": "  "})
	result, err := tool.Execute(context.Background(), args, Context{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result.Output, "query") {
		t.Fatalf("expected a message about the missing query, got %q", result.Output)
	}
}

func TestBrowserSearchTool_RunError(t *testing.T) {
	tool := BrowserSearchTool{Run: func(ctx context.Context, sid session.SessionID, query string) (string, error) {
		return "", errors.New("search backend down")
	}}
	args, _ := json.Marshal(map[string]string{"query": "golang"})
	result, err := tool.Execute(context.Background(), args, Context{})
	if err != nil {
		t.Fatalf("unexpected error (should be surfaced via Result, not err): %v", err)
	}
	if !strings.Contains(result.Output, "search backend down") {
		t.Fatalf("expected the underlying error in output, got %q", result.Output)
	}
}

func TestBrowserSearchTool_Success(t *testing.T) {
	var gotQuery string
	tool := BrowserSearchTool{Run: func(ctx context.Context, sid session.SessionID, query string) (string, error) {
		gotQuery = query
		return "# results\n...", nil
	}}
	args, _ := json.Marshal(map[string]string{"query": "golang best practices"})
	result, err := tool.Execute(context.Background(), args, Context{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotQuery != "golang best practices" {
		t.Fatalf("Run received query %q", gotQuery)
	}
	if result.Title != "golang best practices" {
		t.Fatalf("unexpected title: %q", result.Title)
	}
	if !strings.Contains(result.Output, "# results") {
		t.Fatalf("unexpected output: %q", result.Output)
	}
}

func TestBrowserSearchTool_ID(t *testing.T) {
	if id := (BrowserSearchTool{}).ID(); id != "browser_search" {
		t.Fatalf("expected ID browser_search, got %q", id)
	}
}
