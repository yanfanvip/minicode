package callgraph

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExtractFile_JavaScriptMJS(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "copy-vendor.mjs")
	src := `import fs from "fs";
export function copyVendor() {
  fs.copyFileSync("a", "b");
}
copyVendor();
`
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	fs, err := ExtractFile(path, dir)
	if err != nil {
		t.Fatalf("extract mjs: %v", err)
	}
	if fs == nil {
		t.Fatal("expected file symbols")
	}
	if len(fs.Defs) == 0 {
		t.Fatal("expected at least one definition")
	}
	found := false
	for _, d := range fs.Defs {
		if d.Symbol == "copyVendor" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected copyVendor definition, got %+v", fs.Defs)
	}
}
