package server

import (
	"net/http"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/session"
)

// historyArchiveAfterDays 是会话历史归档阈值：最近活动（会话自身更新、
// 最近消息创建、最近部件更新三者的最大值）距今超过该天数的会话视为
// 历史会话，前端折叠到会话列表「历史消息」分组，且不再允许追加回复。
const historyArchiveAfterDays = 7

// sessionArchived 判定会话是否已归档（最近活动超过 historyArchiveAfterDays 天）。
// lastActivity 为毫秒时间戳（Store.SessionLastActivity）。
func sessionArchived(lastActivity int64, now time.Time) bool {
	if lastActivity == 0 {
		return false
	}
	cutoff := now.Add(-time.Duration(historyArchiveAfterDays) * 24 * time.Hour).UnixMilli()
	return lastActivity < cutoff
}

// rejectIfSessionArchived 对已归档的历史会话拒绝追加回复（发消息/重试）。
// 返回 true 表示已拒绝并写入响应。
func (s *Server) rejectIfSessionArchived(w http.ResponseWriter, ws *WorkspaceHandle, sessionID session.SessionID) bool {
	last, err := ws.Store.SessionLastActivity(sessionID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return true
	}
	if sessionArchived(last, time.Now()) {
		http.Error(w, "历史会话不允许追加回复", http.StatusBadRequest)
		return true
	}
	return false
}
