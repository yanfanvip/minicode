import { createEffect, createSignal, onCleanup, onMount } from 'solid-js';
import type * as Monaco from 'monaco-editor';
import { loadMonaco } from '../lib/monaco-setup';
import { toMonacoLanguage } from '../lib/monaco-language';

interface MonacoViewerProps {
  value: string;
  language?: string;
  path?: string;
  readOnly?: boolean;
  onChange?: (value: string) => void;
  onSave?: () => void;
}

function fileUri(monaco: typeof Monaco, path: string): Monaco.Uri {
  const normalized = path.replace(/\\/g, '/').replace(/^\/+/, '');
  return monaco.Uri.parse(`file:///${normalized}`);
}

function applyModelContent(model: Monaco.editor.ITextModel, value: string, lang: string, monaco: typeof Monaco) {
  if (model.getLanguageId() !== lang) {
    monaco.editor.setModelLanguage(model, lang);
  }
  if (model.getValue() !== value) {
    model.setValue(value);
  }
}

export default function MonacoViewer(props: MonacoViewerProps) {
  let container!: HTMLDivElement;
  let editor: Monaco.editor.IStandaloneCodeEditor | undefined;
  let model: Monaco.editor.ITextModel | undefined;
  let monaco: typeof Monaco | undefined;
  let applyingExternalValue = false;
  const inmemoryUri = `inmemory://viewer/${Math.random().toString(36).slice(2, 11)}`;
  const [ready, setReady] = createSignal(false);

  onMount(async () => {
    monaco = await loadMonaco();
    monaco.editor.defineTheme('minicode-dark', {
      base: 'vs-dark',
      inherit: true,
      rules: [],
      colors: {
        'editor.background': '#111114',
      },
    });

    editor = monaco.editor.create(container, {
      theme: 'minicode-dark',
      readOnly: props.readOnly ?? true,
      minimap: { enabled: false },
      scrollBeyondLastLine: false,
      fontSize: 12,
      lineNumbers: 'on',
      automaticLayout: true,
      wordWrap: 'off',
      renderValidationDecorations: 'off',
      folding: true,
      overviewRulerLanes: 0,
      hideCursorInOverviewRuler: true,
      contextmenu: false,
      scrollbar: {
        verticalScrollbarSize: 8,
        horizontalScrollbarSize: 8,
      },
    });
    const contentChangeDisposable = editor.onDidChangeModelContent(() => {
      if (!editor || applyingExternalValue) return;
      props.onChange?.(editor.getValue());
    });
    editor.addCommand(monaco.KeyMod.CtrlCmd | monaco.KeyCode.KeyS, () => {
      props.onSave?.();
    });
    onCleanup(() => contentChangeDisposable.dispose());
    setReady(true);
  });

  createEffect(() => {
    if (!ready() || !editor || !monaco) return;

    const value = props.value;
    const lang = toMonacoLanguage(props.language, props.path);
    const uri = props.path ? fileUri(monaco, props.path) : monaco.Uri.parse(inmemoryUri);

    let nextModel = monaco.editor.getModel(uri);
    if (nextModel) {
      applyingExternalValue = true;
      applyModelContent(nextModel, value, lang, monaco);
      applyingExternalValue = false;
    } else {
      nextModel = monaco.editor.createModel(value, lang, uri);
    }

    if (editor.getModel() !== nextModel) {
      editor.setModel(nextModel);
    }

    model = nextModel;
  });

  createEffect(() => {
    if (!ready() || !editor) return;
    editor.updateOptions({ readOnly: props.readOnly ?? true });
  });

  onCleanup(() => {
    const m = monaco;
    editor?.setModel(null);
    editor?.dispose();
    editor = undefined;

    if (model && m?.editor.getModel(model.uri) === model) {
      model.dispose();
    }
    model = undefined;
  });

  return (
    <div
      ref={container}
      class="flex-1 min-h-0 w-full h-full [&_.monaco-editor]:rounded-none"
    />
  );
}
