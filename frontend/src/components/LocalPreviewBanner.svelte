<script lang="ts">
  import { BrowserMode, type Status as BrowserStatus } from '../../bindings/codementor/internal/browser/models.js';
  import { formatLocalPreviewPath } from '../lib/browserUi.js';

  interface Props {
    status: BrowserStatus | null;
    onDisconnect: () => void;
  }

  let { status, onDisconnect }: Props = $props();

  let relPath = $derived(
    status ? formatLocalPreviewPath(status.approvedOrigin || '', status.currentUrl || '') : ''
  );
  let fullTitle = $derived(
    status ? (status.currentUrl || status.approvedOrigin || '승인된 로컬 프리뷰 연결됨') : ''
  );
</script>

{#if status && status.mode === BrowserMode.ModeLocalPreview}
  <div class="local-preview-banner mono" role="status" aria-live="polite" data-banner="local-preview">
    <span class="lp-dot" aria-hidden="true"></span>
    <span class="lp-badge">LOCAL PREVIEW</span>
    <span class="lp-origin" title={fullTitle}>
      {status.approvedOrigin}{relPath ? ` ${relPath}` : ''}
    </span>
    {#if status.running}
      <span class="lp-running">LIVE</span>
    {/if}
    <button
      type="button"
      class="lp-stop-btn"
      onclick={onDisconnect}
      title="Headless 브라우저를 즉시 종료하고 로컬 프리뷰 승인을 해제합니다"
    >
      연결 해제
    </button>
  </div>
{/if}

<style>
  .local-preview-banner {
    height: 28px;
    flex-shrink: 0;
    padding: 0 var(--space-3);
    background: var(--status-warn-bg);
    border-bottom: 1px solid #e6b972;
    color: var(--status-warn-ink);
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 10.5px;
    min-width: 0;
    user-select: none;
  }

  .lp-dot {
    width: 6px;
    height: 6px;
    background: var(--status-warn-ink);
    flex-shrink: 0;
  }

  .lp-badge {
    font-weight: 700;
    letter-spacing: 0.02em;
    flex-shrink: 0;
  }

  .lp-origin {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--ink-primary);
    font-weight: 600;
  }

  .lp-running {
    padding: 0 4px;
    font-size: 9px;
    font-weight: 700;
    background: var(--status-ro-bg);
    color: var(--status-ro-ink);
    border: 1px solid #b7dec4;
    flex-shrink: 0;
  }

  .lp-stop-btn {
    height: 20px;
    padding: 0 7px;
    font-size: 10px;
    font-weight: 700;
    background: var(--bg-surface);
    border: 1px solid var(--status-warn-ink);
    color: var(--status-warn-ink);
    flex-shrink: 0;
    white-space: nowrap;
  }

  .lp-stop-btn:hover {
    background: var(--status-warn-ink);
    color: var(--ink-on-accent);
  }
</style>
