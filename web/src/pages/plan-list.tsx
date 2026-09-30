import { useNavigate } from '@solidjs/router';
import { createSignal, createEffect, onMount, onCleanup, For, Show } from 'solid-js';
import { usePlan } from '../context/plan';
import { useServer } from '../context/server';
import { useMobileNav } from '../context/mobile-nav';
import PlanSidebar from '../components/plan-sidebar';
import MobileHeader from '../components/mobile-header';
import NotificationBell from '../components/notification-bell';
import ModelSelector from '../components/model-selector';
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
  '规划 REST API',
  '设计数据库 schema',
  '架构微服务',
  '重构模块',
];

export default function PlanList() {
  return <PlanListContent />;
}

function PlanListContent() {
  const plan = usePlan();
  const server = useServer();
  const mobile = useMobileNav();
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

  createEffect(() => {
    text();
    if (textareaRef) {
      textareaRef.style.height = 'auto';
      textareaRef.style.height = Math.min(Math.max(textareaRef.scrollHeight, 56), 280) + 'px';
    }
  });

  const startPlan = async (content: string) => {
    if (submitting()) return;
    const trimmed = content.trim();
    const files = pendingFiles();
    if (!trimmed && files.length === 0) return;
    setSubmitting(true);
    try {
      const targetPlan = await plan.newPlan(undefined, plan.selectedModel());
      navigate(`/plan/${targetPlan.id}`);
      await plan.selectPlan(targetPlan.id);
      setPendingFiles([]);
      await plan.sendPrompt(trimmed, files.length > 0 ? files : undefined);
    } catch (e) {
      console.error('start plan failed:', e);
    } finally {
      setSubmitting(false);
    }
  };

  const handleSubmit = (e: Event) => {
    e.preventDefault();
    startPlan(text());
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
      <PlanSidebar />

      <div class="app-main overflow-hidden relative bg-[color:var(--bg-base)]">
        <MobileHeader hideTitle trailing={<NotificationBell />} />

        <div class="relative flex-1 app-scroll-y flex flex-col safe-bottom">
          <div class={`flex-1 flex flex-col items-center w-full max-w-5xl mx-auto px-3 sm:px-4 md:px-6 ${mobile.isMobile() ? 'pt-4 pb-16 justify-start' : 'pb-20 sm:pb-24 justify-center'}`}>
            {/* Brand */}
            <div class={`flex flex-col items-center ${mobile.isMobile() ? 'mb-5 mt-2' : 'mb-8'}`}>
              <div class="w-10 h-10 sm:w-11 sm:h-11 rounded-2xl bg-[color:var(--accent)] flex items-center justify-center shadow-lg ring-1 ring-white/10 mb-3 sm:mb-4">
                <svg class="w-5 h-5 text-[color:var(--on-primary)]" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.4">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M9 12h6m-6 4h6m2 5H7a2 2 0 01-2-2V5a2 2 0 012-2h5.586a1 1 0 01.707.293l5.414 5.414a1 1 0 01.293.707V19a2 2 0 01-2 2z" />
                </svg>
              </div>
              <h1 class="text-[22px] sm:text-[26px] md:text-[28px] font-semibold tracking-tight text-zinc-50 text-center">
                你想构建什么？
              </h1>
            </div>

            {/* Prompt input */}
            <form onSubmit={handleSubmit} class="w-full">
              <div
                class={`rounded-2xl border bg-[color:var(--bg-surface)] shadow-lg shadow-black/30 transition
                  ${dragOver() ? 'border-[color:var(--accent)] ring-2 ring-[color:var(--accent-ring)]' : 'border-[color:var(--border-default)]'}
                  focus-within:border-[color:var(--border-strong)]`}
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
                  placeholder="描述你的项目或需求…"
                  disabled={submitting()}
                  rows={2}
                  class="block w-full resize-none bg-transparent px-4 sm:px-5 pt-4 pb-2 text-[15px] text-zinc-100
                         placeholder-zinc-500 focus:outline-none disabled:opacity-60
                         min-h-[56px] max-h-[280px] leading-relaxed"
                />
                <div class="flex flex-nowrap sm:flex-wrap items-center gap-1 sm:gap-2 px-2 sm:px-3 pb-2.5 pt-1">
                  <ModelSelector
                    selectedModel={plan.selectedModel}
                    models={plan.models}
                    onSelect={plan.selectModel}
                  />
                  <ReasoningModeSelector
                    ui={plan.reasoningUI}
                    value={plan.reasoningMode}
                    onChange={plan.setReasoningMode}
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
                          <path stroke-linecap="round" stroke-linejoin="round" d="M12 4v4m0 8v4m8-8h-4M8 12H4m13.657-5.657l-2.829 2.829M9.172 14.828l-2.829-2.829m11.314 0l-2.829-2.829M9.172 9.172L6.343 6.343" />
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
            <div class="mt-4 sm:mt-5 flex flex-wrap items-center justify-center gap-1.5 sm:gap-2">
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

            {/* Pre-flight checklist */}
            <div class="mt-4 sm:mt-6 w-full max-w-2xl mx-auto rounded-xl border border-[color:var(--border-default)] bg-[color:var(--bg-surface)] divide-y divide-[color:var(--border-subtle)]">
              <div class="px-4 py-2.5 flex items-center gap-2">
                <svg class="w-3.5 h-3.5 text-zinc-500 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M9 5H7a2 2 0 00-2 2v12a2 2 0 002 2h10a2 2 0 002-2V7a2 2 0 00-2-2h-2M9 5a2 2 0 002 2h2a2 2 0 002-2M9 5a2 2 0 012-2h2a2 2 0 012 2" />
                </svg>
                <span class="text-[11px] font-semibold text-zinc-500 uppercase tracking-wider">开始规划前</span>
              </div>

              {/* Git repo */}
              <CheckRow
                ok={server.isGitRepo()}
                label="项目为 git 仓库"
                okDetail="已初始化 git"
                warnDetail={
                  <span>请先在项目目录运行 <code class="font-mono text-[10.5px] bg-[color:var(--bg-elevated)] px-1 py-[1px] rounded">git init</code></span>
                }
              />

              {/* Remote */}
              <CheckRow
                ok={server.hasRemote()}
                label="已连接远程仓库"
                okDetail="已配置 remote"
                warnDetail={
                  <span>添加远程仓库 — <code class="font-mono text-[10.5px] bg-[color:var(--bg-elevated)] px-1 py-[1px] rounded">git remote add origin &lt;url&gt;</code></span>
                }
              />

              {/* GitHub CLI */}
              <CheckRow
                ok={server.ghInstalled()}
                label="已安装 GitHub CLI"
                okDetail="gh 可用"
                warnDetail={
                  <span>从 <code class="font-mono text-[10.5px] bg-[color:var(--bg-elevated)] px-1 py-[1px] rounded">cli.github.com</code> 安装 — 创建 PR 需要</span>
                }
              />

              {/* Branch */}
              <div class="px-4 py-2.5 flex items-start gap-2.5">
                <svg class="w-3.5 h-3.5 text-amber-400 shrink-0 mt-[1px]" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M13 16h-1v-4h-1m1-4h.01M21 12a9 9 0 11-18 0 9 9 0 0118 0z" />
                </svg>
                <span class="text-[11.5px] text-zinc-400 leading-snug">
                  请确认当前处于预期的工作分支
                  <Show when={server.branch()}>
                    {' '}— 当前分支{' '}
                    <code class="font-mono text-[10.5px] text-zinc-200 bg-[color:var(--bg-elevated)] px-1 py-[1px] rounded">{server.branch()}</code>
                  </Show>
                </span>
              </div>

              {/* Pull */}
              <div class="px-4 py-2.5 flex items-start gap-2.5">
                <svg class="w-3.5 h-3.5 text-amber-400 shrink-0 mt-[1px]" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M13 16h-1v-4h-1m1-4h.01M21 12a9 9 0 11-18 0 9 9 0 0118 0z" />
                </svg>
                <span class="text-[11.5px] text-zinc-400 leading-snug">
                  开始前请先拉取最新代码 —{' '}
                  <code class="font-mono text-[10.5px] text-zinc-300 bg-[color:var(--bg-elevated)] px-1 py-[1px] rounded">git pull</code>
                </span>
              </div>
            </div>
          </div>

          {/* Footer — desktop only */}
          <div class="relative pb-5 px-6 hidden sm:flex items-center justify-center gap-3 text-[10.5px] text-zinc-600">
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

function CheckRow(props: { ok: boolean; label: string; okDetail: string; warnDetail: any }) {
  return (
    <div class="px-4 py-2.5 flex items-start gap-2.5">
      <Show
        when={props.ok}
        fallback={
          <svg class="w-3.5 h-3.5 text-red-400 shrink-0 mt-[1px]" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
            <path stroke-linecap="round" stroke-linejoin="round" d="M12 9v2m0 4h.01M10.29 3.86L1.82 18a2 2 0 001.71 3h16.94a2 2 0 001.71-3L13.71 3.86a2 2 0 00-3.42 0z" />
          </svg>
        }
      >
        <svg class="w-3.5 h-3.5 text-emerald-400 shrink-0 mt-[1px]" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.5">
          <path stroke-linecap="round" stroke-linejoin="round" d="M5 13l4 4L19 7" />
        </svg>
      </Show>
      <div class="min-w-0 text-[11.5px] leading-snug">
        <Show
          when={props.ok}
          fallback={
            <span class="text-red-300">{props.label} — </span>
          }
        >
          <span class="text-zinc-400">{props.label} — </span>
        </Show>
        <Show
          when={props.ok}
          fallback={<span class="text-zinc-400">{props.warnDetail}</span>}
        >
          <span class="text-emerald-500/70">{props.okDetail}</span>
        </Show>
      </div>
    </div>
  );
}