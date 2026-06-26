const STORAGE_KEY = 'minicode.workspace';

/** Persist the active workspace directory for API calls after client-side navigation. */
export function setPersistedWorkspace(dir: string): void {
  const trimmed = dir?.trim();
  if (!trimmed || typeof sessionStorage === 'undefined') return;
  sessionStorage.setItem(STORAGE_KEY, trimmed);
}

export function getPersistedWorkspace(): string {
  if (typeof sessionStorage === 'undefined') return '';
  return sessionStorage.getItem(STORAGE_KEY)?.trim() || '';
}

/** Workspace from URL query (?workspace=), persisted storage, or empty. */
export function getActiveWorkspace(): string {
  if (typeof window === 'undefined') return getPersistedWorkspace();
  const fromURL = new URLSearchParams(window.location.search).get('workspace')?.trim();
  if (fromURL) {
    setPersistedWorkspace(fromURL);
    return fromURL;
  }
  return getPersistedWorkspace();
}

/** Append workspace as a query parameter when known. */
export function withWorkspaceQuery(path: string, workspace?: string): string {
  const ws = (workspace || getActiveWorkspace()).trim();
  if (!ws) return path;
  const sep = path.includes('?') ? '&' : '?';
  return `${path}${sep}workspace=${encodeURIComponent(ws)}`;
}
