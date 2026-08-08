import { loadScript, vendorUrl } from './vendor';

let d3Promise: Promise<Record<string, unknown>> | null = null;

/** Load d3 from public/vendor/d3.min.js. */
export function loadD3(): Promise<Record<string, unknown>> {
  if (!d3Promise) {
    d3Promise = loadScript(vendorUrl('d3.min.js')).then(() => {
      const d3 = window.d3;
      if (!d3) throw new Error('d3 vendor script did not expose window.d3');
      return d3;
    });
  }
  return d3Promise;
}
