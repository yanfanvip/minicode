export type SessionMode = 'chat' | 'plan' | 'build';

export interface SessionModeInfo {
  id: SessionMode;
  label: string;
  description: string;
}

export const SESSION_MODES: SessionModeInfo[] = [
  { id: 'chat', label: 'Chat', description: '纯对话，无工具访问' },
  { id: 'plan', label: 'Plan', description: '只读分析，规划变更但不写入' },
  { id: 'build', label: 'Agent', description: '完整编码 Agent，可读写代码库' },
];

export const DEFAULT_SESSION_MODE: SessionMode = 'build';

export const SESSION_MODE_STORAGE_KEY = 'ogcode-session-mode';

export function sessionTypeToMode(sessionType?: string): SessionMode {
  if (sessionType === 'chat') return 'chat';
  if (sessionType === 'plan') return 'plan';
  return 'build';
}

export function modeToAgent(mode: SessionMode): string {
  return mode;
}

export function loadStoredSessionMode(): SessionMode {
  if (typeof localStorage === 'undefined') return DEFAULT_SESSION_MODE;
  const stored = localStorage.getItem(SESSION_MODE_STORAGE_KEY);
  if (stored === 'chat' || stored === 'plan' || stored === 'build') return stored;
  return DEFAULT_SESSION_MODE;
}
