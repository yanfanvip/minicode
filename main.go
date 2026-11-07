package main

import (
	"os"
	"runtime/debug"

	"github.com/prasenjeet-symon/minicode/internal/cli"
)

// version is set via -ldflags "-X main.version=..." at build time.
var version = "dev"

func main() {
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
