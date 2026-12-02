import { createSignal, createEffect, Show, For, onCleanup, onMount } from 'solid-js';
import { useSession } from '../context/session';
import { isArchivedSession } from '../lib/session-archive';
import ModelSelector from './model-selector';
import ModeSelector from './mode-selector';
import ReasoningModeSelector from './reasoning-mode-selector';
import { ConfirmDialog } from './confirm-dialog';

const QUEUE_VISIBLE = 3;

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
      // data:image/png;base64,XXXX -> strip prefix
      const comma = data.indexOf(',');
      const base64 = comma >= 0 ? data.slice(comma + 1) : data;
      resolve({ fileName: file.name, mediaType: file.type || 'application/octet-stream', data: base64, size: file.size });
    };
    reader.onerror = reject;
    reader.readAsDataURL(file);
  });
}

export default function PromptInput() {
  const session = useSession();
  const [text, setText] = createSignal('');
  const [focused, setFocused] = createSignal(false);
  const [queueExpanded, setQueueExpanded] = createSignal(true);
  const [editingId, setEditingId] = createSignal<string | null>(null);
  const [editText, setEditText] = createSignal('');
  const [pendingFiles, setPendingFiles] = createSignal<PendingFile[]>([]);
  const [dragOver, setDragOver] = createSignal(false);
  const [showCancelConfirm, setShowCancelConfirm] = createSignal(false);
  let textareaRef: HTMLTextAreaElement | undefined;
  let fileInputRef: HTMLInputElement | undefined;

  const MAX_FILES = 20;
  const MAX_FILE_SIZE = 14 * 1024 * 1024; // 14 MiB (under server 15 MiB cap)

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

  createEffect(() => {
    text();
    if (textareaRef) {
      textareaRef.style.height = 'auto';
      textareaRef.style.height = Math.min(textareaRef.scrollHeight, 240) + 'px';
    }
  });

  const isRunning = () => session.loading() || session.hasRunningTools();
  const isAgentMode = () => session.sessionMode() === 'build';
  // 历史会话（归档）只读，不允许追加回复。
  const isArchived = () => {
    const s = session.activeSession();
    return !!s && isArchivedSession(s);
  };
  // Agent mode allows typing while running (queues); Chat still disables.
  const isDisabled = () => isArchived() || (isRunning() && !isAgentMode());
  const queue = () => session.promptQueue();
  const showQueue = () => isAgentMode() && queue().length > 0;
  const visibleQueue = () => queue().slice(0, QUEUE_VISIBLE);
  const hiddenCount = () => Math.max(0, queue().length - QUEUE_VISIBLE);

  const handleSubmit = (e: Event) => {
    e.preventDefault();
    const content = text().trim();
    const files = pendingFiles();
    if (!content && files.length === 0) return;
    if (isArchived()) return;
    if (isRunning() && !isAgentMode()) return;
    setText('');
    setPendingFiles([]);
    if (textareaRef) textareaRef.style.height = 'auto';
    session.prompt(content, files.length > 0 ? files : undefined);
  };

  const handleKeyDown = (e: KeyboardEvent) => {
    if (e.key === 'Enter' && !e.shiftKey && !e.metaKey && !e.ctrlKey) {
      e.preventDefault();
      handleSubmit(e);
    }
  };

  const handleInput = (e: Event) => {
    const target = e.target as HTMLTextAreaElement;
    setText(target.value);
  };

  const canSend = () => {
    if (!text().trim() && pendingFiles().length === 0) return false;
    if (isArchived()) return false;
    if (isRunning() && !isAgentMode()) return false;
    return true;
  };

  const handleGlobalKeyDown = (e: KeyboardEvent) => {
    if (e.key === 'Escape' && isRunning()) {
      e.preventDefault();
      e.stopPropagation();
      setShowCancelConfirm(true);
    }
  };

  onMount(() => {
    document.addEventListener('keydown', handleGlobalKeyDown);
    document.addEventListener('paste', handlePaste);
  });
  onCleanup(() => {
    document.removeEventListener('keydown', handleGlobalKeyDown);
    document.removeEventListener('paste', handlePaste);
  });

  const startEdit = (id: string, content: string) => {
    setEditingId(id);
    setEditText(content);
  };

  const cancelEdit = () => {
    setEditingId(null);
    setEditText('');
  };

  const saveEdit = async () => {
    const id = editingId();
    const content = editText().trim();
    if (!id || !content) return;
    try {
      await session.updateQueuedPrompt(id, content);
      cancelEdit();
    } catch (e) {
      console.error('update queued prompt failed:', e);
    }
  };

  const truncate = (s: string, n = 72) => (s.length <= n ? s : s.slice(0, n) + '…');

  return (
    <div class="shrink-0 bg-gradient-to-t from-[color:var(--bg-base)] via-[color:var(--bg-base)] to-transparent pt-2 sm:pt-4 safe-bottom">
      <form onSubmit={handleSubmit} class="max-w-5xl mx-auto px-3 sm:px-4 md:px-6 pb-3 sm:pb-4">
        <Show when={showQueue()}>
          <div class="mb-2 rounded-xl border border-[color:var(--border-default)] bg-[color:var(--bg-surface)]/90 overflow-hidden">
            <button
              type="button"
              class="w-full flex items-center gap-2 px-3 py-2 text-left hover:bg-zinc-800/40 transition"
              onClick={() => setQueueExpanded((v) => !v)}
            >
              <svg
                class={`w-3.5 h-3.5 text-zinc-500 transition-transform ${queueExpanded() ? 'rotate-90' : ''}`}
                fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2"
              >
                <path stroke-linecap="round" stroke-linejoin="round" d="M9 5l7 7-7 7" />
              </svg>
              <span class="text-[12px] font-medium text-zinc-300">排队中的需求</span>
              <span class="text-[11px] text-zinc-500 tabular-nums">{queue().length}</span>
              <Show when={!queueExpanded() && hiddenCount() === 0 && queue().length > 0}>
                <Show when={(queue()[0].files?.length ?? 0) > 0}>
                  <svg class="w-3 h-3 text-zinc-600 shrink-0 ml-1" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
                    <path stroke-linecap="round" stroke-linejoin="round" d="M13.19 8.688a4.5 4.5 0 0 1 1.242 7.244l-4.5 4.5a4.5 4.5 0 0 1-6.364-6.364l1.757-1.757m13.35-.622 1.757-1.757a4.5 4.5 0 0 0-6.364-6.364l-4.5 4.5a4.5 4.5 0 0 0 1.242 7.244" />
                  </svg>
                </Show>
                <span class="text-[11px] text-zinc-600 truncate flex-1 ml-1">{truncate(queue()[0].content, 40)}</span>
              </Show>
            </button>

            <Show when={queueExpanded()}>
              <div class="border-t border-[color:var(--border-subtle)] px-2 py-1.5 space-y-1">
                <For each={visibleQueue()}>
                  {(item, idx) => (
                    <div class="group flex items-start gap-2 rounded-lg px-2 py-1.5 hover:bg-zinc-800/50">
                      <span class="text-[10px] text-zinc-600 tabular-nums mt-1 w-4 shrink-0">{idx() + 1}</span>
                      <Show
                        when={editingId() === item.id}
                        fallback={
                          <button
                            type="button"
                            class="flex-1 min-w-0 text-left text-[12.5px] text-zinc-200 leading-snug hover:text-white"
                            onClick={() => startEdit(item.id, item.content)}
                            title="点击编辑"
                          >
                            <span class="line-clamp-2">{item.content}</span>
                            <Show when={(item.files?.length ?? 0) > 0}>
                              <span
                                class="mt-1 inline-flex max-w-full items-center gap-1 rounded border border-[color:var(--border-subtle)] bg-[color:var(--bg-elevated)] px-1.5 py-0.5 text-[10px] text-zinc-400"
                                title={item.files!.map((f) => f.fileName).join('、')}
                              >
                                <svg class="w-3 h-3 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
                                  <path stroke-linecap="round" stroke-linejoin="round" d="M13.19 8.688a4.5 4.5 0 0 1 1.242 7.244l-4.5 4.5a4.5 4.5 0 0 1-6.364-6.364l1.757-1.757m13.35-.622 1.757-1.757a4.5 4.5 0 0 0-6.364-6.364l-4.5 4.5a4.5 4.5 0 0 0 1.242 7.244" />
                                </svg>
                                {item.files!.length} 个附件
                              </span>
                            </Show>
                            <Show when={item.injectNow}>
                              <span class="mt-1 inline-flex items-center gap-1 rounded border border-[color:var(--accent)]/40 bg-[color:var(--accent)]/10 px-1.5 py-0.5 text-[10px] text-[color:var(--accent)]">
                                即将插入
                              </span>
                            </Show>
                          </button>
                        }
                      >
                        <div class="flex-1 min-w-0 space-y-1.5">
                          <textarea
                            class="w-full resize-none rounded-md bg-zinc-900/70 border border-[color:var(--border-subtle)] px-2 py-1.5 text-[12.5px] text-zinc-100 outline-none focus:border-[color:var(--accent)] min-h-[56px]"
                            value={editText()}
                            onInput={(e) => setEditText(e.currentTarget.value)}
                          />
                          <Show when={(item.files?.length ?? 0) > 0}>
                            <div class="text-[10px] text-zinc-500">含 {item.files!.length} 个附件（保存后保留）</div>
                          </Show>
                          <div class="flex gap-2 justify-end">
                            <button type="button" class="text-[11px] text-zinc-500 hover:text-zinc-300 px-2 py-0.5" onClick={cancelEdit}>取消</button>
                            <button type="button" class="text-[11px] text-[color:var(--accent)] hover:underline px-2 py-0.5" onClick={saveEdit}>保存</button>
                          </div>
                        </div>
                      </Show>
                      <button
                        type="button"
                        class="w-7 h-7 shrink-0 flex items-center justify-center rounded-md text-zinc-600 sm:opacity-0 sm:group-hover:opacity-100 hover:text-[color:var(--accent)] hover:bg-[color:var(--accent)]/10 transition"
                        title="立即发送（不打断当前任务，在下一步插入）"
                        onClick={() => session.sendNowQueuedPrompt(item.id)}
                      >
                        <svg class="w-3.5 h-3.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.4">
                          <path stroke-linecap="round" stroke-linejoin="round" d="M13 10V3L4 14h7v7l9-11h-7z" />
                        </svg>
                      </button>
                      <button
                        type="button"
                        class="w-7 h-7 shrink-0 flex items-center justify-center rounded-md text-zinc-600 sm:opacity-0 sm:group-hover:opacity-100 hover:text-red-400 hover:bg-red-500/10 transition"
                        title="从队列移除"
                        onClick={() => session.removeQueuedPrompt(item.id)}
                      >
                        <svg class="w-3.5 h-3.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                          <path stroke-linecap="round" stroke-linejoin="round" d="M6 18L18 6M6 6l12 12" />
                        </svg>
                      </button>
                    </div>
                  )}
                </For>
                <Show when={hiddenCount() > 0}>
                  <div class="px-2 py-1 text-[11px] text-zinc-500">还有 {hiddenCount()} 条…</div>
                </Show>
              </div>
            </Show>
          </div>
        </Show>

        <div
          class={`rounded-2xl border bg-[color:var(--bg-surface)] transition-all duration-150
            ${dragOver() ? 'border-[color:var(--accent)] ring-2 ring-[color:var(--accent-ring)]' : ''}
            ${focused()
              ? 'border-[color:var(--border-strong)] shadow-lg shadow-black/30'
              : 'border-[color:var(--border-default)] shadow-md shadow-black/20'
            }`}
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
                  <div class={`group relative h-14 w-14 rounded-lg overflow-hidden border border-[color:var(--border-subtle)] bg-[color:var(--bg-elevated)] flex items-center justify-center ${f.mediaType.startsWith('image/') ? '' : ''}`}>
                    <Show when={f.mediaType.startsWith('image/')} fallback={
                      <svg class="w-5 h-5 text-zinc-500" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
                        <path stroke-linecap="round" stroke-linejoin="round" d="M9 12h6m-6 4h6m2 5H7a2 2 0 01-2-2V5a2 2 0 012-2h5.586a1 1 0 01.707.293l5.414 5.414a1 1 0 01.293.707V19a2 2 0 01-2 2z" />
                      </svg>
                    }>
                      <img
                        src={`data:${f.mediaType};base64,${f.data}`}
                        alt={f.fileName}
                        class="w-full h-full object-cover"
                      />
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
            onInput={handleInput}
            onKeyDown={handleKeyDown}
            onFocus={() => setFocused(true)}
            onBlur={() => setFocused(false)}
            placeholder={
              isArchived()
                ? '历史会话不允许追加回复'
                : isRunning() && isAgentMode()
                  ? '输入下一条需求，将加入队列…'
                  : isRunning()
                    ? 'Agent 正在运行…'
                    : '随便问、粘贴错误信息，或描述任务…'
            }
            disabled={isDisabled()}
            rows={1}
            class="block w-full resize-none bg-transparent px-4 pt-3.5 pb-1 text-[14px] text-zinc-100
                   placeholder-zinc-500 focus:outline-none disabled:opacity-60
                   min-h-[44px] max-h-[240px] leading-relaxed"
          />

          <div class="flex flex-nowrap sm:flex-wrap items-center gap-1 sm:gap-2 px-1.5 sm:px-2.5 pb-2.5 pt-1">
            <ModeSelector
              selectedMode={session.sessionMode}
              onSelect={(mode) => session.selectMode(mode)}
              disabled={isDisabled}
            />
            <ModelSelector />

            <ReasoningModeSelector
              ui={session.reasoningUI}
              value={session.reasoningMode}
              onChange={session.setReasoningMode}
              disabled={isDisabled}
            />

            <button
              type="button"
              onClick={() => fileInputRef?.click()}
              disabled={isDisabled()}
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

            <Show when={isRunning()}>
              <button
                type="button"
                onClick={() => setShowCancelConfirm(true)}
                class="h-8 w-8 rounded-lg flex items-center justify-center text-red-400 hover:text-red-300 hover:bg-red-500/10 border border-red-500/30 transition-colors duration-150"
                title="取消 Agent（Esc）"
              >
                <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.2">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M6 18L18 6M6 6l12 12" />
                </svg>
              </button>
            </Show>

            <Show when={!isRunning()}>
              <button
                type="submit"
                disabled={!canSend()}
                title="发送（Enter）"
                class={`h-8 w-8 rounded-lg flex items-center justify-center transition-all
                  ${canSend()
                    ? 'bg-[color:var(--accent)] hover:bg-[color:var(--accent-hover)] text-[color:var(--on-primary)] shadow-sm scale-100'
                    : 'bg-[color:var(--bg-elevated)] text-zinc-600 cursor-not-allowed scale-95'
                  }`}
              >
                <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.4">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M12 19V5m0 0l-6 6m6-6l6 6" />
                </svg>
              </button>
            </Show>
          </div>
        </div>

        <div class="mt-2 hidden sm:flex flex-wrap items-center justify-center gap-x-4 gap-y-1 text-[10.5px] text-zinc-600">
          <span class="flex items-center gap-1">
            <kbd class="px-1 py-[1px] rounded border border-[color:var(--border-default)] bg-[color:var(--bg-elevated)] font-mono text-[9.5px]">↵</kbd>
            {isRunning() && isAgentMode() ? '加入队列' : '发送'}
          </span>
          <span class="flex items-center gap-1">
            <kbd class="px-1 py-[1px] rounded border border-[color:var(--border-default)] bg-[color:var(--bg-elevated)] font-mono text-[9.5px]">⇧ ↵</kbd>
            换行
          </span>
          <Show when={isRunning()}>
            <span class="flex items-center gap-1">
              <kbd class="px-1 py-[1px] rounded border border-[color:var(--border-default)] bg-[color:var(--bg-elevated)] font-mono text-[9.5px]">Esc</kbd>
              取消
            </span>
          </Show>
          <span class="text-zinc-700">MiniCode 可能会出错 — 请核实重要输出。</span>
        </div>
      </form>

      <Show when={showCancelConfirm()}>
        <ConfirmDialog
          title="取消 Agent"
          message="确定要取消当前正在运行的 Agent 吗？"
          confirmLabel="确定取消"
          danger
          onConfirm={() => {
            setShowCancelConfirm(false);
            session.abort();
          }}
          onCancel={() => setShowCancelConfirm(false)}
        />
      </Show>
    </div>
  );
}
