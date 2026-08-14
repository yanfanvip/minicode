import { defineConfig } from 'vite';
import solidPlugin from 'vite-plugin-solid';
import tailwindcss from '@tailwindcss/vite';
import relativePaths from './scripts/rewrite-paths.mjs';

export default defineConfig({
  base: '/',
  plugins: [solidPlugin(), tailwindcss(), relativePaths()],
  build: {
    outDir: 'dist',
    // Large libs live in public/vendor/; skip gzip size reporting for faster builds.
    reportCompressedSize: false,
  },
  server: {
    port: 5173,
    proxy: {
      '/api': {
        target: 'http://localhost:9595',
        ws: true,
      },
    },
  },
});