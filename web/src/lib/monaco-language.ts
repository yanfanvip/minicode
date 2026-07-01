/** Map backend / highlight.js language ids to Monaco editor language ids. */
export function toMonacoLanguage(language: string | undefined, filePath?: string): string {
  const ext = filePath?.split('.').pop()?.toLowerCase() ?? '';
  if (ext === 'html' || ext === 'htm') return 'html';
  if (ext === 'vue') return 'html';

  switch (language) {
    case 'bash':
      return 'shell';
    case 'xml':
      return 'xml';
    case 'ini':
    case 'latex':
    case 'dockerfile':
    case 'plaintext':
      return 'plaintext';
    default:
      return language || 'plaintext';
  }
}
