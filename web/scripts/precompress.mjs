/**
 * Replace compressible files in dist/ with their gzip form.
 *
 * dist/ is embedded into the Go binary verbatim, so its size is the binary's size:
 * the vendored editor, plotting and diagram bundles alone are over 20 MB of text.
 * They are stored compressed and served with Content-Encoding: gzip, which the
 * server was already producing per request anyway.
 *
 * The original is deleted, not kept alongside — keeping both would embed the
 * payload twice. internal/server/static.go looks for `<path>.gz` when `<path>` is
 * absent, and decompresses for the rare client that does not accept gzip.
 *
 * index.html is left uncompressed: the server rewrites it at startup to inject the
 * web root, and it is under a kilobyte.
 */
import { gzipSync } from 'node:zlib';
import { readdir, readFile, rm, stat, writeFile } from 'node:fs/promises';
import { dirname, extname, join, relative } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const distDir = join(root, 'dist');

/** Already-compressed containers: gzip would cost CPU and add bytes. */
const OPAQUE_EXTS = new Set([
  '.gz', '.br', '.zst', '.zip', '.woff', '.woff2', '.ttc',
  '.png', '.jpg', '.jpeg', '.webp', '.avif', '.ico', '.mp4', '.webm',
]);

/** Files the server reads as-is rather than serving from the embedded tree. */
const KEEP_PLAIN = new Set(['index.html']);

/**
 * Below this ratio the saving does not justify a second file lookup on every
 * request for it.
 */
const MIN_RATIO = 0.95;

async function walk(dir) {
  const out = [];
  for (const entry of await readdir(dir, { withFileTypes: true })) {
    const full = join(dir, entry.name);
    if (entry.isDirectory()) {
      out.push(...(await walk(full)));
    } else if (entry.isFile()) {
      out.push(full);
    }
  }
  return out;
}

try {
  await stat(distDir);
} catch {
  console.error('precompress: dist/ not found — run vite build first');
  process.exit(1);
}

const files = await walk(distDir);
let before = 0;
let after = 0;
let compressed = 0;

for (const file of files) {
  const rel = relative(distDir, file).split('\\').join('/');
  const raw = await readFile(file);
  before += raw.length;

  if (OPAQUE_EXTS.has(extname(file).toLowerCase()) || KEEP_PLAIN.has(rel)) {
    after += raw.length;
    continue;
  }

  // level 1（原 9）：打包时间/临时内存大减，二进制体积仅略增——
  // 这些资产浏览器只拉一次，压缩率不值得 level 9 的 CPU 成本。
  const gz = gzipSync(raw, { level: 1 });
  if (gz.length >= raw.length * MIN_RATIO) {
    after += raw.length;
    continue;
  }

  await writeFile(`${file}.gz`, gz);
  await rm(file);
  after += gz.length;
  compressed++;
}

const mb = (n) => (n / 1024 / 1024).toFixed(1);
console.log(
  `Precompressed ${compressed}/${files.length} file(s): ${mb(before)}MB -> ${mb(after)}MB embedded`,
);
