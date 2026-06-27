package callgraph

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExtractPythonSnippet(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "app.py")
	src := []byte(`
import os

def greet(name):
    return os.path.join("hi", name)

class App:
    def run(self):
        greet("world")
`)
	if err := os.WriteFile(path, src, 0o644); err != nil {
		t.Fatal(err)
	}

	fs, err := ExtractFile(path, root)
	if err != nil {
		t.Fatal(err)
	}
	assertHasDef(t, fs.Defs, "greet")
	assertHasDef(t, fs.Defs, "App")
	if len(fs.Refs) == 0 {
		t.Error("expected call references")
	}
}

func TestExtractTypeScriptSnippet(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "util.ts")
	src := []byte(`
import { readFile } from "fs";

export function load(path: string): string {
  return readFile(path);
}

export class Loader {
  run() {
    load("x");
  }
}
`)
	if err := os.WriteFile(path, src, 0o644); err != nil {
		t.Fatal(err)
	}

	fs, err := ExtractFile(path, root)
	if err != nil {
		t.Fatal(err)
	}
	assertHasDef(t, fs.Defs, "load")
	assertHasDef(t, fs.Defs, "Loader")
}

func TestSyncFileIfSourceSkipsNonSource(t *testing.T) {
	store := NewStore(openTestDB(t))
	dir := t.TempDir()
	if err := SyncFileIfSource(store, dir, "readme.md"); err != nil {
		t.Fatal(err)
	}
}

func assertHasDef(t *testing.T, defs []symbolDef, name string) {
	t.Helper()
	for _, d := range defs {
		if d.Symbol == name {
			return
		}
	}
	t.Fatalf("missing symbol %q", name)
}
