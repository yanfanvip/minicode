import { defineConfig } from 'vite';
import solidPlugin from 'vite-plugin-solid';
import tailwindcss from '@tailwindcss/vite';

export default defineConfig({
  base: './',
  plugins: [solidPlugin(), tailwindcss()],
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