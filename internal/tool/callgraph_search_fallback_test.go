package tool

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	"github.com/prasenjeet-symon/minicode/internal/db"
)

func newSearchTestStore(t *testing.T) *callgraph.Store {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "cg.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return callgraph.NewStore(database)
}

func seedSearchNode(t *testing.T, store *callgraph.Store, dir, symbol string) {
	t.Helper()
	if _, err := store.UpsertNode(callgraph.CallNode{
		Directory: dir, Package: "pkg", Symbol: symbol,
		FilePath: symbol + ".go", Line: 1, Kind: callgraph.KindFunction,
	}); err != nil {
		t.Fatal(err)
	}
}

// 自然语言/多词查询整句落空时，应按实词片段降维重试并命中。
func TestCallgraphSearchFallsBackToWordCandidates(t *testing.T) {
	store := newSearchTestStore(t)
	seedSearchNode(t, store, "/ws", "runSemanticBuild")
	tg := CallGraphTool{Store: store}

	res, err := tg.Execute(context.Background(),
		[]byte(`{"action":"search","directory":"/ws","query":"semantic Build"}`), Context{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.Output, "未找到") {
		t.Fatalf("expected fallback hit, got: %s", res.Output)
	}
	if !strings.Contains(res.Title, "按符号片段") {
		t.Fatalf("expected fallback notice in title, got: %q", res.Title)
	}
}

// 落空文案必须给出路（换片段 / sync_changed / 手动构建 / grep 回退）。
func TestCallgraphSearchMissOffersNextSteps(t *testing.T) {
	store := newSearchTestStore(t)
	tg := CallGraphTool{Store: store}

	res, err := tg.Execute(context.Background(),
		[]byte(`{"action":"search","directory":"/ws","query":"totally-absent-xyzq"}`), Context{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"未找到", "sync_changed", "手动构建", "grep"} {
		if !strings.Contains(res.Output, want) {
			t.Fatalf("miss output missing %q: %s", want, res.Output)
		}
	}
}

func TestQueryCandidates(t *testing.T) {
	got := queryCandidates("Builder Run semantic Build")
	want := map[string]bool{"semantic": true, "Builder": true, "Build": true}
	if len(got) != len(want) {
		t.Fatalf("candidates = %v, want keys %v", got, want)
	}
	for _, w := range got {
		if !want[w] {
			t.Fatalf("unexpected candidate %q in %v", w, got)
		}
	}
	// 过短词与纯数字应被过滤。
	for _, w := range queryCandidates("run a to 12345") {
		if w == "a" || w == "to" {
			t.Fatalf("stopword leaked: %v", queryCandidates("run a to 12345"))
		}
	}
}
