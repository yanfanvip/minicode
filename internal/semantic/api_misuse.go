package semantic

import (
	"context"
	"fmt"
	"strings"

	semindex "github.com/prasenjeet-symon/minicode/internal/semantic/index"
)

// API misuse detection.
//
// This analysis looks for common patterns where well-known APIs are called
// incorrectly or unsafely. It works by examining call relationships and
// symbol properties from the semantic index, without type information.

// APIMisuseFinding is one detected API misuse pattern.
type APIMisuseFinding struct {
	Rule     string    `json:"rule"`
	Severity string    `json:"severity"`
	Title    string    `json:"title"`
	Caller   SymbolHit `json:"caller"`
	Callee   SymbolHit `json:"callee"`
	FilePath string    `json:"filePath"`
	Line     int       `json:"line"`
	Why      string    `json:"why"`
	Caveats  []string  `json:"caveats,omitempty"`
}

// APIMisuseResult is the full report.
type APIMisuseResult struct {
	Findings     []APIMisuseFinding `json:"findings"`
	FilesChecked int                `json:"filesChecked"`
	Limitations  []string           `json:"limitations"`
	Truncated    bool               `json:"truncated,omitempty"`
}

var apiMisuseLimitations = []string{
	"仅检测基于函数名的已知误用模式，无法进行类型推断",
	"误报可能来自：命名相似但用途不同的函数、测试代码中的故意使用",
	"依赖于语义索引的覆盖率，未索引的文件不参与检测",
}

// APIMisusePatterns defines the patterns to detect.
type APIMisusePattern struct {
	Rule     string
	Severity string
	Title    string
	Why      string
	// CalleeMatch is a regex matched against callee qualified_name or name.
	CalleeMatch func(name, qualifiedName string) bool
	// CallerCheck optionally validates the caller context.
	CallerCheck func(caller semindex.SymbolRecord) bool
}

var apiMisusePatterns = []APIMisusePattern{
	{
		Rule:     "error-return-ignored",
		Severity: "medium",
		Title:    "函数返回错误但调用方未检查",
		Why:      "忽略错误返回值可能导致程序在异常状态下继续运行；应检查并处理 error/err 返回值",
		CalleeMatch: func(name, qn string) bool {
			// Common Go functions that return errors
			for _, prefix := range []string{
				"os.", "io.", "fmt.", "net.", "http.",
				"json.", "sql.", "exec.",
			} {
				if strings.HasPrefix(qn, prefix) || strings.HasPrefix(name, prefix) {
					return true
				}
			}
			// Functions whose names end with "f" (fmt.Fprintf etc.) typically return errors
			return false
		},
	},
	{
		Rule:     "sql-open-no-close",
		Severity: "medium",
		Title:    "数据库连接/语句可能未关闭",
		Why:      "sql.Open、db.Prepare 等返回的资源需要 Close()，未关闭会导致连接泄漏",
		CalleeMatch: func(name, qn string) bool {
			lower := strings.ToLower(name)
			return strings.Contains(lower, "open") && strings.Contains(lower, "sql")
		},
	},
	{
		Rule:     "http-body-not-closed",
		Severity: "medium",
		Title:    "HTTP Response.Body 可能未关闭",
		Why:      "http.Get/Do 返回的 Response.Body 必须关闭，否则底层 TCP 连接无法复用，导致连接泄漏",
		CalleeMatch: func(name, qn string) bool {
			lower := strings.ToLower(name)
			return (strings.Contains(lower, "http") || strings.Contains(lower, "client")) &&
				strings.Contains(lower, "do") || strings.Contains(lower, "get") || strings.Contains(lower, "post")
		},
	},
	{
		Rule:     "context-without-cancel",
		Severity: "low",
		Title:    "context.Background() 在可取消上下文场景中使用",
		Why:      "长时间运行的操作应使用 context.WithCancel/WithTimeout 以便超时取消；直接使用 Background 无法取消",
		CalleeMatch: func(name, qn string) bool {
			return name == "Background" && strings.Contains(qn, "context")
		},
	},
	{
		Rule:     "mutex-uncopied-value",
		Severity: "high",
		Title:    "sync.Mutex 可能被值复制",
		Why:      "sync.Mutex 包含内部状态，值复制后两个副本各自维护锁，失去互斥保护；应始终通过指针传递",
		CalleeMatch: func(name, qn string) bool {
			return strings.Contains(qn, "sync.Mutex") || strings.Contains(name, "Mutex")
		},
	},
	{
		Rule:     "goroutine-no-sync",
		Severity: "low",
		Title:    "启动 goroutine 的函数可能缺少同步退出机制",
		Why:      "无 WaitGroup/channel/context 取消的 goroutine 在程序退出时可能丢失工作",
		CalleeMatch: func(name, qn string) bool {
			return strings.Contains(strings.ToLower(name), "go func") ||
				name == "Go"
		},
	},
}

// APIMisuse scans the semantic index for API misuse patterns.
func (e *Engine) APIMisuse(ctx context.Context, directory string, limit int) (*APIMisuseResult, error) {
	if e.Index == nil {
		return nil, fmt.Errorf("semantic index unavailable")
	}
	if limit <= 0 {
		limit = 50
	}

	res := &APIMisuseResult{Limitations: apiMisuseLimitations}

	// Scan all function/method calls in the directory
	for _, pattern := range apiMisusePatterns {
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		e.scanAPIMisusePattern(ctx, directory, pattern, res, limit)
		if len(res.Findings) >= limit {
			res.Truncated = true
			break
		}
	}

	return res, nil
}

func (e *Engine) scanAPIMisusePattern(ctx context.Context, directory string, pattern APIMisusePattern, res *APIMisuseResult, limit int) {
	// Search for symbols matching the callee pattern
	hits, err := e.Index.SearchSymbols(semindex.SearchFilter{
		Directory: directory,
		Kind:      "function",
		Limit:     20,
	})
	if err != nil {
		return
	}

	// Also search methods
	methodHits, err := e.Index.SearchSymbols(semindex.SearchFilter{
		Directory: directory,
		Kind:      "method",
		Limit:     20,
	})
	if err == nil {
		hits = append(hits, methodHits...)
	}

	for _, callee := range hits {
		if ctx.Err() != nil {
			return
		}
		if !pattern.CalleeMatch(callee.Name, callee.QualifiedName) {
			continue
		}

		// Find callers of this symbol
		calls, _, err := e.Index.CallersOf(callee.ID, 10)
		if err != nil || len(calls) == 0 {
			continue
		}

		for _, call := range calls {
			if len(res.Findings) >= limit {
				res.Truncated = true
				return
			}
			caller, err := e.Index.GetSymbol(call.CallerSymbolID)
			if err != nil || caller == nil {
				continue
			}
			if pattern.CallerCheck != nil && !pattern.CallerCheck(*caller) {
				continue
			}

			// Skip test files
			if strings.Contains(caller.FilePath, "_test.go") || strings.Contains(caller.FilePath, ".test.") {
				continue
			}

			res.Findings = append(res.Findings, APIMisuseFinding{
				Rule:     pattern.Rule,
				Severity: pattern.Severity,
				Title:    pattern.Title,
				Caller:   recordToHit(*caller),
				Callee:   recordToHit(callee),
				FilePath: call.FilePath,
				Line:     call.Line,
				Why:      pattern.Why,
			})
		}
	}
}
