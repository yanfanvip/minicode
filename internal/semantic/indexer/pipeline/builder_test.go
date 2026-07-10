package pipeline

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	"github.com/prasenjeet-symon/minicode/internal/db"
	semindex "github.com/prasenjeet-symon/minicode/internal/semantic/index"
)

func TestPipeline_RunSmallGoModule(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(dir, ".minicode", "test.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	database, err := db.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	idx := semindex.NewStore(database)
	leg := callgraph.NewStore(database)
	p := NewPipeline(idx, leg)
	p.Workers = 2
	p.BatchSize = 10

	res, err := p.Run(context.Background(), dir, true)
	if err != nil {
		t.Fatal(err)
	}
	if res.SymbolsWritten == 0 {
		t.Fatal("expected symbols written")
	}
}

func TestPipeline_SyncFile(t *testing.T) {
	dir := t.TempDir()
	mainPath := filepath.Join(dir, "main.go")
	if err := os.WriteFile(mainPath, []byte("package main\n\nfunc Alpha() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(dir, ".minicode", "test.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	database, err := db.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	idx := semindex.NewStore(database)
	leg := callgraph.NewStore(database)
	p := NewPipeline(idx, leg)

	if _, err := p.Run(context.Background(), dir, true); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mainPath, []byte("package main\n\nfunc Beta() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := p.SyncFile(context.Background(), dir, "main.go"); err != nil {
		t.Fatal(err)
	}
	hits, err := idx.SearchSymbols(semindex.SearchFilter{Directory: dir, Text: "Beta", Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) == 0 {
		t.Fatal("expected Beta after sync")
	}
}

func TestPipeline_RunManyFilesNoDeadlock(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 40; i++ {
		name := filepath.Join(dir, fmt.Sprintf("f%d.go", i))
		if err := os.WriteFile(name, []byte(fmt.Sprintf("package main\nfunc F%d() {}\n", i)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	dbPath := filepath.Join(dir, ".minicode", "test.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	database, err := db.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	idx := semindex.NewStore(database)
	leg := callgraph.NewStore(database)
	p := NewPipeline(idx, leg)
	p.Workers = 8
	p.BatchSize = 100

	done := make(chan error, 1)
	go func() { _, err := p.Run(context.Background(), dir, true); done <- err }()

	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("pipeline deadlocked with many files")
	}
}

func BenchmarkPipeline_ExtractOnly(b *testing.B) {
	dir := b.TempDir()
	for i := 0; i < 20; i++ {
		name := filepath.Join(dir, fmt.Sprintf("f%d.go", i))
		_ = os.WriteFile(name, []byte(fmt.Sprintf("package main\nfunc F%d() {}\n", i)), 0o644)
	}
	dbPath := filepath.Join(dir, ".minicode", "bench.db")
	_ = os.MkdirAll(filepath.Dir(dbPath), 0o755)
	database, err := db.Open(dbPath)
	if err != nil {
		b.Fatal(err)
	}
	defer database.Close()
	p := NewPipeline(semindex.NewStore(database), callgraph.NewStore(database))
	p.Workers = 4
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = p.Run(context.Background(), dir, true)
	}
}
