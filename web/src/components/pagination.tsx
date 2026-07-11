import { For, Show } from 'solid-js';

interface PaginationProps {
  page: number;
  pageSize: number;
  total: number;
  loading?: boolean;
  pageSizeOptions?: number[];
  onPageChange: (page: number) => void;
  onPageSizeChange?: (pageSize: number) => void;
}

function clampPage(page: number, totalPages: number): number {
  return Math.max(1, Math.min(page, totalPages));
}

function visiblePages(page: number, totalPages: number): number[] {
  const start = Math.max(1, page - 2);
  const end = Math.min(totalPages, start + 4);
  const realStart = Math.max(1, end - 4);
  const pages: number[] = [];
  for (let p = realStart; p <= end; p++) pages.push(p);
  return pages;
}

export default function Pagination(props: PaginationProps) {
  const totalPages = () => Math.max(1, Math.ceil(props.total / props.pageSize));
  const currentPage = () => clampPage(props.page, totalPages());
  const startItem = () => props.total === 0 ? 0 : (currentPage() - 1) * props.pageSize + 1;
  const endItem = () => Math.min(props.total, currentPage() * props.pageSize);
  const options = () => props.pageSizeOptions ?? [12, 24, 48];

  return (
    <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3 text-[12px] text-zinc-500">
      <div class="flex items-center gap-2">
        <span>
          {props.total === 0
            ? '暂无数据'
            : `第 ${startItem()}-${endItem()} 条，共 ${props.total} 条`}
        </span>
        <Show when={props.onPageSizeChange}>
          <select
            value={props.pageSize}
            disabled={props.loading}
            onChange={(e) => props.onPageSizeChange?.(Number(e.currentTarget.value))}
            class="h-7 px-2 rounded-md bg-[color:var(--bg-surface)] border border-[color:var(--border-subtle)] text-zinc-400 focus:outline-none focus:border-[color:var(--border-default)] disabled:opacity-50"
          >
            <For each={options()}>
              {(size) => <option value={size}>{size} / 页</option>}
            </For>
          </select>
        </Show>
      </div>

      <div class="flex items-center gap-1">
        <button
          type="button"
          disabled={props.loading || currentPage() <= 1}
          onClick={() => props.onPageChange(1)}
          class="h-7 px-2 rounded-md border border-[color:var(--border-subtle)] bg-[color:var(--bg-surface)] text-zinc-400 hover:text-zinc-200 hover:border-[color:var(--border-default)] disabled:opacity-40 disabled:cursor-not-allowed transition"
        >
          首页
        </button>
        <button
          type="button"
          disabled={props.loading || currentPage() <= 1}
          onClick={() => props.onPageChange(currentPage() - 1)}
          class="h-7 px-2 rounded-md border border-[color:var(--border-subtle)] bg-[color:var(--bg-surface)] text-zinc-400 hover:text-zinc-200 hover:border-[color:var(--border-default)] disabled:opacity-40 disabled:cursor-not-allowed transition"
        >
          上一页
        </button>
        <For each={visiblePages(currentPage(), totalPages())}>
          {(p) => (
            <button
              type="button"
              disabled={props.loading}
              onClick={() => props.onPageChange(p)}
              class={`h-7 min-w-7 px-2 rounded-md border transition disabled:opacity-50
                ${p === currentPage()
                  ? 'border-[color:var(--accent)] bg-[color:var(--accent-soft)] text-[color:var(--accent)]'
                  : 'border-[color:var(--border-subtle)] bg-[color:var(--bg-surface)] text-zinc-400 hover:text-zinc-200 hover:border-[color:var(--border-default)]'
                }`}
            >
              {p}
            </button>
          )}
        </For>
        <button
          type="button"
          disabled={props.loading || currentPage() >= totalPages()}
          onClick={() => props.onPageChange(currentPage() + 1)}
          class="h-7 px-2 rounded-md border border-[color:var(--border-subtle)] bg-[color:var(--bg-surface)] text-zinc-400 hover:text-zinc-200 hover:border-[color:var(--border-default)] disabled:opacity-40 disabled:cursor-not-allowed transition"
        >
          下一页
        </button>
        <button
          type="button"
          disabled={props.loading || currentPage() >= totalPages()}
          onClick={() => props.onPageChange(totalPages())}
          class="h-7 px-2 rounded-md border border-[color:var(--border-subtle)] bg-[color:var(--bg-surface)] text-zinc-400 hover:text-zinc-200 hover:border-[color:var(--border-default)] disabled:opacity-40 disabled:cursor-not-allowed transition"
        >
          末页
        </button>
      </div>
    </div>
  );
}
