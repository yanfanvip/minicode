package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	"github.com/prasenjeet-symon/minicode/internal/db"
)

func setupCallGraphLegacyStore(t *testing.T) *callgraph.Store {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "callgraph.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return callgraph.NewStore(database)
}

func nodesBatchArgs(dir string, count int) json.RawMessage {
	var nodes []string
	for i := 0; i < count; i++ {
		nodes = append(nodes, fmt.Sprintf(`{"package":"pkg","symbol":"Sym%d","filePath":"f.go","line":%d,"kind":"function","doc":"d"}`, i, i+1))
	}
	args := fmt.Sprintf(`{"action":"add_nodes_batch","directory":%q,"nodes":[%s]}`, dir, strings.Join(nodes, ","))
	return json.RawMessage(args)
}

// add_nodes_batch writes each node with its own UpsertNode call, so an
// unbounded array means an unbounded number of individual writes per tool
// call. Sibling read actions (search/lookup clamp limit to 100, reachable
// clamps max_depth to 10) all cap their size — this proves add_nodes_batch
// now rejects an oversized batch instead of silently accepting it.
func TestCallGraphTool_AddNodesBatch_RejectsOversizedBatch(t *testing.T) {
	store := setupCallGraphLegacyStore(t)
	tool := CallGraphTool{Store: store}
	dir := t.TempDir()

	res, err := tool.Execute(context.Background(), nodesBatchArgs(dir, maxCallGraphBatchSize+1), Context{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Output, "最多") {
		t.Fatalf("expected a batch-too-large message, got: %q", res.Output)
	}

	nodes, err := store.ListNodesByDirectory(dir, "pkg", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 0 {
		t.Fatalf("oversized batch must not write any nodes, wrote %d", len(nodes))
	}
}

func TestCallGraphTool_AddNodesBatch_AcceptsBatchAtLimit(t *testing.T) {
	store := setupCallGraphLegacyStore(t)
	tool := CallGraphTool{Store: store}
	dir := t.TempDir()

	res, err := tool.Execute(context.Background(), nodesBatchArgs(dir, maxCallGraphBatchSize), Context{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.Output, "最多") {
		t.Fatalf("a batch at exactly the limit should not be rejected, got: %q", res.Output)
	}

	nodes, err := store.ListNodesByDirectory(dir, "pkg", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != maxCallGraphBatchSize {
		t.Fatalf("got %d nodes written, want %d", len(nodes), maxCallGraphBatchSize)
	}
}
