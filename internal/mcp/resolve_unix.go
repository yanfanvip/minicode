//go:build !windows

package mcp

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func wrapNpxIfNeeded(cfg ServerConfig) (ServerConfig, bool, error) {
	if alreadyShellWrapped(cfg) || !usesNPX(cfg) {
		return cfg, false, nil
	}
	shell := unixUserShell()
	resolved, err := ResolveCommand(shell)
	if err != nil {
		return ServerConfig{}, false, err
	}
	line := joinCommandLine(cfg.Command, cfg.Args)
	script := unixLoginScript(shell, line)
	return ServerConfig{
		Transport: TransportStdio,
		Command:   resolved,
		Args:      []string{unixShellFlag(shell), script},
		Env:       append([]string(nil), cfg.Env...),
	}, true, nil
}

func normalizeImportedConfig(cfg ServerConfig) ServerConfig {
	if cfg.IsRemote() {
		return cfg
	}
	base := strings.ToLower(filepath.Base(strings.TrimSpace(cfg.Command)))
	// Windows-style "cmd /c npx ..." saved on Linux — unwrap inner command.
	if (base == "cmd" || base == "cmd.exe") && len(cfg.Args) > 0 && strings.EqualFold(strings.TrimSpace(cfg.Args[0]), "/c") {
		if len(cfg.Args) > 1 {
			cfg.Command = strings.TrimSpace(cfg.Args[1])
			cfg.Args = append([]string(nil), cfg.Args[2:]...)
		}
	}
	return cfg
}

func unixUserShell() string {
	if shell := strings.TrimSpace(os.Getenv("SHELL")); shell != "" {
		return shell
	}
	if _, err := os.Stat("/bin/bash"); err == nil {
		return "/bin/bash"
	}
	return "/bin/sh"
}

func unixShellFlag(shell string) string {
	switch filepath.Base(shell) {
	case "bash", "zsh":
		return "-ic"
	default:
		return "-c"
	}
}

func unixLoginScript(shell, userCmd string) string {
	base := filepath.Base(shell)
	switch base {
	case "bash":
		return fmt.Sprintf(
			"[ -f \"$HOME/.bashrc\" ] && . \"$HOME/.bashrc\" 2>/dev/null; "+
				"[ -f \"$HOME/.nvm/nvm.sh\" ] && . \"$HOME/.nvm/nvm.sh\" 2>/dev/null; %s",
			userCmd,
		)
	case "zsh":
		return fmt.Sprintf(
			"[ -f \"$HOME/.zshrc\" ] && . \"$HOME/.zshrc\" 2>/dev/null; "+
				"[ -f \"$HOME/.nvm/nvm.sh\" ] && . \"$HOME/.nvm/nvm.sh\" 2>/dev/null; %s",
			userCmd,
		)
	default:
		return userCmd
	}
}

func joinCommandLine(command string, args []string) string {
	parts := append([]string{strings.TrimSpace(command)}, args...)
	var b strings.Builder
	for i, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if i > 0 && b.Len() > 0 {
			b.WriteByte(' ')
		}
		if strings.ContainsAny(p, " \t\"'\\$") {
			b.WriteByte('"')
			b.WriteString(strings.ReplaceAll(p, `"`, `\"`))
			b.WriteByte('"')
		} else {
			b.WriteString(p)
		}
	}
	return b.String()
}

func alreadyShellWrapped(cfg ServerConfig) bool {
	base := strings.ToLower(filepath.Base(strings.TrimSpace(cfg.Command)))
	if base != "sh" && base != "bash" && base != "zsh" && base != "dash" {
		return false
	}
	if len(cfg.Args) == 0 {
		return false
	}
	flag := strings.TrimSpace(cfg.Args[0])
	return flag == "-c" || flag == "-ic"
}

func enrichSpawnEnv(env []string) []string {
	seen := map[string]bool{}
	var keys []string
	for _, e := range env {
		if k, _, ok := strings.Cut(e, "="); ok {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	home, _ := os.UserHomeDir()
	candidates := []string{
		"/usr/local/bin",
		"/usr/bin",
		"/bin",
	}
	if home != "" {
		candidates = append(candidates,
			filepath.Join(home, ".local", "bin"),
			filepath.Join(home, ".nvm", "versions", "node"),
		)
		// Best-effort: latest nvm node bin
		if entries, err := os.ReadDir(filepath.Join(home, ".nvm", "versions", "node")); err == nil {
			for i := len(entries) - 1; i >= 0; i-- {
				if entries[i].IsDir() {
					candidates = append(candidates, filepath.Join(home, ".nvm", "versions", "node", entries[i].Name(), "bin"))
					break
				}
			}
		}
	}
	var prepend []string
	for _, dir := range candidates {
		if dir == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, "npx")); err == nil {
			prepend = append(prepend, dir)
		} else if _, err := os.Stat(filepath.Join(dir, "node")); err == nil {
			prepend = append(prepend, dir)
		}
	}
	if len(prepend) == 0 {
		return env
	}
	pathKey := "PATH"
	current := ""
	for _, e := range env {
		if strings.HasPrefix(e, "PATH=") {
			current = strings.TrimPrefix(e, "PATH=")
			break
		}
	}
	merged := strings.Join(append(prepend, strings.Split(current, ":")...), ":")
	// dedupe path segments
	uniq := make([]string, 0, len(strings.Split(merged, ":")))
	used := map[string]bool{}
	for _, seg := range strings.Split(merged, ":") {
		if seg == "" || used[seg] {
			continue
		}
		used[seg] = true
		uniq = append(uniq, seg)
	}
	newPath := "PATH=" + strings.Join(uniq, ":")
	out := make([]string, 0, len(env)+1)
	replaced := false
	for _, e := range env {
		if strings.HasPrefix(e, "PATH=") {
			out = append(out, newPath)
			replaced = true
		} else {
			out = append(out, e)
		}
	}
	if !replaced {
		out = append(out, newPath)
	}
	_ = seen
	_ = keys
	return out
}
