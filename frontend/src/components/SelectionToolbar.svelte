<script lang="ts">
  import { onDestroy, onMount } from 'svelte';
  import {
    copyPlainTextPreservingTables,
    copyRichHTML,
    domToPlainTextPreservingTables,
    materializeRangeFragment,
  } from '../lib/clipboard.js';

  interface Props {
    zIndex?: number;
    onExportFragment?: (
      format: 'docx' | 'png' | 'jpg' | 'pdf',
      fragment: DocumentFragment,
      plainText: string
    ) => void;
  }

  let { zIndex = 30, onExportFragment }: Props = $props();

  let visible = $state(false);
  let topPx = $state(0);
  let leftPx = $state(0);
  let exportMenuOpen = $state(false);
  let feedback = $state<'idle' | 'copied'>('idle');
  let activeRange = $state<Range | null>(null);

  let toolbarEl: HTMLDivElement | null = $state(null);
  let feedbackTimer: ReturnType<typeof setTimeout> | null = null;
  let selectionRaf = 0;

  function hideToolbar() {
    visible = false;
    exportMenuOpen = false;
    activeRange = null;
  }

  function isEditableTarget(node: Node | null): boolean {
    let cur: Node | null = node;
    while (cur) {
      if (cur.nodeType === Node.ELEMENT_NODE) {
        const el = cur as HTMLElement;
        const tag = el.tagName.toUpperCase();
        if (tag === 'INPUT' || tag === 'TEXTAREA' || el.isContentEditable) {
          return true;
        }
      }
      cur = cur.parentNode;
    }
    return false;
  }

  function findSelectableHost(node: Node | null): HTMLElement | null {
    let cur: Node | null = node;
    while (cur) {
      if (cur.nodeType === Node.ELEMENT_NODE) {
        const el = cur as HTMLElement;
        if (el.getAttribute('data-selectable-content') === 'true') {
          return el;
        }
      }
      cur = cur.parentNode;
    }
    return null;
  }

  function updateFromSelection() {
    const sel = window.getSelection();
    if (!sel || sel.rangeCount === 0 || sel.isCollapsed) {
      hideToolbar();
      return;
    }
    if (sel.toString().trim() === '') {
      hideToolbar();
      return;
    }
    const range = sel.getRangeAt(0);
    if (isEditableTarget(range.startContainer) || isEditableTarget(range.endContainer)) {
      hideToolbar();
      return;
    }
    const startHost = findSelectableHost(range.startContainer);
    const endHost = findSelectableHost(range.endContainer);
    if (!startHost || !endHost || startHost !== endHost) {
      hideToolbar();
      return;
    }

    const rect = range.getBoundingClientRect();
    if (rect.width <= 0 && rect.height <= 0) {
      hideToolbar();
      return;
    }

    const estWidth = onExportFragment ? 216 : 148;
    const estHeight = 30;
    const vw = window.innerWidth;
    const vh = window.innerHeight;

    let top = rect.top - estHeight - 6;
    if (top < 8) {
      top = Math.min(vh - estHeight - 8, rect.bottom + 6);
    }
    const centeredLeft = rect.left + rect.width / 2 - estWidth / 2;
    const left = Math.max(8, Math.min(vw - estWidth - 8, centeredLeft));

    topPx = Math.round(top);
    leftPx = Math.round(left);
    activeRange = range.cloneRange();
    visible = true;
  }

  function scheduleUpdate() {
    if (selectionRaf) cancelAnimationFrame(selectionRaf);
    selectionRaf = requestAnimationFrame(() => {
      selectionRaf = 0;
      updateFromSelection();
    });
  }

  function markCopied() {
    feedback = 'copied';
    if (feedbackTimer) clearTimeout(feedbackTimer);
    feedbackTimer = setTimeout(() => {
      feedback = 'idle';
      hideToolbar();
    }, 600);
  }

  async function handleCopyRich(ev: MouseEvent) {
    ev.stopPropagation();
    if (!activeRange) return;
    const range = activeRange.cloneRange();
    const host = findSelectableHost(range.commonAncestorContainer);
    const frag = await materializeRangeFragment(range, host);
    await copyRichHTML(frag);
    markCopied();
  }

  async function handleCopyPlain(ev: MouseEvent) {
    ev.stopPropagation();
    if (!activeRange) return;
    const frag = activeRange.cloneContents();
    await copyPlainTextPreservingTables(frag);
    markCopied();
  }

  async function handleExportFormat(ev: MouseEvent, fmt: 'docx' | 'png' | 'jpg' | 'pdf') {
    ev.stopPropagation();
    if (!activeRange || !onExportFragment) return;
    const range = activeRange.cloneRange();
    const host = findSelectableHost(range.commonAncestorContainer);
    exportMenuOpen = false;
    const frag = await materializeRangeFragment(range, host);
    const plain = domToPlainTextPreservingTables(frag);
    onExportFragment(fmt, frag, plain);
    hideToolbar();
  }

  onMount(() => {
    const onMouseUp = () => scheduleUpdate();
    const onSelectionChange = () => scheduleUpdate();
    const onScroll = () => {
      if (visible) hideToolbar();
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && visible) hideToolbar();
    };
    const onBlur = () => hideToolbar();
    const onDocPointerDown = (e: MouseEvent) => {
      if (!visible || !toolbarEl) return;
      if (!toolbarEl.contains(e.target as Node)) {
        exportMenuOpen = false;
      }
    };

    document.addEventListener('mouseup', onMouseUp, true);
    document.addEventListener('selectionchange', onSelectionChange);
    window.addEventListener('scroll', onScroll, true);
    window.addEventListener('keydown', onKeyDown, true);
    window.addEventListener('blur', onBlur);
    document.addEventListener('mousedown', onDocPointerDown, true);

    return () => {
      document.removeEventListener('mouseup', onMouseUp, true);
      document.removeEventListener('selectionchange', onSelectionChange);
      window.removeEventListener('scroll', onScroll, true);
      window.removeEventListener('keydown', onKeyDown, true);
      window.removeEventListener('blur', onBlur);
      document.removeEventListener('mousedown', onDocPointerDown, true);
    };
  });

  onDestroy(() => {
    if (selectionRaf) cancelAnimationFrame(selectionRaf);
    if (feedbackTimer) clearTimeout(feedbackTimer);
  });
</script>

{#if visible}
  <div
    bind:this={toolbarEl}
    class="selection-toolbar"
    role="toolbar"
    aria-label="선택 영역 복사 도구"
    style={`top: ${topPx}px; left: ${leftPx}px; z-index: ${zIndex};`}
  >
    {#if feedback === 'copied'}
      <span class="sel-done mono">복사됨</span>
    {:else}
      <button
        type="button"
        class="sel-btn"
        onmousedown={(e) => e.preventDefault()}
        onclick={handleCopyRich}
        title="Word/Notion/메일 서식 유지 복사"
      >
        서식 복사
      </button>
      <span class="sel-sep" aria-hidden="true">│</span>
      <button
        type="button"
        class="sel-btn"
        onmousedown={(e) => e.preventDefault()}
        onclick={handleCopyPlain}
        title="Markdown 기호 제거 + 표 정렬 텍스트 복사"
      >
        텍스트 복사
      </button>
      {#if onExportFragment}
        <span class="sel-sep" aria-hidden="true">│</span>
        <div class="sel-save-wrap">
          <button
            type="button"
            class="sel-btn"
            aria-expanded={exportMenuOpen}
            onmousedown={(e) => e.preventDefault()}
            onclick={(e) => {
              e.stopPropagation();
              exportMenuOpen = !exportMenuOpen;
            }}
          >
            저장 ▾
          </button>
          {#if exportMenuOpen}
            <div class="sel-export-menu" role="menu">
              <button type="button" onmousedown={(e) => e.preventDefault()} onclick={(e) => handleExportFormat(e, 'docx')}>
                DOCX (.docx)
              </button>
              <button type="button" onmousedown={(e) => e.preventDefault()} onclick={(e) => handleExportFormat(e, 'pdf')}>
                PDF (.pdf)
              </button>
              <button type="button" onmousedown={(e) => e.preventDefault()} onclick={(e) => handleExportFormat(e, 'png')}>
                PNG (.png)
              </button>
              <button type="button" onmousedown={(e) => e.preventDefault()} onclick={(e) => handleExportFormat(e, 'jpg')}>
                JPG (.jpg)
              </button>
            </div>
          {/if}
        </div>
      {/if}
    {/if}
  </div>
{/if}

<style>
  .selection-toolbar {
    position: fixed;
    z-index: 30;
    display: inline-flex;
    align-items: center;
    gap: 2px;
    height: 28px;
    padding: 0 6px;
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    border-radius: var(--radius-sm);
    box-shadow: var(--shadow-elevated);
    white-space: nowrap;
  }

  .sel-btn {
    height: 22px;
    padding: 0 6px;
    border: 0;
    border-radius: var(--radius-xs);
    background: transparent;
    font-size: 11px;
    font-weight: 600;
    color: var(--ink-primary);
  }

  .sel-btn:hover {
    background: var(--accent-tint);
    color: var(--accent-primary);
  }

  .sel-sep {
    font-size: 10px;
    color: var(--border-strong);
  }

  .sel-done {
    padding: 0 10px;
    font-size: 11px;
    font-weight: 700;
    color: var(--status-ro-ink);
  }

  .sel-save-wrap {
    position: relative;
  }

  .sel-export-menu {
    position: absolute;
    top: calc(100% + 4px);
    right: 0;
    z-index: 32;
    min-width: 110px;
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    box-shadow: var(--shadow-elevated);
    display: flex;
    flex-direction: column;
  }

  .sel-export-menu button {
    border: 0;
    border-bottom: 1px solid var(--border-hairline);
    background: transparent;
    padding: 5px 8px;
    text-align: left;
    font-size: 11px;
    color: var(--ink-primary);
  }

  .sel-export-menu button:last-child {
    border-bottom: 0;
  }

  .sel-export-menu button:hover {
    background: var(--accent-tint);
    color: var(--accent-primary);
  }
</style>
