<script lang="ts">
  import {
    ChatRunState,
    type ChatMessage,
  } from '../../bindings/codementor/internal/session/models.js';
  import type { MediaStatusEvent } from '../../bindings/codementor/internal/app/index.js';
  import type { VisualZoomPayload } from '../lib/richRender.js';
  import MessageItem from './MessageItem.svelte';

  interface Props {
    messages: ChatMessage[];
    streamingMessage: ChatMessage | null;
    runState: ChatRunState;
    runDetail: string;
    mediaStatus: MediaStatusEvent | null;
    errorBanner: string;
    hasActiveModel: boolean;
    hasWorkspace: boolean;
    recentWorkspaces: string[];
    onDismissError: () => void;
    onOpenSettings: () => void;
    onSelectWorkspace: () => void;
    onOpenRecentWorkspace: (path: string) => void;
    onDraftHandoff: (messageId: string) => void;
    onOpenHandoffDoc: (docId: string) => void;
    onZoomVisual?: (payload: VisualZoomPayload) => void;
  }

  let {
    messages,
    streamingMessage,
    runState,
    runDetail,
    mediaStatus,
    errorBanner,
    hasActiveModel,
    hasWorkspace,
    recentWorkspaces,
    onDismissError,
    onOpenSettings,
    onSelectWorkspace,
    onOpenRecentWorkspace,
    onDraftHandoff,
    onOpenHandoffDoc,
    onZoomVisual,
  }: Props = $props();

  let feedEl: HTMLElement | undefined = $state();
  let userScrolledUp = $state(false);

  let isBusy = $derived(
    runState !== ChatRunState.RunStateIdle && runState !== ChatRunState.RunStateError
  );

  function handleScroll() {
    if (!feedEl) return;
    const gap = feedEl.scrollHeight - feedEl.scrollTop - feedEl.clientHeight;
    userScrolledUp = gap > 48;
  }

  function scrollToBottom() {
    if (!feedEl) return;
    feedEl.scrollTop = feedEl.scrollHeight;
    userScrolledUp = false;
  }

  $effect(() => {
    void messages.length;
    void streamingMessage?.content;
    void streamingMessage?.thoughtContent;
    void streamingMessage?.toolReads?.length;
    void streamingMessage?.handoffActions?.length;
    if (!userScrolledUp && feedEl) {
      feedEl.scrollTop = feedEl.scrollHeight;
    }
  });
</script>

<section class="feed-wrap">
  {#if errorBanner}
    <div class="error-banner" role="alert">
      <span class="error-text">{errorBanner}</span>
      <button type="button" class="err-close" onclick={onDismissError} aria-label="오류 닫기">×</button>
    </div>
  {/if}

  <div class="feed-scroll" bind:this={feedEl} onscroll={handleScroll}>
    {#if messages.length === 0 && !streamingMessage}
      <div class="empty-state">
        <div class="empty-card">
          <h2>독립 제3자 코드·산출물 조언자</h2>
          <p class="empty-desc">
            지정한 로컬 폴더를 <strong>Read-Only</strong>로 읽고 코드 리뷰·설계 검토·산출물 평가를 제공합니다.
            대화 중 Hand-off 문서를 요청하면 <code>_codementor_handoff/</code>에 자동 생성·갱신하며, 이전 대화는 상단 <strong>Sessions</strong>에서 관리합니다.
          </p>

          <div class="setup-steps">
            <div class="step-row" class:done={hasActiveModel}>
              <span class="step-num mono">01</span>
              <span class="step-label">API 키 등록 및 동적 모델·추론 설정</span>
              <button type="button" class="step-cta" onclick={onOpenSettings}>
                {hasActiveModel ? '설정 확인' : 'Settings 열기'}
              </button>
            </div>
            <div class="step-row" class:done={hasWorkspace}>
              <span class="step-num mono">02</span>
              <span class="step-label">Read-Only 대상 폴더 지정</span>
              <button type="button" class="step-cta" onclick={onSelectWorkspace}>
                {hasWorkspace ? '폴더 변경' : '폴더 선택'}
              </button>
            </div>
          </div>

          {#if recentWorkspaces.length > 0}
            <div class="recent-box">
              <div class="recent-title mono">RECENT WORKSPACES</div>
              {#each recentWorkspaces as rp (rp)}
                <button
                  type="button"
                  class="recent-item mono"
                  disabled={isBusy}
                  onclick={() => onOpenRecentWorkspace(rp)}
                  title={rp}
                >
                  {rp}
                </button>
              {/each}
            </div>
          {/if}
        </div>
      </div>
    {:else}
      {#each messages as m (m.messageId)}
        <MessageItem message={m} {hasWorkspace} {onDraftHandoff} {onOpenHandoffDoc} {onZoomVisual} />
      {/each}

      {#if streamingMessage}
        <MessageItem
          message={streamingMessage}
          isStreaming={streamingMessage.status !== 'error' && isBusy}
          {hasWorkspace}
          {onDraftHandoff}
          {onOpenHandoffDoc}
          {onZoomVisual}
        />
      {/if}
    {/if}
  </div>

  {#if isBusy}
    <div class="run-status-bar mono" aria-live="polite">
      <span class="status-dot"></span>
      <span class="status-text">{runDetail || runState}</span>
      {#if mediaStatus && (runState === ChatRunState.RunStateUploadingMedia || runState === ChatRunState.RunStateWaitingMediaActive)}
        <span class="media-pct">{mediaStatus.progressPct}%</span>
      {/if}
    </div>
    {#if mediaStatus && runState === ChatRunState.RunStateUploadingMedia}
      <div class="media-progress-track">
        <div class="media-progress-fill" style={`width: ${mediaStatus.progressPct}%`}></div>
      </div>
    {/if}
  {/if}

  {#if userScrolledUp}
    <button type="button" class="scroll-down-btn" onclick={scrollToBottom}>
      아래로 이동 ↓
    </button>
  {/if}
</section>

<style>
  .feed-wrap {
    flex: 1;
    min-height: 0;
    position: relative;
    display: flex;
    flex-direction: column;
    background: var(--bg-canvas);
  }

  .error-banner {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 8px;
    padding: 8px var(--space-3);
    background: var(--status-err-bg);
    color: var(--status-err-ink);
    border-bottom: 1px solid #f5c2bf;
    font-size: 12px;
  }

  .error-text {
    word-break: break-word;
    flex: 1;
  }

  .err-close {
    border: 0;
    background: transparent;
    color: var(--status-err-ink);
    font-size: 15px;
    line-height: 1;
    padding: 0 4px;
  }

  .feed-scroll {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    overflow-x: hidden;
  }

  .empty-state {
    padding: var(--space-4) var(--space-3);
  }

  .empty-card {
    background: var(--bg-surface);
    border: 1px solid var(--border-hairline);
    padding: var(--space-3);
  }

  .empty-card h2 {
    margin: 0 0 6px;
    font-size: 13.5px;
    font-weight: 700;
  }

  .empty-desc {
    margin: 0 0 12px;
    font-size: 12px;
    color: var(--ink-secondary);
  }

  .empty-desc code {
    font-family: var(--font-mono);
    font-size: 11px;
    background: var(--bg-code);
    padding: 1px 4px;
  }

  .setup-steps {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .step-row {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 6px 8px;
    border: 1px solid var(--border-hairline);
    background: var(--bg-canvas);
  }

  .step-row.done {
    border-color: #b7dec4;
    background: var(--status-ro-bg);
  }

  .step-num {
    font-size: 11px;
    font-weight: 700;
    color: var(--accent-primary);
  }

  .step-label {
    flex: 1;
    font-size: 12px;
    font-weight: 500;
  }

  .step-cta {
    height: 24px;
    padding: 0 8px;
    font-size: 11px;
    background: var(--bg-surface);
    border: 1px solid var(--border-hairline);
    color: var(--ink-primary);
  }

  .step-cta:hover {
    border-color: var(--accent-primary);
    color: var(--accent-primary);
  }

  .recent-box {
    margin-top: 12px;
    padding-top: 10px;
    border-top: 1px solid var(--border-hairline);
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  .recent-title {
    font-size: 10.5px;
    font-weight: 700;
    color: var(--ink-muted);
    margin-bottom: 2px;
  }

  .recent-item {
    text-align: left;
    padding: 5px 8px;
    font-size: 11px;
    background: var(--bg-canvas);
    border: 1px solid var(--border-hairline);
    color: var(--ink-secondary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .recent-item:hover:not(:disabled) {
    border-color: var(--accent-primary);
    color: var(--accent-primary);
  }

  .run-status-bar {
    padding: 4px var(--space-3);
    background: var(--accent-tint);
    border-top: 1px solid var(--border-hairline);
    color: var(--accent-primary);
    font-size: 11px;
    display: flex;
    align-items: center;
    gap: 6px;
  }

  .status-dot {
    width: 6px;
    height: 6px;
    background: var(--accent-primary);
    flex-shrink: 0;
  }

  .status-text {
    flex: 1;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .media-pct {
    flex-shrink: 0;
    font-weight: 700;
  }

  .media-progress-track {
    height: 2px;
    width: 100%;
    background: var(--border-hairline);
  }

  .media-progress-fill {
    height: 100%;
    background: var(--accent-primary);
    transition: width 120ms linear;
  }

  .scroll-down-btn {
    position: absolute;
    right: 12px;
    bottom: 12px;
    padding: 4px 10px;
    font-size: 11px;
    font-weight: 600;
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    color: var(--accent-primary);
  }
</style>
