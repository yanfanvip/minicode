# KV Cache Prefix Stability Implementation Plan

> **For agentic workers:** Execute task-by-task. Steps use checkbox syntax.

**Goal:** Persist tool-result compression at turn end, move L1 into the current user message, embed stable tool schema in L0, add prefix-accumulation cache breakpoints, and show API-sourced cacheRead/input absolutes in monitoring.

**Architecture:** Historical messages freeze after first write; compression only at turn end/compaction with `OriginalOutput` preserved. Request order: `[L0+tools text][frozen history][current user+L1][new msgs]` with cache_control on L0 and last stable message.

**Tech Stack:** Go agent/provider/session, SolidJS cache monitoring UI

**Spec:** `documents/KVCache_PrefixStability_Design_20260711.md`

---

### Task 1: OriginalOutput field
### Task 2: token_opt deterministic compress + config + persist API
### Task 3: loop wiring (L0 schema, L1→user, turn-end persist, no ephemeral compress)
### Task 4: provider prefix breakpoints
### Task 5: cache stats + UI
### Task 6: tests + doc sync
