package orient

import (
	"os"
	"path/filepath"
	"strings"
)

// architectureModuleHints parses documents/ARCHITECTURE.md layer table for compact L0 hints.
func architectureModuleHints(workDir string, max int) []string {
	if workDir == "" || max <= 0 {
		return nil
	}
	path := filepath.Join(workDir, "documents", "ARCHITECTURE.md")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var hints []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "| `") {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) < 4 {
			continue
		}
		dir := strings.Trim(strings.TrimSpace(parts[1]), "`")
		if dir == "" || dir == "目录" {
			continue
		}
		duty := strings.TrimSpace(parts[2])
		if len(duty) > 20 {
			duty = duty[:20] + "..."
		}
		short := moduleShortName(dir)
		hints = append(hints, short+"→"+dir)
		if len(hints) >= max {
			break
		}
	}
	return hints
}

func moduleShortName(dir string) string {
	dir = strings.TrimSuffix(filepath.ToSlash(dir), "/")
	if i := strings.LastIndex(dir, "/"); i >= 0 {
		return dir[i+1:]
	}
	return dir
}
