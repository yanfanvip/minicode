export type { ReasoningMode, ReasoningUI } from './provider-presets';
export { reasoningUI, DEFAULT_REASONING_MODE } from './provider-presets';

export const REASONING_EFFORT_OPTIONS = [
  { value: 'none' as const, label: '关' },
  { value: 'low' as const, label: '低' },
  { value: 'medium' as const, label: '中' },
  { value: 'high' as const, label: '高' },
];

export const REASONING_TOGGLE_OPTIONS = [
  { value: 'none' as const, label: '关' },
  { value: 'medium' as const, label: '开' },
];
