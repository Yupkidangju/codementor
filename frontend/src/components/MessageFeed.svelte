<script lang="ts">
  import {
    ChatRunState,
    type ChatMessage,
    type RecentRemoteEntry,
  } from '../../bindings/codementor/internal/session/models.js';
  import type { MediaStatusEvent } from '../../bindings/codementor/internal/app/index.js';
  import type { SearchCapabilities } from '../../bindings/codementor/internal/search/models.js';
  import type { SlotStatus } from '../../bindings/codementor/internal/secret/models.js';
  import type { SkillDraft } from '../../bindings/codementor/internal/skills/models.js';
  import type { ExportFormat } from '../lib/exportCapture.js';
  import type { BlockExportPayload, VisualZoomPayload } from '../lib/richRender.js';
  import type { LegacyMigrationWarning } from '../../bindings/codementor/internal/workspace/models.js';
  import MessageItem from './MessageItem.svelte';

  interface Props {
    isWide?: boolean;
    messages: ChatMessage[];
    streamingMessage: ChatMessage | null;
    runState: ChatRunState;
    runDetail: string;
    mediaStatus: MediaStatusEvent | null;
    errorBanner: string;
    vaultCorruptError?: string;
    legacyMigrationWarning?: LegacyMigrationWarning | null;
    legacyMigrationBusy?: boolean;
    hasActiveModel: boolean;
    hasWorkspace: boolean;
    recentWorkspaces: string[];
    recentRemoteRepos?: RecentRemoteEntry[];
    searchCaps?: SearchCapabilities[];
    searchStatuses?: SlotStatus[];
    skillDraftsByMsg?: Record<string, SkillDraft[]>;
    onSwitchSearchEngine?: (engineId: string) => void;
    onDismissError: () => void;
    onRetryLegacyMigration?: () => void;
    onDismissLegacyMigration?: () => void;
    onOpenGitSettings?: () => void;
    onOpenSearchSettings?: () => void;
    onOpenSettings: () => void;
    onSelectWorkspace: () => void;
    onOpenRecentWorkspace: (path: string) => void;
    onOpenRemoteModal?: () => void;
    onOpenRecentRemote?: (url: string, branch: string) => void;
    onDraftHandoff: (messageId: string) => void;
    onDraftSkillFromMessage?: (messageId: string) => void;
    onEditSkillDraft?: (draft: SkillDraft) => void;
    onApproveSkillDraft?: (draft: SkillDraft) => Promise<void>;
    onOpenHandoffDoc: (docId: string) => void;
    onZoomVisual?: (payload: VisualZoomPayload) => void;
    onSaveBrowserImage?: (dataUri: string, mimeType: string, suggestedName: string, captureId?: string) => void;
    onExportContent?: (format: ExportFormat, source: ParentNode, title: string) => void;
    onExportBlock?: (payload: BlockExportPayload) => void;
    browserCaptureEpoch?: number;
    browserCaptureRefreshTick?: number;
  }

  let {
    isWide = false,
    messages,
    streamingMessage,
    runState,
    runDetail,
    mediaStatus,
    errorBanner,
    vaultCorruptError = '',
    legacyMigrationWarning = null,
    legacyMigrationBusy = false,
    hasActiveModel,
    hasWorkspace,
    recentWorkspaces,
    recentRemoteRepos = [],
    searchCaps = [],
    searchStatuses = [],
    skillDraftsByMsg = {},
    onSwitchSearchEngine,
    onDismissError,
    onRetryLegacyMigration,
    onDismissLegacyMigration,
    onOpenGitSettings,
    onOpenSearchSettings,
    onOpenSettings,
    onSelectWorkspace,
    onOpenRecentWorkspace,
    onOpenRemoteModal,
    onOpenRecentRemote,
    onDraftHandoff,
    onDraftSkillFromMessage,
    onEditSkillDraft,
    onApproveSkillDraft,
    onOpenHandoffDoc,
    onZoomVisual,
    onSaveBrowserImage,
    onExportContent,
    onExportBlock,
    browserCaptureEpoch = 0,
    browserCaptureRefreshTick = 0,
  }: Props = $props();

  let feedEl: HTMLElement | undefined = $state();
  let userScrolledUp = $state(false);

  function draftsForMessage(m: ChatMessage): SkillDraft[] {
    const live = skillDraftsByMsg[m.messageId];
    if (live && live.length > 0) return live;
    return (m.skillDrafts ?? []) as SkillDraft[];
  }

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
    void streamingMessage?.searchReads?.length;
    void streamingMessage?.skillReads?.length;
    void streamingMessage?.browserReads?.length;
    void streamingMessage?.handoffActions?.length;
    void Object.keys(skillDraftsByMsg).length;
    if (!userScrolledUp && feedEl) {
      feedEl.scrollTop = feedEl.scrollHeight;
    }
  });
</script>

<section class="feed-wrap" class:is-wide={isWide}>
  {#if vaultCorruptError}
    <div class="vault-banner" role="alert">
      <span class="error-text">
        <strong>보관함 복호화 실패 (ERR_VAULT_UNREADABLE):</strong>
        {vaultCorruptError}
      </span>
      <button type="button" class="vault-cta" onclick={onOpenSettings}>
        설정에서 복구
      </button>
    </div>
  {/if}

  {#if errorBanner}
    <div class="error-banner" role="alert">
      <span class="error-text">{errorBanner}</span>
      <button type="button" class="err-close" onclick={onDismissError} aria-label="오류 닫기">×</button>
    </div>
  {/if}

  {#if legacyMigrationWarning}
    <div class="migration-banner" role="status" data-banner="legacy-migration">
      <div class="migration-copy">
        <div class="migration-title">
          구버전 원격 기록 일부 승계 미완료
          <span class="migration-counts mono">
            (남은 대화 {legacyMigrationWarning.remainingSessions}개 · 남은 인계 문서 {legacyMigrationWarning.remainingHandoffs}개)
          </span>
        </div>
        <div class="migration-detail">
          {#if legacyMigrationWarning.migratedSessions > 0 || legacyMigrationWarning.migratedHandoffs > 0}
            완료: 대화 {legacyMigrationWarning.migratedSessions}개 · 인계 문서 {legacyMigrationWarning.migratedHandoffs}개.
          {/if}
          {legacyMigrationWarning.retryHint}
        </div>
      </div>
      <div class="migration-actions">
        {#if onRetryLegacyMigration}
          <button
            type="button"
            class="vault-cta"
            disabled={legacyMigrationBusy || isBusy}
            onclick={onRetryLegacyMigration}
          >
            {legacyMigrationBusy ? '재시도 중...' : '승계 재시도'}
          </button>
        {/if}
        {#if onOpenGitSettings}
          <button type="button" class="vault-cta" onclick={onOpenGitSettings}>
            Git 설정
          </button>
        {/if}
        {#if onDismissLegacyMigration}
          <button
            type="button"
            class="warn-close"
            onclick={onDismissLegacyMigration}
            aria-label="승계 경고 닫기"
          >
            ×
          </button>
        {/if}
      </div>
    </div>
  {/if}

  <div class="feed-scroll" bind:this={feedEl} onscroll={handleScroll}>
    {#if messages.length === 0 && !streamingMessage}
      <div class="empty-state">
        <div class="empty-card">
          <h2>독립 제3자 코드·산출물 조언자</h2>
          <p class="empty-desc">
            지정한 로컬 폴더·원격 레포의 <strong>원본 코드와 데이터를 절대 수정하지 않고(원본 비수정)</strong> Read-Only 도구로 코드 리뷰·설계 검토·산출물 평가를 제공합니다.
            대화 중 Hand-off 문서를 요청하면 <code>_codementor_handoff/</code>에 자동 생성·갱신하며, 이전 대화는 <strong>대화</strong> 패널에서 관리합니다.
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
              <span class="step-label">로컬 폴더 또는 원격 레포 연결</span>
              <div class="step-ctas">
                <button type="button" class="step-cta" onclick={onSelectWorkspace}>
                  {hasWorkspace ? '로컬 변경' : '폴더 선택'}
                </button>
                {#if onOpenRemoteModal}
                  <button type="button" class="step-cta" onclick={onOpenRemoteModal}>
                    원격 레포
                  </button>
                {/if}
              </div>
            </div>
          </div>

          {#if !hasWorkspace && recentWorkspaces.length > 0}
            <div class="recent-box">
              <div class="recent-title">최근 사용한 로컬 폴더 (클릭하여 연결)</div>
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

          {#if !hasWorkspace && recentRemoteRepos.length > 0 && onOpenRecentRemote}
            <div class="recent-box">
              <div class="recent-title">최근 연 원격 레포 (GitHub / GitLab)</div>
              {#each recentRemoteRepos as rr (rr.url + '@' + rr.branch)}
                <button
                  type="button"
                  class="recent-item mono"
                  disabled={isBusy}
                  onclick={() => onOpenRecentRemote?.(rr.url, rr.branch)}
                  title={`${rr.url} (${rr.branch})`}
                >
                  [{rr.platform.toUpperCase()}] {rr.repoSlug}{rr.branch ? ` @${rr.branch}` : ''}
                </button>
              {/each}
            </div>
          {/if}
        </div>
      </div>
    {:else}
      {#each messages as m (m.messageId)}
        <MessageItem
          message={m}
          captureEpoch={browserCaptureEpoch}
          captureRefreshTick={browserCaptureRefreshTick}
          {hasWorkspace}
          {hasActiveModel}
          {searchCaps}
          {searchStatuses}
          skillDrafts={draftsForMessage(m)}
          {onSwitchSearchEngine}
          {onOpenSearchSettings}
          {onOpenSettings}
          {onDraftHandoff}
          {onDraftSkillFromMessage}
          {onEditSkillDraft}
          {onApproveSkillDraft}
          {onOpenHandoffDoc}
          {onZoomVisual}
          {onSaveBrowserImage}
          {onExportContent}
          {onExportBlock}
        />
      {/each}

      {#if streamingMessage}
        <MessageItem
          message={streamingMessage}
          captureEpoch={browserCaptureEpoch}
          captureRefreshTick={browserCaptureRefreshTick}
          isStreaming={streamingMessage.status !== 'error' && isBusy}
          {hasWorkspace}
          {hasActiveModel}
          {searchCaps}
          {searchStatuses}
          skillDrafts={skillDraftsByMsg[streamingMessage.messageId] ?? []}
          {onSwitchSearchEngine}
          {onOpenSearchSettings}
          {onOpenSettings}
          {onDraftHandoff}
          {onDraftSkillFromMessage}
          {onEditSkillDraft}
          {onApproveSkillDraft}
          {onOpenHandoffDoc}
          {onZoomVisual}
          {onSaveBrowserImage}
          {onExportContent}
          {onExportBlock}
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

  .vault-banner {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 8px var(--space-3);
    background: var(--status-warn-bg);
    color: var(--status-warn-ink);
    border-bottom: 1px solid #f0d7a8;
    font-size: 12px;
  }

  .vault-cta {
    height: 24px;
    padding: 0 8px;
    font-size: 11px;
    font-weight: 600;
    background: var(--bg-surface);
    border: 1px solid var(--status-warn-ink);
    color: var(--status-warn-ink);
    flex-shrink: 0;
  }

  .vault-cta:hover {
    background: var(--bg-subtle);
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

  .migration-banner {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 8px var(--space-3);
    background: var(--status-warn-bg);
    color: var(--status-warn-ink);
    border-bottom: 1px solid #f0d7a8;
    font-size: 11.5px;
    min-width: 0;
  }

  .migration-copy {
    display: flex;
    flex-direction: column;
    gap: 2px;
    min-width: 0;
  }

  .migration-title {
    font-weight: 700;
    word-break: break-word;
    overflow-wrap: anywhere;
  }

  .migration-counts {
    font-weight: 600;
    font-size: 10.5px;
  }

  .migration-detail {
    font-size: 11px;
    line-height: 1.4;
    word-break: break-word;
    overflow-wrap: anywhere;
  }

  .migration-actions {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px;
  }

  .warn-close {
    border: 0;
    background: transparent;
    color: var(--status-warn-ink);
    font-size: 15px;
    line-height: 1;
    padding: 0 4px;
    margin-left: auto;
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
    min-width: 0;
  }

  .step-ctas {
    display: flex;
    gap: 4px;
    flex-shrink: 0;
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

  .feed-wrap.is-wide .empty-state {
    padding: 28px 20px;
  }

  .feed-wrap.is-wide .empty-card {
    max-width: 720px;
    margin: 0 auto;
    padding: 18px 20px;
  }

  .feed-wrap.is-wide .scroll-down-btn {
    right: 20px;
    bottom: 16px;
  }
</style>
