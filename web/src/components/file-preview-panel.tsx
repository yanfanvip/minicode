import FileSlidePanel from './file-slide-panel';
import FileViewer from './file-viewer';
import { useFileExplorer } from '../context/file-explorer';

interface FilePreviewPanelProps {
  open: () => boolean;
  onClose: () => void;
}

export default function FilePreviewPanel(props: FilePreviewPanelProps) {
  const explorer = useFileExplorer();
  const fileName = () => {
    const p = explorer.selectedPath();
    if (!p) return '文件预览';
    return p.split('/').pop() || p;
  };

  return (
    <FileSlidePanel
      open={props.open}
      onClose={props.onClose}
      title={fileName()}
      zIndex={202}
      hideHeader
    >
      <FileViewer showClose onClose={props.onClose} />
    </FileSlidePanel>
  );
}
