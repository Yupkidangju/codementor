import fs from 'node:fs';
import path from 'node:path';
import crypto from 'node:crypto';
import { stripTypeScriptTypes } from 'node:module';
import { pathToFileURL } from 'node:url';
const root = path.resolve(process.argv[2] || process.cwd());
const output = path.resolve(process.argv[3] || 'audit16_frontend_probe_results.json');
const asyncGuards = await import(pathToFileURL(path.join(root, 'frontend/src/lib/asyncGuard.ts')).href);
const { isIMEComposingKeyEvent } = await import(pathToFileURL(path.join(root, 'frontend/src/lib/composerKeyGuard.ts')).href);
const guards = { ...asyncGuards, isIMEComposingKeyEvent };
const app = 'frontend/src/App.svelte';
const settings = 'frontend/src/components/SettingsDrawer.svelte';
const handoff = 'frontend/src/components/HandoffDrawer.svelte';
const composer = 'frontend/src/components/Composer.svelte';
const extracted = [];
const outcomes = [];
function body(rel, name) {
  const source = fs.readFileSync(path.join(root, rel), 'utf8').replaceAll('\r\n', '\n');
  const found = new RegExp(`  (?:async )?function ${name}\\(`).exec(source);
  if (!found) throw new Error(`Function missing: ${name}`);
  const end = source.indexOf('\n  }', found.index);
  if (end < 0) throw new Error(`Function end missing: ${name}`);
  extracted.push({ file: rel, name, line: source.slice(0, found.index).split('\n').length });
  return source.slice(found.index, end + 4);
}
async function evaluate(ts) {
  const source = stripTypeScriptTypes(`async function run(){${ts}\n}`, { mode: 'strip' });
  return new Function(...Object.keys(guards), `${source}\nreturn run()`)(...Object.values(guards));
}
function appKeyboardBinding() {
  const source = fs.readFileSync(path.join(root, app), 'utf8').replaceAll('\r\n', '\n');
  const start = source.indexOf('    const onKeyDown = (ev: KeyboardEvent) => {');
  const end = source.indexOf('\n    };', start);
  if (start < 0 || end < 0) throw new Error('App keyboard binding not found');
  extracted.push({ file: app, name: 'onKeyDown arrow', line: source.slice(0,start).split('\n').length });
  return source.slice(start,end+7);
}

for (const order of [[0, 1], [1, 0]]) {
  outcomes.push(await evaluate(`
    let attachedPaths=[],plannedAttachments=[],attachmentBudget={},previewAttachmentError='',serverBudget=null,errorBanner='';
    let workspace={workspaceHash:'workspace-A'},activeSession={sessionId:'session-A'};
    let workspaceOpSeq=1,sessionOpSeq=1,attachmentOpSeq=0;
    let turnProvider='openai_compat',turnModelId='fixture-model',config={activeProvider:'openai_compat'},turnSpec=null;
    const waiters=[];
    const bridge={workspace:{PreviewFileMetaForModel:async(p,m,paths)=>new Promise(resolve=>waiters.push({paths:[...paths],resolve}))}};
    function extractErrorMessage(e){return String(e)}
    ${body(app, 'addAttachment')}
    ${body(app, 'toggleAttachment')}
    async function removeAttachment(){throw Error('unused path')}
    const pending=[toggleAttachment('first.txt'),toggleAttachment('second.txt')];
    const requests=waiters.map(x=>x.paths);
    for (const index of ${JSON.stringify(order)}) {
      waiters[index].resolve({attachments:waiters[index].paths.map(relPath=>({relPath})),budget:{}});
      await pending[index];
    }
    return {case:'attachment-concurrent-add-${order.join('-')}',finding:'A15-DBG-002',requests,replyOrder:${JSON.stringify(order)},observed:attachedPaths,expected:['first.txt','second.txt'],pass:attachedPaths.length===2 && attachedPaths.includes('first.txt') && attachedPaths.includes('second.txt')};
  `));
}

outcomes.push(await evaluate(`
  let attachedPaths=[],plannedAttachments=[],attachmentBudget={},previewAttachmentError='',serverBudget=null,errorBanner='';
  let workspace={workspaceHash:'workspace-A'},activeSession={sessionId:'session-A'};
  let workspaceOpSeq=1,sessionOpSeq=1,attachmentOpSeq=0,previewReqSeq=0;
  let turnProvider='openai_compat',turnModelId='fixture-model',config={activeProvider:'openai_compat'},turnSpec=null;
  const waiters=[];
  const bridge={workspace:{PreviewFileMetaForModel:async(p,m,paths)=>new Promise(resolve=>waiters.push({paths:[...paths],resolve}))}};
  function extractErrorMessage(e){return String(e)}
  function resolveClientBudget(){return {}}
  ${body(app, 'addAttachment')}
  ${body(app, 'removeAttachment')}
  ${body(app, 'refreshPreviewMeta')}
  const a=addAttachment('first.txt');
  await removeAttachment('first.txt');
  waiters[0].resolve({attachments:[{relPath:'first.txt'}],budget:{}});await a;
  const afterRemove=[...attachedPaths];
  const b=addAttachment('second.txt');
  workspaceOpSeq++;workspace={workspaceHash:'workspace-B'};sessionOpSeq++;activeSession={sessionId:'session-B'};
  waiters[1].resolve({attachments:[{relPath:'second.txt'}],budget:{}});await b;
  return {case:'attachment-remove-workspace-controls',finding:'A15-DBG-002',afterRemove,afterWorkspaceSwitch:attachedPaths,pass:afterRemove.length===0&&attachedPaths.length===0};
`));

outcomes.push(await evaluate(`
  let workspace={workspaceHash:'workspace-A'},activeSession={sessionId:'old'},workspaceOpSeq=1,sessionOpSeq=1,attachmentOpSeq=0;
  let sessions=[],errorBanner='',streamingMessage=null,skillDraftsByMsg={},attachedPaths=[],plannedAttachments=[],previewAttachmentError='',serverBudget=null,isBusy=false,config={};
  let resolveOld;
  const oldResult=new Promise(resolve=>resolveOld=resolve);
  const bridge={chat:{LoadSession:async(ws,id)=>id==='old'?oldResult:{sessionId:id},ListSessions:async()=>[{sessionId:'old'},{sessionId:'new'}]}};
  function extractErrorMessage(e){return String(e)}
  function syncTurnControlsFromSession(){}
  ${body(app, 'refreshSessionAndList')}
  ${body(app, 'loadSession')}
  const oldRefresh=refreshSessionAndList('workspace-A','old');
  await loadSession('new');
  resolveOld({sessionId:'old'});await oldRefresh;
  return {case:'session-late-old-refresh',finding:'A15-DBG-002',observed:activeSession.sessionId,expected:'new',pass:activeSession.sessionId==='new'};
`));

outcomes.push(await evaluate(`
  let selectedProvider='gemini',selectedModelID='gemini-old',modelFetchSeq=1;
  let rawKeyInput='',errMsg='',infoMsg='',busy=true,appliedOverride='';
  let resolveFetch;const waitFetch=new Promise(resolve=>resolveFetch=resolve);
  const calls=[];
  const bridge={config:{FetchModels:async provider=>{calls.push(provider);return waitFetch},GetModelCache:async()=>({gemini:{models:[{id:'gemini-new'}]},anthropic:{models:[{id:'claude-current'}]}})}};
  function syncProviderFields(p){selectedModelID=p==='anthropic'?'claude-current':'gemini-old'}
  function syncOverrideFromModel(spec){appliedOverride=spec?.id||''}
  function onCacheUpdated(){}
  ${body(settings, 'switchProvider')}
  ${body(settings, 'fetchModelsInternal')}
  const p=fetchModelsInternal(selectedProvider,modelFetchSeq);
  switchProvider('anthropic');
  resolveFetch([{id:'gemini-new'}]);await p;
  return {case:'provider-late-previous-fetch',finding:'A15-DBG-002',calls,observed:{selectedProvider,selectedModelID,appliedOverride,infoMsg},pass:selectedProvider==='anthropic'&&selectedModelID==='claude-current'&&appliedOverride===''};
`));

const handoffState = `
  let mode='new',slug='first-draft',initialSlug='first-draft',title='A title',content='A content';
  let selectedDocId='',selectedRelPath='',savedTitle='',savedContent='',expectedSha='';
  let externalDrift=false,previewMode=false,errorMsg='',statusMsg='',saving=false,slugValid=true,isDirty=true;
  let pendingNavAction=null,editorGen=1,open=true,conflictModalOpen=false;
  function onDocsChanged(){}
  function extractErrorMessage(e){return String(e)}
`;
outcomes.push(await evaluate(`
  ${handoffState}
  let resolveCreate;const createResult=new Promise(resolve=>resolveCreate=resolve);
  let submitted;
  const bridge={handoff:{CreateHandoffDoc:async request=>{submitted={...request};return createResult}}};
  ${body(handoff, 'requestHandoffNav')}
  ${body(handoff, 'doStartNewDoc')}
  ${body(handoff, 'startNewDoc')}
  ${body(handoff, 'createDoc')}
  const pending=createDoc();
  startNewDoc();
  const navigationBlocked=slug==='first-draft'&&content==='A content'&&saving;
  // Both title input and body textarea are bound and enabled during saving in the current markup.
  title='A title with more typing';content='A content plus unsaved sentence';
  const before={title,content};
  resolveCreate({docId:'A',relPath:'A.md',title:submitted.title,content:submitted.content,sha256:'A-hash'});
  await pending;
  const dirtyAfter=isHandoffDirty({mode,title,savedTitle,content,savedContent,slug,initialSlug});
  return {case:'handoff-create-typing-in-flight',finding:'A15-DBG-003',navigationBlocked,submitted,before,observed:{title,content,mode,dirtyAfter},pass:title===before.title&&content===before.content};
`));

outcomes.push(await evaluate(`
  ${handoffState}
  mode='edit';selectedDocId='A';savedTitle=title;savedContent=content;
  let resolveUpdate;const updateResult=new Promise(resolve=>resolveUpdate=resolve);
  let submitted;
  const bridge={handoff:{UpdateHandoffDoc:async request=>{submitted={...request};return updateResult}}};
  ${body(handoff, 'saveEdit')}
  const pending=saveEdit(false);
  title='A title with more typing';content='A content plus unsaved sentence';
  resolveUpdate({docId:'A',relPath:'A.md',title:submitted.title,content:submitted.content,sha256:'A-hash'});await pending;
  const dirtyAfter=isHandoffDirty({mode,title,savedTitle,content,savedContent,slug,initialSlug});
  return {case:'handoff-existing-save-typing-control',finding:'A15-DBG-003',observed:{title,content,dirtyAfter},pass:content==='A content plus unsaved sentence'&&dirtyAfter};
`));

outcomes.push(await evaluate(`
  ${handoffState}
  mode='list';isDirty=false;
  let resolveRead;const readResult=new Promise(resolve=>resolveRead=resolve);
  const bridge={handoff:{ReadHandoffDoc:async()=>readResult}};
  ${body(handoff, 'requestHandoffNav')}
  ${body(handoff, 'doStartNewDoc')}
  ${body(handoff, 'startNewDoc')}
  ${body(handoff, 'doOpenExistingDoc')}
  const pending=doOpenExistingDoc('old-doc');
  startNewDoc();title='new title';content='new body';
  resolveRead({docId:'old-doc',title:'old title',content:'old body',sha256:'old-sha'});await pending;
  isDirty=isHandoffDirty({mode,title,savedTitle,content,savedContent,slug,initialSlug});
  startNewDoc();
  return {case:'handoff-late-read-dirty-navigation-control',finding:'A15-DBG-003',observed:{title,content,mode,dirtyConfirmation:typeof pendingNavAction==='function'},pass:title==='new title'&&content==='new body'&&typeof pendingNavAction==='function'};
`));

outcomes.push(await evaluate(`
  let activeDrawer='handoff',pendingBlockExport=null,zoomVisual=null,remoteModalOpen=false,remoteModalBusy=false,skillAuthorOpen=false,skillAuthorBusy=false,settingsBusy=false;
  let contentScalePct=100;
  async function changeContentScale(){}
  ${appKeyboardBinding()}
  // Handoff saving/dirty state is local to the child and is not forwarded to this root listener.
  onKeyDown({key:'Escape',ctrlKey:false,metaKey:false,preventDefault(){}});
  return {case:'handoff-root-Escape-bypasses-local-navigation',finding:'A15-DBG-003',observed:activeDrawer,expected:'handoff until local saving/dirty policy allows close',pass:activeDrawer==='handoff'};
`));

outcomes.push(await evaluate(`
  let mentionOpen=false,mentionItems=[{relPath:'file.txt'}],mentionIdx=0,slashOpen=false,slashItems=[{name:'skill'}],slashIdx=0;
  let isComposing=false,submissions=0,prevented=0,picked=0;
  function pickMention(){picked++}function pickSlashSkill(){picked++}function submitCurrent(){submissions++}
  ${body(composer, 'handleKeyDown')}
  const results=[];
  for(const c of [
    {label:'isComposing',ev:{key:'Enter',isComposing:true,keyCode:13},local:false,mention:true,slash:false,expected:[0,0,0]},
    {label:'229',ev:{key:'Enter',isComposing:false,keyCode:229},local:false,mention:false,slash:true,expected:[0,0,0]},
    {label:'Process',ev:{key:'Process',isComposing:false,keyCode:13},local:false,mention:false,slash:false,expected:[0,0,0]},
    {label:'local-composition',ev:{key:'Enter',isComposing:false,keyCode:13},local:true,mention:false,slash:false,expected:[0,0,0]},
    {label:'normal-Enter',ev:{key:'Enter',isComposing:false,keyCode:13,shiftKey:false},local:false,mention:false,slash:false,expected:[1,1,0]},
    {label:'Shift-Enter',ev:{key:'Enter',isComposing:false,keyCode:13,shiftKey:true},local:false,mention:false,slash:false,expected:[0,0,0]},
    {label:'normal-mention-Enter',ev:{key:'Enter',isComposing:false,keyCode:13,shiftKey:false},local:false,mention:true,slash:false,expected:[0,1,1]},
  ]){
    isComposing=c.local;mentionOpen=c.mention;slashOpen=c.slash;submissions=prevented=picked=0;
    handleKeyDown({...c.ev,preventDefault(){prevented++}});
    const observed=[submissions,prevented,picked];results.push({label:c.label,observed,expected:c.expected,pass:JSON.stringify(observed)===JSON.stringify(c.expected)});
  }
  return {case:'composer-actual-key-handler',finding:'A15-DBG-004',results,pass:results.every(x=>x.pass)};
`));

const files = [...new Set(extracted.map(x => x.file)), 'frontend/src/components/FilesDrawer.svelte', 'frontend/src/lib/asyncGuard.ts', 'frontend/src/lib/composerKeyGuard.ts'];
const report = {
  schemaVersion: 1,
  runAt: new Date().toISOString(),
  source: root + '; current working-tree file hashes, not a clean HEAD claim',
  method: 'Exact current source function bodies with original callback guards; TypeScript type erasure and CRLF normalization only. Imported actual guard helpers. Synthetic backend replies and event shapes, in-memory state. Disabled/current ownership markup checked separately. Not native GUI/IME/OS-DPI evidence.',
  manifest: files.map(file => ({ file, sha256: crypto.createHash('sha256').update(fs.readFileSync(path.join(root,file))).digest('hex') })),
  extracted: [...new Map(extracted.map(x => [`${x.file}:${x.name}`, x])).values()],
  outcomes,
};
fs.writeFileSync(output, JSON.stringify(report, null, 2) + '\n');
console.log(JSON.stringify({runAt:report.runAt,method:report.method,outcomes}, null, 2));
