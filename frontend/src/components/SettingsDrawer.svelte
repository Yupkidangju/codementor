<script lang="ts">
  import { untrack } from 'svelte';
  import {
    ProviderID,
    ReasoningLevel,
    type AppConfig,
    type GitHostConfig,
    type ModelCache,
    type ModelSpec,
    type ModelUserOverride,
    type PromptProfile,
  } from '../../bindings/codementor/internal/session/models.js';
  import {
    EngineID,
    type SearchCapabilities,
    type TestResult,
  } from '../../bindings/codementor/internal/search/models.js';
  import type {
    CachedRepoMeta,
    EnvDiagnosis,
    HostDiagStatus,
    TestResult as GitTestResult,
  } from '../../bindings/codementor/internal/gitremote/models.js';
  import type { Status as BrowserStatus } from '../../bindings/codementor/internal/browser/models.js';
  import type { LegacyRemoteHistoryCandidate } from '../../bindings/codementor/internal/app/models.js';
  import type { SecretStatus, SlotStatus } from '../../bindings/codementor/internal/secret/models.js';
  import type { SkillDraft, SkillMeta, SkillResourceMeta } from '../../bindings/codementor/internal/skills/models.js';
  import { resolveSettingsTabOnOpen, shouldApplyModelFetch } from '../lib/asyncGuard.js';
  import {
    bridge,
    extractErrorMessage,
    parseSSHHostKeyPrompt,
    type SSHHostKeyPrompt,
  } from '../lib/bridge.js';
  import { REASONING_LEVEL_OPTIONS, formatBytes, formatTokenCount } from '../lib/tokens.js';

  export type SettingsTab = 'model' | 'search' | 'skills' | 'git' | 'browser' | 'general';

  interface Props {
    open: boolean;
    docked?: boolean;
    initialTab?: SettingsTab;
    initialTabSeq?: number;
    config: AppConfig;
    modelCache: ModelCache;
    secretStatuses: SecretStatus[];
    searchCaps: SearchCapabilities[];
    searchStatuses: SlotStatus[];
    promptProfiles: PromptProfile[];
    skills: SkillMeta[];
    skillsCatalogBytes?: number;
    skillsExceedsRecommended?: boolean;
    browserStatus?: BrowserStatus | null;
    vaultCorruptError: string;
    contentScalePct?: number;
    onChangeContentScale?: (pct: number) => void;
    onConfigUpdated: (cfg: AppConfig) => void;
    onBrowserStatusUpdated?: (status: BrowserStatus) => void;
    onPromptProfilesUpdated: (profiles: PromptProfile[]) => void;
    onCacheUpdated: (cache: ModelCache) => void;
    onStatusesUpdated: (statuses: SecretStatus[]) => void;
    onSearchCapsUpdated?: (caps: SearchCapabilities[]) => void;
    onSearchStatusesUpdated: (statuses: SlotStatus[]) => void;
    onSkillsUpdated: (skills: SkillMeta[]) => void;
    onOpenSkillAuthor: (draft: SkillDraft | null, editingExisting: boolean, existingResources?: SkillResourceMeta[]) => void;
    onWorkspaceDisconnected?: () => void;
    onBusyChange?: (busy: boolean) => void;
    onVaultCleared: () => void;
    onClose: () => void;
  }

  let {
    open,
    docked = false,
    initialTab = 'model',
    initialTabSeq = 0,
    config,
    modelCache,
    secretStatuses,
    searchCaps,
    searchStatuses,
    promptProfiles,
    skills,
    skillsCatalogBytes = 0,
    skillsExceedsRecommended = false,
    browserStatus = null,
    vaultCorruptError,
    contentScalePct = 100,
    onChangeContentScale,
    onConfigUpdated,
    onBrowserStatusUpdated,
    onPromptProfilesUpdated,
    onCacheUpdated,
    onStatusesUpdated,
    onSearchCapsUpdated,
    onSearchStatusesUpdated,
    onSkillsUpdated,
    onOpenSkillAuthor,
    onWorkspaceDisconnected,
    onBusyChange,
    onVaultCleared,
    onClose,
  }: Props = $props();

  let activeTab = $state<SettingsTab>('model');

  const providers: Array<{ id: ProviderID; label: string }> = [
    { id: ProviderID.ProviderGemini, label: 'Gemini' },
    { id: ProviderID.ProviderOpenAICompat, label: 'OpenAI 호환' },
    { id: ProviderID.ProviderAnthropic, label: 'Anthropic' },
  ];

  let selectedProvider = $state<ProviderID>(ProviderID.ProviderGemini);
  let baseURLInput = $state('');
  let rawKeyInput = $state('');
  let selectedModelID = $state('');
  let defaultReasoning = $state<ReasoningLevel>(ReasoningLevel.ReasoningDefault);
  let showOverride = $state(false);

  // User override fields
  let ovInputTok = $state('');
  let ovOutputTok = $state('');
  let ovVision = $state(false);
  let ovPDF = $state(false);
  let ovAudio = $state(false);
  let ovVideo = $state(false);
  let ovTools = $state(true);
  let ovReasoning = $state(false);

  // Media & rules settings
  let maxUploadMiB = $state(200);
  let inlineThresholdMiB = $state(15);
  let enableNativeOffice = $state(false);
  let autoDeleteRemote = $state(false);
  let autoLoadWorkspaceRules = $state(true);

  // Search config & per-engine input/test states
  const defaultFallbackOrder = ['exa', 'tavily', 'serper', 'firecrawl', 'brave'];
  let searchActiveEngine = $state('');
  let searchAutoFallback = $state(false);
  let searchFallbackOrder = $state<string[]>([...defaultFallbackOrder]);
  let searchMaxResults = $state(5);
  let searchKeyInputs = $state<Record<string, string>>({});
  let searchTestResults = $state<Record<string, TestResult>>({});
  let selectedSearchKeyEngine = $state('');
  let searchMetaLoading = $state(false);
  let searchMetaErr = $state('');

  // Master prompt profile editor state
  let editingProfileId = $state('builtin_default');
  let profileNameInput = $state('');
  let profileDescInput = $state('');
  let profileContentInput = $state('');

  let busy = $state(false);
  let infoMsg = $state('');
  let errMsg = $state('');
  let confirmDeleteSkill = $state('');

  // Git config, 3-tier env diagnosis, host auth & shallow cache state
  let gitCustomPath = $state('');
  let gitMaxSizeMiB = $state(500);
  let gitHosts = $state<GitHostConfig[]>([]);
  let gitDiag = $state<EnvDiagnosis | null>(null);
  let gitDiagLoading = $state(false);
  let cachedRepos = $state<CachedRepoMeta[]>([]);
  let legacyHistories = $state<LegacyRemoteHistoryCandidate[]>([]);
  let newHostName = $state('');
  let newHostPlatform = $state('gitlab');
  let gitPatInputs = $state<Record<string, string>>({});
  let gitPassInputs = $state<Record<string, string>>({});
  let gitTestURLs = $state<Record<string, string>>({});
  let gitTestResults = $state<Record<string, GitTestResult>>({});
  let gitTestSSHPrompts = $state<Record<string, SSHHostKeyPrompt>>({});

  // Browser config state
  let browserCustomPath = $state('');
  let browserDefaultViewport = $state('desktop');
  let browserIdleTimeout = $state(10);
  let browserAllowArbitraryHttps = $state(false);
  let browserDiagLoading = $state(false);

  $effect(() => {
    onBusyChange?.(busy);
  });

  let gitDirty = $derived.by(() => {
    const savedCustom = config.git?.customGitPath ?? '';
    const savedSize = config.git?.maxRepoSizeMiB || 500;
    const savedHosts = (config.git?.hosts ?? []).map((h) => ({
      host: h.host,
      platform: h.platform,
      authMode: h.authMode,
      sshKeyPath: h.sshKeyPath ?? '',
    }));
    const curHosts = gitHosts.map((h) => ({
      host: h.host,
      platform: h.platform,
      authMode: h.authMode,
      sshKeyPath: h.sshKeyPath ?? '',
    }));
    return (
      gitCustomPath.trim() !== savedCustom ||
      (Number(gitMaxSizeMiB) || 500) !== savedSize ||
      JSON.stringify(curHosts) !== JSON.stringify(savedHosts)
    );
  });

  let enabledSkillCount = $derived(skills.filter((s) => s.enabled && s.valid).length);

  let editingProfile = $derived(
    promptProfiles.find((p) => p.id === editingProfileId) ?? null
  );
  let isEditingBuiltin = $derived(
    editingProfile?.isBuiltin ?? editingProfileId === 'builtin_default'
  );
  let profileBytes = $derived(new TextEncoder().encode(profileContentInput).length);

  function syncProfileEditor(targetId: string, list: PromptProfile[] = promptProfiles) {
    const found = list.find((p) => p.id === targetId) ?? list[0] ?? null;
    if (!found) {
      editingProfileId = '';
      profileNameInput = '';
      profileDescInput = '';
      profileContentInput = '';
      return;
    }
    editingProfileId = found.id;
    profileNameInput = found.name;
    profileDescInput = found.description;
    profileContentInput = found.content;
  }

  // Sync local form fields ONLY when drawer transitions from closed -> open.
  // Keeping selectedModelID/selectedSpec/modelCache untracked prevents user dropdown selections
  // from reverting back to config.activeModelKey or models[0].
  let wasOpen = false;
  let hasOpenedOnce = false;
  let lastTabSeq = 0;

  function refreshActiveTabMeta(tab: SettingsTab) {
    if (tab === 'git') {
      void refreshGitDiagAndCache();
    } else if (tab === 'browser') {
      void refreshBrowserStatus();
    } else if (tab === 'search') {
      void refreshSearchMeta();
    }
  }

  $effect(() => {
    const seq = initialTabSeq;
    if (open && !wasOpen) {
      wasOpen = true;
      untrack(() => {
        const tabSync = resolveSettingsTabOnOpen({
          currentTab: activeTab,
          initialTab: initialTab || 'model',
          seq,
          lastTabSeq,
          hasOpenedOnce,
        });
        hasOpenedOnce = tabSync.nextHasOpenedOnce;
        lastTabSeq = tabSync.nextLastTabSeq;
        const initialProv = config.activeProvider || ProviderID.ProviderGemini;
        selectedProvider = initialProv;
        defaultReasoning = config.activeReasoningLevel || ReasoningLevel.ReasoningDefault;
        syncProviderFields(initialProv);
        maxUploadMiB = config.media.maxUploadMiB;
        inlineThresholdMiB = config.media.inlineThresholdMiB;
        enableNativeOffice = config.media.enableGeminiNativeOffice;
        autoDeleteRemote = config.media.autoDeleteRemoteOnSessionClose;
        autoLoadWorkspaceRules = config.autoLoadWorkspaceRules ?? true;
        searchActiveEngine = config.search?.activeEngine ?? '';
        searchAutoFallback = config.search?.autoFallback ?? false;
        searchFallbackOrder =
          config.search?.fallbackOrder && config.search.fallbackOrder.length > 0
            ? [...config.search.fallbackOrder]
            : [...defaultFallbackOrder];
        searchMaxResults = config.search?.maxResults || 5;
        syncProfileEditor(config.activePromptProfileId || 'builtin_default');
        gitCustomPath = config.git?.customGitPath ?? '';
        gitMaxSizeMiB = config.git?.maxRepoSizeMiB || 500;
        gitHosts = (config.git?.hosts ?? []).map((h) => ({ ...h }));
        gitPatInputs = {};
        gitPassInputs = {};
        gitTestSSHPrompts = {};
        browserCustomPath = config.browser?.customBrowserPath ?? '';
        browserDefaultViewport = config.browser?.defaultViewport || 'desktop';
        browserIdleTimeout = config.browser?.idleTimeoutMinutes || 10;
        browserAllowArbitraryHttps = config.browser?.allowArbitraryPublicHttps ?? false;
        activeTab = tabSync.nextTab;
        confirmDeleteSkill = '';
        errMsg = '';
        infoMsg = '';
        refreshActiveTabMeta(activeTab);
      });
    } else if (open && wasOpen && seq !== lastTabSeq) {
      lastTabSeq = seq;
      untrack(() => {
        activeTab = initialTab || 'model';
        errMsg = '';
        infoMsg = '';
        refreshActiveTabMeta(activeTab);
      });
    } else if (!open && wasOpen) {
      wasOpen = false;
      untrack(() => {
        rawKeyInput = '';
        searchKeyInputs = {};
        gitPatInputs = {};
        gitPassInputs = {};
      });
    }
  });

  function statusForSearch(engineId: string): SlotStatus | null {
    const slot = `search:${engineId}`;
    return searchStatuses.find((s) => s.slot === slot) ?? null;
  }

  function displayForSearch(engineId: string): string {
    return searchCaps.find((c) => c.engineId === engineId)?.displayName || engineId;
  }

  let configuredSearchCaps = $derived(
    searchCaps.filter((c) => statusForSearch(c.engineId)?.configured)
  );
  let activeSearchKeyCap = $derived(
    searchCaps.find((c) => c.engineId === selectedSearchKeyEngine) ?? searchCaps[0] ?? null
  );

  function syncProviderFields(p: ProviderID) {
    baseURLInput = config.endpoints?.[p] ?? '';
    const activeParts = config.activeModelKey?.split(':') ?? [];
    let nextID = '';
    if (activeParts.length >= 2 && activeParts[0] === p) {
      nextID = activeParts.slice(1).join(':');
    } else {
      const cached = modelCache?.[p]?.models ?? [];
      nextID = cached[0]?.id ?? '';
    }
    selectedModelID = nextID;
    const cachedSpec = (modelCache?.[p]?.models ?? []).find((m) => m.id === nextID) ?? null;
    syncOverrideFromModel(cachedSpec);
  }

  let currentStatus = $derived(
    secretStatuses.find((s) => s.provider === selectedProvider) ?? null
  );
  let currentModels = $derived<ModelSpec[]>(modelCache?.[selectedProvider]?.models ?? []);
  let selectedSpec = $derived.by<ModelSpec | null>(() => {
    const found = currentModels.find((m) => m.id === selectedModelID);
    if (found) return found;
    const profKey = `${selectedProvider}:${selectedModelID}`;
    return config.modelProfiles?.[profKey] ?? null;
  });

  let isLocalEndpoint = $derived(
    selectedProvider === ProviderID.ProviderOpenAICompat &&
      /^http:\/\/(localhost|127\.0\.0\.1|\[::1\])(?::\d+)?/i.test(baseURLInput.trim())
  );

  function syncOverrideFromModel(explicitSpec?: ModelSpec | null) {
    const profKey = `${selectedProvider}:${selectedModelID}`;
    const prof = config.modelProfiles?.[profKey] ?? explicitSpec ?? selectedSpec;
    const ov = prof?.override;
    ovInputTok = ov?.inputTokenLimit ? String(ov.inputTokenLimit) : '';
    ovOutputTok = ov?.outputTokenLimit ? String(ov.outputTokenLimit) : '';
    ovVision = ov?.supportsVision ?? prof?.supportsVision ?? false;
    ovPDF = ov?.supportsPDF ?? prof?.supportsPDF ?? false;
    ovAudio = ov?.supportsAudio ?? prof?.supportsAudio ?? false;
    ovVideo = ov?.supportsVideo ?? prof?.supportsVideo ?? false;
    ovTools = ov?.supportsTools ?? prof?.supportsTools ?? true;
    ovReasoning = ov?.supportsReasoning ?? prof?.supportsReasoning ?? false;
  }

  let modelFetchSeq = 0;

  function switchProvider(p: ProviderID) {
    modelFetchSeq++;
    selectedProvider = p;
    rawKeyInput = '';
    errMsg = '';
    infoMsg = '';
    busy = false;
    syncProviderFields(p);
  }

  async function saveKeyAndFetch() {
    if (!rawKeyInput.trim() || busy) return;
    const targetProvider = selectedProvider;
    const fetchSeq = ++modelFetchSeq;
    busy = true;
    errMsg = '';
    infoMsg = '';
    const keyToSubmit = rawKeyInput;
    // Immediately wipe input state in WebView memory before awaiting IPC.
    rawKeyInput = '';
    try {
      await bridge.config.SetProviderAPIKey(targetProvider, keyToSubmit, baseURLInput);
      const [statuses, updatedCfg] = await Promise.all([
        bridge.config.GetSecretStatuses(),
        bridge.config.GetConfig(),
      ]);
      onStatusesUpdated(statuses ?? []);
      onConfigUpdated(updatedCfg);
      if (
        shouldApplyModelFetch({
          fetchSeq,
          currentFetchSeq: modelFetchSeq,
          reqProvider: targetProvider,
          activeProvider: selectedProvider,
        })
      ) {
        infoMsg = 'DPAPI 암호화 저장 완료. 모델 목록을 불러오는 중...';
      }
      await fetchModelsInternal(targetProvider, fetchSeq);
    } catch (err) {
      if (
        shouldApplyModelFetch({
          fetchSeq,
          currentFetchSeq: modelFetchSeq,
          reqProvider: targetProvider,
          activeProvider: selectedProvider,
        })
      ) {
        errMsg = extractErrorMessage(err);
      }
    } finally {
      if (fetchSeq === modelFetchSeq) {
        busy = false;
      }
    }
  }

  async function deleteKey() {
    if (busy) return;
    const targetProvider = selectedProvider;
    const actionSeq = ++modelFetchSeq;
    busy = true;
    errMsg = '';
    infoMsg = '';
    try {
      await bridge.config.DeleteProviderAPIKey(targetProvider);
      const statuses = await bridge.config.GetSecretStatuses();
      onStatusesUpdated(statuses ?? []);
      if (
        shouldApplyModelFetch({
          fetchSeq: actionSeq,
          currentFetchSeq: modelFetchSeq,
          reqProvider: targetProvider,
          activeProvider: selectedProvider,
        })
      ) {
        infoMsg = '저장된 키를 삭제했습니다.';
      }
    } catch (err) {
      if (
        shouldApplyModelFetch({
          fetchSeq: actionSeq,
          currentFetchSeq: modelFetchSeq,
          reqProvider: targetProvider,
          activeProvider: selectedProvider,
        })
      ) {
        errMsg = extractErrorMessage(err);
      }
    } finally {
      if (actionSeq === modelFetchSeq) {
        busy = false;
      }
    }
  }

  async function fetchModels() {
    if (busy) return;
    const targetProvider = selectedProvider;
    const fetchSeq = ++modelFetchSeq;
    busy = true;
    errMsg = '';
    infoMsg = '';
    try {
      // Save endpoint change first if modified.
      const updatedCfg = await bridge.config.SavePreferences({
        window: config.window,
        media: config.media,
        endpoints: {
          ...config.endpoints,
          [targetProvider]: baseURLInput,
        },
        autoLoadWorkspaceRules,
      });
      onConfigUpdated(updatedCfg);
      await fetchModelsInternal(targetProvider, fetchSeq);
    } catch (err) {
      if (
        shouldApplyModelFetch({
          fetchSeq,
          currentFetchSeq: modelFetchSeq,
          reqProvider: targetProvider,
          activeProvider: selectedProvider,
        })
      ) {
        errMsg = extractErrorMessage(err);
      }
    } finally {
      if (fetchSeq === modelFetchSeq) {
        busy = false;
      }
    }
  }

  async function fetchModelsInternal(targetProvider: ProviderID, fetchSeq: number) {
    const models = (await bridge.config.FetchModels(targetProvider)) ?? [];
    const latestCache = await bridge.config.GetModelCache();
    // Always persist latest cache in background even if the user switched provider tabs (A15-DBG-002).
    onCacheUpdated(latestCache);
    if (
      !shouldApplyModelFetch({
        fetchSeq,
        currentFetchSeq: modelFetchSeq,
        reqProvider: targetProvider,
        activeProvider: selectedProvider,
      })
    ) {
      return;
    }
    if (models.length > 0 && !models.some((m) => m.id === selectedModelID)) {
      selectedModelID = models[0].id;
    }
    const fetchedSpec = models.find((m) => m.id === selectedModelID) ?? null;
    syncOverrideFromModel(fetchedSpec);
    infoMsg = `${models.length}개 모델을 API에서 동적으로 불러왔습니다.`;
  }

  async function saveModelProfile() {
    if (!selectedModelID || busy) return;
    busy = true;
    errMsg = '';
    infoMsg = '';
    try {
      let override: ModelUserOverride | null = null;
      const inNum = Number(ovInputTok);
      const outNum = Number(ovOutputTok);
      const hasExistingOverride = Boolean(selectedSpec?.override);
      if (
        showOverride ||
        hasExistingOverride ||
        (Number.isFinite(inNum) && inNum > 0) ||
        (Number.isFinite(outNum) && outNum > 0)
      ) {
        override = {
          inputTokenLimit: Number.isFinite(inNum) && inNum > 0 ? Math.floor(inNum) : null,
          outputTokenLimit: Number.isFinite(outNum) && outNum > 0 ? Math.floor(outNum) : null,
          supportsVision: ovVision,
          supportsPDF: ovPDF,
          supportsAudio: ovAudio,
          supportsVideo: ovVideo,
          supportsTools: ovTools,
          supportsReasoning: ovReasoning,
        };
      }
      const updatedCfg = await bridge.config.SaveActiveModel(
        selectedProvider,
        selectedModelID,
        defaultReasoning,
        override
      );
      onConfigUpdated(updatedCfg);
      infoMsg = `활성 모델 저장 완료: ${selectedModelID} (기본 추론: ${defaultReasoning})`;
    } catch (err) {
      errMsg = extractErrorMessage(err);
    } finally {
      busy = false;
    }
  }

  async function saveMediaPrefs() {
    if (busy) return;
    busy = true;
    errMsg = '';
    infoMsg = '';
    try {
      const updatedCfg = await bridge.config.SavePreferences({
        window: {
          ...config.window,
          contentScalePct,
        },
        media: {
          maxUploadMiB: Number(maxUploadMiB) || 200,
          inlineThresholdMiB: Number(inlineThresholdMiB) || 15,
          enableGeminiNativeOffice: enableNativeOffice,
          autoDeleteRemoteOnSessionClose: autoDeleteRemote,
        },
        endpoints: {
          ...config.endpoints,
          [selectedProvider]: baseURLInput,
        },
        autoLoadWorkspaceRules,
      });
      onConfigUpdated(updatedCfg);
      infoMsg = '환경설정을 저장했습니다.';
    } catch (err) {
      errMsg = extractErrorMessage(err);
    } finally {
      busy = false;
    }
  }

  function startNewProfile() {
    editingProfileId = '';
    profileNameInput = '';
    profileDescInput = '';
    profileContentInput = '';
    errMsg = '';
    infoMsg = '새 마스터 프롬프트 프로파일을 작성한 뒤 저장하세요.';
  }

  async function savePromptProfile(activateAfter: boolean) {
    if (busy) return;
    busy = true;
    errMsg = '';
    infoMsg = '';
    try {
      const saved = await bridge.config.SavePromptProfile({
        id: editingProfileId,
        name: profileNameInput,
        description: profileDescInput,
        content: profileContentInput,
        isBuiltin: isEditingBuiltin,
        updatedAt: '',
      });
      const list = (await bridge.config.ListPromptProfiles()) ?? [];
      onPromptProfilesUpdated(list);
      syncProfileEditor(saved.id, list);

      if (activateAfter || saved.id === config.activePromptProfileId) {
        const updatedCfg = await bridge.config.SetActivePromptProfile(saved.id);
        onConfigUpdated(updatedCfg);
        infoMsg = `프로파일 '${saved.name}' 저장 및 즉시 활성화 완료 (열린 대화 다음 턴에 바로 반영됨).`;
      } else {
        infoMsg = `프로파일 '${saved.name}' 저장 완료.`;
      }
    } catch (err) {
      errMsg = extractErrorMessage(err);
    } finally {
      busy = false;
    }
  }

  async function deleteEditingProfile() {
    if (busy || !editingProfileId || isEditingBuiltin) return;
    const deletedName = editingProfile?.name || editingProfileId;
    busy = true;
    errMsg = '';
    infoMsg = '';
    try {
      await bridge.config.DeletePromptProfile(editingProfileId);
      const [list, updatedCfg] = await Promise.all([
        bridge.config.ListPromptProfiles(),
        bridge.config.GetConfig(),
      ]);
      const nextList = list ?? [];
      onPromptProfilesUpdated(nextList);
      onConfigUpdated(updatedCfg);
      syncProfileEditor(updatedCfg.activePromptProfileId || 'builtin_default', nextList);
      infoMsg = `프로파일 '${deletedName}'을(를) 삭제했습니다.`;
    } catch (err) {
      errMsg = extractErrorMessage(err);
    } finally {
      busy = false;
    }
  }

  async function refreshSearchMeta() {
    if (searchMetaLoading) return;
    searchMetaLoading = true;
    searchMetaErr = '';
    try {
      const [capsRes, statusRes] = await Promise.allSettled([
        bridge.search.GetSearchCapabilities(),
        bridge.search.GetSearchStatuses(),
      ]);
      const errs: string[] = [];
      if (capsRes.status === 'fulfilled') {
        onSearchCapsUpdated?.(capsRes.value ?? []);
      } else {
        errs.push(extractErrorMessage(capsRes.reason));
      }
      if (statusRes.status === 'fulfilled') {
        onSearchStatusesUpdated(statusRes.value ?? []);
      } else {
        errs.push(extractErrorMessage(statusRes.reason));
      }
      if (errs.length > 0) {
        searchMetaErr = errs[0];
      }
    } finally {
      searchMetaLoading = false;
    }
  }

  async function saveSearchKey(engineId: EngineID) {
    const raw = searchKeyInputs[engineId] ?? '';
    if (!raw.trim() || busy) return;
    busy = true;
    errMsg = '';
    infoMsg = '';
    // Wipe password field in WebView state immediately before awaiting IPC.
    searchKeyInputs = { ...searchKeyInputs, [engineId]: '' };
    try {
      await bridge.search.SetSearchAPIKey(engineId, raw);
      const statuses = await bridge.search.GetSearchStatuses();
      onSearchStatusesUpdated(statuses ?? []);
      infoMsg = `${displayForSearch(engineId)} API 키를 DPAPI 금고에 저장했습니다.`;
    } catch (err) {
      errMsg = extractErrorMessage(err);
    } finally {
      busy = false;
    }
  }

  async function deleteSearchKey(engineId: EngineID) {
    if (busy) return;
    busy = true;
    errMsg = '';
    infoMsg = '';
    try {
      await bridge.search.DeleteSearchAPIKey(engineId);
      const [statuses, updatedCfg] = await Promise.all([
        bridge.search.GetSearchStatuses(),
        bridge.config.GetConfig(),
      ]);
      onSearchStatusesUpdated(statuses ?? []);
      onConfigUpdated(updatedCfg);
      searchActiveEngine = updatedCfg.search?.activeEngine ?? '';
      const nextTests = { ...searchTestResults };
      delete nextTests[engineId];
      searchTestResults = nextTests;
      infoMsg = `${displayForSearch(engineId)} 키를 삭제했습니다.`;
    } catch (err) {
      errMsg = extractErrorMessage(err);
    } finally {
      busy = false;
    }
  }

  async function testSearchEngine(engineId: EngineID) {
    if (busy) return;
    busy = true;
    errMsg = '';
    infoMsg = '';
    try {
      const res = await bridge.search.TestSearchEngine(engineId);
      searchTestResults = { ...searchTestResults, [engineId]: res };
      if (res.ok) {
        infoMsg = res.message;
      } else {
        errMsg = res.message;
      }
    } catch (err) {
      errMsg = extractErrorMessage(err);
    } finally {
      busy = false;
    }
  }

  function moveFallbackOrder(idx: number, delta: number) {
    const target = idx + delta;
    if (target < 0 || target >= searchFallbackOrder.length) return;
    const next = [...searchFallbackOrder];
    const [picked] = next.splice(idx, 1);
    next.splice(target, 0, picked);
    searchFallbackOrder = next;
  }

  async function saveSearchSettings() {
    if (busy) return;
    busy = true;
    errMsg = '';
    infoMsg = '';
    try {
      const updated = await bridge.search.SaveSearchConfig({
        activeEngine: searchActiveEngine,
        autoFallback: searchAutoFallback,
        fallbackOrder: searchFallbackOrder,
        maxResults: Math.min(8, Math.max(1, Number(searchMaxResults) || 5)),
      });
      onConfigUpdated(updated);
      searchActiveEngine = updated.search?.activeEngine ?? '';
      searchAutoFallback = updated.search?.autoFallback ?? false;
      searchFallbackOrder =
        updated.search?.fallbackOrder && updated.search.fallbackOrder.length > 0
          ? [...updated.search.fallbackOrder]
          : [...defaultFallbackOrder];
      searchMaxResults = updated.search?.maxResults || 5;
      infoMsg = searchActiveEngine
        ? `웹 검색 기본 엔진 '${displayForSearch(searchActiveEngine)}' 저장 완료 (열린 대화 다음 턴에 즉시 반영).`
        : '웹 검색 설정을 저장했습니다 (현재 OFF).';
    } catch (err) {
      errMsg = extractErrorMessage(err);
    } finally {
      busy = false;
    }
  }

  async function resetCorruptVault() {
    if (busy) return;
    busy = true;
    try {
      const backup = await bridge.config.ResetCorruptVault();
      const [statuses, sStatuses] = await Promise.all([
        bridge.config.GetSecretStatuses(),
        bridge.search.GetSearchStatuses(),
      ]);
      onStatusesUpdated(statuses ?? []);
      onSearchStatusesUpdated(sStatuses ?? []);
      onVaultCleared();
      infoMsg = `손상된 Vault를 백업(${backup}) 후 초기화했습니다.`;
    } catch (err) {
      errMsg = extractErrorMessage(err);
    } finally {
      busy = false;
    }
  }

  async function toggleSkill(name: string, nextEnabled: boolean) {
    if (busy) return;
    busy = true;
    errMsg = '';
    infoMsg = '';
    try {
      const updated = await bridge.skills.SetSkillEnabled(name, nextEnabled);
      onSkillsUpdated(updated ?? []);
    } catch (err) {
      errMsg = extractErrorMessage(err);
    } finally {
      busy = false;
    }
  }

  async function editSkill(name: string) {
    if (busy) return;
    busy = true;
    errMsg = '';
    infoMsg = '';
    try {
      const det = await bridge.skills.GetSkillDetail(name);
      onOpenSkillAuthor(
        {
          name: det.meta.name,
          description: det.meta.description,
          license: det.meta.license ?? '',
          compatibility: det.meta.compatibility ?? '',
          metadata: det.meta.metadata ?? null,
          allowedTools: det.meta.allowedTools ?? [],
          body: det.body,
          resources: null,
          rawMarkdown: det.rawMarkdown,
          valid: det.meta.valid,
          validationErrors: det.meta.validationError ? [det.meta.validationError] : null,
        },
        true,
        det.resources ?? []
      );
    } catch (err) {
      errMsg = extractErrorMessage(err);
    } finally {
      busy = false;
    }
  }

  async function importSkillFolder() {
    if (busy) return;
    busy = true;
    errMsg = '';
    infoMsg = '';
    try {
      const imported = await bridge.skills.ImportSkillFromDialog();
      const nextList = await bridge.skills.ListSkills();
      onSkillsUpdated(nextList ?? []);
      infoMsg = `스킬 '${imported.name}' 가져오기 완료 (필요 시 스위치를 켜 활성화하세요).`;
    } catch (err) {
      const msg = extractErrorMessage(err);
      if (!msg.includes('취소')) {
        errMsg = msg;
      }
    } finally {
      busy = false;
    }
  }

  async function openSkillFolder(name: string) {
    errMsg = '';
    try {
      await bridge.skills.OpenSkillFolder(name);
    } catch (err) {
      errMsg = extractErrorMessage(err);
    }
  }

  async function deleteSkill(name: string) {
    if (busy) return;
    busy = true;
    errMsg = '';
    infoMsg = '';
    try {
      await bridge.skills.DeleteSkill(name);
      confirmDeleteSkill = '';
      const nextList = await bridge.skills.ListSkills();
      onSkillsUpdated(nextList ?? []);
      infoMsg = `스킬 '${name}' 삭제 완료.`;
    } catch (err) {
      errMsg = extractErrorMessage(err);
    } finally {
      busy = false;
    }
  }

  function diagForHost(host: string): HostDiagStatus | null {
    return (gitDiag?.hosts ?? []).find((h) => h.host.toLowerCase() === host.toLowerCase()) ?? null;
  }

  function defaultSampleURL(host: string, platform: string): string {
    if (host === 'github.com' || platform === 'github') {
      return `https://${host}/octocat/Hello-World.git`;
    }
    return `https://${host}/gitlab-org/gitlab-test.git`;
  }

  async function refreshGitDiagAndCache() {
    if (gitDiagLoading) return;
    gitDiagLoading = true;
    try {
      const [diag, repos, legacy] = await Promise.all([
        bridge.git.DiagnoseGitEnv(),
        bridge.git.ListCachedRepos(),
        bridge.git.ListLegacyRemoteHistories(),
      ]);
      gitDiag = diag;
      cachedRepos = repos ?? [];
      legacyHistories = legacy ?? [];
    } catch (err) {
      errMsg = extractErrorMessage(err);
    } finally {
      gitDiagLoading = false;
    }
  }

  async function saveGitSettingsInternal() {
    const updated = await bridge.git.SaveGitConfig({
      customGitPath: gitCustomPath.trim(),
      maxRepoSizeMiB: Number(gitMaxSizeMiB) || 500,
      hosts: gitHosts,
    });
    onConfigUpdated(updated);
    gitCustomPath = updated.git?.customGitPath ?? '';
    gitMaxSizeMiB = updated.git?.maxRepoSizeMiB || 500;
    gitHosts = (updated.git?.hosts ?? []).map((h) => ({ ...h }));
  }

  async function saveGitSettings() {
    if (busy) return;
    busy = true;
    errMsg = '';
    infoMsg = '';
    try {
      await saveGitSettingsInternal();
      await refreshGitDiagAndCache();
      infoMsg = 'Git 원격 저장소 및 호스트 인증 설정을 저장했습니다.';
    } catch (err) {
      errMsg = extractErrorMessage(err);
    } finally {
      busy = false;
    }
  }

  function addCustomGitHost() {
    const cleanHost = newHostName.trim().toLowerCase().replace(/^https?:\/\//, '').replace(/\/.*$/, '');
    if (!cleanHost) return;
    if (gitHosts.some((h) => h.host.toLowerCase() === cleanHost)) {
      errMsg = `이미 등록된 호스트입니다: ${cleanHost}`;
      return;
    }
    gitHosts = [
      ...gitHosts,
      {
        host: cleanHost,
        platform: newHostPlatform,
        authMode: 'auto',
        sshKeyPath: '',
      },
    ];
    newHostName = '';
    errMsg = '';
    infoMsg = `호스트 '${cleanHost}'를 추가했습니다. [Git 설정 저장]으로 확정하세요.`;
  }

  function removeCustomGitHost(host: string) {
    if (host === 'github.com' || host === 'gitlab.com') return;
    gitHosts = gitHosts.filter((h) => h.host !== host);
  }

  async function saveHostPAT(host: string) {
    const raw = gitPatInputs[host] ?? '';
    if (!raw.trim() || busy) return;
    busy = true;
    errMsg = '';
    infoMsg = '';
    gitPatInputs = { ...gitPatInputs, [host]: '' };
    try {
      if (gitDirty) {
        await saveGitSettingsInternal();
      }
      await bridge.git.SetGitHostPAT(host, raw);
      await refreshGitDiagAndCache();
      infoMsg = `${host} PAT를 DPAPI 금고에 안전하게 저장했습니다.`;
    } catch (err) {
      errMsg = extractErrorMessage(err);
    } finally {
      busy = false;
    }
  }

  async function deleteHostPAT(host: string) {
    if (busy) return;
    busy = true;
    errMsg = '';
    infoMsg = '';
    try {
      await bridge.git.DeleteGitHostPAT(host);
      await refreshGitDiagAndCache();
      infoMsg = `${host} PAT를 삭제했습니다.`;
    } catch (err) {
      errMsg = extractErrorMessage(err);
    } finally {
      busy = false;
    }
  }

  async function saveSSHPassphrase(host: string) {
    const raw = gitPassInputs[host] ?? '';
    if (!raw.trim() || busy) return;
    busy = true;
    errMsg = '';
    infoMsg = '';
    gitPassInputs = { ...gitPassInputs, [host]: '' };
    try {
      if (gitDirty) {
        await saveGitSettingsInternal();
      }
      await bridge.git.SetSSHKeyPassphrase(host, raw);
      await refreshGitDiagAndCache();
      infoMsg = `${host} SSH 키 패스프레이즈를 저장했습니다.`;
    } catch (err) {
      errMsg = extractErrorMessage(err);
    } finally {
      busy = false;
    }
  }

  async function deleteSSHPassphrase(host: string) {
    if (busy) return;
    busy = true;
    errMsg = '';
    infoMsg = '';
    try {
      await bridge.git.DeleteSSHKeyPassphrase(host);
      await refreshGitDiagAndCache();
      infoMsg = `${host} SSH 패스프레이즈를 삭제했습니다.`;
    } catch (err) {
      errMsg = extractErrorMessage(err);
    } finally {
      busy = false;
    }
  }

  async function testGitHost(host: string, platform: string) {
    if (busy) return;
    const sample = (gitTestURLs[host] ?? '').trim() || defaultSampleURL(host, platform);
    busy = true;
    errMsg = '';
    infoMsg = '';
    const clearedPrompts = { ...gitTestSSHPrompts };
    delete clearedPrompts[host];
    gitTestSSHPrompts = clearedPrompts;
    try {
      if (gitDirty) {
        await saveGitSettingsInternal();
      }
      const res = await bridge.git.TestGitHostConnection(host, sample);
      if (!res.ok) {
        const prompt = parseSSHHostKeyPrompt(res.message);
        if (prompt) {
          gitTestSSHPrompts = { ...gitTestSSHPrompts, [host]: prompt };
        }
      }
      gitTestResults = { ...gitTestResults, [host]: res };
    } catch (err) {
      const msg = extractErrorMessage(err);
      const prompt = parseSSHHostKeyPrompt(msg);
      if (prompt) {
        gitTestSSHPrompts = { ...gitTestSSHPrompts, [host]: prompt };
      }
      gitTestResults = {
        ...gitTestResults,
        [host]: {
          ok: false,
          host,
          effectiveAuth: '',
          message: msg,
          latencyMs: 0,
        },
      };
    } finally {
      busy = false;
    }
  }

  async function confirmGitHostSSHKeyAndRetry(host: string, platform: string) {
    const prompt = gitTestSSHPrompts[host];
    if (!prompt || busy) return;
    busy = true;
    errMsg = '';
    infoMsg = '';
    try {
      await bridge.git.ConfirmSSHHostKey(prompt.host, prompt.port, prompt.fingerprint);
      const cleared = { ...gitTestSSHPrompts };
      delete cleared[host];
      gitTestSSHPrompts = cleared;
      const sample = (gitTestURLs[host] ?? '').trim() || defaultSampleURL(host, platform);
      const res = await bridge.git.TestGitHostConnection(host, sample);
      gitTestResults = { ...gitTestResults, [host]: res };
    } catch (err) {
      errMsg = extractErrorMessage(err);
    } finally {
      busy = false;
    }
  }

  async function deleteCachedRepo(repoKey: string) {
    if (busy) return;
    busy = true;
    errMsg = '';
    infoMsg = '';
    try {
      await bridge.git.DeleteCachedRepo(repoKey);
      cachedRepos = (await bridge.git.ListCachedRepos()) ?? [];
      legacyHistories = (await bridge.git.ListLegacyRemoteHistories()) ?? [];
      onWorkspaceDisconnected?.();
      infoMsg = '원격 레포 캐시를 삭제했습니다.';
    } catch (err) {
      errMsg = extractErrorMessage(err);
    } finally {
      busy = false;
    }
  }

  async function adoptLegacyHistory(legacyHash: string) {
    if (busy) return;
    busy = true;
    errMsg = '';
    infoMsg = '';
    try {
      await bridge.git.AdoptLegacyRemoteHistory(legacyHash);
      legacyHistories = (await bridge.git.ListLegacyRemoteHistories()) ?? [];
      infoMsg = '선택한 구버전 원격 대화·인계 문서를 현재 원격 저장소로 승계했습니다.';
    } catch (err) {
      errMsg = extractErrorMessage(err);
      try {
        legacyHistories = (await bridge.git.ListLegacyRemoteHistories()) ?? [];
      } catch {
        // Preserve original adoption error message.
      }
    } finally {
      busy = false;
    }
  }

  async function refreshBrowserStatus() {
    if (browserDiagLoading) return;
    browserDiagLoading = true;
    try {
      const st = await bridge.browser.GetStatus();
      onBrowserStatusUpdated?.(st);
    } catch (err) {
      errMsg = extractErrorMessage(err);
    } finally {
      browserDiagLoading = false;
    }
  }

  async function saveBrowserSettings() {
    if (busy) return;
    busy = true;
    errMsg = '';
    infoMsg = '';
    try {
      const saved = await bridge.browser.SaveBrowserConfig({
        customBrowserPath: browserCustomPath.trim(),
        defaultViewport: browserDefaultViewport || 'desktop',
        idleTimeoutMinutes: Math.min(30, Math.max(3, Number(browserIdleTimeout) || 10)),
        allowArbitraryPublicHttps: browserAllowArbitraryHttps,
      });
      browserCustomPath = saved.customBrowserPath ?? '';
      browserDefaultViewport = saved.defaultViewport || 'desktop';
      browserIdleTimeout = saved.idleTimeoutMinutes || 10;
      browserAllowArbitraryHttps = saved.allowArbitraryPublicHttps ?? false;
      const [updatedCfg, st] = await Promise.all([
        bridge.config.GetConfig(),
        bridge.browser.GetStatus(),
      ]);
      onConfigUpdated(updatedCfg);
      onBrowserStatusUpdated?.(st);
      infoMsg = '브라우저 설정을 저장했습니다 (PDF 내보내기 실행기 경로와 공용).';
    } catch (err) {
      errMsg = extractErrorMessage(err);
    } finally {
      busy = false;
    }
  }
</script>

{#if open}
  {#if !docked}
    <button
      type="button"
      class="drawer-backdrop"
      aria-label="Settings 드로어 닫기"
      disabled={busy}
      onclick={() => {
        if (!busy) onClose();
      }}
    ></button>
  {/if}
  <aside class="drawer" class:is-docked={docked} aria-label="API 및 모델 설정" data-drawer="settings">
    <header class="drawer-head">
      <div class="head-title">
        <span class="title-main">Settings</span>
        <span class="sec-chip mono">DPAPI PROTECTED</span>
      </div>
      {#if !docked}
        <button
          type="button"
          class="sm-btn"
          disabled={busy}
          onclick={() => {
            if (!busy) onClose();
          }}
        >
          닫기
        </button>
      {/if}
    </header>

    <div class="settings-tabs" role="tablist" aria-label="Settings 섹션">
      <button
        type="button"
        role="tab"
        aria-selected={activeTab === 'model'}
        class="settings-tab"
        class:active={activeTab === 'model'}
        onclick={() => {
          activeTab = 'model';
          errMsg = '';
          infoMsg = '';
        }}
      >
        모델
      </button>
      <button
        type="button"
        role="tab"
        aria-selected={activeTab === 'search'}
        class="settings-tab"
        class:active={activeTab === 'search'}
        onclick={() => {
          activeTab = 'search';
          errMsg = '';
          infoMsg = '';
          void refreshSearchMeta();
        }}
      >
        검색
      </button>
      <button
        type="button"
        role="tab"
        aria-selected={activeTab === 'skills'}
        class="settings-tab"
        class:active={activeTab === 'skills'}
        onclick={() => {
          activeTab = 'skills';
          errMsg = '';
          infoMsg = '';
        }}
      >
        스킬
      </button>
      <button
        type="button"
        role="tab"
        aria-selected={activeTab === 'git'}
        class="settings-tab"
        class:active={activeTab === 'git'}
        onclick={() => {
          activeTab = 'git';
          errMsg = '';
          infoMsg = '';
          void refreshGitDiagAndCache();
        }}
      >
        Git
      </button>
      <button
        type="button"
        role="tab"
        aria-selected={activeTab === 'browser'}
        class="settings-tab"
        class:active={activeTab === 'browser'}
        onclick={() => {
          activeTab = 'browser';
          errMsg = '';
          infoMsg = '';
          void refreshBrowserStatus();
        }}
      >
        브라우저
      </button>
      <button
        type="button"
        role="tab"
        aria-selected={activeTab === 'general'}
        class="settings-tab"
        class:active={activeTab === 'general'}
        onclick={() => {
          activeTab = 'general';
          errMsg = '';
          infoMsg = '';
        }}
      >
        일반
      </button>
    </div>

    <div class="settings-scroll">
      {#if vaultCorruptError}
        <div class="box err-box">
          <div class="box-title">Vault 복호화 오류</div>
          <p class="small-note">{vaultCorruptError}</p>
          <button type="button" class="sm-btn danger" disabled={busy} onclick={resetCorruptVault}>
            손상된 Vault 백업 후 초기화
          </button>
        </div>
      {/if}

      {#if errMsg}
        <div class="banner err" role="alert">{errMsg}</div>
      {/if}
      {#if infoMsg}
        <div class="banner ok" role="status">{infoMsg}</div>
      {/if}

      {#if activeTab === 'model'}

      <div class="prov-tabs" role="tablist" aria-label="LLM 제공자">
        {#each providers as p (p.id)}
          <button
            type="button"
            role="tab"
            aria-selected={selectedProvider === p.id}
            class="prov-tab"
            class:active={selectedProvider === p.id}
            onclick={() => switchProvider(p.id)}
          >
            {p.label}
          </button>
        {/each}
      </div>

      <section class="sec-card">
        <div class="card-head">
          <span>API 연결 및 키 (WebView 비노출)</span>
          {#if isLocalEndpoint}
            <span class="local-badge mono">LOCAL</span>
          {/if}
        </div>

        <label class="field">
          <span class="field-lbl">Base URL</span>
          <input type="url" class="mono" bind:value={baseURLInput} />
        </label>

        <div class="key-status-row mono">
          <span>상태:</span>
          {#if currentStatus?.configured}
            <span class="configured-ok">등록됨 ({currentStatus.maskedHint})</span>
            <button type="button" class="sm-btn" disabled={busy} onclick={deleteKey}>키 삭제</button>
          {:else}
            <span class="configured-none">키 미등록</span>
          {/if}
        </div>

        <label class="field">
          <span class="field-lbl">새 API 키 (저장 후 입력창에서 즉시 소거됨)</span>
          <div class="inline-row">
            <input
              type="password"
              autocomplete="off"
              placeholder="API 키 입력..."
              bind:value={rawKeyInput}
            />
            <button
              type="button"
              class="sm-btn primary"
              disabled={!rawKeyInput.trim() || busy}
              onclick={saveKeyAndFetch}
            >
              키 저장
            </button>
          </div>
        </label>
      </section>

      <section class="sec-card">
        <div class="card-head">
          <span>동적 모델 선택 (Zero-Hardcoding)</span>
          <button
            type="button"
            class="sm-btn"
            disabled={(!currentStatus?.configured && !isLocalEndpoint) || busy}
            onclick={fetchModels}
          >
            모델 불러오기
          </button>
        </div>

        {#if currentModels.length === 0}
          <div class="small-note">
            캐시된 모델이 없습니다. API 키를 저장하거나 [모델 불러오기]를 눌러 제공자 API에서 최신 목록을 가져오세요.
          </div>
        {:else}
          <label class="field">
            <span class="field-lbl">모델 목록 ({currentModels.length}개)</span>
            <select
              title={selectedSpec ? `${selectedSpec.displayName || selectedModelID} (${selectedModelID})` : selectedModelID}
              aria-describedby="settings-model-identity"
              bind:value={selectedModelID}
              onchange={() =>
                syncOverrideFromModel(currentModels.find((m) => m.id === selectedModelID) ?? null)}
            >
              {#each currentModels as m (m.id)}
                <option value={m.id}>{m.displayName && m.displayName !== m.id ? `${m.displayName} (${m.id})` : m.id}</option>
              {/each}
            </select>
          </label>
          <div id="settings-model-identity" class="model-identity mono">
            {#if selectedSpec?.displayName && selectedSpec.displayName !== selectedModelID}
              <span>{selectedSpec.displayName}</span>
            {/if}
            <span>{selectedModelID}</span>
          </div>
        {/if}

        {#if selectedSpec}
          <div class="spec-grid mono">
            <div>
              <span class="k">입력 한계:</span>
              <span>
                {selectedSpec.inputTokenLimit > 0
                  ? `${formatTokenCount(selectedSpec.inputTokenLimit)} tok`
                  : 'API 미제공 (기본 32,000)'}
              </span>
            </div>
            <div>
              <span class="k">출력 한계:</span>
              <span>
                {selectedSpec.outputTokenLimit > 0
                  ? `${formatTokenCount(selectedSpec.outputTokenLimit)} tok`
                  : 'API 미제공 (기본 4,096)'}
              </span>
            </div>
            <div>
              <span class="k">추론 지원:</span>
              <span>
                {#if selectedSpec.reasoningParamMode === 'none'}
                  미지원 (API 400 자동 감지)
                {:else if selectedSpec.override?.supportsReasoning ?? selectedSpec.supportsReasoning}
                  지원{selectedSpec.reasoningParamMode ? ` (${selectedSpec.reasoningParamMode})` : ''}
                {:else}
                  API 미명시 (전송 시 자동 감지)
                {/if}
              </span>
            </div>
            <div>
              <span class="k">스펙 출처:</span>
              <span>{selectedSpec.specsSource}</span>
            </div>
          </div>
        {/if}

        {#if currentModels.length > 0 || selectedModelID !== ''}
          <label class="field">
            <span class="field-lbl">기본 추론 수준 (대화창에서 변경 가능)</span>
            <select bind:value={defaultReasoning}>
              {#each REASONING_LEVEL_OPTIONS as opt (opt.value)}
                <option value={opt.value}>{opt.label}</option>
              {/each}
            </select>
          </label>
        {/if}

        <button
          type="button"
          class="link-btn"
          onclick={() => (showOverride = !showOverride)}
        >
          {showOverride ? '▾ 사양 직접 보정 접기' : '▸ 사양 직접 보정 (UserOverride)'}
        </button>

        {#if showOverride}
          <div class="override-box">
            <div class="two-col">
              <label class="field">
                <span class="field-lbl">입력 토큰 상한</span>
                <input type="number" min="0" placeholder="예: 128000" bind:value={ovInputTok} />
              </label>
              <label class="field">
                <span class="field-lbl">출력 토큰 상한</span>
                <input type="number" min="0" placeholder="예: 8192" bind:value={ovOutputTok} />
              </label>
            </div>
            <div class="cap-checks">
              <label><input type="checkbox" bind:checked={ovVision} /> Vision</label>
              <label><input type="checkbox" bind:checked={ovPDF} /> PDF</label>
              <label><input type="checkbox" bind:checked={ovAudio} /> Audio</label>
              <label><input type="checkbox" bind:checked={ovVideo} /> Video</label>
              <label><input type="checkbox" bind:checked={ovTools} /> Tools</label>
              <label><input type="checkbox" bind:checked={ovReasoning} /> Reasoning</label>
            </div>
          </div>
        {/if}

        <button
          type="button"
          class="sm-btn primary full-w"
          disabled={!selectedModelID || busy}
          onclick={saveModelProfile}
        >
          프로필 저장
        </button>
      </section>

      <section class="sec-card">
        <div class="card-head">
          <span>마스터 프롬프트 프로파일</span>
          <button type="button" class="sm-btn" disabled={busy} onclick={startNewProfile}>
            + 새 프로파일
          </button>
        </div>

        <label class="field">
          <span class="field-lbl">편집할 프로파일 선택</span>
          <select
            value={editingProfileId}
            onchange={(ev) => syncProfileEditor((ev.currentTarget as HTMLSelectElement).value)}
          >
            {#if !editingProfileId}
              <option value="">(새 프로파일 작성 중)</option>
            {/if}
            {#each promptProfiles as prof (prof.id)}
              <option value={prof.id}>
                {prof.name}{prof.id === config.activePromptProfileId ? ' [활성]' : ''}
              </option>
            {/each}
          </select>
        </label>

        <label class="field">
          <span class="field-lbl">이름</span>
          <input
            type="text"
            maxlength="80"
            placeholder="예: 엄격한 보안 리뷰어"
            bind:value={profileNameInput}
          />
        </label>

        <label class="field">
          <span class="field-lbl">설명 (선택)</span>
          <input
            type="text"
            maxlength="160"
            placeholder="예: 인증·입력검증·레이스 컨디션 중심 검토"
            bind:value={profileDescInput}
          />
        </label>

        <label class="field">
          <div class="prof-meta">
            <span class="field-lbl">마스터 프롬프트 본문</span>
            <span class="mono">{profileBytes.toLocaleString('en-US')} / 32,768 B</span>
          </div>
          <textarea
            class="prompt-editor mono"
            rows="6"
            placeholder="페르소나, 리뷰 기준, 출력 포맷 규칙을 입력하세요..."
            bind:value={profileContentInput}
          ></textarea>
        </label>

        <p class="small-note">
          우선순위: Core 보안 &gt; 마스터 프롬프트 &gt; 로컬 AGENTS/CLAUDE.md. 활성 프로파일 변경 시 새 세션을 열지 않아도 기존 대화의 다음 턴부터 즉시 반영됩니다.
        </p>

        <div class="prof-actions">
          <button
            type="button"
            class="sm-btn"
            disabled={busy || !profileNameInput.trim() || !profileContentInput.trim()}
            onclick={() => savePromptProfile(false)}
          >
            저장
          </button>
          <button
            type="button"
            class="sm-btn primary"
            disabled={busy || !profileNameInput.trim() || !profileContentInput.trim()}
            onclick={() => savePromptProfile(true)}
          >
            저장 후 활성화
          </button>
          <button
            type="button"
            class="sm-btn danger"
            disabled={busy || !editingProfileId || isEditingBuiltin}
            title={isEditingBuiltin ? '기본 내장 프로파일은 삭제할 수 없습니다' : '선택한 프로파일 삭제'}
            onclick={deleteEditingProfile}
          >
            삭제
          </button>
        </div>
      </section>
      {:else if activeTab === 'search'}
      <section class="sec-card" data-search-step="keys">
        <div class="card-head">
          <span>1단계 · 검색엔진 API 키 등록</span>
          <div class="cap-chips mono">
            <span class="sec-chip">DPAPI</span>
            <button
              type="button"
              class="mini-reset-btn"
              disabled={searchMetaLoading}
              onclick={() => void refreshSearchMeta()}
              title="검색엔진 목록 및 키 상태 다시 불러오기"
            >
              {searchMetaLoading ? '갱신 중…' : '↻ 새로고침'}
            </button>
          </div>
        </div>

        {#if searchMetaErr}
          <div class="test-note err mono" role="alert">
            <span>{searchMetaErr}</span>
            <button
              type="button"
              class="mini-reset-btn"
              style="margin-left: 6px;"
              disabled={searchMetaLoading}
              onclick={() => void refreshSearchMeta()}
            >
              다시 불러오기
            </button>
          </div>
        {/if}

        {#if searchCaps.length === 0}
          {#if searchMetaLoading}
            <p class="small-note">검색엔진 목록을 불러오는 중입니다...</p>
          {:else}
            <div class="test-note err mono">
              <span>등록 가능한 검색엔진 목록을 불러오지 못했습니다.</span>
              <button
                type="button"
                class="mini-reset-btn"
                style="margin-left: 6px;"
                onclick={() => void refreshSearchMeta()}
              >
                다시 불러오기
              </button>
            </div>
          {/if}
        {:else}
          <div class="search-engine-pills" role="tablist" aria-label="검색엔진 선택">
            {#each searchCaps as cap (cap.engineId)}
              {@const st = statusForSearch(cap.engineId)}
              {@const isSel = activeSearchKeyCap?.engineId === cap.engineId}
              <button
                type="button"
                role="tab"
                aria-selected={isSel}
                class="search-engine-pill mono"
                class:active={isSel}
                class:configured={Boolean(st?.configured)}
                onclick={() => (selectedSearchKeyEngine = cap.engineId)}
              >
                <span>{cap.displayName}</span>
                {#if st?.configured}
                  <span class="engine-ready-dot" title="등록됨" aria-label="등록됨">✓</span>
                {/if}
              </button>
            {/each}
          </div>

          {#if activeSearchKeyCap}
            {@const cap = activeSearchKeyCap}
            {@const st = statusForSearch(cap.engineId)}
            {@const tRes = searchTestResults[cap.engineId]}
            <div class="search-selected-panel">
              <div class="card-head">
                <span>{cap.displayName}</span>
                <div class="cap-chips mono">
                  <span class="cap-pill">{cap.queryStyle}</span>
                  <span class="cap-pill">검색</span>
                  {#if cap.supportsContentExtract}
                    <span class="cap-pill accent">본문추출</span>
                  {/if}
                </div>
              </div>

              <p class="small-note">{cap.freeTierSummary}</p>

              <div class="key-status-row mono">
                <span>상태:</span>
                {#if st?.configured}
                  <span class="configured-ok">등록됨 ({st.maskedHint})</span>
                  <button type="button" class="sm-btn" disabled={busy} onclick={() => deleteSearchKey(cap.engineId)}>
                    키 삭제
                  </button>
                {:else}
                  <span class="configured-none">키 미등록</span>
                {/if}
              </div>

              <div class="inline-row">
                <input
                  type="password"
                  autocomplete="off"
                  placeholder={`${cap.displayName} API 키 입력...`}
                  value={searchKeyInputs[cap.engineId] ?? ''}
                  oninput={(ev) => {
                    searchKeyInputs = {
                      ...searchKeyInputs,
                      [cap.engineId]: (ev.currentTarget as HTMLInputElement).value,
                    };
                  }}
                />
                <button
                  type="button"
                  class="sm-btn primary"
                  disabled={!(searchKeyInputs[cap.engineId] ?? '').trim() || busy}
                  onclick={() => saveSearchKey(cap.engineId)}
                >
                  키 저장
                </button>
              </div>

              <div class="search-test-row">
                <button
                  type="button"
                  class="sm-btn"
                  disabled={!st?.configured || busy}
                  onclick={() => testSearchEngine(cap.engineId)}
                >
                  연결 테스트
                </button>
                <span class="credit-note">테스트 시 1쿼리/크레딧 소모</span>
              </div>

              {#if tRes}
                <div class="test-note mono" class:ok={tRes.ok} class:err={!tRes.ok}>
                  {tRes.message}
                </div>
              {/if}
            </div>
          {/if}
        {/if}
      </section>

      <section class="sec-card" data-search-step="policy">
        <div class="card-head">
          <span>2단계 · 기본 웹 검색 정책 &amp; 폴백</span>
        </div>

        {#if configuredSearchCaps.length === 0}
          <p class="small-note">
            먼저 위 1단계에서 사용할 검색엔진(예: Tavily, Exa 등)의 API 키를 1개 이상 저장하세요.
          </p>
        {/if}

        <label class="field">
          <span class="field-lbl">기본 활성 검색엔진 (대화 제어 바의 [검색]에서도 즉시 전환 가능)</span>
          <select bind:value={searchActiveEngine}>
            <option value="">OFF (비활성)</option>
            {#each configuredSearchCaps as eng (eng.engineId)}
              <option value={eng.engineId}>{eng.displayName}</option>
            {/each}
          </select>
        </label>

        <div class="two-col">
          <label class="field">
            <span class="field-lbl">최대 결과 수 (1~8)</span>
            <input type="number" min="1" max="8" bind:value={searchMaxResults} />
          </label>
          <div class="field">
            <span class="field-lbl">요청 타임아웃 · 상한</span>
            <div class="static-spec mono">15s · 12K/16K</div>
          </div>
        </div>

        <label class="chk-row">
          <input type="checkbox" bind:checked={searchAutoFallback} />
          <span>한도 초과(429/402) 시 다음 등록 엔진으로 자동 폴백 (Opt-in)</span>
        </label>

        <div class="field">
          <span class="field-lbl">자동 폴백 우선순위</span>
          <div class="fallback-list">
            {#each searchFallbackOrder as engId, idx (engId)}
              {@const isReg = statusForSearch(engId)?.configured}
              <div class="fallback-item mono">
                <span class="fb-rank">{idx + 1}.</span>
                <span class="fb-name">{displayForSearch(engId)}</span>
                <span class="fb-badge" class:ready={isReg}>{isReg ? '등록' : '미등록'}</span>
                <button
                  type="button"
                  class="mini-btn"
                  disabled={idx === 0 || busy}
                  onclick={() => moveFallbackOrder(idx, -1)}
                  aria-label="위로 이동"
                >
                  ↑
                </button>
                <button
                  type="button"
                  class="mini-btn"
                  disabled={idx === searchFallbackOrder.length - 1 || busy}
                  onclick={() => moveFallbackOrder(idx, 1)}
                  aria-label="아래로 이동"
                >
                  ↓
                </button>
              </div>
            {/each}
          </div>
        </div>

        <button type="button" class="sm-btn primary full-w" disabled={busy} onclick={saveSearchSettings}>
          검색 설정 저장
        </button>
      </section>
      {:else if activeTab === 'skills'}
      <section class="sec-card">
        <div class="card-head">
          <span>앱 전용 Read-Only 스킬 (SKILL.md)</span>
          <span class="sec-chip mono">NO SCRIPTS</span>
        </div>
        <p class="small-note">
          <code>%LOCALAPPDATA%\CodeMentor\skills\</code>만 격리 로드하며, 외부 프로젝트의 <code>.agents/skills</code>나 <code>scripts/</code> 실행은 차단됩니다.
        </p>
        <div class="skill-budget-bar mono" class:warn={skillsExceedsRecommended || skillsCatalogBytes > 7500}>
          <span>활성 {enabledSkillCount}개 (권장 ≤20)</span>
          <span>카탈로그 {skillsCatalogBytes.toLocaleString('en-US')} / 8,192 B</span>
        </div>
        <div class="skill-top-actions">
          <button
            type="button"
            class="sm-btn primary"
            disabled={busy}
            onclick={() => onOpenSkillAuthor(null, false)}
          >
            + AI로 스킬 만들기
          </button>
          <button type="button" class="sm-btn" disabled={busy} onclick={importSkillFolder}>
            불러오기
          </button>
          <button type="button" class="sm-btn" disabled={busy} onclick={() => openSkillFolder('')}>
            폴더 열기
          </button>
        </div>
      </section>

      {#if skills.length === 0}
        <section class="sec-card">
          <p class="small-note">
            등록된 스킬이 없습니다. 상단 <strong>[+ AI로 스킬 만들기]</strong>로 자연어 요청만 적어 표준 <code>SKILL.md</code>를 만들거나 기존 스킬 폴더를 <strong>[불러오기]</strong> 하세요.
          </p>
        </section>
      {:else}
        {#each skills as sk (sk.name)}
          <section class="sec-card">
            <div class="skill-card-head">
              <span class="skill-slug mono" title={sk.name}>{sk.name}</span>
              <button
                type="button"
                class="skill-toggle mono"
                class:on={sk.enabled}
                disabled={busy || !sk.valid}
                aria-pressed={sk.enabled}
                onclick={() => toggleSkill(sk.name, !sk.enabled)}
              >
                {sk.enabled ? 'ON' : 'OFF'}
              </button>
            </div>

            <div class="skill-badges mono">
              <span class="cap-pill" class:accent={sk.enabled}>{sk.valid ? 'VALID' : 'INVALID'}</span>
              {#if sk.hasScripts}
                <span class="cap-pill ro-warn">Read-Only · 스크립트 실행 비활성</span>
              {/if}
              {#if sk.resourceCount > 0}
                <span class="cap-pill">리소스 {sk.resourceCount}</span>
              {/if}
            </div>

            {#if sk.description}
              <p class="skill-desc">{sk.description}</p>
            {/if}
            {#if !sk.valid && sk.validationError}
              <div class="test-note err mono">{sk.validationError}</div>
            {/if}

            <div class="skill-row-actions">
              <button type="button" class="sm-btn" disabled={busy || !sk.valid} onclick={() => editSkill(sk.name)}>
                편집
              </button>
              <button type="button" class="sm-btn" disabled={busy} onclick={() => openSkillFolder(sk.name)}>
                폴더
              </button>
              {#if confirmDeleteSkill === sk.name}
                <button type="button" class="sm-btn danger" disabled={busy} onclick={() => deleteSkill(sk.name)}>
                  삭제 확인
                </button>
                <button type="button" class="sm-btn" disabled={busy} onclick={() => (confirmDeleteSkill = '')}>
                  취소
                </button>
              {:else}
                <button type="button" class="sm-btn" disabled={busy} onclick={() => (confirmDeleteSkill = sk.name)}>
                  삭제
                </button>
              {/if}
            </div>
          </section>
        {/each}
      {/if}
      {:else if activeTab === 'git'}
      <section class="sec-card">
        <div class="card-head">
          <span>3단 Git · CLI · SSH 환경 진단</span>
          <button
            type="button"
            class="sm-btn"
            disabled={busy || gitDiagLoading}
            onclick={() => refreshGitDiagAndCache()}
          >
            {gitDiagLoading ? '진단 중...' : '↻ 새로고침'}
          </button>
        </div>

        {#if gitDiag}
          <div class="diag-list mono">
            <div class="diag-row">
              <span>1층 · Git 엔진</span>
              {#if gitDiag.git.installed}
                <span class="diag-pill ok">🟢 {gitDiag.git.version || '설치됨'}</span>
              {:else}
                <span class="diag-pill err">🔴 미설치</span>
              {/if}
            </div>
            {#if !gitDiag.git.installed}
              <p class="small-note">Git for Windows가 필요합니다 (PATH 또는 아래 사용자 지정 경로 설정).</p>
            {/if}

            <div class="diag-row">
              <span>2층 · GitHub CLI (gh)</span>
              {#if !gitDiag.gh.installed}
                <span class="diag-pill muted">⚪ 미설치</span>
              {:else if gitDiag.gh.authenticated}
                <span class="diag-pill ok">🟢 {gitDiag.gh.account || '인증됨'}</span>
              {:else}
                <span class="diag-pill warn">🟡 설치 · 미인증</span>
              {/if}
            </div>

            <div class="diag-row">
              <span>2층 · GitLab CLI (glab)</span>
              {#if !gitDiag.glab.installed}
                <span class="diag-pill muted">⚪ 미설치</span>
              {:else if gitDiag.glab.authenticated}
                <span class="diag-pill ok">🟢 {gitDiag.glab.account || '인증됨'}</span>
              {:else}
                <span class="diag-pill warn">🟡 설치 · 미인증</span>
              {/if}
            </div>

            <div class="diag-row">
              <span>3층 · 시스템 SSH</span>
              <span class="diag-pill" class:ok={gitDiag.sshAgent.available} class:muted={!gitDiag.sshAgent.available}>
                Agent {gitDiag.sshAgent.keyCount}개 · 기본키 {(gitDiag.sshAgent.defaultKeys ?? []).length}개
              </span>
            </div>
          </div>
        {:else}
          <div class="small-note">환경 진단 정보를 불러오는 중...</div>
        {/if}
      </section>

      <section class="sec-card">
        <div class="card-head">
          <span>Shallow Mirror 정책 &amp; 호스트 관리</span>
        </div>

        <div class="two-col">
          <label class="field">
            <span class="field-lbl">최대 캐시 용량 (100~2048 MiB)</span>
            <input type="number" min="100" max="2048" bind:value={gitMaxSizeMiB} />
          </label>
          <div class="field">
            <span class="field-lbl">타임아웃 · 보안 플래그</span>
            <div class="static-spec mono">120s · NO-SYMLINK</div>
          </div>
        </div>

        <label class="field">
          <span class="field-lbl">사용자 지정 git.exe 경로 (선택)</span>
          <input
            type="text"
            class="mono"
            placeholder="비워두면 PATH 및 표준 경로 자동 탐색"
            bind:value={gitCustomPath}
          />
        </label>

        <div class="field">
          <span class="field-lbl">사내 Self-hosted 호스트 추가</span>
          <div class="host-add-row">
            <input
              type="text"
              class="mono"
              placeholder="gitlab.internal.corp"
              bind:value={newHostName}
            />
            <select bind:value={newHostPlatform} aria-label="호스트 플랫폼">
              <option value="gitlab">GitLab</option>
              <option value="github">GitHub</option>
              <option value="custom">Custom</option>
            </select>
            <button type="button" class="sm-btn" disabled={!newHostName.trim() || busy} onclick={addCustomGitHost}>
              추가
            </button>
          </div>
        </div>

        {#if gitDirty}
          <div class="test-note err mono">
            저장되지 않은 Git 설정 변경사항이 있습니다. [Git 설정 저장] 또는 테스트 시 자동 반영됩니다.
          </div>
        {/if}

        <button type="button" class="sm-btn primary full-w" disabled={busy} onclick={saveGitSettings}>
          Git 설정 저장
        </button>
      </section>

      {#each gitHosts as hc, idx (hc.host)}
        {@const hd = diagForHost(hc.host)}
        {@const tRes = gitTestResults[hc.host]}
        {@const sshPrompt = gitTestSSHPrompts[hc.host]}
        <section class="sec-card">
          <div class="skill-card-head">
            <span class="skill-slug mono" title={hc.host}>{hc.host}</span>
            <div class="cap-chips mono">
              <span class="cap-pill">{hc.platform}</span>
              {#if hd?.ready}
                <span class="cap-pill ok-pill">🟢 {hd.effectiveAuth}</span>
              {:else}
                <span class="cap-pill ro-warn">🟡 Public만 가능</span>
              {/if}
            </div>
          </div>

          <label class="field">
            <span class="field-lbl">인증 우선 방식 (authMode)</span>
            <select
              value={hc.authMode}
              onchange={(ev) => {
                const next = [...gitHosts];
                next[idx] = { ...hc, authMode: (ev.currentTarget as HTMLSelectElement).value };
                gitHosts = next;
              }}
            >
              <option value="auto">auto (CLI → Vault PAT/SSH → 시스템)</option>
              <option value="cli">cli (gh / glab 전용)</option>
              <option value="vault_pat">vault_pat (자체 PAT 전용)</option>
              <option value="ssh_key">ssh_key (지정 개인키 + TOFU)</option>
              <option value="anonymous">anonymous (Public 무인증)</option>
            </select>
          </label>

          <div class="key-status-row mono">
            <span>자체 PAT:</span>
            {#if hd?.patConfigured}
              <span class="configured-ok">DPAPI 등록됨</span>
              <button type="button" class="sm-btn" disabled={busy} onclick={() => deleteHostPAT(hc.host)}>
                삭제
              </button>
            {:else}
              <span class="configured-none">미등록</span>
            {/if}
          </div>

          <div class="inline-row">
            <input
              type="password"
              autocomplete="off"
              placeholder={`${hc.host} PAT 입력 (GIT_ASKPASS)`}
              value={gitPatInputs[hc.host] ?? ''}
              oninput={(ev) => {
                gitPatInputs = {
                  ...gitPatInputs,
                  [hc.host]: (ev.currentTarget as HTMLInputElement).value,
                };
              }}
            />
            <button
              type="button"
              class="sm-btn primary"
              disabled={!(gitPatInputs[hc.host] ?? '').trim() || busy}
              onclick={() => saveHostPAT(hc.host)}
            >
              PAT 저장
            </button>
          </div>

          <label class="field">
            <span class="field-lbl">지정 SSH 개인키 경로 (선택, ssh_key/auto)</span>
            <input
              type="text"
              class="mono"
              placeholder="예: C:\Users\name\.ssh\id_ed25519"
              value={hc.sshKeyPath ?? ''}
              oninput={(ev) => {
                const next = [...gitHosts];
                next[idx] = { ...hc, sshKeyPath: (ev.currentTarget as HTMLInputElement).value };
                gitHosts = next;
              }}
            />
          </label>

          <div class="inline-row">
            <input
              type="password"
              autocomplete="off"
              placeholder={hd?.sshPassphraseConfigured ? 'SSH 패스프레이즈 등록됨 (재입력 시 교체)' : 'SSH 패스프레이즈 (선택)'}
              value={gitPassInputs[hc.host] ?? ''}
              oninput={(ev) => {
                gitPassInputs = {
                  ...gitPassInputs,
                  [hc.host]: (ev.currentTarget as HTMLInputElement).value,
                };
              }}
            />
            <button
              type="button"
              class="sm-btn"
              disabled={!(gitPassInputs[hc.host] ?? '').trim() || busy}
              onclick={() => saveSSHPassphrase(hc.host)}
            >
              암호 저장
            </button>
            {#if hd?.sshPassphraseConfigured}
              <button type="button" class="sm-btn" disabled={busy} onclick={() => deleteSSHPassphrase(hc.host)}>
                삭제
              </button>
            {/if}
          </div>

          <div class="inline-row">
            <input
              type="text"
              class="mono"
              placeholder={defaultSampleURL(hc.host, hc.platform)}
              value={gitTestURLs[hc.host] ?? ''}
              oninput={(ev) => {
                gitTestURLs = {
                  ...gitTestURLs,
                  [hc.host]: (ev.currentTarget as HTMLInputElement).value,
                };
              }}
            />
            <button
              type="button"
              class="sm-btn"
              disabled={busy}
              onclick={() => testGitHost(hc.host, hc.platform)}
            >
              연결 테스트
            </button>
          </div>

          {#if sshPrompt}
            <div class="err-box">
              <div class="box-title">SSH 호스트 공개키 확인 ({sshPrompt.host}:{sshPrompt.port})</div>
              <div class="test-note mono">{sshPrompt.keyType} · {sshPrompt.fingerprint}</div>
              <div class="prof-actions">
                <button
                  type="button"
                  class="sm-btn primary"
                  disabled={busy}
                  onclick={() => confirmGitHostSSHKeyAndRetry(hc.host, hc.platform)}
                >
                  신뢰 후 재테스트
                </button>
                <button
                  type="button"
                  class="sm-btn"
                  disabled={busy}
                  onclick={() => {
                    const next = { ...gitTestSSHPrompts };
                    delete next[hc.host];
                    gitTestSSHPrompts = next;
                  }}
                >
                  취소
                </button>
              </div>
            </div>
          {:else if tRes}
            <div class="test-note mono" class:ok={tRes.ok} class:err={!tRes.ok}>
              {tRes.message}{tRes.latencyMs ? ` (${tRes.latencyMs}ms)` : ''}
            </div>
          {/if}

          {#if hc.host !== 'github.com' && hc.host !== 'gitlab.com'}
            <button
              type="button"
              class="sm-btn danger"
              disabled={busy}
              onclick={() => removeCustomGitHost(hc.host)}
            >
              호스트 제거 (저장 필요)
            </button>
          {/if}
        </section>
      {/each}

      <section class="sec-card">
        <div class="card-head">
          <span>Shallow Mirror 캐시 ({cachedRepos.length}개)</span>
          <span class="mono cache-total">
            {formatBytes(cachedRepos.reduce((acc, r) => acc + (r.sizeBytes || 0), 0))}
          </span>
        </div>
        {#if cachedRepos.length === 0}
          <p class="small-note">캐시된 원격 레포가 없습니다.</p>
        {:else}
          <div class="cache-list">
            {#each cachedRepos as cr (cr.repoKey)}
              <div class="cache-item mono">
                <div class="cache-meta">
                  <span class="cache-slug" title={`${cr.host}/${cr.repoSlug}`}>{cr.host}/{cr.repoSlug}</span>
                  <span class="cache-sub">
                    @{cr.branch}{cr.commitSha ? ` · ${cr.commitSha}` : ''} · {formatBytes(cr.sizeBytes)}
                  </span>
                </div>
                <button
                  type="button"
                  class="sm-btn"
                  disabled={busy}
                  onclick={() => deleteCachedRepo(cr.repoKey)}
                >
                  삭제
                </button>
              </div>
            {/each}
          </div>
        {/if}
      </section>

      {#if legacyHistories.length > 0}
        <section class="sec-card">
          <div class="card-head">
            <span>구버전 원격 기록 복구 ({legacyHistories.length}개)</span>
          </div>
          <p class="small-note">
            포트 구분 도입 이전 형식으로 남아 있는 대화·인계 문서입니다. 현재 열린 원격 저장소 소속이 맞는지 확인한 뒤 명시적으로 승계하세요.
          </p>
          <div class="cache-list">
            {#each legacyHistories as lh (lh.legacyHash)}
              <div class="cache-item mono">
                <div class="cache-meta">
                  <span class="cache-slug" title={lh.recordedUrl || lh.legacyHash}>
                    {lh.recordedUrl || `해시 ${lh.legacyHash}`}
                  </span>
                  <span class="cache-sub">
                    {lh.recordedBranch ? `@${lh.recordedBranch} · ` : ''}대화 {lh.sessionCount}개 · 인계 {lh.handoffCount}개
                  </span>
                </div>
                <button
                  type="button"
                  class="sm-btn"
                  disabled={busy}
                  onclick={() => adoptLegacyHistory(lh.legacyHash)}
                >
                  승계
                </button>
              </div>
            {/each}
          </div>
        </section>
      {/if}
      {:else if activeTab === 'browser'}
      <section class="sec-card">
        <div class="card-head">
          <span>시스템 Edge/Chrome 진단</span>
          <button
            type="button"
            class="sm-btn"
            disabled={browserDiagLoading || busy}
            onclick={refreshBrowserStatus}
          >
            {browserDiagLoading ? '확인 중...' : '다시 확인'}
          </button>
        </div>
        <div class="diag-list mono">
          <div class="diag-row">
            <span>브라우저</span>
            <span class="diag-pill" class:ok={browserStatus?.diagnostics?.available} class:warn={!browserStatus?.diagnostics?.available}>
              {browserStatus?.diagnostics?.available
                ? `${browserStatus.diagnostics.browserName || 'Edge/Chrome'} 사용 가능`
                : '미탐지'}
            </span>
          </div>
          {#if browserStatus?.diagnostics?.executablePath}
            <div class="diag-row">
              <span>경로</span>
              <span class="diag-path" title={browserStatus.diagnostics.executablePath}>
                {browserStatus.diagnostics.executablePath}
              </span>
            </div>
          {/if}
          {#if browserStatus?.diagnostics?.error}
            <div class="test-note err mono">{browserStatus.diagnostics.error}</div>
          {/if}
        </div>
      </section>

      <section class="sec-card">
        <div class="card-head">
          <span>실행기 · 기본 뷰포트 · 유휴 종료</span>
        </div>
        <label class="field">
          <span class="field-lbl">사용자 지정 브라우저 실행기 경로 (선택)</span>
          <input
            type="text"
            class="mono"
            placeholder="비워 두면 시스템 Edge/Chrome 자동 탐색"
            bind:value={browserCustomPath}
          />
          <span class="small-note">
            <code>msedge.exe</code> 또는 <code>chrome.exe</code> 로컬 실행 파일만 허용(UNC·심볼릭 링크·정션 차단). PDF 내보내기와 공용으로 사용됩니다.
          </span>
        </label>

        <div class="two-col">
          <label class="field">
            <span class="field-lbl">기본 뷰포트 프리셋 (최대 1,024,000 px)</span>
            <select bind:value={browserDefaultViewport}>
              <option value="desktop">Desktop (1280×800)</option>
              <option value="tablet">Tablet (768×1024)</option>
              <option value="mobile">Mobile (390×844)</option>
            </select>
          </label>
          <label class="field">
            <span class="field-lbl">유휴 자동 종료 (3~30분)</span>
            <input type="number" min="3" max="30" bind:value={browserIdleTimeout} />
          </label>
        </div>

        <label class="chk-row">
          <input type="checkbox" bind:checked={browserAllowArbitraryHttps} />
          <span>Mode A(외부 웹)에서 임의 공인 HTTPS URL 자율 탐색 허용</span>
        </label>
        {#if browserAllowArbitraryHttps}
          <div class="err-box">
            <div class="box-title">주의: Mode A 출처 제한 완화됨</div>
            <p class="small-note">
              사용자 입력·검색 결과에 없는 공인 HTTPS URL도 <code>browser_open</code>으로 열 수 있습니다(단, 브라우저는 웹페이지 열람 전용이며 키워드 웹 검색은 별도의 검색 탭/상단 SEARCH를 사용합니다; 사설 IP·루프백·메타데이터·HTTP 차단 및 SSRF/DNS Rebinding 방어는 유지됩니다).
            </p>
          </div>
        {:else}
          <p class="small-note">
            기본값(권장): Agent Browser는 키워드 웹 검색기가 아니라 웹페이지 직접 열람 도구입니다. Mode A는 사용자가 입력한 URL 또는 같은 턴 SEARCH(웹 검색) 결과에 등장한 <code>https://</code> 오리진만 열 수 있습니다.
          </p>
        {/if}

        <button type="button" class="sm-btn primary full-w" disabled={busy} onclick={saveBrowserSettings}>
          브라우저 설정 저장
        </button>
      </section>

      <section class="sec-card">
        <div class="card-head">
          <span>Headless 격리 · 프라이버시 경계</span>
        </div>
        <p class="small-note">
          <code>--headless=new</code> 전용 임시 프로필(<code>browser_tmp/</code>)만 사용하며 개인 브라우저 쿠키·인증 세션에 접근하지 않습니다(RISK-14). 앱 재시작 및 워크스페이스 전환 시 항상 <strong>OFF</strong>로 복귀하며 스크린샷 바이너리는 세션 JSON에 저장하지 않습니다.
        </p>
      </section>
      {:else}
      <section class="sec-card">
        <div class="card-head">
          <span>화면 표시 · 본문 텍스트 배율 ({contentScalePct}%)</span>
          <button
            type="button"
            class="mini-reset-btn mono"
            disabled={contentScalePct === 100}
            onclick={() => onChangeContentScale?.(100)}
          >
            100% 초기화
          </button>
        </div>
        <div class="scale-row">
          <button
            type="button"
            class="mini-btn"
            disabled={contentScalePct <= 50}
            onclick={() => onChangeContentScale?.(Math.max(50, contentScalePct - 10))}
            aria-label="텍스트 배율 10% 축소"
          >
            -
          </button>
          <input
            type="range"
            min="50"
            max="200"
            step="10"
            value={contentScalePct}
            oninput={(ev) => onChangeContentScale?.(Number((ev.currentTarget as HTMLInputElement).value))}
            aria-label="본문 텍스트 배율 슬라이더"
          />
          <button
            type="button"
            class="mini-btn"
            disabled={contentScalePct >= 200}
            onclick={() => onChangeContentScale?.(Math.min(200, contentScalePct + 10))}
            aria-label="텍스트 배율 10% 확대"
          >
            +
          </button>
        </div>
        <p class="small-note">
          대화 본문·코드·표·수식·Hand-off 미리보기/편집기·입력창만 조절됩니다(상단 바 고정, <code>Ctrl + =</code> / <code>-</code> / <code>0</code>).
        </p>
      </section>

      <section class="sec-card">
        <div class="card-head">
          <span>멀티모달 · 미디어 · 로컬 규칙 정책</span>
        </div>
        <div class="two-col">
          <label class="field">
            <span class="field-lbl">최대 업로드 (MiB)</span>
            <input type="number" min="1" max="2048" bind:value={maxUploadMiB} />
          </label>
          <label class="field">
            <span class="field-lbl">Inline 임계값 (MiB)</span>
            <input type="number" min="1" max="100" bind:value={inlineThresholdMiB} />
          </label>
        </div>
        <label class="chk-row">
          <input type="checkbox" bind:checked={autoLoadWorkspaceRules} />
          <span>로컬 AGENTS.md / CLAUDE.md 자동 인식 (참고용 룰 컨텍스트)</span>
        </label>
        <label class="chk-row">
          <input type="checkbox" bind:checked={enableNativeOffice} />
          <span>Gemini Native OOXML 전송 시도 (실패 시 자동 Pure-Go 추출 폴백)</span>
        </label>
        <label class="chk-row">
          <input type="checkbox" bind:checked={autoDeleteRemote} />
          <span>세션 삭제 시 Gemini 원격 파일 자동 정리</span>
        </label>
        <button type="button" class="sm-btn full-w" disabled={busy} onclick={saveMediaPrefs}>
          환경설정 저장
        </button>
      </section>

      <section class="sec-card">
        <div class="card-head">
          <span>로컬 보안 금고 (Vault v2)</span>
        </div>
        <p class="small-note">
          LLM·웹 검색 API 키는 Windows DPAPI(Current User + InstallSalt)로 <code>vault.bin</code>에 암호화 저장되며 WebView DOM·로컬 스토리지·로그에 평문이 노출되지 않습니다.
        </p>
      </section>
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
    width: min(480px, calc(100vw - 16px));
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

  .drawer.is-docked .settings-tab {
    padding: 5px 4px;
    font-size: 11px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .drawer-head {
    height: 44px;
    padding: 0 var(--space-3);
    border-bottom: 1px solid var(--border-hairline);
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-shrink: 0;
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

  .sec-chip {
    padding: 1px 5px;
    font-size: 9.5px;
    font-weight: 700;
    background: var(--status-ro-bg);
    color: var(--status-ro-ink);
  }

  .settings-tabs {
    display: grid;
    grid-template-columns: repeat(6, minmax(0, 1fr));
    border-bottom: 1px solid var(--border-hairline);
    background: var(--bg-canvas);
    flex-shrink: 0;
  }

  .settings-tab {
    min-height: 32px;
    padding: 6px 8px;
    border: 0;
    border-right: 1px solid var(--border-hairline);
    border-radius: 0;
    background: transparent;
    font-size: 11.5px;
    color: var(--ink-secondary);
    white-space: normal;
    overflow-wrap: anywhere;
  }

  @media (max-width: 400px) {
    .settings-tabs {
      grid-template-columns: repeat(3, minmax(0, 1fr));
    }

    .settings-tab:nth-child(3n) {
      border-right: 0;
    }

    .settings-tab:nth-child(-n+3) {
      border-bottom: 1px solid var(--border-hairline);
    }
  }

  .model-identity {
    display: flex;
    flex-direction: column;
    gap: 2px;
    min-width: 0;
    font-size: 11px;
    line-height: 1.4;
    color: var(--ink-secondary);
    overflow-wrap: anywhere;
    user-select: text;
  }

  .diag-path {
    color: var(--ink-secondary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    max-width: 220px;
  }

  .settings-tab:last-child {
    border-right: 0;
  }

  .settings-tab.active {
    background: var(--bg-surface);
    color: var(--accent-primary);
    font-weight: 700;
    box-shadow: inset 0 -2px 0 var(--accent-primary);
  }

  .settings-scroll {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    overflow-x: hidden;
    padding: 10px var(--space-3);
    display: flex;
    flex-direction: column;
    gap: 10px;
  }

  .prov-tabs {
    display: grid;
    grid-template-columns: repeat(3, 1fr);
    border: 1px solid var(--border-hairline);
  }

  .prov-tab {
    height: 28px;
    border: 0;
    border-right: 1px solid var(--border-hairline);
    border-radius: 0;
    background: var(--bg-canvas);
    font-size: 11.5px;
    color: var(--ink-secondary);
  }

  .prov-tab:last-child {
    border-right: 0;
  }

  .prov-tab.active {
    background: var(--accent-tint);
    color: var(--accent-primary);
    font-weight: 700;
  }

  .sec-card {
    border: 1px solid var(--border-hairline);
    background: var(--bg-canvas);
    padding: 10px;
    display: flex;
    flex-direction: column;
    gap: 8px;
    flex-shrink: 0;
  }

  .search-engine-pills {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
  }

  .search-engine-pill {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    height: 24px;
    padding: 0 7px;
    font-size: 11px;
    background: var(--bg-surface);
    border: 1px solid var(--border-hairline);
    color: var(--ink-secondary);
  }

  .search-engine-pill.active {
    background: var(--accent-tint);
    border-color: var(--accent-primary);
    color: var(--accent-primary);
    font-weight: 700;
  }

  .engine-ready-dot {
    color: var(--status-ro-ink);
    font-weight: 700;
    font-size: 10px;
  }

  .search-selected-panel {
    padding: 8px;
    background: var(--bg-surface);
    border: 1px solid var(--border-hairline);
    display: flex;
    flex-direction: column;
    gap: 7px;
  }

  .card-head {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    align-items: center;
    justify-content: space-between;
    font-size: 12px;
    font-weight: 700;
    color: var(--ink-primary);
  }

  .local-badge {
    padding: 1px 5px;
    font-size: 10px;
    background: var(--accent-tint);
    color: var(--accent-primary);
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 3px;
  }

  .field-lbl {
    font-size: 11px;
    color: var(--ink-secondary);
  }

  input[type='url'],
  input[type='password'],
  input[type='number'],
  input[type='text'],
  select {
    height: 28px;
    padding: 0 8px;
    border: 1px solid var(--border-hairline);
    background: var(--bg-surface);
    font-size: 11.5px;
    min-width: 0;
  }

  .prof-meta {
    display: flex;
    align-items: center;
    justify-content: space-between;
    font-size: 10.5px;
    color: var(--ink-muted);
  }

  .prompt-editor {
    width: 100%;
    padding: 6px 8px;
    border: 1px solid var(--border-hairline);
    background: var(--bg-surface);
    font-size: 11px;
    line-height: 1.45;
    resize: vertical;
    min-height: 92px;
  }

  .prof-actions {
    display: flex;
    gap: 6px;
  }

  .prof-actions .sm-btn.primary {
    flex: 1;
  }

  .inline-row {
    display: flex;
    gap: 6px;
  }

  .inline-row input {
    flex: 1;
  }

  .key-status-row {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 11px;
  }

  .configured-ok {
    color: var(--status-ro-ink);
    font-weight: 600;
    flex: 1;
  }

  .configured-none {
    color: var(--ink-muted);
    flex: 1;
  }

  .spec-grid {
    padding: 6px 8px;
    background: var(--bg-surface);
    border: 1px solid var(--border-hairline);
    font-size: 11px;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  .spec-grid .k {
    color: var(--ink-muted);
    margin-right: 4px;
  }

  .override-box {
    padding: 8px;
    background: var(--bg-surface);
    border: 1px solid var(--border-hairline);
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .two-col {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 8px;
  }

  .cap-checks {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    font-size: 11px;
  }

  .cap-checks label,
  .chk-row {
    display: flex;
    align-items: center;
    gap: 5px;
    font-size: 11.5px;
    color: var(--ink-secondary);
  }

  .sm-btn {
    height: 26px;
    padding: 0 9px;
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

  .sm-btn.danger {
    background: var(--status-err-ink);
    border-color: var(--status-err-ink);
    color: var(--ink-on-accent);
  }

  .full-w {
    width: 100%;
  }

  .link-btn {
    border: 0;
    background: transparent;
    padding: 0;
    text-align: left;
    font-size: 11px;
    color: var(--accent-primary);
  }

  .small-note {
    font-size: 11px;
    color: var(--ink-secondary);
    margin: 0;
  }

  .banner {
    padding: 6px 8px;
    font-size: 11.5px;
    border: 1px solid var(--border-hairline);
  }

  .banner.err {
    background: var(--status-err-bg);
    color: var(--status-err-ink);
  }

  .banner.ok {
    background: var(--status-ro-bg);
    color: var(--status-ro-ink);
  }

  .err-box {
    border: 1px solid #f5c2bf;
    background: var(--status-err-bg);
    padding: 8px;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .box-title {
    font-weight: 700;
    font-size: 12px;
    color: var(--status-err-ink);
  }

  .sec-card,
  .field,
  .inline-row,
  .key-status-row,
  .prof-actions {
    min-width: 0;
  }

  .cap-chips {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
  }

  .cap-pill {
    padding: 1px 5px;
    font-size: 10px;
    background: var(--bg-surface);
    border: 1px solid var(--border-hairline);
    color: var(--ink-secondary);
  }

  .cap-pill.accent {
    background: var(--accent-tint);
    color: var(--accent-primary);
    border-color: var(--accent-primary);
  }

  .static-spec {
    height: 28px;
    padding: 0 8px;
    display: flex;
    align-items: center;
    background: var(--bg-surface);
    border: 1px solid var(--border-hairline);
    font-size: 11px;
    color: var(--ink-muted);
  }

  .fallback-list {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  .fallback-item {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 4px 6px;
    background: var(--bg-surface);
    border: 1px solid var(--border-hairline);
    font-size: 11px;
  }

  .fb-rank {
    color: var(--ink-muted);
    width: 14px;
  }

  .fb-name {
    flex: 1;
    color: var(--ink-primary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .fb-badge {
    font-size: 10px;
    padding: 0 4px;
    color: var(--ink-muted);
    border: 1px solid var(--border-hairline);
  }

  .fb-badge.ready {
    background: var(--status-ro-bg);
    color: var(--status-ro-ink);
    border-color: #b7dec4;
  }

  .mini-btn {
    width: 22px;
    height: 20px;
    padding: 0;
    font-size: 10px;
    background: var(--bg-canvas);
    border: 1px solid var(--border-hairline);
    color: var(--ink-secondary);
  }

  .mini-reset-btn {
    height: 20px;
    padding: 0 6px;
    font-size: 10px;
    background: var(--bg-canvas);
    border: 1px solid var(--border-hairline);
    color: var(--ink-secondary);
  }

  .scale-row {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .scale-row input[type='range'] {
    flex: 1;
    min-width: 0;
    accent-color: var(--accent-primary);
  }

  .search-test-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }

  .credit-note {
    font-size: 10.5px;
    color: var(--ink-muted);
    text-align: right;
  }

  .test-note {
    padding: 4px 6px;
    font-size: 10.5px;
    border: 1px solid var(--border-hairline);
    word-break: break-word;
  }

  .test-note.ok {
    background: var(--status-ro-bg);
    color: var(--status-ro-ink);
  }

  .test-note.err {
    background: var(--status-err-bg);
    color: var(--status-err-ink);
  }

  .skill-budget-bar {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    gap: 6px;
    padding: 4px 6px;
    background: var(--bg-surface);
    border: 1px solid var(--border-hairline);
    font-size: 10.5px;
    color: var(--ink-secondary);
  }

  .skill-budget-bar.warn {
    background: var(--status-warn-bg);
    color: var(--status-warn-ink);
    border-color: #f0d7a8;
    font-weight: 700;
  }

  .skill-top-actions,
  .skill-row-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 5px;
  }

  .skill-card-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
    min-width: 0;
  }

  .skill-slug {
    font-size: 12px;
    font-weight: 700;
    color: var(--ink-primary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    flex: 1;
    min-width: 0;
  }

  .skill-toggle {
    height: 22px;
    padding: 0 8px;
    font-size: 10.5px;
    font-weight: 700;
    border: 1px solid var(--border-hairline);
    background: var(--bg-surface);
    color: var(--ink-muted);
    flex-shrink: 0;
  }

  .skill-toggle.on {
    border-color: var(--accent-primary);
    background: var(--accent-primary);
    color: var(--ink-on-accent);
  }

  .skill-badges {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
  }

  .cap-pill.ro-warn {
    background: var(--status-warn-bg);
    color: var(--status-warn-ink);
    border-color: #f0d7a8;
    font-weight: 600;
  }

  .skill-desc {
    margin: 0;
    font-size: 11px;
    line-height: 1.45;
    color: var(--ink-secondary);
    word-break: break-word;
  }

  .sm-btn.danger {
    background: var(--status-err-bg);
    color: var(--status-err-ink);
    border-color: var(--status-err-ink);
    font-weight: 700;
  }

  .diag-list,
  .cache-list {
    display: flex;
    flex-direction: column;
    gap: 5px;
  }

  .diag-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
    padding: 4px 6px;
    background: var(--bg-surface);
    border: 1px solid var(--border-hairline);
    font-size: 10.5px;
    min-width: 0;
  }

  .diag-pill {
    padding: 1px 5px;
    font-size: 10px;
    border: 1px solid var(--border-hairline);
    background: var(--bg-canvas);
    max-width: 145px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    flex-shrink: 0;
  }

  .diag-pill.ok,
  .cap-pill.ok-pill {
    background: var(--status-ro-bg);
    color: var(--status-ro-ink);
    border-color: #b7dec4;
  }

  .diag-pill.warn {
    background: var(--status-warn-bg);
    color: var(--status-warn-ink);
    border-color: #f0d7a8;
  }

  .diag-pill.err {
    background: var(--status-err-bg);
    color: var(--status-err-ink);
    border-color: #f5c2bf;
  }

  .diag-pill.muted {
    color: var(--ink-muted);
  }

  .host-add-row {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 76px auto;
    gap: 5px;
  }

  .cache-total {
    font-size: 11px;
    color: var(--ink-muted);
  }

  .cache-item {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
    padding: 5px 7px;
    background: var(--bg-surface);
    border: 1px solid var(--border-hairline);
    font-size: 10.5px;
    min-width: 0;
  }

  .cache-meta {
    display: flex;
    flex-direction: column;
    gap: 1px;
    min-width: 0;
    flex: 1;
  }

  .cache-slug {
    font-weight: 700;
    color: var(--ink-primary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .cache-sub {
    color: var(--ink-muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
</style>
