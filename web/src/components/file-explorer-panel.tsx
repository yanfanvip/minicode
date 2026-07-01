import FileSlidePanel from './file-slide-panel';
import FileTree from './file-tree';

interface FileExplorerPanelProps {
  open: () => boolean;
  onClose: () => void;
}

export default function FileExplorerPanel(props: FileExplorerPanelProps) {
  return (
    <FileSlidePanel
      open={props.open}
      onClose={props.onClose}
      title="文件浏览"
      zIndex={201}
    >
      <FileTree sidebarMode />
    </FileSlidePanel>
  );
}
