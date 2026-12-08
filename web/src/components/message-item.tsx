import { For, Index, Show, createEffect, createSignal, onCleanup, onMount, untrack } from 'solid-js';
import type { MessageWithParts, Part, TextPartData, ToolPartData, ReasoningPartData, FilePartData } from '../api/client';
import { replyAskUser, cancelToolCall, isNetworkishError } from '../api/client';
import MarkdownContent from './markdown-content';
import { useNote } from '../context/note';
import { useSession } from '../context/session';

// 固定展示 yyyy-MM-dd HH:mm:ss（24 小时制），不再显示"x 分钟前"这种相对时间
function formatTime(ts: number): string {
  const d = new Date(ts);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

function summarizeInput(tool: string, input: any): string | null {
  if (!input || typeof input !== 'object') return null;
  // Common shapes: file_path, path, command, pattern
  if (input.file_path) return String(input.file_path);
  if (input.path) return String(input.path);
  if (input.command) {
    const cmd = String(input.command);
    return cmd.length > 80 ? cmd.slice(0, 77) + '…' : cmd;
  }
  if (input.pattern) return String(input.pattern);
  if (input.query) return String(input.query);
  if (input.url) return String(input.url);
  return null;
}

function TextPartDisplay(props: { data: TextPartData; typewriter?: boolean }) {
  const [displayText, setDisplayText] = createSignal(props.typewriter ? '' : props.data.text);
  let timer: ReturnType<typeof setInterval> | undefined;

  const stopTimer = () => {
    if (timer) {
      clearInterval(timer);
      timer = undefined;
    }
  };

  createEffect(() => {
    const target = props.data.text || '';
    const enabled = !!props.typewriter;
    const current = untrack(displayText);

    stopTimer();
    if (!enabled || target.length <= current.length || !target.startsWith(current)) {
      setDisplayText(target);
      return;
    }

    timer = setInterval(() => {
      setDisplayText((prev) => {
        if (prev.length >= target.length) {
          stopTimer();
          return target;
        }
        const remaining = target.length - prev.length;
        const step = Math.max(1, Math.min(8, Math.ceil(remaining / 24)));
        return target.slice(0, prev.length + step);
      });
    }, 16);
  });

  onCleanup(stopTimer);

  return <MarkdownContent text={displayText()} />;
}

function parseAskUserMeta(raw: unknown): {
  ask_user?: boolean;
  question?: string;
  options?: Array<{ id: string; label: string; description?: string }>;
  recommended?: string;
  allow_custom?: boolean;
  deadline?: number;
  status?: string;
  call_id?: string;
  callId?: string;
} | null {
  if (!raw) return null;
  try {
    const obj = typeof raw === 'string' ? JSON.parse(raw) : raw;
    if (obj && obj.ask_user) return obj;
  } catch { /* ignore */ }
  return null;
}

function resolveAskUserCallId(data: ToolPartData): string {
  const meta = parseAskUserMeta(data.state?.metadata);
  return (
    (data.callId || '').trim() ||
    (meta?.call_id || '').trim() ||
    (meta?.callId || '').trim() ||
    ''
  );
}

function AskUserPanel(props: {
  sessionId: string;
  callId: string;
  meta: NonNullable<ReturnType<typeof parseAskUserMeta>>;
}) {
  const [selected, setSelected] = createSignal(props.meta.recommended || '');
  const [customMode, setCustomMode] = createSignal(false);
  const [customText, setCustomText] = createSignal('');
  const [submitting, setSubmitting] = createSignal(false);
  const [error, setError] = createSignal('');
  const [now, setNow] = createSignal(Date.now());

  onMount(() => {
    const t = setInterval(() => setNow(Date.now()), 1000);
    onCleanup(() => clearInterval(t));
  });

  const remainSec = () => {
    const d = props.meta.deadline || 0;
    if (!d) return null;
    return Math.max(0, Math.floor((d - now()) / 1000));
  };

  const formatRemain = () => {
    const s = remainSec();
    if (s == null) return '';
    const m = Math.floor(s / 60);
    const r = s % 60;
    return `${m}:${String(r).padStart(2, '0')}`;
  };

  const submit = async () => {
    if (submitting()) return;
    setError('');
    setSubmitting(true);
    try {
      if (customMode()) {
        const text = customText().trim();
        if (!text) {
          setError('请填写自定义方案');
          setSubmitting(false);
          return;
        }
        await replyAskUser(props.sessionId, props.callId, { customText: text });
      } else {
        const id = selected();
        if (!id) {
          setError('请选择一个方案');
          setSubmitting(false);
          return;
        }
        await replyAskUser(props.sessionId, props.callId, { optionId: id });
      }
    } catch (e: any) {
      setError(e?.message || '提交失败');
      setSubmitting(false);
    }
  };

  return (
    <div class="mt-2 rounded-xl border border-[color:var(--accent-ring)] bg-[color:var(--accent-soft)]/30 p-3 space-y-3">
      <div class="flex items-start justify-between gap-2">
        <div class="text-[13px] text-zinc-100 font-medium leading-snug">{props.meta.question}</div>
        <Show when={remainSec() != null}>
          <span class="text-[11px] text-zinc-500 tabular-nums shrink-0">剩余 {formatRemain()}</span>
        </Show>
      </div>
      <div class="space-y-1.5">
        <For each={props.meta.options || []}>
          {(opt) => {
            const active = () => !customMode() && selected() === opt.id;
            return (
              <button
                type="button"
                disabled={submitting()}
                onClick={() => { setCustomMode(false); setSelected(opt.id); }}
                class={`w-full text-left rounded-lg border px-3 py-2 transition ${
                  active()
                    ? 'border-[color:var(--accent)] bg-[color:var(--accent-soft)]'
                    : 'border-[color:var(--border-subtle)] bg-[color:var(--bg-surface)] hover:border-zinc-500'
                }`}
              >
                <div class="flex items-center gap-2">
                  <span class={`w-3.5 h-3.5 rounded-full border flex items-center justify-center shrink-0 ${active() ? 'border-[color:var(--accent)]' : 'border-zinc-600'}`}>
                    <Show when={active()}><span class="w-2 h-2 rounded-full bg-[color:var(--accent)]" /></Show>
                  </span>
                  <span class="text-[13px] text-zinc-100 font-medium">{opt.label}</span>
                  <Show when={opt.id === props.meta.recommended}>
                    <span class="text-[10px] text-[color:var(--accent)] bg-[color:var(--accent-soft)] px-1.5 py-0.5 rounded">推荐</span>
                  </Show>
                </div>
                <Show when={opt.description}>
                  <div class="mt-1 ml-5.5 pl-[22px] text-[11.5px] text-zinc-500 leading-relaxed">{opt.description}</div>
                </Show>
              </button>
            );
          }}
        </For>
        <Show when={props.meta.allow_custom !== false}>
          <button
            type="button"
            disabled={submitting()}
            onClick={() => setCustomMode(true)}
            class={`w-full text-left rounded-lg border px-3 py-2 transition ${
              customMode()
                ? 'border-[color:var(--accent)] bg-[color:var(--accent-soft)]'
                : 'border-dashed border-zinc-600 bg-transparent hover:border-zinc-500'
            }`}
          >
            <div class="flex items-center gap-2">
              <span class={`w-3.5 h-3.5 rounded-full border flex items-center justify-center shrink-0 ${customMode() ? 'border-[color:var(--accent)]' : 'border-zinc-600'}`}>
                <Show when={customMode()}><span class="w-2 h-2 rounded-full bg-[color:var(--accent)]" /></Show>
              </span>
              <span class="text-[13px] text-zinc-300 font-medium">自定义方案</span>
            </div>
          </button>
          <Show when={customMode()}>
            <textarea
              class="w-full mt-1 rounded-lg bg-zinc-900/70 border border-[color:var(--border-subtle)] px-3 py-2 text-[12.5px] text-zinc-100 outline-none focus:border-[color:var(--accent)] min-h-[72px] resize-y"
              placeholder="描述你的方案…"
              value={customText()}
              onInput={(e) => setCustomText(e.currentTarget.value)}
              disabled={submitting()}
            />
          </Show>
        </Show>
      </div>
      <Show when={error()}><div class="text-[12px] text-red-400">{error()}</div></Show>
      <div class="flex justify-end">
        <button
          type="button"
          disabled={submitting()}
          onClick={submit}
          class="h-8 px-3 rounded-md text-[12px] font-medium text-white bg-[color:var(--accent)] hover:opacity-90 disabled:opacity-50"
        >
          {submitting() ? '提交中…' : '确认选择'}
        </button>
      </div>
    </div>
  );
}

function ToolPartDisplay(props: { data: ToolPartData; overrideSessionId?: string }) {
  const session = useSession();
  const askMeta = () => parseAskUserMeta(props.data.state?.metadata);
  const isAskUser = () => props.data.tool === 'ask_user' || !!askMeta()?.ask_user;
  const status = () => props.data.state?.status ?? 'pending';
  // waitingChoice is true when an ask_user tool is running and its metadata
  // (question, options, deadline, etc.) has arrived.  As a fallback, if the tool
  // is ask_user + running but metadata hasn't been attached yet (e.g. a polling
  // fetch landed between markToolRunning and the tctx.Metadata callback), we
  // still consider the panel "waiting" so it doesn't vanish — the metadata will
  // arrive via a subsequent SSE/poll update.
  const waitingChoice = () => {
    if (!isAskUser() || status() !== 'running') return false;
    return !!askMeta() || props.data.tool === 'ask_user';
  };
  // Plan page has no coding session selected; use overrideSessionId (plan.sessionId).
  const replySessionId = () =>
    (props.overrideSessionId || '').trim() || (session.activeSession()?.id || '').trim();

  const [expanded, setExpanded] = createSignal(props.data.state?.status === 'running');
  // 停止按钮：running 中的工具调用可单独取消（不中断 agent），bash 等执行型工具适用。
  const [cancelling, setCancelling] = createSignal(false);
  const canCancel = () =>
    !isAskUser() && status() === 'running' && !!props.data.callId && !!replySessionId();
  const cancelTool = () => {
    const sid = replySessionId();
    const callId = props.data.callId;
    if (!sid || !callId || cancelling()) return;
    setCancelling(true);
    cancelToolCall(sid, callId).catch(() => setCancelling(false));
  };
  const title = () => props.data.state?.title || props.data.tool;
  const summary = () => {
    if (isAskUser()) {
      const q = askMeta()?.question || props.data.state?.input?.question;
      return q ? String(q) : null;
    }
    return summarizeInput(props.data.tool, props.data.state?.input);
  };
  const hasOutput = () => !!props.data.state?.output || !!props.data.state?.originalOutput;
  const displayOutput = () => props.data.state?.originalOutput || props.data.state?.output || '';
  const outputLineCount = () => displayOutput().split('\n').length;
  const wasCompressed = () => !!props.data.state?.originalOutput;

  // Auto-collapse when tool finishes; keep ask_user expanded while waiting.
  createEffect(() => {
    const s = status();
    if (waitingChoice()) {
      setExpanded(true);
      return;
    }
    if (s === 'completed' || s === 'error') {
      setExpanded(false);
    }
  });

  const statusColor = () => {
    switch (status()) {
      case 'running':   return 'text-[color:var(--accent)]';
      case 'completed': return 'text-emerald-400';
      case 'error':     return 'text-red-400';
      default:          return 'text-zinc-500';
    }
  };

  // Detect if this tool was cancelled (error message contains cancellation text)
  const isCancelled = () => {
    return props.data.state?.status === 'error' &&
      props.data.state?.error &&
      props.data.state.error.toLowerCase().includes('cancel');
  };

  return (
    <div class="my-2 overflow-hidden">
      <div
        role="button"
        tabindex="0"
        onClick={() => setExpanded(!expanded())}
        class="flex items-center gap-2 w-full text-left text-[12px] px-2.5 py-1.5 rounded-md cursor-pointer
               bg-[color:var(--bg-elevated)] hover:bg-[color:var(--bg-hover)]
               border border-[color:var(--border-subtle)]
               transition-colors duration-150 group"
      >
        <div class={`flex-shrink-0 ${statusColor()}`}>
          <Show when={status() === 'running'}>
            <div class="w-3.5 h-3.5 border-[1.5px] border-current border-t-transparent rounded-full animate-spin" />
          </Show>
          <Show when={status() === 'completed'}>
            <svg class="w-3.5 h-3.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.5">
              <path stroke-linecap="round" stroke-linejoin="round" d="M5 13l4 4L19 7" />
            </svg>
          </Show>
          <Show when={status() === 'error' && isCancelled()}>
            <svg class="w-3.5 h-3.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.2">
              <path stroke-linecap="round" stroke-linejoin="round" d="M18.364 18.364A9 9 0 005.636 5.636m12.728 12.728A9 9 0 015.636 5.636m12.728 12.728L5.636 5.636" />
            </svg>
          </Show>
          <Show when={status() === 'error' && !isCancelled()}>
            <svg class="w-3.5 h-3.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.5">
              <path stroke-linecap="round" stroke-linejoin="round" d="M12 9v2m0 4h.01M4.93 19h14.14c1.54 0 2.5-1.67 1.73-3L13.73 4.99c-.77-1.33-2.69-1.33-3.46 0L3.2 16c-.77 1.33.19 3 1.73 3z" />
            </svg>
          </Show>
          <Show when={status() === 'pending'}>
            <div class="w-3.5 h-3.5 border-[1.5px] border-current rounded-full opacity-60" />
          </Show>
        </div>
        <span class="text-zinc-300 font-medium shrink-0 truncate max-w-[50%]">{title()}</span>
        <Show when={props.data.tool && title() && props.data.tool !== title()}>
          <span class="text-[10px] text-zinc-600 font-mono shrink-0">{props.data.tool}</span>
        </Show>
        <Show when={isCancelled()}>
          <span class="text-[10px] text-amber-400/80 font-medium shrink-0">已取消</span>
        </Show>
        <Show when={summary()}>
          <span class="text-zinc-500 font-mono text-[11px] truncate flex-1 min-w-0">
            {summary()}
          </span>
        </Show>
        <Show when={!summary()}>
          <span class="flex-1" />
        </Show>
        <Show when={hasOutput() && !expanded()}>
          <span class="text-[10px] text-zinc-600 font-mono shrink-0">
            {outputLineCount()} {outputLineCount() === 1 ? '行' : '行'}
          </span>
        </Show>
        <Show when={canCancel()}>
          <button
            type="button"
            title="停止此命令（agent 继续运行）"
            disabled={cancelling()}
            onClick={(e) => { e.stopPropagation(); cancelTool(); }}
            class="shrink-0 w-5 h-5 rounded flex items-center justify-center text-zinc-500 hover:text-red-400 hover:bg-red-400/10 disabled:opacity-50 transition-colors"
          >
            <svg class="w-2.5 h-2.5" viewBox="0 0 24 24" fill="currentColor">
              <rect x="5" y="5" width="14" height="14" rx="2" />
            </svg>
          </button>
        </Show>
        <svg
          class={`w-3 h-3 text-zinc-600 transition-transform duration-200 shrink-0 ${expanded() ? 'rotate-90' : ''}`}
          fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.2"
        >
          <path stroke-linecap="round" stroke-linejoin="round" d="M9 5l7 7-7 7" />
        </svg>
      </div>

      <Show when={waitingChoice() && askMeta() && replySessionId()}>
        <AskUserPanel
          sessionId={replySessionId()}
          callId={resolveAskUserCallId(props.data)}
          meta={askMeta()!}
        />
      </Show>

      <Show when={expanded() && !waitingChoice()}>
        <div class="mt-1.5 ml-2 space-y-1.5 min-w-0 overflow-hidden">
          <Show when={props.data.state?.input && Object.keys(props.data.state.input).length > 0 && !isAskUser()}>
            <CodeBlock label="输入" maxHeight={160} text={safeStringify(props.data.state!.input)} />
          </Show>
          <Show when={displayOutput()}>
            <CodeBlock
              label={wasCompressed() ? '输出（原文）' : '输出'}
              maxHeight={280}
              text={displayOutput()}
            />
          </Show>
          <Show when={wasCompressed() && props.data.state?.output}>
            <CodeBlock label="发送摘要" maxHeight={120} text={props.data.state!.output || ''} />
          </Show>
          <Show when={props.data.state?.error}>
            <CodeBlock label="错误" maxHeight={160} text={props.data.state!.error || ''} />
          </Show>
        </div>
      </Show>
    </div>
  );
}

function CodeBlock(props: { label: string; text: string; maxHeight: number }) {
  const [wrap, setWrap] = createSignal(true);
  const [copied, setCopied] = createSignal(false);
  let copyTimer: ReturnType<typeof setTimeout>;

  const handleCopy = (e: MouseEvent) => {
    e.stopPropagation();
    if (!props.text) return;
    navigator.clipboard.writeText(props.text).then(() => {
      setCopied(true);
      clearTimeout(copyTimer);
      copyTimer = setTimeout(() => setCopied(false), 1500);
    }).catch(() => {});
  };

  return (
    <div class="relative group/code rounded-md border border-[color:var(--border-subtle)] bg-[color:var(--bg-surface)] overflow-hidden w-full min-w-0">
      <div class="flex items-center justify-between px-2.5 py-1 border-b border-[color:var(--border-subtle)] bg-[color:var(--bg-base)]/40">
        <span class="text-[10px] uppercase tracking-wider text-zinc-500 font-medium">{props.label}</span>
        <div class="flex items-center gap-1">
          <button
            type="button"
            onClick={(e) => { e.stopPropagation(); setWrap(!wrap()); }}
            title={wrap() ? '禁用自动换行' : '启用自动换行'}
            class={`h-6 px-2 rounded text-[10.5px] font-medium transition flex items-center gap-1
              ${wrap()
                ? 'text-[color:var(--accent)] bg-[color:var(--accent-soft)] hover:bg-[color:var(--accent-soft)]'
                : 'text-zinc-500 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)]'
              }`}
          >
            <svg class="w-3 h-3" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
              <path stroke-linecap="round" stroke-linejoin="round" d="M3 6h18M3 12h12a3 3 0 010 6h-3m0 0l3-3m-3 3l3 3M3 18h6" />
            </svg>
            {wrap() ? '已换行' : '换行'}
          </button>
          <button
            type="button"
            onClick={handleCopy}
            title="复制"
            class={`h-6 px-2 rounded text-[10.5px] font-medium transition flex items-center gap-1
              ${copied()
                ? 'text-emerald-300 bg-emerald-500/10'
                : 'text-zinc-500 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)]'
              }`}
          >
            <Show
              when={copied()}
              fallback={
                <svg class="w-3 h-3" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M9 5H7a2 2 0 00-2 2v12a2 2 0 002 2h10a2 2 0 002-2V7a2 2 0 00-2-2h-2M9 5a2 2 0 002 2h2a2 2 0 002-2M9 5a2 2 0 012-2h2a2 2 0 012 2" />
                </svg>
              }
            >
              <svg class="w-3 h-3" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.5">
                <path stroke-linecap="round" stroke-linejoin="round" d="M5 13l4 4L19 7" />
              </svg>
            </Show>
            {copied() ? '已复制' : '复制'}
          </button>
        </div>
      </div>
      <pre
        class={`text-[11.5px] text-zinc-300 font-mono leading-relaxed p-2.5 overflow-y-auto
          ${wrap() ? 'whitespace-pre-wrap break-words overflow-x-hidden' : 'whitespace-pre overflow-x-auto'}`}
        style={{ 'max-height': `${props.maxHeight}px` }}
      >
        {props.text}
      </pre>
    </div>
  );
}

function ReasoningPartDisplay(props: { data: ReasoningPartData }) {
  const [expanded, setExpanded] = createSignal(false);
  const charCount = () => props.data.text.length;
  const isLong = () => charCount() > 500;
  const preview = () => isLong() ? props.data.text.slice(0, 300) + '…' : props.data.text;

  return (
    <div class="my-2 overflow-x-auto">
      <button
        type="button"
        onClick={() => setExpanded(!expanded())}
        class="flex items-center gap-1.5 text-[12px] px-2.5 py-1 rounded-md
               text-violet-300/90 hover:text-violet-200 hover:bg-violet-500/5
               transition-colors duration-150"
      >
        <svg
          class={`w-3 h-3 transition-transform duration-200 ${expanded() ? 'rotate-90' : ''}`}
          fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.2"
        >
          <path stroke-linecap="round" stroke-linejoin="round" d="M9 5l7 7-7 7" />
        </svg>
        <svg class="w-3.5 h-3.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
          <path stroke-linecap="round" stroke-linejoin="round" d="M12 3v1m0 16v1m9-9h-1M4 12H3m15.364-6.364l-.707.707M6.343 17.657l-.707.707m12.728 0l-.707-.707M6.343 6.343l-.707-.707M16 12a4 4 0 11-8 0 4 4 0 018 0z" />
        </svg>
        <span class="font-medium">思考</span>
        <Show when={isLong()}>
          <span class="text-[10px] text-violet-400/60 font-mono ml-1">
            {charCount().toLocaleString()} 字符
          </span>
        </Show>
      </button>
      <Show when={expanded()}>
        <div class="ml-5 mt-1.5 pl-3 border-l-2 border-violet-500/20 text-[13px] text-zinc-400 whitespace-pre-wrap break-words italic leading-relaxed max-h-[400px] overflow-y-auto">
          {props.data.text}
        </div>
      </Show>
    </div>
  );
}

function parsePartData<T>(raw: unknown): T {
  if (typeof raw === 'string') {
    try { return JSON.parse(raw) as T; } catch { return {} as T; }
  }
  return (raw ?? {}) as T;
}

function messageParts(msg: MessageWithParts): Part[] {
  return Array.isArray(msg.parts) ? msg.parts : [];
}

const MAX_STRINGIFY_LEN = 10_000;

function safeStringify(obj: any): string {
  try {
    const s = JSON.stringify(obj, null, 2);
    return s.length > MAX_STRINGIFY_LEN ? s.slice(0, MAX_STRINGIFY_LEN) + '\n…（已截断）' : s;
  } catch {
    return '[无法显示]';
  }
}

function FilePartDisplay(props: { data: FilePartData }) {
  const isImage = () => (props.data.mediaType || '').startsWith('image/');
  const sizeText = () => {
    const s = props.data.size || 0;
    if (s >= 1024 * 1024) return (s / (1024 * 1024)).toFixed(1) + ' MB';
    if (s >= 1024) return Math.round(s / 1024) + ' KB';
    return s + ' B';
  };

  return (
    <div class="my-1.5">
      <Show when={isImage()}>
        <div class="rounded-lg overflow-hidden border border-[color:var(--border-subtle)] max-w-xs">
          <img
            src={`data:${props.data.mediaType};base64,${props.data.data}`}
            alt={props.data.fileName || '图片'}
            class="w-full h-auto max-h-80 object-contain bg-black/20"
          />
        </div>
      </Show>
      <div class="mt-1 flex items-center gap-2 text-[11.5px] text-zinc-400">
        <svg class="w-3.5 h-3.5 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
          <path stroke-linecap="round" stroke-linejoin="round" d="M9 12h6m-6 4h6m2 5H7a2 2 0 01-2-2V5a2 2 0 012-2h5.586a1 1 0 01.707.293l5.414 5.414a1 1 0 01.293.707V19a2 2 0 01-2 2z" />
        </svg>
        <span class="truncate max-w-[200px]">{props.data.fileName || '文件'}</span>
        <span class="text-zinc-600 shrink-0">{sizeText()}</span>
      </div>
    </div>
  );
}

function PartDisplay(props: { part: Part; typewriter?: boolean; overrideSessionId?: string }) {
  return (
    <>
      <Show when={props.part.type === 'text'}>
        <TextPartDisplay data={parsePartData<TextPartData>(props.part.data)} typewriter={props.typewriter} />
      </Show>
      <Show when={props.part.type === 'tool'}>
        <ToolPartDisplay data={parsePartData<ToolPartData>(props.part.data)} overrideSessionId={props.overrideSessionId} />
      </Show>
      <Show when={props.part.type === 'reasoning'}>
        <ReasoningPartDisplay data={parsePartData<ReasoningPartData>(props.part.data)} />
      </Show>
      <Show when={props.part.type === 'file'}>
        <FilePartDisplay data={parsePartData<FilePartData>(props.part.data)} />
      </Show>
    </>
  );
}

function UserMessage(props: {
  msg: MessageWithParts;
  onRetry?: (messageId: string) => void;
  retryDisabled?: () => boolean;
}) {
  const timestamp = () => formatTime(props.msg.info.createdAt);
  const [expanded, setExpanded] = createSignal(false);
  const [overflow, setOverflow] = createSignal(false);
  const [sendingToNote, setSendingToNote] = createSignal(false);
  const [noteSaved, setNoteSaved] = createSignal(false);
  const [retrying, setRetrying] = createSignal(false);
  const [copied, setCopied] = createSignal(false);
  let copyTimer: ReturnType<typeof setTimeout>;
  onCleanup(() => clearTimeout(copyTimer));
  const noteCtx = useNote();
  const sessionCtx = useSession();
  let contentRef: HTMLDivElement | undefined;

  const userText = () => {
    for (const p of messageParts(props.msg)) {
      if (p.type === 'text') {
        const d = parsePartData<TextPartData>(p.data);
        if (d.text) return d.text;
      }
    }
    return '';
  };

  const handleSendToNotes = async (e: MouseEvent) => {
    e.stopPropagation();
    const text = userText();
    if (!text || sendingToNote()) return;
    setSendingToNote(true);
    try {
      const model = sessionCtx.selectedModel();
      const sessionId = sessionCtx.activeSession()?.id;
      await noteCtx.createNote(text, model, sessionId, window.innerWidth, window.innerHeight);
      setNoteSaved(true);
      setTimeout(() => setNoteSaved(false), 2000);
    } catch (err) {
      console.error('send to notes failed:', err);
    } finally {
      setSendingToNote(false);
    }
  };

  const handleRetry = async (e: MouseEvent) => {
    e.stopPropagation();
    if (!props.onRetry || retrying() || props.retryDisabled?.()) return;
    setRetrying(true);
    try {
      await props.onRetry(props.msg.info.id);
    } catch (err) {
      console.error('retry failed:', err);
    } finally {
      setRetrying(false);
    }
  };

  const handleCopy = (e: MouseEvent) => {
    e.stopPropagation();
    const text = userText();
    if (!text) return;
    navigator.clipboard.writeText(text).then(() => {
      setCopied(true);
      clearTimeout(copyTimer);
      copyTimer = setTimeout(() => setCopied(false), 1500);
    }).catch(() => {});
  };

  // 常驻显示（不依赖 hover，手机端也可用）；移动端触摸目标更大，桌面端略小
  const actionBtnClass = `w-8 h-8 sm:w-7 sm:h-7 rounded-md transition flex items-center justify-center shrink-0
    disabled:pointer-events-none disabled:cursor-not-allowed touch-manipulation
    text-zinc-400 hover:text-[color:var(--accent)] hover:bg-[color:var(--accent-soft)] bg-[color:var(--bg-elevated)]`;

  // Clamp height for ~4 lines of text
  const CLAMP_HEIGHT = 112;

  function checkOverflow() {
    if (!contentRef) return;
    const el = contentRef;
    // When expanded, compare against a tall sentinel. When collapsed, check if content exceeds clamp.
    const limit = expanded() ? 9999 : CLAMP_HEIGHT;
    setOverflow(el.scrollHeight > limit + 1);
  }

  onMount(() => {
    // Defer so the DOM layout settles before measuring.
    requestAnimationFrame(() => {
      requestAnimationFrame(checkOverflow);
    });
  });

  return (
    <div class="flex justify-end animate-fade-in-right group">
      <div class="max-w-[85%] flex flex-col items-end min-w-0">
        <div class="relative min-w-0 max-w-full">
          <div
            ref={contentRef}
            classList={{
              'rounded-2xl rounded-br-sm px-4 py-2.5 border-l-2 border-l-[color:var(--accent)] border border-[color:var(--border-subtle)] min-w-0 break-words': true,
              'overflow-hidden': !expanded(),
            }}
            style={{ background: 'linear-gradient(var(--tint), var(--tint)) var(--bg-elevated)', ...(!expanded() ? { 'max-height': `${CLAMP_HEIGHT}px` } : {}) }}
          >
            <Index each={messageParts(props.msg)}>
              {(part) => <PartDisplay part={part()} />}
            </Index>
          </div>
          {/* Bottom fade to indicate truncated content */}
          <Show when={!expanded() && overflow()}>
            <div class="absolute bottom-0 left-0 right-0 h-10 pointer-events-none rounded-b-2xl"
              style={{ background: 'linear-gradient(to top, var(--bg-elevated) 20%, transparent 100%)' }}
            />
          </Show>
        </div>
        <button
          type="button"
          onClick={() => { setExpanded(!expanded()); requestAnimationFrame(checkOverflow); }}
          class="text-[11px] text-zinc-500 hover:text-zinc-300 mt-1 mr-1 px-2 py-1.5 sm:py-0.5 rounded transition touch-manipulation"
        >
          {expanded() ? '收起' : '展开'}
        </button>
        <div class="flex items-center justify-end flex-wrap gap-1 sm:gap-1.5 mt-1 mr-1">
          <span class="text-[9px] sm:text-[10px] text-zinc-600 whitespace-nowrap">{timestamp()}</span>
          <Show when={userText()}>
            <button
              type="button"
              onClick={handleCopy}
              title={copied() ? '已复制' : '复制'}
              class={`${actionBtnClass} ${copied() ? 'text-emerald-400 bg-emerald-500/10' : ''}`}
            >
              <Show
                when={copied()}
                fallback={
                  <svg class="w-4 h-4 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                    <path stroke-linecap="round" stroke-linejoin="round" d="M9 5H7a2 2 0 00-2 2v12a2 2 0 002 2h10a2 2 0 002-2V7a2 2 0 00-2-2h-2M9 5a2 2 0 002 2h2a2 2 0 002-2M9 5a2 2 0 012-2h2a2 2 0 012 2" />
                  </svg>
                }
              >
                <svg class="w-4 h-4 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.5">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M5 13l4 4L19 7" />
                </svg>
              </Show>
            </button>
          </Show>
          <Show when={userText() && props.onRetry}>
            <button
              type="button"
              onClick={handleRetry}
              disabled={retrying() || props.retryDisabled?.()}
              title="重试"
              class={actionBtnClass}
            >
              <svg class="w-4 h-4 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                <path stroke-linecap="round" stroke-linejoin="round" d="M16.023 9.348h4.992v-.001M2.985 19.644v-4.992m0 0h4.992m-4.993 0l3.181 3.183a8.25 8.25 0 0013.803-3.7M4.031 9.865a8.25 8.25 0 0113.803-3.7l3.181 3.182m0-4.991v4.99" />
              </svg>
            </button>
          </Show>
          <Show when={userText()}>
            <button
              type="button"
              onClick={handleSendToNotes}
              disabled={sendingToNote() || props.retryDisabled?.()}
              title={noteSaved() ? '已保存' : sendingToNote() ? '保存中…' : '保存到笔记'}
              class={`${actionBtnClass} ${noteSaved() ? 'text-emerald-400 bg-emerald-500/10' : ''} ${sendingToNote() ? 'opacity-60' : ''}`}
            >
              <Show when={noteSaved()} fallback={
                <svg class="w-4 h-4 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M19.5 14.25v-2.625a3.375 3.375 0 00-3.375-3.375h-1.5A1.125 1.125 0 0113.5 7.125v-1.5a3.375 3.375 0 00-3.375-3.375H8.25m0 12.75h7.5m-7.5 3H12M10.5 2.25H5.625c-.621 0-1.125.504-1.125 1.125v17.25c0 .621.504 1.125 1.125 1.125h12.75c.621 0 1.125-.504 1.125-1.125V11.25a9 9 0 00-9-9z" />
                </svg>
              }>
                <svg class="w-4 h-4 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.5">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M5 13l4 4L19 7" />
                </svg>
              </Show>
            </button>
          </Show>
        </div>
      </div>
    </div>
  );
}

function AssistantMessage(props: {
  msg: MessageWithParts;
  overrideSessionId?: string;
  onRetry?: (messageId: string) => void;
  retryDisabled?: () => boolean;
}) {
  const timestamp = () => formatTime(props.msg.info.createdAt);

  const isStreaming = () => !props.msg.info.finish && !props.msg.info.error;

  // Server-side failure (error) or interruption (aborted) — both can be resumed.
  const canRetry = () => props.msg.info.error || props.msg.info.finish === 'aborted';
  // Truncated reply: the model hit the token/context limit mid-answer (e.g. very
  // long thinking) and the turn ended without completing. Re-generate from the
  // intact history above to continue the unfinished task.
  const isTruncated = () =>
    !props.msg.info.error &&
    (props.msg.info.finish === 'length' || props.msg.info.finish === 'max_tokens');
  const [retrying, setRetrying] = createSignal(false);

  // 流诊断（后端落库的 metadata.stream）：用于区分网络中断与模型报错。
  const streamDiag = () => props.msg.info.metadata?.stream;

  const handleRetry = async (e: MouseEvent) => {
    e.stopPropagation();
    if (!props.onRetry || retrying() || props.retryDisabled?.()) return;
    setRetrying(true);
    try {
      await props.onRetry(props.msg.info.id);
    } catch (err) {
      console.error('retry failed:', err);
    } finally {
      setRetrying(false);
    }
  };

  return (
    <div class="flex gap-3 animate-fade-in-left group">
      {/* Avatar */}
      <div class="w-7 h-7 shrink-0 rounded-lg bg-[color:var(--accent)] flex items-center justify-center shadow-sm mt-0.5">
        <svg class="w-3.5 h-3.5 text-[color:var(--on-primary)]" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.4">
          <path stroke-linecap="round" stroke-linejoin="round" d="M13 10V3L4 14h7v7l9-11h-7z" />
        </svg>
      </div>

      <div class="flex-1 min-w-0">
        <div class="flex items-center gap-2 mb-1">
          <span class="text-[12px] font-semibold text-[color:var(--accent)]">MiniCode</span>
          <Show when={isStreaming()}>
            <svg class="w-3 h-3 text-[color:var(--accent)] animate-spin" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.5">
              <path stroke-linecap="round" stroke-linejoin="round" d="M12 4v4m0 8v4m8-8h-4M8 12H4" />
            </svg>
          </Show>
          <span class="text-[10px] text-zinc-600">
            {timestamp()}
          </span>
        </div>

        <div class="space-y-1 min-w-0">
          <Index each={messageParts(props.msg)}>
            {(part) => <PartDisplay part={part()} typewriter={isStreaming()} overrideSessionId={props.overrideSessionId} />}
          </Index>

          <Show when={messageParts(props.msg).length === 0 && props.msg.info.finish && !props.msg.info.error}>
            <div class="text-[13px] text-zinc-500 italic">无回复</div>
          </Show>
        </div>

        <Show when={props.msg.info.error}>
          <div class="mt-2 text-[12px] text-red-300 bg-red-950/30 border border-red-800/40 rounded-md px-3 py-2">
            <div class="flex items-start justify-between gap-2">
              <div class="min-w-0 break-words">
                <span class="font-medium">
                  {isNetworkishError(props.msg.info.error) ? '网络/网关错误：' : '错误：'}
                </span>
                {props.msg.info.error}
                <Show when={streamDiag()}>
                  <div class="mt-1 text-[10px] text-zinc-500 font-mono">
                    {(() => {
                      const d = streamDiag()!;
                      const parts = [
                        `事件 ${d.events ?? 0}`,
                        `正文 ${d.textChars ?? 0} 字`,
                        d.reasonChars ? `思考 ${d.reasonChars} 字` : '',
                        d.toolCalls ? `工具 ${d.toolCalls}` : '',
                        `finish=${d.finish || '(无)'}`,
                        `耗时 ${(d.durationMs ?? 0) / 1000}s`,
                      ].filter(Boolean);
                      return `流诊断：${parts.join(' · ')}`;
                    })()}
                  </div>
                </Show>
              </div>
              <Show when={props.onRetry}>
                <button
                  type="button"
                  onClick={handleRetry}
                  disabled={retrying() || props.retryDisabled?.()}
                  title="接续上面内容重试"
                  class="shrink-0 flex items-center gap-1 px-2.5 py-1 rounded-md border border-red-500/40 bg-red-500/15 hover:bg-red-500/25 text-red-200 text-[11px] font-medium transition disabled:opacity-60 disabled:pointer-events-none touch-manipulation"
                >
                  <svg class="w-3.5 h-3.5 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                    <path stroke-linecap="round" stroke-linejoin="round" d="M16.023 9.348h4.992v-.001M2.985 19.644v-4.992m0 0h4.992m-4.993 0l3.181 3.183a8.25 8.25 0 0013.803-3.7M4.031 9.865a8.25 8.25 0 0113.803-3.7l3.181 3.182m0-4.991v4.99" />
                  </svg>
                  {retrying() ? '重试中…' : '重试'}
                </button>
              </Show>
            </div>
          </div>
        </Show>

        <Show when={props.msg.info.finish === 'aborted'}>
          <div class="mt-2 text-[12px] text-amber-300 bg-amber-950/30 border border-amber-700/40 rounded-md px-3 py-1.5 flex items-center gap-1.5">
            <svg class="w-3.5 h-3.5 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
              <path stroke-linecap="round" stroke-linejoin="round" d="M18.364 18.364A9 9 0 005.636 5.636m12.728 12.728A9 9 0 015.636 5.636m12.728 12.728L5.636 5.636" />
            </svg>
            <span>生成已取消</span>
            <Show when={props.onRetry}>
              <button
                type="button"
                onClick={handleRetry}
                disabled={retrying() || props.retryDisabled?.()}
                title="接续上面内容重试"
                class="ml-auto shrink-0 flex items-center gap-1 px-2.5 py-1 rounded-md border border-amber-500/40 bg-amber-500/15 hover:bg-amber-500/25 text-amber-200 text-[11px] font-medium transition disabled:opacity-60 disabled:pointer-events-none touch-manipulation"
              >
                <svg class="w-3.5 h-3.5 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M16.023 9.348h4.992v-.001M2.985 19.644v-4.992m0 0h4.992m-4.993 0l3.181 3.183a8.25 8.25 0 0013.803-3.7M4.031 9.865a8.25 8.25 0 0113.803-3.7l3.181 3.182m0-4.991v4.99" />
                </svg>
                {retrying() ? '重试中…' : '重试'}
              </button>
            </Show>
          </div>
        </Show>

        <Show when={isTruncated()}>
          <div class="mt-2 text-[12px] text-sky-300 bg-sky-950/30 border border-sky-700/40 rounded-md px-3 py-1.5 flex items-center gap-1.5">
            <svg class="w-3.5 h-3.5 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
              <path stroke-linecap="round" stroke-linejoin="round" d="M13 5l7 7-7 7M5 5l7 7-7 7" />
            </svg>
            <span>回复被截断（思考/输出过长）</span>
            <Show when={props.onRetry}>
              <button
                type="button"
                onClick={handleRetry}
                disabled={retrying() || props.retryDisabled?.()}
                title="保留已输出的内容，从断点继续生成（不再丢弃截断的回复）"
                class="ml-auto shrink-0 flex items-center gap-1 px-2.5 py-1 rounded-md border border-sky-500/40 bg-sky-500/15 hover:bg-sky-500/25 text-sky-200 text-[11px] font-medium transition disabled:opacity-60 disabled:pointer-events-none touch-manipulation"
              >
                <svg class="w-3.5 h-3.5 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M13 5l7 7-7 7M5 5l7 7-7 7" />
                </svg>
                {retrying() ? '继续中…' : '继续'}
              </button>
            </Show>
          </div>
        </Show>

      </div>
    </div>
  );
}

export default function MessageItem(props: {
  msg: MessageWithParts;
  onRetry?: (messageId: string) => void;
  retryDisabled?: () => boolean;
  overrideSessionId?: string;
}) {
  const isUser = () => props.msg?.info?.role === 'user';

  return (
    <Show when={props.msg?.info}>
      <div data-message-id={props.msg.info.id}>
        <Show when={isUser()} fallback={<AssistantMessage msg={props.msg} overrideSessionId={props.overrideSessionId} onRetry={props.onRetry} retryDisabled={props.retryDisabled} />}>
          <UserMessage msg={props.msg} onRetry={props.onRetry} retryDisabled={props.retryDisabled} />
        </Show>
      </div>
    </Show>
  );
}
