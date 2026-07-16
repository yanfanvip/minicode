# Model Request Params Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Per-model configurable LLM request params (sampling + custom key/value) via settings UI, applied in RunLoop.

**Architecture:** Store JSON on `model_preference.request_params`; validate on save; inject into `StreamRequest.RequestParams` in RunLoop; merge into OpenAI/Anthropic request JSON after typed marshal. UI: config button + dynamic table modal on model row.

**Tech Stack:** Go, SQLite/Goose, SolidJS, existing `/models/preference` API

## Global Constraints

- Types: string | number | string[] only
- Reserved keys never overwritten: model, messages, tools, stream, stream_options, system, metadata, input, max_tokens, max_completion_tokens, reasoning, reasoning_effort, thinking, enable_thinking, cache_control
- Builtin sampling keys: temperature, top_p, min_p, frequency_penalty, presence_penalty
- Omit `requestParams` in POST → preserve existing; `{}` → clear
- Apply only in RunLoop; not title/compaction/probe
- No automatic git commits unless user asks

---

### Task 1: DB + preference store + validation

**Files:**
- Create: `internal/db/041_model_request_params.sql`
- Create: `internal/provider/request_params.go` (ValidateRequestParams, MergeRequestBody, reserved/builtin sets)
- Create: `internal/provider/request_params_test.go`
- Modify: `internal/session/schema.go`, `internal/session/model_store.go`

- [x] Migration adds `request_params TEXT NOT NULL DEFAULT ''`
- [x] Store read/write JSON; `GetModelPreference(db, id)` helper
- [x] `SetModelPreference` writes `request_params` column
- [x] Unit tests for validate + merge

### Task 2: API + GET models

**Files:**
- Modify: `internal/server/model_routes.go`, `internal/server/config_routes.go`

- [x] POST preference: optional `requestParams` (RawMessage); omit preserves
- [x] GET models: include `requestParams` on each entry

### Task 3: Provider merge + RunLoop inject

**Files:**
- Modify: `internal/provider/provider.go`, `openai.go`, `anthropic.go`
- Modify: `internal/agent/loop.go`, `internal/server/server.go`

- [x] `StreamRequest.RequestParams`
- [x] After marshal typed body, `MergeRequestBody` then send
- [x] LoopRunner loads prefs via `GlobalDB` or callback; set on streamReq

### Task 4: Frontend modal

**Files:**
- Modify: `web/src/api/client.ts`, `web/src/pages/settings/models.tsx`
- Optionally: `web/src/context/session.tsx` if toggle must not wipe params (backend omit handles it)

- [x] ModelInfo.requestParams; ModelPreference.requestParams?
- [x] Config button left of 设为默认; modal with dynamic table
- [x] Prefill 5 sampling keys; array value editor; save/clear

### Task 5: Docs sync

**Files:**
- Create/update: `documents/` brief note on model request params

- [x] Short design/API note under documents/
