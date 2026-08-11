import { createContext, useContext, type ParentComponent } from 'solid-js';
import { createSignal, createEffect, on, onCleanup } from 'solid-js';
import {
  type FileEntry,
  type FileContent,
  listFileEntries,
  getFileContent,
  getFileStat,
  saveFileContent,
  searchFiles,
  deleteFile,
  moveFile,
} from '../api/client';
import { useServer } from './server';

const POLL_INTERVAL_MS = 1000;

interface FileExplorerContextValue {
  selectedPath: () => string | null;
  expandedPaths: () => Set<string>;
  entriesCache: () => Map<string, FileEntry[]>;
  content: () => FileContent | null;
  loadingContent: () => boolean;
  loadingEntries: () => boolean;
  error: () => string | null;
  searchResults: () => FileEntry[] | null;
  previewPanelOpen: () => boolean;
  contentStale: () => boolean;
  editorValue: () => string;
  dirtyPaths: () => Set<string>;
  isDirty: () => boolean;
  savingContent: () => boolean;
  selectPath: (path: string | null) => void;
  selectPathForPreview: (path: string) => void;
  openPreviewPanel: () => void;
  closePreviewPanel: () => void;
  closeAllPanels: () => void;
  confirmPreview: () => Promise<void>;
  updateDraft: (value: string) => void;
  saveContent: () => Promise<void>;
  toggleExpand: (path: string) => Promise<void>;
  loadRoot: () => Promise<void>;
  loadContent: (path: string, confirmed?: boolean) => Promise<void>;
  refreshContent: () => Promise<void>;
  runSearch: (q: string) => Promise<void>;
  clearSearch: () => void;
  clearError: () => void;
  clearCache: () => void;
  deleteEntry: (path: string) => Promise<void>;
  moveEntry: (source: string, destination: string) => Promise<void>;
  reset: () => void;
}

const FileExplorerContext = createContext<FileExplorerContextValue>();

export const FileExplorerProvider: ParentComponent = (props) => {
  const server = useServer();
  const [selectedPath, setSelectedPath] = createSignal<string | null>(null);
  const [expandedPaths, setExpandedPaths] = createSignal<Set<string>>(new Set(['']));
  const [entriesCache, setEntriesCache] = createSignal<Map<string, FileEntry[]>>(new Map());
  const [content, setContent] = createSignal<FileContent | null>(null);
  const [loadingContent, setLoadingContent] = createSignal(false);
  const [error, setError] = createSignal<string | null>(null);
  const [searchResults, setSearchResults] = createSignal<FileEntry[] | null>(null);
  const [previewPanelOpen, setPreviewPanelOpen] = createSignal(false);
  const [confirmedLargePaths, setConfirmedLargePaths] = createSignal<Set<string>>(new Set());
  const [contentStale, setContentStale] = createSignal(false);
  const [loadingEntries, setLoadingEntries] = createSignal(false);
  const [editorValue, setEditorValue] = createSignal('');
  const [draftsByPath, setDraftsByPath] = createSignal<Map<string, string>>(new Map());
  const [dirtyPaths, setDirtyPaths] = createSignal<Set<string>>(new Set());
  const [savingContent, setSavingContent] = createSignal(false);

  const isDirty = () => {
    const path = selectedPath();
    return !!path && dirtyPaths().has(path);
  };

  const reset = () => {
    setSelectedPath(null);
    setPreviewPanelOpen(false);
    setExpandedPaths(new Set<string>(['']));
    setEntriesCache(new Map());
    setContent(null);
    setEditorValue('');
    setDraftsByPath(new Map());
    setDirtyPaths(new Set<string>());
    setError(null);
    setSearchResults(null);
    setConfirmedLargePaths(new Set<string>());
    setContentStale(false);
  };

  createEffect(on(server.directory, () => {
    reset();
    void loadRoot();
  }));

  async function fetchEntries(path: string): Promise<FileEntry[]> {
    const key = path || '';
    const cached = entriesCache().get(key);
    if (cached) return cached;

    setLoadingEntries(true);
    setError(null);
    try {
      const entries = await listFileEntries(path || undefined);
      setEntriesCache((prev) => {
        const next = new Map(prev);
        next.set(key, entries);
        return next;
      });
      return entries;
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e);
      setError(msg);
      return [];
    } finally {
      setLoadingEntries(false);
    }
  }

  async function loadRoot() {
    if (!server.directory()) return;
    await fetchEntries('');
  }

  async function toggleExpand(path: string) {
    const expanded = expandedPaths();
    const next = new Set(expanded);
    if (next.has(path)) {
      next.delete(path);
    } else {
      next.add(path);
      await fetchEntries(path);
    }
    setExpandedPaths(next);
  }

  function isConfirmedForPath(path: string): boolean {
    return confirmedLargePaths().has(path);
  }

  async function loadContent(path: string, confirmed = false, silent = false) {
    const useConfirm = confirmed || isConfirmedForPath(path);
    if (!silent) {
      setLoadingContent(true);
      setError(null);
    }
    try {
      const c = await getFileContent(path, undefined, undefined, useConfirm);
      setContent(c);
      if (dirtyPaths().has(path)) {
        setEditorValue(draftsByPath().get(path) ?? c.content ?? '');
      } else {
        setEditorValue(c.content || '');
      }
      setContentStale(false);
      if (c.content && c.needsConfirm === false) {
        // no-op
      }
    } catch (e) {
      if (!silent) {
        const msg = e instanceof Error ? e.message : String(e);
        setError(msg);
        setContent(null);
      }
    } finally {
      if (!silent) {
        setLoadingContent(false);
      }
    }
  }

  async function confirmPreview() {
    const path = selectedPath();
    if (!path) return;
    setConfirmedLargePaths((prev) => {
      const next = new Set(prev);
      next.add(path);
      return next;
    });
    await loadContent(path, true);
  }

  async function refreshContent() {
    const path = selectedPath();
    if (!path) return;
    setDirtyPaths((prev) => {
      const next = new Set(prev);
      next.delete(path);
      return next;
    });
    setDraftsByPath((prev) => {
      const next = new Map(prev);
      next.delete(path);
      return next;
    });
    await loadContent(path, isConfirmedForPath(path));
  }

  function updateDraft(value: string) {
    const path = selectedPath();
    const c = content();
    setEditorValue(value);
    if (!path || !c || c.path !== path) return;

    setDraftsByPath((prev) => {
      const next = new Map(prev);
      if (value !== c.content) {
        next.set(path, value);
      } else {
        next.delete(path);
      }
      return next;
    });
    setDirtyPaths((prev) => {
      const next = new Set(prev);
      if (value !== c.content) {
        next.add(path);
      } else {
        next.delete(path);
      }
      return next;
    });
  }

  function updateEntrySize(path: string, size: number) {
    const parts = path.split('/');
    parts.pop();
    const parent = parts.join('/');
    setEntriesCache((prev) => {
      const entries = prev.get(parent);
      if (!entries) return prev;
      const next = new Map(prev);
      next.set(parent, entries.map((entry) => (
        entry.path === path ? { ...entry, size } : entry
      )));
      return next;
    });
  }

  async function saveContent() {
    const path = selectedPath();
    const c = content();
    if (!path || !c || !isDirty() || savingContent()) return;

    setSavingContent(true);
    setError(null);
    try {
      const draft = editorValue();
      const stat = await saveFileContent(path, draft);
      setContent({
        ...c,
        content: draft,
        size: stat.size,
        modTime: stat.modTime,
        totalLines: draft.length === 0 ? 1 : draft.split('\n').length,
        binary: false,
        tooLarge: false,
        needsConfirm: false,
      });
      setDirtyPaths((prev) => {
        const next = new Set(prev);
        next.delete(path);
        return next;
      });
      setDraftsByPath((prev) => {
        const next = new Map(prev);
        next.delete(path);
        return next;
      });
      updateEntrySize(path, stat.size);
      setContentStale(false);
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e);
      setError(msg);
    } finally {
      setSavingContent(false);
    }
  }

  function selectPath(path: string | null) {
    setSelectedPath(path);
    setSearchResults(null);
    setContentStale(false);
    if (path) {
      void loadContent(path);
    } else {
      setContent(null);
      setEditorValue('');
      setPreviewPanelOpen(false);
    }
  }

  function selectPathForPreview(path: string) {
    selectPath(path);
    setPreviewPanelOpen(true);
  }

  function openPreviewPanel() {
    if (selectedPath()) setPreviewPanelOpen(true);
  }

  function closePreviewPanel() {
    setPreviewPanelOpen(false);
  }

  function closeAllPanels() {
    setPreviewPanelOpen(false);
    selectPath(null);
  }

  async function runSearch(q: string) {
    const trimmed = q.trim();
    if (!trimmed) {
      setSearchResults(null);
      return;
    }
    setError(null);
    try {
      const results = await searchFiles(trimmed);
      setSearchResults(results);
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e);
      setError(msg);
      setSearchResults([]);
    }
  }

  function clearSearch() {
    setSearchResults(null);
  }

  function clearError() {
    setError(null);
  }

  function clearCache() {
    setEntriesCache(new Map());
    setExpandedPaths(new Set<string>(['']));
  }

  function invalidateParentCache(childPath: string) {
    const parts = childPath.split('/');
    parts.pop();
    const parent = parts.join('/');
    setEntriesCache((prev) => {
      const next = new Map(prev);
      next.delete(parent);
      return next;
    });
    setExpandedPaths((prev) => {
      const next = new Set(prev);
      next.delete(parent);
      return next;
    });
  }

  async function deleteEntry(path: string) {
    setError(null);
    try {
      await deleteFile(path);
      // If the deleted path is currently selected, clear selection.
      if (selectedPath() === path || selectedPath()?.startsWith(path + '/')) {
        setSelectedPath(null);
        setContent(null);
        setEditorValue('');
        setPreviewPanelOpen(false);
      }
      invalidateParentCache(path);
      // Reload root if parent cache cleared.
      await loadRoot();
      // If a parent path is expanded, re-fetch its entries.
      const parts = path.split('/');
      let acc = '';
      for (let i = 0; i < parts.length - 1; i++) {
        acc = acc ? `${acc}/${parts[i]}` : parts[i];
        if (expandedPaths().has(acc)) {
          setEntriesCache((prev) => {
            const next = new Map(prev);
            next.delete(acc);
            return next;
          });
          await fetchEntries(acc);
        }
      }
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e);
      setError(msg);
      throw e;
    }
  }

  async function moveEntry(source: string, destination: string) {
    setError(null);
    try {
      await moveFile(source, destination);
      // If the moved path is currently selected, update selection.
      if (selectedPath() === source || selectedPath()?.startsWith(source + '/')) {
        setSelectedPath(null);
        setContent(null);
        setEditorValue('');
        setPreviewPanelOpen(false);
      }
      invalidateParentCache(source);
      // Also invalidate destination parent in case it differs.
      const dstParts = destination.split('/');
      dstParts.pop();
      const dstParent = dstParts.join('/');
      if (dstParent !== source.split('/').slice(0, -1).join('/')) {
        invalidateParentCache(destination);
      }
      await loadRoot();
      // Re-expand affected paths.
      const allParents = new Set<string>();
      const srcParts = source.split('/');
      srcParts.pop();
      let acc = '';
      for (const part of srcParts) {
        acc = acc ? `${acc}/${part}` : part;
        allParents.add(acc);
      }
      const dstParentParts = destination.split('/');
      dstParentParts.pop();
      acc = '';
      for (const part of dstParentParts) {
        acc = acc ? `${acc}/${part}` : part;
        allParents.add(acc);
      }
      for (const p of allParents) {
        if (expandedPaths().has(p)) {
          setEntriesCache((prev) => {
            const next = new Map(prev);
            next.delete(p);
            return next;
          });
          await fetchEntries(p);
        }
      }
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e);
      setError(msg);
      throw e;
    }
  }

  // Poll open file for external changes every second.
  createEffect(() => {
    const path = selectedPath();
    const c = content();
    if (!path) return;

    let lastMod = c?.path === path ? (c.modTime ?? 0) : 0;
    let lastSize = c?.path === path ? (c.size ?? 0) : 0;

    const timer = setInterval(() => {
      void (async () => {
        try {
          const stat = await getFileStat(path);
          if (stat.modTime === lastMod && stat.size === lastSize) return;

          lastMod = stat.modTime;
          lastSize = stat.size;

          const c = content();
          if (dirtyPaths().has(path)) {
            setContentStale(true);
            return;
          }

          const canReload =
            !stat.binary &&
            !stat.tooLarge &&
            (!stat.needsConfirm || isConfirmedForPath(path));

          if (canReload && c?.content) {
            await loadContent(path, true, true);
            setContentStale(true);
            window.setTimeout(() => setContentStale(false), 2500);
          } else {
            await loadContent(path, isConfirmedForPath(path));
          }
        } catch {
          // ignore transient poll errors
        }
      })();
    }, POLL_INTERVAL_MS);

    onCleanup(() => clearInterval(timer));
  });

  const value: FileExplorerContextValue = {
    selectedPath,
    expandedPaths,
    entriesCache,
    content,
    loadingContent,
    loadingEntries,
    error,
    searchResults,
    previewPanelOpen,
    contentStale,
    editorValue,
    dirtyPaths,
    isDirty,
    savingContent,
    selectPath,
    selectPathForPreview,
    openPreviewPanel,
    closePreviewPanel,
    closeAllPanels,
    confirmPreview,
    updateDraft,
    saveContent,
    toggleExpand,
    loadRoot,
    loadContent,
    refreshContent,
    runSearch,
    clearSearch,
    clearError,
    clearCache,
    deleteEntry,
    moveEntry,
    reset,
  };

  return (
    <FileExplorerContext.Provider value={value}>
      {props.children}
    </FileExplorerContext.Provider>
  );
};

export function useFileExplorer(): FileExplorerContextValue {
  const ctx = useContext(FileExplorerContext);
  if (!ctx) {
    throw new Error('useFileExplorer must be used within FileExplorerProvider');
  }
  return ctx;
}
