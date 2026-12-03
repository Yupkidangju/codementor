<script lang="ts">
  import { untrack } from 'svelte';
  import {
    ReasoningLevel,
    type ChatSession,
    type SessionSummary,
  } from '../../bindings/codementor/internal/session/models.js';
  import { bridge, extractErrorMessage } from '../lib/bridge.js';
  import {
    calcCacheHitRatePct,
    formatDateTimeShort,
    formatTokenCount,
  } from '../lib/tokens.js';

  interface Props {
    open: boolean;
    docked?: boolean;
    workspaceHash: string;
    sessions: SessionSummary[];
    activeSessionId: string;
    activeSession: ChatSession | null;
    disabled: boolean;
    onSelectSession: (sessionId: string) => void;
    onNewSession: () => void;
    onRenameSession: (sessionId: string, title: string) => Promise<void>;
    onDeleteSession: (sessionId: string) => Promise<void>;
    onClose: () => void;
  }

  let {
    open,
    docked = false,
    workspaceHash,
    sessions,
    activeSessionId,
    activeSession,
    disabled,
    onSelectSession,
    onNewSession,
    onRenameSession,
    onDeleteSession,
    onClose,
  }: Props = $props();

  let searchQuery = $state('');
  let editingId = $state('');
  let editingTitle = $state('');
  let deleteTarget = $state<SessionSummary | null>(null);
  let copiedId = $state('');
  let busy = $state(false);
  let errMsg = $state('');

  let wasOpen = false;
  $effect(() => {
    if (open && !wasOpen) {
      wasOpen = true;
      untrack(() => {
        editingId = '';
        editingTitle = '';
        deleteTarget = null;
        errMsg = '';
      });
    } else if (!open && wasOpen) {
      wasOpen = false;
    }
  });

  let filteredSessions = $derived.by(() => {
    const q = searchQuery.trim().toLowerCase();
    if (!q) return sessions;
    return sessions.filter(
      (s) =>
        s.title.toLowerCase().includes(q) ||
        (s.modelId ?? '').toLowerCase().includes(q)
    );
  });

  function beginRename(s: SessionSummary) {
    if (disabled || busy) return;
    editingId = s.sessionId;
    editingTitle = s.title || '새 대화';
    errMsg = '';
  }

  function cancelRename() {
    editingId = '';
    editingTitle = '';
  }

  async function commitRename(sessionId: string) {
    const next = editingTitle.trim();
    if (!next || busy) return;
    busy = true;
    errMsg = '';
    try {
      await onRenameSession(sessionId, next);
      editingId = '';
      editingTitle = '';
    } catch (err) {
      errMsg = extractErrorMessage(err);
    } finally {
      busy = false;
    }
  }

  function handleRenameKey(ev: KeyboardEvent, sessionId: string) {
    if (ev.key === 'Enter') {
      ev.preventDefault();
      void commitRename(sessionId);
    } else if (ev.key === 'Escape') {
      ev.preventDefault();
      ev.stopPropagation();
      cancelRename();
    }
  }

  async function copySessionMarkdown(sessionId: string) {
    if (busy) return;
    busy = true;
    errMsg = '';
    try {
      const full: ChatSession =
        activeSession && activeSession.sessionId === sessionId
          ? activeSession
          : await bridge.chat.LoadSession(workspaceHash, sessionId);

      const lines: string[] = [`# ${full.title || '새 대화'}`];
      if (full.modelId) {
        lines.push(`- **Model:** \`${full.modelId}\`${full.reasoningLevel ? ` (\`${full.reasoningLevel}\`)` : ''}`);
      }
      if (full.updatedAt) {
        lines.push(`- **Updated:** ${full.updatedAt}`);
      }
      lines.push('');

      for (const m of full.messages ?? []) {
        const who = m.role === 'user' ? 'YOU' : `MENTOR${m.modelId ? ` (${m.modelId})` : ''}`;
        lines.push(`## ${who}`);
        if (m.thoughtContent && m.thoughtContent.trim() !== '') {
          lines.push('<details><summary>THINKING</summary>\n');
          lines.push(m.thoughtContent.trim());
          lines.push('\n</details>\n');
        }
        lines.push(m.content || '');
        lines.push('');
      }

      await navigator.clipboard?.writeText(lines.join('\n'));
      copiedId = sessionId;
      setTimeout(() => {
        if (copiedId === sessionId) copiedId = '';
      }, 800);
    } catch (err) {
      errMsg = extractErrorMessage(err);
    } finally {
      busy = false;
    }
  }

  async function confirmDelete() {
    if (!deleteTarget || busy) return;
    const targetId = deleteTarget.sessionId;
    busy = true;
    errMsg = '';
    try {
      await onDeleteSession(targetId);
      deleteTarget = null;
    } catch (err) {
      errMsg = extractErrorMessage(err);
    } finally {
      busy = false;
    }
  }
</script>

{#if open}
  {#if !docked}
    <button type="button" class="drawer-backdrop" aria-label="Sessions 드로어 닫기" onclick={onClose}></button>
  {/if}
  <aside class="drawer" class:is-docked={docked} aria-label="대화 세션 관리" data-drawer="sessions">
    <header class="drawer-head">
      <div class="head-title">
        <span class="title-main">Sessions</span>
        <span class="count-chip mono">{sessions.length}</span>
      </div>
      <div class="head-actions">
        <button
          type="button"
          class="sm-btn primary"
          disabled={disabled || !workspaceHash}
          onclick={() => {
            onNewSession();
            if (!docked) onClose();
          }}
        >
          + 새 대화
        </button>
        {#if !docked}
          <button type="button" class="sm-btn" onclick={onClose}>닫기</button>
        {/if}
      </div>
    </header>

    <div class="search-row">
      <input
        type="search"
        placeholder="세션 제목·모델 검색..."
        bind:value={searchQuery}
      />
    </div>

    {#if errMsg}
      <div class="banner err" role="alert">{errMsg}</div>
    {/if}

    <div class="list-scroll">
      {#if !workspaceHash}
        <div class="empty-note">폴더 또는 원격 레포를 연결하면 대화 세션 목록을 관리할 수 있습니다.</div>
      {:else if filteredSessions.length === 0}
        <div class="empty-note">일치하는 대화 세션이 없습니다.</div>
      {:else}
        {#each filteredSessions as s (s.sessionId)}
          {@const hitPct = calcCacheHitRatePct(s.totalInputTokens, s.totalCachedReadTokens)}
          <div class="sess-card" class:is-active={s.sessionId === activeSessionId}>
            {#if editingId === s.sessionId}
              <div class="rename-row">
                <input
                  type="text"
                  class="rename-input"
                  bind:value={editingTitle}
                  onkeydown={(ev) => handleRenameKey(ev, s.sessionId)}
                />
                <button
                  type="button"
                  class="sm-btn primary"
                  disabled={!editingTitle.trim() || busy}
                  onclick={() => commitRename(s.sessionId)}
                >
                  저장
                </button>
                <button type="button" class="sm-btn" onclick={cancelRename}>취소</button>
              </div>
            {:else}
              <div class="sess-top">
                <button
                  type="button"
                  class="sess-title-btn"
                  {disabled}
                  onclick={() => {
                    onSelectSession(s.sessionId);
                    if (!docked) onClose();
                  }}
                  title={s.title}
                >
                  <span class="sess-title">{s.title || '새 대화'}</span>
                </button>
                {#if s.sessionId === activeSessionId}
                  <span class="active-badge mono">현재</span>
                {/if}
              </div>
            {/if}

            <div class="sess-meta mono">
              <span>
                {s.modelId || '모델 미지정'}{#if s.reasoningLevel && s.reasoningLevel !== ReasoningLevel.ReasoningDefault} · {s.reasoningLevel}{/if}
              </span>
              <span>{s.messageCount} msgs · {formatDateTimeShort(s.updatedAt)}</span>
            </div>

            <div class="sess-usage mono">
              <span>IN {formatTokenCount(s.totalInputTokens)} · OUT {formatTokenCount(s.totalOutputTokens)}</span>
              <span class:cache-ok={s.totalCachedReadTokens > 0}>CACHE {hitPct}%</span>
            </div>

            <div class="sess-actions">
              <button
                type="button"
                class="xs-btn"
                disabled={disabled || busy}
                onclick={() => beginRename(s)}
              >
                이름변경
              </button>
              <button
                type="button"
                class="xs-btn"
                disabled={busy}
                onclick={() => copySessionMarkdown(s.sessionId)}
              >
                {copiedId === s.sessionId ? '복사됨' : 'MD 복사'}
              </button>
              <button
                type="button"
                class="xs-btn danger"
                disabled={disabled || busy}
                onclick={() => (deleteTarget = s)}
              >
                삭제
              </button>
            </div>
          </div>
        {/each}
      {/if}
    </div>
  </aside>
{/if}

{#if deleteTarget}
  <div class="modal-backdrop" role="dialog" aria-modal="true" aria-label="세션 삭제 확인">
    <div class="modal-box">
      <h3>대화 세션 삭제</h3>
      <p>
        <strong>{deleteTarget.title || '새 대화'}</strong> 세션의 로컬 대화 기록과 연결된 Gemini 원격 업로드 파일(있는 경우)을 삭제합니다. 계속하시겠습니까?
      </p>
      <div class="modal-actions">
        <button type="button" class="sm-btn" disabled={busy} onclick={() => (deleteTarget = null)}>취소</button>
        <button type="button" class="sm-btn danger-fill" disabled={busy} onclick={confirmDelete}>
          {busy ? '삭제 중...' : '삭제 확인'}
        </button>
      </div>
    </div>
  </div>
{/if}

<style>
  .drawer-backdrop {
    position: fixed;
    inset: 0;
    z-index: 40;
    border: 0;
    padding: 0;
    background: var(--bg-scrim);
    border-radius: 0;
  }

  .drawer {
    position: fixed;
    top: 0;
    right: 0;
    bottom: 0;
    width: min(370px, 88vw);
    z-index: 50;
    background: var(--bg-surface);
    border-left: 1px solid var(--border-strong);
    display: flex;
    flex-direction: column;
  }

  .drawer.is-docked {
    position: relative;
    top: auto;
    right: auto;
    bottom: auto;
    width: 100%;
    height: 100%;
    flex: 1;
    min-height: 0;
    z-index: auto;
    border-left: 0;
  }

  .drawer-head {
    height: 44px;
    padding: 0 var(--space-3);
    border-bottom: 1px solid var(--border-hairline);
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
  }

  .head-title {
    display: flex;
    align-items: center;
    gap: 6px;
  }

  .title-main {
    font-weight: 700;
    font-size: 13px;
  }

  .count-chip {
    padding: 1px 5px;
    font-size: 10px;
    font-weight: 700;
    background: var(--bg-subtle);
    color: var(--ink-secondary);
  }

  .head-actions {
    display: flex;
    gap: 4px;
  }

  .search-row {
    padding: 8px var(--space-3);
    border-bottom: 1px solid var(--border-hairline);
    background: var(--bg-canvas);
  }

  .search-row input {
    width: 100%;
    height: 28px;
    padding: 0 8px;
    border: 1px solid var(--border-hairline);
    background: var(--bg-surface);
    font-size: 12px;
  }

  .banner {
    padding: 6px var(--space-3);
    font-size: 11.5px;
    border-bottom: 1px solid var(--border-hairline);
  }

  .banner.err {
    background: var(--status-err-bg);
    color: var(--status-err-ink);
  }

  .list-scroll {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: 10px var(--space-3);
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .empty-note {
    padding: 24px 8px;
    text-align: center;
    font-size: 12px;
    color: var(--ink-muted);
  }

  .sess-card {
    padding: 8px 10px;
    background: var(--bg-canvas);
    border: 1px solid var(--border-hairline);
    display: flex;
    flex-direction: column;
    gap: 5px;
  }

  .sess-card.is-active {
    background: var(--bg-surface);
    border-color: var(--accent-primary);
  }

  .sess-top {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
  }

  .sess-title-btn {
    flex: 1;
    min-width: 0;
    padding: 0;
    border: 0;
    background: transparent;
    text-align: left;
  }

  .sess-title {
    display: block;
    font-size: 12.5px;
    font-weight: 600;
    color: var(--ink-primary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .sess-title-btn:hover:not(:disabled) .sess-title {
    color: var(--accent-primary);
  }

  .active-badge {
    flex-shrink: 0;
    padding: 1px 5px;
    font-size: 9.5px;
    font-weight: 700;
    background: var(--accent-tint);
    color: var(--accent-primary);
  }

  .rename-row {
    display: flex;
    align-items: center;
    gap: 4px;
  }

  .rename-input {
    flex: 1;
    min-width: 0;
    height: 24px;
    padding: 0 6px;
    border: 1px solid var(--accent-primary);
    background: var(--bg-surface);
    font-size: 12px;
  }

  .sess-meta,
  .sess-usage {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
    font-size: 10.5px;
    color: var(--ink-secondary);
  }

  .cache-ok {
    color: var(--status-ro-ink);
    font-weight: 700;
  }

  .sess-actions {
    display: flex;
    align-items: center;
    gap: 5px;
    margin-top: 2px;
  }

  .sm-btn {
    height: 24px;
    padding: 0 8px;
    font-size: 11px;
    background: var(--bg-surface);
    border: 1px solid var(--border-hairline);
    color: var(--ink-secondary);
  }

  .sm-btn.primary {
    background: var(--accent-primary);
    border-color: var(--accent-primary);
    color: var(--ink-on-accent);
    font-weight: 600;
  }

  .sm-btn.danger-fill {
    background: var(--status-err-ink);
    border-color: var(--status-err-ink);
    color: var(--ink-on-accent);
    font-weight: 600;
  }

  .xs-btn {
    height: 22px;
    padding: 0 7px;
    font-size: 10.5px;
    background: var(--bg-surface);
    border: 1px solid var(--border-hairline);
    color: var(--ink-secondary);
  }

  .xs-btn:hover:not(:disabled) {
    border-color: var(--border-strong);
    color: var(--ink-primary);
  }

  .xs-btn.danger:hover:not(:disabled) {
    border-color: var(--status-err-ink);
    color: var(--status-err-ink);
    background: var(--status-err-bg);
  }

  .modal-backdrop {
    position: fixed;
    inset: 0;
    z-index: 70;
    background: var(--bg-scrim);
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 16px;
  }

  .modal-box {
    width: 100%;
    max-width: 320px;
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    padding: 14px;
  }

  .modal-box h3 {
    margin: 0 0 6px;
    font-size: 13.5px;
  }

  .modal-box p {
    margin: 0 0 12px;
    font-size: 12px;
    color: var(--ink-secondary);
  }

  .modal-actions {
    display: flex;
    justify-content: flex-end;
    gap: 6px;
  }
</style>
