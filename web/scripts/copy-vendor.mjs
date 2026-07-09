/**
 * Copy pre-built vendor bundles from node_modules into public/vendor/.
 * These files are served as static assets (not processed by Vite/Rollup).
 */
import { cp, mkdir, readFile, rm, writeFile } from 'node:fs/promises';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import * as esbuild from 'esbuild';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const vendorDir = join(root, 'public', 'vendor');
const nm = join(root, 'node_modules');

const copies = [
  {
    from: join(nm, 'monaco-editor', 'min', 'vs'),
    to: join(vendorDir, 'monaco', 'vs'),
  },
  {
    from: join(nm, 'plotly.js-dist-min', 'plotly.min.js'),
    to: join(vendorDir, 'plotly.min.js'),
  },
  {
    from: join(nm, 'mermaid', 'dist', 'mermaid.min.js'),
    to: join(vendorDir, 'mermaid.min.js'),
  },
  {
    from: join(nm, 'd3', 'dist', 'd3.min.js'),
    to: join(vendorDir, 'd3.min.js'),
  },
  {
    from: join(nm, 'katex', 'dist', 'katex.min.css'),
    to: join(vendorDir, 'katex', 'katex.min.css'),
  },
  {
    from: join(nm, 'katex', 'dist', 'fonts'),
    to: join(vendorDir, 'katex', 'fonts'),
  },
  {
    from: join(nm, 'highlight.js', 'styles', 'github-dark-dimmed.css'),
    to: join(vendorDir, 'highlight-github-dark-dimmed.css'),
  },
];

await rm(vendorDir, { recursive: true, force: true });
await mkdir(vendorDir, { recursive: true });

for (const { from, to } of copies) {
  await cp(from, to, { recursive: true });
}

await esbuild.build({
  entryPoints: [join(nm, 'highlight.js', 'lib', 'index.js')],
  bundle: true,
  format: 'iife',
  globalName: 'hljs',
  outfile: join(vendorDir, 'highlight.min.js'),
  minify: true,
  platform: 'browser',
});

await esbuild.build({
  entryPoints: [join(root, 'scripts', 'katex-vendor-entry.mjs')],
  bundle: true,
  format: 'iife',
  globalName: 'katex',
  outfile: join(vendorDir, 'katex', 'katex.min.js'),
  minify: true,
  platform: 'browser',
});

console.log('Vendor assets copied to public/vendor/');

const katexCssPath = join(vendorDir, 'katex', 'katex.min.css');
const katexCss = await readFile(katexCssPath, 'utf8');
const katexScoped = katexCss.replace(
  /body\{counter-reset:katexEqnNo mmlEqnNo\}/g,
  '.prose-chat,.note-editor,.math-block{counter-reset:katexEqnNo mmlEqnNo}',
);
await writeFile(join(vendorDir, 'katex', 'katex-scoped.min.css'), katexScoped);
console.log('KaTeX CSS scoped for markdown containers');
