package tool

import (
	"strings"
	"testing"
)

func TestLimitCallgraphOutput(t *testing.T) {
	big := strings.Repeat("x", CallGraphToolOutputBytes+1000)
	out := limitCallgraphOutput(big)
	if len(out) > CallGraphToolOutputBytes+200 {
		t.Fatalf("output too large: %d", len(out))
	}
}
