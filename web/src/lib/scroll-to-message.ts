const HIGHLIGHT_CLASS = 'message-highlight';

export function scrollToMessage(messageId: string): boolean {
  const el = document.querySelector(`[data-message-id="${messageId}"]`);
  if (!el) return false;

  el.scrollIntoView({ behavior: 'smooth', block: 'center' });
  el.classList.add(HIGHLIGHT_CLASS);
  window.setTimeout(() => el.classList.remove(HIGHLIGHT_CLASS), 2000);
  return true;
}
