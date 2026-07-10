package tool

import (
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/semantic"
)

func TestLimitCallgraphOutput(t *testing.T) {
	big := strings.Repeat("x", CallGraphToolOutputBytes+1000)
	out := limitCallgraphOutput(big)
	if len(out) > CallGraphToolOutputBytes+200 {
		t.Fatalf("output too large: %d", len(out))
	}
}

func TestParseQueryMode(t *testing.T) {
	if parseQueryMode("precise") != semantic.ModePrecise {
		t.Fatal("expected precise mode")
	}
	if parseQueryMode("") != semantic.ModeFast {
		t.Fatal("expected fast default")
	}
}
