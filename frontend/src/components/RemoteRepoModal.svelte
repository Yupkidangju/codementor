<script lang="ts">
  import { untrack } from 'svelte';
  import type { RecentRemoteEntry } from '../../bindings/codementor/internal/session/models.js';
  import type { WorkspaceSummary } from '../../bindings/codementor/internal/workspace/models.js';
  import type { GitProgressEvent } from '../../bindings/codementor/internal/app/index.js';
  import {
    bridge,
    extractErrorMessage,
    isPartialLegacyMigrationError,
    parseSSHHostKeyPrompt,
    type SSHHostKeyPrompt,
  } from '../lib/bridge.js';

  interface Props {
    open: boolean;
    recentRemoteRepos?: RecentRemoteEntry[];
    gitProgress?: GitProgressEvent | null;
    initialUrl?: string;
    initialBranch?: string;
    initialSshPrompt?: SSHHostKeyPrompt | null;
    onOpened: (summary: WorkspaceSummary) => void;
    onOpenGitSettings: () => void;
    onBusyChange?: (busy: boolean) => void;
    onClose: () => void;
  }

  let {
    open,
    recentRemoteRepos = [],
    gitProgress = null,
    initialUrl = '',
    initialBranch = '',
    initialSshPrompt = null,
    onOpened,
    onOpenGitSettings,
    onBusyChange,
    onClose,
  }: Props = $props();

  let urlInput = $state('');
  let branchInput = $state('');
  let busy = $state(false);
  let errMsg = $state('');
  let sshPrompt = $state<SSHHostKeyPrompt | null>(null);

  $effect(() => {
    onBusyChange?.(busy);
  });

  let wasOpen = false;
  $effect(() => {
    if (open && !wasOpen) {
      wasOpen = true;
      untrack(() => {
        urlInput = initialUrl || '';
        branchInput = initialBranch || '';
        busy = false;
        errMsg = '';
        sshPrompt = initialSshPrompt ? { ...initialSshPrompt } : null;
      });
    } else if (!open && wasOpen) {
      wasOpen = false;
    }
  });

  async function openRepo(targetUrl = urlInput, targetBranch = branchInput) {
    const cleanUrl = targetUrl.trim();
    if (!cleanUrl || busy) return;
    urlInput = cleanUrl;
    branchInput = targetBranch.trim();
    busy = true;
    errMsg = '';
    sshPrompt = null;
    let openedSummary: WorkspaceSummary | null = null;
    try {
      openedSummary = await bridge.git.OpenRemoteRepo(cleanUrl, branchInput);
    } catch (err) {
      const msg = extractErrorMessage(err);
      const parsedPrompt = parseSSHHostKeyPrompt(msg);
      if (parsedPrompt) {
        sshPrompt = parsedPrompt;
      } else if (isPartialLegacyMigrationError(msg)) {
        try {
          const cur = await bridge.workspace.GetCurrentWorkspace();
          if (cur) {
            openedSummary = cur;
          } else {
            errMsg = msg;
          }
        } catch {
          errMsg = msg;
        }
      } else {
        errMsg = msg;
      }
    } finally {
      busy = false;
      onBusyChange?.(false);
    }
    if (openedSummary) {
      onOpened(openedSummary);
      onClose();
    }
  }

  async function confirmSSHAndRetry() {
    if (!sshPrompt || busy) return;
    busy = true;
    errMsg = '';
    const prompt = sshPrompt;
    let openedSummary: WorkspaceSummary | null = null;
    try {
      await bridge.git.ConfirmSSHHostKey(prompt.host, prompt.port, prompt.fingerprint);
      sshPrompt = null;
      openedSummary = await bridge.git.OpenRemoteRepo(urlInput.trim(), branchInput.trim());
    } catch (err) {
      const msg = extractErrorMessage(err);
      if (isPartialLegacyMigrationError(msg)) {
        try {
          const cur = await bridge.workspace.GetCurrentWorkspace();
          if (cur) {
            openedSummary = cur;
          } else {
            errMsg = msg;
          }
        } catch {
          errMsg = msg;
        }
      } else {
        errMsg = msg;
      }
    } finally {
      busy = false;
      onBusyChange?.(false);
    }
    if (openedSummary) {
      onOpened(openedSummary);
      onClose();
    }
  }
</script>

{#if open}
  <button
    type="button"
    class="modal-backdrop"
    aria-label="원격 저장소 열기 닫기"
    disabled={busy}
    onclick={() => {
      if (!busy) onClose();
    }}
  ></button>
  <div
    class="remote-modal"
    role="dialog"
    aria-modal="true"
    aria-label="원격 Git 저장소 열기"
    data-modal="remote-repo"
    tabindex="-1"
  >
    <header class="modal-head">
      <div class="head-title">
        <span class="title-main">{sshPrompt ? 'SSH 호스트 공개키 확인 (TOFU)' : '원격 Git 저장소 열기'}</span>
        <span class="ro-pill mono">SHALLOW RO</span>
      </div>
      <button type="button" class="sm-btn" disabled={busy} onclick={onClose}>닫기</button>
    </header>

    <div class="modal-body">
      {#if errMsg}
        <div class="banner err" role="alert">{errMsg}</div>
      {/if}

      {#if sshPrompt}
        <div class="tofu-card">
          <div class="tofu-title">처음 접속하는 SSH 호스트입니다</div>
          <p class="small-note">
            이 호스트의 공개키가 CodeMentor의 <code>known_hosts</code>에 등록되어 있지 않습니다. 공식 호스트 핑거프린트와 일치하는지 확인 후 신뢰하세요.
          </p>
          <div class="tofu-meta mono">
            <div><span class="k">호스트:</span> {sshPrompt.host}:{sshPrompt.port}</div>
            <div><span class="k">키 타입:</span> {sshPrompt.keyType}</div>
            <div class="fp-box">{sshPrompt.fingerprint}</div>
          </div>
          <div class="tofu-actions">
            <button
              type="button"
              class="sm-btn"
              disabled={busy}
              onclick={() => {
                sshPrompt = null;
              }}
            >
              취소
            </button>
            <button
              type="button"
              class="sm-btn primary"
              disabled={busy}
              onclick={confirmSSHAndRetry}
            >
              {busy ? '신뢰 및 클론 중...' : '신뢰하고 계속'}
            </button>
          </div>
        </div>
      {:else}
        <p class="small-note">
          GitHub·GitLab·사내 호스트 저장소를 <code>--depth 1</code> 얕은 미러로 가져와 <strong>원본 비수정(Read-Only 탐색)</strong> 상태로 분석합니다(원본 수정·커밋 불가).
        </p>

        <label class="field">
          <span class="field-lbl">저장소 URL (HTTPS 또는 SSH)</span>
          <input
            type="text"
            class="mono"
            placeholder="https://github.com/owner/repo 또는 git@..."
            disabled={busy}
            bind:value={urlInput}
            onkeydown={(ev) => {
              if (ev.key === 'Enter' && urlInput.trim()) {
                ev.preventDefault();
                void openRepo();
              }
            }}
          />
        </label>

        <label class="field">
          <span class="field-lbl">브랜치 지정 (선택, 비우면 기본 브랜치)</span>
          <input
            type="text"
            class="mono"
            placeholder="예: main 또는 feature/auth"
            disabled={busy}
            bind:value={branchInput}
          />
        </label>

        {#if busy && gitProgress}
          <div class="progress-box">
            <div class="progress-text mono">{gitProgress.message}</div>
            <div class="progress-track">
              <div class="progress-fill" style={`width: ${Math.min(100, Math.max(8, gitProgress.percent || 15))}%`}></div>
            </div>
          </div>
        {/if}

        <div class="form-actions">
          <button
            type="button"
            class="sm-btn link-like"
            disabled={busy}
            onclick={() => {
              onClose();
              onOpenGitSettings();
            }}
          >
            Git 인증 설정
          </button>
          <button
            type="button"
            class="sm-btn primary"
            disabled={!urlInput.trim() || busy}
            onclick={() => openRepo()}
          >
            {busy ? '가져오는 중...' : '원격 레포 열기'}
          </button>
        </div>

        {#if recentRemoteRepos.length > 0}
          <div class="recent-box">
            <div class="recent-title">최근 연 원격 저장소</div>
            {#each recentRemoteRepos as rr (rr.url + '@' + rr.branch)}
              <button
                type="button"
                class="recent-row mono"
                disabled={busy}
                title={`${rr.url} (${rr.branch})`}
                onclick={() => openRepo(rr.url, rr.branch)}
              >
                <span class="plat-chip">{rr.platform.toUpperCase()}</span>
                <span class="rr-slug">{rr.repoSlug}</span>
                {#if rr.branch}
                  <span class="rr-br">@{rr.branch}</span>
                {/if}
              </button>
            {/each}
          </div>
        {/if}
      {/if}
    </div>
  </div>
{/if}

<style>
  .modal-backdrop {
    position: fixed;
    inset: 0;
    z-index: 68;
    border: 0;
    padding: 0;
    background: var(--bg-scrim);
    border-radius: 0;
  }

  .remote-modal {
    position: fixed;
    top: 50%;
    left: 50%;
    transform: translate(-50%, -50%);
    width: min(392px, 94vw);
    max-height: 88vh;
    z-index: 70;
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    box-shadow: var(--shadow-elevated);
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  .modal-head {
    height: 40px;
    padding: 0 10px;
    border-bottom: 1px solid var(--border-hairline);
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
    flex-shrink: 0;
  }

  .head-title {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
  }

  .title-main {
    font-size: 12.5px;
    font-weight: 700;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .ro-pill {
    padding: 1px 4px;
    font-size: 9px;
    font-weight: 700;
    background: var(--status-ro-bg);
    color: var(--status-ro-ink);
    flex-shrink: 0;
  }

  .modal-body {
    padding: 10px;
    overflow-y: auto;
    overflow-x: hidden;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .small-note {
    margin: 0;
    font-size: 11px;
    line-height: 1.45;
    color: var(--ink-secondary);
  }

  .small-note code {
    font-family: var(--font-mono);
    font-size: 10.5px;
    background: var(--bg-code);
    padding: 0 3px;
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 3px;
    min-width: 0;
  }

  .field-lbl {
    font-size: 11px;
    color: var(--ink-secondary);
  }

  input[type='text'] {
    height: 28px;
    padding: 0 8px;
    border: 1px solid var(--border-hairline);
    background: var(--bg-canvas);
    font-size: 11.5px;
    min-width: 0;
  }

  .progress-box {
    border: 1px solid var(--border-hairline);
    background: var(--accent-tint);
    padding: 6px 8px;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  .progress-text {
    font-size: 10.5px;
    color: var(--accent-primary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .progress-track {
    height: 2px;
    background: var(--border-hairline);
  }

  .progress-fill {
    height: 100%;
    background: var(--accent-primary);
    transition: width 120ms linear;
  }

  .form-actions {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }

  .sm-btn {
    height: 26px;
    padding: 0 10px;
    font-size: 11px;
    background: var(--bg-surface);
    border: 1px solid var(--border-hairline);
    color: var(--ink-secondary);
    flex-shrink: 0;
  }

  .sm-btn.primary {
    background: var(--accent-primary);
    border-color: var(--accent-primary);
    color: var(--ink-on-accent);
    font-weight: 600;
  }

  .sm-btn.link-like {
    border: 0;
    padding: 0 2px;
    color: var(--accent-primary);
    background: transparent;
  }

  .sm-btn:disabled {
    opacity: 0.45;
  }

  .banner {
    padding: 6px 8px;
    font-size: 11px;
    border: 1px solid var(--border-hairline);
    word-break: break-word;
  }

  .banner.err {
    background: var(--status-err-bg);
    color: var(--status-err-ink);
    border-color: #f5c2bf;
  }

  .tofu-card {
    border: 1px solid #f0d7a8;
    background: var(--status-warn-bg);
    padding: 8px;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .tofu-title {
    font-size: 12px;
    font-weight: 700;
    color: var(--status-warn-ink);
  }

  .tofu-meta {
    background: var(--bg-surface);
    border: 1px solid var(--border-hairline);
    padding: 6px 8px;
    font-size: 11px;
    display: flex;
    flex-direction: column;
    gap: 3px;
  }

  .tofu-meta .k {
    color: var(--ink-muted);
  }

  .fp-box {
    margin-top: 2px;
    padding: 4px 6px;
    background: var(--bg-code);
    border: 1px solid var(--border-hairline);
    font-size: 10.5px;
    font-weight: 700;
    word-break: break-all;
  }

  .tofu-actions {
    display: flex;
    justify-content: flex-end;
    gap: 6px;
  }

  .recent-box {
    margin-top: 4px;
    padding-top: 8px;
    border-top: 1px solid var(--border-hairline);
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  .recent-title {
    font-size: 10.5px;
    font-weight: 700;
    color: var(--ink-muted);
  }

  .recent-row {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 5px 8px;
    background: var(--bg-canvas);
    border: 1px solid var(--border-hairline);
    font-size: 11px;
    text-align: left;
    min-width: 0;
  }

  .recent-row:hover:not(:disabled) {
    border-color: var(--accent-primary);
    color: var(--accent-primary);
  }

  .plat-chip {
    font-size: 9px;
    font-weight: 700;
    padding: 1px 4px;
    background: var(--accent-tint);
    color: var(--accent-primary);
    flex-shrink: 0;
  }

  .rr-slug {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    flex: 1;
    min-width: 0;
  }

  .rr-br {
    color: var(--ink-muted);
    flex-shrink: 0;
    max-width: 84px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
</style>
