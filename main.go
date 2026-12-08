package main

import (
	"os"
	"runtime/debug"

	"github.com/prasenjeet-symon/minicode/internal/cli"
	"github.com/prasenjeet-symon/minicode/internal/envutil"
)

// version is set via -ldflags "-X main.version=..." at build time.
var version = "dev"

func main() {
	// fnOS 等通过 CGI 启动时不传 LANG/LC_*，进程落到 POSIX locale，导致
	// 终端控制台与工具命令里的中文乱码、命令无法正确执行。启动时统一兜底
	// 到 UTF-8 locale，子进程（PTY shell / bash 工具 / MCP server）继承。
	envutil.EnsureUTF8Locale()

	// Tune GC for lower memory peak. Respect user-set GOGC / GOMEMLIMIT
	// environment variables so that operators can override when needed.
	//
	// Default GOGC=50 triggers GC more frequently at the cost of CPU, but
	// keeps the RSS footprint low during heavy indexing. Default
	// GOMEMLIMIT=4 GiB prevents OOM kills on machines with tight memory.
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(50)
	}
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(4 << 30) // 4 GiB
	}

	cli.SetVersion(version)
	if err := cli.Execute(); err != nil {
		os.Exit(1)
	}
}
