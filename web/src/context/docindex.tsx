import { createContext, useContext, type ParentComponent } from 'solid-js';
import { createSignal, createEffect, on } from 'solid-js';
import {
  type DocSummary,
  getDocIndexBuildStatus, buildDocIndex, getIndexedDocs,
} from '../api/client';
import { useServer } from './server';

interface IndexProgress {
  total: number;
  completed: number;
  failed: number;
  percent: number;
}

interface DocIndexContextValue {
  docs: () => DocSummary[];
  loading: () => boolean;
  building: () => boolean;
  refresh: () => Promise<void>;
  build: (rebuild?: boolean) => Promise<void>;
  progress: () => IndexProgress | null;
}

const DocIndexContext = createContext<DocIndexContextValue>();

export const DocIndexProvider: ParentComponent = (props) => {
  const server = useServer();
  const [docs, setDocs] = createSignal<DocSummary[]>([]);
  const [loading, setLoading] = createSignal(false);
  const [building, setBuilding] = createSignal(false);
  const [progress, setProgress] = createSignal<IndexProgress | null>(null);

  let progressTimer: ReturnType<typeof setInterval> | null = null;

  function startProgressPolling() {
    stopProgressPolling();
    progressTimer = setInterval(async () => {
      try {
        const status = await getDocIndexBuildStatus();
        if (status.running) {
          setProgress({
            total: status.total ?? 0,
            completed: status.completed ?? 0,
            failed: status.failed ?? 0,
            percent: status.percent ?? 0,
          });
        } else if (building()) {
          setBuilding(false);
          setProgress(null);
          stopProgressPolling();
          refresh();
        }
      } catch {
        // ignore polling errors
      }
    }, 1000);
  }

  function stopProgressPolling() {
    if (progressTimer !== null) {
      clearInterval(progressTimer);
      progressTimer = null;
    }
  }

  async function build(rebuild = false) {
    if (building()) return;
    setBuilding(true);
    setProgress({ total: 0, completed: 0, failed: 0, percent: 0 });
    startProgressPolling();
    try {
      await buildDocIndex(server.directory() || undefined, rebuild);
    } catch (e) {
      console.error('start docindex build failed:', e);
      setBuilding(false);
      setProgress(null);
      stopProgressPolling();
    }
  }

  async function refresh() {
    const dir = server.directory();
    if (!dir) return;
    setLoading(true);
    try {
      const d = await getIndexedDocs(dir);
      setDocs(d || []);
    } catch (e) {
      console.error('docindex refresh failed:', e);
    } finally {
      setLoading(false);
    }
  }

  // Load when directory changes
  createEffect(on(server.directory, (dir) => {
    if (dir) refresh();
  }));

  // Refresh on SSE reconnect; always check build status on reconnect for crash recovery.
  createEffect(on(server.connected, (isConnected) => {
    if (!isConnected) return;
    refresh();
    getDocIndexBuildStatus()
      .then((status) => {
        if (status.running) {
          setBuilding(true);
          setProgress({
            total: status.total ?? 0,
            completed: status.completed ?? 0,
            failed: status.failed ?? 0,
            percent: status.percent ?? 0,
          });
          startProgressPolling();
        } else if (building()) {
          setBuilding(false);
          setProgress(null);
          stopProgressPolling();
        }
      })
      .catch((e) => console.error('docindex: build status check failed:', e));
  }, { defer: true }));

  // When the build finishes, refresh doc list and clear building state
  createEffect(on(server.eventTick, () => {
    const last = server.lastEvent();
    if (!last || last.type !== 'docindex.built') return;
    setBuilding(false);
    setProgress(null);
    stopProgressPolling();
    refresh();
  }));

  // Also listen for progress events via SSE for real-time updates
  createEffect(on(server.eventTick, () => {
    const last = server.lastEvent();
    if (!last || last.type !== 'docindex.progress') return;
    const props = last.properties;
    if (props) {
      const total = typeof props.total === 'number' ? props.total : 0;
      const completed = typeof props.completed === 'number' ? props.completed : 0;
      const failed = typeof props.failed === 'number' ? props.failed : 0;
      const percent = total > 0 ? Math.round(((completed + failed) / total) * 100) : 0;
      setProgress({ total, completed, failed, percent });

      if (props.phase === 'done') {
        setBuilding(false);
        setProgress(null);
        stopProgressPolling();
        refresh();
      }
    }
  }));

  const value: DocIndexContextValue = {
    docs,
    loading,
    building,
    refresh,
    build,
    progress,
  };

  return (
    <DocIndexContext.Provider value={value}>
      {props.children}
    </DocIndexContext.Provider>
  );
};

export function useDocIndex() {
  const ctx = useContext(DocIndexContext);
  if (!ctx) throw new Error('useDocIndex must be used within DocIndexProvider');
  return ctx;
}
