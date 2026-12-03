<script lang="ts">
  import { onDestroy, untrack } from 'svelte';
  import {
    ReasoningLevel,
    type ChatMessage,
  } from '../../bindings/codementor/internal/session/models.js';
  import type { SearchCapabilities } from '../../bindings/codementor/internal/search/models.js';
  import type { SlotStatus } from '../../bindings/codementor/internal/secret/models.js';
  import type { SkillDraft } from '../../bindings/codementor/internal/skills/models.js';
  import { bridge, extractErrorMessage } from '../lib/bridge.js';
  import {
    createCapturePreviewStore,
    summarizeBrowserReads,
    type CapturePreviewLike,
  } from '../lib/browserUi.js';
  import {
    copyMarkdownRaw,
    copyPlainTextPreservingTables,
    copyRichHTML,
  } from '../lib/clipboard.js';
  import type { ExportFormat } from '../lib/exportCapture.js';
  import { renderMarkdown } from '../lib/markdown.js';
  import { enhanceRichMarkdown, type BlockExportPayload, type VisualZoomPayload } from '../lib/richRender.js';
  import {
    calcCacheHitRatePct,
    formatBytes,
    formatTimeHHMM,
    formatTokenCount,
  } from '../lib/tokens.js';

  interface Props {
    message: ChatMessage;
    isStreaming?: boolean;
    hasWorkspace: boolean;
    hasActiveModel?: boolean;
    searchCaps?: SearchCapabilities[];
    searchStatuses?: SlotStatus[];
    skillDrafts?: SkillDraft[];
    onSwitchSearchEngine?: (engineId: string) => void;
    onOpenSearchSettings?: () => void;
    onOpenSettings?: () => void;
    onDraftHandoff: (messageId: string) => void;
    onDraftSkillFromMessage?: (messageId: string) => void;
    onEditSkillDraft?: (draft: SkillDraft) => void;
    onApproveSkillDraft?: (draft: SkillDraft) => Promise<void>;
    onOpenHandoffDoc: (docId: string) => void;
    onZoomVisual?: (payload: VisualZoomPayload) => void;
    onSaveBrowserImage?: (dataUri: string, mimeType: string, suggestedName: string, captureId?: string) => void;
    onExportContent?: (format: ExportFormat, source: ParentNode, title: string) => void;
    onExportBlock?: (payload: BlockExportPayload) => void;
    captureEpoch?: number;
    captureRefreshTick?: number;
  }

  let {
    message,
    isStreaming = false,
    hasWorkspace,
    hasActiveModel = false,
    searchCaps = [],
    searchStatuses = [],
    skillDrafts = [],
    onSwitchSearchEngine,
    onOpenSearchSettings,
    onOpenSettings,
    onDraftHandoff,
    onDraftSkillFromMessage,
    onEditSkillDraft,
    onApproveSkillDraft,
    onOpenHandoffDoc,
    onZoomVisual,
    onSaveBrowserImage,
    onExportContent,
    onExportBlock,
    captureEpoch = 0,
    captureRefreshTick = 0,
  }: Props = $props();

  let readsExpanded = $state(false);
  let searchExpanded = $state(false);
  let skillsExpanded = $state(false);
  let browserExpanded = $state(false);
  let capturePreviews = $state<Record<string, CapturePreviewLike>>({});
  let captureLoading = $state<Record<string, boolean>>({});
  let thoughtExpanded = $state(false);
  let expandedDraftPreview = $state<Record<number, boolean>>({});
  let savingDraftIdx = $state<number | null>(null);
  let savedDraftIdx = $state<Record<number, boolean>>({});
  let draftErrByIdx = $state<Record<number, string>>({});
  let mdBodyEl: HTMLDivElement | null = $state(null);
  let copyMenuOpen = $state(false);
  let saveMenuOpen = $state(false);
  let copied = $state(false);
  let copyTimer: ReturnType<typeof setTimeout> | null = null;

  $effect(() => {
    if (!copyMenuOpen && !saveMenuOpen) return;
    const onDocClick = () => {
      copyMenuOpen = false;
      saveMenuOpen = false;
    };
    const onEsc = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        copyMenuOpen = false;
        saveMenuOpen = false;
      }
    };
    document.addEventListener('click', onDocClick);
    window.addEventListener('keydown', onEsc);
    return () => {
      document.removeEventListener('click', onDocClick);
      window.removeEventListener('keydown', onEsc);
    };
  });

  async function approveDraft(idx: number, draft: SkillDraft) {
    if (!onApproveSkillDraft || savingDraftIdx !== null) return;
    savingDraftIdx = idx;
    draftErrByIdx = { ...draftErrByIdx, [idx]: '' };
    try {
      await onApproveSkillDraft(draft);
      savedDraftIdx = { ...savedDraftIdx, [idx]: true };
    } catch (err) {
      draftErrByIdx = { ...draftErrByIdx, [idx]: extractErrorMessage(err) };
    } finally {
      savingDraftIdx = null;
    }
  }

  function engineDisplayName(id: string): string {
    const found = searchCaps.find((c) => c.engineId === id);
    return found?.displayName || id || 'Search';
  }

  function truncateQuery(q: string, maxLen = 34): string {
    const clean = (q || '').trim();
    if (clean.length <= maxLen) return clean;
    return `${clean.slice(0, maxLen)}…`;
  }

  function isSafeWebURL(raw: string): boolean {
    return /^https?:\/\//i.test((raw || '').trim());
  }

  let searchReads = $derived(message.searchReads ?? []);
  let skillReads = $derived(message.skillReads ?? []);
  let browserReads = $derived(message.browserReads ?? []);
  let browserSummary = $derived(summarizeBrowserReads(browserReads));

  const previewStore = createCapturePreviewStore(
    (id) => bridge.browser.GetCapturePreview(id),
    (state) => {
      capturePreviews = state.previews;
      captureLoading = state.loading;
    }
  );
  onDestroy(() => {
    previewStore.dispose();
  });

  let lastAppliedEpoch = -1;
  let lastAppliedRefreshTick = -1;

  $effect(() => {
    const epoch = captureEpoch;
    const refreshTick = captureRefreshTick;
    const expanded = browserExpanded;
    const ids = browserReads.map((r) => (r.captureId || '').trim()).filter(Boolean);

    untrack(() => {
      if (lastAppliedEpoch !== epoch) {
        lastAppliedEpoch = epoch;
        lastAppliedRefreshTick = refreshTick;
        previewStore.invalidate();
        if (!expanded) return;
      } else if (!expanded) {
        const cur = previewStore.getState();
        if (Object.keys(cur.previews).length > 0 || Object.keys(cur.loading).length > 0) {
          previewStore.invalidate();
        }
        lastAppliedRefreshTick = refreshTick;
        return;
      }

      const forceRevalidate = lastAppliedRefreshTick !== refreshTick;
      lastAppliedRefreshTick = refreshTick;
      for (const capID of ids) {
        void previewStore.request(capID, forceRevalidate);
      }
    });
  });

  let quotaFailedEngines = $derived.by<string[]>(() => {
    const set = new Set<string>();
    for (const r of searchReads) {
      if (r.errorCode === 'ERR_SEARCH_QUOTA' && r.engineId) {
        set.add(r.engineId);
      }
    }
    return Array.from(set);
  });

  let alternativeEngines = $derived.by<SearchCapabilities[]>(() => {
    if (quotaFailedEngines.length === 0) return [];
    const failed = new Set(quotaFailedEngines);
    const configuredIds = new Set(
      searchStatuses
        .filter((s) => s.configured && s.slot.startsWith('search:'))
        .map((s) => s.slot.slice('search:'.length))
    );
    return searchCaps.filter((c) => configuredIds.has(c.engineId) && !failed.has(c.engineId));
  });

  async function copyMode(mode: 'rich' | 'plain' | 'raw') {
    copyMenuOpen = false;
    if (!message.content) return;
    try {
      if (mode === 'rich') {
        await copyRichHTML(mdBodyEl, message.content);
      } else if (mode === 'plain') {
        await copyPlainTextPreservingTables(mdBodyEl, message.content);
      } else {
        await copyMarkdownRaw(message.content);
      }
      copied = true;
      if (copyTimer) clearTimeout(copyTimer);
      copyTimer = setTimeout(() => {
        copied = false;
      }, 800);
    } catch {
      // Ignore transient clipboard rejection
    }
  }

  const finishReason = $derived((message as ChatMessage & { finishReason?: string }).finishReason ?? '');
  const isIncomplete = $derived(
    message.status === 'truncated' ||
      message.status === 'blocked' ||
      message.status === 'cancelled' ||
      message.status === 'error'
  );
</script>

<article class="msg-block" class:is-assistant={message.role === 'assistant'}>
  <header class="msg-head mono">
    <span class="msg-role">
      {#if message.role === 'user'}
        YOU
      {:else}
        MENTOR
        {#if message.modelId}
          <span class="msg-model">· {message.modelId}</span>
        {/if}
        {#if message.reasoningLevel && message.reasoningLevel !== ReasoningLevel.ReasoningDefault}
          <span class="msg-reasoning">· {message.reasoningLevel}</span>
        {/if}
        {#if message.promptProfileName && message.promptProfileId && message.promptProfileId !== 'builtin_default'}
          <span class="msg-profile" title="이 턴에 적용된 마스터 프롬프트 프로파일">· {message.promptProfileName}</span>
        {/if}
        {#if message.status === 'error'}
          <span class="msg-status is-error" title={message.errorMessage || ''}>· 오류 중단</span>
        {:else if message.status === 'cancelled'}
          <span class="msg-status">· 중단됨</span>
        {:else if message.status === 'truncated'}
          <span class="msg-status" title={finishReason}>· 출력 한도{finishReason ? ` (${finishReason})` : ''}</span>
        {:else if message.status === 'blocked'}
          <span class="msg-status is-error" title={finishReason}>· 차단됨{finishReason ? ` (${finishReason})` : ''}</span>
        {/if}
      {/if}
    </span>
    <span class="msg-time">{formatTimeHHMM(message.createdAt)}</span>
  </header>

  {#if message.role === 'user'}
    {#if message.attachments && message.attachments.length > 0}
      <div class="att-row">
        {#each message.attachments as att (att.relPath)}
          <span class="att-chip mono" title={`${att.mimeType} (${att.transport})`}>
            {att.relPath} · {formatBytes(att.sizeBytes)}
          </span>
        {/each}
      </div>
    {/if}
    <div class="user-text">{message.content}</div>
  {:else}
    {#if message.thoughtContent && message.thoughtContent.trim() !== ''}
      <div class="thought-box">
        <button
          type="button"
          class="thought-toggle mono"
          aria-expanded={thoughtExpanded}
          onclick={() => (thoughtExpanded = !thoughtExpanded)}
        >
          <span>
            {thoughtExpanded ? '▾' : '▸'} THINKING
            {#if message.usage?.thoughtTokens}
              · {formatTokenCount(message.usage.thoughtTokens)} tok
            {:else if isStreaming}
              · 추론 중...
            {/if}
          </span>
        </button>
        {#if thoughtExpanded}
          <div class="thought-body">{message.thoughtContent}</div>
        {/if}
      </div>
    {/if}

    {#if message.toolReads && message.toolReads.length > 0}
      <div class="reads-box">
        <button
          type="button"
          class="reads-toggle mono"
          onclick={() => (readsExpanded = !readsExpanded)}
        >
          <span>{readsExpanded ? '▾' : '▸'} READ · {message.toolReads.length} tool call{message.toolReads.length > 1 ? 's' : ''}</span>
        </button>
        {#if readsExpanded}
          <ul class="reads-list mono">
            {#each message.toolReads as rec, i (`${rec.toolName}-${rec.relPath}-${i}`)}
              <li>
                <span class="read-tool">{rec.toolName}</span>
                <span class="read-path">{rec.relPath}</span>
                {#if rec.lineRange}
                  <span class="read-range">{rec.lineRange}</span>
                {/if}
                <span class="read-bytes">{formatBytes(rec.bytesRead)}</span>
              </li>
            {/each}
          </ul>
        {/if}
      </div>
    {/if}

    {#if searchReads.length > 0}
      {@const firstSr = searchReads[0]}
      <div class="reads-box search-box">
        <button
          type="button"
          class="reads-toggle mono"
          aria-expanded={searchExpanded}
          onclick={() => (searchExpanded = !searchExpanded)}
        >
          <span class="search-summary">
            {searchExpanded ? '▾' : '▸'} SEARCH
            {#if searchReads.length === 1}
              · {engineDisplayName(firstSr.engineId)}
              {#if firstSr.fallbackFrom}
                ({engineDisplayName(firstSr.fallbackFrom)} 폴백)
              {/if}
              · "{truncateQuery(firstSr.queryOrUrl)}"
              {#if firstSr.errorCode}
                ({firstSr.errorCode})
              {:else}
                ({firstSr.resultCount}건)
              {/if}
            {:else}
              · {searchReads.length} web call{searchReads.length > 1 ? 's' : ''}
            {/if}
          </span>
        </button>
        {#if searchExpanded}
          <ul class="search-list">
            {#each searchReads as sr, idx (`${sr.toolName}-${sr.engineId}-${idx}`)}
              <li class="search-entry">
                <div class="search-entry-head mono">
                  <span class="read-tool">{sr.toolName}</span>
                  <span class="search-eng">{engineDisplayName(sr.engineId)}</span>
                  {#if sr.fallbackFrom}
                    <span class="search-fb">← {engineDisplayName(sr.fallbackFrom)} 한도 초과 자동 폴백</span>
                  {/if}
                  <span class="read-bytes">{formatBytes(sr.bytesReturned)} · {sr.durationMs}ms</span>
                </div>
                <div class="search-query mono">{sr.queryOrUrl}</div>
                {#if sr.errorCode}
                  <div class="search-err mono">{sr.errorCode}</div>
                {:else if sr.sources && sr.sources.length > 0}
                  <ul class="search-sources">
                    {#each sr.sources as src, sidx (`${src.url}-${sidx}`)}
                      <li>
                        {#if isSafeWebURL(src.url)}
                          <a href={src.url} target="_blank" rel="noopener noreferrer" class="src-link">
                            {src.title || src.url}
                          </a>
                        {:else}
                          <span class="src-title">{src.title || src.url}</span>
                        {/if}
                        {#if src.snippet}
                          <div class="src-snippet">{src.snippet}</div>
                        {/if}
                      </li>
                    {/each}
                  </ul>
                {/if}
              </li>
            {/each}
          </ul>
        {/if}
      </div>
    {/if}

    {#if skillReads.length > 0}
      {@const firstSk = skillReads[0]}
      <div class="reads-box">
        <button
          type="button"
          class="reads-toggle mono"
          aria-expanded={skillsExpanded}
          onclick={() => (skillsExpanded = !skillsExpanded)}
        >
          <span class="search-summary">
            {skillsExpanded ? '▾' : '▸'} SKILL
            {#if skillReads.length === 1}
              · {firstSk.skillName}
              {#if firstSk.relPath}
                ({firstSk.relPath})
              {:else}
                (Read-Only)
              {/if}
            {:else}
              · {skillReads.length} skill call{skillReads.length > 1 ? 's' : ''}
            {/if}
          </span>
        </button>
        {#if skillsExpanded}
          <ul class="reads-list mono">
            {#each skillReads as sr, sidx (`${sr.toolName}-${sr.skillName}-${sidx}`)}
              <li>
                <span class="read-tool">{sr.toolName}</span>
                <span class="read-path">
                  {sr.skillName}{sr.relPath ? `/${sr.relPath}` : ''}
                  {#if sr.errorCode}
                    <span class="search-err">({sr.errorCode})</span>
                  {/if}
                </span>
                <span class="read-bytes">{formatBytes(sr.bytesRead)} · {sr.durationMs}ms</span>
              </li>
            {/each}
          </ul>
        {/if}
      </div>
    {/if}

    {#if browserReads.length > 0}
      <div class="reads-box browser-box">
        <button
          type="button"
          class="reads-toggle mono"
          aria-expanded={browserExpanded}
          onclick={() => (browserExpanded = !browserExpanded)}
        >
          <span class="search-summary">
            {browserExpanded ? '▾' : '▸'} BROWSER · {browserSummary.count}건 ({browserSummary.modeLabel}{#if browserSummary.errCount > 0}
              {' '}· err {browserSummary.errCount}
            {/if}{#if browserSummary.failedCount > 0}
              {' '}· 차단 {browserSummary.failedCount}
            {/if})
          </span>
        </button>
        {#if browserExpanded}
          <ul class="search-list">
            {#each browserReads as br, bidx (`${br.toolName}-${br.captureId || br.url}-${bidx}`)}
              {@const preview = br.captureId ? capturePreviews[br.captureId] : null}
              <li class="search-entry">
                <div class="search-entry-head mono">
                  <span class="read-tool">{br.toolName}</span>
                  <span class="browser-mode-badge" class:local={br.mode === 'local_preview'}>
                    {br.mode === 'local_preview' ? 'LOCAL' : 'WEB'}
                  </span>
                  {#if br.action}
                    <span class="browser-act-tag">{br.action}</span>
                  {/if}
                  {#if br.viewport}
                    <span class="read-bytes">{br.viewport}</span>
                  {/if}
                  {#if (br.consoleErrs || 0) > 0}
                    <span class="search-err">console:{br.consoleErrs}</span>
                  {/if}
                  {#if (br.networkErrs || 0) > 0}
                    <span class="search-err">net:{br.networkErrs}</span>
                  {/if}
                  <span class="read-bytes">{formatBytes(br.bytesRead)} · {br.durationMs}ms</span>
                </div>
                {#if br.url}
                  <div class="search-query mono">{br.url}</div>
                {/if}
                {#if br.errorCode}
                  <div class="search-err mono">{br.errorCode}</div>
                {/if}
                {#if br.captureId}
                  <div class="browser-cap-box">
                    {#if captureLoading[br.captureId]}
                      <span class="browser-cap-muted mono">메모리 프리뷰 불러오는 중...</span>
                    {:else if preview && !preview.expired && preview.dataUri}
                      <button
                        type="button"
                        class="browser-thumb-btn"
                        onclick={() =>
                          onZoomVisual?.({
                            kind: 'image',
                            code: '',
                            imageDataUri: preview.dataUri,
                            imageMimeType: preview.mimeType || br.mimeType || 'image/png',
                            captureId: br.captureId,
                            imageExpired: false,
                            title: br.url || br.captureId || 'browser_screenshot',
                          })
                        }
                        title="클릭하여 원본 해상도 확대"
                      >
                        <img
                          class="browser-thumb-img"
                          src={preview.dataUri}
                          alt={`브라우저 캡처 (${br.viewport || ''})`}
                        />
                      </button>
                      <div class="browser-cap-actions mono">
                        <span class="browser-cap-meta">
                          {br.width || preview.width || 0}×{br.height || preview.height || 0}
                        </span>
                        <button
                          type="button"
                          class="ho-open-btn"
                          onclick={() =>
                            onZoomVisual?.({
                              kind: 'image',
                              code: '',
                              imageDataUri: preview.dataUri,
                              imageMimeType: preview.mimeType || br.mimeType || 'image/png',
                              captureId: br.captureId,
                              imageExpired: false,
                              title: br.url || br.captureId || 'browser_screenshot',
                            })
                          }
                        >
                          확대
                        </button>
                        {#if onSaveBrowserImage}
                          <button
                            type="button"
                            class="ho-open-btn"
                            onclick={() =>
                              onSaveBrowserImage?.(
                                preview.dataUri || '',
                                preview.mimeType || br.mimeType || 'image/png',
                                br.url || br.captureId || 'browser_screenshot',
                                br.captureId
                              )
                            }
                          >
                            이미지 저장
                          </button>
                        {/if}
                      </div>
                    {:else if preview}
                      <span class="browser-cap-muted mono">
                        만료된 캡처 (메타데이터만 보관 · {br.width || 0}×{br.height || 0})
                      </span>
                    {:else}
                      <span class="browser-cap-muted mono">메모리 프리뷰 확인 중...</span>
                    {/if}
                  </div>
                {/if}
              </li>
            {/each}
          </ul>
        {/if}
      </div>
    {/if}

    {#if !isStreaming && quotaFailedEngines.length > 0}
      <div class="quota-switch-bar" role="status">
        <span class="quota-msg mono">
          {quotaFailedEngines.map(engineDisplayName).join(', ')} 한도 초과(ERR_SEARCH_QUOTA)
        </span>
        <div class="quota-actions">
          {#if alternativeEngines.length > 0}
            <span class="quota-hint">다른 등록된 엔진으로 전환:</span>
            {#each alternativeEngines as alt (alt.engineId)}
              <button
                type="button"
                class="quota-switch-btn mono"
                onclick={() => onSwitchSearchEngine?.(alt.engineId)}
              >
                {alt.displayName}로 전환
              </button>
            {/each}
          {:else}
            <button
              type="button"
              class="quota-switch-btn"
              onclick={() => (onOpenSearchSettings ?? onOpenSettings)?.()}
            >
              설정 &gt; 검색 열기
            </button>
          {/if}
        </div>
      </div>
    {/if}

    {#if skillDrafts.length > 0}
      <div class="handoff-cards">
        {#each skillDrafts as sd, sidx (`${sd.name}-${sidx}`)}
          <div class="skill-draft-card">
            <div class="ho-main">
              <span class="ho-badge mono">SKILL DRAFT</span>
              <span class="ho-file mono" title={sd.name}>{sd.name || 'unnamed-skill'}</span>
              <span class="draft-valid mono" class:ok={sd.valid} class:warn={!sd.valid}>
                {sd.valid ? '✓ 규격 통과' : '⚠ 확인 필요'}
              </span>
            </div>
            {#if sd.description}
              <div class="draft-desc">{sd.description}</div>
            {/if}
            {#if expandedDraftPreview[sidx]}
              <pre class="draft-raw mono">{sd.rawMarkdown}</pre>
            {/if}
            {#if draftErrByIdx[sidx]}
              <div class="search-err mono">{draftErrByIdx[sidx]}</div>
            {/if}
            <div class="draft-actions">
              <button
                type="button"
                class="ho-open-btn"
                onclick={() => (expandedDraftPreview = { ...expandedDraftPreview, [sidx]: !expandedDraftPreview[sidx] })}
              >
                {expandedDraftPreview[sidx] ? '미리보기 접기' : '미리보기'}
              </button>
              <button type="button" class="ho-open-btn" onclick={() => onEditSkillDraft?.(sd)}>
                편집 후 저장
              </button>
              {#if savedDraftIdx[sidx]}
                <span class="draft-saved mono">✓ 저장 및 활성화됨</span>
              {:else}
                <button
                  type="button"
                  class="ho-open-btn primary"
                  disabled={!sd.valid || savingDraftIdx === sidx}
                  onclick={() => approveDraft(sidx, sd)}
                >
                  {savingDraftIdx === sidx ? '저장 중...' : '저장 후 켜기'}
                </button>
              {/if}
            </div>
          </div>
        {/each}
      </div>
    {/if}

    {#if message.handoffActions && message.handoffActions.length > 0}
      <div class="handoff-cards">
        {#each message.handoffActions as act, i (`${act.docId}-${i}`)}
          <div class="ho-card">
            <div class="ho-main">
              <span class="ho-badge mono">
                HAND-OFF {act.action === 'updated' ? 'UPDATED' : 'SAVED'}
              </span>
              <span class="ho-file mono" title={act.relPath}>{act.fileName}</span>
            </div>
            <button type="button" class="ho-open-btn" onclick={() => onOpenHandoffDoc(act.docId)}>
              열기
            </button>
          </div>
        {/each}
      </div>
    {/if}

    <div
      bind:this={mdBodyEl}
      class="md-body"
      data-selectable-content="true"
      use:enhanceRichMarkdown={{ contentKey: message.content, isStreaming, onZoom: onZoomVisual, onExportBlock }}
    >
      <!-- eslint-disable-next-line svelte/no-at-html-tags -->
      {@html renderMarkdown(message.content, { streaming: isStreaming })}
      {#if isStreaming}
        <span class="stream-cursor" aria-hidden="true"></span>
      {/if}
    </div>

    {#if !isStreaming}
      {#if message.status === 'error'}
        <div class="msg-error-note mono">{message.errorMessage || '오류로 중단되었습니다.'}</div>
      {:else if message.status === 'truncated'}
        <div class="msg-status-note is-warn">
          출력 한도에 도달해 응답이 잘렸습니다{#if finishReason} <span class="mono">({finishReason})</span>{/if}.
        </div>
      {:else if message.status === 'blocked'}
        <div class="msg-status-note is-blocked">
          안전/정책 제한으로 응답이 차단되었습니다{#if finishReason} <span class="mono">({finishReason})</span>{/if}.
        </div>
      {:else if message.status === 'cancelled' && !(message.content || '').includes('_[중단됨]_')}
        <div class="msg-status-note">응답 생성이 중단되었습니다.</div>
      {/if}
    {/if}

    {#if !isStreaming && message.content}
      <footer class="msg-actions">
        <div class="action-btns">
          <button
            type="button"
            class="act-btn {isIncomplete ? 'is-incomplete' : 'accent'}"
            disabled={!hasWorkspace}
            title={isIncomplete
              ? '미완료 응답입니다 — 초안 생성 시 상단에 경고 배너가 포함됩니다'
              : '이 응답으로 Hand-off 초안 생성'}
            onclick={() => onDraftHandoff(message.messageId)}
          >
            {isIncomplete ? 'Hand-off 초안 (미완료) ↗' : 'Hand-off 초안 ↗'}
          </button>
          <button
            type="button"
            class="act-btn"
            disabled={!hasWorkspace || !hasActiveModel}
            onclick={() => onDraftSkillFromMessage?.(message.messageId)}
            title="이 답변을 재사용 가능한 표준 SKILL.md 초안으로 변환"
          >
            스킬 초안 ↗
          </button>
          <div class="copy-menu-wrap">
            <button
              type="button"
              class="act-btn"
              aria-expanded={copyMenuOpen}
              onclick={(e) => {
                e.stopPropagation();
                saveMenuOpen = false;
                copyMenuOpen = !copyMenuOpen;
              }}
            >
              {copied ? '복사됨' : '복사 ▾'}
            </button>
            {#if copyMenuOpen}
              <div class="copy-menu" role="menu">
                <button type="button" role="menuitem" onclick={() => void copyMode('rich')}>
                  서식 복사 (Word·Notion)
                </button>
                <button type="button" role="menuitem" onclick={() => void copyMode('plain')}>
                  텍스트 복사 (표 정렬)
                </button>
                <button type="button" role="menuitem" onclick={() => void copyMode('raw')}>
                  Markdown 원문
                </button>
              </div>
            {/if}
          </div>
          {#if onExportContent}
            <div class="copy-menu-wrap">
              <button
                type="button"
                class="act-btn"
                aria-expanded={saveMenuOpen}
                onclick={(e) => {
                  e.stopPropagation();
                  copyMenuOpen = false;
                  saveMenuOpen = !saveMenuOpen;
                }}
              >
                저장 ▾
              </button>
              {#if saveMenuOpen}
                <div class="copy-menu" role="menu">
                  <button
                    type="button"
                    role="menuitem"
                    onclick={() => {
                      saveMenuOpen = false;
                      if (mdBodyEl) onExportContent('docx', mdBodyEl, message.content);
                    }}
                  >
                    Word 문서 (.docx)
                  </button>
                  <button
                    type="button"
                    role="menuitem"
                    onclick={() => {
                      saveMenuOpen = false;
                      if (mdBodyEl) onExportContent('pdf', mdBodyEl, message.content);
                    }}
                  >
                    PDF 문서 (.pdf)
                  </button>
                  <button
                    type="button"
                    role="menuitem"
                    onclick={() => {
                      saveMenuOpen = false;
                      if (mdBodyEl) onExportContent('png', mdBodyEl, message.content);
                    }}
                  >
                    PNG 이미지 (.png)
                  </button>
                  <button
                    type="button"
                    role="menuitem"
                    onclick={() => {
                      saveMenuOpen = false;
                      if (mdBodyEl) onExportContent('jpg', mdBodyEl, message.content);
                    }}
                  >
                    JPG 이미지 (.jpg)
                  </button>
                </div>
              {/if}
            </div>
          {/if}
        </div>
        {#if message.usage && (message.usage.inputTokens > 0 || message.usage.outputTokens > 0 || message.usage.totalTokens > 0)}
          {@const u = message.usage}
          {@const hitPct = calcCacheHitRatePct(u.inputTokens, u.cachedReadTokens)}
          <span
            class="usage-text mono"
            title={`입력 ${u.inputTokens.toLocaleString('en-US')} (캐시 히트 ${u.cachedReadTokens.toLocaleString('en-US')}, ${hitPct}%) · 출력 ${u.outputTokens.toLocaleString('en-US')} (추론 ${u.thoughtTokens.toLocaleString('en-US')}) · 컨텍스트 ${u.contextTokens.toLocaleString('en-US')}`}
          >
            IN {formatTokenCount(u.inputTokens)}{hitPct > 0 ? `(${hitPct}%)` : ''} · OUT {formatTokenCount(u.outputTokens)}{u.thoughtTokens > 0 ? `(${formatTokenCount(u.thoughtTokens)})` : ''}
          </span>
        {/if}
      </footer>
    {/if}
  {/if}
</article>

<style>
  .msg-block {
    padding: 12px var(--space-3);
    border-bottom: 1px solid var(--border-hairline);
    background: var(--bg-canvas);
  }

  .msg-block.is-assistant {
    background: var(--bg-surface);
  }

  .msg-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    margin-bottom: 6px;
    font-size: 11px;
    color: var(--ink-secondary);
  }

  .msg-role {
    font-weight: 700;
    color: var(--ink-primary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .msg-model {
    font-weight: 400;
    color: var(--ink-muted);
  }

  .msg-reasoning {
    font-weight: 500;
    color: var(--accent-primary);
  }

  .msg-profile {
    font-weight: 500;
    color: var(--status-ro-ink);
  }

  .msg-status {
    font-weight: 500;
    color: var(--status-warn-ink);
  }

  .msg-status.is-error {
    color: var(--status-err-ink);
  }

  .msg-error-note {
    margin-top: 8px;
    padding: 5px 8px;
    font-size: 11px;
    color: var(--status-err-ink);
    background: var(--status-err-bg);
    border: 1px solid var(--border-hairline);
    border-left: 2px solid var(--status-err-ink);
    word-break: break-word;
  }

  .msg-status-note {
    margin-top: 8px;
    padding: 5px 8px;
    font-size: 11px;
    color: var(--ink-secondary);
    background: var(--bg-surface);
    border: 1px solid var(--border-hairline);
    border-left: 2px solid var(--ink-muted);
    word-break: break-word;
  }

  .msg-status-note.is-warn {
    color: var(--status-warn-ink);
    border-left-color: var(--status-warn-ink);
  }

  .msg-status-note.is-blocked {
    color: var(--status-err-ink);
    background: var(--status-err-bg);
    border-left-color: var(--status-err-ink);
  }

  .act-btn.is-incomplete {
    color: var(--status-warn-ink);
    border-color: var(--status-warn-ink);
  }

  .msg-time {
    flex-shrink: 0;
    color: var(--ink-muted);
  }

  .att-row {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
    margin-bottom: 6px;
  }

  .att-chip {
    font-size: 11px;
    padding: 2px 6px;
    background: var(--bg-surface);
    border: 1px solid var(--border-hairline);
    color: var(--ink-secondary);
    border-radius: var(--radius-xs);
  }

  .user-text {
    white-space: pre-wrap;
    word-break: break-word;
    color: var(--ink-primary);
    font-size: calc(var(--text-base) * var(--content-scale, 1));
    line-height: var(--lh-body);
  }

  .thought-box {
    margin-bottom: 8px;
    border: 1px solid var(--border-hairline);
    background: var(--bg-canvas);
  }

  .thought-toggle {
    width: 100%;
    padding: 4px 8px;
    border: 0;
    background: transparent;
    text-align: left;
    font-size: 11px;
    color: var(--ink-secondary);
  }

  .thought-toggle:hover {
    color: var(--ink-primary);
    background: var(--bg-subtle);
  }

  .thought-body {
    padding: 6px 8px;
    border-top: 1px solid var(--border-hairline);
    font-size: calc(12px * var(--content-scale, 1));
    line-height: 1.5;
    color: var(--ink-secondary);
    white-space: pre-wrap;
    word-break: break-word;
    max-height: 240px;
    overflow-y: auto;
  }

  .reads-box {
    margin-bottom: 8px;
    border: 1px solid var(--border-hairline);
    background: var(--bg-canvas);
  }

  .reads-toggle {
    width: 100%;
    padding: 4px 8px;
    border: 0;
    background: transparent;
    text-align: left;
    font-size: 11px;
    color: var(--ink-secondary);
  }

  .reads-toggle:hover {
    color: var(--ink-primary);
    background: var(--bg-subtle);
  }

  .reads-list {
    margin: 0;
    padding: 4px 8px 6px;
    list-style: none;
    border-top: 1px solid var(--border-hairline);
    display: flex;
    flex-direction: column;
    gap: 2px;
    font-size: 11px;
  }

  .reads-list li {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
  }

  .read-tool {
    color: var(--accent-primary);
    font-weight: 600;
    flex-shrink: 0;
  }

  .read-path {
    color: var(--ink-primary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    flex: 1;
  }

  .read-range,
  .read-bytes {
    color: var(--ink-muted);
    flex-shrink: 0;
  }

  .handoff-cards {
    display: flex;
    flex-direction: column;
    gap: 5px;
    margin-bottom: 8px;
  }

  .ho-card {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 5px 8px;
    background: var(--status-ro-bg);
    border: 1px solid #b7dec4;
    border-radius: var(--radius-xs);
  }

  .ho-main {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
    flex: 1;
  }

  .ho-badge {
    font-size: 10px;
    font-weight: 700;
    color: var(--status-ro-ink);
    flex-shrink: 0;
  }

  .ho-file {
    font-size: 11px;
    color: var(--ink-primary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .ho-open-btn {
    height: 22px;
    padding: 0 8px;
    font-size: 11px;
    font-weight: 600;
    background: var(--bg-surface);
    border: 1px solid #8fc5a3;
    color: var(--status-ro-ink);
    flex-shrink: 0;
  }

  .ho-open-btn:hover {
    background: var(--status-ro-ink);
    color: var(--ink-on-accent);
  }

  .stream-cursor {
    display: inline-block;
    width: 2px;
    height: 12px;
    background: var(--accent-primary);
    vertical-align: text-bottom;
    margin-left: 2px;
  }

  .msg-actions {
    margin-top: 10px;
    padding-top: 8px;
    border-top: 1px solid var(--border-hairline);
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
  }

  .action-btns {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 5px;
  }

  .act-btn {
    height: 24px;
    padding: 0 8px;
    font-size: 11px;
    background: var(--bg-surface);
    border: 1px solid var(--border-hairline);
    color: var(--ink-secondary);
  }

  .act-btn:hover:not(:disabled) {
    border-color: var(--border-strong);
    color: var(--ink-primary);
  }

  .act-btn.accent {
    color: var(--accent-primary);
    border-color: var(--accent-primary);
    background: var(--accent-tint);
    font-weight: 600;
  }

  .act-btn.accent:hover:not(:disabled) {
    background: var(--accent-primary);
    color: var(--ink-on-accent);
  }

  .copy-menu-wrap {
    position: relative;
  }

  .copy-menu {
    position: absolute;
    bottom: calc(100% + 4px);
    left: 0;
    z-index: 20;
    min-width: 158px;
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    box-shadow: var(--shadow-elevated);
    display: flex;
    flex-direction: column;
  }

  .copy-menu button {
    border: 0;
    border-bottom: 1px solid var(--border-hairline);
    background: transparent;
    padding: 5px 8px;
    text-align: left;
    font-size: 11px;
    color: var(--ink-primary);
    white-space: nowrap;
  }

  .copy-menu button:last-child {
    border-bottom: 0;
  }

  .copy-menu button:hover {
    background: var(--accent-tint);
    color: var(--accent-primary);
  }

  .usage-text {
    font-size: 10.5px;
    color: var(--ink-muted);
  }

  .search-summary {
    display: block;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .search-list {
    margin: 0;
    padding: 6px 8px;
    list-style: none;
    border-top: 1px solid var(--border-hairline);
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .search-entry {
    display: flex;
    flex-direction: column;
    gap: 3px;
    min-width: 0;
  }

  .search-entry-head {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px;
    font-size: 10.5px;
  }

  .search-eng {
    font-weight: 600;
    color: var(--ink-primary);
  }

  .search-fb {
    color: var(--status-warn-ink);
    font-size: 10px;
  }

  .search-query {
    font-size: 11px;
    color: var(--ink-secondary);
    word-break: break-word;
  }

  .search-err {
    font-size: 10.5px;
    color: var(--status-err-ink);
  }

  .search-sources {
    margin: 2px 0 0;
    padding-left: 14px;
    display: flex;
    flex-direction: column;
    gap: 4px;
    font-size: 11.5px;
  }

  .src-link {
    color: var(--accent-primary);
    text-decoration: underline;
    word-break: break-word;
  }

  .src-title {
    color: var(--ink-primary);
    font-weight: 600;
    word-break: break-word;
  }

  .src-snippet {
    color: var(--ink-secondary);
    font-size: 11px;
    line-height: 1.4;
    word-break: break-word;
  }

  .quota-switch-bar {
    margin-bottom: 8px;
    padding: 6px 8px;
    background: var(--status-warn-bg);
    border: 1px solid #f0d7a8;
    display: flex;
    flex-direction: column;
    gap: 5px;
    font-size: 11px;
  }

  .quota-msg {
    color: var(--status-warn-ink);
    font-weight: 700;
  }

  .quota-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 5px;
  }

  .quota-hint {
    color: var(--ink-secondary);
  }

  .quota-switch-btn {
    height: 22px;
    padding: 0 7px;
    font-size: 10.5px;
    font-weight: 600;
    background: var(--bg-surface);
    border: 1px solid var(--status-warn-ink);
    color: var(--status-warn-ink);
  }

  .quota-switch-btn:hover {
    background: var(--accent-primary);
    border-color: var(--accent-primary);
    color: var(--ink-on-accent);
  }

  .skill-draft-card {
    display: flex;
    flex-direction: column;
    gap: 5px;
    padding: 6px 8px;
    background: var(--bg-canvas);
    border: 1px solid var(--accent-primary);
    border-radius: var(--radius-xs);
  }

  .draft-valid {
    font-size: 9.5px;
    font-weight: 700;
    padding: 0 4px;
    flex-shrink: 0;
  }

  .draft-valid.ok {
    background: var(--status-ro-bg);
    color: var(--status-ro-ink);
  }

  .draft-valid.warn {
    background: var(--status-warn-bg);
    color: var(--status-warn-ink);
  }

  .draft-desc {
    font-size: 11px;
    color: var(--ink-secondary);
    line-height: 1.4;
    word-break: break-word;
  }

  .draft-raw {
    margin: 0;
    padding: 6px;
    max-height: 160px;
    overflow: auto;
    font-size: 10.5px;
    background: var(--bg-surface);
    border: 1px solid var(--border-hairline);
    white-space: pre-wrap;
    word-break: break-word;
  }

  .draft-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 5px;
  }

  .ho-open-btn.primary {
    background: var(--accent-primary);
    border-color: var(--accent-primary);
    color: var(--ink-on-accent);
  }

  .draft-saved {
    font-size: 10.5px;
    font-weight: 700;
    color: var(--status-ro-ink);
  }

  .browser-mode-badge {
    padding: 0 4px;
    font-size: 9.5px;
    font-weight: 700;
    background: var(--accent-tint);
    color: var(--accent-primary);
    border: 1px solid var(--border-hairline);
  }

  .browser-mode-badge.local {
    background: var(--status-warn-bg);
    color: var(--status-warn-ink);
    border-color: #f0d7a8;
  }

  .browser-act-tag {
    color: var(--ink-secondary);
    font-size: 10px;
  }

  .browser-cap-box {
    margin-top: 4px;
    padding: 5px 6px;
    background: var(--bg-surface);
    border: 1px solid var(--border-hairline);
    display: flex;
    flex-direction: column;
    gap: 5px;
  }

  .browser-thumb-btn {
    display: block;
    width: 100%;
    padding: 0;
    border: 1px solid var(--border-hairline);
    background: var(--bg-canvas);
    overflow: hidden;
    text-align: center;
  }

  .browser-thumb-btn:hover {
    border-color: var(--accent-primary);
  }

  .browser-thumb-img {
    display: block;
    max-width: 100%;
    max-height: 150px;
    margin: 0 auto;
    object-fit: contain;
  }

  .browser-cap-actions {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 5px;
    font-size: 10px;
  }

  .browser-cap-meta {
    color: var(--ink-muted);
    margin-right: auto;
  }

  .browser-cap-muted {
    font-size: 10px;
    color: var(--ink-muted);
  }

  :global(.is-wide-canvas) .msg-block {
    padding: 14px 20px;
  }

  :global(.is-wide-canvas) .user-text,
  :global(.is-wide-canvas) .thought-box,
  :global(.is-wide-canvas) .reads-box,
  :global(.is-wide-canvas) .handoff-cards,
  :global(.is-wide-canvas) .quota-switch-bar,
  :global(.is-wide-canvas) .msg-status-note,
  :global(.is-wide-canvas) .msg-error-note {
    max-width: var(--prose-max-width);
  }
</style>
