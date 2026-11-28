import { ReasoningLevel, type ModelSpec } from '../../bindings/codementor/internal/session/models.js';
import type { BudgetCheckResult } from '../../bindings/codementor/internal/llm/multimodal/models.js';

export const DEFAULT_FALLBACK_INPUT_LIMIT = 32000;
export const DEFAULT_FALLBACK_OUTPUT_LIMIT = 4096;

export const REASONING_LEVEL_OPTIONS: Array<{
  value: ReasoningLevel;
  shortLabel: string;
  label: string;
}> = [
  { value: ReasoningLevel.ReasoningDefault, shortLabel: 'Default', label: 'Default (모델 기본값)' },
  { value: ReasoningLevel.ReasoningOff, shortLabel: 'Off', label: 'Off (추론 끄기)' },
  { value: ReasoningLevel.ReasoningMinimal, shortLabel: 'Minimal', label: 'Minimal (최소)' },
  { value: ReasoningLevel.ReasoningLow, shortLabel: 'Low', label: 'Low (낮음)' },
  { value: ReasoningLevel.ReasoningMedium, shortLabel: 'Medium', label: 'Medium (보통)' },
  { value: ReasoningLevel.ReasoningHigh, shortLabel: 'High', label: 'High (높음)' },
  { value: ReasoningLevel.ReasoningXHigh, shortLabel: 'X-High', label: 'X-High (최대)' },
];

export function calcCacheHitRatePct(inputTokens: number, cachedReadTokens: number): number {
  if (inputTokens <= 0 || cachedReadTokens <= 0) return 0;
  return Math.round((cachedReadTokens / inputTokens) * 1000) / 10;
}

export function calcContextOccupancyPct(contextTokens: number, effectiveInputLimit: number): number {
  if (effectiveInputLimit <= 0 || contextTokens <= 0) return 0;
  return Math.round((contextTokens / effectiveInputLimit) * 1000) / 10;
}

export function formatDateTimeShort(iso?: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const mo = String(d.getMonth() + 1).padStart(2, '0');
  const da = String(d.getDate()).padStart(2, '0');
  const hh = String(d.getHours()).padStart(2, '0');
  const mm = String(d.getMinutes()).padStart(2, '0');
  return `${mo}-${da} ${hh}:${mm}`;
}

export function estimateTextTokens(text: string): number {
  if (!text) return 0;
  const bytes = new TextEncoder().encode(text).length;
  return Math.ceil(bytes / 3.5);
}

export function formatTokenCount(tokens: number): string {
  if (tokens >= 1000000) {
    return `${(tokens / 1000000).toFixed(1)}M`;
  }
  if (tokens >= 10000) {
    return `${Math.round(tokens / 1000)}k`;
  }
  return tokens.toLocaleString('en-US');
}

export function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes}B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)}KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)}MB`;
}

export function formatTimeHHMM(isoOrEmpty?: string): string {
  const d = isoOrEmpty ? new Date(isoOrEmpty) : new Date();
  if (Number.isNaN(d.getTime())) return '';
  const hh = String(d.getHours()).padStart(2, '0');
  const mm = String(d.getMinutes()).padStart(2, '0');
  return `${hh}:${mm}`;
}

export function resolveClientBudget(spec: ModelSpec | null, estimatedPromptTokens: number): BudgetCheckResult {
  const overrideIn = spec?.override?.inputTokenLimit ?? null;
  const overrideOut = spec?.override?.outputTokenLimit ?? null;
  const rawIn = spec?.inputTokenLimit ?? 0;
  const rawOut = spec?.outputTokenLimit ?? 0;

  const hasUserIn = overrideIn !== null && overrideIn > 0;
  const effectiveIn = hasUserIn ? overrideIn : rawIn > 0 ? rawIn : DEFAULT_FALLBACK_INPUT_LIMIT;
  const effectiveOut = overrideOut !== null && overrideOut > 0 ? overrideOut : rawOut > 0 ? rawOut : DEFAULT_FALLBACK_OUTPUT_LIMIT;

  const reservedOut = Math.min(effectiveOut, 8192);
  const usable = Math.max(2048, Math.floor(effectiveIn * 0.8) - reservedOut);
  const prompt = Math.max(0, estimatedPromptTokens);
  const ratio = prompt / usable;

  return {
    estimatedPromptTokens: prompt,
    usableInputBudget: usable,
    effectiveInputLimit: effectiveIn,
    budgetRatio: ratio,
    isBudgetWarn: ratio >= 0.75,
    isBudgetBlocked: ratio > 0.95,
    isApiSpecMissing: rawIn <= 0 && !hasUserIn,
    attachmentError: '',
  };
}
