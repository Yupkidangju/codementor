<script lang="ts">
  import { untrack } from 'svelte';
  import type { SkillDraft, SkillMeta, SkillResourceMeta } from '../../bindings/codementor/internal/skills/models.js';
  import { bridge, extractErrorMessage } from '../lib/bridge.js';
  import {
    READONLY_TOOL_OPTIONS,
    buildSkillMarkdown,
    parseRawSkillMarkdown,
  } from '../lib/skillMarkdown.js';

  interface Props {
    open: boolean;
    initialDraft: SkillDraft | null;
    editingExisting: boolean;
    existingResources?: SkillResourceMeta[];
    hasWorkspace: boolean;
    hasActiveModel: boolean;
    onSaved: (meta: SkillMeta) => void | Promise<void>;
    onBusyChange?: (busy: boolean) => void;
    onClose: () => void;
  }

  let {
    open,
    initialDraft,
    editingExisting,
    existingResources = [],
    hasWorkspace,
    hasActiveModel,
    onSaved,
    onBusyChange,
    onClose,
  }: Props = $props();

  const SLUG_REGEX = /^[a-z0-9]+(?:-[a-z0-9]+)*$/;

  let aiPrompt = $state('');
  let includeProjectMap = $state(false);
  let refinePrompt = $state('');
  let viewMode = $state<'form' | 'raw'>('form');

  let initialSkillName = $state('');
  let nameInput = $state('');
  let descInput = $state('');
  let licenseInput = $state('');
  let compatInput = $state('');
  let allowedToolsInput = $state<string[]>(['list_dir', 'read_file', 'search_text']);
  let extraAllowedTools = $state<string[]>([]);
  let metadataMap = $state<Record<string, string> | null>(null);
  let bodyInput = $state('');
  let rawMarkdownInput = $state('');
  let lastFormSnapshot = $state('');
  let resourcesMap = $state<Record<string, string>>({});
  let deletedResources = $state<string[]>([]);

  let busy = $state(false);
  let errMsg = $state('');
  let infoMsg = $state('');
  let conflictOverwritePrompt = $state(false);
  let pendingEnableAfterSave = $state(false);

  $effect(() => {
    onBusyChange?.(busy);
  });

  function buildLocalRawMarkdown(): string {
    return buildSkillMarkdown({
      name: nameInput,
      description: descInput,
      license: licenseInput,
      compatibility: compatInput,
      allowedTools: allowedToolsInput,
      extraAllowedTools,
      metadata: metadataMap,
      body: bodyInput,
    });
  }

  function switchViewMode(target: 'form' | 'raw') {
    if (target === viewMode) return;
    if (target === 'raw') {
      const currentFormMD = buildLocalRawMarkdown();
      if (rawMarkdownInput.trim() === '' || currentFormMD !== lastFormSnapshot) {
        rawMarkdownInput = currentFormMD;
      }
      errMsg = '';
      viewMode = 'raw';
      return;
    }
    const parsed = parseRawSkillMarkdown(rawMarkdownInput, { allowUnknownKeys: false });
    if (!parsed.ok) {
      errMsg = parsed.error || 'SKILL.md 원문 파싱 오류';
      return;
    }
    nameInput = parsed.name;
    descInput = parsed.description;
    licenseInput = parsed.license;
    compatInput = parsed.compatibility;
    allowedToolsInput = parsed.allowedTools;
    extraAllowedTools = parsed.extraAllowedTools;
    metadataMap = parsed.metadata;
    bodyInput = parsed.body;
    lastFormSnapshot = buildLocalRawMarkdown();
    errMsg = '';
    viewMode = 'form';
  }

  let effectiveRawText = $derived(viewMode === 'raw' ? rawMarkdownInput : buildLocalRawMarkdown());
  let byteLength = $derived(new TextEncoder().encode(effectiveRawText).length);

  let validationErrors = $derived.by<string[]>(() => {
    const errs: string[] = [];
    if (viewMode === 'form') {
      const cleanName = nameInput.trim();
      if (!cleanName) {
        errs.push('name은 필수입니다.');
      } else if (cleanName.length > 64 || !SLUG_REGEX.test(cleanName)) {
        errs.push('name은 1~64자 소문자 케밥케이스(a-z, 0-9, -)여야 합니다.');
      }
      const cleanDesc = descInput.trim();
      if (!cleanDesc) {
        errs.push('description은 필수입니다.');
      } else if (cleanDesc.length > 1024) {
        errs.push('description은 1024자를 넘을 수 없습니다.');
      }
      if (compatInput.trim().length > 500) {
        errs.push('compatibility는 500자를 넘을 수 없습니다.');
      }
      if (!bodyInput.trim()) {
        errs.push('본문(Markdown)은 비워둘 수 없습니다.');
      }
    } else {
      const parsedRaw = parseRawSkillMarkdown(rawMarkdownInput, { allowUnknownKeys: true });
      if (!parsedRaw.ok) {
        errs.push(parsedRaw.error || 'SKILL.md YAML Frontmatter 형식을 확인하세요.');
      } else {
        const cleanName = parsedRaw.name.trim();
        if (!cleanName) {
          errs.push('name은 필수입니다.');
        } else if (cleanName.length > 64 || !SLUG_REGEX.test(cleanName)) {
          errs.push('name은 1~64자 소문자 케밥케이스(a-z, 0-9, -)여야 합니다.');
        }
        if (!parsedRaw.description.trim()) {
          errs.push('description은 필수입니다.');
        } else if (parsedRaw.description.trim().length > 1024) {
          errs.push('description은 1024자를 넘을 수 없습니다.');
        }
        if (parsedRaw.compatibility.trim().length > 500) {
          errs.push('compatibility는 500자를 넘을 수 없습니다.');
        }
        if (!parsedRaw.body.trim()) {
          errs.push('본문(Markdown)은 비워둘 수 없습니다.');
        }
      }
    }
    if (byteLength > 64 * 1024) {
      errs.push(`파일 크기(${byteLength} B)가 64 KiB 상한을 초과했습니다.`);
    }
    return errs;
  });

  let isValidDraft = $derived(validationErrors.length === 0);

  let wasOpen = false;
  $effect(() => {
    if (open && !wasOpen) {
      wasOpen = true;
      untrack(() => {
        applyDraftToState(initialDraft);
        lastFormSnapshot = buildLocalRawMarkdown();
        initialSkillName = editingExisting ? (initialDraft?.name ?? '').trim() : '';
        aiPrompt = '';
        includeProjectMap = false;
        refinePrompt = '';
        errMsg = '';
        infoMsg = '';
        conflictOverwritePrompt = false;
        pendingEnableAfterSave = false;
        deletedResources = Array.isArray(initialDraft?.deleteResources)
          ? [...initialDraft.deleteResources]
          : [];
        if (initialDraft?.rawMarkdown && initialDraft.rawMarkdown.trim() !== '') {
          const strict = parseRawSkillMarkdown(initialDraft.rawMarkdown, { allowUnknownKeys: false });
          if (!strict.ok) {
            viewMode = 'raw';
            infoMsg = '확장 Frontmatter 필드가 포함되어 있어 손실 방지를 위해 SKILL.md 원문 편집으로 열었습니다.';
          } else {
            viewMode = 'form';
          }
        } else {
          viewMode = 'form';
        }
      });
    } else if (!open && wasOpen) {
      wasOpen = false;
    }
  });

  function applyDraftToState(draft: SkillDraft | null) {
    if (!draft) {
      nameInput = '';
      descInput = '';
      licenseInput = '';
      compatInput = 'CodeMentor Read-Only';
      allowedToolsInput = ['list_dir', 'read_file', 'search_text'];
      extraAllowedTools = [];
      metadataMap = null;
      bodyInput = '';
      rawMarkdownInput = '';
      resourcesMap = {};
      deletedResources = [];
      return;
    }
    nameInput = draft.name ?? '';
    descInput = draft.description ?? '';
    licenseInput = draft.license ?? '';
    compatInput = draft.compatibility ?? '';
    const allowedKnownSet = new Set<string>(READONLY_TOOL_OPTIONS);
    const knownTools: string[] = [];
    const extraTools: string[] = [];
    for (const t of draft.allowedTools ?? []) {
      if (allowedKnownSet.has(t)) knownTools.push(t);
      else if (t.trim()) extraTools.push(t.trim());
    }
    allowedToolsInput = knownTools;
    extraAllowedTools = extraTools;
    metadataMap = draft.metadata
      ? Object.fromEntries(
          Object.entries(draft.metadata).filter((entry): entry is [string, string] => typeof entry[1] === 'string')
        )
      : null;
    bodyInput = draft.body ?? '';
    const cleanRes: Record<string, string> = {};
    if (draft.resources) {
      for (const [k, v] of Object.entries(draft.resources)) {
        if (v !== undefined) cleanRes[k] = v;
      }
    }
    resourcesMap = cleanRes;
    if (Array.isArray(draft.deleteResources)) {
      deletedResources = [...draft.deleteResources];
    }
    rawMarkdownInput = draft.rawMarkdown || buildLocalRawMarkdown();
    lastFormSnapshot = buildLocalRawMarkdown();
  }

  function toggleDeleteExistingResource(relPath: string) {
    if (deletedResources.includes(relPath)) {
      deletedResources = deletedResources.filter((p) => p !== relPath);
    } else {
      deletedResources = [...deletedResources, relPath];
    }
  }

  function buildDraftPayload(): SkillDraft {
    if (viewMode === 'raw') {
      return {
        name: '',
        description: '',
        body: '',
        resources: Object.keys(resourcesMap).length > 0 ? resourcesMap : null,
        deleteResources: deletedResources.length > 0 ? [...deletedResources] : null,
        rawMarkdown: rawMarkdownInput,
        valid: false,
      };
    }
    return {
      name: nameInput.trim(),
      description: descInput.trim(),
      license: licenseInput.trim(),
      compatibility: compatInput.trim(),
      metadata: metadataMap,
      allowedTools: [...allowedToolsInput, ...extraAllowedTools],
      body: bodyInput.trim(),
      resources: Object.keys(resourcesMap).length > 0 ? resourcesMap : null,
      deleteResources: deletedResources.length > 0 ? [...deletedResources] : null,
      rawMarkdown: buildLocalRawMarkdown(),
      valid: isValidDraft,
    };
  }

  function toggleTool(tool: string) {
    if (allowedToolsInput.includes(tool)) {
      allowedToolsInput = allowedToolsInput.filter((t) => t !== tool);
    } else {
      allowedToolsInput = [...allowedToolsInput, tool];
    }
  }

  async function handleGenerate() {
    if (busy || !hasActiveModel || !aiPrompt.trim()) return;
    busy = true;
    errMsg = '';
    infoMsg = '';
    conflictOverwritePrompt = false;
    try {
      const draft = await bridge.skills.GenerateSkillDraft(aiPrompt.trim(), includeProjectMap && hasWorkspace);
      applyDraftToState(draft);
      viewMode = 'form';
      if (draft.valid) {
        infoMsg = 'AI 초안을 생성했습니다. 검토 후 [저장]을 눌러 확정하세요 (아직 디스크에 저장되지 않음).';
      } else {
        errMsg = (draft.validationErrors ?? []).join('; ') || '생성된 초안에 규격 오류가 있어 수정이 필요합니다.';
      }
    } catch (err) {
      errMsg = extractErrorMessage(err);
    } finally {
      busy = false;
    }
  }

  async function handleRefine() {
    if (busy || !hasActiveModel || !refinePrompt.trim()) return;
    busy = true;
    errMsg = '';
    infoMsg = '';
    conflictOverwritePrompt = false;
    try {
      const refined = await bridge.skills.RefineSkillDraft(buildDraftPayload(), refinePrompt.trim());
      applyDraftToState(refined);
      refinePrompt = '';
      if (refined.valid) {
        infoMsg = '수정 요청을 반영해 초안을 업데이트했습니다 (미저장 상태).';
      } else {
        errMsg = (refined.validationErrors ?? []).join('; ');
      }
    } catch (err) {
      errMsg = extractErrorMessage(err);
    } finally {
      busy = false;
    }
  }

  async function handleSave(enableAfterSave: boolean, explicitOverwrite?: boolean) {
    if (busy) return;
    let targetName = nameInput.trim();
    if (viewMode === 'raw') {
      const parsed = parseRawSkillMarkdown(rawMarkdownInput, { allowUnknownKeys: true });
      if (!parsed.ok) {
        errMsg = parsed.error || 'SKILL.md 원문 Frontmatter 오류를 확인하세요.';
        return;
      }
      targetName = parsed.name.trim();
    }
    const isSameOriginalSkill =
      editingExisting &&
      initialSkillName !== '' &&
      targetName.toLowerCase() === initialSkillName.toLowerCase();
    const forceOverwrite = explicitOverwrite ?? isSameOriginalSkill;

    busy = true;
    errMsg = '';
    infoMsg = '';
    conflictOverwritePrompt = false;
    pendingEnableAfterSave = enableAfterSave;
    let saveSucceeded = false;
    let savedMeta: SkillMeta | null = null;
    try {
      savedMeta = await bridge.skills.SaveSkillDraft(buildDraftPayload(), forceOverwrite, enableAfterSave);
      saveSucceeded = true;
    } catch (err) {
      const msg = extractErrorMessage(err);
      errMsg = msg;
      if (msg.includes('ERR_SKILL_EXISTS') && !forceOverwrite) {
        conflictOverwritePrompt = true;
      }
    } finally {
      busy = false;
      onBusyChange?.(false);
    }
    if (saveSucceeded && savedMeta) {
      await onSaved(savedMeta);
      onClose();
    }
  }
</script>

{#if open}
  <button
    type="button"
    class="modal-backdrop"
    aria-label="스킬 작성 모달 닫기"
    disabled={busy}
    onclick={() => {
      if (!busy) onClose();
    }}
  ></button>
  <div class="skill-modal" role="dialog" aria-modal="true" aria-label="AI 스킬 만들기 및 편집" data-skill-modal="true" tabindex="-1">
    <header class="modal-head">
      <div class="head-title">
        <span class="title-main">{editingExisting ? 'SKILL.md 편집' : 'AI로 스킬 만들기'}</span>
        <span class="badge mono" class:valid={isValidDraft} class:invalid={!isValidDraft}>
          {isValidDraft ? '✓ 표준 규격 통과' : '⚠ 규격 확인'}
        </span>
      </div>
      <button type="button" class="sm-btn" disabled={busy} onclick={onClose}>닫기</button>
    </header>

    <div class="modal-scroll">
      {#if !editingExisting}
        <section class="box">
          <div class="box-head">
            <span>자연어로 초안 생성 (바이브 코딩)</span>
            <span class="mono muted">{hasActiveModel ? 'LLM 준비됨' : '모델 미설정'}</span>
          </div>
          <textarea
            rows="2"
            bind:value={aiPrompt}
            placeholder="예: Go HTTP 핸들러에서 입력 검증, 타임아웃, 에러 래핑 누락을 점검하는 리뷰 스킬 만들어줘"
          ></textarea>
          <label class="chk-row">
            <input type="checkbox" bind:checked={includeProjectMap} disabled={!hasWorkspace} />
            <span>현재 프로젝트 구조 맵(ProjectMap 요약)만 참고 {#if !hasWorkspace}(폴더 미연결){/if}</span>
          </label>
          <button
            type="button"
            class="sm-btn primary full-w"
            disabled={busy || !hasActiveModel || !aiPrompt.trim()}
            onclick={handleGenerate}
          >
            {busy ? '생성 중...' : 'AI 초안 생성 (디스크 미기록)'}
          </button>
        </section>
      {/if}

      {#if infoMsg}
        <div class="banner ok">{infoMsg}</div>
      {/if}
      {#if errMsg}
        <div class="banner err">{errMsg}</div>
      {/if}
      {#if validationErrors.length > 0}
        <div class="banner warn">
          {#each validationErrors as ve (ve)}
            <div>• {ve}</div>
          {/each}
        </div>
      {/if}
      {#if conflictOverwritePrompt}
        <div class="conflict-bar">
          <span>동일 이름의 스킬 폴더가 이미 존재합니다. 덮어쓸까요?</span>
          <button
            type="button"
            class="sm-btn warn-btn"
            disabled={busy}
            onclick={() => handleSave(pendingEnableAfterSave, true)}
          >
            {pendingEnableAfterSave ? '기존 스킬 덮어쓰기 후 켜기' : '기존 스킬 덮어쓰기'}
          </button>
        </div>
      {/if}

      <div class="mode-row">
        <div class="mode-tabs" role="tablist" aria-label="스킬 편집 모드">
          <button
            type="button"
            class="mode-tab"
            class:active={viewMode === 'form'}
            onclick={() => switchViewMode('form')}
          >
            구조 편집
          </button>
          <button
            type="button"
            class="mode-tab"
            class:active={viewMode === 'raw'}
            onclick={() => switchViewMode('raw')}
          >
            SKILL.md 원문
          </button>
        </div>
        <span class="mono muted">{byteLength} / 65536 B</span>
      </div>

      {#if viewMode === 'form'}
        <div class="two-col">
          <label class="field">
            <span class="field-lbl">name (폴더명 일치 · kebab-case)</span>
            <input
              type="text"
              class="mono"
              bind:value={nameInput}
              disabled={editingExisting}
              placeholder="go-security-review"
            />
          </label>
          <label class="field">
            <span class="field-lbl">license (선택)</span>
            <input type="text" class="mono" bind:value={licenseInput} placeholder="MIT" />
          </label>
        </div>

        <label class="field">
          <span class="field-lbl">description (언제/왜 쓸지 1~1024자)</span>
          <input type="text" bind:value={descInput} placeholder="이 스킬이 적용되는 상황과 목적을 요약하세요" />
        </label>

        <label class="field">
          <span class="field-lbl">compatibility (선택, ≤ 500자)</span>
          <input type="text" bind:value={compatInput} placeholder="CodeMentor Read-Only" />
        </label>

        <div class="field">
          <span class="field-lbl">allowed-tools (Read-Only 교집합 제한, 선택)</span>
          <div class="tools-wrap">
            {#each READONLY_TOOL_OPTIONS as tool (tool)}
              <label class="tool-pill mono">
                <input
                  type="checkbox"
                  checked={allowedToolsInput.includes(tool)}
                  onchange={() => toggleTool(tool)}
                />
                <span>{tool}</span>
              </label>
            {/each}
          </div>
        </div>

        <label class="field">
          <span class="field-lbl">지침 본문 (Markdown)</span>
          <textarea rows="7" class="mono body-ta" bind:value={bodyInput} placeholder="# 점검 절차&#10;1. ..."></textarea>
        </label>
      {:else}
        <label class="field">
          <span class="field-lbl">SKILL.md 전체 원문</span>
          <textarea rows="12" class="mono body-ta" bind:value={rawMarkdownInput}></textarea>
        </label>
      {/if}

      {#if editingExisting && existingResources.length > 0}
        <section class="box">
          <div class="res-head">
            <span class="field-lbl">기존 리소스 보존 ({existingResources.length}개)</span>
            <span class="muted">유지 항목(읽기 전용 scripts/ 포함)은 저장 시 그대로 보존됩니다.</span>
          </div>
          <div class="res-list">
            {#each existingResources as res (res.relPath)}
              {@const markedDelete = deletedResources.includes(res.relPath)}
              <div class="res-row" class:deleted={markedDelete}>
                <span class="res-path mono" title={res.relPath}>{res.relPath}</span>
                <span class="res-meta mono">{res.kind} · {res.sizeBytes}B</span>
                <button
                  type="button"
                  class="sm-btn {markedDelete ? '' : 'warn-btn'}"
                  disabled={busy}
                  onclick={() => toggleDeleteExistingResource(res.relPath)}
                >
                  {markedDelete ? '유지 복구' : '삭제 예정'}
                </button>
              </div>
            {/each}
          </div>
        </section>
      {/if}

      <section class="box">
        <span class="field-lbl">추가 수정 요청 (AI 바이브 다듬기)</span>
        <div class="inline-row">
          <input
            type="text"
            bind:value={refinePrompt}
            placeholder="예: 체크리스트와 Mermaid 예시 추가해줘"
          />
          <button
            type="button"
            class="sm-btn"
            disabled={busy || !hasActiveModel || !refinePrompt.trim()}
            onclick={handleRefine}
          >
            다듬기
          </button>
        </div>
      </section>
    </div>

    <footer class="modal-foot">
      <button type="button" class="sm-btn" disabled={busy} onclick={onClose}>취소</button>
      <div class="foot-right">
        <button
          type="button"
          class="sm-btn"
          disabled={busy || !isValidDraft}
          onclick={() => handleSave(false)}
        >
          저장
        </button>
        <button
          type="button"
          class="sm-btn primary"
          disabled={busy || !isValidDraft}
          onclick={() => handleSave(true)}
        >
          저장 후 바로 켜기
        </button>
      </div>
    </footer>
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

  .skill-modal {
    position: fixed;
    top: 50%;
    left: 50%;
    transform: translate(-50%, -50%);
    z-index: 70;
    width: min(392px, 94vw);
    max-height: 88vh;
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    box-shadow: var(--shadow-elevated);
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  .modal-head {
    height: 40px;
    padding: 0 var(--space-3);
    border-bottom: 1px solid var(--border-hairline);
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    flex-shrink: 0;
  }

  .head-title {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
  }

  .title-main {
    font-weight: 700;
    font-size: 12.5px;
    white-space: nowrap;
  }

  .badge {
    padding: 1px 5px;
    font-size: 9.5px;
    font-weight: 700;
    white-space: nowrap;
  }

  .badge.valid {
    background: var(--status-ro-bg);
    color: var(--status-ro-ink);
  }

  .badge.invalid {
    background: var(--status-warn-bg);
    color: var(--status-warn-ink);
  }

  .modal-scroll {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    overflow-x: hidden;
    padding: 10px var(--space-3);
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .box {
    border: 1px solid var(--border-hairline);
    background: var(--bg-canvas);
    padding: 8px;
    display: flex;
    flex-direction: column;
    gap: 6px;
    min-width: 0;
  }

  .box-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
    font-size: 11px;
    font-weight: 700;
  }

  .mode-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    font-size: 10.5px;
  }

  .mode-tabs {
    display: inline-flex;
    border: 1px solid var(--border-hairline);
    background: var(--bg-canvas);
  }

  .mode-tab {
    height: 24px;
    padding: 0 8px;
    border: 0;
    border-radius: 0;
    background: transparent;
    font-size: 11px;
    color: var(--ink-secondary);
  }

  .mode-tab.active {
    background: var(--bg-surface);
    color: var(--accent-primary);
    font-weight: 700;
  }

  .two-col {
    display: grid;
    grid-template-columns: minmax(0, 1.4fr) minmax(0, 1fr);
    gap: 6px;
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 3px;
    min-width: 0;
  }

  .field-lbl {
    font-size: 10.5px;
    color: var(--ink-secondary);
    font-weight: 600;
  }

  input[type='text'],
  textarea {
    width: 100%;
    min-width: 0;
    box-sizing: border-box;
    padding: 5px 7px;
    font-size: 11.5px;
    border: 1px solid var(--border-hairline);
    background: var(--bg-surface);
    color: var(--ink-primary);
    border-radius: var(--radius-xs);
  }

  .body-ta {
    resize: vertical;
    line-height: 1.45;
  }

  .tools-wrap {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
  }

  .tool-pill {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 2px 6px;
    font-size: 10px;
    border: 1px solid var(--border-hairline);
    background: var(--bg-canvas);
    color: var(--ink-secondary);
  }

  .chk-row {
    display: flex;
    align-items: flex-start;
    gap: 6px;
    font-size: 11px;
    color: var(--ink-secondary);
  }

  .inline-row {
    display: flex;
    gap: 6px;
    min-width: 0;
  }

  .inline-row input {
    flex: 1;
  }

  .sm-btn {
    height: 26px;
    padding: 0 9px;
    font-size: 11px;
    border: 1px solid var(--border-hairline);
    background: var(--bg-surface);
    color: var(--ink-primary);
    white-space: nowrap;
  }

  .sm-btn.primary {
    background: var(--accent-primary);
    border-color: var(--accent-primary);
    color: var(--ink-on-accent);
    font-weight: 600;
  }

  .sm-btn.warn-btn {
    border-color: var(--status-warn-ink);
    color: var(--status-warn-ink);
  }

  .sm-btn:disabled {
    opacity: 0.5;
  }

  .full-w {
    width: 100%;
  }

  .muted {
    color: var(--ink-muted);
    font-size: 10.5px;
  }

  .banner {
    padding: 6px 8px;
    font-size: 11px;
    border: 1px solid var(--border-hairline);
    word-break: break-word;
  }

  .banner.ok {
    background: var(--status-ro-bg);
    color: var(--status-ro-ink);
  }

  .banner.err {
    background: var(--status-err-bg);
    color: var(--status-err-ink);
  }

  .banner.warn {
    background: var(--status-warn-bg);
    color: var(--status-warn-ink);
  }

  .conflict-bar {
    padding: 6px 8px;
    background: var(--status-warn-bg);
    border: 1px solid #f0d7a8;
    font-size: 11px;
    display: flex;
    flex-direction: column;
    gap: 5px;
  }

  .modal-foot {
    padding: 8px var(--space-3);
    border-top: 1px solid var(--border-hairline);
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
    flex-shrink: 0;
    background: var(--bg-canvas);
  }

  .foot-right {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }

  .res-head {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    align-items: baseline;
    gap: 6px;
  }

  .res-list {
    display: flex;
    flex-direction: column;
    gap: 4px;
    max-height: 120px;
    overflow-y: auto;
  }

  .res-row {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 3px 6px;
    border: 1px solid var(--border-hairline);
    background: var(--bg-surface);
    font-size: 11px;
    min-width: 0;
  }

  .res-row.deleted {
    opacity: 0.65;
    background: var(--status-warn-bg);
  }

  .res-row.deleted .res-path {
    text-decoration: line-through;
  }

  .res-path {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .res-meta {
    color: var(--ink-muted);
    font-size: 10px;
    white-space: nowrap;
  }
</style>
