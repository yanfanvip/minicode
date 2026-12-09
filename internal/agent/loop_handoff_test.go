package agent

// 端到端 loop 测试共享的 handoff 摘要同步工具。
//
// RunLoop 对 task 类型会话（含 "build"）在 defer 里调用
// scheduleHandoffSummary —— 一个 context.WithoutCancel 的后台 goroutine，
// 它会读写同一个临时库（Get/GetMessages/SetHandoffSummary）并可能追加一次
// 摘要 StreamChat 调用。测试若不等它结束就进入 t.Cleanup（Close →
// TempDir RemoveAll），该 goroutine 的写入会与 RemoveAll 竞态，偶发
// "testing.go TempDir RemoveAll: directory not empty"；它消耗 mock 的
// round/calls 计数还会让调用次数断言随机失败。
//
// 因此所有驱动 build 会话 RunLoop 的 e2e 测试必须：
//  1. RunLoop 返回后立刻 waitHandoffDone（在一切 DB/断言之前）；
//  2. mock 的 StreamChat 里用 isSummaryRequest 分流摘要请求，不计入
//     主流程 round/calls。

import (
	"strings"
	"testing"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/provider"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

// waitHandoffDone 等待该会话的后台 handoff 摘要 goroutine 结束（最多 10s）。
// handoffInFlight 在 go func 之前同步 LoadOrStore，所以 RunLoop 返回后该
// 条目必然已存在或已快速完成，轮询不会漏等。
func waitHandoffDone(t *testing.T, sessionID session.SessionID) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		_, inflight := handoffInFlight.Load(sessionID)
		if !inflight {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("handoff summary goroutine for %s still running after 10s", sessionID)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// isSummaryRequest 判定一次 StreamChat 是否来自后台摘要器（会话衔接摘要 /
// 上下文压缩摘要）而非主循环。请求的 BaseSystem 带有专属措辞，主循环请求
// 不会命中。思考要点摘要（"技术思考摘要生成器"）刻意不在此分流：它由
// TestSummarizeReasoningUsesOverride 断言必须进入 mock.calls。
func isSummaryRequest(req provider.StreamRequest) bool {
	if strings.Contains(req.BaseSystem, "技术思考摘要生成器") {
		return false
	}
	return strings.Contains(req.BaseSystem, "总结生成器") ||
		strings.Contains(req.BaseSystem, "摘要生成器")
}
