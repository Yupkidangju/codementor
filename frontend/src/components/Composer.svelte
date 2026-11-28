<script lang="ts">
  import {
    AttachmentKind,
    ChatRunState,
    IngestTransport,
    type AttachmentInput,
  } from '../../bindings/codementor/internal/session/models.js';
  import type { FileEntry } from '../../bindings/codementor/internal/workspace/models.js';
  import type { BudgetCheckResult } from '../../bindings/codementor/internal/llm/multimodal/models.js';
  import { bridge } from '../lib/bridge.js';
  import { estimateTextTokens, formatBytes, formatTokenCount } from '../lib/tokens.js';

  interface Props {
    runState: ChatRunState;
    hasWorkspace: boolean;
    hasActiveModel: boolean;
    attachedPaths: string[];
    plannedAttachments: AttachmentInput[];
    budget: BudgetCheckResult;
    attachmentError: string;
    activeRemoteCount: number;
    onAddAttachment: (relPath: string) => void;
    onRemoveAttachment: (relPath: string) => void;
    onOpenFilesDrawer: () => void;
    onNewSession: () => void;
    onCleanupRemoteFiles: () => void;
    onSend: (prompt: string, allowHandoffWrite: boolean) => void;
    onCancel: () => void;
  }

  let {
    runState,
    hasWorkspace,
    hasActiveModel,
    attachedPaths,
    plannedAttachments,
    budget,
    attachmentError,
    activeRemoteCount,
    onAddAttachment,
    onRemoveAttachment,
    onOpenFilesDrawer,
    onNewSession,
    onCleanupRemoteFiles,
    onSend,
    onCancel,
  }: Props = $props();

  let prompt = $state('');
  let allowHandoffWrite = $state(false);
  let textareaEl: HTMLTextAreaElement | undefined = $state();

  // '@file' inline autocomplete state
  let mentionOpen = $state(false);
  let mentionQuery = $state('');
  let mentionStartIdx = $state(-1);
  let mentionItems = $state<FileEntry[]>([]);
  let mentionIdx = $state(0);

  let isIdle = $derived(
    runState === ChatRunState.RunStateIdle || runState === ChatRunState.RunStateError
  );
  let isCancelling = $derived(runState === ChatRunState.RunStateCancelling);
  let isRunning = $derived(!isIdle);

  $effect(() => {
    if (!hasWorkspace) {
      allowHandoffWrite = false;
    }
  });

  let draftPromptTokens = $derived(estimateTextTokens(prompt));
  let totalProjectedTokens = $derived(budget.estimatedPromptTokens + draftPromptTokens);
  let projectedRatio = $derived(
    budget.usableInputBudget > 0 ? totalProjectedTokens / budget.usableInputBudget : 0
  );
  let isWarn = $derived(projectedRatio >= 0.75 || budget.isBudgetWarn);
  let isBlocked = $derived(projectedRatio > 0.95 || budget.isBudgetBlocked);
  let hasAttachmentError = $derived(attachmentError.trim() !== '');

  let canSend = $derived(
    isIdle &&
      hasWorkspace &&
      hasActiveModel &&
      !hasAttachmentError &&
      !isBlocked &&
      (prompt.trim() !== '' || attachedPaths.length > 0)
  );

  function transportLabel(t: IngestTransport, k: AttachmentKind): string {
    if (t === IngestTransport.TransportGeminiFilesAPI) return 'FILES API';
    if (t === IngestTransport.TransportOfficeExtractedText) return 'OFFICE';
    if (k === AttachmentKind.KindImage) return 'IMG';
    if (k === AttachmentKind.KindPDF) return 'PDF';
    return 'TEXT';
  }

  function resizeTextarea() {
    if (!textareaEl) return;
    textareaEl.style.height = 'auto';
    const clamped = Math.min(120, Math.max(40, textareaEl.scrollHeight));
    textareaEl.style.height = `${clamped}px`;
  }

  async function refreshMentionMatches(q: string) {
    if (!hasWorkspace) {
      mentionItems = [];
      return;
    }
    try {
      const list = await bridge.workspace.SearchFiles(q);
      mentionItems = (list ?? []).slice(0, 6);
      mentionIdx = 0;
    } catch {
      mentionItems = [];
    }
  }

  function handleInput() {
    resizeTextarea();
    if (!textareaEl || !hasWorkspace) {
      mentionOpen = false;
      return;
    }
    const pos = textareaEl.selectionStart ?? prompt.length;
    const before = prompt.slice(0, pos);
    const match = before.match(/(?:^|\s)@([^\s@]*)$/);
    if (match) {
      mentionOpen = true;
      mentionQuery = match[1];
      mentionStartIdx = pos - match[1].length - 1;
      void refreshMentionMatches(mentionQuery);
    } else {
      mentionOpen = false;
    }
  }

  function pickMention(entry: FileEntry) {
    if (!textareaEl) return;
    const pos = textareaEl.selectionStart ?? prompt.length;
    const before = prompt.slice(0, mentionStartIdx);
    const after = prompt.slice(pos);
    const inserted = `@${entry.relPath} `;
    prompt = before + inserted + after;
    mentionOpen = false;
    onAddAttachment(entry.relPath);
    requestAnimationFrame(() => {
      resizeTextarea();
      textareaEl?.focus();
    });
  }

  function triggerMentionButton() {
    if (!hasWorkspace || isRunning) return;
    if (prompt.length > 0 && !/\s$/.test(prompt)) {
      prompt += ' @';
    } else {
      prompt += '@';
    }
    mentionOpen = true;
    mentionStartIdx = prompt.length - 1;
    void refreshMentionMatches('');
    requestAnimationFrame(() => {
      resizeTextarea();
      textareaEl?.focus();
    });
  }

  function submitCurrent() {
    if (!canSend) return;
    const text = prompt;
    const handoffWrite = allowHandoffWrite;
    prompt = '';
    allowHandoffWrite = false;
    mentionOpen = false;
    requestAnimationFrame(resizeTextarea);
    onSend(text, handoffWrite);
  }

  function handleKeyDown(ev: KeyboardEvent) {
    if (mentionOpen && mentionItems.length > 0) {
      if (ev.key === 'ArrowDown') {
        ev.preventDefault();
        mentionIdx = (mentionIdx + 1) % mentionItems.length;
        return;
      }
      if (ev.key === 'ArrowUp') {
        ev.preventDefault();
        mentionIdx = (mentionIdx - 1 + mentionItems.length) % mentionItems.length;
        return;
      }
      if (ev.key === 'Enter' || ev.key === 'Tab') {
        ev.preventDefault();
        pickMention(mentionItems[mentionIdx]);
        return;
      }
      if (ev.key === 'Escape') {
        ev.preventDefault();
        mentionOpen = false;
        return;
      }
    }

    if (ev.key === 'Enter' && !ev.shiftKey) {
      ev.preventDefault();
      submitCurrent();
    }
  }
</script>

<section class="composer">
  {#if mentionOpen && mentionItems.length > 0}
    <div class="mention-popover" role="listbox" aria-label="파일 자동완성">
      {#each mentionItems as item, idx (item.relPath)}
        <button
          type="button"
          role="option"
          aria-selected={idx === mentionIdx}
          class="mention-item mono"
          class:selected={idx === mentionIdx}
          onclick={() => pickMention(item)}
        >
          <span class="m-path">{item.relPath}</span>
          <span class="m-meta">{formatBytes(item.sizeBytes)}</span>
        </button>
      {/each}
    </div>
  {/if}

  {#if attachedPaths.length > 0}
    <div class="chips-row">
      {#each attachedPaths as rp (rp)}
        {@const meta = plannedAttachments.find((a) => a.relPath === rp)}
        <span class="file-chip mono">
          {#if meta}
            <span class="chip-tag">{transportLabel(meta.transport, meta.kind)}</span>
          {/if}
          <span class="chip-name" title={rp}>{rp}</span>
          {#if meta}
            <span class="chip-size">{formatBytes(meta.sizeBytes)}</span>
          {/if}
          <button
            type="button"
            class="chip-rm"
            disabled={isRunning}
            onclick={() => onRemoveAttachment(rp)}
            aria-label={`${rp} 첨부 제거`}
          >
            ×
          </button>
        </span>
      {/each}
    </div>
  {/if}

  {#if hasAttachmentError}
    <div class="budget-block-msg" data-attachment-error="true" role="alert">
      {attachmentError}
    </div>
  {:else if isBlocked}
    <div class="budget-block-msg" role="alert">
      예상 프롬프트 토큰이 모델 가용 예산의 95%를 초과했습니다. 첨부 파일을 줄이거나 새 대화를 시작하세요.
    </div>
  {/if}

  <div class="meta-bar">
    <div class="meta-left">
      <button
        type="button"
        class="meta-btn"
        disabled={!hasWorkspace || isRunning}
        onclick={triggerMentionButton}
      >
        @ 파일
      </button>
      <button
        type="button"
        class="meta-btn"
        disabled={!hasWorkspace || isRunning}
        onclick={onOpenFilesDrawer}
      >
        📎 미디어
      </button>
      <button
        type="button"
        class="meta-btn"
        class:active={allowHandoffWrite}
        data-handoff-write-toggle="true"
        aria-pressed={allowHandoffWrite}
        disabled={!hasWorkspace || isRunning}
        onclick={() => (allowHandoffWrite = !allowHandoffWrite)}
        title="이번 턴에 한해 _codementor_handoff/ 문서 작성·수정 도구를 명시적으로 허용 (전송 후 자동 해제)"
      >
        Hand-off 쓰기
      </button>
      {#if activeRemoteCount > 0}
        <button
          type="button"
          class="meta-btn"
          disabled={isRunning}
          onclick={onCleanupRemoteFiles}
          title="Gemini Files API 임시 업로드 파일 즉시 삭제"
        >
          원격정리({activeRemoteCount})
        </button>
      {/if}
    </div>

    <div class="meta-right">
      <span
        class="tok-meter mono"
        class:warn={isWarn && !isBlocked}
        class:blocked={isBlocked}
        title={budget.isApiSpecMissing ? 'API 토큰 스펙 미제공 — 기본 안전 예산 32,000 tok 기준' : '가용 입력 예산 대비 추정 토큰'}
      >
        {formatTokenCount(totalProjectedTokens)} / {formatTokenCount(budget.usableInputBudget)}
      </span>
      <button type="button" class="meta-btn" disabled={isRunning} onclick={onNewSession}>
        새 대화
      </button>
    </div>
  </div>

  <div class="input-row">
    <textarea
      bind:this={textareaEl}
      bind:value={prompt}
      rows="1"
      disabled={isRunning}
      placeholder={hasWorkspace
        ? hasActiveModel
          ? '질문을 입력하세요 (@파일명, Enter 전송)'
          : '상단 ⚙ 설정에서 API 키와 모델을 저장하세요'
        : '먼저 Read-Only 대상 폴더를 선택하세요'}
      oninput={handleInput}
      onkeydown={handleKeyDown}
    ></textarea>

    {#if isRunning}
      <button
        type="button"
        class="send-btn stop"
        disabled={isCancelling}
        onclick={onCancel}
      >
        {isCancelling ? '중단중' : '중지'}
      </button>
    {:else}
      <button type="button" class="send-btn" disabled={!canSend} onclick={submitCurrent}>
        전송
      </button>
    {/if}
  </div>
</section>

<style>
  .composer {
    position: relative;
    background: var(--bg-surface);
    border-top: 1px solid var(--border-hairline);
    padding: 6px var(--space-3) 8px;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .mention-popover {
    position: absolute;
    left: var(--space-3);
    right: var(--space-3);
    bottom: 100%;
    margin-bottom: 4px;
    z-index: 20;
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    max-height: 216px;
    overflow-y: auto;
    display: flex;
    flex-direction: column;
  }

  .mention-item {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 6px 8px;
    border: 0;
    border-bottom: 1px solid var(--border-hairline);
    background: var(--bg-surface);
    font-size: 11.5px;
    text-align: left;
  }

  .mention-item:last-child {
    border-bottom: 0;
  }

  .mention-item.selected,
  .mention-item:hover {
    background: var(--accent-tint);
    color: var(--accent-primary);
  }

  .m-path {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    flex: 1;
  }

  .m-meta {
    color: var(--ink-muted);
    flex-shrink: 0;
  }

  .chips-row {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
    max-height: 64px;
    overflow-y: auto;
  }

  .file-chip {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    max-width: 100%;
    padding: 2px 5px;
    background: var(--bg-canvas);
    border: 1px solid var(--border-hairline);
    font-size: 11px;
  }

  .chip-tag {
    background: var(--accent-tint);
    color: var(--accent-primary);
    font-size: 9.5px;
    font-weight: 700;
    padding: 0 3px;
  }

  .chip-name {
    max-width: 160px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .chip-size {
    color: var(--ink-muted);
  }

  .chip-rm {
    border: 0;
    background: transparent;
    color: var(--ink-secondary);
    padding: 0 3px;
    line-height: 1;
    font-size: 13px;
  }

  .chip-rm:hover:not(:disabled) {
    color: var(--status-err-ink);
  }

  .budget-block-msg {
    padding: 4px 8px;
    background: var(--status-err-bg);
    color: var(--status-err-ink);
    font-size: 11px;
    border: 1px solid #f5c2bf;
  }

  .meta-bar {
    min-height: 26px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    row-gap: 4px;
    gap: 6px;
  }

  .meta-left,
  .meta-right {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 5px;
  }

  .meta-btn {
    height: 22px;
    padding: 0 7px;
    font-size: 11px;
    white-space: nowrap;
    background: var(--bg-canvas);
    border: 1px solid var(--border-hairline);
    color: var(--ink-secondary);
  }

  .meta-btn.active {
    background: var(--accent-tint);
    border-color: var(--accent-primary);
    color: var(--accent-primary);
    font-weight: 600;
  }

  .meta-btn:hover:not(:disabled) {
    border-color: var(--border-strong);
    color: var(--ink-primary);
  }

  .tok-meter {
    font-size: 11px;
    color: var(--ink-muted);
  }

  .tok-meter.warn {
    color: var(--status-warn-ink);
    font-weight: 600;
  }

  .tok-meter.blocked {
    color: var(--status-err-ink);
    font-weight: 700;
  }

  .input-row {
    display: flex;
    align-items: flex-end;
    gap: 6px;
  }

  textarea {
    flex: 1;
    min-height: 40px;
    max-height: 120px;
    resize: none;
    padding: 8px 10px;
    border: 1px solid var(--border-hairline);
    border-radius: var(--radius-xs);
    background: var(--bg-canvas);
    line-height: 1.45;
    outline: none;
  }

  textarea:focus {
    border-color: var(--accent-primary);
    background: var(--bg-surface);
  }

  .send-btn {
    height: 40px;
    min-width: 56px;
    padding: 0 12px;
    border: 1px solid var(--accent-primary);
    background: var(--accent-primary);
    color: var(--ink-on-accent);
    font-size: 12px;
    font-weight: 600;
    flex-shrink: 0;
  }

  .send-btn:hover:not(:disabled) {
    background: var(--accent-hover);
  }

  .send-btn.stop {
    background: var(--status-err-ink);
    border-color: var(--status-err-ink);
  }
</style>
