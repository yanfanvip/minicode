import { createSignal, createEffect, Show, For, onCleanup, onMount } from 'solid-js';
import { usePlan } from '../context/plan';
import ModelSelector from './model-selector';
import ReasoningModeSelector from './reasoning-mode-selector';
import { ConfirmDialog } from './confirm-dialog';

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

interface PlanPromptInputProps {
  /** Called after a message is sent (e.g. switch to chat tab). */
  onSend?: () => void;
  placeholder?: string;
}

export default function PlanPromptInput(props: PlanPromptInputProps) {
  const plan = usePlan();
  const [text, setText] = createSignal('');
  const [focused, setFocused] = createSignal(false);
  const [pendingFiles, setPendingFiles] = createSignal<PendingFile[]>([]);
  const [dragOver, setDragOver] = createSignal(false);
  const [showCancelConfirm, setShowCancelConfirm] = createSignal(false);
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
    document.addEventListener('paste', handlePaste);
  });
  onCleanup(() => {
    document.removeEventListener('paste', handlePaste);
  });

  createEffect(() => {
    text();
    if (textareaRef) {
      textareaRef.style.height = 'auto';
      textareaRef.style.height = Math.min(textareaRef.scrollHeight, 240) + 'px';
    }
  });

  const isRunning = () => plan.planning();
  const isLocked = () => plan.activePlan()?.status === 'locked';
  const isDisabled = () => isRunning() || isLocked();

  const handleSubmit = (e: Event) => {
    e.preventDefault();
    const content = text().trim();
    const files = pendingFiles();
    if ((!content && files.length === 0) || isDisabled()) return;
    setText('');
    setPendingFiles([]);
    if (textareaRef) textareaRef.style.height = 'auto';
    props.onSend?.();
    plan.sendPrompt(content, files.length > 0 ? files : undefined);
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

  const canSend = () => !isDisabled() && (text().trim().length > 0 || pendingFiles().length > 0);

  const handleGlobalKeyDown = (e: KeyboardEvent) => {
    if (e.key === 'Escape' && isRunning()) {
      e.preventDefault();
      e.stopPropagation();
      setShowCancelConfirm(true);
    }
  };

  onMount(() => {
    document.addEventListener('keydown', handleGlobalKeyDown);
  });
  onCleanup(() => {
    document.removeEventListener('keydown', handleGlobalKeyDown);
  });

  return (
    <div class="shrink-0 bg-gradient-to-t from-[color:var(--bg-base)] via-[color:var(--bg-base)] to-transparent pt-2 sm:pt-4 safe-bottom">
      <form onSubmit={handleSubmit} class="max-w-3xl mx-auto px-3 sm:px-4 md:px-6 pb-3 sm:pb-4">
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
            onInput={handleInput}
            onKeyDown={handleKeyDown}
            onFocus={() => setFocused(true)}
            onBlur={() => setFocused(false)}
            placeholder={props.placeholder ?? (isLocked() ? '计划已锁定' : isRunning() ? 'Agent 正在工作…' : '描述您想要构建的内容…')}
            disabled={isDisabled()}
            rows={1}
            class="block w-full resize-none bg-transparent px-4 pt-3.5 pb-1 text-[14px] text-zinc-100
                   placeholder-zinc-500 focus:outline-none disabled:opacity-60
                   min-h-[44px] max-h-[240px] leading-relaxed"
          />

          <div class="flex items-center gap-2 px-2.5 pb-2.5 pt-1">
            <ModelSelector
              selectedModel={plan.selectedModel}
              models={plan.models}
              onSelect={plan.selectModel}
            />

            <ReasoningModeSelector
              ui={plan.reasoningUI}
              value={plan.reasoningMode}
              onChange={plan.setReasoningMode}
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

            <Show when={isLocked()}>
              <span class="flex items-center gap-1.5 text-[12px] text-amber-400 font-medium">
                <svg class="w-3.5 h-3.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M12 15v2m-6 4h12a2 2 0 002-2v-6a2 2 0 00-2-2H6a2 2 0 00-2 2v6a2 2 0 002 2zm10-10V7a4 4 0 00-8 0v4h8z" />
                </svg>
                已锁定
              </span>
            </Show>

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

            <Show when={!isRunning() && !isLocked()}>
              <button
                type="submit"
                disabled={!canSend()}
                title={canSend() ? '发送（Enter）' : '输入消息'}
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

        <div class="mt-1.5 sm:mt-2 hidden sm:flex items-center justify-center gap-4 text-[10.5px] text-zinc-600">
          <span class="flex items-center gap-1">
            <kbd class="px-1 py-[1px] rounded border border-[color:var(--border-default)] bg-[color:var(--bg-elevated)] font-mono text-[9.5px]">↵</kbd>
            发送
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
            plan.abort();
          }}
          onCancel={() => setShowCancelConfirm(false)}
        />
      </Show>
    </div>
  );
}