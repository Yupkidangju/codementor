import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { stripTypeScriptTypes } from 'node:module';
import {
  isSessionOpCurrent,
  shouldApplyModelFetch,
  isHandoffDirty,
  shouldApplyHandoffRead,
  resolveHandoffNav,
} from '../src/lib/asyncGuard.ts';
import { isIMEComposingKeyEvent } from '../src/lib/composerKeyGuard.ts';

function deferred() {
  let resolve;
  let reject;
  const promise = new Promise((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

async function testSessionSwitchBothOrders() {
  let wsSeq = 1;
  let wsHash = 'ws-a';
  let sessSeq = 0;
  let activeSessionId = '';
  const errors = [];

  async function loadSession(targetId, loader) {
    const myWsSeq = wsSeq;
    const myWsHash = wsHash;
    const mySessSeq = ++sessSeq;
    try {
      const loaded = await loader();
      if (
        !isSessionOpCurrent({
          wsSeq: myWsSeq,
          currentWsSeq: wsSeq,
          wsHash: myWsHash,
          currentWsHash: wsHash,
          sessSeq: mySessSeq,
          currentSessSeq: sessSeq,
        })
      ) {
        return false;
      }
      activeSessionId = loaded.sessionId;
      return true;
    } catch (err) {
      if (
        isSessionOpCurrent({
          wsSeq: myWsSeq,
          currentWsSeq: wsSeq,
          wsHash: myWsHash,
          currentWsHash: wsHash,
          sessSeq: mySessSeq,
          currentSessSeq: sessSeq,
        })
      ) {
        errors.push(err.message);
      }
      return false;
    }
  }

  // Normal control: single ordered load
  const okSingle = await loadSession('s0', async () => ({ sessionId: 's0' }));
  assert.equal(okSingle, true);
  assert.equal(activeSessionId, 's0');

  // FE-PROBE-01 (slow A then fast B -> A resolves after B): B must stay active
  const dA = deferred();
  const dB = deferred();
  const pA = loadSession('sA', () => dA.promise);
  const pB = loadSession('sB', () => dB.promise);
  dB.resolve({ sessionId: 'sB' });
  await pB;
  assert.equal(activeSessionId, 'sB');
  dA.resolve({ sessionId: 'sA' });
  const appliedA = await pA;
  assert.equal(appliedA, false);
  assert.equal(activeSessionId, 'sB');

  // Reverse reply order (fast C rejected/skipped before D resolves) + late error ignored
  const dC = deferred();
  const dD = deferred();
  const pC = loadSession('sC', () => dC.promise);
  const pD = loadSession('sD', () => dD.promise);
  dC.reject(new Error('stale session error'));
  dD.resolve({ sessionId: 'sD' });
  await Promise.all([pC, pD]);
  assert.equal(activeSessionId, 'sD');
  assert.deepEqual(errors, []);

  // Workspace switch while session load in flight invalidates in-flight session load
  const dE = deferred();
  const pE = loadSession('sE', () => dE.promise);
  wsSeq++;
  wsHash = 'ws-b';
  sessSeq++;
  activeSessionId = 's-ws-b';
  dE.resolve({ sessionId: 'sE' });
  await pE;
  assert.equal(activeSessionId, 's-ws-b');
}

async function testAttachmentAcrossSessionAndWorkspaceSwitch() {
  let wsSeq = 1;
  let wsHash = 'ws-1';
  let sessSeq = 1;
  let activeSessionId = 'sess-1';
  let attachmentOpSeq = 0;
  let attachedPaths = [];

  async function addAttachment(relPath, previewFn) {
    const myWsSeq = wsSeq;
    const myWsHash = wsHash;
    const mySessSeq = sessSeq;
    const mySessId = activeSessionId;
    const myAttachSeq = ++attachmentOpSeq;
    const next = [...attachedPaths, relPath];
    await previewFn(next);
    if (
      myAttachSeq !== attachmentOpSeq ||
      !isSessionOpCurrent({
        wsSeq: myWsSeq,
        currentWsSeq: wsSeq,
        wsHash: myWsHash,
        currentWsHash: wsHash,
        sessSeq: mySessSeq,
        currentSessSeq: sessSeq,
        expectedSessionId: mySessId,
        currentSessionId: activeSessionId,
      })
    ) {
      return false;
    }
    attachedPaths = next;
    return true;
  }

  function removeAttachment(relPath) {
    attachmentOpSeq++;
    attachedPaths = attachedPaths.filter((p) => p !== relPath);
  }

  // Normal control
  assert.equal(await addAttachment('ok.go', async () => {}), true);
  assert.deepEqual(attachedPaths, ['ok.go']);

  // FE-PROBE-02 case 1: slow attach A then remove A before resolve -> A must not resurrect
  const dAttachA = deferred();
  const pAttachA = addAttachment('a.go', () => dAttachA.promise);
  removeAttachment('a.go');
  dAttachA.resolve();
  assert.equal(await pAttachA, false);
  assert.deepEqual(attachedPaths, ['ok.go']);

  // FE-PROBE-02 case 2: attach B while switching session -> B must not attach into sess-2
  const dAttachB = deferred();
  const pAttachB = addAttachment('b.go', () => dAttachB.promise);
  sessSeq++;
  activeSessionId = 'sess-2';
  attachedPaths = [];
  dAttachB.resolve();
  assert.equal(await pAttachB, false);
  assert.deepEqual(attachedPaths, []);
}

async function testProviderModelFetchRace() {
  let modelFetchSeq = 0;
  let selectedProvider = 'gemini';
  let selectedModelID = 'gemini-init';
  let infoMsg = '';
  const cacheWrites = [];

  function switchProvider(p) {
    modelFetchSeq++;
    selectedProvider = p;
    selectedModelID = p === 'openai_compat' ? 'openai-cached' : 'gemini-init';
    infoMsg = '';
  }

  async function fetchModelsFor(reqProvider, fetcher) {
    const fetchSeq = ++modelFetchSeq;
    const models = await fetcher();
    // Background cache update must ALWAYS persist.
    cacheWrites.push(reqProvider);
    if (
      !shouldApplyModelFetch({
        fetchSeq,
        currentFetchSeq: modelFetchSeq,
        reqProvider,
        activeProvider: selectedProvider,
      })
    ) {
      return false;
    }
    selectedModelID = models[0];
    infoMsg = `${models.length} loaded`;
    return true;
  }

  // FE-PROBE-04: slow Gemini fetch then switch to OpenAI + fast OpenAI fetch
  const dGemini = deferred();
  const dOpenAI = deferred();
  const pGem = fetchModelsFor('gemini', () => dGemini.promise);
  switchProvider('openai_compat');
  const pOai = fetchModelsFor('openai_compat', () => dOpenAI.promise);

  dOpenAI.resolve(['gpt-5.4-codex']);
  assert.equal(await pOai, true);
  assert.equal(selectedProvider, 'openai_compat');
  assert.equal(selectedModelID, 'gpt-5.4-codex');

  dGemini.resolve(['gemini-stale']);
  assert.equal(await pGem, false);
  assert.equal(selectedModelID, 'gpt-5.4-codex');
  assert.equal(infoMsg, '1 loaded');
  assert.deepEqual(cacheWrites, ['openai_compat', 'gemini']);

  // Normal control: single provider fetch updates UI
  const okSingle = await fetchModelsFor('openai_compat', async () => ['gpt-5.4-pro']);
  assert.equal(okSingle, true);
  assert.equal(selectedModelID, 'gpt-5.4-pro');
}

async function testHandoffDraftOwnershipAndDirtyNav() {
  let editorGen = 0;
  let open = true;
  let saving = false;
  let mode = 'list';
  let slug = '';
  let initialSlug = '';
  let title = '';
  let savedTitle = '';
  let content = '';
  let savedContent = '';
  let selectedDocId = '';

  function startNewDoc() {
    if (saving) return false;
    editorGen++;
    mode = 'new';
    slug = 'review-notes';
    initialSlug = 'review-notes';
    title = '';
    savedTitle = '';
    content = 'template';
    savedContent = 'template';
    selectedDocId = '';
    return true;
  }

  async function openExistingDoc(docId, reader) {
    if (saving) return false;
    const gen = ++editorGen;
    const det = await reader(docId);
    if (!shouldApplyHandoffRead({ gen, currentGen: editorGen, open })) {
      return false;
    }
    mode = 'edit';
    selectedDocId = det.docId;
    title = det.title;
    savedTitle = det.title;
    content = det.content;
    savedContent = det.content;
    initialSlug = '';
    return true;
  }

  // FE-PROBE-06 case 1: slow ReadHandoffDoc(doc1) resolves AFTER startNewDoc() -> ignored
  const dDoc1 = deferred();
  const pDoc1 = openExistingDoc('doc-1', () => dDoc1.promise);
  assert.equal(startNewDoc(), true);
  dDoc1.resolve({ docId: 'doc-1', title: 'Old', content: 'old body' });
  assert.equal(await pDoc1, false);
  assert.equal(mode, 'new');
  assert.equal(selectedDocId, '');

  // FE-PROBE-06 case 2: slow doc1 then fast doc2 -> doc2 preserved
  const dSlow = deferred();
  const dFast = deferred();
  const pSlow = openExistingDoc('doc-slow', () => dSlow.promise);
  const pFast = openExistingDoc('doc-fast', () => dFast.promise);
  dFast.resolve({ docId: 'doc-fast', title: 'Fast', content: 'fast body' });
  assert.equal(await pFast, true);
  dSlow.resolve({ docId: 'doc-slow', title: 'Slow', content: 'slow body' });
  assert.equal(await pSlow, false);
  assert.equal(selectedDocId, 'doc-fast');

  // FE-PROBE-06 case 3: dirty edit prompts before discarding; saving locks navigation
  content = 'unsaved edit';
  const dirty = isHandoffDirty({
    mode: 'edit',
    title,
    savedTitle,
    content,
    savedContent,
    slug,
    initialSlug,
  });
  assert.equal(dirty, true);
  assert.equal(resolveHandoffNav({ saving: true, dirty: true }), 'blocked_saving');
  assert.equal(resolveHandoffNav({ saving: false, dirty: true }), 'confirm_dirty');
  assert.equal(resolveHandoffNav({ saving: false, dirty: true, forceDiscard: true }), 'proceed');
  assert.equal(resolveHandoffNav({ saving: false, dirty: false }), 'proceed');
}

function testKoreanIMEComposerGuard() {
  function simulateKeyDown(ev, localComposing, opts = { mentionOpen: false }) {
    let submitted = 0;
    let prevented = false;
    let mentionPicked = false;
    const wrapped = {
      ...ev,
      preventDefault() {
        prevented = true;
      },
    };
    if (isIMEComposingKeyEvent(wrapped, localComposing)) {
      return { submitted, prevented, mentionPicked, ignored: true };
    }
    if (opts.mentionOpen && (wrapped.key === 'Enter' || wrapped.key === 'Tab')) {
      wrapped.preventDefault();
      mentionPicked = true;
      return { submitted, prevented, mentionPicked, ignored: false };
    }
    if (wrapped.key === 'Enter' && !wrapped.shiftKey) {
      wrapped.preventDefault();
      submitted += 1;
    }
    return { submitted, prevented, mentionPicked, ignored: false };
  }

  // A15-DBG-004 failure modes: Korean Hangul composition must NOT submit or pick popover.
  for (const [label, ev, localComp] of [
    ['localComposing=true', { key: 'Enter', isComposing: false, keyCode: 13 }, true],
    ['ev.isComposing=true', { key: 'Enter', isComposing: true, keyCode: 13 }, false],
    ['key=Process', { key: 'Process', isComposing: false, keyCode: 13 }, false],
    ['keyCode=229', { key: 'Enter', isComposing: false, keyCode: 229 }, false],
  ]) {
    const res = simulateKeyDown(ev, localComp, { mentionOpen: true });
    assert.equal(res.ignored, true, `${label} should be ignored`);
    assert.equal(res.submitted, 0, `${label} must not submit`);
    assert.equal(res.mentionPicked, false, `${label} must not pick mention`);
    assert.equal(res.prevented, false, `${label} must not block IME key event`);
  }

  // Normal controls: committed Enter submits once; Shift+Enter adds newline without submit.
  const committed = simulateKeyDown({ key: 'Enter', isComposing: false, keyCode: 13, shiftKey: false }, false);
  assert.equal(committed.submitted, 1);
  assert.equal(committed.prevented, true);

  const newline = simulateKeyDown({ key: 'Enter', isComposing: false, keyCode: 13, shiftKey: true }, false);
  assert.equal(newline.submitted, 0);
  assert.equal(newline.prevented, false);
}

const frontendSrcRoot = path.resolve(import.meta.dirname, '../src');

function extractProductFn(relFile, name) {
  const source = fs.readFileSync(path.join(frontendSrcRoot, relFile), 'utf8').replaceAll('\r\n', '\n');
  const m = new RegExp(`  (?:export )?(?:async )?function ${name}\\(`).exec(source);
  assert.ok(m, `missing product function ${relFile}:${name}`);
  const end = source.indexOf('\n  }', m.index);
  assert.ok(end > m.index, `missing end brace for ${relFile}:${name}`);
  return source.slice(m.index, end + 4).replace(/^  export /, '  ');
}

function extractProductOnKeyDown() {
  const source = fs.readFileSync(path.join(frontendSrcRoot, 'App.svelte'), 'utf8').replaceAll('\r\n', '\n');
  const start = source.indexOf('    const onKeyDown = (ev: KeyboardEvent) => {');
  const end = source.indexOf('\n    };', start);
  assert.ok(start >= 0 && end > start, 'missing App.svelte onKeyDown binding');
  return source.slice(start, end + 7);
}

async function runStrippedTS(tsBody, extraScope = {}) {
  const stripped = stripTypeScriptTypes(`async function __run() {\n${tsBody}\n}`, { mode: 'strip' });
  const scope = {
    isSessionOpCurrent,
    shouldApplyModelFetch,
    isHandoffDirty,
    shouldApplyHandoffRead,
    resolveHandoffNav,
    isIMEComposingKeyEvent,
    ...extraScope,
  };
  return await new Function(...Object.keys(scope), `${stripped}\nreturn __run();`)(
    ...Object.values(scope)
  );
}

async function testProductConsecutiveAttachments() {
  const fns = [
    extractProductFn('App.svelte', 'refreshPreviewMeta'),
    extractProductFn('App.svelte', 'addAttachment'),
    extractProductFn('App.svelte', 'removeAttachment'),
    extractProductFn('App.svelte', 'toggleAttachment'),
    extractProductFn('App.svelte', 'clearWorkspaceUIState'),
  ].join('\n');

  // 1. Rapid consecutive A -> B in BOTH reply orders [0, 1] and [1, 0]
  for (const order of [[0, 1], [1, 0]]) {
    const res = await runStrippedTS(`
      let attachedPaths = [], plannedAttachments = [], attachmentBudget = {}, previewAttachmentError = '', serverBudget = null, errorBanner = '';
      let workspace = { workspaceHash: 'ws-a' }, activeSession = { sessionId: 'sess-a' };
      let legacyMigrationWarning = null, legacyMigrationBusy = false, fileTree = [], handoffDocs = [], sessions = [];
      let streamingMessage = null, skillDraftsByMsg = {}, handoffDraft = null, handoffOpenDocId = '', zoomVisual = null;
      let activeDrawer = 'files', workspaceOpSeq = 1, sessionOpSeq = 1, attachmentOpSeq = 0, previewReqSeq = 0;
      let turnProvider = 'openai_compat', turnModelId = 'model-a', config = { activeProvider: 'openai_compat' }, turnSpec = null;
      function invalidateBrowserCaptures() {}
      function extractErrorMessage(e) { return String(e); }
      function resolveClientBudget() { return { blocked: false }; }
      const waiters = [];
      const bridge = {
        workspace: {
          PreviewFileMetaForModel: async (p, m, paths) => new Promise((resolve) => waiters.push({ paths: [...paths], resolve }))
        }
      };
      ${fns}
      const pFirst = toggleAttachment('first.txt');
      const pSecond = toggleAttachment('second.txt');
      const requests = waiters.map((w) => w.paths);
      for (const idx of ${JSON.stringify(order)}) {
        waiters[idx].resolve({
          attachments: waiters[idx].paths.map((relPath) => ({ relPath })),
          budget: { totalCount: waiters[idx].paths.length }
        });
        await (idx === 0 ? pFirst : pSecond);
      }
      return { attachedPaths, plannedAttachments, attachmentBudget, requests };
    `);
    assert.deepEqual(res.requests, [['first.txt'], ['first.txt', 'second.txt']]);
    assert.deepEqual(res.attachedPaths, ['first.txt', 'second.txt'], `replyOrder=${order}`);
    assert.deepEqual(
      res.plannedAttachments.map((a) => a.relPath),
      ['first.txt', 'second.txt'],
      `plannedAttachments for replyOrder=${order}`
    );
    assert.equal(res.attachmentBudget.totalCount, 2);
  }

  // 2. Remove-before-reply, real workspace clear transition, and single-file failure rollback
  const ctrl = await runStrippedTS(`
    let attachedPaths = [], plannedAttachments = [], attachmentBudget = {}, previewAttachmentError = '', serverBudget = null, errorBanner = '';
    let workspace = { workspaceHash: 'ws-a' }, activeSession = { sessionId: 'sess-a' };
    let legacyMigrationWarning = null, legacyMigrationBusy = false, fileTree = [], handoffDocs = [], sessions = [];
    let streamingMessage = null, skillDraftsByMsg = {}, handoffDraft = null, handoffOpenDocId = '', zoomVisual = null;
    let activeDrawer = 'files', workspaceOpSeq = 1, sessionOpSeq = 1, attachmentOpSeq = 0, previewReqSeq = 0;
    let turnProvider = 'openai_compat', turnModelId = 'model-a', config = { activeProvider: 'openai_compat' }, turnSpec = null;
    function invalidateBrowserCaptures() {}
    function extractErrorMessage(e) { return e instanceof Error ? e.message : String(e); }
    function resolveClientBudget() { return { blocked: false }; }
    const waiters = [];
    let rejectBad = false;
    const bridge = {
      workspace: {
        PreviewFileMetaForModel: async (p, m, paths) => {
          if (rejectBad && paths.includes('bad.exe')) {
            throw new Error('blocked binary');
          }
          return new Promise((resolve) => waiters.push({ paths: [...paths], resolve }));
        }
      }
    };
    ${fns}

    // Remove before late resolve
    const pA = addAttachment('first.txt');
    await removeAttachment('first.txt');
    waiters[0].resolve({ attachments: [{ relPath: 'first.txt' }], budget: { totalCount: 1 } });
    await pA;
    const afterRemove = [...attachedPaths];

    // Workspace switch clears & blocks late resolve
    const pB = addAttachment('second.txt');
    workspaceOpSeq++;
    clearWorkspaceUIState();
    workspace = { workspaceHash: 'ws-b' };
    activeSession = { sessionId: 'sess-b' };
    waiters[1].resolve({ attachments: [{ relPath: 'second.txt' }], budget: { totalCount: 1 } });
    await pB;
    const afterWsSwitch = [...attachedPaths];

    // Add valid file then add rejected file -> rollback only rejected file and refresh valid preview
    const pGood = addAttachment('good.txt');
    waiters[2].resolve({ attachments: [{ relPath: 'good.txt' }], budget: { totalCount: 1 } });
    await pGood;
    rejectBad = true;
    const pBad = addAttachment('bad.exe');
    await pBad;
    const afterBadReject = [...attachedPaths];
    const errAfterBad = errorBanner;
    // Complete rollback refreshPreviewMeta(['good.txt'])
    waiters[3].resolve({ attachments: [{ relPath: 'good.txt' }], budget: { totalCount: 1 } });
    await Promise.resolve();
    await Promise.resolve();
    return { afterRemove, afterWsSwitch, afterBadReject, errAfterBad, plannedAfterRollback: plannedAttachments.map((x) => x.relPath) };
  `);
  assert.deepEqual(ctrl.afterRemove, []);
  assert.deepEqual(ctrl.afterWsSwitch, []);
  assert.deepEqual(ctrl.afterBadReject, ['good.txt']);
  assert.match(ctrl.errAfterBad, /blocked binary/);
  assert.deepEqual(ctrl.plannedAfterRollback, ['good.txt']);
}

async function testProductHandoffInFlightAndEscapeSwitchGuard() {
  const handoffFns = [
    extractProductFn('components/HandoffDrawer.svelte', 'requestHandoffNav'),
    extractProductFn('components/HandoffDrawer.svelte', 'resetEditorToList'),
    extractProductFn('components/HandoffDrawer.svelte', 'requestLeave'),
    extractProductFn('components/HandoffDrawer.svelte', 'handleEscape'),
    extractProductFn('components/HandoffDrawer.svelte', 'createDoc'),
    extractProductFn('components/HandoffDrawer.svelte', 'saveEdit'),
  ].join('\n');
  const appNavFns = [
    extractProductFn('App.svelte', 'navigateDrawer'),
    extractProductFn('App.svelte', 'toggleDrawer'),
    extractProductFn('App.svelte', 'openSettingsTab'),
  ].join('\n');
  const appKeyDown = extractProductOnKeyDown();

  const res = await runStrippedTS(`
    function extractErrorMessage(e) { return e instanceof Error ? e.message : String(e); }
    function onDocsChanged() {}

    let mode = 'new', slug = 'first-draft', initialSlug = 'first-draft', title = 'A title', content = 'A content';
    let selectedDocId = '', selectedRelPath = '', savedTitle = '', savedContent = '', expectedSha = '';
    let externalDrift = false, previewMode = false, errorMsg = '', statusMsg = '', saving = false, slugValid = true;
    let pendingNavAction = null, editorGen = 1;
    let copyMenuOpen = false, saveMenuOpen = false, conflictModalOpen = false, deleteModalOpen = false, deleteConflictModalOpen = false;
    let resolveCreate, resolveSave;
    const bridge = {
      handoff: {
        CreateHandoffDoc: async () => new Promise((r) => { resolveCreate = r; }),
        UpdateHandoffDoc: async () => new Promise((r) => { resolveSave = r; }),
      }
    };
    const isDirty = () => isHandoffDirty({ mode, title, savedTitle, content, savedContent, slug, initialSlug });
    ${handoffFns.replace(/\bdirty: isDirty\b/g, 'dirty: isDirty()').replace(/\bif \(isDirty\)/g, 'if (isDirty())')}

    let activeDrawer = 'handoff', settingsInitialTab = 'model', pendingBlockExport = null, zoomVisual = null;
    let remoteModalOpen = false, remoteModalBusy = false, skillAuthorOpen = false, skillAuthorBusy = false, settingsBusy = false;
    let contentScalePct = 100;
    async function changeContentScale() {}
    const handoffDrawerRef = { requestLeave, handleEscape };
    ${appNavFns}
    ${appKeyDown}

    // 1. In-flight createDoc preserves extra typing AND keeps isDirty=true
    const pCreate = createDoc();
    onKeyDown({ key: 'Escape', ctrlKey: false, metaKey: false, preventDefault() {} });
    const drawerDuringSavingEsc = activeDrawer;
    toggleDrawer('files');
    const drawerDuringSavingSwitch = activeDrawer;
    title = 'A title with more typing';
    content = 'A content plus unsaved sentence';
    resolveCreate({ docId: 'doc-1', relPath: '_codementor_handoff/2026-12-02_first-draft.md', title: 'A title', content: 'A content', sha256: 'sha-1' });
    await pCreate;
    const afterCreateTyping = { title, content, mode, dirty: isDirty(), selectedDocId };

    // 2. Global Escape & parent toggleDrawer trigger Handoff confirm_dirty guard when dirty
    onKeyDown({ key: 'Escape', ctrlKey: false, metaKey: false, preventDefault() {} });
    const drawerOnDirtyEsc = activeDrawer;
    const confirmOnDirtyEsc = typeof pendingNavAction === 'function';
    // Cancel pendingNavAction with Escape, then switch to 'files' and accept confirm bar
    onKeyDown({ key: 'Escape', ctrlKey: false, metaKey: false, preventDefault() {} });
    const clearedConfirmOnSecondEsc = pendingNavAction === null && activeDrawer === 'handoff';
    toggleDrawer('files');
    const drawerOnDirtySwitch = activeDrawer;
    const confirmOnDirtySwitch = typeof pendingNavAction === 'function';
    pendingNavAction();
    const drawerAfterConfirmSwitch = activeDrawer;

    // 3. Clean createDoc normal control accepts server normalization -> isDirty=false -> Escape closes cleanly
    activeDrawer = 'handoff';
    mode = 'new'; slug = 'clean-draft'; initialSlug = 'clean-draft'; title = ''; content = 'Body'; savedTitle = ''; savedContent = '';
    const pClean = createDoc();
    resolveCreate({ docId: 'doc-2', relPath: '_codementor_handoff/2026-12-02_clean-draft.md', title: 'Auto Title', content: 'Body', sha256: 'sha-2' });
    await pClean;
    const afterCleanCreate = { title, mode, dirty: isDirty() };
    onKeyDown({ key: 'Escape', ctrlKey: false, metaKey: false, preventDefault() {} });
    const drawerAfterCleanEsc = activeDrawer;

    return {
      drawerDuringSavingEsc,
      drawerDuringSavingSwitch,
      afterCreateTyping,
      drawerOnDirtyEsc,
      confirmOnDirtyEsc,
      clearedConfirmOnSecondEsc,
      drawerOnDirtySwitch,
      confirmOnDirtySwitch,
      drawerAfterConfirmSwitch,
      afterCleanCreate,
      drawerAfterCleanEsc,
    };
  `);

  assert.equal(res.drawerDuringSavingEsc, 'handoff');
  assert.equal(res.drawerDuringSavingSwitch, 'handoff');
  assert.equal(res.afterCreateTyping.title, 'A title with more typing');
  assert.equal(res.afterCreateTyping.content, 'A content plus unsaved sentence');
  assert.equal(res.afterCreateTyping.mode, 'edit');
  assert.equal(res.afterCreateTyping.dirty, true);
  assert.equal(res.drawerOnDirtyEsc, 'handoff');
  assert.equal(res.confirmOnDirtyEsc, true);
  assert.equal(res.clearedConfirmOnSecondEsc, true);
  assert.equal(res.drawerOnDirtySwitch, 'handoff');
  assert.equal(res.confirmOnDirtySwitch, true);
  assert.equal(res.drawerAfterConfirmSwitch, 'files');
  assert.equal(res.afterCleanCreate.title, 'Auto Title');
  assert.equal(res.afterCleanCreate.dirty, false);
  assert.equal(res.drawerAfterCleanEsc, 'none');
}

async function testProductSkillEditResourceForwarding() {
  const settingsSrc = fs.readFileSync(path.join(frontendSrcRoot, 'components/SettingsDrawer.svelte'), 'utf8').replaceAll('\r\n', '\n');
  const appSrc = fs.readFileSync(path.join(frontendSrcRoot, 'App.svelte'), 'utf8').replaceAll('\r\n', '\n');
  const modalSrc = fs.readFileSync(path.join(frontendSrcRoot, 'components/SkillAuthorModal.svelte'), 'utf8').replaceAll('\r\n', '\n');

  const editSkill = extractProductFn('components/SettingsDrawer.svelte', 'editSkill');
  const openSkillAuthor = extractProductFn('App.svelte', 'openSkillAuthor');
  const callbackMatch = appSrc.match(/onOpenSkillAuthor=\{([^\n]+)\}/);
  const modalCondMatch = modalSrc.match(/\{#if (editingExisting && existingResources\.length > 0)\}/);
  assert.ok(callbackMatch && modalCondMatch, 'missing SettingsDrawer onOpenSkillAuthor callback or SkillAuthorModal condition');

  const res = await runStrippedTS(`
    const detail = {
      meta: { name: 'audit16-ui-resource', description: 'Synthetic fixture', valid: true },
      body: '# Fixture',
      rawMarkdown: '---\\nname: audit16-ui-resource\\n---\\n# Fixture',
      resources: [
        { relPath: 'references/rules.md', kind: 'reference', sizeBytes: 14 },
        { relPath: 'assets/template.txt', kind: 'asset', sizeBytes: 15 },
      ],
    };
    let busy = false, errMsg = '', infoMsg = '';
    let skillAuthorDraft = null, skillAuthorEditingExisting = false, skillAuthorExistingResources = [], skillAuthorOpen = false;
    const bridge = { skills: { GetSkillDetail: async () => detail } };
    const extractErrorMessage = (e) => String(e);
    ${openSkillAuthor}
    const onOpenSkillAuthor = ${callbackMatch[1]};
    ${editSkill}
    await editSkill('audit16-ui-resource');
    const editingExisting = skillAuthorEditingExisting;
    const existingResources = skillAuthorExistingResources;
    return {
      receivedResources: existingResources.length,
      editingExisting,
      skillAuthorOpen,
      resourceSectionVisible: Boolean(${modalCondMatch[1]}),
    };
  `);
  assert.equal(res.skillAuthorOpen, true);
  assert.equal(res.editingExisting, true);
  assert.equal(res.receivedResources, 2);
  assert.equal(res.resourceSectionVisible, true);
}

await testSessionSwitchBothOrders();
await testAttachmentAcrossSessionAndWorkspaceSwitch();
await testProviderModelFetchRace();
await testHandoffDraftOwnershipAndDirtyNav();
testKoreanIMEComposerGuard();
await testProductConsecutiveAttachments();
await testProductHandoffInFlightAndEscapeSwitchGuard();
await testProductSkillEditResourceForwarding();
console.log('test-async-state: all checks passed');
