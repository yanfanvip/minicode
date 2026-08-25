import { Show } from 'solid-js';

interface ConfirmDialogProps {
  title: string;
  message: string;
  confirmLabel?: string;
  onConfirm: () => void;
  onCancel: () => void;
  danger?: boolean;
}

export function ConfirmDialog(props: ConfirmDialogProps) {
  return (
    <div class="fixed inset-0 z-[300] flex items-center justify-center" onMouseDown={props.onCancel}>
      <div class="absolute inset-0 bg-black/50" />
      <div
        class="relative bg-[color:var(--bg-surface)] border border-[color:var(--border-subtle)] rounded-xl shadow-2xl p-5 w-[360px] max-w-[90vw]"
        onMouseDown={(e) => e.stopPropagation()}
      >
        <h3 class="text-[14px] font-medium text-zinc-200 mb-2">{props.title}</h3>
        <p class="text-[13px] text-zinc-400 mb-5 whitespace-pre-wrap">{props.message}</p>
        <div class="flex justify-end gap-2">
          <button
            type="button"
            onClick={props.onCancel}
            class="px-3 py-1.5 text-[13px] rounded-lg bg-[color:var(--bg-elevated)] text-zinc-300 hover:text-zinc-100 hover:bg-[color:var(--bg-hover)] transition"
          >
            取消
          </button>
          <button
            type="button"
            onClick={props.onConfirm}
            class={`px-3 py-1.5 text-[13px] font-medium rounded-lg transition ${
              props.danger
                ? 'bg-red-500/90 text-white hover:bg-red-500'
                : 'bg-[color:var(--accent)] text-white hover:opacity-90'
            }`}
          >
            {props.confirmLabel ?? '确认'}
          </button>
        </div>
      </div>
    </div>
  );
}