package websearch

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/paths"
)

const (
	defaultLightpandaWaitMS = 2000
	lightpandaDownloadTO    = 15 * time.Minute
)

var (
	lightpandaOnce    sync.Once
	lightpandaBin     string
	lightpandaUseHTTP bool
	lightpandaInitErr error

	lightpandaHTTPClient = &http.Client{Timeout: lightpandaDownloadTO}
)

func lightpandaWaitMS() int {
	raw := strings.TrimSpace(os.Getenv("MINICODE_LIGHTPANDA_WAIT_MS"))
	if raw == "" {
		return defaultLightpandaWaitMS
	}
	ms, err := strconv.Atoi(raw)
	if err != nil || ms < 0 {
		return defaultLightpandaWaitMS
	}
	return ms
}

// ResolveLightpandaBinary resolves (downloading if needed) the lightpanda
// binary, for callers outside this package that need to invoke lightpanda
// themselves (e.g. internal/browser driving `lightpanda serve` for CDP
// automation) rather than going through fetchWithLightpanda's one-shot
// "fetch --dump markdown" mode. Returns ok=false when lightpanda is
// unavailable on this platform/environment (see ensureLightpanda).
func ResolveLightpandaBinary(ctx context.Context) (bin string, ok bool) {
	b, useHTTP := ensureLightpanda(ctx)
	return b, !useHTTP
}

// ensureLightpanda resolves or downloads the lightpanda binary once per process.
// When unavailable, useHTTP is true and callers should use fetchWithHTTP.
func ensureLightpanda(ctx context.Context) (bin string, useHTTP bool) {
	lightpandaOnce.Do(func() {
		lightpandaBin, lightpandaInitErr = resolveOrDownloadLightpanda(ctx)
		if lightpandaInitErr != nil {
			lightpandaUseHTTP = true
			slog.Warn("websearch: lightpanda unavailable, using HTTP page fetch",
				"err", lightpandaInitErr)
		}
	})
	return lightpandaBin, lightpandaUseHTTP
}

func resolveOrDownloadLightpanda(ctx context.Context) (string, error) {
	if p := strings.TrimSpace(os.Getenv("MINICODE_LIGHTPANDA_PATH")); p != "" {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return filepath.Abs(p)
		}
		slog.Warn("websearch: MINICODE_LIGHTPANDA_PATH not found, trying other sources", "path", p)
	}

	name := "lightpanda"
	if runtime.GOOS == "windows" {
		name = "lightpanda.exe"
	}
	if p, err := exec.LookPath(name); err == nil {
		return filepath.Abs(p)
	}

	cacheDir := paths.LightpandaDir()
	binPath := filepath.Join(cacheDir, name)
	if ok, err := cachedLightpandaOK(binPath); err == nil && ok {
		return binPath, nil
	}

	asset, ok := lightpandaAssetForPlatform()
	if !ok {
		return "", fmt.Errorf("no lightpanda build for %s/%s (Windows: use WSL, set MINICODE_LIGHTPANDA_PATH, or rely on HTTP fallback)", runtime.GOOS, runtime.GOARCH)
	}

	if err := downloadLightpanda(ctx, cacheDir, binPath, asset); err != nil {
		return "", err
	}
	return binPath, nil
}

func cachedLightpandaOK(binPath string) (bool, error) {
	st, err := os.Stat(binPath)
	if err != nil {
		return false, err
	}
	if st.IsDir() || st.Size() == 0 {
		return false, fmt.Errorf("invalid cached binary")
	}

	asset, ok := lightpandaAssetForPlatform()
	if !ok {
		return true, nil
	}

	markerPath := filepath.Join(filepath.Dir(binPath), ".minicode-lightpanda.sha256")
	want, err := os.ReadFile(markerPath)
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(string(want)) == asset.sha256, nil
}

func downloadLightpanda(ctx context.Context, cacheDir, binPath string, asset lightpandaAsset) error {
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return fmt.Errorf("create lightpanda cache dir: %w", err)
	}

	slog.Debug("websearch: downloading lightpanda",
		"version", lightpandaReleaseVersion,
		"url", asset.url,
		"dir", cacheDir)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, asset.url, nil)
	if err != nil {
		return fmt.Errorf("build lightpanda download request: %w", err)
	}
	resp, err := lightpandaHTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("download lightpanda: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download lightpanda: HTTP %d", resp.StatusCode)
	}

	tmpPath := binPath + ".part"
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return fmt.Errorf("create lightpanda temp file: %w", err)
	}

	hasher := sha256.New()
	start := time.Now()
	n, err := io.Copy(io.MultiWriter(f, hasher), resp.Body)
	if err != nil {
		f.Close()
		os.Remove(tmpPath)
		return fmt.Errorf("write lightpanda binary: %w", err)
	}
	if err := f.Close(); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("close lightpanda temp file: %w", err)
	}

	got := hex.EncodeToString(hasher.Sum(nil))
	if got != asset.sha256 {
		os.Remove(tmpPath)
		return fmt.Errorf("lightpanda checksum mismatch: got %s, want %s", got, asset.sha256)
	}
	if err := os.Rename(tmpPath, binPath); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("install lightpanda binary: %w", err)
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(binPath, 0o755)
	}

	markerPath := filepath.Join(cacheDir, ".minicode-lightpanda.sha256")
	if err := os.WriteFile(markerPath, []byte(asset.sha256), 0o644); err != nil {
		slog.Warn("websearch: failed to write lightpanda marker", "err", err)
	}
	versionPath := filepath.Join(cacheDir, ".minicode-lightpanda.version")
	if err := os.WriteFile(versionPath, []byte(lightpandaReleaseVersion), 0o644); err != nil {
		slog.Warn("websearch: failed to write lightpanda version marker", "err", err)
	}

	slog.Debug("websearch: lightpanda downloaded",
		"bytes", n,
		"duration", time.Since(start),
		"path", binPath)
	return nil
}

func fetchWithLightpanda(ctx context.Context, pageURL string) (markdown string, err error) {
	bin, useHTTP := ensureLightpanda(ctx)
	if useHTTP {
		return "", fmt.Errorf("lightpanda not available")
	}

	waitMS := lightpandaWaitMS()
	args := []string{
		"fetch",
		"--dump", "markdown",
		"--wait-ms", strconv.Itoa(waitMS),
		"--strip-mode", "js,css",
		pageURL,
	}

	callCtx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()

	cmd := exec.CommandContext(callCtx, bin, args...)
	cmd.Env = append(os.Environ(), "LIGHTPANDA_DISABLE_TELEMETRY=true")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("lightpanda fetch %s: %s", pageURL, msg)
	}

	out := strings.TrimSpace(stdout.String())
	if out == "" {
		return "", fmt.Errorf("lightpanda returned empty content for %s", pageURL)
	}
	return out, nil
}

func pageContentFromMarkdown(rawURL, markdown string) PageContent {
	title, body := splitMarkdownTitle(markdown)
	text, truncated := truncateRunes(body, maxFetchChars)
	if title == "" {
		title = rawURL
	}
	if strings.TrimSpace(text) == "" {
		text = markdown
		text, truncated = truncateRunes(text, maxFetchChars)
	}
	return PageContent{
		URL:       rawURL,
		Title:     title,
		Text:      text,
		Truncated: truncated,
	}
}
