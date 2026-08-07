import { createSignal, createEffect, Show, For, onCleanup, onMount } from 'solid-js';
import { useSession } from '../context/session';
import ModelSelector from './model-selector';
import ModeSelector from './mode-selector';
import ReasoningModeSelector from './reasoning-mode-selector';

const QUEUE_VISIBLE = 3;

export default function PromptInput() {
  const session = useSession();
  const [text, setText] = createSignal('');
  const [focused, setFocused] = createSignal(false);
  const [queueExpanded, setQueueExpanded] = createSignal(true);
  const [editingId, setEditingId] = createSignal<string | null>(null);
  const [editText, setEditText] = createSignal('');
  let textareaRef: HTMLTextAreaElement | undefined;

  createEffect(() => {
    text();
    if (textareaRef) {
      textareaRef.style.height = 'auto';
      textareaRef.style.height = Math.min(textareaRef.scrollHeight, 240) + 'px';
    }
  });

  const isRunning = () => session.loading() || session.hasRunningTools();
  const isAgentMode = () => session.sessionMode() === 'build';
  // Agent mode allows typing while running (queues); Chat still disables.
  const isDisabled = () => isRunning() && !isAgentMode();
  const queue = () => session.promptQueue();
  const showQueue = () => isAgentMode() && queue().length > 0;
  const visibleQueue = () => queue().slice(0, QUEUE_VISIBLE);
  const hiddenCount = () => Math.max(0, queue().length - QUEUE_VISIBLE);

  const handleSubmit = (e: Event) => {
    e.preventDefault();
    const content = text().trim();
    if (!content) return;
    if (isRunning() && !isAgentMode()) return;
    setText('');
    if (textareaRef) textareaRef.style.height = 'auto';
    session.prompt(content);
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
    if (!text().trim()) return false;
    if (isRunning() && !isAgentMode()) return false;
    return true;
  };

  const handleGlobalKeyDown = (e: KeyboardEvent) => {
    if (e.key === 'Escape' && isRunning()) {
      e.preventDefault();
      e.stopPropagation();
      session.abort();
    }
  };

  onMount(() => {
    document.addEventListener('keydown', handleGlobalKeyDown);
  });
  onCleanup(() => {
    document.removeEventListener('keydown', handleGlobalKeyDown);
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
      <form onSubmit={handleSubmit} class="max-w-3xl mx-auto px-3 sm:px-4 md:px-6 pb-3 sm:pb-4">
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
                          </button>
                        }
                      >
                        <div class="flex-1 min-w-0 space-y-1.5">
                          <textarea
                            class="w-full resize-none rounded-md bg-zinc-900/70 border border-[color:var(--border-subtle)] px-2 py-1.5 text-[12.5px] text-zinc-100 outline-none focus:border-[color:var(--accent)] min-h-[56px]"
                            value={editText()}
                            onInput={(e) => setEditText(e.currentTarget.value)}
                          />
                          <div class="flex gap-2 justify-end">
                            <button type="button" class="text-[11px] text-zinc-500 hover:text-zinc-300 px-2 py-0.5" onClick={cancelEdit}>取消</button>
                            <button type="button" class="text-[11px] text-[color:var(--accent)] hover:underline px-2 py-0.5" onClick={saveEdit}>保存</button>
                          </div>
                        </div>
                      </Show>
                      <button
                        type="button"
                        class="w-7 h-7 shrink-0 flex items-center justify-center rounded-md text-zinc-600 opacity-0 group-hover:opacity-100 hover:text-red-400 hover:bg-red-500/10 transition"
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
            ${focused()
              ? 'border-[color:var(--border-strong)] shadow-lg shadow-black/30'
              : 'border-[color:var(--border-default)] shadow-md shadow-black/20'
            }`}
        >
          <textarea
            ref={textareaRef}
            value={text()}
            onInput={handleInput}
            onKeyDown={handleKeyDown}
            onFocus={() => setFocused(true)}
            onBlur={() => setFocused(false)}
            placeholder={
              isRunning() && isAgentMode()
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

            <Show when={isAgentMode() && isRunning()}>
              <button
                type="submit"
                disabled={!canSend()}
                title={canSend() ? '加入队列（Enter）' : '输入需求'}
                class={`h-8 w-8 rounded-lg flex items-center justify-center transition-all
                  ${canSend()
                    ? 'bg-[color:var(--accent)] hover:bg-[color:var(--accent-hover)] text-[color:var(--on-primary)] shadow-sm scale-100'
                    : 'bg-[color:var(--bg-elevated)] text-zinc-600 cursor-not-allowed scale-95'
                  }`}
              >
                <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.4">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M12 4v16m8-8H4" />
                </svg>
              </button>
            </Show>

            <div class="flex-1" />

            <Show when={isRunning()}>
              <button
                type="button"
                onClick={() => session.abort()}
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
    </div>
  );
}
