/** Cursor-compatible MCP transport kinds. */
export type MCPTransportKind = 'stdio' | 'sse' | 'http' | 'auto';

export interface MCPKeyValue {
  key: string;
  value: string;
}

/** Visual editor model for one MCP server. */
export interface MCPServerDraft {
  id: string;
  /** UI mode: local stdio vs remote URL */
  mode: 'local' | 'remote';
  /** Remote wire protocol when mode === 'remote' */
  remoteTransport: 'auto' | 'sse' | 'http';
  disabled: boolean;
  command: string;
  args: string[];
  env: MCPKeyValue[];
  url: string;
  headers: MCPKeyValue[];
  /** 人工填写的 instructions（非空时覆盖服务器 initialize 返回的 instructions）。 */
  instructions: string;
}

export interface MCPFileShape {
  mcpServers?: Record<string, MCPServerEntryRaw>;
}

export interface MCPServerEntryRaw {
  type?: string;
  command?: string;
  args?: string[];
  env?: Record<string, string>;
  url?: string;
  headers?: Record<string, string>;
  instructions?: string;
  disabled?: boolean;
}

export function emptyServerDraft(id = ''): MCPServerDraft {
  return {
    id,
    mode: 'local',
    remoteTransport: 'auto',
    disabled: false,
    command: 'npx',
    args: ['-y', ''],
    env: [],
    url: '',
    headers: [],
    instructions: '',
  };
}

export function localExampleDraft(): MCPServerDraft {
  return {
    id: 'bing-search',
    mode: 'local',
    remoteTransport: 'auto',
    disabled: false,
    command: 'npx',
    args: ['-y', 'bing-cn-mcp'],
    env: [],
    url: '',
    headers: [],
    instructions: '',
  };
}

export function remoteExampleDraft(): MCPServerDraft {
  return {
    id: 'remote-mcp',
    mode: 'remote',
    remoteTransport: 'auto',
    disabled: false,
    command: '',
    args: [],
    env: [],
    url: 'https://example.com/mcp',
    headers: [{ key: 'Authorization', value: 'Bearer YOUR_TOKEN' }],
    instructions: '',
  };
}

function recordToPairs(rec?: Record<string, string>): MCPKeyValue[] {
  if (!rec) return [];
  return Object.entries(rec).map(([key, value]) => ({ key, value }));
}

function pairsToRecord(pairs: MCPKeyValue[]): Record<string, string> | undefined {
  const out: Record<string, string> = {};
  for (const { key, value } of pairs) {
    const k = key.trim();
    if (!k) continue;
    out[k] = value;
  }
  return Object.keys(out).length > 0 ? out : undefined;
}

function inferRemoteTransport(type?: string, url?: string): 'auto' | 'sse' | 'http' {
  const t = (type || '').toLowerCase();
  if (t === 'sse') return 'sse';
  if (t === 'http' || t === 'streamable-http' || t === 'streamable_http') return 'http';
  if (url) return 'auto';
  return 'auto';
}

export function draftFromEntry(id: string, entry: MCPServerEntryRaw): MCPServerDraft {
  const url = (entry.url || '').trim();
  const isRemote = url.length > 0;
  return {
    id,
    mode: isRemote ? 'remote' : 'local',
    remoteTransport: inferRemoteTransport(entry.type, url),
    disabled: !!entry.disabled,
    command: entry.command || '',
    args: Array.isArray(entry.args) ? [...entry.args] : [],
    env: recordToPairs(entry.env),
    url,
    headers: recordToPairs(entry.headers),
    instructions: entry.instructions || '',
  };
}

export function parseMCPRaw(raw: string): MCPServerDraft[] {
  const trimmed = raw.trim();
  if (!trimmed) return [];
  let parsed: MCPFileShape;
  try {
    parsed = JSON.parse(trimmed) as MCPFileShape;
  } catch {
    throw new Error('JSON 格式无效');
  }
  const servers = parsed.mcpServers || {};
  const ids = Object.keys(servers).sort();
  return ids.map((id) => draftFromEntry(id, servers[id] || {}));
}

export function serializeMCPDrafts(drafts: MCPServerDraft[]): string {
  const mcpServers: Record<string, MCPServerEntryRaw> = {};
  for (const d of drafts) {
    const id = d.id.trim();
    if (!id) continue;
    if (d.mode === 'remote') {
      const entry: MCPServerEntryRaw = {
        url: d.url.trim(),
        disabled: d.disabled || undefined,
        headers: pairsToRecord(d.headers),
      };
      if (d.instructions.trim()) entry.instructions = d.instructions.trim();
      if (d.remoteTransport === 'sse') entry.type = 'sse';
      else if (d.remoteTransport === 'http') entry.type = 'http';
      mcpServers[id] = entry;
    } else {
      const args = d.args.map((a) => a).filter((a) => a.length > 0);
      mcpServers[id] = {
        type: 'stdio',
        command: d.command.trim(),
        args: args.length > 0 ? args : undefined,
        env: pairsToRecord(d.env),
        instructions: d.instructions.trim() || undefined,
        disabled: d.disabled || undefined,
      };
    }
  }
  return JSON.stringify({ mcpServers }, null, 2) + '\n';
}

export function validateDraft(d: MCPServerDraft): string | null {
  if (!d.id.trim()) return '服务器 ID 不能为空';
  if (!/^[a-zA-Z][a-zA-Z0-9_-]*$/.test(d.id.trim())) {
    return '服务器 ID 仅允许字母、数字、下划线和连字符，且以字母开头';
  }
  if (d.mode === 'local') {
    if (!d.command.trim()) return `「${d.id}」：本地模式需填写 command`;
    return null;
  }
  const url = d.url.trim();
  if (!url) return `「${d.id}」：远程模式需填写 URL`;
  try {
    const u = new URL(url);
    if (u.protocol !== 'http:' && u.protocol !== 'https:') {
      return `「${d.id}」：URL 须为 http(s) 地址`;
    }
  } catch {
    return `「${d.id}」：URL 格式无效`;
  }
  return null;
}

export function validateAllDrafts(drafts: MCPServerDraft[]): string | null {
  const seen = new Set<string>();
  for (const d of drafts) {
    const err = validateDraft(d);
    if (err) return err;
    const id = d.id.trim();
    if (seen.has(id)) return `重复的服务器 ID：${id}`;
    seen.add(id);
  }
  return null;
}

export function transportLabel(d: MCPServerDraft): string {
  if (d.mode === 'local') return '本地 (stdio)';
  if (d.remoteTransport === 'sse') return '远程 (SSE)';
  if (d.remoteTransport === 'http') return '远程 (HTTP)';
  return '远程 (自动)';
}

export function endpointSummary(d: MCPServerDraft): string {
  if (d.mode === 'remote') return d.url.trim() || '—';
  const parts = [d.command.trim(), ...d.args].filter(Boolean);
  return parts.join(' ') || '—';
}
