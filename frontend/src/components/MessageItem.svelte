<script lang="ts">
  import {
    ReasoningLevel,
    type ChatMessage,
  } from '../../bindings/codementor/internal/session/models.js';
  import { renderMarkdown } from '../lib/markdown.js';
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
    onDraftHandoff: (messageId: string) => void;
    onOpenHandoffDoc: (docId: string) => void;
  }

  let {
    message,
    isStreaming = false,
    hasWorkspace,
    onDraftHandoff,
    onOpenHandoffDoc,
  }: Props = $props();

  let readsExpanded = $state(false);
  let thoughtExpanded = $state(false);
  let copied = $state(false);
  let copyTimer: ReturnType<typeof setTimeout> | null = null;

  function copyText() {
    if (!message.content) return;
    navigator.clipboard?.writeText(message.content).catch(() => {});
    copied = true;
    if (copyTimer) clearTimeout(copyTimer);
    copyTimer = setTimeout(() => {
      copied = false;
    }, 800);
  }

  function delegateCodeCopy(node: HTMLElement) {
    const handler = (ev: MouseEvent) => {
      const target = ev.target as HTMLElement | null;
      const btn = target?.closest('button[data-copy-code]') as HTMLButtonElement | null;
      if (!btn) return;
      const codeText = btn.getAttribute('data-copy-code') ?? '';
      navigator.clipboard?.writeText(codeText).catch(() => {});
      btn.textContent = '복사됨';
      setTimeout(() => {
        btn.textContent = '복사';
      }, 800);
    };
    node.addEventListener('click', handler);
    return {
      destroy() {
        node.removeEventListener('click', handler);
      },
    };
  }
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
        {#if message.status === 'error'}
          <span class="msg-status is-error" title={message.errorMessage || ''}>· 오류 중단</span>
        {:else if message.status === 'cancelled'}
          <span class="msg-status">· 중단됨</span>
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

    <div class="md-body" use:delegateCodeCopy>
      <!-- eslint-disable-next-line svelte/no-at-html-tags -->
      {@html renderMarkdown(message.content)}
      {#if isStreaming}
        <span class="stream-cursor" aria-hidden="true"></span>
      {/if}
    </div>

    {#if !isStreaming && message.status === 'error' && message.errorMessage}
      <div class="msg-error-note mono">{message.errorMessage}</div>
    {/if}

    {#if !isStreaming && message.content}
      <footer class="msg-actions">
        <div class="action-btns">
          <button
            type="button"
            class="act-btn accent"
            disabled={!hasWorkspace}
            onclick={() => onDraftHandoff(message.messageId)}
          >
            Hand-off 초안 ↗
          </button>
          <button type="button" class="act-btn" onclick={copyText}>
            {copied ? '복사됨' : '복사'}
          </button>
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
    font-size: var(--text-base);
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
    font-size: 12px;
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
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }

  .action-btns {
    display: flex;
    align-items: center;
    gap: 6px;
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

  .usage-text {
    font-size: 10.5px;
    color: var(--ink-muted);
  }
</style>
