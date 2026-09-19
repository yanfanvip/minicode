package main

import (
	"os"
	"runtime/debug"

	"github.com/prasenjeet-symon/minicode/internal/cli"
)

// version is set via -ldflags "-X main.version=..." at build time.
var version = "dev"

func main() {
	// RT-1: Set GOGC to 100 (default) but ensure it's applied. A lower value
	// like 50 would trigger GC more frequently at the cost of CPU.
	// RT-2: Set GOMEMLIMIT to 4 GiB to prevent OOM kills. This tells the Go
	// runtime to be more aggressive about GC when approaching the limit.
	debug.SetGCPercent(100)
	debug.SetMemoryLimit(4 << 30) // 4 GiB

	cli.SetVersion(version)
	if err := cli.Execute(); err != nil {
		os.Exit(1)
	}
}