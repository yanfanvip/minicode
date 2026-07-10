import type * as Monaco from 'monaco-editor';
import type * as D3 from 'd3';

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
    d3?: D3;
    Terminal?: new (options?: Record<string, unknown>) => {
      loadAddon(addon: unknown): void;
      open(el: HTMLElement): void;
      write(data: string): void;
      writeln(data: string): void;
      onData(handler: (data: string) => void): void;
      dispose(): void;
    };
    FitAddon?: new () => {
      fit(): void;
      proposeDimensions(): { cols: number; rows: number } | undefined;
    };
    require?: {
      (deps: string[], onLoad: () => void, onError?: (err: unknown) => void): void;
      config?(opts: { paths?: Record<string, string> }): void;
      paths?: Record<string, string>;
    };
  }

  // Monaco AMD loader uses global require / monaco.
  // eslint-disable-next-line no-var
  var require: Window['require'];
  // eslint-disable-next-line no-var
  var monaco: Window['monaco'];
}

export {};
