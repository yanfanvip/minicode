package main

import (
    "fmt"
    "github.com/prasenjeet-symon/minicode/internal/paths"
)

func main() {
    fmt.Println("GlobalRoot:", paths.GlobalRoot())
    fmt.Println("GlobalConfigDB:", paths.GlobalConfigDB())
}
