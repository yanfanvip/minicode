import { Show } from 'solid-js';
import FileTree from './file-tree';
import FileViewer from './file-viewer';
import FilePreviewPanel from './file-preview-panel';
import { useFileExplorer } from '../context/file-explorer';
import { useMobileNav } from '../context/mobile-nav';

export default function FileExplorerLayout() {
  const explorer = useFileExplorer();
  const mobile = useMobileNav();
  const isMobile = () => mobile.isMobile();

  return (
    <div class="flex flex-col h-full min-h-0 relative">
      <div class="flex flex-1 min-h-0">
        <div
          class={`shrink-0 border-r border-[color:var(--border-subtle)] bg-[color:var(--bg-surface)] min-h-0
            w-full md:w-[260px] lg:w-[280px] flex flex-col`}
        >
          <FileTree sidebarMode={isMobile()} />
        </div>
        <div class="hidden md:flex flex-1 min-w-0 min-h-0 flex-col">
          <FileViewer />
        </div>
      </div>

      <FilePreviewPanel
        open={() => isMobile() && explorer.previewPanelOpen() && !!explorer.selectedPath()}
        onClose={() => explorer.closePreviewPanel()}
      />
    </div>
  );
}
