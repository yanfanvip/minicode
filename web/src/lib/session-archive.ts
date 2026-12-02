// 会话历史归档：最近活动（lastActivity，即会话更新/最近消息创建/最近部件
// 更新的最大值）距今超过 SESSION_ARCHIVE_AFTER_DAYS 天的会话视为历史会话，
// 会话列表折叠到「历史消息」分组，且不允许追加回复（后端同步拒绝）。
// 与后端 internal/server/history_archive.go 的 historyArchiveAfterDays 保持一致。
export const SESSION_ARCHIVE_AFTER_DAYS = 7;

export function sessionLastActivity(s: { lastActivity?: number; updatedAt?: number; createdAt?: number }): number {
  return s.lastActivity || s.updatedAt || s.createdAt || 0;
}

export function isArchivedSession(
  s: { lastActivity?: number; updatedAt?: number; createdAt?: number },
  now: number = Date.now(),
): boolean {
  const last = sessionLastActivity(s);
  if (!last) return false;
  return last < now - SESSION_ARCHIVE_AFTER_DAYS * 24 * 60 * 60 * 1000;
}
