import { useParams, useNavigate } from '@solidjs/router';
import { createEffect, on } from 'solid-js';

/** Legacy route — redirects into plan detail kanban tab. */
export default function PlanTasksPage() {
  const params = useParams();
  const navigate = useNavigate();

  createEffect(on(() => params.id, (id) => {
    if (id) navigate(`/plan/${id}?tab=kanban`, { replace: true });
  }));

  return null;
}
