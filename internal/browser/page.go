package browser

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	newTargetTimeout = 10 * time.Second
	dialTimeout      = 10 * time.Second
	navigateTimeout  = 30 * time.Second
	actionTimeout    = 20 * time.Second
)

// Page is a single CDP target (browser tab) opened against the lightpanda
// (or other CDP-compatible) daemon. Callers must Close it when done to free
// the tab and its resources.
type Page struct {
	conn     *cdpConn
	targetID string
	daemon   *daemon
}

// Open resolves the CDP daemon (spawning it on first use), opens a fresh
// tab, and navigates it to rawURL, waiting for the load event plus a short
// settle delay for JS-rendered (SPA) content. The returned Page must be
// closed by the caller.
func Open(ctx context.Context, rawURL string) (*Page, error) {
	if err := ValidatePageURL(rawURL); err != nil {
		return nil, err
	}

	d, err := ensureDaemon(ctx)
	if err != nil {
		return nil, err
	}

	newCtx, cancel := context.WithTimeout(ctx, newTargetTimeout)
	target, err := newTarget(newCtx, d.baseURL)
	cancel()
	if err != nil {
		return nil, fmt.Errorf("open browser tab: %w", err)
	}

	dialCtx, cancel := context.WithTimeout(ctx, dialTimeout)
	conn, err := dialCDP(dialCtx, target.WebSocketDebuggerURL)
	cancel()
	if err != nil {
		closeTarget(context.Background(), d.baseURL, target.ID)
		return nil, err
	}

	p := &Page{conn: conn, targetID: target.ID, daemon: d}

	if err := p.navigate(ctx, rawURL); err != nil {
		p.Close()
		return nil, err
	}
	return p, nil
}

func (p *Page) navigate(ctx context.Context, rawURL string) error {
	if err := p.conn.call(ctx, "Page.enable", nil, nil); err != nil {
		return fmt.Errorf("Page.enable: %w", err)
	}

	navCtx, cancel := context.WithTimeout(ctx, navigateTimeout)
	defer cancel()

	// Register the waiter BEFORE navigating, or a fast-loading page could
	// fire the event before anything is listening for it.
	waitLoad := p.conn.waitEvent("Page.loadEventFired")

	var navResult struct {
		ErrorText string `json:"errorText"`
	}
	if err := p.conn.call(navCtx, "Page.navigate", map[string]any{"url": rawURL}, &navResult); err != nil {
		return fmt.Errorf("navigate %s: %w", rawURL, err)
	}
	if navResult.ErrorText != "" {
		return fmt.Errorf("navigate %s: %s", rawURL, navResult.ErrorText)
	}

	if _, err := waitLoad(navCtx); err != nil {
		return fmt.Errorf("navigate %s: page did not finish loading: %w", rawURL, err)
	}

	// Mirrors the extra settle delay the existing lightpanda-fetch path uses
	// (MINICODE_LIGHTPANDA_WAIT_MS): the load event fires on DOM-ready, but
	// JS-rendered (SPA) content can keep painting for a bit after that.
	select {
	case <-time.After(settleDelay()):
	case <-ctx.Done():
		return ctx.Err()
	}
	return nil
}

func settleDelay() time.Duration {
	const defaultMS = 500
	raw := strings.TrimSpace(os.Getenv("MINICODE_BROWSER_SETTLE_MS"))
	if raw == "" {
		return defaultMS * time.Millisecond
	}
	ms, err := strconv.Atoi(raw)
	if err != nil || ms < 0 {
		return defaultMS * time.Millisecond
	}
	return time.Duration(ms) * time.Millisecond
}

// Screenshot captures the current page as a PNG and returns the raw
// (decoded, not base64) image bytes.
func (p *Page) Screenshot(ctx context.Context) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, actionTimeout)
	defer cancel()

	var result struct {
		Data string `json:"data"`
	}
	if err := p.conn.call(ctx, "Page.captureScreenshot", map[string]any{
		"format":      "png",
		"fromSurface": true,
	}, &result); err != nil {
		return nil, fmt.Errorf("capture screenshot: %w", err)
	}
	data, err := base64.StdEncoding.DecodeString(result.Data)
	if err != nil {
		return nil, fmt.Errorf("decode screenshot: %w", err)
	}
	return data, nil
}

// OuterHTML returns the fully rendered (post-JS) document's outer HTML.
func (p *Page) OuterHTML(ctx context.Context) (string, error) {
	return p.evaluateString(ctx, "document.documentElement.outerHTML")
}

// Title returns the current page title.
func (p *Page) Title(ctx context.Context) (string, error) {
	return p.evaluateString(ctx, "document.title")
}

func (p *Page) evaluateString(ctx context.Context, expression string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, actionTimeout)
	defer cancel()

	var result struct {
		Result struct {
			Type  string `json:"type"`
			Value string `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	if err := p.conn.call(ctx, "Runtime.evaluate", map[string]any{
		"expression":    expression,
		"returnByValue": true,
	}, &result); err != nil {
		return "", fmt.Errorf("evaluate: %w", err)
	}
	if result.ExceptionDetails != nil {
		return "", fmt.Errorf("evaluate threw: %s", result.ExceptionDetails.Text)
	}
	return result.Result.Value, nil
}

// Close releases the tab. Safe to call once; further use of Page after
// Close is undefined.
func (p *Page) Close() {
	if p.conn != nil {
		p.conn.close()
	}
	closeTarget(context.Background(), p.daemon.baseURL, p.targetID)
}

// ValidatePageURL restricts navigation to http(s) URLs — matches
// websearch.FetchURL's own validation, since a headless browser navigating
// to file:// or other schemes would let a prompt-injected page read the
// local filesystem or internal resources through the model's own tool call.
func ValidatePageURL(rawURL string) error {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return fmt.Errorf("url is required")
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return fmt.Errorf("invalid url: %q", rawURL)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("unsupported url scheme: %s", u.Scheme)
	}
	return nil
}

// cdpTarget is the relevant subset of a CDP HTTP discovery endpoint's
// per-target JSON object.
type cdpTarget struct {
	ID                   string `json:"id"`
	WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
}

// newTarget opens a fresh, blank tab via the CDP HTTP discovery endpoint.
// Chrome-derived CDP servers expose this as PUT (older ones as GET); PUT is
// tried first, falling back to GET for broader compatibility.
func newTarget(ctx context.Context, baseURL string) (*cdpTarget, error) {
	t, err := requestTarget(ctx, http.MethodPut, baseURL)
	if err != nil {
		t, err = requestTarget(ctx, http.MethodGet, baseURL)
	}
	if err != nil {
		return nil, err
	}
	if t.WebSocketDebuggerURL == "" {
		return nil, fmt.Errorf("cdp /json/new response had no webSocketDebuggerUrl")
	}
	return t, nil
}

func requestTarget(ctx context.Context, method, baseURL string) (*cdpTarget, error) {
	req, err := http.NewRequestWithContext(ctx, method, baseURL+"/json/new", nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s %s/json/new: %w", method, baseURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%s %s/json/new: status %d", method, baseURL, resp.StatusCode)
	}
	var t cdpTarget
	if err := json.NewDecoder(resp.Body).Decode(&t); err != nil {
		return nil, fmt.Errorf("decode /json/new response: %w", err)
	}
	return &t, nil
}

func closeTarget(ctx context.Context, baseURL, id string) {
	if id == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/json/close/"+id, nil)
	if err != nil {
		return
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return
	}
	resp.Body.Close()
}
