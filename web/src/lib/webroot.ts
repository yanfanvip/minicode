declare global {
  interface Window {
    __MINICODE_WEBROOT__?: string;
  }
}

/** Runtime web root prefix injected by the server (e.g. "/app/minicode"). */
export function getWebRoot(): string {
  if (typeof window === 'undefined') return '';
  const root = window.__MINICODE_WEBROOT__?.trim();
  if (root) return root.replace(/\/+$/, '');
  const base = document.querySelector('base[href]')?.getAttribute('href')?.trim();
  if (base && base !== '/') return base.replace(/\/+$/, '');
  return '';
}

/** Base URL for API and SSE requests (no trailing slash). */
export function getAPIBaseURL(): string {
  const env = import.meta.env.VITE_API_URL?.trim();
  if (env) return env.replace(/\/+$/, '');
  return getWebRoot();
}

export function getAPIPath(): string {
  return `${getAPIBaseURL()}/api`;
}
