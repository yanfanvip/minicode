import { getAPIPath } from '../lib/webroot';
import { getActiveWorkspace, withWorkspaceQuery } from '../lib/workspace';

const BASE_URL = import.meta.env.VITE_API_URL || '';

function apiPath(): string {
  if (BASE_URL) return `${BASE_URL.replace(/\/+$/, '')}/api`;
  return getAPIPath();
}

function workspaceHeaders(): Record<string, string> {
  // NOTE: We intentionally do NOT put the workspace path into an HTTP
  // header.  HTTP header values must be ISO-8859-1, so paths containing
  // characters outside that range (e.g. Chinese) cause fetch() to throw
  // "String contains non ISO-8859-1 code point".
  //
  // The workspace directory is already sent as a query parameter via
  // withWorkspaceQuery() (properly URI-encoded), which the server
  // resolves in resolveDir().  No header is needed.
  return {};
}

// Get the active workspace directory (URL param, sessionStorage, or server default).
export function getWorkspace(): string {
  return getActiveWorkspace();
}

export async function fetchAPI<T>(path: string, opts?: RequestInit): Promise<T> {
  const url = `${apiPath()}${withWorkspaceQuery(path)}`;
  const res = await fetch(url, {
    headers: {
      'Content-Type': 'application/json',
      ...workspaceHeaders(),
      ...(opts?.headers as Record<string, string> | undefined),
    },
    ...opts,
  });
  if (res.status === 204) return undefined as T;
  if (!res.ok) {
    const text = await res.text();
    throw new Error(`API error ${res.status}: ${text}`);
  }

  // The server Base64-encodes JSON responses to avoid antivirus false-positive
  // malware detection on code snippets in the response body. Detect via header.
  if (res.headers.get('X-Content-Encoded') === 'base64') {
    const base64Text = await res.text();
    const jsonText = decodeBase64(base64Text);
    return JSON.parse(jsonText) as T;
  }

  return res.json();
}

function decodeBase64(base64: string): string {
  // Decode base64 to binary string, then interpret as UTF-8 to support non-ASCII characters (e.g. Chinese)
  const binary = atob(base64);
  const bytes = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i++) {
    bytes[i] = binary.charCodeAt(i);
  }
  return new TextDecoder('utf-8').decode(bytes);
}

// Session API
export interface Session {
  id: string;
  projectId: string;
  directory: string;
  title: string;
  model?: string;
  sessionType?: string;
  permission?: string;
  compactionSummary?: string;
  memoryTokensSaved?: number;
  createdAt: number;
  updatedAt: number;
  /** 最近活动时间（毫秒）：会话更新/最近消息创建/最近部件更新的最大值 */
  lastActivity?: number;
}

export function listSessions(directory?: string): Promise<Session[]> {
  const path = withWorkspaceQuery('/session', directory);
  const extra = directory && !getActiveWorkspace()
    ? `${path.includes('?') ? '&' : '?'}directory=${encodeURIComponent(directory)}`
    : '';
  return fetchAPI(`${path}${extra}`);
}

export function createSession(directory?: string, model?: string, sessionType?: string): Promise<Session> {
  const body: Record<string, unknown> = { directory, model };
  if (sessionType) body.sessionType = sessionType;
  return fetchAPI(withWorkspaceQuery('/session', directory), {
    method: 'POST',
    body: JSON.stringify(body),
  });
}

export function updateSession(id: string, updates: { title?: string; model?: string; permission?: string; sessionType?: string }): Promise<Session> {
  return fetchAPI(`/session/${id}`, {
    method: 'PATCH',
    body: JSON.stringify(updates),
  });
}

export function getSession(id: string): Promise<Session> {
  return fetchAPI(`/session/${id}`);
}

export function deleteSession(id: string): Promise<void> {
  return fetchAPI(`/session/${id}`, { method: 'DELETE' });
}

// Message API
export interface TokenCounts {
  total?: number;
  input?: number;
  output?: number;
  reasoning?: number;
  cacheRead?: number;
  cacheWrite?: number;
}

export interface MessageInfo {
  id: string;
  sessionId: string;
  role: 'user' | 'assistant';
  agent?: string;
  parentId?: string;
  finish?: string;
  error?: string;
  cost?: number;
  tokens?: TokenCounts;
  createdAt: number;
  metadata?: { stream?: StreamDiagnostics };
}

/** 后端流式响应诊断（落库于 message.metadata.stream），用于排查「无回复/断流」。 */
export interface StreamDiagnostics {
  events?: number;
  textChars?: number;
  reasonChars?: number;
  toolCalls?: number;
  errors?: number;
  finish?: string;
  durationMs?: number;
}

/** 网关/网络层错误特征：与模型侧报错区分，可安全重试。 */
export function isNetworkishError(err: string | undefined | null): boolean {
  if (!err) return false;
  const lower = err.toLowerCase();
  return /stream (read error|error|interrupted)|connection|timeout|deadline|refused|eof|internal_error|received from peer|overloaded|\b(429|5\d{2})\b/.test(lower);
}

export interface FilePartData {
  fileName: string;
  mediaType: string;
  data: string; // base64-encoded file bytes
  size: number;
}

export interface Part {
  id: string;
  messageId: string;
  sessionId: string;
  type: 'text' | 'tool' | 'reasoning' | 'file';
  data: TextPartData | ToolPartData | ReasoningPartData | FilePartData;
  createdAt: number;
  updatedAt: number;
}

export interface TextPartData {
  text: string;
}

export interface ToolPartData {
  tool: string;
  callId: string;
  state: ToolState;
}

export interface ToolState {
  status: 'pending' | 'running' | 'completed' | 'error';
  input: any;
  output?: string;
  originalOutput?: string;
  error?: string;
  title?: string;
  metadata?: any;
}

/** Extract the tool state status of a part, if it is a tool part. */
export function toolPartStatus(p: Part): ToolState['status'] | undefined {
  if (p.type !== 'tool') return undefined;
  return (p.data as ToolPartData | undefined)?.state?.status;
}

/**
 * True when a tool part has reached a state it must never leave
 * (completed/error). Used to block stale out-of-order updates from
 * resurrecting a finished tool back into a spinner.
 */
export function isTerminalToolStatus(s: ToolState['status'] | undefined): boolean {
  return s === 'completed' || s === 'error';
}

export interface ReasoningPartData {
  text: string;
}

export interface MessageWithParts {
  info: MessageInfo;
  parts: Part[];
}

export interface MessagePage {
  items: MessageWithParts[];
  hasMoreOlder: boolean;
  hasMoreNewer: boolean;
}

function normalizeMessage(message: MessageWithParts): MessageWithParts {
  return {
    ...message,
    parts: Array.isArray(message.parts) ? message.parts : [],
  };
}

function normalizeMessagePage(page: MessagePage): MessagePage {
  return {
    ...page,
    items: Array.isArray(page.items) ? page.items.map(normalizeMessage) : [],
  };
}

export function getMessages(sessionId: string, before?: string): Promise<MessagePage> {
  const params = before ? `?before=${encodeURIComponent(before)}` : '';
  return fetchAPI<MessagePage>(`/session/${sessionId}/message${params}`).then(normalizeMessagePage);
}

export function getMessagesAfter(sessionId: string, after: string): Promise<MessagePage> {
  return fetchAPI<MessagePage>(`/session/${sessionId}/message?after=${encodeURIComponent(after)}`).then(normalizeMessagePage);
}

export function getMessagesAround(sessionId: string, around: string): Promise<MessagePage> {
  return fetchAPI<MessagePage>(`/session/${sessionId}/message?around=${encodeURIComponent(around)}`).then(normalizeMessagePage);
}

export function getMessage(sessionId: string, messageId: string): Promise<MessageWithParts> {
  return fetchAPI<MessageWithParts>(`/session/${sessionId}/message/${encodeURIComponent(messageId)}`).then(normalizeMessage);
}

export interface UserPrompt {
  id: string;
  text: string;
  createdAt: number;
}

export function getUserPrompts(sessionId: string): Promise<UserPrompt[]> {
  return fetchAPI(`/session/${sessionId}/message/user-prompts`);
}

export interface PromptFile {
  fileName: string;
  mediaType: string;
  data: string; // base64-encoded file bytes
}

export function sendPrompt(
  sessionId: string,
  content: string,
  model?: string,
  viewportWidth?: number,
  viewportHeight?: number,
  agent?: string,
  reasoningMode?: string,
  files?: PromptFile[],
): Promise<void> {
  const body: Record<string, unknown> = { content };
  if (model) body.model = model;
  if (agent) body.agent = agent;
  if (viewportWidth) body.viewportWidth = viewportWidth;
  if (viewportHeight) body.viewportHeight = viewportHeight;
  if (reasoningMode) body.reasoningMode = reasoningMode;
  if (files && files.length > 0) body.files = files;
  return fetchAPI(`/session/${sessionId}/prompt`, {
    method: 'POST',
    body: JSON.stringify(body),
  });
}

export interface PromptQueueItem {
  id: string;
  sessionId: string;
  content: string;
  agent: string;
  model?: string;
  reasoningMode?: string;
  viewportWidth?: number;
  viewportHeight?: number;
  files?: PromptFile[];
  /** 标记为“立即发送”：运行中的 agent 会在下一步安全点插入该消息，不中断当前任务 */
  injectNow?: boolean;
  position: number;
  createdAt: number;
}

export interface EnqueuePromptResult {
  queued: boolean;
  item?: PromptQueueItem;
  items: PromptQueueItem[];
}

export function getPromptQueue(sessionId: string): Promise<PromptQueueItem[]> {
  return fetchAPI(`/session/${sessionId}/prompt-queue`);
}

export function enqueuePrompt(
  sessionId: string,
  content: string,
  opts?: {
    model?: string;
    agent?: string;
    viewportWidth?: number;
    viewportHeight?: number;
    reasoningMode?: string;
    files?: PromptFile[];
  },
): Promise<EnqueuePromptResult> {
  const body: Record<string, unknown> = { content, agent: opts?.agent || 'build' };
  if (opts?.model) body.model = opts.model;
  if (opts?.viewportWidth) body.viewportWidth = opts.viewportWidth;
  if (opts?.viewportHeight) body.viewportHeight = opts.viewportHeight;
  if (opts?.reasoningMode) body.reasoningMode = opts.reasoningMode;
  if (opts?.files && opts.files.length > 0) body.files = opts.files;
  return fetchAPI(`/session/${sessionId}/prompt-queue`, {
    method: 'POST',
    body: JSON.stringify(body),
  });
}

export function updatePromptQueueItem(sessionId: string, itemId: string, content: string): Promise<PromptQueueItem> {
  return fetchAPI(`/session/${sessionId}/prompt-queue/${encodeURIComponent(itemId)}`, {
    method: 'PATCH',
    body: JSON.stringify({ content }),
  });
}

export function deletePromptQueueItem(sessionId: string, itemId: string): Promise<void> {
  return fetchAPI(`/session/${sessionId}/prompt-queue/${encodeURIComponent(itemId)}`, {
    method: 'DELETE',
  });
}

export interface SendNowResult {
  items: PromptQueueItem[];
  /** true 表示会话空闲，已立即启动新任务；false 表示运行中，消息将在合适时机插入 */
  started: boolean;
}

export function sendNowPromptQueueItem(sessionId: string, itemId: string): Promise<SendNowResult> {
  return fetchAPI(`/session/${sessionId}/prompt-queue/${encodeURIComponent(itemId)}/send-now`, {
    method: 'POST',
  });
}

export interface UploadResult {
  messageId: string;
  partId: string;
  fileName: string;
  mediaType: string;
  size: number;
}

export function uploadFile(sessionId: string, fileName: string, mediaType: string, base64Data: string): Promise<UploadResult> {
  return fetchAPI(`/session/${sessionId}/upload`, {
    method: 'POST',
    body: JSON.stringify({ fileName, mediaType, data: base64Data }),
  });
}

export function retryPrompt(
  sessionId: string,
  messageId: string,
  opts?: {
    model?: string;
    agent?: string;
    viewportWidth?: number;
    viewportHeight?: number;
    reasoningMode?: string;
  },
): Promise<void> {
  const body: Record<string, unknown> = { messageId };
  if (opts?.model) body.model = opts.model;
  if (opts?.agent) body.agent = opts.agent;
  if (opts?.viewportWidth) body.viewportWidth = opts.viewportWidth;
  if (opts?.viewportHeight) body.viewportHeight = opts.viewportHeight;
  if (opts?.reasoningMode) body.reasoningMode = opts.reasoningMode;
  return fetchAPI(`/session/${sessionId}/retry`, {
    method: 'POST',
    body: JSON.stringify(body),
  });
}

export function replyPermission(sessionId: string, permissionId: string, response: string): Promise<void> {
  return fetchAPI(`/session/${sessionId}/permission/${permissionId}`, {
    method: 'POST',
    body: JSON.stringify({ response }),
  });
}

export function replyAskUser(
  sessionId: string,
  callId: string | undefined,
  body: { optionId?: string; customText?: string },
): Promise<void> {
  const payload: Record<string, string> = { ...body } as Record<string, string>;
  const id = (callId || '').trim();
  if (id) payload.callId = id;
  return fetchAPI(`/session/${sessionId}/ask-user`, {
    method: 'POST',
    body: JSON.stringify(payload),
  });
}

export function abortSession(sessionId: string): Promise<void> {
  return fetchAPI(`/session/${sessionId}/abort`, { method: 'POST' });
}

/** 取消单个进行中的工具调用（如 bash 停止按钮），不中断 agent。 */
export function cancelToolCall(sessionId: string, callId: string): Promise<void> {
  return fetchAPI(`/session/${sessionId}/tool/${encodeURIComponent(callId)}/cancel`, { method: 'POST' });
}

export interface SessionStatus {
  sessionId: string;
  running: boolean;
}

export function getSessionStatus(sessionId: string): Promise<SessionStatus> {
  return fetchAPI(`/session/${sessionId}/status`);
}

export interface RunningSessionsResponse {
  sessionIds: string[];
}

export function getRunningSessions(): Promise<RunningSessionsResponse> {
  return fetchAPI('/running-sessions');
}

// Config API
export interface ConfigInfo {
  directory: string;
  port: number;
  memoryEnabled: boolean;
  memoryProvider: string;
  memoryEmbedModel?: string;
}

export function getConfig(): Promise<ConfigInfo> {
  return fetchAPI('/config');
}

// Memory config API
export interface MemoryConfig {
  enabled: boolean;
  embedProviderId: string;
  embedModel: string;
  embedApiKey?: string;
  embedBaseUrl?: string;
  updatedAt: number;
}

export const EMBED_MODEL_HINTS: Record<string, string> = {
  local: 'bge-small-zh-v1.5',
  openai: 'text-embedding-3-small',
  openrouter: 'openai/text-embedding-3-small',
  openai_compat: 'text-embedding-3-small',
};

export function getMemoryConfig(): Promise<MemoryConfig> {
  return fetchAPI('/memory/config');
}

export function setMemoryConfig(cfg: Omit<MemoryConfig, 'updatedAt'>): Promise<MemoryConfig> {
  return fetchAPI('/memory/config', {
    method: 'POST',
    body: JSON.stringify(cfg),
  });
}

// Summarizer config API
export interface SummarizerConfig {
  /** Model ID chosen for summarization work; empty = automatic. */
  modelId: string;
  updatedAt: number;
}

export function getSummarizerConfig(): Promise<SummarizerConfig> {
  return fetchAPI('/summarizer/config');
}

export function setSummarizerConfig(cfg: Omit<SummarizerConfig, 'updatedAt'>): Promise<SummarizerConfig> {
  return fetchAPI('/summarizer/config', {
    method: 'POST',
    body: JSON.stringify(cfg),
  });
}

// Provider config API
/** Per-provider request body parameter policy: drop or override wire params. */
export interface ParamPolicy {
  /** Top-level request body keys to remove. */
  drop?: string[];
  /** Keys to override/add; values are arbitrary JSON (nested objects allowed). */
  set?: Record<string, unknown>;
}

export interface ProviderConfig {
  providerId: string;
  displayName?: string;
  providerType?: 'openai_compat' | 'anthropic_compat';
  apiKey: string;
  baseUrl: string;
  paramPolicy?: ParamPolicy;
  /** 是否将思考内容提交到上下文：auto（按端点兼容性）/ on / off */
  reasoningContext?: 'auto' | 'on' | 'off';
  updatedAt: number;
  envKeySet: boolean;
  envBaseURLSet: boolean;
  isCustom?: boolean;
  openaiCompat?: boolean;
}

export function getProviderConfigs(): Promise<ProviderConfig[]> {
  return fetchAPI('/providers/config');
}

function providerConfigPath(id: string, suffix = ''): string {
  const segments = id.split('/').map((s) => encodeURIComponent(s)).join('/');
  return `/providers/config/${segments}${suffix}`;
}

export function setProviderConfig(id: string, cfg: {
  apiKey: string;
  baseUrl: string;
  displayName?: string;
  providerType?: string;
  /** Omit to preserve existing; `{}` clears the policy. */
  paramPolicy?: ParamPolicy;
  /** Omit to preserve existing; 'auto' | 'on' | 'off'. */
  reasoningContext?: string;
}): Promise<ProviderConfig> {
  return fetchAPI(providerConfigPath(id), {
    method: 'POST',
    body: JSON.stringify(cfg),
  });
}

export function createCustomProvider(cfg: {
  name?: string;
  baseUrl?: string;
  apiKey?: string;
  providerType?: string;
}): Promise<ProviderConfig> {
  return fetchAPI('/providers/config', {
    method: 'POST',
    body: JSON.stringify(cfg),
  });
}

export function deleteProviderConfig(id: string): Promise<void> {
  return fetchAPI(providerConfigPath(id), {
    method: 'DELETE',
  });
}

export interface ValidateResult {
  ok: boolean;
  error?: string;
}

// Tests whether the given credentials work by making a minimal call to the
// provider. Does not persist anything.
export function validateProviderConfig(id: string, cfg: { apiKey: string; baseUrl: string }): Promise<ValidateResult> {
  return fetchAPI(providerConfigPath(id, '/validate'), {
    method: 'POST',
    body: JSON.stringify(cfg),
  });
}

// Pricing API — returns model ID → USD per 1 million input tokens
export function getProviderPricing(provider: string): Promise<Record<string, number>> {
  return fetchAPI(`/pricing?provider=${encodeURIComponent(provider)}`);
}

// Path API
export interface PathInfo {
  home: string;
  directory: string;
  state: string;
}

export function getPath(): Promise<PathInfo> {
  return fetchAPI('/path');
}

// VCS API
export interface VCSInfo {
  branch: string;
  isGitRepo: boolean;
  hasRemote: boolean;
  ghInstalled: boolean;
}

export function getVCS(): Promise<VCSInfo> {
  return fetchAPI('/vcs');
}

// Models API
export type RequestParamValue = string | number | string[];

export interface ModelInfo {
  id: string;
  name: string;
  providerId: string;
  providerType?: string;
  default: boolean;
  enabled: boolean;
  isCustom: boolean;
  inputPricePerM: number;
  outputPricePerM: number;
  providerAvailable?: boolean;
  supportsImages?: boolean;
  /** Wire-level LLM request overrides (e.g. top_p, temperature). */
  requestParams?: Record<string, RequestParamValue>;
  contextWindowTokens?: number;
  contextWindowSource?: string;
  contextWindowProbedAt?: number;
}

export function getModels(): Promise<ModelInfo[]> {
  return fetchAPI('/models');
}

export function refreshModels(): Promise<ModelInfo[]> {
  return fetchAPI('/models/refresh', { method: 'POST' });
}

export interface ModelPreference {
  id: string;
  providerId: string;
  displayName: string;
  enabled: boolean;
  isCustom: boolean;
  /** Omit to preserve existing; `{}` clears. */
  requestParams?: Record<string, RequestParamValue>;
  /** User override for context window; 0 clears override. */
  contextWindowTokens?: number;
}

export function setModelPreference(pref: ModelPreference): Promise<ModelInfo[]> {
  return fetchAPI('/models/preference', {
    method: 'POST',
    body: JSON.stringify(pref),
  });
}

export function deleteModelPreference(id: string): Promise<void> {
  return fetchAPI(`/models/preference/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

// Theme API
export interface Theme {
  directory: string;
  primaryColor: string;
  accent: string;
  accentHover: string;
  accentSoft: string;
  accentRing: string;
  onPrimary: string;
  glow: string;
  tint: string;
}

export function getTheme(directory?: string): Promise<Theme> {
  const dir = directory ? `?directory=${encodeURIComponent(directory)}` : '';
  return fetchAPI(`/theme${dir}`);
}

export function setTheme(primaryColor: string, directory?: string): Promise<Theme> {
  return fetchAPI('/theme', {
    method: 'POST',
    body: JSON.stringify({ primaryColor, directory }),
  });
}

export function deleteTheme(directory: string): Promise<void> {
  return fetchAPI(`/theme/${encodeURIComponent(directory)}`, { method: 'DELETE' });
}

// Mode API
export interface ModeInfo {
  mode: string;
}

export function getMode(): Promise<ModeInfo> {
  return fetchAPI('/mode');
}

// Plan API
export interface Plan {
  id: string;
  sessionId: string;
  projectId: string;
  directory: string;
  title: string;
  status: 'open' | 'locked';
  model?: string;
  reasoningMode?: string;
  compactionSummary?: string;
  breakdownStatus?: '' | 'in_progress' | 'completed' | 'failed';
  breakdownWarnings?: string;
  integrationMergeError?: string;
  integrationMergePending?: boolean;
  allTasksCompleted?: boolean;
  hasDraft?: boolean;
  createdAt: number;
  updatedAt: number;
}

export interface Task {
  id: string;
  planId: string;
  sessionId?: string;
  parentTaskId?: string;
  title: string;
  description: string;
  effort: 'S' | 'M' | 'L' | 'XL';
  complexity: 'low' | 'medium' | 'high';
  status: 'pending' | 'in_progress' | 'completed' | 'failed';
  dependencies: string[];
  branchName: string;
  chainBranch?: string;
  worktreePath?: string;
  prUrl?: string;
  prNumber?: number;
  prError?: string;
  orderIndex: number;
  createdAt: number;
  updatedAt: number;
}

export function listPlans(directory?: string): Promise<Plan[]> {
  const dir = directory ? `?directory=${encodeURIComponent(directory)}` : '';
  return fetchAPI(`/plans${dir}`);
}

export function createPlan(directory?: string, title?: string, model?: string): Promise<Plan> {
  return fetchAPI('/plans', {
    method: 'POST',
    body: JSON.stringify({ directory, title, model }),
  });
}

export interface PlanDocument {
  content: string;
  path: string;
  updatedAt: number;
}

export function getPlan(id: string): Promise<Plan> {
  return fetchAPI(`/plans/${id}`);
}

export function getPlanDocument(id: string): Promise<PlanDocument> {
  return fetchAPI(`/plans/${id}/document`);
}

export function updatePlan(id: string, updates: { title?: string; model?: string }): Promise<Plan> {
  return fetchAPI(`/plans/${id}`, {
    method: 'PATCH',
    body: JSON.stringify(updates),
  });
}

export function deletePlan(id: string): Promise<void> {
  return fetchAPI(`/plans/${id}`, { method: 'DELETE' });
}

export function lockPlan(id: string): Promise<Plan> {
  return fetchAPI(`/plans/${id}/lock`, { method: 'POST' });
}

export function retryBreakdown(id: string): Promise<Plan> {
  return fetchAPI(`/plans/${id}/breakdown/retry`, { method: 'POST' });
}

export function retryPlanIntegrationMerge(id: string): Promise<Plan> {
  return fetchAPI(`/plans/${id}/integration/retry`, { method: 'POST' });
}

export function sendPlanPrompt(
  id: string,
  content: string,
  model?: string,
  viewportWidth?: number,
  viewportHeight?: number,
  reasoningMode?: string,
): Promise<void> {
  const body: Record<string, unknown> = { content };
  if (model) body.model = model;
  if (viewportWidth) body.viewportWidth = viewportWidth;
  if (viewportHeight) body.viewportHeight = viewportHeight;
  if (reasoningMode) body.reasoningMode = reasoningMode;
  return fetchAPI(`/plans/${id}/prompt`, {
    method: 'POST',
    body: JSON.stringify(body),
  });
}

export function retryPlanPrompt(
  planId: string,
  messageId: string,
  opts?: {
    model?: string;
    viewportWidth?: number;
    viewportHeight?: number;
    reasoningMode?: string;
  },
): Promise<void> {
  const body: Record<string, unknown> = { messageId };
  if (opts?.model) body.model = opts.model;
  if (opts?.viewportWidth) body.viewportWidth = opts.viewportWidth;
  if (opts?.viewportHeight) body.viewportHeight = opts.viewportHeight;
  if (opts?.reasoningMode) body.reasoningMode = opts.reasoningMode;
  return fetchAPI(`/plans/${planId}/retry`, {
    method: 'POST',
    body: JSON.stringify(body),
  });
}

export function getPlanMessages(id: string, before?: string): Promise<MessagePage> {
  const params = before ? `?before=${encodeURIComponent(before)}` : '';
  return fetchAPI<MessagePage>(`/plans/${id}/message${params}`).then(normalizeMessagePage);
}

export function getPlanMessagesAfter(id: string, after: string): Promise<MessagePage> {
  return fetchAPI<MessagePage>(`/plans/${id}/message?after=${encodeURIComponent(after)}`).then(normalizeMessagePage);
}

export function getPlanMessagesAround(id: string, around: string): Promise<MessagePage> {
  return fetchAPI<MessagePage>(`/plans/${id}/message?around=${encodeURIComponent(around)}`).then(normalizeMessagePage);
}

export function getPlanMessage(planId: string, messageId: string): Promise<MessageWithParts> {
  return fetchAPI<MessageWithParts>(`/plans/${planId}/message/${encodeURIComponent(messageId)}`).then(normalizeMessage);
}

export function abortPlan(id: string): Promise<void> {
  return fetchAPI(`/plans/${id}/abort`, { method: 'POST' });
}

export async function downloadPlanExport(id: string): Promise<void> {
  const res = await fetch(`${apiPath()}/plans/${id}/export`);
  if (!res.ok) throw new Error(`Export failed: ${res.status}`);
  const blob = await res.blob();
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  const disp = res.headers.get('Content-Disposition') || '';
  const match = disp.match(/filename="(.+)"/);
  a.download = match?.[1] || 'plan.md';
  a.click();
  URL.revokeObjectURL(url);
}

// Task API
export function listTasks(planId: string): Promise<Task[]> {
  return fetchAPI(`/plans/${planId}/tasks`);
}

export function createTasks(planId: string, tasks: Array<{
  title: string;
  description?: string;
  effort?: string;
  complexity?: string;
  dependencies?: string[];
  orderIndex?: number;
}>): Promise<Task[]> {
  return fetchAPI(`/plans/${planId}/tasks`, {
    method: 'POST',
    body: JSON.stringify({ tasks }),
  });
}

export function getTask(id: string): Promise<Task> {
  return fetchAPI(`/tasks/${id}`);
}

export function updateTask(id: string, updates: {
  title?: string;
  description?: string;
  effort?: string;
  complexity?: string;
  status?: string;
  branchName?: string;
}): Promise<Task> {
  return fetchAPI(`/tasks/${id}`, {
    method: 'PATCH',
    body: JSON.stringify(updates),
  });
}

export function startTask(id: string, opts?: { reasoningMode?: string }): Promise<Task> {
  const body: Record<string, unknown> = {};
  if (opts?.reasoningMode) body.reasoningMode = opts.reasoningMode;
  return fetchAPI(`/tasks/${id}/start`, {
    method: 'POST',
    body: Object.keys(body).length > 0 ? JSON.stringify(body) : undefined,
  });
}

export function completeTask(id: string): Promise<Task> {
  return fetchAPI(`/tasks/${id}/complete`, { method: 'POST' });
}

export function retryChainMerge(id: string): Promise<Task> {
  return fetchAPI(`/tasks/${id}/merge`, { method: 'POST' });
}

export function failTask(id: string): Promise<Task> {
  return fetchAPI(`/tasks/${id}/fail`, { method: 'POST' });
}

export function retryTask(id: string, opts?: { reasoningMode?: string }): Promise<Task> {
  const body: Record<string, unknown> = {};
  if (opts?.reasoningMode) body.reasoningMode = opts.reasoningMode;
  return fetchAPI(`/tasks/${id}/retry`, {
    method: 'POST',
    body: Object.keys(body).length > 0 ? JSON.stringify(body) : undefined,
  });
}

export function rerunTask(id: string, opts?: { reasoningMode?: string }): Promise<Task> {
  const body: Record<string, unknown> = {};
  if (opts?.reasoningMode) body.reasoningMode = opts.reasoningMode;
  return fetchAPI(`/tasks/${id}/rerun`, {
    method: 'POST',
    body: Object.keys(body).length > 0 ? JSON.stringify(body) : undefined,
  });
}

// Notes API
export interface Note {
  id: string;
  directory: string;
  title: string;
  query: string;
  content: string;
  sessionId?: string;
  status: 'generating' | 'done' | 'error';
  source: 'ai' | 'manual' | 'index';
  version: number;
  createdAt: number;
  updatedAt: number;
}

export interface NoteVersion {
  id: string;
  noteId: string;
  version: number;
  content: string;
  createdAt: number;
}

export interface NotePage {
  items: Note[];
  total: number;
  page: number;
  pageSize: number;
}

export function listNotes(opts: {
  directory?: string;
  page?: number;
  pageSize?: number;
  q?: string;
} = {}): Promise<NotePage> {
  const params = new URLSearchParams();
  if (opts.directory) params.set('directory', opts.directory);
  if (opts.page !== undefined) params.set('page', String(opts.page));
  if (opts.pageSize !== undefined) params.set('pageSize', String(opts.pageSize));
  if (opts.q) params.set('q', opts.q);
  const qs = params.toString();
  return fetchAPI(`/notes${qs ? '?' + qs : ''}`);
}

export function createNote(query: string, directory?: string, model?: string, sessionId?: string, viewportWidth?: number, viewportHeight?: number, source?: string): Promise<Note> {
  const body: Record<string, unknown> = { query, directory, model };
  if (sessionId) body.sessionId = sessionId;
  if (viewportWidth) body.viewportWidth = viewportWidth;
  if (viewportHeight) body.viewportHeight = viewportHeight;
  if (source) body.source = source;
  return fetchAPI('/notes', {
    method: 'POST',
    body: JSON.stringify(body),
  });
}

export function getNote(id: string): Promise<Note> {
  return fetchAPI(`/notes/${id}`);
}

export function updateNote(id: string, title: string, content: string): Promise<Note> {
  return fetchAPI(`/notes/${id}`, {
    method: 'PATCH',
    body: JSON.stringify({ title, content }),
  });
}

export function deleteNote(id: string): Promise<void> {
  return fetchAPI(`/notes/${id}`, { method: 'DELETE' });
}

export function transformText(text: string, instruction: string, model?: string): Promise<{ result: string }> {
  return fetchAPI('/notes/transform', {
    method: 'POST',
    body: JSON.stringify({ text, instruction, model }),
  });
}

export function listNoteVersions(noteId: string): Promise<NoteVersion[]> {
  return fetchAPI(`/notes/${noteId}/versions`);
}

export async function downloadNoteExport(noteId: string): Promise<void> {
  const res = await fetch(`${apiPath()}/notes/${noteId}/export`);
  if (!res.ok) throw new Error(`Export failed: ${res.status}`);
  const blob = await res.blob();
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  const disp = res.headers.get('Content-Disposition') || '';
  const match = disp.match(/filename="(.+)"/);
  a.download = match?.[1] || 'note.md';
  a.click();
  URL.revokeObjectURL(url);
}

// Call Graph API
export interface CallNode {
  id: number;
  directory: string;
  package: string;
  symbol: string;
  filePath: string;
  line: number;
  kind: string;
  signature?: string;
  doc?: string;
}

export interface CallEdge {
  id: number;
  callerId: number;
  calleeId: number;
  callType: string;
}

export interface CallNodeDetail {
  node: CallNode;
  callees: CallNodeSummary[];
  callers: CallNodeSummary[];
}

export interface CallNodeSummary {
  id: number;
  package: string;
  symbol: string;
  filePath: string;
  line: number;
  kind: string;
  doc?: string;
  callType?: string;
}

export interface CallGraphAgentConfig {
  enabled: boolean;
}

export function getCallGraphAgentConfig(): Promise<CallGraphAgentConfig> {
  return fetchAPI('/callgraph/agent-config');
}

export function setCallGraphAgentConfig(cfg: CallGraphAgentConfig): Promise<CallGraphAgentConfig> {
  return fetchAPI('/callgraph/agent-config', {
    method: 'POST',
    body: JSON.stringify(cfg),
  });
}

export interface SearchConfig {
  enabled: boolean;
  useRealProfile: boolean;
  updatedAt?: number;
  connected?: boolean;
}

export function getSearchConfig(): Promise<SearchConfig> {
  return fetchAPI('/search/config');
}

export function setSearchConfig(cfg: Omit<SearchConfig, 'updatedAt'>): Promise<SearchConfig> {
  return fetchAPI('/search/config', {
    method: 'POST',
    body: JSON.stringify(cfg),
  });
}

export type MCPTransportKind = 'stdio' | 'sse' | 'http' | 'auto';

export interface MCPServerStatus {
  id: string;
  transport?: MCPTransportKind;
  type?: string;
  command?: string;
  args?: string[];
  env?: Record<string, string>;
  url?: string;
  headers?: Record<string, string>;
  disabled?: boolean;
  /** 当前是否持有活跃连接（MCP 按需连接，未使用时应为 false）。 */
  connected?: boolean;
  /** catalog 中缓存的工具数 / 工具名（不依赖连接）。 */
  toolCount?: number;
  tools?: string[];
  /** 实际生效的 instructions（人工配置优先，否则是服务器 initialize 返回的）。 */
  instructions?: string;
  /** mcp.json 中人工填写的 instructions。 */
  manualInstructions?: string;
  /** 服务器 initialize 返回的 instructions（缓存原文）。 */
  serverInstructions?: string;
  /** catalog 中是否已有缓存。 */
  cached?: boolean;
  error?: string;
}

export interface MCPConfig {
  directory?: string;
  configPath?: string;
  globalConfigPath?: string;
  raw?: string;
  connected?: boolean;
  toolCount?: number;
  activeCommand?: string;
  servers?: MCPServerStatus[];
  error?: string;
  // legacy fields (ignored)
  enabled?: boolean;
  command?: string;
  args?: string;
  extraEnv?: string;
  updatedAt?: number;
}

export interface MCPValidateResult {
  ok: boolean;
  connected?: number;
  toolCount?: number;
  tools?: string[];
  servers?: MCPServerStatus[];
  error?: string;
}

export function getMCPConfig(): Promise<MCPConfig> {
  return fetchAPI('/mcp/config');
}

export function setMCPConfig(cfg: { raw: string }): Promise<MCPConfig> {
  return fetchAPI('/mcp/config', {
    method: 'POST',
    body: JSON.stringify(cfg),
  });
}

export function validateMCPConfig(cfg: { raw: string }): Promise<MCPValidateResult> {
  return fetchAPI('/mcp/config/validate', {
    method: 'POST',
    body: JSON.stringify(cfg),
  });
}

/** 拉取已保存配置中服务器的最新 instructions/工具清单并写入缓存（不修改 mcp.json）。
 *  传 serverID 时只刷新该服务器，省略时刷新全部已启用服务器。 */
export function refreshMCPConfig(serverID?: string): Promise<MCPValidateResult> {
  return fetchAPI('/mcp/config/refresh', {
    method: 'POST',
    body: JSON.stringify(serverID ? { serverID } : {}),
  });
}

export interface CallGraphStats {
  nodes: number;
  edges: number;
}

export function getCallGraphStats(directory?: string): Promise<CallGraphStats> {
  const dir = directory ? `?directory=${encodeURIComponent(directory)}` : '';
  return fetchAPI(`/callgraph/stats${dir}`);
}

export function getCallGraphNodes(directory?: string, pkg?: string, kind?: string, limit?: number): Promise<CallNode[]> {
  const params = new URLSearchParams();
  if (directory) params.set('directory', directory);
  if (pkg) params.set('package', pkg);
  if (kind) params.set('kind', kind);
  if (limit !== undefined) params.set('limit', String(limit));
  const qs = params.toString();
  return fetchAPI(`/callgraph/nodes${qs ? '?' + qs : ''}`);
}

export function getCallGraphEdges(directory?: string, limit?: number): Promise<CallEdge[]> {
  const params = new URLSearchParams();
  if (directory) params.set('directory', directory);
  if (limit !== undefined) params.set('limit', String(limit));
  const qs = params.toString();
  return fetchAPI(`/callgraph/edges${qs ? '?' + qs : ''}`);
}

/**
 * A graph node from the semantic index. Unlike CallNode it carries the analysis
 * dimensions the visualisation encodes: visibility and the reachability markers
 * that explain why a symbol is (or is not) a removal candidate.
 */
export interface SemanticGraphNode {
  id: number;
  symbol: string;
  package: string;
  kind: string;
  filePath: string;
  line: number;
  signature?: string;
  doc?: string;
  language?: string;
  degree: number;
  exported: boolean;
  entryPoint?: boolean;
  testSymbol?: boolean;
  addressTaken?: boolean;
  interfaceMethod?: boolean;
  unreferenced?: boolean;
}

/** A call edge ("direct"/"uses"/...) or an "implementation" relationship. */
export interface SemanticGraphEdge {
  source: number;
  target: number;
  kind: string;
  fromTest?: boolean;
}

export interface SemanticGraph {
  nodes: SemanticGraphNode[];
  edges: SemanticGraphEdge[];
  total: number;
  capped: boolean;
}

/** Nodes, edges and relationships in one round trip, most-connected first. */
export function getSemanticGraph(opts: {
  directory?: string; pkg?: string; kind?: string; limit?: number; includeTests?: boolean;
} = {}): Promise<SemanticGraph> {
  const params = new URLSearchParams();
  if (opts.directory) params.set('directory', opts.directory);
  if (opts.pkg) params.set('package', opts.pkg);
  if (opts.kind) params.set('kind', opts.kind);
  if (opts.limit !== undefined) params.set('limit', String(opts.limit));
  if (opts.includeTests) params.set('include_tests', 'true');
  const qs = params.toString();
  return fetchAPI(`/callgraph/graph${qs ? '?' + qs : ''}`);
}

export interface UnreferencedCandidate {
  symbol: CallNode & { id: number; name?: string };
  confidence: 'low' | 'medium' | 'high';
  caveats?: string[];
}

export interface UnreferencedReport {
  candidates: UnreferencedCandidate[];
  excluded?: Record<string, number>;
  limitations: string[];
  truncated?: boolean;
}

/** Removal candidates with their caveats. Never a dead-code verdict. */
export function getUnreferenced(directory?: string, kind?: string, limit?: number): Promise<UnreferencedReport> {
  const params = new URLSearchParams();
  if (directory) params.set('directory', directory);
  if (kind) params.set('kind', kind);
  if (limit !== undefined) params.set('limit', String(limit));
  const qs = params.toString();
  return fetchAPI(`/callgraph/unreferenced${qs ? '?' + qs : ''}`);
}

export interface ModuleFileEvidence {
  matched?: string[];
  callsInto?: string[];
  calledBy?: string[];
  sameDir?: boolean;
  importsModule?: boolean;
}

export interface ModuleFile {
  filePath: string;
  package: string;
  score: number;
  evidence: ModuleFileEvidence;
}

export interface ModuleResult {
  query: string;
  files: ModuleFile[];
  seeds: CallNode[];
  truncated?: boolean;
}

/** Which files make up a named area, with the evidence for each. */
export function getModuleFiles(query: string, directory?: string, limit?: number): Promise<ModuleResult> {
  const params = new URLSearchParams({ q: query });
  if (directory) params.set('directory', directory);
  if (limit !== undefined) params.set('limit', String(limit));
  return fetchAPI(`/callgraph/module?${params}`);
}

export function getCallGraphNodeDetail(nodeID: number): Promise<CallNodeDetail> {
  return fetchAPI(`/callgraph/nodes/${nodeID}`);
}

export function searchCallGraph(query: string, directory?: string): Promise<CallNode[]> {
  const params = new URLSearchParams({ q: query });
  if (directory) params.set('directory', directory);
  return fetchAPI(`/callgraph/search?${params}`);
}

export interface CallGraphBuildStatus {
  running: boolean;
  directory?: string;
}

export function getCallGraphBuildStatus(): Promise<CallGraphBuildStatus> {
  return fetchAPI('/callgraph/build');
}

export function getCallGraphModel(directory?: string): Promise<{ model: string }> {
  const params = directory ? `?directory=${encodeURIComponent(directory)}` : '';
  return fetchAPI(`/callgraph/model${params}`);
}

export function setCallGraphModel(model: string, directory?: string): Promise<{ model: string }> {
  return fetchAPI('/callgraph/model', {
    method: 'POST',
    body: JSON.stringify({ model, directory }),
  });
}

export function buildCallGraph(directory?: string, rebuild = false): Promise<{ running: boolean; directory?: string }> {
  return fetchAPI('/callgraph/build', {
    method: 'POST',
    body: JSON.stringify({ directory, rebuild }),
  });
}

// ─── Doc Index API ───

export interface DocPageEntry {
  pageNum: number;
  sectionTitle?: string;
  headingLevel?: number;
  labels: string[];
  summary?: string;
  hasEmbedding?: boolean;
  indexedAt: number;
}

export interface DocSummary {
  docPath: string;
  pageCount: number;
  sectionCount?: number;
  pages?: DocPageEntry[];
  labels?: string[];
  labelCount?: number;
  hasEmbedding?: boolean;
  summary?: string;
  indexedAt: number;
}

export interface DocIndexBuildStatus {
  running: boolean;
  total?: number;
  completed?: number;
  failed?: number;
  percent?: number;
}

export function getDocIndexBuildStatus(): Promise<DocIndexBuildStatus> {
  return fetchAPI('/docindex/build');
}

export function buildDocIndex(directory?: string, rebuild = false): Promise<{ running: boolean }> {
  return fetchAPI('/docindex/build', {
    method: 'POST',
    body: JSON.stringify({ directory, rebuild }),
  });
}

export interface DocSearchResult {
  docPath: string;
  pageNum: number;
  sectionTitle?: string;
  labels: string[];
  summary?: string;
  score: number;
  indexedAt: number;
}

export function searchDocIndex(query: string, directory?: string, subdir?: string, topK?: number): Promise<DocSearchResult[]> {
  return fetchAPI('/docindex/search', {
    method: 'POST',
    body: JSON.stringify({ query, directory, subdir, topK }),
  });
}

export function getIndexedDocs(directory?: string): Promise<DocSummary[]> {
  const params = directory ? `?directory=${encodeURIComponent(directory)}` : '';
  return fetchAPI(`/docindex/docs${params}`);
}

export function getIndexedDocDetail(path: string, directory?: string): Promise<DocSummary> {
  const q = new URLSearchParams({ path });
  if (directory) q.set('directory', directory);
  return fetchAPI(`/docindex/doc?${q.toString()}`);
}

export interface ExcludeEntry {
  id: string;
  directory: string;
  pattern: string;
  createdAt: number;
}

export function getExcludes(directory?: string): Promise<ExcludeEntry[]> {
  const params = directory ? `?directory=${encodeURIComponent(directory)}` : '';
  return fetchAPI(`/docindex/excludes${params}`);
}

export function addExclude(directory: string, pattern: string): Promise<ExcludeEntry> {
  return fetchAPI('/docindex/excludes', {
    method: 'POST',
    body: JSON.stringify({ directory, pattern }),
  });
}

export function deleteExclude(id: string): Promise<void> {
  return fetchAPI(`/docindex/excludes/${id}`, { method: 'DELETE' });
}

// File explorer API
export interface FileEntry {
  name: string;
  path: string;
  isDir: boolean;
  size?: number;
  expandable: boolean;
}

export interface FileContent {
  path: string;
  language: string;
  content: string;
  totalLines: number;
  offset: number;
  limit: number;
  truncated: boolean;
  binary: boolean;
  size: number;
  modTime: number;
  tooLarge?: boolean;
  needsConfirm?: boolean;
}

export interface FileStat {
  path: string;
  size: number;
  modTime: number;
  binary: boolean;
  needsConfirm: boolean;
  tooLarge: boolean;
}

export function listFileEntries(path?: string): Promise<FileEntry[]> {
  const q = path ? `?path=${encodeURIComponent(path)}` : '';
  return fetchAPI(`/files/entries${q}`);
}

export function getFileStat(path: string): Promise<FileStat> {
  return fetchAPI(`/files/stat?path=${encodeURIComponent(path)}`);
}

export function getFileContent(
  path: string,
  offset?: number,
  limit?: number,
  confirm?: boolean,
): Promise<FileContent> {
  const params = new URLSearchParams({ path });
  if (offset !== undefined) params.set('offset', String(offset));
  if (limit !== undefined) params.set('limit', String(limit));
  if (confirm) params.set('confirm', '1');
  return fetchAPI(`/files/content?${params.toString()}`);
}

export function saveFileContent(path: string, content: string): Promise<FileStat> {
  return fetchAPI('/files/content', {
    method: 'PUT',
    body: JSON.stringify({ path, content }),
  });
}

export function searchFiles(q: string, limit?: number): Promise<FileEntry[]> {
  const params = new URLSearchParams({ q });
  if (limit !== undefined) params.set('limit', String(limit));
  return fetchAPI(`/files/search?${params.toString()}`);
}

export function deleteFile(path: string): Promise<void> {
  return fetchAPI('/files/entry', {
    method: 'DELETE',
    body: JSON.stringify({ path }),
  });
}

export function moveFile(source: string, destination: string): Promise<{ source: string; destination: string }> {
  return fetchAPI('/files/move', {
    method: 'POST',
    body: JSON.stringify({ source, destination }),
  });
}

// Cache Monitoring API
export interface CacheStats {
  sessionId: string;
  model: string;
  timestamp: number;
  inputTokens: number;
  outputTokens: number;
  cacheRead: number;
  cacheWrite: number;
  cacheHitRate: number;
  totalCost: number;
  duration: number;
}

export interface SessionCacheSummary {
  sessionId: string;
  title: string;
  model: string;
  totalRequests: number;
  totalInputTokens: number;
  totalOutputTokens: number;
  totalReasoningTokens: number;
  totalCacheRead: number;
  totalCacheWrite: number;
  avgCacheHitRate: number;
  totalCost: number;
  totalDuration: number;
  firstRequestAt: number;
  lastRequestAt: number;
}

export interface ModelUsage {
  model: string;
  requestCount: number;
  totalInputTokens: number;
  totalOutputTokens: number;
  totalReasoningTokens: number;
  totalCacheRead: number;
  totalCacheWrite: number;
  cacheHitRate: number;
  totalCost: number;
  contextWindowTokens?: number;
  contextWindowSource?: string;
}

export interface SessionUsage {
  sessionId: string;
  title: string;
  model: string;
  sessionType: string;
  totalRequests: number;
  totalInputTokens: number;
  totalOutputTokens: number;
  totalReasoningTokens: number;
  totalCacheRead: number;
  totalCacheWrite: number;
  avgCacheHitRate: number;
  totalCost: number;
  firstRequestAt: number;
  lastRequestAt: number;
}

export interface CompactionEventRecord {
  id: string;
  sessionId: string;
  reason: string;
  tokensBefore: number;
  tokensAfter: number;
  messagesBefore: number;
  messagesAfter: number;
  tier?: number;
  contextWindowTokens?: number;
  contextWindowSource?: string;
  cacheReset?: boolean;
  stablePrefixTokens?: number;
  prefixHash?: string;
  compactionEpoch?: number;
  timestamp: number;
}

export interface SessionCompactionUsage {
  sessionId: string;
  title: string;
  sessionType: string;
  model: string;
  totalCompactions: number;
  lastCompactionAt: number;
  lastReason: string;
  hasSummary: boolean;
  summaryLength: number;
  recentEvents: CompactionEventRecord[];
}

export interface AllTimeCacheTotals {
  totalSessions: number;
  totalRequests: number;
  totalInputTokens: number;
  totalOutputTokens: number;
  totalReasoningTokens: number;
  totalCacheRead: number;
  totalCacheWrite: number;
  avgCacheHitRate: number;
  totalCost: number;
  totalCompactions: number;
  compactionSessions: number;
}

export interface OverallCacheStats {
  totalSessions: number;
  totalRequests: number;
  totalInputTokens: number;
  totalOutputTokens: number;
  totalReasoningTokens: number;
  totalCacheRead: number;
  totalCacheWrite: number;
  avgCacheHitRate: number;
  totalCost: number;
  timeRange: string;
  topModels: ModelUsage[];
  sessions: SessionUsage[];
  totalCompactions: number;
  compactionSessions: SessionCompactionUsage[];
  allTime: AllTimeCacheTotals;
}

export interface ContextBlock {
  name: string;
  tokens: number;
}

export interface ContextComposition {
  sessionId: string;
  windowTokens: number;
  totalTokens: number;
  blocks: ContextBlock[];
  at: number;
}

export function getContextComposition(sessionId: string): Promise<ContextComposition> {
  return fetchAPI(`/session/${sessionId}/context-composition`);
}

export interface SessionTodoItem {
  id: string;
  kind: 'issue' | 'todo' | 'info';
  content: string;
  status: string;
  updatedAt: number;
  sessionId: string;
  sessionTitle?: string;
}

export interface SessionTodoSnapshot {
  sessionId: string;
  progress?: string;
  items: SessionTodoItem[];
}

export function getSessionTodo(sessionId: string): Promise<SessionTodoSnapshot> {
  return fetchAPI(`/session/${sessionId}/todo`);
}

export function getSessionCacheStats(sessionId: string): Promise<CacheStats[]> {
  return fetchAPI(`/session/${sessionId}/cache-stats`);
}

export function getSessionCacheSummary(sessionId: string): Promise<SessionCacheSummary> {
  return fetchAPI(`/session/${sessionId}/cache-summary`);
}

export function getOverallCacheStats(range: string = 'week'): Promise<OverallCacheStats> {
  return fetchAPI<OverallCacheStats>(`/cache-stats/overall?range=${range}`).then((data) => ({
    ...data,
    topModels: data?.topModels ?? [],
    sessions: data?.sessions ?? [],
    compactionSessions: data?.compactionSessions ?? [],
    allTime: data?.allTime ?? {
      totalSessions: data?.totalSessions ?? 0,
      totalRequests: data?.totalRequests ?? 0,
      totalInputTokens: data?.totalInputTokens ?? 0,
      totalOutputTokens: data?.totalOutputTokens ?? 0,
      totalReasoningTokens: data?.totalReasoningTokens ?? 0,
      totalCacheRead: data?.totalCacheRead ?? 0,
      totalCacheWrite: data?.totalCacheWrite ?? 0,
      avgCacheHitRate: data?.avgCacheHitRate ?? 0,
      totalCost: data?.totalCost ?? 0,
      totalCompactions: data?.totalCompactions ?? 0,
      compactionSessions: (data?.compactionSessions ?? []).length,
    },
  }));
}

// App version API
export function getAppVersion(): Promise<{ version: string }> {
  return fetchAPI('/version');
}
// ---------- Skills（技能）API ----------
export interface SkillInfo {
  name: string;
  description?: string;
  version?: string;
  path: string;
  entry: string;
}

export interface SkillsResponse {
  dir: string;
  skills: SkillInfo[];
  error?: string;
}

export function getSkills(): Promise<SkillsResponse> {
  return fetchAPI('/skills');
}

export function installSkill(source: 'path' | 'url', value: string): Promise<{ skills: SkillInfo[] }> {
  return fetchAPI('/skills/install', {
    method: 'POST',
    body: JSON.stringify({ source, value }),
  });
}

export function deleteSkill(name: string): Promise<{ ok: boolean }> {
  return fetchAPI(`/skills/${encodeURIComponent(name)}`, { method: 'DELETE' });
}

// uploadSkillZip 以 multipart 上传 zip（不能走 fetchAPI：JSON Content-Type 会破坏 boundary）。
export async function uploadSkillZip(file: File): Promise<{ skills: SkillInfo[] }> {
  const fd = new FormData();
  fd.append('file', file, file.name);
  const res = await fetch(`${apiPath()}/skills/upload`, { method: 'POST', body: fd });
  if (!res.ok) {
    const text = await res.text();
    throw new Error(text || `上传失败（${res.status}）`);
  }
  const raw = await res.text();
  if (res.headers.get('X-Content-Encoded') === 'base64') {
    return JSON.parse(decodeBase64(raw));
  }
  return JSON.parse(raw);
}
