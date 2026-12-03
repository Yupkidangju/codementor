export interface SessionOpCheck {
  wsSeq: number;
  currentWsSeq: number;
  wsHash: string;
  currentWsHash: string;
  sessSeq: number;
  currentSessSeq: number;
  expectedSessionId?: string;
  currentSessionId?: string;
}

export function isSessionOpCurrent(check: SessionOpCheck): boolean {
  if (check.wsSeq !== check.currentWsSeq) return false;
  if (!check.wsHash || check.wsHash !== check.currentWsHash) return false;
  if (check.sessSeq !== check.currentSessSeq) return false;
  if (
    check.expectedSessionId !== undefined &&
    check.expectedSessionId !== check.currentSessionId
  ) {
    return false;
  }
  return true;
}

export interface ModelFetchCheck {
  fetchSeq: number;
  currentFetchSeq: number;
  reqProvider: string;
  activeProvider: string;
}

export function shouldApplyModelFetch(check: ModelFetchCheck): boolean {
  return (
    check.fetchSeq === check.currentFetchSeq &&
    check.reqProvider === check.activeProvider
  );
}

export interface HandoffDirtyCheck {
  mode: 'list' | 'new' | 'edit';
  title: string;
  savedTitle: string;
  content: string;
  savedContent: string;
  slug?: string;
  initialSlug?: string;
}

export function isHandoffDirty(check: HandoffDirtyCheck): boolean {
  if (check.mode === 'list') return false;
  const norm = (s: string) => s.replaceAll('\r\n', '\n');
  if (norm(check.title) !== norm(check.savedTitle) || norm(check.content) !== norm(check.savedContent)) {
    return true;
  }
  if (
    check.mode === 'new' &&
    check.initialSlug !== undefined &&
    check.slug !== check.initialSlug
  ) {
    return true;
  }
  return false;
}

export function shouldApplyHandoffRead(opts: {
  gen: number;
  currentGen: number;
  open: boolean;
}): boolean {
  return opts.open && opts.gen === opts.currentGen;
}

export type HandoffNavDecision = 'blocked_saving' | 'confirm_dirty' | 'proceed';

export function resolveHandoffNav(opts: {
  saving: boolean;
  dirty: boolean;
  forceDiscard?: boolean;
}): HandoffNavDecision {
  if (opts.saving) return 'blocked_saving';
  if (opts.dirty && !opts.forceDiscard) return 'confirm_dirty';
  return 'proceed';
}

export function resolveSettingsTabOnOpen<T extends string>(opts: {
  currentTab: T;
  initialTab: T;
  seq: number;
  lastTabSeq: number;
  hasOpenedOnce: boolean;
}): { nextTab: T; nextHasOpenedOnce: boolean; nextLastTabSeq: number } {
  const applyInitial = !opts.hasOpenedOnce || opts.seq !== opts.lastTabSeq;
  return {
    nextTab: applyInitial ? opts.initialTab : opts.currentTab,
    nextHasOpenedOnce: true,
    nextLastTabSeq: opts.seq,
  };
}
