import { loadScript, vendorUrl } from './vendor';

type MonacoModule = typeof import('monaco-editor');

// Use a plain object to avoid circular/promise type issues with `monacoPromise`.
// The actual runtime type is always a Promise that resolves once.
let monacoPromise: Promise<MonacoModule> | null = null;

/** Load Monaco from pre-built static assets (public/vendor/monaco). */
export function loadMonaco(): Promise<MonacoModule> {
  if (!monacoPromise) {
    monacoPromise = new Promise<MonacoModule>((resolve, reject) => {
      const vsPath = vendorUrl('monaco/vs');

      // AMD path must be set before loader.js runs.
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
      self.require = { paths: { vs: vsPath } } as any;
      void loadScript(`${vsPath}/loader.js`).then(() => {
        const req = self.require;
        if (!req) {
          reject(new Error('Monaco AMD loader failed to initialize'));
          return;
        }
        req(['vs/editor/editor.main'], () => {
          const m = self.monaco;
          if (!m) {
            reject(new Error('Monaco editor.main loaded but global monaco is missing'));
            return;
          }
          resolve(m as MonacoModule);
        }, reject);
      }).catch(reject);
    });
  }
  return monacoPromise;
}
