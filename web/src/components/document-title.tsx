import { createEffect } from 'solid-js';
import { useServer } from '../context/server';
import { useSession } from '../context/session';
import { usePlan } from '../context/plan';

/** Extract the last folder name from a workspace path (works for both Windows and Unix). */
function getFolderName(dir: string): string {
  if (!dir) return '';
  const parts = dir.replace(/\\/g, '/').split('/').filter(Boolean);
  return parts[parts.length - 1] || '';
}

const NORMAL_FAVICON =
  "data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 100 100' fill='none'%3E%3Crect width='100' height='100' rx='20' fill='%233b82f6'/%3E%3Ctext x='50' y='68' text-anchor='middle' fill='white' font-size='50' font-weight='bold' font-family='monospace'%3E%26gt;_%3C/text%3E%3C/svg%3E";

const GENERATING_FAVICON =
  "data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 100 100' fill='none'%3E%3Crect width='100' height='100' rx='20' fill='%23f59e0b'/%3E%3Ctext x='50' y='68' text-anchor='middle' fill='white' font-size='50' font-weight='bold' font-family='monospace'%3E%26gt;_%3C/text%3E%3C/svg%3E";

/**
 * Reactive component that keeps the browser tab title and favicon in sync
 * with the current workspace name and generation status.
 *
 * - Title: `[🔄 ]<folderName> - MiniCode`
 *   - 🔄 prefix appears while the agent is generating or tools are running.
 * - Favicon: swaps between blue (idle) and amber (generating).
 */
export default function DocumentTitle() {
  const server = useServer();
  const session = useSession();
  const plan = usePlan();

  createEffect(() => {
    const folderName = getFolderName(server.directory());
    const isGenerating = session.loading() || session.hasRunningTools() || plan.planning();

    const prefix = isGenerating ? '🔄 ' : '';
    document.title = folderName
      ? `${prefix}${folderName} - MiniCode`
      : `${prefix}MiniCode`;

    // Swap favicon to reflect generation status
    const link = document.querySelector("link[rel='icon']") as HTMLLinkElement | null;
    if (link) {
      link.href = isGenerating ? GENERATING_FAVICON : NORMAL_FAVICON;
    }
  });

  return null;
}
