import { getWebRoot } from './webroot';

const loadedScripts = new Set<string>();
const loadedStyles = new Set<string>();

/** URL for a file under public/vendor/, respecting the runtime web root. */
export function vendorUrl(path: string): string {
  const normalized = path.replace(/^\/+/, '');
  const root = getWebRoot();
  if (root) return `${root}/vendor/${normalized}`;
  // Always root-absolute so nested routes like /notes/:id still resolve vendor assets.
  return `/vendor/${normalized}`;
}

/** Load a script once; resolves immediately if already loaded. */
export function loadScript(src: string): Promise<void> {
  if (loadedScripts.has(src)) return Promise.resolve();

  const existing = document.querySelector<HTMLScriptElement>(`script[data-vendor-src="${src}"]`);
  if (existing) {
    if (existing.dataset.loaded === 'true') {
      loadedScripts.add(src);
      return Promise.resolve();
    }
    return new Promise((resolve, reject) => {
      existing.addEventListener('load', () => {
        existing.dataset.loaded = 'true';
        loadedScripts.add(src);
        resolve();
      }, { once: true });
      existing.addEventListener('error', () => reject(new Error(`Failed to load ${src}`)), { once: true });
    });
  }

  return new Promise((resolve, reject) => {
    const script = document.createElement('script');
    script.src = src;
    script.async = true;
    script.dataset.vendorSrc = src;
    script.onload = () => {
      script.dataset.loaded = 'true';
      loadedScripts.add(src);
      resolve();
    };
    script.onerror = () => reject(new Error(`Failed to load ${src}`));
    document.head.appendChild(script);
  });
}

/** Load a stylesheet once from vendor/. */
export function loadStylesheet(href: string): Promise<void> {
  if (loadedStyles.has(href)) return Promise.resolve();

  const existing = document.querySelector<HTMLLinkElement>(`link[data-vendor-href="${href}"]`);
  if (existing) {
    loadedStyles.add(href);
    return Promise.resolve();
  }

  return new Promise((resolve, reject) => {
    const link = document.createElement('link');
    link.rel = 'stylesheet';
    link.href = href;
    link.dataset.vendorHref = href;
    link.onload = () => {
      loadedStyles.add(href);
      resolve();
    };
    link.onerror = () => reject(new Error(`Failed to load ${href}`));
    document.head.appendChild(link);
  });
}
