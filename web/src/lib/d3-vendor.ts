import type * as D3 from 'd3';
import { loadScript, vendorUrl } from './vendor';

let d3Promise: Promise<D3> | null = null;

/** Load d3 from public/vendor/d3.min.js. */
export function loadD3(): Promise<D3> {
  if (!d3Promise) {
    d3Promise = loadScript(vendorUrl('d3.min.js')).then(() => {
      const d3 = window.d3;
      if (!d3) throw new Error('d3 vendor script did not expose window.d3');
      return d3 as D3;
    });
  }
  return d3Promise;
}
