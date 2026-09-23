// Package browser drives a real, JS-rendering headless browser (Lightpanda,
// https://lightpanda.io) over the Chrome DevTools Protocol (CDP) for
// capabilities plain HTTP fetching cannot offer: screenshots and extracting
// data from the post-JavaScript DOM. It complements internal/websearch,
// which already uses Lightpanda's one-shot "fetch --dump markdown" CLI mode
// for readable-text extraction — that mode has no equivalent for
// screenshots, so this package drives Lightpanda's CDP server directly
// instead, the same way Puppeteer/Playwright/chromedp drive Chrome.
package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/coder/websocket"
)

// cdpError mirrors a CDP JSON-RPC error object.
type cdpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *cdpError) Error() string {
	return fmt.Sprintf("cdp error %d: %s", e.Code, e.Message)
}

// cdpEnvelope covers both CDP responses (ID set) and events (Method set),
// which are multiplexed on the same WebSocket connection.
type cdpEnvelope struct {
	ID     int64           `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *cdpError       `json:"error,omitempty"`
}

type cdpResponse struct {
	Result json.RawMessage
	Error  *cdpError
}

// cdpConn is a minimal CDP client over one WebSocket connection (a single
// page/target's debugger endpoint — this package only ever drives one tab
// per connection, so it doesn't need CDP's session-targeting envelope).
type cdpConn struct {
	ws     *websocket.Conn
	nextID int64

	mu      sync.Mutex
	closed  bool
	pending map[int64]chan cdpResponse
	events  map[string][]chan json.RawMessage
}

// dialCDP connects to a target's webSocketDebuggerUrl and starts the
// background read loop that demuxes responses and events.
func dialCDP(ctx context.Context, wsURL string) (*cdpConn, error) {
	ws, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		return nil, fmt.Errorf("dial cdp %s: %w", wsURL, err)
	}
	c := &cdpConn{
		ws:      ws,
		pending: make(map[int64]chan cdpResponse),
		events:  make(map[string][]chan json.RawMessage),
	}
	go c.readLoop()
	return c, nil
}

func (c *cdpConn) readLoop() {
	for {
		// Read with a background context: this loop's lifetime is the
		// connection's lifetime, not any single call's — call() and
		// waitEvent() apply their own ctx deadlines to the channels below.
		_, data, err := c.ws.Read(context.Background())
		if err != nil {
			c.teardown()
			return
		}
		var env cdpEnvelope
		if json.Unmarshal(data, &env) != nil {
			continue
		}
		switch {
		case env.ID != 0:
			c.mu.Lock()
			ch, ok := c.pending[env.ID]
			if ok {
				delete(c.pending, env.ID)
			}
			c.mu.Unlock()
			if ok {
				ch <- cdpResponse{Result: env.Result, Error: env.Error}
				close(ch)
			}
		case env.Method != "":
			c.mu.Lock()
			waiters := c.events[env.Method]
			if len(waiters) > 0 {
				delete(c.events, env.Method)
			}
			c.mu.Unlock()
			for _, ch := range waiters {
				ch <- env.Params
				close(ch)
			}
		}
	}
}

// teardown runs once the connection dies (read error or Close): it wakes up
// every still-pending call() and waitEvent() with a "closed" signal instead
// of leaving them blocked until their ctx deadline.
func (c *cdpConn) teardown() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	c.closed = true
	for _, ch := range c.pending {
		close(ch)
	}
	c.pending = nil
	for _, chs := range c.events {
		for _, ch := range chs {
			close(ch)
		}
	}
	c.events = nil
}

// call sends a CDP command and blocks for its matching response (or ctx
// cancellation / connection death). result, when non-nil, receives the
// decoded "result" payload.
func (c *cdpConn) call(ctx context.Context, method string, params, result any) error {
	id := atomic.AddInt64(&c.nextID, 1)
	req := map[string]any{"id": id, "method": method}
	if params != nil {
		req["params"] = params
	}
	data, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("encode cdp request %s: %w", method, err)
	}

	ch := make(chan cdpResponse, 1)
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return fmt.Errorf("cdp connection closed")
	}
	c.pending[id] = ch
	c.mu.Unlock()

	if err := c.ws.Write(ctx, websocket.MessageText, data); err != nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return fmt.Errorf("write cdp request %s: %w", method, err)
	}

	select {
	case resp, ok := <-ch:
		if !ok {
			return fmt.Errorf("cdp connection closed while waiting for %s", method)
		}
		if resp.Error != nil {
			return fmt.Errorf("%s: %w", method, resp.Error)
		}
		if result != nil && len(resp.Result) > 0 {
			if err := json.Unmarshal(resp.Result, result); err != nil {
				return fmt.Errorf("decode %s result: %w", method, err)
			}
		}
		return nil
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return ctx.Err()
	}
}

// waitEvent registers a one-shot waiter for a CDP event and returns a
// function that blocks until it fires. The waiter MUST be registered before
// whatever action triggers the event (e.g. before calling Page.navigate),
// or the event may fire and be discarded before anything is listening.
func (c *cdpConn) waitEvent(method string) func(ctx context.Context) (json.RawMessage, error) {
	ch := make(chan json.RawMessage, 1)
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		close(ch)
	} else {
		c.events[method] = append(c.events[method], ch)
		c.mu.Unlock()
	}
	return func(ctx context.Context) (json.RawMessage, error) {
		select {
		case data, ok := <-ch:
			if !ok {
				return nil, fmt.Errorf("cdp connection closed while waiting for event %s", method)
			}
			return data, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

func (c *cdpConn) close() {
	_ = c.ws.Close(websocket.StatusNormalClosure, "done")
	c.teardown()
}
