// Unified polling intervals.
//
// Every poll in the app draws its period from these constants so the cadence
// stays consistent across surfaces (plan vs session) and is tuned in one place.
// The WS/SSE event stream is the primary channel; these polls exist only as a
// safety net because push was historically unreliable (see comments in
// plan/session context). fast polls back up the live run state, slow polls back
// up low-frequency metadata / indexing / tasks.
export const FAST_POLL_MS = 2000; // agent run-state authority (plan + session)
export const LOW_FREQ_POLL_MS = 20000; // unified low-frequency safety net (messages/title/tasks)
export const INDEX_POLL_MS = 1000; // indexing progress (docindex / file explorer)
