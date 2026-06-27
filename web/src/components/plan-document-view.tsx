import { Show, createMemo } from 'solid-js';
import { usePlan } from '../context/plan';
import { hasPlanDocumentContent } from '../lib/plan-ui';
import MarkdownContent from './markdown-content';

export default function PlanDocumentView() {
  const plan = usePlan();

  const displayContent = createMemo(() => {
    const doc = plan.planDocument()?.content;
    if (hasPlanDocumentContent(doc)) return doc!;
    return '';
  });

  const hasDraft = () => plan.activePlan()?.hasDraft || displayContent().length > 0;

  return (
    <div class="flex-1 overflow-y-auto min-h-0">
      <div class="max-w-3xl mx-auto px-3 sm:px-4 md:px-8 py-4 sm:py-6 md:py-8">
        <Show
          when={hasDraft()}
          fallback={
            <div class="flex flex-col items-center justify-center py-16 text-center">
              <div class="w-14 h-14 rounded-2xl bg-[color:var(--accent-soft)] border border-[color:var(--border-subtle)] flex items-center justify-center mb-4">
                <svg class="w-6 h-6 text-[color:var(--accent)]" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.6">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M9 12h6m-6 4h6m2 5H7a2 2 0 01-2-2V5a2 2 0 012-2h5.586a1 1 0 01.707.293l5.414 5.414a1 1 0 01.293.707V19a2 2 0 01-2 2z" />
                </svg>
              </div>
              <p class="text-[14px] font-medium text-zinc-300 mb-1">规划文档将在这里显示</p>
              <p class="text-[12px] text-zinc-500 max-w-sm">
                Agent 完成规划后会通过 submit_plan 保存文档，内容将显示在这里。
              </p>
            </div>
          }
        >
          <MarkdownContent text={displayContent()} class="prose-plan" />
        </Show>
      </div>
    </div>
  );
}
