package treesitter

import (
	"testing"

	semindex "github.com/prasenjeet-symon/minicode/internal/semantic/index"
)

// TestPackageForImportCaches locks in the memoization fix: packageForImport used to
// do a full O(len(pkgByDir)) scan on every call, even for the same import path
// resolved repeatedly across many references in a file. The cached result must
// match what a fresh scan would produce, for both the directory-match path and the
// last-segment fallback, and for the not-found case.
func TestPackageForImportCaches(t *testing.T) {
	r := NewSymbolResolver(map[semindex.SymbolKey]int64{
		{Package: "foo", Name: "Bar"}: 1,
	})
	r.SetPackageDirs(map[string]string{
		"internal/foo":     "foo",
		"internal/foo/sub": "foosub",
	})

	// Directory-match path, longest match wins.
	pkg, ok := r.packageForImport("github.com/x/repo/internal/foo/sub")
	if !ok || pkg != "foosub" {
		t.Fatalf("first call: got (%q, %v), want (foosub, true)", pkg, ok)
	}
	if cached, hit := r.importPkgCache["github.com/x/repo/internal/foo/sub"]; !hit || cached.pkg != "foosub" || !cached.ok {
		t.Fatalf("expected cache entry after first call, got %+v (hit=%v)", cached, hit)
	}
	// Second call must return the identical result from the cache.
	pkg2, ok2 := r.packageForImport("github.com/x/repo/internal/foo/sub")
	if pkg2 != pkg || ok2 != ok {
		t.Fatalf("cached call: got (%q, %v), want (%q, %v)", pkg2, ok2, pkg, ok)
	}

	// Last-segment fallback path (no directory match, but "foo" is indexed).
	pkg3, ok3 := r.packageForImport("some/other/path/foo")
	if !ok3 || pkg3 != "foo" {
		t.Fatalf("fallback call: got (%q, %v), want (foo, true)", pkg3, ok3)
	}

	// Not-found path must also cache and stay consistent.
	pkg4, ok4 := r.packageForImport("totally/unknown")
	if ok4 || pkg4 != "" {
		t.Fatalf("unknown call: got (%q, %v), want (\"\", false)", pkg4, ok4)
	}
	pkg5, ok5 := r.packageForImport("totally/unknown")
	if pkg5 != pkg4 || ok5 != ok4 {
		t.Fatalf("cached unknown call: got (%q, %v), want (%q, %v)", pkg5, ok5, pkg4, ok4)
	}
}
