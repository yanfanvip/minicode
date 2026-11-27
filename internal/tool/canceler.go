package tool

import (
	"context"
	"sync"
)

// CallCanceler 注册进行中工具调用的 cancel 函数，支持按 session+callID 单独取消
// 某个工具调用（如 bash 停止按钮），而不中断整个 agent loop。
// 零值不可用，用 NewCallCanceler 创建。并发安全。
type CallCanceler struct {
	mu    sync.Mutex
	calls map[string]map[string]context.CancelFunc // sessionID -> callID -> cancel
}

func NewCallCanceler() *CallCanceler {
	return &CallCanceler{calls: make(map[string]map[string]context.CancelFunc)}
}

// Register 注册一个进行中的工具调用，返回注销函数（工具执行完毕后调用）。
func (c *CallCanceler) Register(sessionID, callID string, cancel context.CancelFunc) (unregister func()) {
	if c == nil || cancel == nil {
		return func() {}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	m := c.calls[sessionID]
	if m == nil {
		m = make(map[string]context.CancelFunc)
		c.calls[sessionID] = m
	}
	m[callID] = cancel
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if m := c.calls[sessionID]; m != nil {
			delete(m, callID)
			if len(m) == 0 {
				delete(c.calls, sessionID)
			}
		}
	}
}

// Cancel 取消指定工具调用。返回是否找到并触发了取消。
func (c *CallCanceler) Cancel(sessionID, callID string) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	cancel := c.calls[sessionID][callID]
	c.mu.Unlock()
	if cancel == nil {
		return false
	}
	cancel()
	return true
}

// CancelSession 取消某会话的全部进行中工具调用，返回触发数量。
func (c *CallCanceler) CancelSession(sessionID string) int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	m := c.calls[sessionID]
	cancels := make([]context.CancelFunc, 0, len(m))
	for _, cancel := range m {
		cancels = append(cancels, cancel)
	}
	c.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	return len(cancels)
}
