/**
 * Visual encoding for the code graph.
 *
 * A node-link graph is an all-pairs form: any node kind can end up beside any
 * other, so every colour pair has to be separable, not just adjacent ones. Only
 * three categorical hues clear that bar, which is why colour carries a *family*
 * of kinds and the exact kind is carried by a glyph. The previous encoding hashed
 * package names into fifteen cycled hues, which is unreadable (two unrelated
 * packages routinely collide) and breaks the fixed-order rule.
 *
 * Encoding summary — each channel says one thing:
 *   colour   kind family (callable / type / data)   3 validated hues
 *   glyph    exact kind (F, M, T, I, …)             secondary encoding
 *   ring     visibility (exported vs private)       solid vs dashed
 *   badge    reachability markers                   status colour + icon
 *   dash     edge kind (call / use / implements)    line pattern, not hue
 *
 * Palette provenance: slots 1–3 of the reference categorical palette, validated
 * all-pairs in both modes (worst CVD ΔE 9.2 light / 9.4 dark; worst
 * normal-vision ΔE 24.0 light / 20.9 dark). Aqua sits at 2.74:1 on the light
 * surface, so the relief rule applies — nodes always carry a glyph and a visible
 * label, never colour alone.
 */

export type KindFamily = 'callable' | 'type' | 'data';

/** The three validated categorical slots, stepped per mode. */
export const FAMILY_COLORS: Record<KindFamily, { light: string; dark: string }> = {
  callable: { light: '#2a78d6', dark: '#3987e5' }, // slot 1, blue
  type: { light: '#eb6834', dark: '#d95926' },     // slot 2, orange
  data: { light: '#1baf7a', dark: '#199e70' },     // slot 3, aqua
};

/** Status palette — fixed, never themed, never reused as a series colour. */
export const STATUS_COLORS = {
  good: '#0ca30c',
  warning: '#fab219',
  serious: '#ec835a',
  critical: '#d03b3b',
} as const;

export const FAMILY_LABELS: Record<KindFamily, string> = {
  callable: '可调用',
  type: '类型',
  data: '数据/模块',
};

// A Map, not an object literal: "constructor" is a real symbol kind here, and as
// a plain-object key it would resolve to Object.prototype.constructor instead of
// missing cleanly.
const KIND_FAMILY = new Map<string, KindFamily>([
  ['function', 'callable'],
  ['method', 'callable'],
  ['constructor', 'callable'],
  ['init', 'callable'],
  ['macro', 'callable'],
  ['type', 'type'],
  ['interface', 'type'],
  ['enum', 'type'],
  ['const', 'data'],
  ['variable', 'data'],
  ['module', 'data'],
]);

export function kindFamily(kind: string): KindFamily {
  return KIND_FAMILY.get(kind) ?? 'callable';
}

export function familyColor(kind: string, dark: boolean): string {
  const c = FAMILY_COLORS[kindFamily(kind)];
  return dark ? c.dark : c.light;
}

/** Single-character glyph carrying the exact kind, so identity is never colour-alone. */
export function kindGlyph(kind: string): string {
  switch (kind) {
    case 'function': return 'F';
    case 'method': return 'M';
    case 'constructor': return 'C';
    case 'init': return 'I';
    case 'type': return 'T';
    case 'interface': return 'N';
    case 'enum': return 'E';
    case 'const': return 'K';
    case 'variable': return 'V';
    case 'module': return 'P';
    case 'macro': return '#';
    default: return '?';
  }
}

// Also a Map, for the same prototype-collision reason as KIND_FAMILY.
const KIND_LABELS = new Map<string, string>([
  ['function', '函数'], ['method', '方法'], ['constructor', '构造'], ['init', '初始化'],
  ['type', '类型'], ['interface', '接口'], ['enum', '枚举'],
  ['const', '常量'], ['variable', '变量'], ['module', '模块'], ['macro', '宏'],
]);

export function kindLabel(kind: string): string {
  return KIND_LABELS.get(kind) ?? kind;
}

export interface EdgeStyle {
  /** SVG stroke-dasharray; empty means solid. */
  dash: string;
  label: string;
  width: number;
}

/**
 * Edge kind is carried by dash pattern rather than hue: edges are thin, often
 * overlapping, and hue on a 1–2px line is unreliable — especially where an
 * implementation relationship needs to read differently from a call at a glance.
 */
export function edgeStyle(kind: string): EdgeStyle {
  switch (kind) {
    case 'implementation':
      return { dash: '7 4', label: '实现接口', width: 1.6 };
    case 'direct':
      return { dash: '', label: '直接调用', width: 1.4 };
    default:
      // "uses" and every other reference type: a read, not an invocation.
      return { dash: '2 3', label: '引用/读取', width: 1.2 };
  }
}

/** Distinct edge kinds present in a graph, for the legend. */
export function edgeKindsPresent(edges: { kind: string }[]): string[] {
  const seen = new Set<string>();
  for (const e of edges) {
    seen.add(e.kind === 'implementation' || e.kind === 'direct' ? e.kind : 'uses');
  }
  // Fixed order so the legend never reshuffles between renders.
  return ['direct', 'uses', 'implementation'].filter(k => seen.has(k));
}

export interface NodeMarker {
  key: string;
  label: string;
  color: string;
  glyph: string;
}

/**
 * Reachability markers. These are the reasons a symbol is or is not a removal
 * candidate, so the graph shows the reasoning instead of hiding it. Each pairs a
 * status colour with a glyph, because a status colour never carries meaning alone.
 */
export function nodeMarkers(n: {
  unreferenced?: boolean;
  entryPoint?: boolean;
  addressTaken?: boolean;
  interfaceMethod?: boolean;
  testSymbol?: boolean;
}): NodeMarker[] {
  const out: NodeMarker[] = [];
  if (n.unreferenced) {
    out.push({ key: 'unreferenced', label: '无引用候选', color: STATUS_COLORS.critical, glyph: '!' });
  }
  if (n.entryPoint) {
    out.push({ key: 'entryPoint', label: '入口点', color: STATUS_COLORS.good, glyph: '▸' });
  }
  if (n.interfaceMethod) {
    out.push({ key: 'interfaceMethod', label: '接口方法（可能被分派调用）', color: STATUS_COLORS.serious, glyph: '◇' });
  }
  if (n.addressTaken) {
    out.push({ key: 'addressTaken', label: '被引用未调用（可能回调）', color: STATUS_COLORS.warning, glyph: '↗' });
  }
  if (n.testSymbol) {
    out.push({ key: 'testSymbol', label: '测试代码', color: STATUS_COLORS.warning, glyph: 'T' });
  }
  return out;
}

/**
 * Node radius grows with connectedness so structurally central symbols are
 * visible first. Bounded: an unbounded radius makes hub nodes swallow the canvas.
 */
export function nodeRadius(degree: number): number {
  const r = 7 + Math.sqrt(Math.max(0, degree)) * 1.7;
  return Math.min(20, r);
}

/** Exported symbols get a solid ring; private ones a dashed one. */
export function visibilityRing(exported: boolean): string {
  return exported ? '' : '2 2';
}
