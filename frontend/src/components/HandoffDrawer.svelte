<script lang="ts">
  import type { HandoffDocMeta } from '../../bindings/codementor/internal/handoff/models.js';
  import type { HandoffDraft } from '../../bindings/codementor/internal/app/index.js';
  import { bridge, extractErrorMessage } from '../lib/bridge.js';
  import {
    isHandoffDirty,
    resolveHandoffNav,
    shouldApplyHandoffRead,
  } from '../lib/asyncGuard.js';
  import {
    copyMarkdownRaw,
    copyPlainTextPreservingTables,
    copyRichHTML,
  } from '../lib/clipboard.js';
  import type { ExportFormat } from '../lib/exportCapture.js';
  import { renderMarkdown } from '../lib/markdown.js';
  import {
    destroyVisualsInContainer,
    enhanceRichMarkdown,
    renderVisualsInContainer,
    type BlockExportPayload,
    type VisualZoomPayload,
  } from '../lib/richRender.js';

  interface Props {
    open: boolean;
    docked?: boolean;
    workspaceHash?: string;
    isRemote?: boolean;
    docs: HandoffDocMeta[];
    incomingDraft: HandoffDraft | null;
    openDocId?: string;
    onDocsChanged: () => void;
    onClearDraft: () => void;
    onClearOpenDocId?: () => void;
    onZoomVisual?: (payload: VisualZoomPayload) => void;
    onExportContent?: (format: ExportFormat, source: ParentNode, title: string) => void | Promise<void>;
    onExportBlock?: (payload: BlockExportPayload) => void;
    onDirtyChange?: (dirty: boolean) => void;
    onSavingChange?: (saving: boolean) => void;
    onClose: () => void;
  }

  let {
    open,
    docked = false,
    workspaceHash = '',
    isRemote = false,
    docs,
    incomingDraft,
    openDocId = '',
    onDocsChanged,
    onClearDraft,
    onClearOpenDocId,
    onZoomVisual,
    onExportContent,
    onExportBlock,
    onDirtyChange,
    onSavingChange,
    onClose,
  }: Props = $props();

  const SLUG_REGEX = /^[a-z0-9][a-z0-9_-]{1,48}$/;

  let mode = $state<'list' | 'new' | 'edit'>('list');
  let slug = $state('');
  let title = $state('');
  let content = $state('');
  let selectedDocId = $state('');
  let selectedRelPath = $state('');
  let expectedSha = $state('');
  let savedContent = $state('');
  let initialSlug = $state('');
  let pendingNavAction = $state<(() => void) | null>(null);
  let editorGen = 0;
  let previewEl: HTMLDivElement | null = $state(null);
  let copyMenuOpen = $state(false);
  let saveMenuOpen = $state(false);
  let copied = $state(false);
  let exporting = $state(false);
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

  async function waitRenderSettle(): Promise<void> {
    await Promise.resolve();
    if (typeof requestAnimationFrame === 'function') {
      await new Promise<void>((resolve) => requestAnimationFrame(() => resolve()));
      await new Promise<void>((resolve) => requestAnimationFrame(() => resolve()));
      return;
    }
    await new Promise<void>((resolve) => setTimeout(resolve, 16));
  }

  async function withRenderedHandoffSource<T>(fn: (source: HTMLElement) => Promise<T>): Promise<T> {
    if (previewMode && previewEl) {
      await Promise.resolve();
      await renderVisualsInContainer(previewEl, { heightPx: 240 });
      await waitRenderSettle();
      return await fn(previewEl);
    }
    const host = document.createElement('div');
    host.className = 'preview-pane md-body handoff-export-stage';
    host.setAttribute('aria-hidden', 'true');
    host.style.cssText =
      'position:fixed;left:-100000px;top:0;width:760px;padding:0;margin:0;pointer-events:none;opacity:0;z-index:-1;background:#ffffff;';
    host.innerHTML = renderMarkdown(content);
    document.body.appendChild(host);
    try {
      await renderVisualsInContainer(host, { heightPx: 240 });
      await waitRenderSettle();
      return await fn(host);
    } finally {
      destroyVisualsInContainer(host);
      host.remove();
    }
  }

  async function exportHandoff(format: ExportFormat) {
    saveMenuOpen = false;
    if (!content || exporting || !onExportContent) return;
    exporting = true;
    try {
      const titleHint = title || slug || 'handoff';
      await withRenderedHandoffSource(async (src) => {
        await onExportContent(format, src, titleHint);
      });
    } finally {
      exporting = false;
    }
  }

  async function copyHandoffMode(kind: 'rich' | 'plain' | 'raw') {
    copyMenuOpen = false;
    if (!content) return;
    try {
      if (kind === 'raw') {
        await copyMarkdownRaw(content);
      } else if (kind === 'plain') {
        await withRenderedHandoffSource((src) => copyPlainTextPreservingTables(src, content));
      } else {
        await withRenderedHandoffSource((src) => copyRichHTML(src, content));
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
  let savedTitle = $state('');
  let externalDrift = $state(false);
  let previewMode = $state(false);
  let saving = $state(false);
  let statusMsg = $state('');
  let errorMsg = $state('');
  let conflictModalOpen = $state(false);
  let deleteModalOpen = $state(false);
  let deleteConflictModalOpen = $state(false);
  let lastResetHash = '';

  $effect(() => {
    const hash = workspaceHash;
    if (hash !== lastResetHash) {
      lastResetHash = hash;
      editorGen++;
      mode = 'list';
      slug = '';
      initialSlug = '';
      title = '';
      content = '';
      selectedDocId = '';
      selectedRelPath = '';
      expectedSha = '';
      savedContent = '';
      savedTitle = '';
      externalDrift = false;
      previewMode = false;
      saving = false;
      statusMsg = '';
      errorMsg = '';
      pendingNavAction = null;
      conflictModalOpen = false;
      deleteModalOpen = false;
      deleteConflictModalOpen = false;
    }
  });

  let slugValid = $derived(SLUG_REGEX.test(slug));
  let isDirty = $derived(
    isHandoffDirty({
      mode,
      title,
      savedTitle,
      content,
      savedContent,
      slug,
      initialSlug,
    })
  );
  $effect(() => {
    onDirtyChange?.(isDirty);
  });
  $effect(() => {
    onSavingChange?.(saving);
  });
  let todayPrefix = $derived.by(() => {
    const d = new Date();
    const y = d.getFullYear();
    const m = String(d.getMonth() + 1).padStart(2, '0');
    const day = String(d.getDate()).padStart(2, '0');
    return `${y}-${m}-${day}_`;
  });

  $effect(() => {
    if (open && incomingDraft) {
      const nextDraft = incomingDraft;
      onClearDraft();
      requestHandoffNav(() => {
        editorGen++;
        mode = 'new';
        const nextSlug = nextDraft.slug || 'session-handoff';
        slug = nextSlug;
        initialSlug = nextSlug;
        title = nextDraft.title || '';
        content = nextDraft.content || '';
        savedContent = '';
        savedTitle = '';
        selectedDocId = '';
        selectedRelPath = '';
        previewMode = false;
        pendingNavAction = null;
        errorMsg = '';
        statusMsg = '대화 내용을 기반으로 초안을 불러왔습니다.';
      });
    }
  });

  $effect(() => {
    if (open && openDocId) {
      const targetId = openDocId;
      onClearOpenDocId?.();
      if (mode === 'edit' && selectedDocId === targetId) {
        pendingNavAction = null;
        return;
      }
      requestHandoffNav(() => {
        void doOpenExistingDoc(targetId);
      });
    }
  });

  function requestHandoffNav(actionFn: () => void, forceDiscard = false) {
    const decision = resolveHandoffNav({
      saving,
      dirty: isDirty,
      forceDiscard,
    });
    if (decision === 'blocked_saving') return;
    if (decision === 'confirm_dirty') {
      pendingNavAction = actionFn;
      return;
    }
    pendingNavAction = null;
    actionFn();
  }

  function resetEditorToList() {
    editorGen++;
    pendingNavAction = null;
    mode = 'list';
    slug = '';
    initialSlug = '';
    title = '';
    content = '';
    savedTitle = '';
    savedContent = '';
    selectedDocId = '';
    selectedRelPath = '';
    expectedSha = '';
    externalDrift = false;
    previewMode = false;
    errorMsg = '';
    statusMsg = '';
  }

  export function requestLeave(actionFn: () => void) {
    requestHandoffNav(() => {
      if (isDirty) {
        resetEditorToList();
      }
      actionFn();
    });
  }

  export function handleEscape(onAllowClose: () => void) {
    if (copyMenuOpen || saveMenuOpen) {
      copyMenuOpen = false;
      saveMenuOpen = false;
      return;
    }
    if (conflictModalOpen || deleteModalOpen || deleteConflictModalOpen) {
      if (!saving) {
        conflictModalOpen = false;
        deleteModalOpen = false;
        deleteConflictModalOpen = false;
      }
      return;
    }
    if (pendingNavAction) {
      if (!saving) {
        pendingNavAction = null;
      }
      return;
    }
    if (saving) return;
    onAllowClose();
  }

  export function dismissTransientOverlays() {
    if (copyMenuOpen || saveMenuOpen) {
      copyMenuOpen = false;
      saveMenuOpen = false;
      return;
    }
    if (conflictModalOpen || deleteModalOpen || deleteConflictModalOpen) {
      if (!saving) {
        conflictModalOpen = false;
        deleteModalOpen = false;
        deleteConflictModalOpen = false;
      }
      return;
    }
    if (pendingNavAction && !saving) {
      pendingNavAction = null;
    }
  }

  function doStartNewDoc() {
    editorGen++;
    pendingNavAction = null;
    mode = 'new';
    slug = 'review-notes';
    initialSlug = 'review-notes';
    title = '';
    const template = '## 1. 관찰된 사실\n- \n\n## 2. 권장 변경 사항\n1. \n';
    content = template;
    savedContent = template;
    savedTitle = '';
    selectedDocId = '';
    selectedRelPath = '';
    externalDrift = false;
    previewMode = false;
    errorMsg = '';
    statusMsg = '';
  }

  function startNewDoc() {
    requestHandoffNav(doStartNewDoc);
  }

  async function doOpenExistingDoc(docId: string) {
    if (saving) return;
    const gen = ++editorGen;
    pendingNavAction = null;
    errorMsg = '';
    statusMsg = '';
    try {
      const detail = await bridge.handoff.ReadHandoffDoc(docId);
      if (!shouldApplyHandoffRead({ gen, currentGen: editorGen, open })) {
        return;
      }
      mode = 'edit';
      selectedDocId = detail.docId;
      selectedRelPath = detail.relPath;
      title = detail.title;
      content = detail.content;
      savedTitle = detail.title;
      savedContent = detail.content;
      initialSlug = '';
      expectedSha = detail.sha256;
      externalDrift = detail.externalDrift;
      previewMode = false;
    } catch (err) {
      if (!shouldApplyHandoffRead({ gen, currentGen: editorGen, open })) {
        return;
      }
      errorMsg = extractErrorMessage(err);
    }
  }

  function openExistingDoc(docId: string) {
    requestHandoffNav(() => {
      void doOpenExistingDoc(docId);
    });
  }

  async function createDoc() {
    if (!slugValid || content.trim() === '' || saving) return;
    const reqGen = editorGen;
    const submittedTitle = title;
    const submittedContent = content;
    saving = true;
    errorMsg = '';
    statusMsg = '';
    try {
      const created = await bridge.handoff.CreateHandoffDoc({
        slug,
        title: submittedTitle,
        content: submittedContent,
      });
      if (reqGen !== editorGen) return;
      mode = 'edit';
      selectedDocId = created.docId;
      selectedRelPath = created.relPath;
      savedTitle = created.title;
      savedContent = created.content;
      if (title === submittedTitle) {
        title = created.title;
      }
      if (content === submittedContent) {
        content = created.content;
      }
      initialSlug = '';
      pendingNavAction = null;
      expectedSha = created.sha256;
      externalDrift = false;
      statusMsg = `생성됨: ${created.relPath}`;
      onDocsChanged();
    } catch (err) {
      if (reqGen !== editorGen) return;
      const msg = extractErrorMessage(err);
      if (msg.includes('ERR_HANDOFF_EXISTS') || msg.toLowerCase().includes('already exists')) {
        errorMsg = `오늘 날짜로 동일한 slug("${slug}")의 Hand-off 문서가 이미 존재합니다. slug를 변경(예: ${slug}-2)해 새 문서를 만들거나, 왼쪽 목록에서 기존 문서를 선택해 수정하세요.`;
      } else {
        errorMsg = msg;
      }
    } finally {
      if (reqGen === editorGen) {
        saving = false;
      }
    }
  }

  async function saveEdit(forceAfterConflict: boolean) {
    if (!selectedDocId || saving) return;
    const reqGen = editorGen;
    const submittedTitle = title;
    const submittedContent = content;
    saving = true;
    errorMsg = '';
    statusMsg = '';
    try {
      const updated = await bridge.handoff.UpdateHandoffDoc({
        docId: selectedDocId,
        title: submittedTitle,
        content: submittedContent,
        expectedSha256: expectedSha,
        forceAfterConflict,
      });
      if (reqGen !== editorGen) return;
      savedTitle = updated.title;
      savedContent = updated.content;
      if (title === submittedTitle) {
        title = updated.title;
      }
      if (content === submittedContent) {
        content = updated.content;
      }
      initialSlug = '';
      pendingNavAction = null;
      expectedSha = updated.sha256;
      externalDrift = false;
      conflictModalOpen = false;
      statusMsg = '저장되었습니다.';
      onDocsChanged();
    } catch (err) {
      if (reqGen !== editorGen) return;
      const msg = extractErrorMessage(err);
      if (msg.includes('modified externally') || msg.includes('ERR_HANDOFF_CONFLICT')) {
        conflictModalOpen = true;
      } else {
        errorMsg = msg;
      }
    } finally {
      if (reqGen === editorGen) {
        saving = false;
      }
    }
  }

  async function deleteDoc(forceAfterConflict = false) {
    if (!selectedDocId || saving) return;
    const reqGen = editorGen;
    saving = true;
    errorMsg = '';
    statusMsg = '';
    try {
      if (forceAfterConflict) {
        await bridge.handoff.ForceDeleteHandoffDoc(selectedDocId);
      } else {
        await bridge.handoff.DeleteHandoffDoc(selectedDocId);
      }
      if (reqGen !== editorGen) return;
      deleteModalOpen = false;
      deleteConflictModalOpen = false;
      resetEditorToList();
      statusMsg = '소유 Hand-off 문서를 삭제했습니다.';
      onDocsChanged();
    } catch (err) {
      if (reqGen !== editorGen) return;
      deleteModalOpen = false;
      const msg = extractErrorMessage(err);
      if (
        !forceAfterConflict &&
        (msg.includes('modified externally') || msg.includes('ERR_HANDOFF_CONFLICT'))
      ) {
        deleteConflictModalOpen = true;
      } else {
        deleteConflictModalOpen = false;
        errorMsg = msg;
      }
    } finally {
      if (reqGen === editorGen) {
        saving = false;
      }
    }
  }

  async function openHandoffFolder() {
    errorMsg = '';
    try {
      await bridge.handoff.OpenHandoffFolder();
    } catch (err) {
      errorMsg = extractErrorMessage(err);
    }
  }
</script>

{#if open}
  {#if !docked}
    <button
      type="button"
      class="drawer-backdrop"
      aria-label="Hand-off 드로어 닫기"
      disabled={saving}
      onclick={() => {
        if (!saving) onClose();
      }}
    ></button>
  {/if}
  <aside class="drawer" class:is-docked={docked} aria-label="Hand-off 문서 관리" data-drawer="handoff">
    <header class="drawer-head">
      <div class="head-title">
        <span class="title-main">Hand-off</span>
        <span class="dir-chip mono">{isRemote ? 'remote_handoffs/' : '_codementor_handoff/'}</span>
      </div>
      <div class="head-actions">
        {#if mode !== 'list'}
          <button
            type="button"
            class="sm-btn"
            disabled={saving}
            onclick={() => requestHandoffNav(resetEditorToList)}
          >
            목록
          </button>
        {/if}
        <button type="button" class="sm-btn primary" disabled={saving || !workspaceHash} onclick={startNewDoc}>+ 새 문서</button>
        {#if !docked}
          <button
            type="button"
            class="sm-btn"
            disabled={saving}
            onclick={() => {
              if (!saving) onClose();
            }}
          >
            닫기
          </button>
        {/if}
      </div>
    </header>

    {#if isRemote}
      <div class="remote-ho-banner">
        <span class="remote-ho-text">로컬 앱 보관함 저장 (레포 무오염)</span>
        <button type="button" class="sm-btn" onclick={openHandoffFolder}>폴더 열기</button>
      </div>
    {/if}

    {#if pendingNavAction}
      <div class="confirm-bar" role="alertdialog" aria-label="미저장 변경 확인">
        <span>저장되지 않은 변경이 있습니다. 버리고 이동할까요?</span>
        <div class="confirm-actions">
          <button
            type="button"
            class="sm-btn"
            disabled={saving}
            onclick={() => (pendingNavAction = null)}
          >
            계속 편집
          </button>
          <button
            type="button"
            class="sm-btn danger-outline"
            disabled={saving}
            onclick={() => {
              const act = pendingNavAction;
              pendingNavAction = null;
              act?.();
            }}
          >
            변경 버리기
          </button>
        </div>
      </div>
    {/if}

    {#if errorMsg}
      <div class="banner err" role="alert">{errorMsg}</div>
    {/if}
    {#if statusMsg}
      <div class="banner ok" role="status">{statusMsg}</div>
    {/if}

    {#if mode === 'list'}
      <div class="list-scroll">
        <div class="policy-note">
          CodeMentor가 생성한(<code>O_EXCL</code>) 소유 문서만 이 목록에 표시되며 수정 가능합니다.
        </div>
        {#if !workspaceHash}
          <div class="empty-docs">
            폴더 또는 원격 레포를 연결하면 <code>_codementor_handoff/</code> 문서를 관리할 수 있습니다.
          </div>
        {:else if docs.length === 0}
          <div class="empty-docs">
            아직 생성된 Hand-off 문서가 없습니다.<br />
            우측 상단 <strong>+ 새 문서</strong> 또는 답변 하단 <strong>Hand-off 초안 ↗</strong>을 사용하세요.
          </div>
        {:else}
          {#each docs as d (d.docId)}
            <button type="button" class="doc-card" onclick={() => openExistingDoc(d.docId)}>
              <div class="doc-top">
                <span class="doc-title">{d.title || d.fileName}</span>
                {#if d.externalDrift}
                  <span class="drift-badge mono">EXTERNAL EDIT</span>
                {/if}
              </div>
              <div class="doc-sub mono">{d.relPath}</div>
            </button>
          {/each}
        {/if}
      </div>
    {:else}
      <div class="editor-body">
        {#if mode === 'new'}
          <label class="field">
            <span class="field-lbl">파일명 슬러그 (소문자·숫자·-·_, 2~49자)</span>
            <div class="slug-wrap">
              <span class="slug-prefix mono">{todayPrefix}</span>
              <input
                type="text"
                class="mono slug-input"
                placeholder="auth-review"
                disabled={saving}
                bind:value={slug}
              />
              <span class="slug-ext mono">.md</span>
            </div>
            {#if !slugValid}
              <span class="field-err">영문 소문자/숫자로 시작하는 2~49자(-, _ 허용)만 가능합니다.</span>
            {/if}
          </label>
        {:else}
          <div class="edit-meta mono">
            <span>{selectedRelPath}</span>
            {#if externalDrift}
              <span class="drift-badge">외부 수정 감지됨</span>
            {/if}
          </div>
        {/if}

        <label class="field">
          <span class="field-lbl">문서 제목</span>
          <input type="text" placeholder="예: 인증 미들웨어 개선 Hand-off" bind:value={title} />
        </label>

        <div class="editor-toolbar">
          <div class="tab-pair">
            <button
              type="button"
              class="sm-btn"
              class:active={!previewMode}
              onclick={() => (previewMode = false)}
            >
              편집
            </button>
            <button
              type="button"
              class="sm-btn"
              class:active={previewMode}
              onclick={() => (previewMode = true)}
            >
              미리보기
            </button>
            <div class="copy-menu-wrap">
              <button
                type="button"
                class="sm-btn"
                disabled={!content}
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
                  <button type="button" role="menuitem" onclick={() => void copyHandoffMode('rich')}>
                    서식 복사 (Word·Notion)
                  </button>
                  <button type="button" role="menuitem" onclick={() => void copyHandoffMode('plain')}>
                    텍스트 복사 (표 정렬)
                  </button>
                  <button type="button" role="menuitem" onclick={() => void copyHandoffMode('raw')}>
                    Markdown 원문
                  </button>
                </div>
              {/if}
            </div>
            {#if onExportContent}
              <div class="copy-menu-wrap">
                <button
                  type="button"
                  class="sm-btn"
                  disabled={!content || exporting}
                  aria-expanded={saveMenuOpen}
                  onclick={(e) => {
                    e.stopPropagation();
                    copyMenuOpen = false;
                    saveMenuOpen = !saveMenuOpen;
                  }}
                >
                  {exporting ? '저장 준비 중...' : '저장 ▾'}
                </button>
                {#if saveMenuOpen}
                  <div class="copy-menu" role="menu">
                    <button
                      type="button"
                      role="menuitem"
                      disabled={exporting}
                      onclick={() => void exportHandoff('docx')}
                    >
                      Word 문서 (.docx)
                    </button>
                    <button
                      type="button"
                      role="menuitem"
                      disabled={exporting}
                      onclick={() => void exportHandoff('pdf')}
                    >
                      PDF 문서 (.pdf)
                    </button>
                    <button
                      type="button"
                      role="menuitem"
                      disabled={exporting}
                      onclick={() => void exportHandoff('png')}
                    >
                      PNG 이미지 (.png)
                    </button>
                    <button
                      type="button"
                      role="menuitem"
                      disabled={exporting}
                      onclick={() => void exportHandoff('jpg')}
                    >
                      JPG 이미지 (.jpg)
                    </button>
                  </div>
                {/if}
              </div>
            {/if}
          </div>
          {#if mode === 'new'}
            <button
              type="button"
              class="sm-btn primary"
              disabled={!slugValid || content.trim() === '' || saving}
              onclick={createDoc}
            >
              {saving ? '생성 중...' : '새 문서 생성'}
            </button>
          {:else}
            <div class="toolbar-actions">
              <button
                type="button"
                class="sm-btn danger-outline"
                disabled={saving}
                onclick={() => (deleteModalOpen = true)}
              >
                삭제
              </button>
              <button
                type="button"
                class="sm-btn primary"
                disabled={!isDirty || saving}
                onclick={() => saveEdit(false)}
              >
                {saving ? '저장 중...' : '저장'}
              </button>
            </div>
          {/if}
        </div>

        {#if previewMode}
          <div
            bind:this={previewEl}
            class="preview-pane md-body"
            data-selectable-content="true"
            use:enhanceRichMarkdown={{ contentKey: content, isStreaming: false, onZoom: onZoomVisual, onExportBlock }}
          >
            <!-- eslint-disable-next-line svelte/no-at-html-tags -->
            {@html renderMarkdown(content)}
          </div>
        {:else}
          <textarea class="md-editor mono" bind:value={content}></textarea>
        {/if}
      </div>
    {/if}
  </aside>
{/if}

{#if conflictModalOpen}
  <div class="modal-backdrop" role="dialog" aria-modal="true" aria-label="문서 충돌 확인">
    <div class="modal-box">
      <h3>외부 편집 충돌 감지</h3>
      <p>
        이 Hand-off 파일이 CodeMentor 외부에서 수정되었습니다. 현재 편집 중인 내용으로 덮어쓰시겠습니까?
      </p>
      <div class="modal-actions">
        <button type="button" class="sm-btn" onclick={() => (conflictModalOpen = false)}>취소</button>
        <button type="button" class="sm-btn danger" onclick={() => saveEdit(true)}>
          외부 변경 덮어쓰기
        </button>
      </div>
    </div>
  </div>
{/if}

{#if deleteModalOpen}
  <div class="modal-backdrop" role="dialog" aria-modal="true" aria-label="문서 삭제 확인">
    <div class="modal-box">
      <h3>Hand-off 문서 삭제</h3>
      <p>
        CodeMentor가 생성한 <code>{selectedRelPath}</code> 문서를 삭제합니다. 계속하시겠습니까?
      </p>
      <div class="modal-actions">
        <button type="button" class="sm-btn" disabled={saving} onclick={() => (deleteModalOpen = false)}>
          취소
        </button>
        <button type="button" class="sm-btn danger" disabled={saving} onclick={() => deleteDoc(false)}>
          {saving ? '삭제 중...' : '삭제 확인'}
        </button>
      </div>
    </div>
  </div>
{/if}

{#if deleteConflictModalOpen}
  <div class="modal-backdrop" role="dialog" aria-modal="true" aria-label="외부 수정 문서 삭제 확인">
    <div class="modal-box">
      <h3>외부 수정 감지됨 — 삭제 확인</h3>
      <p>
        <code>{selectedRelPath}</code> 파일이 외부에서 수정되어 기록된 해시와 일치하지 않습니다. 그래도 삭제하시겠습니까?
      </p>
      <div class="modal-actions">
        <button
          type="button"
          class="sm-btn"
          disabled={saving}
          onclick={() => (deleteConflictModalOpen = false)}
        >
          취소
        </button>
        <button type="button" class="sm-btn danger" disabled={saving} onclick={() => deleteDoc(true)}>
          {saving ? '삭제 중...' : '강제 삭제 확인'}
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
    min-width: 0;
  }

  .title-main {
    font-weight: 700;
    font-size: 13px;
  }

  .dir-chip {
    font-size: 10px;
    padding: 1px 5px;
    background: var(--bg-subtle);
    color: var(--ink-secondary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .head-actions {
    display: flex;
    gap: 4px;
    flex-shrink: 0;
  }

  .sm-btn {
    height: 24px;
    padding: 0 8px;
    font-size: 11px;
    background: var(--bg-surface);
    border: 1px solid var(--border-hairline);
    color: var(--ink-secondary);
  }

  .sm-btn.active {
    background: var(--accent-tint);
    border-color: var(--accent-primary);
    color: var(--accent-primary);
    font-weight: 600;
  }

  .sm-btn.primary {
    background: var(--accent-primary);
    border-color: var(--accent-primary);
    color: var(--ink-on-accent);
    font-weight: 600;
  }

  .sm-btn.danger {
    background: var(--status-err-ink);
    border-color: var(--status-err-ink);
    color: var(--ink-on-accent);
  }

  .sm-btn.danger-outline {
    color: var(--status-err-ink);
    border-color: #e8b4b0;
  }

  .sm-btn.danger-outline:hover:not(:disabled) {
    background: var(--status-err-bg);
    border-color: var(--status-err-ink);
  }

  .remote-ho-banner {
    padding: 6px var(--space-3);
    background: var(--accent-tint);
    border-bottom: 1px solid var(--border-hairline);
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
    font-size: 11px;
    color: var(--accent-primary);
    font-weight: 600;
  }

  .remote-ho-text {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }

  .toolbar-actions {
    display: flex;
    gap: 4px;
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

  .banner.ok {
    background: var(--status-ro-bg);
    color: var(--status-ro-ink);
  }

  .confirm-bar {
    padding: 7px var(--space-3);
    background: var(--status-warn-bg);
    color: var(--status-warn-ink);
    border-bottom: 1px solid #f0d7a8;
    display: flex;
    flex-direction: column;
    gap: 6px;
    font-size: 11px;
    font-weight: 600;
  }

  .confirm-actions {
    display: flex;
    gap: 6px;
    justify-content: flex-end;
  }

  .list-scroll {
    flex: 1;
    overflow-y: auto;
    padding: 10px var(--space-3);
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .policy-note {
    padding: 6px 8px;
    background: var(--bg-canvas);
    border: 1px solid var(--border-hairline);
    font-size: 11px;
    color: var(--ink-secondary);
  }

  .empty-docs {
    padding: 20px 8px;
    text-align: center;
    font-size: 12px;
    color: var(--ink-muted);
  }

  .doc-card {
    text-align: left;
    padding: 8px 10px;
    background: var(--bg-canvas);
    border: 1px solid var(--border-hairline);
    display: flex;
    flex-direction: column;
    gap: 3px;
  }

  .doc-card:hover {
    border-color: var(--accent-primary);
  }

  .doc-top {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 6px;
  }

  .doc-title {
    font-weight: 600;
    font-size: 12.5px;
    color: var(--ink-primary);
  }

  .doc-sub {
    font-size: 10.5px;
    color: var(--ink-muted);
  }

  .drift-badge {
    padding: 1px 4px;
    font-size: 9.5px;
    font-weight: 700;
    background: var(--status-warn-bg);
    color: var(--status-warn-ink);
  }

  .editor-body {
    flex: 1;
    min-height: 0;
    padding: 10px var(--space-3);
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  .field-lbl {
    font-size: 11px;
    font-weight: 600;
    color: var(--ink-secondary);
  }

  .field input {
    height: 28px;
    padding: 0 8px;
    border: 1px solid var(--border-hairline);
    background: var(--bg-canvas);
    font-size: 12px;
  }

  .slug-wrap {
    display: flex;
    align-items: center;
    border: 1px solid var(--border-hairline);
    background: var(--bg-canvas);
  }

  .slug-prefix,
  .slug-ext {
    padding: 0 6px;
    font-size: 11px;
    color: var(--ink-muted);
    background: var(--bg-subtle);
    height: 28px;
    display: inline-flex;
    align-items: center;
  }

  .slug-input {
    flex: 1;
    border: 0 !important;
    background: transparent !important;
    min-width: 0;
  }

  .field-err {
    font-size: 10.5px;
    color: var(--status-err-ink);
  }

  .edit-meta {
    display: flex;
    justify-content: space-between;
    align-items: center;
    font-size: 11px;
    color: var(--ink-secondary);
  }

  .editor-toolbar {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    align-items: center;
    gap: 6px;
  }

  .tab-pair {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px;
  }

  .copy-menu-wrap {
    position: relative;
  }

  .copy-menu {
    position: absolute;
    top: calc(100% + 4px);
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

  .md-editor {
    flex: 1;
    min-height: 0;
    width: 100%;
    resize: none;
    padding: 8px;
    border: 1px solid var(--border-hairline);
    background: var(--bg-canvas);
    font-size: calc(12px * var(--content-scale, 1));
    line-height: 1.5;
  }

  .preview-pane {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: 10px;
    border: 1px solid var(--border-hairline);
    background: var(--bg-canvas);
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
