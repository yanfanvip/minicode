import { loadScript, vendorUrl } from './vendor';

let monacoPromise: Promise<typeof import('monaco-editor')> | null = null;

/** Load Monaco from pre-built static assets (public/vendor/monaco). */
export function loadMonaco(): Promise<typeof import('monaco-editor')> {
  if (!monacoPromise) {
    monacoPromise = (async () => {
      const vsPath = vendorUrl('monaco/vs');

      // AMD path must be set before loader.js runs.
      self.require = { paths: { vs: vsPath } };
      await loadScript(`${vsPath}/loader.js`);

      return new Promise((resolve, reject) => {
        const req = self.require;
        if (!req) {
          reject(new Error('Monaco AMD loader failed to initialize'));
          return;
        }
        req(['vs/editor/editor.main'], () => {
          const monaco = self.monaco;
          if (!monaco) {
            reject(new Error('Monaco editor.main loaded but global monaco is missing'));
            return;
          }
          resolve(monaco);
        }, reject);
      });
    })();
  }
  return monacoPromise;
}
