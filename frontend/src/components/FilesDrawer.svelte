<script lang="ts">
  import { AttachmentKind } from '../../bindings/codementor/internal/session/models.js';
  import type {
    FileEntry,
    WorkspaceSummary,
  } from '../../bindings/codementor/internal/workspace/models.js';
  import { formatBytes, formatTokenCount } from '../lib/tokens.js';

  interface Props {
    open: boolean;
    docked?: boolean;
    workspace: WorkspaceSummary | null;
    tree: FileEntry[];
    attachedPaths: string[];
    onToggleAttachment: (relPath: string) => void;
    onRescan: () => void;
    onClose: () => void;
  }

  let {
    open,
    docked = false,
    workspace,
    tree,
    attachedPaths,
    onToggleAttachment,
    onRescan,
    onClose,
  }: Props = $props();

  let filterText = $state('');
  let showDenyInfo = $state(false);
  let collapsedDirs = $state<Record<string, boolean>>({});
  let lastResetHash = '';

  $effect(() => {
    const hash = workspace?.workspaceHash ?? '';
    if (hash !== lastResetHash) {
      lastResetHash = hash;
      filterText = '';
      showDenyInfo = false;
      collapsedDirs = {};
    }
  });

  function kindShort(k: AttachmentKind): string {
    switch (k) {
      case AttachmentKind.KindImage:
        return 'IMG';
      case AttachmentKind.KindPDF:
        return 'PDF';
      case AttachmentKind.KindOfficeDocx:
        return 'DOCX';
      case AttachmentKind.KindOfficeXlsx:
        return 'XLSX';
      case AttachmentKind.KindOfficePptx:
        return 'PPTX';
      case AttachmentKind.KindOfficeHwpx:
        return 'HWPX';
      case AttachmentKind.KindNotebookIpynb:
        return 'IPYNB';
      case AttachmentKind.KindAudio:
        return 'AUD';
      case AttachmentKind.KindVideo:
        return 'VID';
      default:
        return 'TXT';
    }
  }

  function filterNodes(nodes: FileEntry[], q: string): FileEntry[] {
    if (!q) return nodes;
    const lower = q.toLowerCase();
    const out: FileEntry[] = [];
    for (const n of nodes) {
      if (n.isDir) {
        const sub = filterNodes(n.children ?? [], q);
        if (sub.length > 0 || n.relPath.toLowerCase().includes(lower)) {
          out.push({ ...n, children: sub });
        }
      } else if (n.relPath.toLowerCase().includes(lower)) {
        out.push(n);
      }
    }
    return out;
  }

  let visibleTree = $derived(filterNodes(tree, filterText.trim()));

  function toggleDir(relPath: string) {
    collapsedDirs = {
      ...collapsedDirs,
      [relPath]: !collapsedDirs[relPath],
    };
  }
</script>

{#if open}
  {#if !docked}
    <button type="button" class="drawer-backdrop" aria-label="Files 드로어 닫기" onclick={onClose}></button>
  {/if}
  <aside class="drawer" class:is-docked={docked} aria-label="로컬 폴더 파일 목록" data-drawer="files">
    <header class="drawer-head">
      <div class="head-title">
        <span class="title-main">Files</span>
        <span class="ro-chip mono" title="원본 코드·로컬 데이터 비수정 (Read-Only 탐색)">비수정 · RO</span>
      </div>
      <div class="head-actions">
        <button type="button" class="sm-btn" disabled={!workspace} onclick={onRescan}>새로고침</button>
        {#if !docked}
          <button type="button" class="sm-btn" onclick={onClose}>닫기</button>
        {/if}
      </div>
    </header>

    <div class="drawer-controls">
      <input
        type="search"
        class="search-input"
        placeholder="파일 경로 필터..."
        bind:value={filterText}
      />
      {#if workspace}
        <div class="ws-meta mono">
          <span>인덱스 {workspace.totalFiles}개 · 제외 {workspace.skippedCount}개</span>
          <button type="button" class="link-btn" onclick={() => (showDenyInfo = !showDenyInfo)}>
            {showDenyInfo ? '차단 규칙 숨기기' : '차단 규칙'}
          </button>
        </div>
        {#if workspace.gitIgnoreWarning}
          <div class="gitignore-warn mono">{workspace.gitIgnoreWarning}</div>
        {/if}
      {/if}
      {#if showDenyInfo}
        <div class="deny-box mono">
          항상 차단(Hard Denylist): .env*, *.pem, *.key, *.p12, *.pfx, id_rsa*, *credentials*.json,
          .git/, node_modules/, vendor/, dist/, build/, *.exe, *.dll 및 .gitignore 규칙
        </div>
      {/if}
    </div>

    <div class="tree-scroll">
      {#snippet renderTree(nodes: FileEntry[], depth: number)}
        {#each nodes as node (node.relPath)}
          {#if node.isDir}
            {@const isCollapsed = filterText.trim() === '' && !!collapsedDirs[node.relPath]}
            <button
              type="button"
              class="tree-dir mono"
              style={`padding-left: ${8 + depth * 12}px`}
              onclick={() => toggleDir(node.relPath)}
            >
              <span>{isCollapsed ? '▸' : '▾'} {node.name}/</span>
            </button>
            {#if !isCollapsed && node.children}
              {@render renderTree(node.children, depth + 1)}
            {/if}
          {:else}
            {@const checked = attachedPaths.includes(node.relPath)}
            <label class="tree-file" style={`padding-left: ${8 + depth * 12}px`}>
              <input
                type="checkbox"
                {checked}
                onchange={() => onToggleAttachment(node.relPath)}
              />
              <span class="file-name mono" title={node.relPath}>{node.name}</span>
              <span class="kind-tag mono">{kindShort(node.kind)}</span>
              <span class="file-meta mono">
                {formatBytes(node.sizeBytes)} · ~{formatTokenCount(node.estimatedToks)}t
              </span>
            </label>
          {/if}
        {/each}
      {/snippet}

      {#if !workspace}
        <div class="empty-tree">폴더 또는 원격 레포를 연결하면 프로젝트 파일 트리를 탐색할 수 있습니다.</div>
      {:else if visibleTree.length === 0}
        <div class="empty-tree">표시할 파일이 없습니다.</div>
      {:else}
        {@render renderTree(visibleTree, 0)}
      {/if}
    </div>
  </aside>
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
    animation: slide-in var(--motion-drawer);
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
    animation: none;
  }

  @keyframes slide-in {
    from {
      transform: translateX(18px);
      opacity: 0.9;
    }
    to {
      transform: translateX(0);
      opacity: 1;
    }
  }

  .drawer-head {
    height: 44px;
    padding: 0 var(--space-3);
    border-bottom: 1px solid var(--border-hairline);
    display: flex;
    align-items: center;
    justify-content: space-between;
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

  .ro-chip {
    padding: 1px 5px;
    font-size: 10px;
    font-weight: 700;
    background: var(--status-ro-bg);
    color: var(--status-ro-ink);
  }

  .head-actions {
    display: flex;
    gap: 4px;
  }

  .sm-btn {
    height: 24px;
    padding: 0 8px;
    font-size: 11px;
    background: var(--bg-surface);
    border: 1px solid var(--border-hairline);
    color: var(--ink-secondary);
  }

  .sm-btn:hover {
    border-color: var(--border-strong);
    color: var(--ink-primary);
  }

  .drawer-controls {
    padding: 8px var(--space-3);
    border-bottom: 1px solid var(--border-hairline);
    background: var(--bg-canvas);
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .search-input {
    width: 100%;
    height: 28px;
    padding: 0 8px;
    border: 1px solid var(--border-hairline);
    background: var(--bg-surface);
    font-size: 12px;
    outline: none;
  }

  .search-input:focus {
    border-color: var(--accent-primary);
  }

  .ws-meta {
    display: flex;
    justify-content: space-between;
    font-size: 10.5px;
    color: var(--ink-secondary);
  }

  .link-btn {
    border: 0;
    background: transparent;
    padding: 0;
    color: var(--accent-primary);
    font-size: 10.5px;
    text-decoration: underline;
  }

  .deny-box {
    padding: 6px 8px;
    background: var(--bg-subtle);
    border: 1px solid var(--border-hairline);
    font-size: 10.5px;
    color: var(--ink-secondary);
    line-height: 1.4;
  }

  .gitignore-warn {
    padding: 6px 8px;
    background: var(--status-warn-bg);
    color: var(--status-warn-ink);
    border: 1px solid #f0d7a8;
    font-size: 10.5px;
    line-height: 1.4;
    word-break: break-word;
  }

  .tree-scroll {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: 4px 0;
  }

  .tree-dir {
    width: 100%;
    padding: 4px 8px;
    border: 0;
    background: transparent;
    text-align: left;
    font-size: 11.5px;
    font-weight: 600;
    color: var(--ink-primary);
  }

  .tree-dir:hover {
    background: var(--bg-canvas);
  }

  .tree-file {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 4px 8px;
    cursor: pointer;
    font-size: 11.5px;
  }

  .tree-file:hover {
    background: var(--bg-canvas);
  }

  .file-name {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .kind-tag {
    flex-shrink: 0;
    padding: 0 4px;
    font-size: 9.5px;
    font-weight: 700;
    background: var(--bg-subtle);
    color: var(--ink-secondary);
  }

  .file-meta {
    flex-shrink: 0;
    font-size: 10.5px;
    color: var(--ink-muted);
  }

  .empty-tree {
    padding: 20px;
    text-align: center;
    color: var(--ink-muted);
    font-size: 12px;
  }
</style>
