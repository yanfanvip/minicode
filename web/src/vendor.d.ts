import type * as Monaco from 'monaco-editor';

interface MermaidAPI {
  initialize(config: Record<string, unknown>): void;
  run(options: { nodes: NodeListOf<Element> }): Promise<void>;
}

interface HljsAPI {
  getLanguage(lang: string): unknown;
  highlight(code: string, options: { language: string }): { value: string };
}

interface KatexAPI {
  renderToString(
    tex: string,
    options: { displayMode: boolean; throwOnError: boolean; output: string },
  ): string;
}

/** Minimal d3 subset used at runtime. */
// eslint-disable-next-line @typescript-eslint/no-empty-interface
interface D3Like extends Record<string, unknown> {}

/** AMD require function — callable and may carry config paths. */
// eslint-disable-next-line @typescript-eslint/no-empty-obj-type
interface AMDRequire extends Record<string, unknown> {
  (deps: string[], onLoad: () => void, onError?: (err: unknown) => void): void;
  config?(opts: { paths?: Record<string, string> }): void;
  paths?: Record<string, string>;
}

declare global {
  interface Window {
    Plotly?: {
      newPlot(
        element: HTMLElement,
        data: unknown[],
        layout: Record<string, unknown>,
        config?: Record<string, unknown>,
      ): void;
    };
    mermaid?: MermaidAPI;
    monaco?: typeof Monaco;
    hljs?: HljsAPI;
    katex?: KatexAPI;
    d3?: D3Like;
    Terminal?: new (options?: Record<string, unknown>) => {
      loadAddon(addon: unknown): void;
      open(el: HTMLElement): void;
      write(data: string | Uint8Array): void;
      writeln(data: string): void;
      onData(handler: (data: string) => void): void;
      dispose(): void;
    };
    FitAddon?: new () => {
      fit(): void;
      proposeDimensions(): { cols: number; rows: number } | undefined;
    };
    require?: AMDRequire;
  }

  // Monaco AMD loader uses global require / monaco.
  // eslint-disable-next-line no-var
  var require: Window['require'];
  // eslint-disable-next-line no-var
  var monaco: Window['monaco'];
}

export {};
