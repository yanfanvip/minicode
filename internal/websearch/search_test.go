package websearch

import (
	"context"
	"testing"
)

func TestSearchResearchEmpty(t *testing.T) {
	_, err := SearchResearch(context.Background(), "  ")
	if err == nil {
		t.Fatal("expected error for empty query")
	}
}
