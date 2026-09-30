import { useNavigate } from '@solidjs/router';
import { createSignal, createEffect, For, Show, onMount, onCleanup } from 'solid-js';
import { useSession } from '../context/session';
import { useServer } from '../context/server';
import SessionSidebar from '../components/session-sidebar';
import MobileHeader from '../components/mobile-header';
import ModelSelector from '../components/model-selector';
import ModeSelector from '../components/mode-selector';
import ReasoningModeSelector from '../components/reasoning-mode-selector';

interface PendingFile {
  fileName: string;
  mediaType: string;
  data: string; // base64
  size: number;
}

function fileToPending(file: File): Promise<PendingFile> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => {
      const data = String(reader.result || '');
      const comma = data.indexOf(',');
      const base64 = comma >= 0 ? data.slice(comma + 1) : data;
      resolve({ fileName: file.name, mediaType: file.type || 'application/octet-stream', data: base64, size: file.size });
    };
    reader.onerror = reject;
    reader.readAsDataURL(file);
  });
}

const SUGGESTIONS: string[] = [
  '解释此代码库',
  '查找并修复 bug',
  '为模块编写测试',
  '重构以提高可读性',
];

export default function Home() {
  return <HomeContent />;
}

function HomeContent() {
  const session = useSession();
  const server = useServer();
  const navigate = useNavigate();

  const [text, setText] = createSignal('');
  const [submitting, setSubmitting] = createSignal(false);
  const [pendingFiles, setPendingFiles] = createSignal<PendingFile[]>([]);
  const [dragOver, setDragOver] = createSignal(false);
  let textareaRef: HTMLTextAreaElement | undefined;
  let fileInputRef: HTMLInputElement | undefined;

  const MAX_FILES = 20;

  const addFiles = async (list: FileList | File[] | null) => {
    if (!list) return;
    const files = Array.from(list).slice(0, MAX_FILES - pendingFiles().length);
    if (files.length === 0) return;
    const converted = await Promise.all(files.map(fileToPending));
    setPendingFiles((prev) => [...prev, ...converted].slice(0, MAX_FILES));
  };

  const removeFile = (fileName: string) => {
    setPendingFiles((prev) => prev.filter((f) => f.fileName !== fileName));
  };

  const handlePaste = (e: ClipboardEvent) => {
    const items = e.clipboardData?.items || [];
    const files: File[] = [];
    for (const item of items) {
      if (item.kind === 'file') {
        const f = item.getAsFile();
        if (f) files.push(f);
      }
    }
    if (files.length > 0) {
      e.preventDefault();
      addFiles(files);
    }
  };

  onMount(() => {
    textareaRef?.focus();
    document.addEventListener('paste', handlePaste);
  });
  onCleanup(() => {
    document.removeEventListener('paste', handlePaste);
  });

  // Auto-resize textarea
  createEffect(() => {
    text();
    if (textareaRef) {
      textareaRef.style.height = 'auto';
      textareaRef.style.height = Math.min(Math.max(textareaRef.scrollHeight, 56), 280) + 'px';
    }
  });

  const startSession = async (content: string, files?: PendingFile[]) => {
    if (submitting()) return;
    const trimmed = content.trim();
    if (!trimmed && (!files || files.length === 0)) return;
    setSubmitting(true);
    try {
      const sess = await session.newSession(undefined, session.sessionMode());
      // Navigate first so the session context is active, then prompt
      navigate(`/session/${sess.id}`);
      // Wait a tick for the route to settle, then send the prompt
      // through the session context (which handles loading state, polling, etc.)
      const files = pendingFiles();
      setPendingFiles([]);
      requestAnimationFrame(() => {
        session.prompt(trimmed, files.length > 0 ? files : undefined).catch((e) => {
          console.error('prompt failed:', e);
        });
      });
    } catch (e) {
      console.error('start session failed:', e);
      setSubmitting(false);
    }
  };

  const handleSubmit = (e: Event) => {
    e.preventDefault();
    startSession(text(), pendingFiles());
  };

  const handleKeyDown = (e: KeyboardEvent) => {
    if (e.key === 'Enter' && !e.shiftKey && !e.metaKey && !e.ctrlKey) {
      e.preventDefault();
      handleSubmit(e);
    }
  };

  const canSend = () => !submitting() && (text().trim().length > 0 || pendingFiles().length > 0);

  return (
    <div class="app-page">
      <SessionSidebar />

      <div class="app-main overflow-hidden relative bg-[color:var(--bg-base)]">
        <MobileHeader title="MiniCode" />

        <div class="relative flex-1 app-scroll-y flex flex-col">
          <div class="flex-1 flex flex-col items-center justify-center w-full max-w-5xl mx-auto px-3 sm:px-4 md:px-6 pb-20 sm:pb-24">
            {/* Brand */}
            <div class="mb-8 flex flex-col items-center">
              <div class="w-11 h-11 rounded-2xl bg-[color:var(--accent)] flex items-center justify-center shadow-lg ring-1 ring-white/10 mb-4">
                <svg class="w-5 h-5 text-[color:var(--on-primary)]" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.4">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M13 10V3L4 14h7v7l9-11h-7z" />
                </svg>
              </div>
              <h1 class="text-[26px] md:text-[28px] font-semibold tracking-tight text-zinc-50 text-center">
                有什么可以帮您？
              </h1>
            </div>

            {/* Prompt input */}
            <form onSubmit={handleSubmit} class="w-full">
              <div class="rounded-2xl border bg-[color:var(--bg-surface)] shadow-lg shadow-black/30 transition
                          focus-within:border-[color:var(--border-strong)]
                          ${dragOver() ? 'border-[color:var(--accent)] ring-2 ring-[color:var(--accent-ring)]' : 'border-[color:var(--border-default)]'}"
                onDragOver={(e) => { e.preventDefault(); setDragOver(true); }}
                onDragLeave={(e) => { e.preventDefault(); setDragOver(false); }}
                onDrop={(e) => {
                  e.preventDefault();
                  setDragOver(false);
                  addFiles(e.dataTransfer?.files || null);
                }}
              >
                <Show when={pendingFiles().length > 0}>
                  <div class="flex flex-wrap gap-2 px-3 pt-2.5 pb-1">
                    <For each={pendingFiles()}>
                      {(f) => (
                        <div class="group relative h-14 w-14 rounded-lg overflow-hidden border border-[color:var(--border-subtle)] bg-[color:var(--bg-elevated)] flex items-center justify-center">
                          <Show when={f.mediaType.startsWith('image/')} fallback={
                            <svg class="w-5 h-5 text-zinc-500" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
                              <path stroke-linecap="round" stroke-linejoin="round" d="M9 12h6m-6 4h6m2 5H7a2 2 0 01-2-2V5a2 2 0 012-2h5.586a1 1 0 01.707.293l5.414 5.414a1 1 0 01.293.707V19a2 2 0 01-2 2z" />
                            </svg>
                          }>
                            <img src={`data:${f.mediaType};base64,${f.data}`} alt={f.fileName} class="w-full h-full object-cover" />
                          </Show>
                          <button
                            type="button"
                            onClick={() => removeFile(f.fileName)}
                            class="absolute top-0.5 right-0.5 w-4 h-4 rounded-full bg-black/70 text-white flex items-center justify-center opacity-0 group-hover:opacity-100 transition"
                            title="移除"
                          >
                            <svg class="w-2.5 h-2.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.5">
                              <path stroke-linecap="round" stroke-linejoin="round" d="M6 18L18 6M6 6l12 12" />
                            </svg>
                          </button>
                        </div>
                      )}
                    </For>
                  </div>
                </Show>
                <textarea
                  ref={textareaRef}
                  value={text()}
                  onInput={(e) => setText(e.currentTarget.value)}
                  onKeyDown={handleKeyDown}
                  placeholder="向 MiniCode 发送消息…"
                  disabled={submitting()}
                  rows={2}
                  class="block w-full resize-none bg-transparent px-4 sm:px-5 pt-4 pb-2 text-[15px] text-zinc-100
                         placeholder-zinc-500 focus:outline-none disabled:opacity-60
                         min-h-[56px] max-h-[280px] leading-relaxed"
                />
                <div class="flex flex-nowrap sm:flex-wrap items-center gap-2 px-3 pb-2.5 pt-1">
                  <ModeSelector
                    selectedMode={session.sessionMode}
                    onSelect={(mode) => session.selectMode(mode)}
                    disabled={() => submitting()}
                  />
                  <ModelSelector />
                  <ReasoningModeSelector
                    ui={session.reasoningUI}
                    value={session.reasoningMode}
                    onChange={session.setReasoningMode}
                    disabled={() => submitting()}
                  />
                  <button
                    type="button"
                    onClick={() => fileInputRef?.click()}
                    disabled={submitting()}
                    class="h-8 w-8 rounded-lg flex items-center justify-center text-zinc-500 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)] transition-colors disabled:opacity-50"
                    title="上传文件 / 图片（可拖拽或粘贴）"
                  >
                    <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
                      <path stroke-linecap="round" stroke-linejoin="round" d="M15.172 7l-6.586 6.586a2 2 0 102.828 2.828l6.414-6.586a4 4 0 00-5.656-5.656l-6.415 6.585a6 6 0 108.486 8.486L20.5 13" />
                    </svg>
                  </button>
                  <input
                    ref={fileInputRef}
                    type="file"
                    multiple
                    class="hidden"
                    onChange={(e) => { addFiles(e.currentTarget.files); e.currentTarget.value = ''; }}
                  />
                  <div class="flex-1" />
                  <button
                    type="submit"
                    disabled={!canSend()}
                    title={canSend() ? '发送（Enter）' : '输入消息'}
                    class={`h-9 w-9 rounded-xl flex items-center justify-center transition-all shrink-0
                      ${canSend()
                        ? 'bg-[color:var(--accent)] hover:bg-[color:var(--accent-hover)] text-[color:var(--on-primary)] shadow-sm'
                        : 'bg-[color:var(--bg-elevated)] text-zinc-600 cursor-not-allowed'
                      }`}
                  >
                    <Show
                      when={!submitting()}
                      fallback={
                        <svg class="w-4 h-4 animate-spin" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.5">
                          <path stroke-linecap="round" stroke-linejoin="round" d="M12 4v4m0 8v4m8-8h-4M8 12H4m13.657-5.657l-2.829 2.829M9.172 14.828l-2.829 2.829m11.314 0l-2.829-2.829M9.172 9.172L6.343 6.343" />
                        </svg>
                      }
                    >
                      <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.4">
                        <path stroke-linecap="round" stroke-linejoin="round" d="M12 19V5m0 0l-6 6m6-6l6 6" />
                      </svg>
                    </Show>
                  </button>
                </div>
              </div>
            </form>

            {/* Suggestion chips */}
            <div class="mt-5 flex flex-wrap items-center justify-center gap-2">
              <For each={SUGGESTIONS}>
                {(s) => (
                  <button
                    type="button"
                    onClick={() => {
                      setText(s);
                      textareaRef?.focus();
                    }}
                    class="h-8 px-3 rounded-full border border-[color:var(--border-subtle)]
                           bg-[color:var(--bg-surface)]/60 hover:border-[color:var(--accent)]
                           hover:bg-[color:var(--accent-soft)] text-[12px] text-zinc-400 hover:text-[color:var(--accent)]
                           transition"
                  >
                    {s}
                  </button>
                )}
              </For>
            </div>
          </div>

          {/* Tiny status footer */}
          <div class="relative pb-5 px-4 sm:px-6 flex flex-wrap items-center justify-center gap-2 sm:gap-3 text-[10.5px] text-zinc-600">
            <span class="flex items-center gap-1">
              <kbd class="px-1 py-[1px] rounded border border-[color:var(--border-default)] bg-[color:var(--bg-elevated)] font-mono text-[9.5px]">↵</kbd>
              发送
            </span>
            <span class="text-zinc-700">·</span>
            <span class="flex items-center gap-1">
              <kbd class="px-1 py-[1px] rounded border border-[color:var(--border-default)] bg-[color:var(--bg-elevated)] font-mono text-[9.5px]">⇧ ↵</kbd>
              换行
            </span>
            <Show when={server.directory()}>
              <span class="text-zinc-700">·</span>
              <span class="font-mono text-zinc-600 truncate max-w-[280px]">
                {server.directory()}
              </span>
            </Show>
          </div>
        </div>
      </div>
    </div>
  );
}
