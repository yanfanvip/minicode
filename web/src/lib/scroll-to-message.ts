const HIGHLIGHT_CLASS = 'message-highlight';

/** Scroll so the message is at the top of the nearest scrollport ("从当条开始展示"). */
export function scrollToMessage(messageId: string): boolean {
  const el = document.querySelector(`[data-message-id="${messageId}"]`);
  if (!el) return false;

  el.scrollIntoView({ behavior: 'instant', block: 'start' });
  el.classList.add(HIGHLIGHT_CLASS);
  window.setTimeout(() => el.classList.remove(HIGHLIGHT_CLASS), 2000);
  return true;
}
