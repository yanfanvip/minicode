package main

import (
	"os"

	"github.com/prasenjeet-symon/minicode/internal/cli"
)

// version is set via -ldflags "-X main.version=..." at build time.
var version = "dev"

func main() {
	cli.SetVersion(version)
	if err := cli.Execute(); err != nil {
		os.Exit(1)
	}
}