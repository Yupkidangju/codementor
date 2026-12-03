export type TopbarPopoverSource = 'header' | 'workspace' | 'control';

export const CLOSE_TOPBAR_POPOVERS_EVENT = 'codementor:close-topbar-popovers';

/** Notify other top-bar components to close their active popovers so only one stays open. */
export function broadcastTopbarPopoverOpen(source: TopbarPopoverSource): void {
  if (typeof window === 'undefined') return;
  window.dispatchEvent(new CustomEvent(CLOSE_TOPBAR_POPOVERS_EVENT, { detail: { source } }));
}

/**
 * Attach shared mutual-exclusion, outside-click dismissal, and capture-phase Escape handling
 * for top-bar popovers without leaking Escape into parent drawer/modal handlers.
 */
export function setupTopbarPopoverListeners(opts: {
  source: TopbarPopoverSource;
  getRoot: () => HTMLElement | null;
  isAnyOpen: () => boolean;
  closeAll: () => void;
}): () => void {
  if (typeof window === 'undefined' || typeof document === 'undefined') {
    return () => {};
  }

  const onBroadcast = (ev: Event) => {
    const ce = ev as CustomEvent<{ source?: TopbarPopoverSource }>;
    if (ce.detail?.source !== opts.source && opts.isAnyOpen()) {
      opts.closeAll();
    }
  };

  const onPointerDown = (ev: PointerEvent) => {
    if (!opts.isAnyOpen()) return;
    const root = opts.getRoot();
    if (root && ev.target instanceof Node && !root.contains(ev.target)) {
      opts.closeAll();
    }
  };

  const onKeyDown = (ev: KeyboardEvent) => {
    if (ev.key === 'Escape' && opts.isAnyOpen()) {
      ev.preventDefault();
      ev.stopPropagation();
      opts.closeAll();
    }
  };

  window.addEventListener(CLOSE_TOPBAR_POPOVERS_EVENT, onBroadcast);
  document.addEventListener('pointerdown', onPointerDown, true);
  window.addEventListener('keydown', onKeyDown, true);
  return () => {
    window.removeEventListener(CLOSE_TOPBAR_POPOVERS_EVENT, onBroadcast);
    document.removeEventListener('pointerdown', onPointerDown, true);
    window.removeEventListener('keydown', onKeyDown, true);
  };
}
