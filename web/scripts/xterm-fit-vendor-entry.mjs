import { FitAddon } from '@xterm/addon-fit';

// Side-effect only: esbuild IIFE `globalName` would otherwise overwrite this with
// `{ default: FitAddon }`, making `new FitAddon()` throw "is not a constructor".
globalThis.FitAddon = FitAddon;
