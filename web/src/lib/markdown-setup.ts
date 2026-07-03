import { marked } from 'marked';
import { markedHighlight } from 'marked-highlight';
import { loadScript, loadStylesheet, vendorUrl } from './vendor';

let markdownReady: Promise<void> | null = null;

function configureMarked(
  hljs: NonNullable<typeof window.hljs>,
  katex: NonNullable<typeof window.katex>,
): void {
  marked.use({
    extensions: [
      {
        name: 'blockMath',
        level: 'block' as const,
        start(src: string) { return src.indexOf('$$'); },
        tokenizer(src: string) {
          const match = /^\$\$([\s\S]+?)\$\$/.exec(src);
          if (match) return { type: 'blockMath', raw: match[0], text: match[1].trim() };
        },
        renderer(token: { text: string }) {
          try {
            return `<div class="math-block">${katex.renderToString(token.text, { displayMode: true, throwOnError: false, output: 'html' })}</div>\n`;
          } catch {
            return `<div class="math-block">${token.text}</div>\n`;
          }
        },
      },
      {
        name: 'inlineMath',
        level: 'inline' as const,
        start(src: string) { return src.indexOf('$'); },
        tokenizer(src: string) {
          const match = /^\$(?!\$)((?:[^$\n]|\\.)+?)\$/.exec(src);
          if (match) return { type: 'inlineMath', raw: match[0], text: match[1].trim() };
        },
        renderer(token: { text: string }) {
          try {
            return katex.renderToString(token.text, { displayMode: false, throwOnError: false, output: 'html' });
          } catch {
            return `<span class="math-inline">${token.text}</span>`;
          }
        },
      },
    ],
  });

  marked.use(
    markedHighlight({
      emptyLangClass: 'hljs',
      langPrefix: 'hljs language-',
      highlight(code, lang) {
        const language = hljs.getLanguage(lang) ? lang : 'plaintext';
        return hljs.highlight(code, { language }).value;
      },
    }),
  );

  marked.setOptions({
    breaks: true,
    gfm: true,
  });
}

/** Load highlight.js + KaTeX from vendor/ and configure marked once. */
export function ensureMarkdownReady(): Promise<void> {
  if (!markdownReady) {
    markdownReady = (async () => {
      await Promise.all([
        loadScript(vendorUrl('highlight.min.js')),
        loadScript(vendorUrl('katex/katex.min.js')),
        loadStylesheet(vendorUrl('katex/katex.min.css')),
        loadStylesheet(vendorUrl('highlight-github-dark-dimmed.css')),
      ]);

      const hljs = window.hljs;
      const katex = window.katex;
      if (!hljs) throw new Error('highlight.js vendor script did not expose window.hljs');
      if (!katex) throw new Error('katex vendor script did not expose window.katex');

      configureMarked(hljs, katex);
    })();
  }
  return markdownReady;
}
