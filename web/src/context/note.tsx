import { createContext, useContext, type ParentComponent } from 'solid-js';
import { createSignal, createEffect, on } from 'solid-js';
import { type Note, listNotes, createNote as createNoteAPI, deleteNote as deleteNoteAPI, getNote, updateNote as updateNoteAPI } from '../api/client';
import { useServer } from './server';

const DEFAULT_PAGE_SIZE = 12;

interface NoteContextValue {
  notes: () => Note[];
  total: () => number;
  page: () => number;
  pageSize: () => number;
  query: () => string;
  totalPages: () => number;
  loading: () => boolean;
  refresh: (opts?: { page?: number; pageSize?: number; query?: string }) => Promise<void>;
  setPage: (page: number) => Promise<void>;
  setPageSize: (pageSize: number) => Promise<void>;
  setQuery: (query: string) => Promise<void>;
  createNote: (query: string, model?: string | null, sessionId?: string, viewportWidth?: number, viewportHeight?: number) => Promise<Note>;
  createManualNote: () => Promise<Note>;
  updateNote: (id: string, title: string, content: string) => Promise<Note>;
  deleteNote: (id: string) => Promise<void>;
  refreshNote: (id: string) => Promise<Note | null>;
}

const NoteContext = createContext<NoteContextValue>();

export const NoteProvider: ParentComponent = (props) => {
  const server = useServer();
  const [notes, setNotes] = createSignal<Note[]>([]);
  const [total, setTotal] = createSignal(0);
  const [page, setPageSignal] = createSignal(1);
  const [pageSize, setPageSizeSignal] = createSignal(DEFAULT_PAGE_SIZE);
  const [query, setQuerySignal] = createSignal('');
  const [loading, setLoading] = createSignal(false);

  const totalPages = () => Math.max(1, Math.ceil(total() / pageSize()));

  async function refresh(opts: { page?: number; pageSize?: number; query?: string } = {}) {
    const dir = server.directory();
    if (!dir) return;
    const nextPage = opts.page ?? page();
    const nextPageSize = opts.pageSize ?? pageSize();
    const nextQuery = opts.query ?? query();
    setLoading(true);
    try {
      const result = await listNotes({
        directory: dir,
        page: nextPage,
        pageSize: nextPageSize,
        q: nextQuery,
      });
      setNotes(result.items || []);
      setTotal(result.total || 0);
      setPageSignal(result.page || nextPage);
      setPageSizeSignal(result.pageSize || nextPageSize);
      setQuerySignal(nextQuery);
    } catch (e) {
      console.error('refresh notes failed:', e);
    } finally {
      setLoading(false);
    }
  }

  async function setPage(pageNumber: number) {
    await refresh({ page: pageNumber });
  }

  async function setPageSize(nextPageSize: number) {
    await refresh({ page: 1, pageSize: nextPageSize });
  }

  async function setQuery(nextQuery: string) {
    await refresh({ page: 1, query: nextQuery });
  }

  async function createNote(noteQuery: string, model?: string | null, sessionId?: string, viewportWidth?: number, viewportHeight?: number): Promise<Note> {
    setLoading(true);
    try {
      const n = await createNoteAPI(noteQuery, server.directory(), model || undefined, sessionId, viewportWidth, viewportHeight);
      if (page() === 1 && !query()) {
        setNotes((prev) => prev.find((x) => x.id === n.id) ? prev : [n, ...prev].slice(0, pageSize()));
      }
      setTotal((prev) => prev + 1);
      return n;
    } finally {
      setLoading(false);
    }
  }

  async function createManualNote(): Promise<Note> {
    setLoading(true);
    try {
      const n = await createNoteAPI('', server.directory(), undefined, undefined, undefined, undefined, 'manual');
      await refresh({ page: 1, query: '' });
      return n;
    } finally {
      setLoading(false);
    }
  }

  async function updateNote(id: string, title: string, content: string): Promise<Note> {
    const n = await updateNoteAPI(id, title, content);
    setNotes((prev) => prev.map((x) => (x.id === id ? n : x)));
    return n;
  }

  async function deleteNote(id: string) {
    await deleteNoteAPI(id);
    setNotes((prev) => prev.filter((n) => n.id !== id));
    const nextTotal = Math.max(0, total() - 1);
    setTotal(nextTotal);
    const nextTotalPages = Math.max(1, Math.ceil(nextTotal / pageSize()));
    await refresh({ page: Math.min(page(), nextTotalPages) });
  }

  async function refreshNote(id: string): Promise<Note | null> {
    try {
      const n = await getNote(id);
      if (!n) return null;
      setNotes((prev) => {
        const exists = prev.find((x) => x.id === id);
        if (exists) return prev.map((x) => (x.id === id ? n : x));
        return [n, ...prev];
      });
      return n;
    } catch {
      return null;
    }
  }

  // Load notes when directory changes
  createEffect(on(server.directory, (dir) => {
    if (dir) refresh();
  }));

  // React to SSE note events
  createEffect(on(server.eventTick, () => {
    const last = server.lastEvent();
    if (!last) return;

    if (last.type === 'note.created') {
      const n = last.properties as Note | undefined;
      if (n?.id) {
        if (query()) {
          void refresh({ page: 1 });
          return;
        }
        if (page() === 1 && !query()) {
          setNotes((prev) => prev.find((x) => x.id === n.id) ? prev : [n, ...prev].slice(0, pageSize()));
        }
        setTotal((prev) => prev + 1);
      }
      return;
    }

    if (last.type === 'notes.synced' || last.type === 'docindex.built') {
      void refresh();
      return;
    }

    if (last.type === 'note.updated') {
      const sessionId = (last.properties as any)?.sessionId;
      if (!sessionId) return;
      const existing = notes().find((n) => n.sessionId === sessionId);
      if (existing) void refreshNote(existing.id);
      return;
    }

    if (last.type === 'note.deleted') {
      const deletedId = (last.properties as any)?.id;
      if (deletedId) {
        if (query()) {
          void refresh();
          return;
        }
        setNotes((prev) => prev.filter((n) => n.id !== deletedId));
        setTotal((prev) => Math.max(0, prev - 1));
      }
      return;
    }
  }));

  // Refresh on SSE reconnect
  createEffect(on(server.connected, (isConnected) => {
    if (isConnected) void refresh();
  }));

  const value: NoteContextValue = {
    notes,
    total,
    page,
    pageSize,
    query,
    totalPages,
    loading,
    refresh,
    setPage,
    setPageSize,
    setQuery,
    createNote,
    createManualNote,
    updateNote,
    deleteNote,
    refreshNote,
  };

  return (
    <NoteContext.Provider value={value}>
      {props.children}
    </NoteContext.Provider>
  );
};

export function useNote() {
  const ctx = useContext(NoteContext);
  if (!ctx) throw new Error('useNote must be used within NoteProvider');
  return ctx;
}
