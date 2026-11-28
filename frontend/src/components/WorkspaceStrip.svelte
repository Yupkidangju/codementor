<script lang="ts">
  import type { WorkspaceSummary } from '../../bindings/codementor/internal/workspace/models.js';

  interface Props {
    workspace: WorkspaceSummary | null;
    disabled: boolean;
    onSelectWorkspace: () => void;
  }

  let { workspace, disabled, onSelectWorkspace }: Props = $props();

  let folderName = $derived.by(() => {
    if (!workspace?.rootPath) return '';
    const parts = workspace.rootPath.replace(/\\/g, '/').split('/').filter(Boolean);
    return parts[parts.length - 1] ?? workspace.rootPath;
  });
</script>

<div class="ws-strip">
  {#if workspace}
    <div class="ws-info" title={workspace.rootPath}>
      <span class="ws-path mono">{folderName}</span>
      <span class="ro-badge mono">READ-ONLY</span>
      <span class="file-count mono">
        {workspace.totalFiles}{workspace.truncated ? '+' : ''} files
      </span>
    </div>
    <button type="button" class="ws-btn" {disabled} onclick={onSelectWorkspace}>
      변경
    </button>
  {:else}
    <div class="ws-info">
      <span class="ws-empty">대상 로컬 폴더를 선택하세요</span>
      <span class="ro-badge mono">READ-ONLY</span>
    </div>
    <button type="button" class="ws-btn primary" {disabled} onclick={onSelectWorkspace}>
      폴더 선택
    </button>
  {/if}
</div>

<style>
  .ws-strip {
    height: 32px;
    min-height: 32px;
    padding: 0 var(--space-3);
    background: var(--bg-canvas);
    border-bottom: 1px solid var(--border-hairline);
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
    user-select: none;
  }

  .ws-info {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
    flex: 1;
  }

  .ws-path {
    font-size: 11.5px;
    font-weight: 600;
    color: var(--ink-primary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .ws-empty {
    font-size: 11.5px;
    color: var(--ink-secondary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .ro-badge {
    flex-shrink: 0;
    padding: 1px 5px;
    font-size: 10px;
    font-weight: 700;
    letter-spacing: 0.02em;
    background: var(--status-ro-bg);
    color: var(--status-ro-ink);
    border-radius: var(--radius-xs);
  }

  .file-count {
    flex-shrink: 0;
    font-size: 11px;
    color: var(--ink-muted);
  }

  .ws-btn {
    flex-shrink: 0;
    height: 22px;
    padding: 0 8px;
    font-size: 11px;
    font-weight: 500;
    background: var(--bg-surface);
    border: 1px solid var(--border-hairline);
    color: var(--ink-primary);
  }

  .ws-btn:hover:not(:disabled) {
    border-color: var(--border-strong);
  }

  .ws-btn.primary {
    background: var(--accent-primary);
    border-color: var(--accent-primary);
    color: var(--ink-on-accent);
  }

  .ws-btn.primary:hover:not(:disabled) {
    background: var(--accent-hover);
  }
</style>
