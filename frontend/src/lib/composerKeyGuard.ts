export interface IMEKeyEventLike {
  isComposing?: boolean;
  key?: string;
  keyCode?: number;
}

/**
 * Returns true while an IME (e.g. Korean Hangul) composition session is active
 * so Enter commits the syllable without triggering submit or menu shortcuts.
 */
export function isIMEComposingKeyEvent(
  ev: IMEKeyEventLike,
  localComposing: boolean
): boolean {
  return (
    localComposing ||
    ev.isComposing === true ||
    ev.key === 'Process' ||
    ev.keyCode === 229
  );
}
