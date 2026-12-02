import fs from 'node:fs';
import path from 'node:path';
import crypto from 'node:crypto';
import { stripTypeScriptTypes } from 'node:module';

const root = path.resolve(process.argv[2] || process.cwd());
const outputDir = path.resolve(process.argv[3] || process.cwd());
fs.mkdirSync(outputDir, {recursive:true});
const outcomes = [];
function read(rel) { return fs.readFileSync(path.join(root, rel), 'utf8'); }
function body(rel, name) {
  const source = read(rel);
  const found = new RegExp(`  (?:async )?function ${name}\\(`).exec(source);
  if (!found) throw new Error(`Function missing: ${name}`);
  const end = source.indexOf('\n  }', found.index);
  if (end < 0) throw new Error(`Function end missing: ${name}`);
  return source.slice(found.index, end + 4);
}
function evaluate(ts) {
  const source = stripTypeScriptTypes(`async function run(){${ts}\n}`, {mode:'strip'});
  return new Function(`${source}\nreturn run()`)();
}

const settings = 'frontend/src/components/SettingsDrawer.svelte';
outcomes.push(await evaluate(`
  let selectedProvider = 'gemini';
  let selectedModelID = 'gemini-old';
  let rawKeyInput = '', errMsg = '', infoMsg = '';
  let busy = true;
  let appliedOverride = '';
  let resolveFetch;
  const waitFetch = new Promise(r => resolveFetch = r);
  const bridge = { config: {
    FetchModels: async provider => { if (provider !== 'gemini') throw Error('wrong first provider'); return waitFetch; },
    GetModelCache: async () => ({gemini:{models:[{id:'gemini-new'}]},anthropic:{models:[{id:'claude-current'}]}}),
  }};
  function syncProviderFields(p) { selectedModelID = p === 'anthropic' ? 'claude-current' : 'gemini-old'; }
  function syncOverrideFromModel(spec) { appliedOverride = spec?.id || ''; }
  function onCacheUpdated() {}
  ${body(settings, 'switchProvider')}
  ${body(settings, 'fetchModelsInternal')}
  const pending = fetchModelsInternal();
  switchProvider('anthropic');
  const before = {selectedProvider,selectedModelID,busy};
  resolveFetch([{id:'gemini-new'}]);
  await pending;
  return {id:'FE-PROBE-01',evidence:'source-extracted asynchronous execution; synthetic backend',before,after:{selectedProvider,selectedModelID,appliedOverride,infoMsg},expected:'Current Anthropic selection remains claude-current; Gemini result updates only Gemini cache',reproduced:selectedProvider==='anthropic' && selectedModelID==='gemini-new'};
`));

const app = 'frontend/src/App.svelte';
outcomes.push(await evaluate(`
  let workspace = {workspaceHash:'workspace-A'};
  let activeSession = {sessionId:'old',title:'old'};
  let sessions = [], errorBanner = '', streamingMessage = null, skillDraftsByMsg = {};
  let attachedPaths = [], plannedAttachments = [], previewAttachmentError = '', serverBudget = null;
  let isBusy = false, config = {};
  let resolveOld;
  const oldResult = new Promise(r=>resolveOld=r);
  const bridge = {chat:{
    LoadSession: async (ws,id) => id==='old' ? oldResult : {sessionId:id,title:'new selection'},
    ListSessions: async () => [{sessionId:'old'},{sessionId:'new'}],
  }};
  function extractErrorMessage(err) { return String(err); }
  function syncTurnControlsFromSession() {}
  ${body(app, 'refreshSessionAndList')}
  ${body(app, 'loadSession')}
  const oldRefresh = refreshSessionAndList('workspace-A','old');
  await loadSession('new');
  const before = {sessionId:activeSession.sessionId};
  resolveOld({sessionId:'old',title:'completed old session'});
  await oldRefresh;
  return {id:'FE-PROBE-02',evidence:'source-extracted asynchronous execution; synthetic backend',before,after:{sessionId:activeSession.sessionId},expected:'Newly selected session remains new',reproduced:before.sessionId==='new' && activeSession.sessionId==='old'};
`));

const composer = 'frontend/src/components/Composer.svelte';
outcomes.push(await evaluate(`
  let mentionOpen = false, mentionItems = [], mentionIdx = 0;
  let slashOpen = false, slashItems = [], slashIdx = 0;
  let submissions = 0, prevented = 0;
  function pickMention() {}
  function pickSlashSkill() {}
  function submitCurrent() { submissions++; }
  ${body(composer, 'handleKeyDown')}
  handleKeyDown({key:'Enter',shiftKey:false,isComposing:true,keyCode:229,preventDefault(){prevented++}});
  const ime = {submissions,prevented};
  submissions=0; prevented=0;
  handleKeyDown({key:'Enter',shiftKey:false,isComposing:false,keyCode:13,preventDefault(){prevented++}});
  return {id:'FE-PROBE-03',evidence:'source-extracted event handler execution; synthetic KeyboardEvent shape',ime,normalEnter:{submissions,prevented},expected:'IME confirmation ignored by send handler; normal Enter submits',reproduced:ime.submissions===1 && submissions===1};
`));

const handoff = 'frontend/src/components/HandoffDrawer.svelte';
outcomes.push(await evaluate(`
  let mode='new', slug='first-draft', title='A title', content='A content';
  let selectedDocId='',selectedRelPath='',savedTitle='',savedContent='',expectedSha='';
  let externalDrift=false,previewMode=false,errorMsg='',statusMsg='';
  let saving=false, slugValid=true;
  let resolveCreate;
  const createResult=new Promise(r=>resolveCreate=r);
  const bridge={handoff:{CreateHandoffDoc: async()=>createResult}};
  function onDocsChanged() {}
  function extractErrorMessage(e){return String(e)}
  ${body(handoff, 'startNewDoc')}
  ${body(handoff, 'createDoc')}
  const pending=createDoc();
  startNewDoc();
  title='B unsaved title'; content='B unsaved notes';
  const before={title,content,saving};
  resolveCreate({docId:'A',relPath:'A.md',title:'A title',content:'A content',sha256:'A-hash'});
  await pending;
  return {id:'FE-PROBE-04',evidence:'source-extracted asynchronous execution; synthetic backend',before,after:{title,content,selectedDocId,mode,saving},expected:'New draft B preserved or navigation blocked during A save',reproduced:before.content==='B unsaved notes' && content==='A content'};
`));

outcomes.push(await evaluate(`
  let attachedPaths=[],plannedAttachments=[],attachmentBudget={},previewAttachmentError='',serverBudget=null,errorBanner='';
  let workspace={workspaceHash:'workspace-A'},turnProvider='openai_compat',turnModelId='local-model',config={activeProvider:'openai_compat'},turnSpec=null;
  const waiters=[];
  const bridge={workspace:{PreviewFileMetaForModel:async(p,m,paths)=>new Promise(resolve=>waiters.push({paths,resolve}))}};
  function extractErrorMessage(e){return String(e)}
  ${body(app, 'addAttachment')}
  const first=addAttachment('first.txt');
  const second=addAttachment('second.txt');
  const requests=waiters.map(x=>x.paths);
  waiters[0].resolve({attachments:[{relPath:'first.txt'}],budget:{}}); await first;
  const midway=[...attachedPaths];
  waiters[1].resolve({attachments:[{relPath:'second.txt'}],budget:{}}); await second;
  return {id:'FE-PROBE-06',evidence:'source-extracted asynchronous execution; two concurrent checkbox additions with controlled preview replies',requests,midway,after:attachedPaths,expected:['first.txt','second.txt'],reproduced:attachedPaths.length===1 && attachedPaths[0]==='second.txt'};
`));

const skillModal = 'frontend/src/components/SkillAuthorModal.svelte';
outcomes.push(await evaluate(`
  let busy=false,errMsg='',infoMsg='',editingExisting=false,initialSkillName='';
  let nameInput='',descInput='',licenseInput='',compatInput='',allowedToolsInput=[],extraAllowedTools=[],metadataMap=null,bodyInput='',rawMarkdownInput='',resourcesMap={},lastFormSnapshot='';
  let viewMode='form',isValidDraft=true,conflictOverwritePrompt=false,pendingEnableAfterSave=false;
  const READONLY_TOOL_OPTIONS=['read_file'];
  let savedRequest=null;
  const bridge={skills:{
    GetSkillDetail: async name => ({meta:{name,description:'original description',allowedTools:['read_file'],valid:true},body:'Read references/rules.md',rawMarkdown:'original SKILL.md',resources:[{relPath:'references/rules.md',sizeBytes:123}]}),
    SaveSkillDraft: async (draft,overwrite,enable) => {savedRequest={draft,overwrite,enable};return {name:draft.name}},
  }};
  function extractErrorMessage(e){return String(e)}
  function buildLocalRawMarkdown(){return nameInput+' / '+descInput+' / '+bodyInput}
  function onOpenSkillAuthor(draft,editing){editingExisting=editing;initialSkillName=draft.name;applyDraftToState(draft)}
  function onBusyChange(){}
  async function onSaved(){}
  function onClose(){}
  ${body(settings, 'editSkill')}
  ${body(skillModal, 'applyDraftToState')}
  ${body(skillModal, 'buildDraftPayload')}
  ${body(skillModal, 'handleSave')}
  await editSkill('audit-skill');
  descInput='one word changed';
  await handleSave(false);
  return {id:'FE-PROBE-05',evidence:'source-extracted Settings edit -> modal state -> save payload; synthetic backend, no disk mutation',originalResources:['references/rules.md'],savedRequest,expected:'Editing SKILL.md preserves existing resources unless explicitly removed',reproduced:savedRequest.overwrite===true && savedRequest.draft.resources===null};
`));

const manifest = [settings,app,composer,handoff,skillModal].map(file=>({file,sha256:crypto.createHash('sha256').update(fs.readFileSync(path.join(root,file))).digest('hex')}));
const report={schemaVersion:1,runAt:new Date().toISOString(),baselineSourceHead:'56723aef59dc092cdb9e6977015c2f3ea28f910a',sourceRoot:root,method:'Exact function bodies extracted from unchanged snapshot; TypeScript type erasure only; controlled asynchronous backend replies. This is not native GUI observation.',manifest,outcomes};
fs.writeFileSync(path.join(outputDir, 'frontend_probe_results.json'),JSON.stringify(report,null,2)+'\n');
console.log(JSON.stringify(report,null,2));
