import { Show, For, createSignal, onMount } from 'solid-js';
import {
  getSkills,
  installSkill,
  deleteSkill,
  uploadSkillZip,
  type SkillInfo,
} from '../../api/client';

type InstallMode = 'path' | 'url' | 'upload';

export default function SkillsSettings() {
  const [skills, setSkills] = createSignal<SkillInfo[]>([]);
  const [dir, setDir] = createSignal('');
  const [loadError, setLoadError] = createSignal('');
  const [mode, setMode] = createSignal<InstallMode>('path');
  const [pathInput, setPathInput] = createSignal('');
  const [urlInput, setUrlInput] = createSignal('');
  const [busy, setBusy] = createSignal(false);
  const [message, setMessage] = createSignal('');
  const [error, setError] = createSignal('');

  const refresh = async () => {
    try {
      const res = await getSkills();
      setSkills(res.skills || []);
      setDir(res.dir || '');
      setLoadError(res.error || '');
    } catch (e) {
      setLoadError(e instanceof Error ? e.message : String(e));
    }
  };

  onMount(refresh);

  const report = (ok: string) => {
    setError('');
    setMessage(ok);
    setTimeout(() => setMessage(''), 4000);
  };

  const fail = (e: unknown) => {
    setMessage('');
    setError(e instanceof Error ? e.message : String(e));
  };

  const doInstallPath = async () => {
    const value = pathInput().trim();
    if (!value || busy()) return;
    setBusy(true);
    try {
      const res = await installSkill('path', value);
      report(`已安装 ${res.skills.length} 个技能`);
      setPathInput('');
      await refresh();
    } catch (e) {
      fail(e);
    } finally {
      setBusy(false);
    }
  };

  const doInstallURL = async () => {
    const value = urlInput().trim();
    if (!value || busy()) return;
    setBusy(true);
    try {
      const res = await installSkill('url', value);
      report(`已安装 ${res.skills.length} 个技能`);
      setUrlInput('');
      await refresh();
    } catch (e) {
      fail(e);
    } finally {
      setBusy(false);
    }
  };

  const doUpload = async (file: File | undefined) => {
    if (!file || busy()) return;
    setBusy(true);
    try {
      const res = await uploadSkillZip(file);
      report(`已安装 ${res.skills.length} 个技能`);
      await refresh();
    } catch (e) {
      fail(e);
    } finally {
      setBusy(false);
    }
  };

  const doDelete = async (sk: SkillInfo) => {
    if (busy()) return;
    if (!window.confirm(`确定删除技能「${sk.name}」？目录 ${sk.path} 将被移除。`)) return;
    setBusy(true);
    try {
      await deleteSkill(sk.name);
      report(`已删除「${sk.name}」`);
      await refresh();
    } catch (e) {
      fail(e);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div class="page-shell-full">
      <header class="mb-10">
        <h1 class="text-2xl font-semibold tracking-tight text-zinc-50">技能</h1>
        <p class="text-[13px] text-zinc-500 mt-1.5">
          Skills 是给 Agent 按需读取的指令包（含 <code class="font-mono bg-zinc-800 px-1 rounded">SKILL.md</code> 入口）。
          安装到标准目录后，系统提示词只列出名称与入口路径；Agent 会在任务相关时自行读取，
          也可直接修改技能文件。
        </p>
      </header>

      <div class="space-y-6">
        <section class="rounded-xl border border-[color:var(--border-subtle)] bg-[color:var(--bg-surface)] overflow-hidden">
          <div class="px-5 py-4 border-b border-[color:var(--border-subtle)]">
            <h2 class="text-[14px] font-semibold text-zinc-100">已安装技能</h2>
            <p class="text-[12px] text-zinc-500 mt-1 break-all">
              安装目录：<span class="font-mono text-zinc-400">{dir() || '—'}</span>
            </p>
          </div>
          <Show
            when={skills().length > 0}
            fallback={
              <div class="px-5 py-8 text-center text-[13px] text-zinc-500">
                {loadError() || '暂无技能，先从下方安装。'}
              </div>
            }
          >
            <ul class="divide-y divide-[color:var(--border-subtle)]">
              <For each={skills()}>
                {(sk) => (
                  <li class="px-5 py-4 flex items-start gap-4">
                    <div class="flex-1 min-w-0">
                      <div class="flex items-center gap-2 flex-wrap">
                        <span class="text-[13px] font-medium text-zinc-100">{sk.name}</span>
                        <Show when={sk.version}>
                          <span class="text-[11px] font-mono px-1.5 py-0.5 rounded bg-[color:var(--bg-elevated)] text-zinc-400">
                            v{sk.version}
                          </span>
                        </Show>
                      </div>
                      <Show when={sk.description}>
                        <p class="text-[12px] text-zinc-400 mt-1 break-all">{sk.description}</p>
                      </Show>
                      <p class="text-[11px] font-mono text-zinc-600 mt-1 break-all">
                        {sk.path}/{sk.entry}
                      </p>
                    </div>
                    <button
                      type="button"
                      onClick={() => doDelete(sk)}
                      disabled={busy()}
                      class="shrink-0 h-8 px-3 rounded-md text-[12px] font-medium border border-[color:var(--border-default)] text-zinc-400 hover:text-red-400 hover:border-red-500/40 disabled:opacity-50 transition"
                    >
                      删除
                    </button>
                  </li>
                )}
              </For>
            </ul>
          </Show>
        </section>

        <section class="rounded-xl border border-[color:var(--border-subtle)] bg-[color:var(--bg-surface)] overflow-hidden">
          <div class="px-5 py-4 border-b border-[color:var(--border-subtle)]">
            <h2 class="text-[14px] font-semibold text-zinc-100">安装技能</h2>
            <p class="text-[12px] text-zinc-500 mt-1">
              支持 NAS 本地路径（目录或 zip）、网络 zip 地址、上传 zip 文件。同名技能覆盖更新。
            </p>
          </div>
          <div class="px-5 py-4 space-y-4">
            <div class="flex gap-1.5">
              <ModeTab active={mode() === 'path'} onClick={() => setMode('path')} label="本地路径" />
              <ModeTab active={mode() === 'url'} onClick={() => setMode('url')} label="网络地址" />
              <ModeTab active={mode() === 'upload'} onClick={() => setMode('upload')} label="上传 zip" />
            </div>

            <Show when={mode() === 'path'}>
              <div class="flex items-center gap-2">
                <input
                  class="flex-1 h-9 px-3 rounded-md border border-[color:var(--border-default)] bg-[color:var(--bg-surface)] text-[12px] font-mono text-zinc-100 focus:outline-none focus:border-[color:var(--accent)]"
                  placeholder="/vol1/path/to/skill-dir 或 skill.zip"
                  value={pathInput()}
                  onInput={(e) => setPathInput(e.currentTarget.value)}
                  onKeyDown={(e) => e.key === 'Enter' && doInstallPath()}
                />
                <button type="button" onClick={doInstallPath} disabled={busy() || !pathInput().trim()} class={primaryBtn}>
                  {busy() ? '安装中…' : '安装'}
                </button>
              </div>
            </Show>

            <Show when={mode() === 'url'}>
              <div class="flex items-center gap-2">
                <input
                  class="flex-1 h-9 px-3 rounded-md border border-[color:var(--border-default)] bg-[color:var(--bg-surface)] text-[12px] font-mono text-zinc-100 focus:outline-none focus:border-[color:var(--accent)]"
                  placeholder="https://example.com/skill.zip"
                  value={urlInput()}
                  onInput={(e) => setUrlInput(e.currentTarget.value)}
                  onKeyDown={(e) => e.key === 'Enter' && doInstallURL()}
                />
                <button type="button" onClick={doInstallURL} disabled={busy() || !urlInput().trim()} class={primaryBtn}>
                  {busy() ? '安装中…' : '安装'}
                </button>
              </div>
            </Show>

            <Show when={mode() === 'upload'}>
              <label class="flex items-center justify-center h-20 rounded-md border border-dashed border-[color:var(--border-default)] text-[12px] text-zinc-500 hover:text-zinc-300 hover:border-[color:var(--accent)] cursor-pointer transition">
                <Show when={!busy()}>点击选择 .zip 文件（上限 50 MiB）</Show>
                <Show when={busy()}>安装中…</Show>
                <input
                  type="file"
                  accept=".zip"
                  class="hidden"
                  disabled={busy()}
                  onChange={(e) => {
                    const f = e.currentTarget.files?.[0];
                    e.currentTarget.value = '';
                    void doUpload(f);
                  }}
                />
              </label>
            </Show>

            <Show when={message()}>
              <p class="text-[12px] text-emerald-400">{message()}</p>
            </Show>
            <Show when={error()}>
              <p class="text-[12px] text-red-400 break-all">{error()}</p>
            </Show>
          </div>
        </section>

        <section class="rounded-xl border border-[color:var(--border-subtle)] bg-[color:var(--bg-surface)] px-5 py-4">
          <h2 class="text-[14px] font-semibold text-zinc-100">使用说明</h2>
          <ul class="text-[12px] text-zinc-500 mt-2 space-y-1.5 list-disc pl-4">
            <li>系统提示词仅包含每个技能的名称、一句话描述与入口文件路径（每条 ≤100 token）。</li>
            <li>仅当任务与某个技能相关时，Agent 才会用 read 读取其入口文件加载。</li>
            <li>技能目录就是普通文件，Agent 可直接用 write/edit 修改；也可在此页面删除。</li>
            <li>一个目录含多个子技能但有统一入口时，只提示统一入口。</li>
          </ul>
        </section>
      </div>
    </div>
  );
}

function ModeTab(props: { active: boolean; onClick: () => void; label: string }) {
  return (
    <button
      type="button"
      onClick={props.onClick}
      class={`h-8 px-3 rounded-md text-[12px] font-medium transition ${
        props.active
          ? 'bg-[color:var(--accent-soft)] text-[color:var(--accent)]'
          : 'text-zinc-400 hover:text-zinc-200 bg-[color:var(--bg-elevated)]'
      }`}
    >
      {props.label}
    </button>
  );
}

const primaryBtn =
  'h-9 px-4 rounded-md text-[12px] font-medium bg-[color:var(--accent)] text-[color:var(--on-primary)] hover:bg-[color:var(--accent-hover)] disabled:opacity-50 transition shrink-0';
