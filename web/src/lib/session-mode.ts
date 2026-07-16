/** Modes available in coding sessions (home + /session). Plan is only on /plan pages. */
export type SessionMode = 'chat' | 'build';

export interface SessionModeInfo {
  id: SessionMode;
  label: string;
  description: string;
}

export const SESSION_MODES: SessionModeInfo[] = [
  { id: 'chat', label: 'Chat', description: '对话问答，只读查阅代码（无 bash/写入）' },
  { id: 'build', label: 'Agent', description: '完整编码 Agent，可读写代码库' },
];

export const DEFAULT_SESSION_MODE: SessionMode = 'build';

export const SESSION_MODE_STORAGE_KEY = 'minicode-session-mode';

export function sessionTypeToMode(sessionType?: string): SessionMode {
  if (sessionType === 'chat') return 'chat';
  // Legacy coding sessions may still have sessionType "plan" — treat as Agent.
  return 'build';
}

export function modeToAgent(mode: SessionMode): string {
  return mode;
}

export function loadStoredSessionMode(): SessionMode {
  if (typeof localStorage === 'undefined') return DEFAULT_SESSION_MODE;
  const stored = localStorage.getItem(SESSION_MODE_STORAGE_KEY);
  if (stored === 'chat') return 'chat';
  if (stored === 'build') return 'build';
  if (stored === 'plan') {
    try { localStorage.setItem(SESSION_MODE_STORAGE_KEY, 'build'); } catch (_e) { /* ignore */ }
    return 'build';
  }
  return DEFAULT_SESSION_MODE;
}
