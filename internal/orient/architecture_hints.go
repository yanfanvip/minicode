package orient

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/paths"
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

// SubdirLine discloses the depth-1 subdirectory layout of workDir, so agents
// know relative read/grep paths must carry the subdirectory prefix when the
// code lives one level below the workspace root (multi-repo workspaces).
func SubdirLine(workDir string) string {
	dirs := paths.TopLevelDirs(workDir, 8)
	if len(dirs) == 0 {
		return ""
	}
	return fmt.Sprintf("- 一级子目录: %s\n- 相对路径（read/grep/edit 等）需带子目录前缀，如 %s某个文件；也可用绝对路径",
		strings.Join(dirs, " "), dirs[0])
}
