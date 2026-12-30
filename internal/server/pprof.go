package server

import (
	"log/slog"
	"net/http"
	"net/http/pprof"
	"os"
	"strings"
	"time"
)

// startPprofIfEnabled 启动可选的 Go pprof 诊断端点，用于内存/CPU 占用分析。
// 默认关闭：仅当环境变量 MINICODE_PPROF 非 0 时才监听——
//   - "1"（或其他不含 ":" 的非零值）→ 默认绑定 127.0.0.1:6060；
//   - 形如 "127.0.0.1:6060" → 按给定地址监听；
//   - "" / "0" → 关闭。
// 端点暴露运行时内部状态，应绑定回环地址，不要对局域网开放。
func startPprofIfEnabled() {
	addr := strings.TrimSpace(os.Getenv("MINICODE_PPROF"))
	if addr == "" || addr == "0" {
		return
	}
	if !strings.Contains(addr, ":") {
		addr = "127.0.0.1:6060"
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	srv := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		slog.Info("pprof 诊断端点已启动", "addr", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Warn("pprof 诊断端点启动失败", "addr", addr, "err", err)
		}
	}()
}
