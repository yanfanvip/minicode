package nodebackend

import (
	"os"
	"path/filepath"
	"testing"
)

// Availability must be a runtime fact with an actionable reason: the same binary is
// precise on one machine and baseline-only on another.
func TestAvailable_ReportsWhatIsMissing(t *testing.T) {
	bare := t.TempDir()
	av := Available(bare)
	if av.OK {
		t.Error("expected unavailable with no TS/JS sources")
	}
	if av.Reason == "" {
		t.Error("unavailability must carry a reason")
	}

	// Sources but no installed compiler: still unavailable, and the reason must
	// point at the missing dependency rather than the missing files.
	if err := os.WriteFile(filepath.Join(bare, "a.ts"), []byte("export const x = 1;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	av = Available(bare)
	if av.OK {
		t.Error("expected unavailable without an installed typescript")
	}
	if av.Reason == "" || !containsAny(av.Reason, "typescript", "npm install") {
		t.Errorf("reason should name the missing dependency, got %q", av.Reason)
	}
}

// Searching only upward missed a nested project, which is the normal monorepo
// layout: this repository keeps its frontend in web/.
func TestDiscoverProjects_FindsNested(t *testing.T) {
	root := t.TempDir()
	nested := filepath.Join(root, "web")
	tsPkg := filepath.Join(nested, "node_modules", "typescript")
	if err := os.MkdirAll(tsPkg, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tsPkg, "package.json"), []byte(`{"name":"typescript"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	got := discoverProjects(root)
	found := false
	for _, p := range got {
		if p == nested {
			found = true
		}
	}
	if !found {
		t.Errorf("nested project not discovered; got %v", got)
	}
}

// node_modules must never be walked into: it contains thousands of packages, each
// with its own node_modules.
func TestDiscoverProjects_SkipsNodeModules(t *testing.T) {
	root := t.TempDir()
	buried := filepath.Join(root, "node_modules", "somepkg", "node_modules", "typescript")
	if err := os.MkdirAll(buried, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(buried, "package.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, p := range discoverProjects(root) {
		if filepath.ToSlash(p) != filepath.ToSlash(root) &&
			containsAny(filepath.ToSlash(p), "node_modules/somepkg") {
			t.Errorf("walked into node_modules: %s", p)
		}
	}
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if len(sub) > 0 && len(s) >= len(sub) {
			for i := 0; i+len(sub) <= len(s); i++ {
				if s[i:i+len(sub)] == sub {
					return true
				}
			}
		}
	}
	return false
}
