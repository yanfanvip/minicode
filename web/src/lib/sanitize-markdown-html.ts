import DOMPurify from 'dompurify';

const STYLE_BLOCK_RE = /<style\b[\s\S]*?<\/style>/gi;

/** Remove tags that browsers may hoist onto the real document when used in innerHTML. */
export function stripDocumentLevelMarkup(html: string): string {
  return html
    .replace(/<body\b([^>]*)>/gi, '<div data-md-fragment$1>')
    .replace(/<\/body>/gi, '</div>')
    .replace(/<\/?(?:html|head|meta|link|base)\b[^>]*>/gi, '')
    .replace(STYLE_BLOCK_RE, '');
}

const PURIFY_OPTIONS: DOMPurify.Config = {
  USE_PROFILES: { html: true, svg: true },
  ADD_ATTR: ['style', 'aria-hidden', 'data-srcdoc-idx', 'data-md-fragment'],
  FORBID_TAGS: [
    'script',
    'iframe',
    'object',
    'embed',
    'form',
    'input',
    'style',
    'link',
    'meta',
    'base',
    'head',
    'html',
    'body',
  ],
};

/** Sanitize rendered markdown HTML so it is safe to assign via innerHTML. */
export function sanitizeMarkdownHtml(html: string): string {
  return DOMPurify.sanitize(stripDocumentLevelMarkup(html), PURIFY_OPTIONS);
}

export type BodyStyleSnapshot = {
  className: string;
  style: string;
};

export function snapshotBodyPresentation(): BodyStyleSnapshot {
  return {
    className: document.body.className,
    style: document.body.getAttribute('style') ?? '',
  };
}

export function restoreBodyPresentation(snapshot: BodyStyleSnapshot): void {
  document.body.className = snapshot.className;
  if (snapshot.style) {
    document.body.setAttribute('style', snapshot.style);
  } else {
    document.body.removeAttribute('style');
  }
}

/** Undo common Tailwind/layout classes leaked onto body via hoisted markup. */
export function scrubLeakedBodyLayout(): void {
  const leaked = [
    'grid',
    'flex',
    'place-items-center',
    'place-items-start',
    'place-items-end',
    'items-center',
    'justify-center',
    'min-h-screen',
    'h-screen',
    'h-full',
    'w-full',
  ];
  if (!document.body.className) return;
  const classes = document.body.className.split(/\s+/).filter(Boolean);
  const cleaned = classes.filter((c) => !leaked.includes(c));
  if (cleaned.length !== classes.length) {
    document.body.className = cleaned.join(' ');
  }
  const style = document.body.getAttribute('style') ?? '';
  if (/place-items\s*:/i.test(style) || /display\s*:\s*(grid|flex)/i.test(style)) {
    document.body.removeAttribute('style');
  }
}
