<script lang="ts">
  import type { DrawerID } from '../lib/bridge.js';

  interface Props {
    activeDrawer: DrawerID;
    alwaysOnTop: boolean;
    hasWorkspace: boolean;
    handoffCount: number;
    sessionCount: number;
    isLocalEndpoint: boolean;
    onTogglePin: () => void;
    onToggleDrawer: (drawer: DrawerID) => void;
  }

  let {
    activeDrawer,
    alwaysOnTop,
    hasWorkspace,
    handoffCount,
    sessionCount,
    isLocalEndpoint,
    onTogglePin,
    onToggleDrawer,
  }: Props = $props();
</script>

<header class="header-bar">
  <div class="brand-group">
    <span class="brand-square" aria-hidden="true"></span>
    <span class="brand-name">CodeMentor</span>
    {#if isLocalEndpoint}
      <span class="local-tag mono" title="로컬 OpenAI 호환 엔드포인트">LOCAL</span>
    {/if}
  </div>

  <nav class="header-actions" aria-label="도구 모음">
    <button
      type="button"
      class="hdr-btn"
      class:is-active={alwaysOnTop}
      onclick={onTogglePin}
      title="항상 위에 고정 (Always on Top)"
      aria-pressed={alwaysOnTop}
    >
      Pin
    </button>
    <button
      type="button"
      class="hdr-btn"
      class:is-active={activeDrawer === 'files'}
      disabled={!hasWorkspace}
      onclick={() => onToggleDrawer('files')}
      title="프로젝트 파일 트리 (원본 비수정 · Read-Only)"
    >
      Files
    </button>
    <button
      type="button"
      class="hdr-btn"
      class:is-active={activeDrawer === 'handoff'}
      disabled={!hasWorkspace}
      onclick={() => onToggleDrawer('handoff')}
      title="Hand-off 문서 목록 및 작성"
    >
      Doc{#if handoffCount > 0}<span class="badge mono">{handoffCount}</span>{/if}
    </button>
    <button
      type="button"
      class="hdr-btn"
      class:is-active={activeDrawer === 'sessions'}
      disabled={!hasWorkspace}
      onclick={() => onToggleDrawer('sessions')}
      title={`대화 세션 관리 (${sessionCount}개)`}
    >
      Sessions
    </button>
    <button
      type="button"
      class="hdr-btn icon-only"
      class:is-active={activeDrawer === 'settings'}
      onclick={() => onToggleDrawer('settings')}
      title="API 키 및 모델 설정"
      aria-label="설정 열기"
    >
      ⚙
    </button>
  </nav>
</header>

<style>
  .header-bar {
    height: 44px;
    min-height: 44px;
    padding: 0 var(--space-3);
    background: var(--bg-surface);
    border-bottom: 1px solid var(--border-hairline);
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
    user-select: none;
  }

  .brand-group {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
    flex: 1;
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
    gap: 4px;
    flex-shrink: 0;
  }

  .hdr-btn {
    height: 26px;
    padding: 0 6px;
    background: var(--bg-surface);
    border: 1px solid var(--border-hairline);
    font-size: 11px;
    font-weight: 500;
    color: var(--ink-secondary);
    display: inline-flex;
    align-items: center;
    gap: 4px;
    white-space: nowrap;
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

  .hdr-btn.icon-only {
    padding: 0 7px;
    font-size: 13px;
  }

  .badge {
    background: var(--accent-primary);
    color: var(--ink-on-accent);
    font-size: 10px;
    padding: 0 4px;
    line-height: 1.4;
    border-radius: var(--radius-xs);
  }
</style>
