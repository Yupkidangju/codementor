<script lang="ts">
  import type {
    WorkspaceRuleFile,
    WorkspaceSummary,
  } from '../../bindings/codementor/internal/workspace/models.js';
  import { formatBytes } from '../lib/tokens.js';

  interface Props {
    workspace: WorkspaceSummary | null;
    disabled?: boolean;
    autoLoadWorkspaceRules?: boolean;
    onSelectWorkspace: () => void;
    onOpenSettings?: () => void;
  }

  let {
    workspace,
    disabled = false,
    autoLoadWorkspaceRules = true,
    onSelectWorkspace,
    onOpenSettings,
  }: Props = $props();

  let copied = $state(false);
  let copyTimer: ReturnType<typeof setTimeout> | null = null;
  let rulesOpen = $state(false);

  let grounding = $derived(workspace?.grounding ?? null);
  let targetPath = $derived(grounding?.targetPath || workspace?.rootPath || '');
  let displayLabel = $derived(grounding?.displayLabel || 'LOCAL');
  let gitBranch = $derived(grounding?.gitBranch || '');
  let ruleFiles = $derived<WorkspaceRuleFile[]>(grounding?.ruleFiles ?? []);

  let compactPath = $derived.by(() => {
    const p = targetPath;
    if (!p) return '';
    if (p.length <= 34) return p;
    return `${p.slice(0, 14)}…${p.slice(-17)}`;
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
</script>

<div class="ws-strip">
  {#if workspace}
    <div class="ws-info">
      <span class="ground-badge mono" title={`현재 그라운딩 대상 (${grounding?.kind || 'local_fs'})`}>
        {displayLabel}
      </span>
      <button
        type="button"
        class="ws-path-btn mono"
        title={`그라운딩 경로: ${targetPath} (클릭하여 전체 경로 복사)`}
        onclick={copyTargetPath}
      >
        {copied ? '경로 복사됨' : compactPath}
      </button>
      {#if gitBranch}
        <span
          class="branch-badge mono"
          title=".git/HEAD 읽기 전용 브랜치 힌트 (AI 도구 및 인덱싱에서 .git/은 여전히 차단됨)"
        >
          ⎇ {gitBranch}
        </span>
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
          onclick={() => (rulesOpen = !rulesOpen)}
        >
          RULES {autoLoadWorkspaceRules ? ruleFiles.length : 'OFF'}
        </button>
      {/if}
      <span class="ro-badge mono" title="프로젝트 파일은 Read-Only 경계로 보호됩니다">RO</span>
      <span class="file-count mono" title="Denylist 제외 후 인덱싱된 파일 수">
        {workspace.totalFiles}{workspace.truncated ? '+' : ''}
      </span>
    </div>
    <button type="button" class="ws-btn" {disabled} onclick={onSelectWorkspace}>
      변경
    </button>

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
    position: relative;
    height: 30px;
    padding: 0 var(--space-3);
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
    font-size: 11px;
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

  .ws-btn {
    height: 22px;
    padding: 0 8px;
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
    z-index: 35;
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
</style>
