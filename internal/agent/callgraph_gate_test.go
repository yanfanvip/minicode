package agent

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	"github.com/prasenjeet-symon/minicode/internal/db"
)

func newGateStore(t *testing.T) *callgraph.Store {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "cg.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return callgraph.NewStore(database)
}

// 索引未手动构建（两个索引家族都无符号）→ callgraph 工具不启用；
// 有任一索引或依赖缺失/统计出错 → 保持启用（fail-open）。
func TestCallGraphIndexBuilt(t *testing.T) {
	dir := "/ws"

	// 依赖缺失（测试桩/未接入索引的部署）→ 不拦。
	if !(&LoopRunner{}).callGraphIndexBuilt(context.Background(), dir) {
		t.Fatal("expected fail-open when no index dependency is wired")
	}

	// 空索引（未手动构建）→ 不启用。
	empty := LoopRunner{CallgraphStoreFor: func(string) *callgraph.Store { return newGateStore(t) }}
	if empty.callGraphIndexBuilt(context.Background(), dir) {
		t.Fatal("expected disabled while index is empty")
	}

	// 手动构建过（legacy 图有节点）→ 启用。
	builtStore := newGateStore(t)
	if _, err := builtStore.UpsertNode(callgraph.CallNode{
		Directory: dir, Package: "pkg", Symbol: "Build", FilePath: "b.go", Line: 1,
		Kind: callgraph.KindFunction,
	}); err != nil {
		t.Fatal(err)
	}
	built := LoopRunner{CallgraphStoreFor: func(string) *callgraph.Store { return builtStore }}
	if !built.callGraphIndexBuilt(context.Background(), dir) {
		t.Fatal("expected enabled after index build")
	}

	// 空目录 → 不启用。
	if (&LoopRunner{}).callGraphIndexBuilt(context.Background(), "") {
		t.Fatal("expected disabled for empty dir")
	}
}
