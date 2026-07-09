import katex from 'katex';

// Ensure a stable browser global even if other scripts define `module`.
globalThis.katex = katex;

export default katex;
