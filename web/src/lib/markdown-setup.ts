import { marked } from 'marked';
import { markedHighlight } from 'marked-highlight';
import { loadScript, loadStylesheet, vendorUrl } from './vendor';

let markdownReady: Promise<void> | null = null;

type KatexGlobal = NonNullable<typeof window.katex> & { default?: NonNullable<typeof window.katex> };

function resolveKatex(): NonNullable<typeof window.katex> {
  const w = window as Window & {
    katex?: KatexGlobal;
    module?: { exports?: KatexGlobal | KatexGlobal['default'] };
  };

  const candidates: Array<NonNullable<typeof window.katex> | undefined> = [
    w.katex?.renderToString ? w.katex : w.katex?.default,
    w.module?.exports && typeof w.module.exports === 'object'
      ? ('renderToString' in w.module.exports
        ? (w.module.exports as NonNullable<typeof window.katex>)
        : (w.module.exports as KatexGlobal).default)
      : undefined,
  ];

  for (const candidate of candidates) {
    if (candidate?.renderToString) {
      w.katex = candidate;
      return candidate;
    }
  }

  throw new Error('katex vendor script did not expose window.katex');
}

function resolveHljs(): NonNullable<typeof window.hljs> {
  const hljs = window.hljs;
  if (!hljs?.highlight) throw new Error('highlight.js vendor script did not expose window.hljs');
  return hljs;
}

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
      try {
        await Promise.all([
          loadScript(vendorUrl('highlight.min.js')),
          loadScript(vendorUrl('katex/katex.min.js')),
          loadStylesheet(vendorUrl('katex/katex-scoped.min.css')),
          loadStylesheet(vendorUrl('highlight-github-dark-dimmed.css')),
        ]);

        configureMarked(resolveHljs(), resolveKatex());
      } catch (err) {
        markdownReady = null;
        throw err;
      }
    })();
  }
  return markdownReady;
}
