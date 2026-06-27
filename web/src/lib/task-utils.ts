import type { Task } from '../api/client';

/** True when a completed chain task failed to merge into the shared chain branch. */
export function isChainMergeFailed(task: Task | null | undefined): boolean {
  return (
    task?.status === 'completed' &&
    !!task.chainBranch &&
    !!task.prError?.startsWith('chain merge failed:')
  );
}
