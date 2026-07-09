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

/** Strip the web root prefix so paths are safe for Solid Router navigate() (base is applied once). */
export function stripWebRoot(path: string): string {
  if (!path) return '/';
  let p = path.trim();
  const root = getWebRoot();
  if (root && (p === root || p.startsWith(root + '/'))) {
    p = p.slice(root.length) || '/';
  }
  if (!p.startsWith('/')) p = '/' + p;
  return p;
}

/** Join web root with an app path (e.g. `/notes/id`). */
export function joinWebRoot(path: string): string {
  if (!path) return getWebRoot() || '/';
  let p = path.startsWith('/') ? path : `/${path}`;
  const root = getWebRoot();
  if (root && p !== root && !p.startsWith(`${root}/`)) {
    return `${root}${p}`;
  }
  return p;
}

/** Rewrite in-app markdown links so they work under a non-root web prefix. */
export function rewriteMarkdownAppLinks(html: string): string {
  let out = html.replace(/href="\/notes\/([^"#?\s]+)"/g, (_m, id: string) => {
    return `href="${joinWebRoot(`/notes/${id}`)}"`;
  });
  out = out.replace(/href="(?:\.\/)?\.minicode\/notes\/([^"#?\s]+)\.md"/g, (_m, id: string) => {
    return `href="${joinWebRoot(`/notes/${id}`)}"`;
  });
  return out;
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
