import { createSignal, For, onMount } from 'solid-js';
import { getAppVersion } from '../../api/client';


interface Highlight {
  title: string;
  body: string;
  icon: string;
}

const HIGHLIGHTS: Highlight[] = [
  {
    title: '本地优先',
    body: 'Agent 在您的机器上运行，对项目拥有完整的读写权限。',
    icon: 'M3.75 9.75l7.5-6 7.5 6m-13.5 0v9a1.5 1.5 0 001.5 1.5h3.75v-6h4.5v6h3.75a1.5 1.5 0 001.5-1.5v-9m-13.5 0H3m18 0h-1.5',
  },
  {
    title: '自带模型',
    body: '连接 Anthropic、OpenAI、OpenRouter、Google、Mistral 或任意自定义端点。',
    icon: 'M9.813 15.904L9 18.75l-.813-2.846a4.5 4.5 0 00-3.09-3.09L2.25 12l2.846-.813a4.5 4.5 0 003.09-3.09L9 5.25l.813 2.846a4.5 4.5 0 003.09 3.09L15.75 12l-2.847.813a4.5 4.5 0 00-3.09 3.091z',
  },
  {
    title: '持久化会话',
    body: '每次对话都会保存并可恢复。随时从上次中断处继续。',
    icon: 'M12 8v4l3 3m6-3a9 9 0 11-18 0 9 9 0 0118 0z',
  },
  {
    title: '键盘优先',
    body: '为终端用户打造。发送、中止、切换会话，无需离开主键区。',
    icon: 'M6.75 3.75h.008v.008H6.75v-.008zM6.75 7.5h.008v.008H6.75V7.5zm0 3.75h.008v.008H6.75v-.008zM10.5 3.75h.008v.008H10.5v-.008zM10.5 7.5h.008v.008H10.5V7.5zm0 3.75h.008v.008H10.5v-.008zM14.25 3.75h.008v.008h-.008v-.008zM14.25 7.5h.008v.008h-.008V7.5zm0 3.75h.008v.008h-.008v-.008zM17.25 3.75h.008v.008h-.008v-.008zM17.25 7.5h.008v.008h-.008V7.5zm0 3.75h.008v.008h-.008v-.008zM4.5 18.75h15a.75.75 0 00.75-.75v-1.5a.75.75 0 00-.75-.75h-15a.75.75 0 00-.75.75v1.5a.75.75 0 00.75.75z',
  },
];

interface BuildRow {
  label: string;
  value: string;
  mono?: boolean;
}

const BUILD: BuildRow[] = [
  { label: '版本', value: '加载中…', mono: true },
  { label: '前端', value: 'SolidJS · Vite',   mono: false },
  { label: '引擎',   value: 'Go',               mono: false },
  { label: '许可证',  value: 'MIT',              mono: false },
];

export default function AboutSettings() {
  const [version, setVersion] = createSignal('dev');

  onMount(async () => {
    try {
      const { version: v } = await getAppVersion();
      setVersion(v);
    } catch {
      // keep default 'dev'
    }
  });

  const buildInfo = () => [
    { ...BUILD[0], value: version() },
    ...BUILD.slice(1),
  ];

  return (
    <div class="page-shell-full">
      {/* Hero */}
      <header class="relative mb-12">
        <div class="relative flex flex-col items-center text-center">
          <div class="relative mb-5">
            <div class="absolute inset-0 rounded-2xl bg-[color:var(--accent)] blur-xl opacity-40" />
            <div class="relative w-16 h-16 rounded-2xl bg-[color:var(--accent)] flex items-center justify-center shadow-lg ring-1 ring-white/10">
              <svg class="w-8 h-8 text-[color:var(--on-primary)]" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.4">
                <path stroke-linecap="round" stroke-linejoin="round" d="M13 10V3L4 14h7v7l9-11h-7z" />
              </svg>
            </div>
          </div>
          <h1 class="text-3xl font-semibold tracking-tight text-zinc-50">MiniCode <span class="text-lg font-mono text-zinc-500">{version()}</span></h1>
          <p class="text-[14px] text-zinc-400 mt-2 max-w-md leading-relaxed">
            一款扎根于终端的编码 Agent — 搭配快速、现代的 Web UI 驱动。
          </p>
        </div>
      </header>

      {/* Highlights */}
      <section class="mb-8">
        <div class="flex items-baseline justify-between mb-4">
          <h2 class="text-[12px] uppercase tracking-wider text-zinc-500 font-semibold">
            亮点
          </h2>
        </div>
        <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <For each={HIGHLIGHTS}>
            {(h) => (
              <div class="group rounded-xl border border-[color:var(--border-subtle)] bg-[color:var(--bg-surface)] p-4 hover:border-[color:var(--border-default)] transition">
                <div class="w-9 h-9 rounded-lg bg-[color:var(--bg-elevated)] border border-[color:var(--border-subtle)] flex items-center justify-center text-[color:var(--accent)] mb-3 transition">
                  <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.7">
                    <path stroke-linecap="round" stroke-linejoin="round" d={h.icon} />
                  </svg>
                </div>
                <div class="text-[13.5px] font-semibold text-zinc-100">{h.title}</div>
                <p class="text-[12px] text-zinc-500 mt-1 leading-relaxed">{h.body}</p>
              </div>
            )}
          </For>
        </div>
      </section>

      {/* Build info */}
      <section>
        <div class="flex items-baseline justify-between mb-4">
          <h2 class="text-[12px] uppercase tracking-wider text-zinc-500 font-semibold">
            构建信息
          </h2>
        </div>
        <div class="rounded-xl border border-[color:var(--border-subtle)] bg-[color:var(--bg-surface)] overflow-hidden">
          <div class="divide-y divide-[color:var(--border-subtle)]">
            <For each={buildInfo()}>
              {(row) => (
                <div class="flex items-center justify-between px-5 py-3">
                  <span class="text-[12px] text-zinc-500">{row.label}</span>
                  <span class={`text-[12.5px] text-zinc-200 ${row.mono ? 'font-mono' : ''}`}>
                    {row.value}
                  </span>
                </div>
              )}
            </For>
          </div>
        </div>
      </section>

      {/* Footer signature */}
      <p class="mt-10 text-center text-[11px] text-zinc-600">
        为终端用户打造。
      </p>
    </div>
  );
}
