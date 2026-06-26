export type SessionMode = 'chat' | 'plan' | 'build';

export interface SessionModeInfo {
  id: SessionMode;
  label: string;
  description: string;
}

export const SESSION_MODES: SessionModeInfo[] = [
  { id: 'chat', label: 'Chat', description: '对话问答，可读代码库，不可写入' },
  { id: 'plan', label: 'Plan', description: '与计划页相同：只读分析并产出可执行规划' },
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
