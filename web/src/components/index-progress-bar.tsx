interface IndexProgress {
  total: number;
  completed: number;
  failed: number;
  percent: number;
}

interface IndexProgressBarProps {
  progress: IndexProgress;
  variant?: 'inline' | 'stacked';
  barClass?: string;
}

function ProgressTrack(props: { percent: number; class?: string }) {
  return (
    <div class={`h-1.5 bg-[color:var(--bg-elevated)] rounded-full overflow-hidden ${props.class ?? ''}`}>
      <div
        class="h-full bg-[color:var(--accent)] rounded-full transition-all duration-500 ease-out"
        style={{ width: `${props.percent}%` }}
      />
    </div>
  );
}

function ProgressLabel(props: { progress: IndexProgress; class?: string }) {
  const p = () => props.progress;
  return (
    <span class={`font-mono tabular-nums ${props.class ?? ''}`}>
      {p().percent}% · {p().completed + p().failed} / {p().total} 个文件
      {p().failed > 0 ? ` · ${p().failed} 失败` : ''}
    </span>
  );
}

export default function IndexProgressBar(props: IndexProgressBarProps) {
  const p = () => props.progress;

  if (props.variant === 'stacked') {
    return (
      <div class="flex flex-col items-center gap-2">
        <ProgressTrack percent={p().percent} class={props.barClass ?? 'w-48'} />
        <p class="text-[12px] text-zinc-400">
          <ProgressLabel progress={p()} />
        </p>
      </div>
    );
  }

  return (
    <div class="shrink-0 px-4 py-1.5 border-b border-[color:var(--border-subtle)] bg-[color:var(--bg-surface)]">
      <div class="flex items-center gap-3">
        <ProgressTrack percent={p().percent} class="flex-1 min-w-0" />
        <ProgressLabel progress={p()} class="text-[10px] text-zinc-500 shrink-0" />
      </div>
    </div>
  );
}
