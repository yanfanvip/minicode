package pipeline

import (
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
)

// Post-build passes that make reachability less wrong.
//
// A syntax-derived call graph misses every edge it cannot see a name for. Each
// pass here either recovers a class of missing edges or marks a symbol as unsafe
// to declare unreachable. None of them make the graph sound; they shrink the set
// of confident mistakes.

func hasAllMethods(have map[string]struct{}, want []string) bool {
	for _, m := range want {
		if _, ok := have[m]; !ok {
			return false
		}
	}
	return true
}

// EntryPointPrefixes are name shapes that a framework or runtime invokes rather
// than project code, so their absence of callers means nothing.
var EntryPointPrefixes = []string{"Handle", "Serve", "New"}

// looksLikeEntryPoint is a deliberately conservative extra guard used when
// reporting candidates, not when building the graph.
func looksLikeEntryPoint(name string) bool {
	base := callgraph.MethodName(name)
	for _, p := range EntryPointPrefixes {
		if strings.HasPrefix(base, p) {
			return true
		}
	}
	return false
}
