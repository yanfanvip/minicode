/**
 * Copy pre-built vendor bundles from node_modules into public/vendor/.
 * Incremental: skips unchanged packages (by version / content hash) to speed up prebuild.
 */
import { createHash } from 'node:crypto';
import { constants } from 'node:fs';
import { access, cp, mkdir, readdir, readFile, rm, writeFile } from 'node:fs/promises';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import * as esbuild from 'esbuild';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const vendorDir = join(root, 'public', 'vendor');
const nm = join(root, 'node_modules');
const manifestPath = join(vendorDir, '.manifest.json');
const force = process.argv.includes('--force');

async function pathExists(p) {
  try {
    await access(p, constants.F_OK);
    return true;
  } catch {
    return false;
  }
}

async function readManifest() {
  try {
    return JSON.parse(await readFile(manifestPath, 'utf8'));
  } catch {
    return {};
  }
}

async function pkgVersion(pkgDir) {
  const pkg = JSON.parse(await readFile(join(pkgDir, 'package.json'), 'utf8'));
  return pkg.version;
}

function hashText(text) {
  return createHash('sha256').update(text).digest('hex').slice(0, 16);
}

async function copyIfNeeded(manifest, key, version, from, to) {
  if (!force && manifest[key] === version && (await pathExists(to))) {
    return false;
  }
  await rm(to, { recursive: true, force: true });
  await mkdir(dirname(to), { recursive: true });
  await cp(from, to, { recursive: true });
  manifest[key] = version;
  return true;
}

async function buildIifeIfNeeded(manifest, key, entry, outfile, globalName, versionSalt = '') {
  const entrySrc = await readFile(entry, 'utf8');
  const fingerprint = hashText(entrySrc + String(globalName ?? '') + versionSalt + esbuild.version);
  if (!force && manifest[key] === fingerprint && (await pathExists(outfile))) {
    return false;
  }
  await mkdir(dirname(outfile), { recursive: true });
  /** @type {import('esbuild').BuildOptions} */
  const opts = {
    entryPoints: [entry],
    bundle: true,
    format: 'iife',
    outfile,
    minify: true,
    platform: 'browser',
    logLevel: 'silent',
  };
  // Side-effect entries set globalThis themselves. Passing globalName would wrap
  // exports as `{ default: Ctor }` and overwrite the real constructor global.
  if (globalName) {
    opts.globalName = globalName;
  }
  await esbuild.build(opts);
  manifest[key] = fingerprint;
  return true;
}

/**
 * Delete Monaco's translated message bundles.
 *
 * nls.messages-loader.js only requests `vs/nls.messages.<locale>` when
 * `vs/nls.availableLanguages['*']` is set to something other than 'en', and nothing
 * here sets it — so the thirteen locale bundles are dead weight in the binary.
 * `nls.messages.js.js` is the English default that editor.main loads directly and
 * must stay.
 */
async function pruneMonacoLocales() {
  const vsDir = join(vendorDir, 'monaco', 'vs');
  if (!(await pathExists(vsDir))) {
    return 0;
  }
  const entries = await readdir(vsDir);
  const doomed = entries.filter(
    (name) => /^nls\.messages\..+\.js\.js$/.test(name) && name !== 'nls.messages.js.js',
  );
  await Promise.all(doomed.map((name) => rm(join(vsDir, name), { force: true })));
  return doomed.length;
}

async function scopeKatexCssIfNeeded(manifest, cssKey) {
  const katexCssPath = join(vendorDir, 'katex', 'katex.min.css');
  const scopedPath = join(vendorDir, 'katex', 'katex-scoped.min.css');
  const scopedKey = 'katex-scoped-css';
  if (!force && manifest[scopedKey] === manifest[cssKey] && (await pathExists(scopedPath))) {
    return false;
  }
  const katexCss = await readFile(katexCssPath, 'utf8');
  const katexScoped = katexCss.replace(
    /body\{counter-reset:katexEqnNo mmlEqnNo\}/g,
    '.prose-chat,.note-editor,.math-block{counter-reset:katexEqnNo mmlEqnNo}',
  );
  await writeFile(scopedPath, katexScoped);
  manifest[scopedKey] = manifest[cssKey];
  return true;
}

await mkdir(vendorDir, { recursive: true });
const manifest = await readManifest();
const started = performance.now();
let copied = 0;

const monacoVer = await pkgVersion(join(nm, 'monaco-editor'));
const plotlyVer = await pkgVersion(join(nm, 'plotly.js-dist-min'));
const mermaidVer = await pkgVersion(join(nm, 'mermaid'));
const d3Ver = await pkgVersion(join(nm, 'd3'));
const katexVer = await pkgVersion(join(nm, 'katex'));
const hljsVer = await pkgVersion(join(nm, 'highlight.js'));
const xtermVer = await pkgVersion(join(nm, '@xterm', 'xterm'));
const xtermFitVer = await pkgVersion(join(nm, '@xterm', 'addon-fit'));

const copyJobs = [
  {
    key: 'monaco-editor',
    version: monacoVer,
    from: join(nm, 'monaco-editor', 'min', 'vs'),
    to: join(vendorDir, 'monaco', 'vs'),
  },
  {
    key: 'plotly.js-dist-min',
    version: plotlyVer,
    from: join(nm, 'plotly.js-dist-min', 'plotly.min.js'),
    to: join(vendorDir, 'plotly.min.js'),
  },
  {
    key: 'mermaid',
    version: mermaidVer,
    from: join(nm, 'mermaid', 'dist', 'mermaid.min.js'),
    to: join(vendorDir, 'mermaid.min.js'),
  },
  {
    key: 'katex-css',
    version: katexVer,
    from: join(nm, 'katex', 'dist', 'katex.min.css'),
    to: join(vendorDir, 'katex', 'katex.min.css'),
  },
  {
    key: 'katex-fonts',
    version: katexVer,
    from: join(nm, 'katex', 'dist', 'fonts'),
    to: join(vendorDir, 'katex', 'fonts'),
  },
  {
    key: 'highlight.js-css',
    version: hljsVer,
    from: join(nm, 'highlight.js', 'styles', 'github-dark-dimmed.css'),
    to: join(vendorDir, 'highlight-github-dark-dimmed.css'),
  },
  {
    key: '@xterm/xterm-css',
    version: xtermVer,
    from: join(nm, '@xterm', 'xterm', 'css', 'xterm.css'),
    to: join(vendorDir, 'xterm', 'xterm.css'),
  },
];

const copyResults = await Promise.all(
  copyJobs.map(({ key, version, from, to }) => copyIfNeeded(manifest, key, version, from, to)),
);
copied += copyResults.filter(Boolean).length;

// Runs unconditionally rather than behind the manifest: it is one readdir, and it
// self-heals a tree copied by an older version of this script.
const prunedLocales = await pruneMonacoLocales();

if (
  await buildIifeIfNeeded(
    manifest,
    'esbuild:d3',
    join(root, 'scripts', 'd3-vendor-entry.mjs'),
    join(vendorDir, 'd3.min.js'),
    '', // side-effect entry sets globalThis.d3
    d3Ver,
  )
) {
  copied++;
}

if (
  await buildIifeIfNeeded(
    manifest,
    'esbuild:highlight.js',
    join(nm, 'highlight.js', 'lib', 'index.js'),
    join(vendorDir, 'highlight.min.js'),
    'hljs',
    hljsVer,
  )
) {
  copied++;
}

if (
  await buildIifeIfNeeded(
    manifest,
    'esbuild:katex',
    join(root, 'scripts', 'katex-vendor-entry.mjs'),
    join(vendorDir, 'katex', 'katex.min.js'),
    'katex',
    katexVer,
  )
) {
  copied++;
}

if (
  await buildIifeIfNeeded(
    manifest,
    'esbuild:xterm',
    join(root, 'scripts', 'xterm-vendor-entry.mjs'),
    join(vendorDir, 'xterm', 'xterm.min.js'),
    '', // side-effect entry sets globalThis.Terminal
    xtermVer,
  )
) {
  copied++;
}

if (
  await buildIifeIfNeeded(
    manifest,
    'esbuild:xterm-fit',
    join(root, 'scripts', 'xterm-fit-vendor-entry.mjs'),
    join(vendorDir, 'xterm', 'addon-fit.min.js'),
    '', // side-effect entry sets globalThis.FitAddon
    xtermFitVer,
  )
) {
  copied++;
}

if (await scopeKatexCssIfNeeded(manifest, 'katex-css')) {
  copied++;
}

await writeFile(manifestPath, JSON.stringify(manifest, null, 2));

const elapsed = ((performance.now() - started) / 1000).toFixed(2);
const pruneNote = prunedLocales > 0 ? `, pruned ${prunedLocales} monaco locale bundle(s)` : '';
if (copied === 0) {
  console.log(`Vendor assets up to date (${elapsed}s, skipped${pruneNote})`);
} else {
  console.log(`Vendor assets updated: ${copied} item(s) in ${elapsed}s${pruneNote}`);
}
