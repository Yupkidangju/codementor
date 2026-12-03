<script lang="ts">
  import type { Snippet } from 'svelte';
  import type { DrawerID } from '../lib/bridge.js';
  import { broadcastTopbarPopoverOpen, setupTopbarPopoverListeners } from '../lib/topbarPopover.js';

  interface Props {
    layoutMode?: 'wide' | 'compact';
    activeDrawer: DrawerID;
    alwaysOnTop: boolean;
    hasWorkspace: boolean;
    handoffCount: number;
    handoffDirty?: boolean;
    sessionCount: number;
    isLocalEndpoint: boolean;
    contentScalePct?: number;
    rightPanelCollapsed?: boolean;
    rightPanelLocked?: boolean;
    onChangeContentScale?: (pct: number) => void;
    onTogglePin: () => void;
    onToggleDrawer: (drawer: DrawerID) => void;
    onToggleRightPanel?: () => void;
    children?: Snippet;
  }

  let {
    layoutMode = 'compact',
    activeDrawer,
    alwaysOnTop,
    hasWorkspace,
    handoffCount,
    handoffDirty = false,
    sessionCount,
    isLocalEndpoint,
    contentScalePct = 100,
    rightPanelCollapsed = false,
    rightPanelLocked = false,
    onChangeContentScale,
    onTogglePin,
    onToggleDrawer,
    onToggleRightPanel,
    children,
  }: Props = $props();

  let rootEl: HTMLElement | null = $state(null);
  let scalePopoverOpen = $state(false);

  function clampScale(next: number): number {
    return Math.min(200, Math.max(50, Math.round(next / 10) * 10));
  }

  $effect(() =>
    setupTopbarPopoverListeners({
      source: 'header',
      getRoot: () => rootEl,
      isAnyOpen: () => scalePopoverOpen,
      closeAll: () => {
        scalePopoverOpen = false;
      },
    })
  );
</script>

<header class="header-bar" class:is-wide={layoutMode === 'wide'} bind:this={rootEl}>
  <div class="brand-group" class:compact-brand={layoutMode === 'wide'} title={isLocalEndpoint ? 'CodeMentor · 로컬 OpenAI 호환 모델' : 'CodeMentor'}>
    <span class="brand-square" aria-hidden="true"></span>
    <span class="brand-name">CodeMentor</span>
    {#if isLocalEndpoint}
      <span class="local-tag mono" title="로컬 OpenAI 호환 엔드포인트">LOCAL</span>
    {/if}
  </div>

  {#if layoutMode === 'wide'}
    <div class="header-inline-slot">
      {@render children?.()}
    </div>
    <nav class="header-actions" aria-label="창 및 패널 제어">
      <button
        type="button"
        class="hdr-btn scale-hdr-btn mono"
        class:is-active={contentScalePct !== 100 || scalePopoverOpen}
        aria-expanded={scalePopoverOpen}
        onclick={() => {
          const next = !scalePopoverOpen;
          scalePopoverOpen = next;
          if (next) broadcastTopbarPopoverOpen('header');
        }}
        title="본문 텍스트 크기 배율 (50% ~ 200%, 단축키 Ctrl + = / - / 0)"
      >
        본문 {contentScalePct}%
      </button>
      <button
        type="button"
        class="hdr-btn pin-btn"
        class:is-active={alwaysOnTop}
        onclick={onTogglePin}
        title="항상 위에 고정 (Always on Top)"
        aria-pressed={alwaysOnTop}
        aria-label={alwaysOnTop ? '항상 위에 고정 해제' : '항상 위에 고정'}
      >
        <svg width="13" height="13" viewBox="0 0 16 16" aria-hidden="true"><path d="M5 1h6l-1 4 3 3H9v5l-1 2-1-2V8H3l3-3z" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linejoin="round" /></svg>
      </button>
      <button
        type="button"
        class="hdr-btn dock-toggle-btn"
        class:is-active={!rightPanelCollapsed}
        class:is-busy-locked={rightPanelLocked}
        aria-disabled={rightPanelLocked}
        onclick={() => onToggleRightPanel?.()}
        title={rightPanelLocked
          ? '설정 또는 문서 저장 작업이 완료된 후 패널을 접을 수 있습니다'
          : rightPanelCollapsed
            ? '우측 도킹 패널 펼치기'
            : '우측 도킹 패널 접기'}
        aria-pressed={!rightPanelCollapsed}
        aria-label={rightPanelCollapsed ? '우측 도킹 패널 펼치기' : '우측 도킹 패널 접기'}
        data-testid="toggle-right-panel"
      >
        <svg width="14" height="14" viewBox="0 0 16 16" aria-hidden="true">
          <rect x="1.5" y="2.5" width="13" height="11" rx="1" fill="none" stroke="currentColor" stroke-width="1.3" />
          <line x1="10" y1="2.5" x2="10" y2="13.5" stroke="currentColor" stroke-width="1.3" />
          {#if !rightPanelCollapsed}
            <rect x="10.5" y="3" width="3.5" height="10" fill="currentColor" opacity="0.24" />
          {/if}
        </svg>
      </button>
    </nav>

    {#if scalePopoverOpen}
      <div class="header-scale-popover mono" role="dialog" aria-label="본문 텍스트 크기 배율">
        <div class="pop-head">
          <span>본문 크기 ({contentScalePct}%)</span>
          <div class="pop-head-actions">
            <button
              type="button"
              class="pop-close"
              disabled={contentScalePct === 100}
              onclick={() => onChangeContentScale?.(100)}
            >
              100%
            </button>
            <button type="button" class="pop-close" onclick={() => (scalePopoverOpen = false)}>닫기</button>
          </div>
        </div>
        <div class="scale-controls">
          <button
            type="button"
            class="scale-step-btn"
            disabled={contentScalePct <= 50}
            onclick={() => onChangeContentScale?.(clampScale(contentScalePct - 10))}
            aria-label="텍스트 배율 10% 축소"
          >
            -
          </button>
          <input
            type="range"
            min="50"
            max="200"
            step="10"
            value={contentScalePct}
            oninput={(ev) => onChangeContentScale?.(clampScale(Number((ev.currentTarget as HTMLInputElement).value)))}
            aria-label="본문 텍스트 크기 배율 슬라이더"
          />
          <button
            type="button"
            class="scale-step-btn"
            disabled={contentScalePct >= 200}
            onclick={() => onChangeContentScale?.(clampScale(contentScalePct + 10))}
            aria-label="텍스트 배율 10% 확대"
          >
            +
          </button>
        </div>
        <div class="scale-hint">상단 바·드로어 헤더는 고정되며 대화·미리보기·입력창 텍스트만 비례 조절됩니다.</div>
      </div>
    {/if}
  {:else}
    <nav class="header-actions" aria-label="도구 모음">
      <button
        type="button"
        class="hdr-btn"
        class:is-active={activeDrawer === 'files'}
        aria-pressed={activeDrawer === 'files'}
        disabled={!hasWorkspace}
        onclick={() => onToggleDrawer('files')}
        title="프로젝트 파일 트리 (원본 비수정 · Read-Only)"
      >
        파일
      </button>
      <button
        type="button"
        class="hdr-btn"
        class:is-active={activeDrawer === 'handoff'}
        aria-pressed={activeDrawer === 'handoff'}
        disabled={!hasWorkspace}
        onclick={() => onToggleDrawer('handoff')}
        title={handoffDirty
          ? `인계 문서 목록 및 작성 (${handoffCount}개 · 미저장 초안 있음)`
          : `인계 문서 목록 및 작성 (${handoffCount}개)`}
      >
        문서{#if handoffDirty}<span class="unsaved-dot" aria-label="미저장 초안 있음">•</span>{/if}
      </button>
      <button
        type="button"
        class="hdr-btn"
        class:is-active={activeDrawer === 'sessions'}
        aria-pressed={activeDrawer === 'sessions'}
        disabled={!hasWorkspace}
        onclick={() => onToggleDrawer('sessions')}
        title={`대화 세션 관리 (${sessionCount}개)`}
      >
        대화
      </button>
      <button
        type="button"
        class="hdr-btn"
        class:is-active={activeDrawer === 'settings'}
        aria-pressed={activeDrawer === 'settings'}
        onclick={() => onToggleDrawer('settings')}
        title="API 키 및 모델 설정"
        aria-label="설정 열기"
      >
        설정
      </button>
      <button
        type="button"
        class="hdr-btn pin-btn"
        class:is-active={alwaysOnTop}
        onclick={onTogglePin}
        title="항상 위에 고정 (Always on Top)"
        aria-pressed={alwaysOnTop}
        aria-label={alwaysOnTop ? '항상 위에 고정 해제' : '항상 위에 고정'}
      >
        <svg width="13" height="13" viewBox="0 0 16 16" aria-hidden="true"><path d="M5 1h6l-1 4 3 3H9v5l-1 2-1-2V8H3l3-3z" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linejoin="round" /></svg>
      </button>
    </nav>
  {/if}
</header>

<style>
  .header-bar {
    position: relative;
    z-index: 30;
    height: var(--topbar-h, 44px);
    min-height: var(--topbar-h, 44px);
    padding: 0 8px;
    background: var(--bg-surface);
    border-bottom: 1px solid var(--border-hairline);
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
    user-select: none;
  }

  .header-bar.is-wide {
    padding: 0 12px;
    gap: 10px;
  }

  .brand-group {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
    flex: 1;
  }

  .brand-group.compact-brand {
    flex: 0 0 auto;
  }

  .header-inline-slot {
    flex: 1 1 0;
    min-width: 0;
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .brand-square {
    width: 8px;
    height: 8px;
    flex-shrink: 0;
    background: var(--accent-primary);
  }

  .brand-name {
    font-size: 13px;
    font-weight: 700;
    letter-spacing: -0.01em;
    color: var(--ink-primary);
    flex-shrink: 0;
  }

  .local-tag {
    background: var(--accent-tint);
    color: var(--accent-primary);
    padding: 0 4px;
    font-weight: 600;
    font-size: 9.5px;
    border-radius: var(--radius-xs);
  }

  .header-actions {
    display: flex;
    align-items: center;
    gap: 3px;
    flex-shrink: 0;
  }

  .hdr-btn {
    height: 30px;
    padding: 0 5px;
    background: var(--bg-surface);
    border: 1px solid var(--border-hairline);
    font-size: 12px;
    font-weight: 500;
    color: var(--ink-secondary);
    display: inline-flex;
    align-items: center;
    gap: 4px;
    white-space: nowrap;
  }

  .hdr-btn.scale-hdr-btn {
    height: 28px;
    padding: 0 7px;
    font-size: 11px;
  }

  .hdr-btn:hover:not(:disabled) {
    border-color: var(--border-strong);
    color: var(--ink-primary);
    background: var(--bg-canvas);
  }

  .hdr-btn.is-active {
    background: var(--accent-tint);
    border-color: var(--accent-primary);
    color: var(--accent-primary);
    font-weight: 600;
  }

  .hdr-btn.pin-btn,
  .hdr-btn.dock-toggle-btn {
    width: 28px;
    height: 28px;
    padding: 0;
    justify-content: center;
    border-color: transparent;
  }

  .hdr-btn.dock-toggle-btn.is-active {
    border-color: var(--border-hairline);
  }

  .hdr-btn.is-busy-locked {
    opacity: 0.45;
    cursor: not-allowed;
  }

  .unsaved-dot {
    color: var(--accent-primary);
    font-weight: 700;
    line-height: 1;
  }

  .hdr-btn:focus-visible {
    outline: 2px solid var(--accent-primary);
    outline-offset: 1px;
  }

  .header-scale-popover {
    position: absolute;
    top: calc(100% + 2px);
    right: 12px;
    width: 290px;
    max-width: calc(100vw - 24px);
    z-index: 38;
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    box-shadow: var(--shadow-elevated);
    padding: 8px 10px;
    font-size: 11px;
  }

  .pop-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding-bottom: 5px;
    margin-bottom: 6px;
    border-bottom: 1px solid var(--border-hairline);
    font-weight: 700;
    color: var(--ink-primary);
  }

  .pop-head-actions {
    display: flex;
    gap: 4px;
  }

  .pop-close {
    height: 20px;
    padding: 0 6px;
    font-size: 10px;
    background: var(--bg-canvas);
    border: 1px solid var(--border-hairline);
    color: var(--ink-secondary);
  }

  .scale-controls {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .scale-controls input[type='range'] {
    flex: 1;
    min-width: 0;
    accent-color: var(--accent-primary);
  }

  .scale-step-btn {
    width: 24px;
    height: 22px;
    padding: 0;
    border: 1px solid var(--border-hairline);
    background: var(--bg-canvas);
    color: var(--ink-primary);
    font-weight: 700;
    font-size: 13px;
    flex-shrink: 0;
  }

  .scale-step-btn:hover:not(:disabled) {
    border-color: var(--accent-primary);
    color: var(--accent-primary);
  }

  .scale-hint {
    margin-top: 6px;
    font-size: 10px;
    color: var(--ink-secondary);
    line-height: 1.4;
  }

  @container chat-pane (max-width: 680px) {
    .header-bar.is-wide {
      padding: 0 8px;
      gap: 6px;
    }

    .header-inline-slot {
      gap: 4px;
    }

    .header-bar.is-wide .local-tag {
      display: none;
    }

    .hdr-btn.scale-hdr-btn {
      padding: 0 5px;
      font-size: 10.5px;
    }
  }

  @media (max-width: 380px) {
    .local-tag { display: none; }
  }
</style>
