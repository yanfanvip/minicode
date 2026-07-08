//go:build windows

package mcp

import (
	"os"
	"strings"
)

func wrapNpxIfNeeded(cfg ServerConfig) (ServerConfig, bool, error) {
	if alreadyCmdWrapped(cfg) || !usesNPX(cfg) {
		return cfg, false, nil
	}
	if _, err := ResolveCommand(cfg.Command); err != nil {
		return ServerConfig{}, false, err
	}
	comspec := strings.TrimSpace(os.Getenv("COMSPEC"))
	if comspec == "" {
		comspec = "cmd.exe"
	}
	comResolved, err := ResolveCommand(comspec)
	if err != nil {
		return ServerConfig{}, false, err
	}
	args := append([]string{"/c", strings.TrimSpace(cfg.Command)}, cfg.Args...)
	return ServerConfig{
		Transport: TransportStdio,
		Command:   comResolved,
		Args:      args,
		Env:       append([]string(nil), cfg.Env...),
	}, true, nil
}

func normalizeImportedConfig(cfg ServerConfig) ServerConfig {
	return cfg
}

func enrichSpawnEnv(env []string) []string {
	return env
}
