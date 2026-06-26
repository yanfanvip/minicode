package websearch

import (
	"context"
	"testing"
)

func TestRunQueryEmpty(t *testing.T) {
	_, err := RunQuery(context.Background(), "  ")
	if err == nil {
		t.Fatal("expected error for empty query")
	}
}
