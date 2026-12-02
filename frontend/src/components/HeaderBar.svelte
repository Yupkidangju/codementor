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
  <div class="brand-group" title={isLocalEndpoint ? 'CodeMentor · 로컬 OpenAI 호환 모델' : 'CodeMentor'}>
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
      title={`인계 문서 목록 및 작성 (${handoffCount}개)`}
    >
      문서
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
</header>

<style>
  .header-bar {
    height: 44px;
    min-height: 44px;
    padding: 0 8px;
    background: var(--bg-surface);
    border-bottom: 1px solid var(--border-hairline);
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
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

  .hdr-btn.pin-btn {
    width: 26px;
    padding: 0;
    justify-content: center;
    border-color: transparent;
  }

  .hdr-btn:focus-visible {
    outline: 2px solid var(--accent-primary);
    outline-offset: 1px;
  }

  @media (max-width: 380px) {
    .local-tag { display: none; }
  }
</style>
