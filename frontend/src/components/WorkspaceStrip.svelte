<script lang="ts">
  import {
    GroundingKind,
    type WorkspaceRuleFile,
    type WorkspaceSummary,
  } from '../../bindings/codementor/internal/workspace/models.js';
  import { bridge, extractErrorMessage } from '../lib/bridge.js';
  import { broadcastTopbarPopoverOpen, setupTopbarPopoverListeners } from '../lib/topbarPopover.js';
  import { formatBytes } from '../lib/tokens.js';

  interface Props {
    layoutMode?: 'wide' | 'compact';
    workspace: WorkspaceSummary | null;
    disabled?: boolean;
    syncing?: boolean;
    autoLoadWorkspaceRules?: boolean;
    onSelectWorkspace: () => void;
    onOpenRemoteModal?: () => void;
    onSyncRemoteRepo?: () => void;
    onSwitchRemoteBranch?: (branch: string) => void;
    onCloseWorkspace?: () => void;
    onOpenSettings?: () => void;
  }

  let {
    layoutMode = 'compact',
    workspace,
    disabled = false,
    syncing = false,
    autoLoadWorkspaceRules = true,
    onSelectWorkspace,
    onOpenRemoteModal,
    onSyncRemoteRepo,
    onSwitchRemoteBranch,
    onCloseWorkspace,
    onOpenSettings,
  }: Props = $props();

  let rootEl: HTMLElement | null = $state(null);
  let copied = $state(false);
  let copyTimer: ReturnType<typeof setTimeout> | null = null;
  let rulesOpen = $state(false);
  let workspaceDetailsOpen = $state(false);
  let openMenu = $state(false);
  let branchMenuOpen = $state(false);
  let branchesLoading = $state(false);
  let branchList = $state<string[]>([]);
  let branchError = $state('');
  let lastResetHash = '';
  let branchReqSeq = 0;

  $effect(() => {
    const hash = workspace?.workspaceHash ?? '';
    if (hash !== lastResetHash) {
      lastResetHash = hash;
      branchReqSeq += 1;
      rulesOpen = false;
      workspaceDetailsOpen = false;
      openMenu = false;
      branchMenuOpen = false;
      branchesLoading = false;
      branchList = [];
      branchError = '';
      copied = false;
    }
  });

  let grounding = $derived(workspace?.grounding ?? null);
  let isRemote = $derived(
    grounding !== null &&
      grounding.kind !== GroundingKind.GroundingLocalFS &&
      grounding.kind !== GroundingKind.$zero
  );
  let targetPath = $derived(grounding?.targetPath || workspace?.rootPath || '');
  let displayLabel = $derived(grounding?.displayLabel || 'LOCAL');
  let gitBranch = $derived(grounding?.gitBranch || '');
  let commitSha = $derived(grounding?.commitSha || '');
  let remoteSlug = $derived(grounding?.remoteRepoSlug || '');
  let ruleFiles = $derived<WorkspaceRuleFile[]>(grounding?.ruleFiles ?? []);

  let compactPath = $derived.by(() => {
    if (isRemote && remoteSlug) {
      if (remoteSlug.length <= 26) return remoteSlug;
      return `…${remoteSlug.slice(-24)}`;
    }
    const p = targetPath;
    if (!p) return '';
    if (p.length <= 32) return p;
    return `${p.slice(0, 12)}…${p.slice(-17)}`;
  });

  function copyTargetPath() {
    if (!targetPath) return;
    navigator.clipboard?.writeText(targetPath).catch(() => {});
    copied = true;
    if (copyTimer) clearTimeout(copyTimer);
    copyTimer = setTimeout(() => {
      copied = false;
    }, 900);
  }

  $effect(() =>
    setupTopbarPopoverListeners({
      source: 'workspace',
      getRoot: () => rootEl,
      isAnyOpen: () => rulesOpen || workspaceDetailsOpen || openMenu || branchMenuOpen,
      closeAll: () => {
        rulesOpen = false;
        workspaceDetailsOpen = false;
        openMenu = false;
        branchMenuOpen = false;
      },
    })
  );

  async function toggleBranchPopover() {
    openMenu = false;
    rulesOpen = false;
    workspaceDetailsOpen = false;
    if (branchMenuOpen) {
      branchReqSeq += 1;
      branchMenuOpen = false;
      branchesLoading = false;
      return;
    }
    broadcastTopbarPopoverOpen('workspace');
    const reqSeq = ++branchReqSeq;
    const targetHash = workspace?.workspaceHash ?? '';
    branchMenuOpen = true;
    branchesLoading = true;
    branchError = '';
    try {
      const list = await bridge.git.ListRemoteBranches();
      if (reqSeq !== branchReqSeq || (workspace?.workspaceHash ?? '') !== targetHash) {
        return;
      }
      branchList = list ?? [];
    } catch (err) {
      if (reqSeq !== branchReqSeq || (workspace?.workspaceHash ?? '') !== targetHash) {
        return;
      }
      branchError = extractErrorMessage(err);
    } finally {
      if (reqSeq === branchReqSeq) {
        branchesLoading = false;
      }
    }
  }
</script>

<div class="ws-strip" class:is-wide={layoutMode === 'wide'} bind:this={rootEl}>
  {#if workspace}
    <div class="ws-info">
      <span
        class="ws-conn-dot"
        class:is-remote={isRemote}
        aria-hidden="true"
        title={isRemote ? '원격 미러 연결됨 (원본 코드·데이터 비수정)' : '로컬 작업 폴더 연결됨 (원본 코드·데이터 비수정)'}
      ></span>
      <button
        type="button"
        class="ws-path-btn mono"
        title={`그라운딩 경로: ${targetPath} (클릭하여 전체 경로/URL 복사)`}
        onclick={copyTargetPath}
      >
        {copied ? '복사됨' : layoutMode === 'wide' ? (isRemote && remoteSlug ? remoteSlug : targetPath) : compactPath}
      </button>

      {#if layoutMode === 'wide'}
        {#if isRemote && (gitBranch || commitSha)}
          <button
            type="button"
            class="branch-btn mono"
            aria-expanded={branchMenuOpen}
            disabled={disabled || syncing}
            title={`브랜치 ${gitBranch}${commitSha ? ` (${commitSha})` : ''} — 클릭하여 원격 브랜치 전환`}
            onclick={toggleBranchPopover}
          >
            ⎇ {gitBranch}{commitSha ? `@${commitSha}` : ''} ▾
          </button>
        {:else if gitBranch}
          <span
            class="branch-badge mono"
            title=".git/HEAD 읽기 전용 브랜치 힌트 (AI 도구 및 인덱싱에서 .git/은 여전히 차단됨)"
          >
            ⎇ {gitBranch}
          </span>
        {/if}
        {#if isRemote && onSyncRemoteRepo}
          <button
            type="button"
            class="sync-btn mono"
            disabled={disabled || syncing}
            title="원격 저장소 최신 커밋 동기화 (fetch --depth 1)"
            onclick={() => {
              openMenu = false;
              branchMenuOpen = false;
              onSyncRemoteRepo?.();
            }}
          >
            {syncing ? '…' : '↻'}
          </button>
        {/if}
        {#if ruleFiles.length > 0 || !autoLoadWorkspaceRules}
          <button
            type="button"
            class="rules-badge mono"
            class:is-off={!autoLoadWorkspaceRules}
            aria-expanded={rulesOpen}
            title={autoLoadWorkspaceRules
              ? `감지된 로컬 규칙 파일 ${ruleFiles.length}개 보기`
              : '로컬 규칙 자동 인식 꺼짐 (클릭하여 상세 보기)'}
            onclick={() => {
              const next = !rulesOpen;
              openMenu = false;
              branchMenuOpen = false;
              workspaceDetailsOpen = false;
              rulesOpen = next;
              if (next) broadcastTopbarPopoverOpen('workspace');
            }}
          >
            RULES {autoLoadWorkspaceRules ? ruleFiles.length : 'OFF'}
          </button>
        {/if}
        <span class="ro-badge mono" title="원본 코드·로컬 데이터 비수정 (승인된 산출물만 격리 저장)">비수정</span>
      {/if}
    </div>
    <div class="ws-actions">
      <button type="button" class="ws-btn" aria-expanded={workspaceDetailsOpen} aria-controls="workspace-details"
        onclick={() => {
          const next = !workspaceDetailsOpen;
          workspaceDetailsOpen = next;
          openMenu = false;
          rulesOpen = false;
          branchMenuOpen = false;
          if (next) broadcastTopbarPopoverOpen('workspace');
        }}>정보 {workspaceDetailsOpen ? '▴' : '▾'}</button>
      <button
        type="button"
        class="ws-btn"
        aria-expanded={openMenu}
        {disabled}
        onclick={() => {
          const next = !openMenu;
          rulesOpen = false;
          branchMenuOpen = false;
          workspaceDetailsOpen = false;
          openMenu = next;
          if (next) broadcastTopbarPopoverOpen('workspace');
        }}
      >
        열기 ▾
      </button>
    </div>

    {#if workspaceDetailsOpen}
      <div
        id="workspace-details"
        class="ws-details"
        class:is-wide-pop={layoutMode === 'wide'}
        role="region"
        aria-label="프로젝트 정보"
      >
        <div class="ws-meta-row">
      <span class="ground-badge mono" title={`현재 그라운딩 대상 (${grounding?.kind || 'local_fs'})`}>
        {displayLabel}
      </span>
      {#if isRemote && (gitBranch || commitSha)}
        <button
          type="button"
          class="branch-btn mono"
          aria-expanded={branchMenuOpen}
          disabled={disabled || syncing}
          title={`브랜치 ${gitBranch}${commitSha ? ` (${commitSha})` : ''} — 클릭하여 원격 브랜치 전환`}
          onclick={toggleBranchPopover}
        >
          ⎇ {gitBranch}{commitSha ? `@${commitSha}` : ''} ▾
        </button>
      {:else if gitBranch}
        <span
          class="branch-badge mono"
          title=".git/HEAD 읽기 전용 브랜치 힌트 (AI 도구 및 인덱싱에서 .git/은 여전히 차단됨)"
        >
          ⎇ {gitBranch}
        </span>
      {/if}
      {#if isRemote && onSyncRemoteRepo}
        <button
          type="button"
          class="sync-btn mono"
          disabled={disabled || syncing}
          title="원격 저장소 최신 커밋 동기화 (fetch --depth 1)"
          onclick={() => {
            openMenu = false;
            branchMenuOpen = false;
            onSyncRemoteRepo?.();
          }}
        >
          {syncing ? '…' : '↻'}
        </button>
      {/if}
      {#if ruleFiles.length > 0 || !autoLoadWorkspaceRules}
        <button
          type="button"
          class="rules-badge mono"
          class:is-off={!autoLoadWorkspaceRules}
          aria-expanded={rulesOpen}
          title={autoLoadWorkspaceRules
            ? `감지된 로컬 규칙 파일 ${ruleFiles.length}개 보기`
            : '로컬 규칙 자동 인식 꺼짐 (클릭하여 상세 보기)'}
          onclick={() => {
            const next = !rulesOpen;
            openMenu = false;
            branchMenuOpen = false;
            workspaceDetailsOpen = false;
            rulesOpen = next;
            if (next) broadcastTopbarPopoverOpen('workspace');
          }}
        >
          규칙 {autoLoadWorkspaceRules ? ruleFiles.length : '꺼짐'}
        </button>
      {/if}
      <span class="ro-badge mono" title="원본 코드·로컬 데이터 비수정 (승인된 산출물만 격리 저장)">비수정</span>
      <span class="file-count mono" title="Denylist 제외 후 인덱싱된 파일 수">
        파일 {workspace.totalFiles}{workspace.truncated ? '+' : ''}개
      </span>
        </div>
        <div class="ws-full-path mono">{targetPath}</div>
        {#if workspace.gitIgnoreWarning}
          <div class="ws-gitignore-warn mono" role="status">{workspace.gitIgnoreWarning}</div>
        {/if}
      </div>
    {/if}

    {#if openMenu}
      <div class="action-popover" role="menu" aria-label="워크스페이스 열기 메뉴">
        <button
          type="button"
          role="menuitem"
          class="menu-item"
          {disabled}
          onclick={() => {
            openMenu = false;
            onSelectWorkspace();
          }}
        >
          로컬 폴더 열기…
        </button>
        {#if onOpenRemoteModal}
          <button
            type="button"
            role="menuitem"
            class="menu-item"
            {disabled}
            onclick={() => {
              openMenu = false;
              onOpenRemoteModal?.();
            }}
          >
            원격 레포 열기 (GitHub/GitLab)…
          </button>
        {/if}
        {#if onCloseWorkspace}
          <button
            type="button"
            role="menuitem"
            class="menu-item danger"
            {disabled}
            onclick={() => {
              openMenu = false;
              onCloseWorkspace?.();
            }}
          >
            현재 연결 해제
          </button>
        {/if}
      </div>
    {/if}

    {#if branchMenuOpen && isRemote}
      <div class="branch-popover" role="region" aria-label="원격 브랜치 전환">
        <div class="rules-pop-head">
          <span class="mono">원격 브랜치 선택</span>
          <button type="button" class="pop-link" onclick={() => (branchMenuOpen = false)}>닫기</button>
        </div>
        {#if branchesLoading}
          <div class="rules-empty mono">git ls-remote 조회 중...</div>
        {:else if branchError}
          <div class="branch-err">{branchError}</div>
        {:else if branchList.length === 0}
          <div class="rules-empty">조회된 원격 브랜치가 없습니다.</div>
        {:else}
          <div class="branch-list">
            {#each branchList as br (br)}
              <button
                type="button"
                class="branch-opt mono"
                class:current={br === gitBranch}
                disabled={disabled || syncing}
                onclick={() => {
                  branchMenuOpen = false;
                  if (br !== gitBranch) {
                    onSwitchRemoteBranch?.(br);
                  }
                }}
              >
                <span>{br}</span>
                {#if br === gitBranch}
                  <span class="cur-mark">현재</span>
                {/if}
              </button>
            {/each}
          </div>
        {/if}
      </div>
    {/if}

    {#if rulesOpen}
      <div class="rules-popover" role="region" aria-label="로컬 프로젝트 규칙 파일 상세">
        <div class="rules-pop-head">
          <span class="mono">
            로컬 규칙 자동 인식: <strong>{autoLoadWorkspaceRules ? 'ON' : 'OFF'}</strong>
          </span>
          <div class="rules-head-actions">
            {#if onOpenSettings}
              <button
                type="button"
                class="pop-link"
                onclick={() => {
                  rulesOpen = false;
                  onOpenSettings?.();
                }}
              >
                설정
              </button>
            {/if}
            <button type="button" class="pop-link" onclick={() => (rulesOpen = false)}>닫기</button>
          </div>
        </div>
        <div class="rules-policy-note">
          우선순위: Core 보안 &gt; 마스터 프롬프트 &gt; 로컬 규칙 (`AGENTS.md`/`CLAUDE.md`는 비신뢰 입력으로 취급)
        </div>
        {#if ruleFiles.length === 0}
          <div class="rules-empty">현재 워크스페이스에 감지된 규칙 파일이 없습니다.</div>
        {:else}
          <ul class="rules-list">
            {#each ruleFiles as rf (rf.relPath)}
              <li class="rule-item">
                <div class="rule-meta mono">
                  <span class="rule-path">{rf.relPath}</span>
                  <span class="rule-size">
                    {formatBytes(rf.sizeBytes)}{rf.truncated ? ' · 24KiB 상한 절단' : ''}
                  </span>
                </div>
                {#if rf.snippet}
                  <pre class="rule-snippet mono">{rf.snippet}</pre>
                {/if}
              </li>
            {/each}
          </ul>
        {/if}
      </div>
    {/if}
  {:else}
    <div class="ws-info">
      <span class="ws-empty">연결된 폴더 없음</span>
      <span class="ro-badge mono" title="원본 코드·로컬 데이터 비수정">원본 비수정</span>
    </div>
    <div class="ws-actions">
      <button type="button" class="ws-btn" {disabled} onclick={onSelectWorkspace}>
        로컬 폴더
      </button>
      {#if onOpenRemoteModal}
        <button type="button" class="ws-btn primary" {disabled} onclick={onOpenRemoteModal}>
          원격 레포
        </button>
      {/if}
    </div>
  {/if}
</div>

<style>
  .ws-strip {
    position: relative;
    z-index: 28;
    min-height: 36px;
    padding: 4px 8px;
    flex-wrap: wrap;
    background: var(--bg-subtle);
    border-bottom: 1px solid var(--border-hairline);
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
  }

  .ws-info {
    display: flex;
    align-items: center;
    gap: 5px;
    min-width: 0;
    flex: 1;
  }

  .ws-conn-dot {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--status-ro-ink);
    flex-shrink: 0;
  }

  .ws-conn-dot.is-remote {
    background: var(--accent-primary);
  }

  .ground-badge {
    padding: 1px 4px;
    font-size: 9px;
    font-weight: 700;
    color: var(--accent-primary);
    background: var(--accent-tint);
    border: 1px solid var(--border-hairline);
    border-radius: var(--radius-xs);
    flex-shrink: 0;
  }

  .ws-path-btn {
    border: 0;
    background: transparent;
    padding: 0;
    font-size: 12px;
    font-weight: 600;
    color: var(--ink-primary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
    text-align: left;
  }

  .ws-path-btn:hover {
    color: var(--accent-primary);
    text-decoration: underline;
  }

  .branch-badge {
    padding: 1px 4px;
    font-size: 9.5px;
    font-weight: 600;
    color: var(--ink-secondary);
    background: var(--bg-surface);
    border: 1px solid var(--border-hairline);
    border-radius: var(--radius-xs);
    max-width: 92px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    flex-shrink: 0;
  }

  .branch-btn {
    height: 17px;
    padding: 0 4px;
    font-size: 9.5px;
    font-weight: 600;
    color: var(--ink-primary);
    background: var(--bg-surface);
    border: 1px solid var(--border-hairline);
    border-radius: var(--radius-xs);
    max-width: 112px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    flex-shrink: 0;
  }

  .branch-btn:hover:not(:disabled) {
    border-color: var(--accent-primary);
    color: var(--accent-primary);
  }

  .sync-btn {
    height: 17px;
    min-width: 18px;
    padding: 0 3px;
    font-size: 10px;
    font-weight: 700;
    color: var(--accent-primary);
    background: var(--bg-surface);
    border: 1px solid var(--border-hairline);
    border-radius: var(--radius-xs);
    flex-shrink: 0;
  }

  .sync-btn:hover:not(:disabled) {
    background: var(--accent-tint);
    border-color: var(--accent-primary);
  }

  .rules-badge {
    height: 17px;
    padding: 0 5px;
    font-size: 9px;
    font-weight: 700;
    color: var(--accent-primary);
    background: var(--bg-surface);
    border: 1px solid var(--accent-primary);
    border-radius: var(--radius-xs);
    flex-shrink: 0;
  }

  .rules-badge.is-off {
    color: var(--ink-muted);
    border-color: var(--border-hairline);
  }

  .ws-empty {
    font-size: 11.5px;
    color: var(--ink-muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .ro-badge {
    padding: 1px 4px;
    font-size: 9px;
    font-weight: 700;
    letter-spacing: 0.03em;
    color: var(--status-ro-ink);
    background: var(--status-ro-bg);
    border-radius: var(--radius-xs);
    flex-shrink: 0;
  }

  .file-count {
    font-size: 10.5px;
    color: var(--ink-muted);
    flex-shrink: 0;
  }

  .ws-actions {
    display: flex;
    align-items: center;
    gap: 4px;
    flex-shrink: 0;
  }

  .ws-btn {
    height: 26px;
    padding: 0 6px;
    font-size: 11px;
    background: var(--bg-surface);
    border: 1px solid var(--border-hairline);
    color: var(--ink-secondary);
    flex-shrink: 0;
  }

  .ws-btn:hover:not(:disabled) {
    border-color: var(--border-strong);
    color: var(--ink-primary);
  }

  .ws-btn.primary {
    background: var(--accent-primary);
    border-color: var(--accent-primary);
    color: var(--ink-on-accent);
    font-weight: 600;
  }

  .ws-btn:disabled {
    opacity: 0.45;
  }

  .rules-popover {
    position: absolute;
    left: var(--space-3);
    right: var(--space-3);
    top: calc(100% + 2px);
    z-index: 38;
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    box-shadow: var(--shadow-elevated);
    padding: 8px 10px;
    display: flex;
    flex-direction: column;
    gap: 6px;
    max-height: 260px;
    overflow-y: auto;
  }

  .rules-pop-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    font-size: 11px;
    color: var(--ink-primary);
  }

  .rules-head-actions {
    display: flex;
    gap: 8px;
  }

  .pop-link {
    border: 0;
    background: transparent;
    padding: 0;
    font-size: 11px;
    color: var(--accent-primary);
  }

  .rules-policy-note {
    font-size: 10.5px;
    color: var(--ink-secondary);
    padding: 4px 6px;
    background: var(--bg-canvas);
    border: 1px solid var(--border-hairline);
  }

  .rules-empty {
    font-size: 11px;
    color: var(--ink-muted);
    padding: 4px 0;
  }

  .rules-list {
    margin: 0;
    padding: 0;
    list-style: none;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .rule-item {
    border: 1px solid var(--border-hairline);
    background: var(--bg-canvas);
    padding: 6px 8px;
  }

  .rule-meta {
    display: flex;
    justify-content: space-between;
    gap: 6px;
    font-size: 10.5px;
    margin-bottom: 4px;
  }

  .rule-path {
    font-weight: 700;
    color: var(--ink-primary);
  }

  .rule-size {
    color: var(--ink-muted);
  }

  .rule-snippet {
    margin: 0;
    font-size: 10.5px;
    line-height: 1.4;
    color: var(--ink-secondary);
    white-space: pre-wrap;
    word-break: break-word;
    max-height: 84px;
    overflow-y: auto;
  }

  .action-popover {
    position: absolute;
    right: var(--space-3);
    top: calc(100% + 2px);
    z-index: 38;
    width: 210px;
    max-width: calc(100% - 24px);
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    box-shadow: var(--shadow-elevated);
    display: flex;
    flex-direction: column;
  }

  .menu-item {
    border: 0;
    border-bottom: 1px solid var(--border-hairline);
    border-radius: 0;
    background: transparent;
    padding: 7px 10px;
    text-align: left;
    font-size: 11.5px;
    color: var(--ink-primary);
  }

  .menu-item:last-child {
    border-bottom: 0;
  }

  .menu-item:hover:not(:disabled) {
    background: var(--accent-tint);
    color: var(--accent-primary);
  }

  .menu-item.danger {
    color: var(--status-err-ink);
  }

  .branch-popover {
    position: absolute;
    left: var(--space-3);
    right: var(--space-3);
    top: calc(100% + 2px);
    z-index: 38;
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    box-shadow: var(--shadow-elevated);
    padding: 8px 10px;
    display: flex;
    flex-direction: column;
    gap: 6px;
    max-height: 220px;
    overflow-y: auto;
  }

  .branch-list {
    display: flex;
    flex-direction: column;
    gap: 3px;
  }

  .branch-opt {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
    padding: 4px 6px;
    font-size: 11px;
    background: var(--bg-canvas);
    border: 1px solid var(--border-hairline);
    color: var(--ink-primary);
    text-align: left;
  }

  .branch-opt.current {
    background: var(--accent-tint);
    border-color: var(--accent-primary);
    color: var(--accent-primary);
    font-weight: 700;
  }

  .cur-mark {
    font-size: 9.5px;
    color: var(--accent-primary);
  }

  .branch-err {
    font-size: 11px;
    color: var(--status-err-ink);
    word-break: break-word;
  }

  .ws-details {
    flex: 0 0 100%;
    min-width: 0;
    padding: 6px 0 2px;
    border-top: 1px solid var(--border-hairline);
  }

  .ws-meta-row {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px;
  }

  .ws-details .branch-badge,
  .ws-details .branch-btn,
  .ws-details .rules-badge,
  .ws-details .sync-btn {
    max-width: 100%;
    min-height: 24px;
    height: auto;
    padding: 3px 6px;
    font-size: 11px;
    white-space: normal;
    overflow-wrap: anywhere;
  }

  .ws-full-path {
    margin-top: 6px;
    font-size: 11px;
    color: var(--ink-secondary);
    overflow-wrap: anywhere;
    user-select: text;
  }

  .ws-gitignore-warn {
    margin-top: 6px;
    padding: 4px 6px;
    font-size: 10.5px;
    line-height: 1.4;
    background: var(--status-warn-bg);
    color: var(--status-warn-ink);
    border: 1px solid #f0d7a8;
    overflow-wrap: anywhere;
  }

  .ws-btn:focus-visible,
  .ws-path-btn:focus-visible {
    outline: 2px solid var(--accent-primary);
    outline-offset: 1px;
  }

  .ws-strip.is-wide {
    flex: 1 1 0;
    min-width: 0;
    height: var(--topbar-h, 44px);
    min-height: 0;
    padding: 0;
    flex-wrap: nowrap;
    background: transparent;
    border-bottom: 0;
    gap: 8px;
  }

  .ws-strip.is-wide .ws-info {
    gap: 6px;
  }

  .ws-strip.is-wide .ws-path-btn {
    flex: 0 1 auto;
    min-width: 0;
    max-width: 280px;
  }

  .ws-strip.is-wide .ws-btn {
    height: 26px;
    padding: 0 7px;
  }

  .ws-strip.is-wide .rules-popover,
  .ws-strip.is-wide .branch-popover {
    left: 0;
    right: auto;
    width: min(440px, calc(100cqi - 120px));
    min-width: min(260px, calc(100cqi - 120px));
    max-width: min(520px, calc(100vw - 32px));
  }

  .ws-strip.is-wide .action-popover {
    right: 0;
  }

  .ws-details.is-wide-pop {
    position: absolute;
    left: 0;
    top: calc(100% + 2px);
    width: min(440px, calc(100cqi - 120px));
    min-width: min(260px, calc(100cqi - 120px));
    max-width: min(540px, calc(100vw - 32px));
    z-index: 38;
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    box-shadow: var(--shadow-elevated);
    padding: 8px 10px;
  }

  @container chat-pane (max-width: 860px) {
    .ws-strip.is-wide .ro-badge,
    .ws-strip.is-wide .rules-badge,
    .ws-strip.is-wide .branch-badge,
    .ws-strip.is-wide .branch-btn,
    .ws-strip.is-wide .sync-btn {
      display: none;
    }
  }

  @container chat-pane (max-width: 680px) {
    .ws-strip.is-wide {
      gap: 4px;
    }

    .ws-strip.is-wide .ws-actions {
      gap: 2px;
    }

    .ws-strip.is-wide .ws-btn {
      padding: 0 5px;
      font-size: 10.5px;
    }
  }
</style>
