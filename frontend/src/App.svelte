<script lang="ts">
  import { onMount } from 'svelte';
  import {
    AdvisorModeID,
    ChatRunState,
    ProviderID,
    ReasoningLevel,
    RemoteFileState,
    type AppConfig,
    type AttachmentInput,
    type ChatMessage,
    type ChatSession,
    type ModelCache,
    type ModelSpec,
    type PromptProfile,
    type SessionSummary,
  } from '../bindings/codementor/internal/session/models.js';
  import type { FileEntry, WorkspaceSummary } from '../bindings/codementor/internal/workspace/models.js';
  import type { HandoffDocMeta } from '../bindings/codementor/internal/handoff/models.js';
  import type { SecretStatus } from '../bindings/codementor/internal/secret/models.js';
  import type { BudgetCheckResult } from '../bindings/codementor/internal/llm/multimodal/models.js';
  import type {
    HandoffDraft,
    MediaStatusEvent,
  } from '../bindings/codementor/internal/app/index.js';
  import { bridge, extractErrorMessage, subscribeEvents, type DrawerID } from './lib/bridge.js';
  import { estimateTextTokens, resolveClientBudget } from './lib/tokens.js';
  import type { VisualZoomPayload } from './lib/richRender.js';
  import HeaderBar from './components/HeaderBar.svelte';
  import WorkspaceStrip from './components/WorkspaceStrip.svelte';
  import ChatControlTelemetryBar from './components/ChatControlTelemetryBar.svelte';
  import MessageFeed from './components/MessageFeed.svelte';
  import Composer from './components/Composer.svelte';
  import FilesDrawer from './components/FilesDrawer.svelte';
  import HandoffDrawer from './components/HandoffDrawer.svelte';
  import SessionsDrawer from './components/SessionsDrawer.svelte';
  import SettingsDrawer from './components/SettingsDrawer.svelte';
  import VisualZoomModal from './components/VisualZoomModal.svelte';

  const defaultConfig: AppConfig = {
    schemaVersion: 1,
    activeProvider: ProviderID.$zero,
    activeModelKey: '',
    activeReasoningLevel: ReasoningLevel.ReasoningDefault,
    activePromptProfileId: 'builtin_default',
    autoLoadWorkspaceRules: true,
    endpoints: {
      [ProviderID.ProviderGemini]: 'https://generativelanguage.googleapis.com',
      [ProviderID.ProviderAnthropic]: 'https://api.anthropic.com',
      [ProviderID.ProviderOpenAICompat]: 'https://api.openai.com',
    },
    modelProfiles: {},
    window: { width: 420, height: 680, alwaysOnTop: false },
    media: {
      maxUploadMiB: 200,
      inlineThresholdMiB: 15,
      enableGeminiNativeOffice: false,
      autoDeleteRemoteOnSessionClose: false,
    },
    recentWorkspaces: [],
  };

  let config = $state<AppConfig>(defaultConfig);
  let modelCache = $state<ModelCache>({});
  let secretStatuses = $state<SecretStatus[]>([]);
  let vaultCorruptError = $state('');
  let alwaysOnTop = $state(false);

  let workspace = $state<WorkspaceSummary | null>(null);
  let fileTree = $state<FileEntry[]>([]);
  let handoffDocs = $state<HandoffDocMeta[]>([]);
  let sessions = $state<SessionSummary[]>([]);
  let activeSession = $state<ChatSession | null>(null);

  let turnProvider = $state<ProviderID>(ProviderID.$zero);
  let turnModelId = $state<string>('');
  let turnReasoning = $state<ReasoningLevel>(ReasoningLevel.ReasoningDefault);
  let promptProfiles = $state<PromptProfile[]>([]);
  let turnPromptProfileId = $state<string>('builtin_default');

  let activeDrawer = $state<DrawerID>('none');
  let handoffDraft = $state<HandoffDraft | null>(null);
  let handoffOpenDocId = $state('');
  let zoomVisual = $state<VisualZoomPayload | null>(null);

  let runState = $state<ChatRunState>(ChatRunState.RunStateIdle);
  let runDetail = $state('');
  let mediaStatus = $state<MediaStatusEvent | null>(null);
  let streamingMessage = $state<ChatMessage | null>(null);
  let errorBanner = $state('');

  let attachedPaths = $state<string[]>([]);
  let plannedAttachments = $state<AttachmentInput[]>([]);
  let previewAttachmentError = $state('');
  let attachmentBudget = $state<BudgetCheckResult>({
    estimatedPromptTokens: 0,
    usableInputBudget: 21504,
    effectiveInputLimit: 32000,
    budgetRatio: 0,
    isBudgetWarn: false,
    isBudgetBlocked: false,
    isApiSpecMissing: true,
    attachmentError: '',
  });
  let serverBudget = $state<BudgetCheckResult | null>(null);
  let budgetReqSeq = 0;
  let previewReqSeq = 0;
  let budgetRefreshTick = $state(0);

  let activeSpec = $derived(
    config.activeModelKey && config.modelProfiles
      ? config.modelProfiles[config.activeModelKey] ?? null
      : null
  );

  let turnSpec = $derived.by<ModelSpec | null>(() => {
    if (turnProvider && turnModelId) {
      const profKey = `${turnProvider}:${turnModelId}`;
      if (config.modelProfiles?.[profKey]) {
        return config.modelProfiles[profKey] ?? null;
      }
      const cached = (modelCache?.[turnProvider]?.models ?? []).find(
        (m) => m.id === turnModelId
      );
      if (cached) return cached;
    }
    return activeSpec;
  });

  let turnEffectiveInputLimit = $derived.by(() => {
    const ov = turnSpec?.override?.inputTokenLimit ?? null;
    if (ov !== null && ov > 0) return ov;
    if (turnSpec && turnSpec.inputTokenLimit > 0) return turnSpec.inputTokenLimit;
    return 32000;
  });

  let isLocalEndpoint = $derived.by(() => {
    const prov = turnProvider || config.activeProvider;
    return (
      prov === ProviderID.ProviderOpenAICompat &&
      /^http:\/\/(localhost|127\.0\.0\.1|\[::1\])(?::\d+)?/i.test(
        config.endpoints?.[ProviderID.ProviderOpenAICompat] ?? ''
      )
    );
  });

  let messages = $derived<ChatMessage[]>(activeSession?.messages ?? []);

  let activeRemoteCount = $derived(
    (activeSession?.remoteFiles ?? []).filter(
      (r) =>
        r.state === RemoteFileState.RemoteStateActive ||
        r.state === RemoteFileState.RemoteStateProcessing ||
        r.state === RemoteFileState.RemoteStateFailed
    ).length
  );

  // Combined budget = backend-authoritative EstimateTurnBudget result (IMP-F005),
  // with proportional local fallback including active master prompt + rules before first IPC return.
  let combinedBudget = $derived.by<BudgetCheckResult>(() => {
    if (serverBudget) {
      return serverBudget;
    }
    const historyToks = messages.reduce((acc, m) => acc + estimateTextTokens(m.content), 0);
    const mapToks =
      activeSession?.pinnedProjectMapToks && activeSession.pinnedProjectMapToks > 0
        ? activeSession.pinnedProjectMapToks
        : workspace
          ? 2000
          : 0;
    const activeProf = promptProfiles.find((p) => p.id === turnPromptProfileId);
    const profToks = activeProf ? estimateTextTokens(activeProf.content) + 30 : 0;
    const rulesToks = config.autoLoadWorkspaceRules ? (activeSession?.pinnedWorkspaceRulesToks ?? 0) : 0;
    const baseEst = 480 + mapToks + rulesToks + profToks + historyToks + attachmentBudget.estimatedPromptTokens;
    return resolveClientBudget(turnSpec, baseEst);
  });

  let attachmentError = $derived(
    attachedPaths.length > 0 ? serverBudget?.attachmentError || previewAttachmentError || '' : ''
  );

  $effect(() => {
    const wsHash = workspace?.workspaceHash ?? '';
    const wsTotalFiles = workspace?.totalFiles ?? 0;
    const wsRuleCount = workspace?.grounding?.ruleFiles?.length ?? 0;
    const sessId = activeSession?.sessionId ?? '';
    const msgLen = activeSession?.messages?.length ?? 0;
    const pinnedMapToks = activeSession?.pinnedProjectMapToks ?? 0;
    const pinnedRulesToks = activeSession?.pinnedWorkspaceRulesToks ?? 0;
    const pinnedCaptured = Boolean(activeSession?.pinnedWorkspaceRulesCaptured);
    const prov = turnProvider || config.activeProvider;
    const mid = turnModelId || turnSpec?.id || '';
    const profId = turnPromptProfileId || config.activePromptProfileId || 'builtin_default';
    const profilesRef = promptProfiles;
    const autoRules = config.autoLoadWorkspaceRules;
    const profilesMap = config.modelProfiles;
    const attachList = [...attachedPaths];
    const refreshTick = budgetRefreshTick;
    const busyNow = isBusy;
    void wsHash;
    void wsTotalFiles;
    void wsRuleCount;
    void msgLen;
    void pinnedMapToks;
    void pinnedRulesToks;
    void pinnedCaptured;
    void profilesRef;
    void autoRules;
    void profilesMap;
    void refreshTick;
    if (busyNow) return;

    const mySeq = ++budgetReqSeq;
    void bridge.chat
      .EstimateTurnBudget({
        sessionId: sessId,
        providerId: prov,
        modelId: mid,
        promptProfileId: profId,
        draftPrompt: '',
        attachPaths: attachList,
      })
      .then((res) => {
        if (mySeq === budgetReqSeq) {
          serverBudget = res;
        }
      })
      .catch(() => {
        if (mySeq === budgetReqSeq) {
          serverBudget = null;
        }
      });
  });

  let isBusy = $derived(
    runState !== ChatRunState.RunStateIdle && runState !== ChatRunState.RunStateError
  );

  function parseModelKey(key: string): { provider: ProviderID; modelId: string } {
    const idx = (key ?? '').indexOf(':');
    if (idx <= 0) return { provider: ProviderID.$zero, modelId: '' };
    return {
      provider: key.slice(0, idx) as ProviderID,
      modelId: key.slice(idx + 1),
    };
  }

  function syncTurnControlsFromConfig(cfg: AppConfig) {
    const parsed = parseModelKey(cfg.activeModelKey);
    turnProvider = parsed.provider || cfg.activeProvider || ProviderID.$zero;
    turnModelId = parsed.modelId;
    turnReasoning = cfg.activeReasoningLevel || ReasoningLevel.ReasoningDefault;
    turnPromptProfileId = cfg.activePromptProfileId || 'builtin_default';
  }

  function syncTurnControlsFromSession(sess: ChatSession | null, cfg: AppConfig) {
    turnPromptProfileId = cfg.activePromptProfileId || sess?.promptProfileId || 'builtin_default';
    if (sess && sess.modelId) {
      turnProvider = sess.providerId || cfg.activeProvider || ProviderID.$zero;
      turnModelId = sess.modelId;
      turnReasoning = sess.reasoningLevel || cfg.activeReasoningLevel || ReasoningLevel.ReasoningDefault;
      return;
    }
    syncTurnControlsFromConfig(cfg);
  }

  function activeProfileName(profileId: string): string {
    return promptProfiles.find((p) => p.id === profileId)?.name ?? '';
  }

  function ensureStreamingMessage(messageId: string): ChatMessage {
    if (streamingMessage && streamingMessage.messageId === messageId) {
      return streamingMessage;
    }
    return {
      messageId,
      role: 'assistant',
      mode: AdvisorModeID.ModeReview,
      modelId: turnModelId || turnSpec?.id || '',
      reasoningLevel: turnReasoning,
      promptProfileId: turnPromptProfileId,
      promptProfileName: activeProfileName(turnPromptProfileId),
      content: '',
      thoughtContent: '',
      toolReads: [],
      handoffActions: [],
      createdAt: new Date().toISOString(),
    };
  }

  onMount(() => {
    void bootstrapState();

    const unsub = subscribeEvents({
      onChatState: (ev) => {
        if (activeSession && ev.sessionId && ev.sessionId !== activeSession.sessionId) return;
        runState = ev.state;
        runDetail = ev.detail;
      },
      onChatDelta: (ev) => {
        if (activeSession && ev.sessionId !== activeSession.sessionId) return;
        const base = ensureStreamingMessage(ev.messageId);
        streamingMessage = {
          ...base,
          content: base.content + ev.textDelta,
        };
      },
      onChatThoughtDelta: (ev) => {
        if (activeSession && ev.sessionId !== activeSession.sessionId) return;
        const base = ensureStreamingMessage(ev.messageId);
        streamingMessage = {
          ...base,
          thoughtContent: (base.thoughtContent ?? '') + ev.thoughtDelta,
        };
      },
      onToolRead: (ev) => {
        if (activeSession && ev.sessionId !== activeSession.sessionId) return;
        const base = ensureStreamingMessage(ev.messageId);
        streamingMessage = {
          ...base,
          toolReads: [...(base.toolReads ?? []), ev.record],
        };
      },
      onHandoffAction: (ev) => {
        if (activeSession && ev.sessionId !== activeSession.sessionId) return;
        const base = ensureStreamingMessage(ev.messageId);
        streamingMessage = {
          ...base,
          handoffActions: [...(base.handoffActions ?? []), ev.action],
        };
      },
      onChatDone: async (ev) => {
        if (activeSession && ev.sessionId !== activeSession.sessionId) return;
        streamingMessage = null;
        mediaStatus = null;
        runState = ChatRunState.RunStateIdle;
        runDetail = '';
        if (workspace) {
          await refreshSessionAndList(workspace.workspaceHash, ev.sessionId);
        }
        try {
          config = await bridge.config.GetConfig();
        } catch {
          // Non-fatal; next action syncs config
        }
      },
      onChatError: (ev) => {
        if (activeSession && ev.sessionId !== activeSession.sessionId) return;
        mediaStatus = null;
        runState = ChatRunState.RunStateError;
        runDetail = '';
        errorBanner = ev.message;
        if (ev.code === 'ERR_SESSION_SAVE_FAILED' && streamingMessage) {
          streamingMessage = {
            ...streamingMessage,
            status: 'error',
            errorMessage: ev.message,
          };
          return;
        }
        streamingMessage = null;
        if (workspace && activeSession) {
          void refreshSessionAndList(
            workspace.workspaceHash,
            ev.sessionId || activeSession.sessionId
          );
        }
      },
      onMediaStatus: (ev) => {
        mediaStatus = ev;
      },
      onWorkspaceUpdated: async (ev) => {
        workspace = ev.summary;
        await refreshWorkspaceSideData(ev.summary.workspaceHash);
      },
      onHandoffUpdated: (ev) => {
        if (workspace && ev.workspaceHash === workspace.workspaceHash) {
          handoffDocs = ev.docs ?? [];
        }
      },
    });

    const onKeyDown = (ev: KeyboardEvent) => {
      if (ev.key === 'Escape' && !zoomVisual && activeDrawer !== 'none') {
        activeDrawer = 'none';
      }
    };
    const onFocus = () => {
      if (workspace && attachedPaths.length > 0 && !isBusy) {
        budgetRefreshTick += 1;
        void refreshPreviewMeta(attachedPaths);
      }
    };
    window.addEventListener('keydown', onKeyDown);
    window.addEventListener('focus', onFocus);

    return () => {
      unsub();
      window.removeEventListener('keydown', onKeyDown);
      window.removeEventListener('focus', onFocus);
    };
  });

  async function bootstrapState() {
    try {
      const [cfg, cache, winState, profiles] = await Promise.all([
        bridge.config.GetConfig(),
        bridge.config.GetModelCache(),
        bridge.window.GetWindowState(),
        bridge.config.ListPromptProfiles(),
      ]);
      config = cfg;
      modelCache = cache ?? {};
      alwaysOnTop = winState.alwaysOnTop;
      promptProfiles = profiles ?? [];
      syncTurnControlsFromConfig(cfg);
    } catch (err) {
      errorBanner = extractErrorMessage(err);
    }

    try {
      secretStatuses = (await bridge.config.GetSecretStatuses()) ?? [];
      vaultCorruptError = '';
    } catch (err) {
      const msg = extractErrorMessage(err);
      if (msg.includes('corrupted') || msg.includes('cannot be decrypted')) {
        vaultCorruptError = msg;
      } else {
        errorBanner = msg;
      }
    }
  }

  async function refreshWorkspaceSideData(wsHash: string) {
    try {
      const [tree, docs, sessList] = await Promise.all([
        bridge.workspace.GetWorkspaceTree(6),
        bridge.handoff.ListHandoffDocs(wsHash),
        bridge.chat.ListSessions(wsHash),
      ]);
      fileTree = tree ?? [];
      handoffDocs = docs ?? [];
      sessions = sessList ?? [];
    } catch (err) {
      errorBanner = extractErrorMessage(err);
    }
  }

  async function refreshSessionAndList(wsHash: string, sessId: string) {
    try {
      const [loaded, list] = await Promise.all([
        bridge.chat.LoadSession(wsHash, sessId),
        bridge.chat.ListSessions(wsHash),
      ]);
      activeSession = loaded;
      sessions = list ?? [];
    } catch (err) {
      errorBanner = extractErrorMessage(err);
    }
  }

  async function selectWorkspace() {
    if (isBusy) return;
    errorBanner = '';
    try {
      const sum = await bridge.workspace.SelectWorkspace();
      await applyOpenedWorkspace(sum);
    } catch (err) {
      const msg = extractErrorMessage(err);
      if (!msg.includes('취소')) {
        errorBanner = msg;
      }
    }
  }

  async function openRecentWorkspace(path: string) {
    if (isBusy) return;
    errorBanner = '';
    try {
      const sum = await bridge.workspace.OpenWorkspace(path);
      await applyOpenedWorkspace(sum);
    } catch (err) {
      errorBanner = extractErrorMessage(err);
    }
  }

  async function applyOpenedWorkspace(sum: WorkspaceSummary) {
    workspace = sum;
    attachedPaths = [];
    plannedAttachments = [];
    previewAttachmentError = '';
    serverBudget = null;
    activeSession = null;
    streamingMessage = null;
    config = await bridge.config.GetConfig();
    await refreshWorkspaceSideData(sum.workspaceHash);
    if (sessions.length > 0) {
      activeSession = await bridge.chat.LoadSession(sum.workspaceHash, sessions[0].sessionId);
      syncTurnControlsFromSession(activeSession, config);
    } else {
      activeSession = await bridge.chat.CreateSession(sum.workspaceHash, AdvisorModeID.ModeReview);
      sessions = (await bridge.chat.ListSessions(sum.workspaceHash)) ?? [];
      syncTurnControlsFromSession(activeSession, config);
    }
  }

  async function refreshPreviewMeta(paths: string[]) {
    const seq = ++previewReqSeq;
    const staleErr = previewAttachmentError;
    if (!workspace || paths.length === 0) {
      plannedAttachments = [];
      previewAttachmentError = '';
      attachmentBudget = resolveClientBudget(turnSpec, 0);
      if (staleErr && errorBanner === staleErr) {
        errorBanner = '';
      }
      return;
    }
    const effectiveProv = turnProvider || config.activeProvider;
    const effectiveModel = turnModelId || turnSpec?.id || '';
    try {
      const res = await bridge.workspace.PreviewFileMetaForModel(
        effectiveProv,
        effectiveModel,
        paths
      );
      if (seq !== previewReqSeq) return;
      plannedAttachments = res.attachments ?? [];
      attachmentBudget = res.budget;
      previewAttachmentError = '';
      if (staleErr && errorBanner === staleErr) {
        errorBanner = '';
      }
    } catch (err) {
      if (seq !== previewReqSeq) return;
      const msg = extractErrorMessage(err);
      plannedAttachments = [];
      previewAttachmentError = msg;
      errorBanner = msg;
    }
  }

  async function addAttachment(relPath: string) {
    if (attachedPaths.includes(relPath) || !workspace) return;
    const next = [...attachedPaths, relPath];
    const effectiveProv = turnProvider || config.activeProvider;
    const effectiveModel = turnModelId || turnSpec?.id || '';
    try {
      const res = await bridge.workspace.PreviewFileMetaForModel(
        effectiveProv,
        effectiveModel,
        next
      );
      attachedPaths = next;
      plannedAttachments = res.attachments ?? [];
      attachmentBudget = res.budget;
      previewAttachmentError = '';
      serverBudget = null;
      errorBanner = '';
    } catch (err) {
      errorBanner = extractErrorMessage(err);
    }
  }

  async function removeAttachment(relPath: string) {
    const next = attachedPaths.filter((p) => p !== relPath);
    attachedPaths = next;
    serverBudget = null;
    await refreshPreviewMeta(next);
  }

  async function toggleAttachment(relPath: string) {
    if (attachedPaths.includes(relPath)) {
      await removeAttachment(relPath);
    } else {
      await addAttachment(relPath);
    }
  }

  async function togglePin() {
    try {
      const next = !alwaysOnTop;
      await bridge.window.SetAlwaysOnTop(next);
      alwaysOnTop = next;
    } catch (err) {
      errorBanner = extractErrorMessage(err);
    }
  }

  function toggleDrawer(drawer: DrawerID) {
    activeDrawer = activeDrawer === drawer ? 'none' : drawer;
  }

  async function createNewSession() {
    if (!workspace || isBusy) return;
    errorBanner = '';
    streamingMessage = null;
    try {
      const created = await bridge.chat.CreateSession(workspace.workspaceHash, AdvisorModeID.ModeReview);
      activeSession = created;
      attachedPaths = [];
      plannedAttachments = [];
      previewAttachmentError = '';
      serverBudget = null;
      sessions = (await bridge.chat.ListSessions(workspace.workspaceHash)) ?? [];
      syncTurnControlsFromSession(created, config);
    } catch (err) {
      errorBanner = extractErrorMessage(err);
    }
  }

  async function loadSession(sessionId: string) {
    if (!workspace || isBusy) return;
    errorBanner = '';
    streamingMessage = null;
    try {
      const loaded = await bridge.chat.LoadSession(workspace.workspaceHash, sessionId);
      activeSession = loaded;
      attachedPaths = [];
      plannedAttachments = [];
      previewAttachmentError = '';
      serverBudget = null;
      syncTurnControlsFromSession(loaded, config);
    } catch (err) {
      errorBanner = extractErrorMessage(err);
    }
  }

  async function renameSession(sessionId: string, title: string) {
    if (!workspace || isBusy) return;
    const updated = await bridge.chat.RenameSession(workspace.workspaceHash, sessionId, title);
    if (activeSession && activeSession.sessionId === sessionId) {
      activeSession = updated;
    }
    sessions = (await bridge.chat.ListSessions(workspace.workspaceHash)) ?? [];
  }

  async function deleteSession(sessionId: string) {
    if (!workspace || isBusy) return;
    try {
      await bridge.chat.DeleteSession(workspace.workspaceHash, sessionId);
    } catch (err) {
      if (activeSession && activeSession.sessionId === sessionId) {
        await refreshSessionAndList(workspace.workspaceHash, sessionId);
      } else {
        sessions = (await bridge.chat.ListSessions(workspace.workspaceHash)) ?? [];
      }
      errorBanner = extractErrorMessage(err);
      throw err;
    }
    const nextList = (await bridge.chat.ListSessions(workspace.workspaceHash)) ?? [];
    sessions = nextList;
    if (activeSession && activeSession.sessionId === sessionId) {
      streamingMessage = null;
      attachedPaths = [];
      plannedAttachments = [];
      previewAttachmentError = '';
      serverBudget = null;
      if (nextList.length > 0) {
        const loaded = await bridge.chat.LoadSession(workspace.workspaceHash, nextList[0].sessionId);
        activeSession = loaded;
        syncTurnControlsFromSession(loaded, config);
      } else {
        const created = await bridge.chat.CreateSession(
          workspace.workspaceHash,
          AdvisorModeID.ModeReview
        );
        activeSession = created;
        sessions = (await bridge.chat.ListSessions(workspace.workspaceHash)) ?? [];
        syncTurnControlsFromSession(created, config);
      }
    }
  }

  async function rescanWorkspace() {
    if (!workspace || isBusy) return;
    errorBanner = '';
    try {
      const sum = await bridge.workspace.RescanWorkspace();
      workspace = sum;
      await refreshWorkspaceSideData(sum.workspaceHash);
      budgetRefreshTick += 1;
      if (attachedPaths.length > 0) {
        await refreshPreviewMeta(attachedPaths);
      }
    } catch (err) {
      errorBanner = extractErrorMessage(err);
    }
  }

  async function selectPromptProfile(profileId: string) {
    const nextId = profileId || 'builtin_default';
    turnPromptProfileId = nextId;
    try {
      const updated = await bridge.config.SetActivePromptProfile(nextId);
      config = updated;
    } catch (err) {
      errorBanner = extractErrorMessage(err);
    }
  }

  async function sendMessage(prompt: string, allowHandoffWrite = false) {
    if (!workspace || attachmentError.trim() !== '') return;
    errorBanner = '';
    streamingMessage = null;
    const attachList = [...attachedPaths];
    const effectiveProv = turnProvider || config.activeProvider;
    const effectiveModel = turnModelId || turnSpec?.id || '';
    const effectiveProfileId = turnPromptProfileId || config.activePromptProfileId || 'builtin_default';
    try {
      let sid = activeSession?.sessionId ?? '';
      if (!sid) {
        const created = await bridge.chat.CreateSession(
          workspace.workspaceHash,
          AdvisorModeID.ModeReview
        );
        activeSession = created;
        sid = created.sessionId;
      }

      // Optimistically render user turn immediately in UI before stream deltas arrive.
      const optimisticUser: ChatMessage = {
        messageId: `local_${Date.now()}`,
        role: 'user',
        mode: AdvisorModeID.ModeReview,
        modelId: effectiveModel,
        reasoningLevel: turnReasoning,
        promptProfileId: effectiveProfileId,
        promptProfileName: activeProfileName(effectiveProfileId),
        content: prompt,
        attachments: [...plannedAttachments],
        createdAt: new Date().toISOString(),
      };
      activeSession = {
        ...activeSession!,
        mode: AdvisorModeID.ModeReview,
        providerId: effectiveProv,
        modelId: effectiveModel,
        reasoningLevel: turnReasoning,
        promptProfileId: effectiveProfileId,
        messages: [...(activeSession?.messages ?? []), optimisticUser],
      };

      attachedPaths = [];
      plannedAttachments = [];
      previewAttachmentError = '';
      serverBudget = null;

      await bridge.chat.SendMessage({
        sessionId: sid,
        mode: AdvisorModeID.ModeReview,
        providerId: effectiveProv,
        modelId: effectiveModel,
        reasoningLevel: turnReasoning,
        promptProfileId: effectiveProfileId,
        allowHandoffWrite,
        prompt,
        attachPaths: attachList,
      });
    } catch (err) {
      errorBanner = extractErrorMessage(err);
      runState = ChatRunState.RunStateError;
      if (activeSession) {
        await refreshSessionAndList(workspace.workspaceHash, activeSession.sessionId);
      }
    }
  }

  async function cancelRun() {
    if (!activeSession) return;
    try {
      await bridge.chat.CancelRun(activeSession.sessionId);
    } catch (err) {
      errorBanner = extractErrorMessage(err);
    }
  }

  async function cleanupRemoteFiles() {
    if (!activeSession || !workspace) return;
    try {
      await bridge.chat.CleanupRemoteFiles(activeSession.sessionId);
      await refreshSessionAndList(workspace.workspaceHash, activeSession.sessionId);
    } catch (err) {
      errorBanner = extractErrorMessage(err);
    }
  }

  async function draftHandoff(messageId: string) {
    if (!activeSession) return;
    try {
      const draft = await bridge.handoff.DraftHandoffFromSession(activeSession.sessionId, messageId);
      handoffDraft = draft;
      activeDrawer = 'handoff';
    } catch (err) {
      errorBanner = extractErrorMessage(err);
    }
  }

  function openHandoffDoc(docId: string) {
    handoffOpenDocId = docId;
    activeDrawer = 'handoff';
  }
</script>

<main class="shell">
  <HeaderBar
    {activeDrawer}
    {alwaysOnTop}
    hasWorkspace={workspace !== null}
    handoffCount={handoffDocs.length}
    sessionCount={sessions.length}
    {isLocalEndpoint}
    onTogglePin={togglePin}
    onToggleDrawer={toggleDrawer}
  />

  <WorkspaceStrip
    {workspace}
    disabled={isBusy}
    autoLoadWorkspaceRules={config.autoLoadWorkspaceRules}
    onSelectWorkspace={selectWorkspace}
    onOpenSettings={() => (activeDrawer = 'settings')}
  />

  <ChatControlTelemetryBar
    {config}
    {modelCache}
    {secretStatuses}
    selectedProvider={turnProvider}
    selectedModelId={turnModelId}
    selectedReasoning={turnReasoning}
    activeSpec={turnSpec}
    effectiveInputLimit={turnEffectiveInputLimit}
    sessionUsage={activeSession?.sessionUsage ?? null}
    pinnedProjectMapToks={activeSession?.pinnedProjectMapToks ?? 0}
    pinnedWorkspaceRulesToks={activeSession?.pinnedWorkspaceRulesToks ?? 0}
    {promptProfiles}
    selectedPromptProfileId={turnPromptProfileId}
    disabled={isBusy}
    onSelectModel={(prov, mid) => {
      turnProvider = prov;
      turnModelId = mid;
      serverBudget = null;
      void refreshPreviewMeta(attachedPaths);
    }}
    onSelectReasoning={(lvl) => (turnReasoning = lvl)}
    onSelectPromptProfile={selectPromptProfile}
    onOpenSettings={() => (activeDrawer = 'settings')}
  />

  <MessageFeed
    {messages}
    {streamingMessage}
    {runState}
    {runDetail}
    {mediaStatus}
    {errorBanner}
    hasActiveModel={turnSpec !== null || turnModelId !== ''}
    hasWorkspace={workspace !== null}
    recentWorkspaces={config.recentWorkspaces ?? []}
    onDismissError={() => (errorBanner = '')}
    onOpenSettings={() => (activeDrawer = 'settings')}
    onSelectWorkspace={selectWorkspace}
    onOpenRecentWorkspace={openRecentWorkspace}
    onDraftHandoff={draftHandoff}
    onOpenHandoffDoc={openHandoffDoc}
    onZoomVisual={(v) => (zoomVisual = v)}
  />

  <Composer
    {runState}
    hasWorkspace={workspace !== null}
    hasActiveModel={turnSpec !== null || turnModelId !== ''}
    {attachedPaths}
    {plannedAttachments}
    budget={combinedBudget}
    {attachmentError}
    {activeRemoteCount}
    onAddAttachment={addAttachment}
    onRemoveAttachment={removeAttachment}
    onOpenFilesDrawer={() => (activeDrawer = 'files')}
    onNewSession={createNewSession}
    onCleanupRemoteFiles={cleanupRemoteFiles}
    onSend={sendMessage}
    onCancel={cancelRun}
  />

  <FilesDrawer
    open={activeDrawer === 'files'}
    {workspace}
    tree={fileTree}
    {attachedPaths}
    onToggleAttachment={toggleAttachment}
    onRescan={rescanWorkspace}
    onClose={() => (activeDrawer = 'none')}
  />

  <HandoffDrawer
    open={activeDrawer === 'handoff'}
    docs={handoffDocs}
    incomingDraft={handoffDraft}
    openDocId={handoffOpenDocId}
    onDocsChanged={() => workspace && refreshWorkspaceSideData(workspace.workspaceHash)}
    onClearDraft={() => (handoffDraft = null)}
    onClearOpenDocId={() => (handoffOpenDocId = '')}
    onZoomVisual={(v) => (zoomVisual = v)}
    onClose={() => (activeDrawer = 'none')}
  />

  <SessionsDrawer
    open={activeDrawer === 'sessions'}
    workspaceHash={workspace?.workspaceHash ?? ''}
    {sessions}
    activeSessionId={activeSession?.sessionId ?? ''}
    {activeSession}
    disabled={isBusy}
    onSelectSession={loadSession}
    onNewSession={createNewSession}
    onRenameSession={renameSession}
    onDeleteSession={deleteSession}
    onClose={() => (activeDrawer = 'none')}
  />

  <SettingsDrawer
    open={activeDrawer === 'settings'}
    {config}
    {modelCache}
    {secretStatuses}
    {promptProfiles}
    {vaultCorruptError}
    onConfigUpdated={(cfg) => {
      const prevAutoRules = config.autoLoadWorkspaceRules;
      const activeChanged =
        cfg.activeModelKey !== config.activeModelKey ||
        cfg.activeReasoningLevel !== config.activeReasoningLevel ||
        cfg.activeProvider !== config.activeProvider;
      const profileChanged = cfg.activePromptProfileId !== config.activePromptProfileId;
      config = cfg;
      if (activeChanged) {
        syncTurnControlsFromConfig(cfg);
      } else if (profileChanged) {
        turnPromptProfileId = cfg.activePromptProfileId || 'builtin_default';
      }
      if (cfg.autoLoadWorkspaceRules !== prevAutoRules && workspace && !isBusy) {
        void rescanWorkspace();
      }
      serverBudget = null;
      budgetRefreshTick += 1;
      void refreshPreviewMeta(attachedPaths);
    }}
    onPromptProfilesUpdated={(list) => (promptProfiles = list)}
    onCacheUpdated={(cache) => (modelCache = cache)}
    onStatusesUpdated={(st) => (secretStatuses = st)}
    onVaultCleared={() => (vaultCorruptError = '')}
    onClose={() => (activeDrawer = 'none')}
  />

  <VisualZoomModal visual={zoomVisual} onClose={() => (zoomVisual = null)} />
</main>

<style>
  .shell {
    width: 100%;
    height: 100%;
    display: flex;
    flex-direction: column;
    overflow: hidden;
    background: var(--bg-canvas);
    color: var(--ink-primary);
  }
</style>
