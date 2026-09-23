package browser

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/websearch"
)

const (
	daemonStartupTimeout = 20 * time.Second
	daemonHealthPoll     = 200 * time.Millisecond
)

// daemon is a running CDP server this package can create targets (tabs)
// against — either one this package spawned itself (lightpanda serve) or an
// externally managed one (MINICODE_LIGHTPANDA_CDP_URL).
type daemon struct {
	cmd     *exec.Cmd     // nil for an externally managed daemon
	baseURL string        // e.g. http://127.0.0.1:41231
	dead    chan struct{} // closed when a self-spawned process exits; nil otherwise
}

var (
	daemonMu     sync.Mutex
	activeDaemon *daemon
)

// ensureDaemon returns a live CDP server, spawning `lightpanda serve` on
// first use and reusing it for the process's lifetime (starting a fresh
// browser per tool call would be far too slow). If it has previously died,
// a replacement is spawned. MINICODE_LIGHTPANDA_CDP_URL, when set, skips
// spawning entirely and connects to an already-running CDP server instead
// (lightpanda serve started manually, or even a real Chrome/Chromium with
// --remote-debugging-port — anything CDP-compatible) — this is the escape
// hatch if the default `lightpanda serve` invocation this package assumes
// doesn't match the installed lightpanda version's actual CLI.
func ensureDaemon(ctx context.Context) (*daemon, error) {
	if base := strings.TrimSpace(os.Getenv("MINICODE_LIGHTPANDA_CDP_URL")); base != "" {
		base = strings.TrimRight(base, "/")
		if err := waitForCDPHTTP(ctx, base); err != nil {
			return nil, fmt.Errorf("MINICODE_LIGHTPANDA_CDP_URL=%s not reachable: %w", base, err)
		}
		return &daemon{baseURL: base}, nil
	}

	daemonMu.Lock()
	defer daemonMu.Unlock()
	if activeDaemon != nil {
		select {
		case <-activeDaemon.dead:
			slog.Warn("browser: lightpanda serve process died, restarting")
			activeDaemon = nil
		default:
			return activeDaemon, nil
		}
	}

	d, err := spawnDaemon(ctx)
	if err != nil {
		return nil, err
	}
	activeDaemon = d
	return d, nil
}

func spawnDaemon(ctx context.Context) (*daemon, error) {
	bin, ok := websearch.ResolveLightpandaBinary(ctx)
	if !ok {
		return nil, fmt.Errorf(
			"lightpanda is unavailable on this platform/environment — screenshot and JS-rendered " +
				"extraction need its CDP server; set MINICODE_LIGHTPANDA_CDP_URL to point at an " +
				"already-running CDP endpoint (lightpanda serve, or any CDP-compatible browser), " +
				"or MINICODE_LIGHTPANDA_PATH to a lightpanda binary")
	}

	port, err := freePort()
	if err != nil {
		return nil, fmt.Errorf("find free port for lightpanda cdp server: %w", err)
	}
	host := "127.0.0.1"

	// Intentionally NOT exec.CommandContext(ctx, ...): this process must
	// outlive the tool call that triggers its startup and be reused across
	// the whole minicode process's lifetime. Shutdown() kills it explicitly.
	cmd := exec.Command(bin, serveArgs(host, port)...)
	cmd.Env = append(os.Environ(), "LIGHTPANDA_DISABLE_TELEMETRY=true")
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, fmt.Errorf("pipe lightpanda serve stderr: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start lightpanda serve: %w", err)
	}
	go drainToLog(stderr)

	d := &daemon{
		cmd:     cmd,
		baseURL: fmt.Sprintf("http://%s:%d", host, port),
		dead:    make(chan struct{}),
	}
	go func() {
		_ = cmd.Wait()
		close(d.dead)
	}()

	startCtx, cancel := context.WithTimeout(ctx, daemonStartupTimeout)
	defer cancel()
	if err := waitForCDPHTTP(startCtx, d.baseURL); err != nil {
		_ = cmd.Process.Kill()
		return nil, fmt.Errorf("lightpanda serve did not become ready on %s: %w", d.baseURL, err)
	}
	slog.Debug("browser: lightpanda cdp server ready", "url", d.baseURL)
	return d, nil
}

// serveArgs builds the `lightpanda serve` invocation. Overridable via
// MINICODE_LIGHTPANDA_SERVE_ARGS (space-separated, host/port are always
// appended) in case an installed lightpanda version's serve subcommand or
// flag names differ from what this default assumes.
func serveArgs(host string, port int) []string {
	base := []string{"serve"}
	if raw := strings.TrimSpace(os.Getenv("MINICODE_LIGHTPANDA_SERVE_ARGS")); raw != "" {
		base = strings.Fields(raw)
	}
	return append(base, "--host", host, "--port", strconv.Itoa(port))
}

func waitForCDPHTTP(ctx context.Context, baseURL string) error {
	client := &http.Client{Timeout: 2 * time.Second}
	ticker := time.NewTicker(daemonHealthPoll)
	defer ticker.Stop()
	for {
		if probeCDPHTTP(ctx, client, baseURL) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func probeCDPHTTP(ctx context.Context, client *http.Client, baseURL string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/json/version", nil)
	if err != nil {
		return false
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

func drainToLog(r io.Reader) {
	buf := make([]byte, 4096)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			slog.Debug("lightpanda serve", "stderr", strings.TrimSpace(string(buf[:n])))
		}
		if err != nil {
			return
		}
	}
}

// Shutdown stops a self-spawned lightpanda serve process, if one is
// running. Safe to call even if none was ever started. It does not affect
// an externally managed MINICODE_LIGHTPANDA_CDP_URL server.
func Shutdown() {
	daemonMu.Lock()
	d := activeDaemon
	activeDaemon = nil
	daemonMu.Unlock()
	if d == nil || d.cmd == nil || d.cmd.Process == nil {
		return
	}
	_ = d.cmd.Process.Kill()
}
