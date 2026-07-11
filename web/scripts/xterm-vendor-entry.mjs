import { Terminal } from '@xterm/xterm';

// Side-effect only: avoid esbuild IIFE globalName wrapping the export as a namespace object.
globalThis.Terminal = Terminal;
