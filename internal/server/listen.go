package server

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
)

// ListenType determines how the HTTP server accepts connections.
type ListenType string

const (
	ListenTCP    ListenType = "tcp"
	ListenSocket ListenType = "sockets"
)

func normalizeListenType(raw string) ListenType {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "sockets", "socket", "unix":
		return ListenSocket
	default:
		return ListenTCP
	}
}

func normalizeWebRoot(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if !strings.HasPrefix(raw, "/") {
		raw = "/" + raw
	}
	return strings.TrimRight(raw, "/")
}

func listenUnixSocket(path string) (net.Listener, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create socket dir: %w", err)
	}

	if _, err := os.Stat(path); err == nil {
		if err := os.Remove(path); err != nil {
			return nil, fmt.Errorf("remove stale socket: %w", err)
		}
	}

	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, fmt.Errorf("listen unix socket: %w", err)
	}

	// Best-effort; ignored on platforms without unix socket permissions.
	_ = os.Chmod(path, 0o600)
	return ln, nil
}
