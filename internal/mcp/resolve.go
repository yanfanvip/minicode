package mcp

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// ResolveCommand resolves a command to an executable path.
// Supports absolute paths, relative paths with separators, and PATH lookup.
func ResolveCommand(command string) (string, error) {
	command = strings.TrimSpace(command)
	if command == "" {
		return "", fmt.Errorf("command is empty")
	}

	// Absolute or explicit relative path (contains separator).
	if filepath.IsAbs(command) || strings.ContainsAny(command, `/\`) {
		path := command
		if !filepath.IsAbs(path) {
			cwd, err := os.Getwd()
			if err != nil {
				return "", fmt.Errorf("resolve relative command: %w", err)
			}
			path = filepath.Join(cwd, path)
		}
		path = filepath.Clean(path)
		if runtime.GOOS == "windows" && !strings.HasSuffix(strings.ToLower(path), ".exe") {
			if _, err := os.Stat(path + ".exe"); err == nil {
				path += ".exe"
			}
		}
		if st, err := os.Stat(path); err != nil {
			return "", fmt.Errorf("executable not found at %q: %w\n提示：请填写完整路径，例如 C:\\\\tools\\\\ogden.exe 或使用 npx", path, err)
		} else if st.IsDir() {
			return "", fmt.Errorf("%q is a directory, not an executable", path)
		}
		return path, nil
	}

	look := command
	if runtime.GOOS == "windows" && !strings.HasSuffix(strings.ToLower(look), ".exe") {
		if p, err := exec.LookPath(look + ".exe"); err == nil {
			return p, nil
		}
		if p, err := exec.LookPath(look + ".cmd"); err == nil {
			return p, nil
		}
	}
	if p, err := exec.LookPath(look); err == nil {
		return p, nil
	}

	hint := "请安装该命令并加入 PATH，或在 mcp.json 中使用完整路径"
	if runtime.GOOS == "windows" {
		hint = "请安装该命令并加入 PATH，或在 .minicode/mcp.json 中使用完整路径（如 C:\\\\tools\\\\server.exe）；也可使用 npx -y @package/name"
	}
	return "", fmt.Errorf("executable %q not found in PATH (%s)", command, hint)
}

// PrepareServerConfig resolves the command path and applies platform-specific launch wrappers.
func PrepareServerConfig(cfg ServerConfig) (ServerConfig, error) {
	if cfg.IsRemote() {
		out := cfg
		if out.Transport == "" {
			out.Transport = TransportAuto
		}
		return out, nil
	}

	cfg = normalizeImportedConfig(cfg)

	if wrapped, ok, err := wrapNpxIfNeeded(cfg); err != nil {
		return ServerConfig{}, err
	} else if ok {
		return wrapped, nil
	}

	resolved, err := ResolveCommand(cfg.Command)
	if err != nil {
		return ServerConfig{}, err
	}
	out := cfg
	if out.Transport == "" {
		out.Transport = TransportStdio
	}
	out.Command = resolved
	return out, nil
}

func isNpxCommand(command string) bool {
	base := strings.ToLower(strings.TrimSpace(filepath.Base(command)))
	return base == "npx" || base == "npx.cmd" || base == "npx.exe"
}

func alreadyCmdWrapped(cfg ServerConfig) bool {
	if runtime.GOOS != "windows" {
		return false
	}
	base := strings.ToLower(strings.TrimSpace(filepath.Base(cfg.Command)))
	if base != "cmd.exe" && base != "cmd" {
		return false
	}
	return len(cfg.Args) > 0 && strings.EqualFold(strings.TrimSpace(cfg.Args[0]), "/c")
}
