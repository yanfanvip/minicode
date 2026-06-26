package main

import (
	"os"

	"github.com/prasenjeet-symon/minicode/internal/cli"
)

func main() {
	if err := cli.Execute(); err != nil {
		os.Exit(1)
	}
}