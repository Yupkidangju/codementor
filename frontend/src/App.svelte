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
  import type {
    FileEntry,
    LegacyMigrationWarning,
    WorkspaceSummary,
  } from '../bindings/codementor/internal/workspace/models.js';
  import { GroundingKind } from '../bindings/codementor/internal/workspace/models.js';
  import { BrowserMode, type LocalProbeResult, type Status as BrowserStatus } from '../bindings/codementor/internal/browser/models.js';
  import type { HandoffDocMeta } from '../bindings/codementor/internal/handoff/models.js';
  import type { SearchCapabilities } from '../bindings/codementor/internal/search/models.js';
  import type { SecretStatus, SlotStatus } from '../bindings/codementor/internal/secret/models.js';
  import type { SkillDraft, SkillMeta, SkillResourceMeta } from '../bindings/codementor/internal/skills/models.js';
  import type { BudgetCheckResult } from '../bindings/codementor/internal/llm/multimodal/models.js';
  import type {
    GitProgressEvent,
    HandoffDraft,
    MediaStatusEvent,
  } from '../bindings/codementor/internal/app/index.js';
  import {
    bridge,
    extractErrorMessage,
    isPartialLegacyMigrationError,
    parseSSHHostKeyPrompt,
    subscribeEvents,
    type DrawerID,
    type SSHHostKeyPrompt,
  } from './lib/bridge.js';
  import { expireImageZoomPayload, shouldInvalidateCapturePreviews } from './lib/browserUi.js';
  import { isSessionOpCurrent } from './lib/asyncGuard.js';
  import { estimateTextTokens, resolveClientBudget } from './lib/tokens.js';
  import {
    buildPrintableHTML,
    captureElementToDataURL,
    domToExportBlocks,
    resolveDisplayExportTitle,
    suggestExportTitle,
    triggerIsolatedPrint,
    type ExportFormat,
  } from './lib/exportCapture.js';
  import { ImageFormat } from '../bindings/codementor/internal/export/models.js';
  import type { BlockExportPayload, VisualZoomPayload } from './lib/richRender.js';
  import HeaderBar from './components/HeaderBar.svelte';
  import WorkspaceStrip from './components/WorkspaceStrip.svelte';
  import LocalPreviewBanner from './components/LocalPreviewBanner.svelte';
  import ChatControlTelemetryBar from './components/ChatControlTelemetryBar.svelte';
  import MessageFeed from './components/MessageFeed.svelte';
  import Composer from './components/Composer.svelte';
  import FilesDrawer from './components/FilesDrawer.svelte';
  import HandoffDrawer from './components/HandoffDrawer.svelte';
  import SessionsDrawer from './components/SessionsDrawer.svelte';
  import SettingsDrawer, { type SettingsTab } from './components/SettingsDrawer.svelte';
  import SkillAuthorModal from './components/SkillAuthorModal.svelte';
  import RemoteRepoModal from './components/RemoteRepoModal.svelte';
  import SelectionToolbar from './components/SelectionToolbar.svelte';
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
    window: {
      width: 1920,
      height: 1080,
      alwaysOnTop: false,
      contentScalePct: 100,
      layoutVersion: 2,
      rightPanelWidth: 480,
      rightPanelCollapsed: false,
    },
    media: {
      maxUploadMiB: 200,
      inlineThresholdMiB: 15,
      enableGeminiNativeOffice: false,
      autoDeleteRemoteOnSessionClose: false,
    },
    search: {
      activeEngine: '',
      autoFallback: false,
      fallbackOrder: ['exa', 'tavily', 'serper', 'firecrawl', 'brave'],
      maxResults: 5,
    },
    skills: {
      enabledIds: [],
    },
    git: {
      customGitPath: '',
      maxRepoSizeMiB: 500,
      hosts: [
        { host: 'github.com', platform: 'github', authMode: 'auto', sshKeyPath: '' },
        { host: 'gitlab.com', platform: 'gitlab', authMode: 'auto', sshKeyPath: '' },
      ],
    },
    browser: {
      customBrowserPath: '',
      defaultViewport: 'desktop',
      idleTimeoutMinutes: 10,
      allowArbitraryPublicHttps: false,
    },
    lastWorkspace: '',
    recentWorkspaces: [],
    recentRemoteRepos: [],
    recentLocalPreviews: [],
  };

  let config = $state<AppConfig>(defaultConfig);
  let browserStatus = $state<BrowserStatus | null>(null);
  let modelCache = $state<ModelCache>({});
  let secretStatuses = $state<SecretStatus[]>([]);
  let searchCaps = $state<SearchCapabilities[]>([]);
  let searchStatuses = $state<SlotStatus[]>([]);
  let skills = $state<SkillMeta[]>([]);
  let skillsCatalogBytes = $state(0);
  let skillsExceedsRecommended = $state(false);
  let skillDraftsByMsg = $state<Record<string, SkillDraft[]>>({});
  let vaultCorruptError = $state('');
  let alwaysOnTop = $state(false);
  let contentScalePct = $state(100);
  let scaleSaveSeq = 0;
  let exportNotice = $state('');
  let exportNoticeTimer: ReturnType<typeof setTimeout> | null = null;
  let pendingBlockExport = $state<BlockExportPayload | null>(null);

  function normalizeContentScale(pct: number): number {
    if (!Number.isFinite(pct) || pct === 0) return 100;
    const clamped = Math.min(200, Math.max(50, Math.round(pct / 10) * 10));
    return clamped;
  }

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

  type PanelTab = Exclude<DrawerID, 'none'>;
  const DEFAULT_RIGHT_PANEL_WIDTH = 480;
  const MIN_RIGHT_PANEL_WIDTH = 400;
  const MAX_RIGHT_PANEL_WIDTH = 680;
  const MIN_LEFT_CANVAS_WIDTH = 520;
  const SPLITTER_WIDTH = 4;

  function clampRightPanelWidth(w: number): number {
    if (!Number.isFinite(w) || w <= 0) return DEFAULT_RIGHT_PANEL_WIDTH;
    return Math.max(MIN_RIGHT_PANEL_WIDTH, Math.min(MAX_RIGHT_PANEL_WIDTH, Math.round(w)));
  }

  let viewportWidth = $state(typeof window !== 'undefined' ? window.innerWidth : 1920);
  let isWideLayout = $derived(viewportWidth >= 1024);
  let rightPanelTab = $state<PanelTab>('sessions');
  let rightPanelWidth = $state(DEFAULT_RIGHT_PANEL_WIDTH);
  let rightPanelCollapsed = $state(false);
  let isResizingPanel = $state(false);
  let panelSaveSeq = 0;
  let settingsTabSeq = $state(0);
  let effectiveRightPanelWidth = $derived(
    Math.max(
      MIN_RIGHT_PANEL_WIDTH,
      Math.min(
        rightPanelWidth,
        Math.max(MIN_RIGHT_PANEL_WIDTH, viewportWidth - MIN_LEFT_CANVAS_WIDTH - SPLITTER_WIDTH)
      )
    )
  );

  let activeDrawer = $state<DrawerID>('none');
  let handoffDrawerRef = $state<{
    requestLeave: (actionFn: () => void) => void;
    handleEscape: (onAllowClose: () => void) => void;
    dismissTransientOverlays?: () => void;
  } | null>(null);
  let settingsInitialTab = $state<SettingsTab>('model');

  let wasWide = typeof window !== 'undefined' ? window.innerWidth >= 1024 : true;
  $effect(() => {
    if (isWideLayout && !wasWide) {
      wasWide = true;
      if (activeDrawer !== 'none') {
        rightPanelTab = activeDrawer;
        rightPanelCollapsed = false;
        activeDrawer = 'none';
      }
    } else if (!isWideLayout && wasWide) {
      wasWide = false;
      if (
        !rightPanelCollapsed &&
        ((rightPanelTab === 'handoff' && workspace !== null && handoffDirty) ||
          (rightPanelTab === 'settings' && settingsBusy))
      ) {
        activeDrawer = rightPanelTab;
      } else {
        activeDrawer = 'none';
      }
    }
  });
  let skillAuthorOpen = $state(false);
  let skillAuthorDraft = $state<SkillDraft | null>(null);
  let skillAuthorEditingExisting = $state(false);
  let skillAuthorExistingResources = $state<SkillResourceMeta[]>([]);
  let skillAuthorBusy = $state(false);
  let remoteModalOpen = $state(false);
  let remoteModalInitUrl = $state('');
  let remoteModalInitBranch = $state('');
  let remoteModalInitSsh = $state<SSHHostKeyPrompt | null>(null);
  let remoteModalBusy = $state(false);
  let settingsBusy = $state(false);
  let handoffDirty = $state(false);
  let handoffSaving = $state(false);
  let gitProgress = $state<GitProgressEvent | null>(null);
  let gitSyncing = $state(false);
  let handoffDraft = $state<HandoffDraft | null>(null);
  let handoffOpenDocId = $state('');
  let zoomVisual = $state<VisualZoomPayload | null>(null);
  let browserCaptureEpoch = $state(0);
  let browserCaptureRefreshTick = $state(0);
  let zoomRevalidateSeq = 0;

  function invalidateBrowserCaptures() {
    browserCaptureEpoch += 1;
    zoomRevalidateSeq += 1;
    zoomVisual = expireImageZoomPayload(zoomVisual);
  }

  function applyBrowserStatus(next: BrowserStatus | null) {
    const prev = browserStatus;
    browserStatus = next;
    if (shouldInvalidateCapturePreviews(prev, next)) {
      invalidateBrowserCaptures();
    }
  }

  async function revalidateOpenZoomCapture(captureId: string) {
    const cleanID = (captureId || '').trim();
    if (!cleanID) return;
    const mySeq = ++zoomRevalidateSeq;
    try {
      const res = await bridge.browser.GetCapturePreview(cleanID);
      if (mySeq !== zoomRevalidateSeq) return;
      if (!res || res.expired || !res.dataUri) {
        zoomVisual = expireImageZoomPayload(zoomVisual, cleanID);
      }
    } catch {
      if (mySeq === zoomRevalidateSeq) {
        zoomVisual = expireImageZoomPayload(zoomVisual, cleanID);
      }
    }
  }

  let isRemoteWorkspace = $derived(
    workspace !== null &&
      workspace.grounding?.kind !== undefined &&
      workspace.grounding.kind !== GroundingKind.GroundingLocalFS &&
      workspace.grounding.kind !== GroundingKind.$zero
  );

  let runState = $state<ChatRunState>(ChatRunState.RunStateIdle);
  let runDetail = $state('');
  let mediaStatus = $state<MediaStatusEvent | null>(null);
  let streamingMessage = $state<ChatMessage | null>(null);
  let errorBanner = $state('');
  let legacyMigrationWarning = $state<LegacyMigrationWarning | null>(null);
  let legacyMigrationBusy = $state(false);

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
  let workspaceOpSeq = 0;
  let sessionOpSeq = 0;
  let attachmentOpSeq = 0;
  let inManualWorkspaceTransition = false;
  let lastManualSync: { hash: string; at: number } | null = null;
  let budgetRefreshTick = $state(0);

  function clearWorkspaceUIState() {
    sessionOpSeq++;
    attachmentOpSeq++;
    previewReqSeq++;
    workspace = null;
    legacyMigrationWarning = null;
    legacyMigrationBusy = false;
    fileTree = [];
    handoffDocs = [];
    sessions = [];
    activeSession = null;
    streamingMessage = null;
    skillDraftsByMsg = {};
    attachedPaths = [];
    plannedAttachments = [];
    previewAttachmentError = '';
    serverBudget = null;
    handoffDraft = null;
    handoffOpenDocId = '';
    handoffDirty = false;
    handoffSaving = false;
    if (zoomVisual?.kind === 'image') {
      zoomVisual = null;
    }
    invalidateBrowserCaptures();
    if (!isWideLayout && (activeDrawer === 'files' || activeDrawer === 'handoff' || activeDrawer === 'sessions')) {
      activeDrawer = 'none';
    }
  }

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
    const activeSearchEngine = config.search?.activeEngine ?? '';
    const activeBrowserMode = browserStatus?.mode ?? BrowserMode.ModeOff;
    const activeBrowserOrigin = browserStatus?.approvedOrigin ?? '';
    const enabledSkillsKey = skills
      .filter((s) => s.enabled && s.valid)
      .map((s) => s.name)
      .join(',');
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
    void activeSearchEngine;
    void activeBrowserMode;
    void activeBrowserOrigin;
    void enabledSkillsKey;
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
      browserReads: [],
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
      onSearchRead: (ev) => {
        if (activeSession && ev.sessionId !== activeSession.sessionId) return;
        const base = ensureStreamingMessage(ev.messageId);
        streamingMessage = {
          ...base,
          searchReads: [...(base.searchReads ?? []), ev.record],
        };
      },
      onSkillRead: (ev) => {
        if (activeSession && ev.sessionId !== activeSession.sessionId) return;
        const base = ensureStreamingMessage(ev.messageId);
        streamingMessage = {
          ...base,
          skillReads: [...(base.skillReads ?? []), ev.record],
        };
      },
      onSkillDraft: (ev) => {
        if (activeSession && ev.sessionId !== activeSession.sessionId) return;
        const prev = skillDraftsByMsg[ev.messageId] ?? [];
        skillDraftsByMsg = {
          ...skillDraftsByMsg,
          [ev.messageId]: [...prev, ev.draft],
        };
      },
      onBrowserRead: (ev) => {
        if (activeSession && ev.sessionId && ev.sessionId !== activeSession.sessionId) return;
        const base = ensureStreamingMessage(ev.messageId);
        streamingMessage = {
          ...base,
          browserReads: [...(base.browserReads ?? []), ev.record],
        };
        if (ev.record?.url && browserStatus) {
          browserStatus = {
            ...browserStatus,
            running: true,
            currentUrl: ev.record.url,
          };
        }
        if (ev.record?.captureId) {
          browserCaptureRefreshTick += 1;
          if (zoomVisual?.kind === 'image' && zoomVisual.captureId && !zoomVisual.imageExpired) {
            void revalidateOpenZoomCapture(zoomVisual.captureId);
          }
        }
      },
      onBrowserStatus: (ev) => {
        applyBrowserStatus(ev as unknown as BrowserStatus);
        serverBudget = null;
        budgetRefreshTick += 1;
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
        const wsHash = workspace?.workspaceHash ?? '';
        const wsSeq = workspaceOpSeq;
        const sessSeq = sessionOpSeq;
        if (workspace && wsHash) {
          await refreshSessionAndList(wsHash, ev.sessionId);
        }
        try {
          const [latestCfg, latestBrowserSt] = await Promise.all([
            bridge.config.GetConfig(),
            bridge.browser.GetStatus(),
          ]);
          if (wsSeq !== workspaceOpSeq || sessSeq !== sessionOpSeq) {
            config = latestCfg;
            applyBrowserStatus(latestBrowserSt);
            return;
          }
          config = latestCfg;
          applyBrowserStatus(latestBrowserSt);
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
        if (inManualWorkspaceTransition) {
          if (!workspace || workspace.workspaceHash === ev.summary.workspaceHash) {
            workspace = ev.summary;
            legacyMigrationWarning = ev.summary.legacyMigrationWarning ?? null;
          }
          return;
        }
        if (
          lastManualSync &&
          lastManualSync.hash === ev.summary.workspaceHash &&
          Date.now() - lastManualSync.at < 500
        ) {
          workspace = ev.summary;
          legacyMigrationWarning = ev.summary.legacyMigrationWarning ?? null;
          return;
        }
        workspace = ev.summary;
        legacyMigrationWarning = ev.summary.legacyMigrationWarning ?? null;
        await refreshWorkspaceSideData(ev.summary.workspaceHash);
      },
      onHandoffUpdated: (ev) => {
        if (workspace && ev.workspaceHash === workspace.workspaceHash) {
          handoffDocs = ev.docs ?? [];
        }
      },
      onSkillsUpdated: (ev) => {
        applySkillsSnapshot(ev.skills ?? [], ev.catalogBytes, ev.exceedsRecommended);
      },
      onGitProgress: (ev) => {
        gitProgress = ev;
      },
    });

    const onKeyDown = (ev: KeyboardEvent) => {
      if ((ev.ctrlKey || ev.metaKey) && !ev.altKey) {
        if (ev.key === '=' || ev.key === '+') {
          ev.preventDefault();
          void changeContentScale(contentScalePct + 10);
          return;
        }
        if (ev.key === '-' || ev.key === '_') {
          ev.preventDefault();
          void changeContentScale(contentScalePct - 10);
          return;
        }
        if (ev.key === '0') {
          ev.preventDefault();
          void changeContentScale(100);
          return;
        }
      }
      if (ev.key === 'Escape') {
        if (pendingBlockExport) {
          pendingBlockExport = null;
          return;
        }
        if (zoomVisual) return;
        if (remoteModalOpen) {
          if (!remoteModalBusy) {
            remoteModalOpen = false;
          }
          return;
        }
        if (skillAuthorOpen) {
          if (!skillAuthorBusy) {
            skillAuthorOpen = false;
          }
          return;
        }
        if (isWideLayout) {
          if (isHandoffCurrentlyOpen()) {
            handoffDrawerRef?.dismissTransientOverlays?.();
          }
          return;
        }
        if (activeDrawer !== 'none') {
          if (activeDrawer === 'settings' && settingsBusy) {
            return;
          }
          if (activeDrawer === 'handoff') {
            if (handoffDrawerRef) {
              handoffDrawerRef.handleEscape(() => {
                activeDrawer = 'none';
              });
            }
            return;
          }
          activeDrawer = 'none';
        }
      }
    };
    const onFocus = () => {
      if (workspace && attachedPaths.length > 0 && !isBusy) {
        budgetRefreshTick += 1;
        void refreshPreviewMeta(attachedPaths);
      }
    };
    const onResize = () => {
      viewportWidth = window.innerWidth;
    };
    onResize();
    window.addEventListener('keydown', onKeyDown);
    window.addEventListener('focus', onFocus);
    window.addEventListener('resize', onResize);

    return () => {
      unsub();
      window.removeEventListener('keydown', onKeyDown);
      window.removeEventListener('focus', onFocus);
      window.removeEventListener('resize', onResize);
    };
  });

  async function bootstrapState() {
    inManualWorkspaceTransition = true;
    const opSeq = ++workspaceOpSeq;
    const bootstrapErrs: string[] = [];
    try {
      const [
        restoredRes,
        cacheRes,
        winStateRes,
        profilesRes,
        sCapsRes,
        skillListRes,
        initBrowserRes,
        cfgRes,
      ] = await Promise.allSettled([
        bridge.workspace.RestoreLastWorkspace(),
        bridge.config.GetModelCache(),
        bridge.window.GetWindowState(),
        bridge.config.ListPromptProfiles(),
        bridge.search.GetSearchCapabilities(),
        bridge.skills.ListSkills(),
        bridge.browser.GetStatus(),
        bridge.config.GetConfig(),
      ]);
      if (opSeq !== workspaceOpSeq) return;

      let cfg = config;
      if (cfgRes.status === 'fulfilled') {
        cfg = cfgRes.value;
        config = cfg;
      } else {
        bootstrapErrs.push(extractErrorMessage(cfgRes.reason));
      }

      if (initBrowserRes.status === 'fulfilled') {
        applyBrowserStatus(initBrowserRes.value ?? null);
      } else {
        bootstrapErrs.push(extractErrorMessage(initBrowserRes.reason));
      }

      if (cacheRes.status === 'fulfilled') {
        modelCache = cacheRes.value ?? {};
      } else {
        bootstrapErrs.push(extractErrorMessage(cacheRes.reason));
      }

      if (winStateRes.status === 'fulfilled') {
        const winState = winStateRes.value;
        alwaysOnTop = winState.alwaysOnTop;
        contentScalePct = normalizeContentScale(winState.contentScalePct || cfg.window?.contentScalePct || 100);
        rightPanelWidth = clampRightPanelWidth(
          winState.rightPanelWidth ?? cfg.window?.rightPanelWidth ?? DEFAULT_RIGHT_PANEL_WIDTH
        );
        rightPanelCollapsed = Boolean(winState.rightPanelCollapsed ?? cfg.window?.rightPanelCollapsed ?? false);
      } else {
        alwaysOnTop = Boolean(cfg.window?.alwaysOnTop);
        contentScalePct = normalizeContentScale(cfg.window?.contentScalePct || 100);
        rightPanelWidth = clampRightPanelWidth(cfg.window?.rightPanelWidth ?? DEFAULT_RIGHT_PANEL_WIDTH);
        rightPanelCollapsed = Boolean(cfg.window?.rightPanelCollapsed ?? false);
        bootstrapErrs.push(extractErrorMessage(winStateRes.reason));
      }

      if (profilesRes.status === 'fulfilled') {
        promptProfiles = profilesRes.value ?? [];
      } else {
        bootstrapErrs.push(extractErrorMessage(profilesRes.reason));
      }

      if (sCapsRes.status === 'fulfilled') {
        searchCaps = sCapsRes.value ?? [];
      } else {
        bootstrapErrs.push(extractErrorMessage(sCapsRes.reason));
      }

      if (skillListRes.status === 'fulfilled') {
        applySkillsSnapshot(skillListRes.value ?? []);
      } else {
        bootstrapErrs.push(extractErrorMessage(skillListRes.reason));
      }

      syncTurnControlsFromConfig(cfg);

      if (restoredRes.status === 'fulfilled') {
        const restored = restoredRes.value;
        if (restored.connected && restored.summary) {
          lastManualSync = { hash: restored.summary.workspaceHash, at: Date.now() };
          await applyOpenedWorkspace(restored.summary, opSeq);
        } else {
          clearWorkspaceUIState();
          if (restored.clearedReason) {
            errorBanner = restored.clearedReason;
          }
        }
      } else {
        clearWorkspaceUIState();
        bootstrapErrs.push(extractErrorMessage(restoredRes.reason));
      }

      if (!errorBanner && bootstrapErrs.length > 0) {
        errorBanner = bootstrapErrs[0];
      }
    } catch (err) {
      errorBanner = extractErrorMessage(err);
    } finally {
      if (opSeq === workspaceOpSeq) {
        inManualWorkspaceTransition = false;
      }
    }

    const [lStatusRes, sStatusRes] = await Promise.allSettled([
      bridge.config.GetSecretStatuses(),
      bridge.search.GetSearchStatuses(),
    ]);
    let vaultErr = '';
    if (lStatusRes.status === 'fulfilled') {
      secretStatuses = lStatusRes.value ?? [];
    } else {
      const msg = extractErrorMessage(lStatusRes.reason);
      if (msg.includes('corrupted') || msg.includes('cannot be decrypted')) {
        vaultErr = msg;
      } else if (!errorBanner) {
        errorBanner = msg;
      }
    }
    if (sStatusRes.status === 'fulfilled') {
      searchStatuses = sStatusRes.value ?? [];
    } else {
      const msg = extractErrorMessage(sStatusRes.reason);
      if (!vaultErr && (msg.includes('corrupted') || msg.includes('cannot be decrypted'))) {
        vaultErr = msg;
      } else if (!errorBanner) {
        errorBanner = msg;
      }
    }
    vaultCorruptError = vaultErr;
  }

  async function refreshWorkspaceSideData(wsHash: string, opSeq?: number) {
    const [treeRes, docsRes, sessRes] = await Promise.allSettled([
      bridge.workspace.GetWorkspaceTree(6),
      bridge.handoff.ListHandoffDocs(wsHash),
      bridge.chat.ListSessions(wsHash),
    ]);
    if (
      (opSeq !== undefined && opSeq !== workspaceOpSeq) ||
      !workspace ||
      workspace.workspaceHash !== wsHash
    ) {
      return;
    }

    const errs: string[] = [];
    if (treeRes.status === 'fulfilled') {
      fileTree = treeRes.value ?? [];
    } else {
      errs.push(extractErrorMessage(treeRes.reason));
      try {
        const cur = await bridge.workspace.GetCurrentWorkspace();
        if (!cur) {
          clearWorkspaceUIState();
          config = await bridge.config.GetConfig();
          errorBanner = errs[0];
          return;
        }
      } catch {
        // Preserve error message below.
      }
    }
    if (docsRes.status === 'fulfilled') {
      handoffDocs = docsRes.value ?? [];
    } else {
      errs.push(extractErrorMessage(docsRes.reason));
    }
    if (sessRes.status === 'fulfilled') {
      sessions = sessRes.value ?? [];
    } else {
      errs.push(extractErrorMessage(sessRes.reason));
    }
    if (errs.length > 0) {
      errorBanner = errs[0];
    }
  }

  async function refreshSessionAndList(wsHash: string, sessId: string) {
    const wsSeq = workspaceOpSeq;
    const sessSeq = sessionOpSeq;
    try {
      const [loaded, list] = await Promise.all([
        bridge.chat.LoadSession(wsHash, sessId),
        bridge.chat.ListSessions(wsHash),
      ]);
      if (
        !isSessionOpCurrent({
          wsSeq,
          currentWsSeq: workspaceOpSeq,
          wsHash,
          currentWsHash: workspace?.workspaceHash ?? '',
          sessSeq,
          currentSessSeq: sessionOpSeq,
        })
      ) {
        return;
      }
      sessions = list ?? [];
      if (!activeSession || activeSession.sessionId === sessId) {
        activeSession = loaded;
      }
    } catch (err) {
      if (
        isSessionOpCurrent({
          wsSeq,
          currentWsSeq: workspaceOpSeq,
          wsHash,
          currentWsHash: workspace?.workspaceHash ?? '',
          sessSeq,
          currentSessSeq: sessionOpSeq,
        })
      ) {
        errorBanner = extractErrorMessage(err);
      }
    }
  }

  function guardHandoffBeforeWorkspaceChange(actionFn: () => void) {
    if (handoffSaving) return;
    if (workspace !== null && handoffDirty) {
      navigatePanel('handoff');
      if (handoffDrawerRef) {
        handoffDrawerRef.requestLeave(actionFn);
      } else {
        actionFn();
      }
      return;
    }
    actionFn();
  }

  async function doSelectWorkspace() {
    if (isBusy) return;
    errorBanner = '';
    inManualWorkspaceTransition = true;
    const opSeq = ++workspaceOpSeq;
    try {
      const sum = await bridge.workspace.SelectWorkspace();
      if (opSeq !== workspaceOpSeq) return;
      lastManualSync = { hash: sum.workspaceHash, at: Date.now() };
      await applyOpenedWorkspace(sum, opSeq);
    } catch (err) {
      const msg = extractErrorMessage(err);
      if (!msg.includes('취소')) {
        errorBanner = msg;
      }
    } finally {
      if (opSeq === workspaceOpSeq) {
        inManualWorkspaceTransition = false;
      }
    }
  }

  function selectWorkspace() {
    if (isBusy) return;
    guardHandoffBeforeWorkspaceChange(() => {
      void doSelectWorkspace();
    });
  }

  async function doOpenRecentWorkspace(path: string) {
    if (isBusy) return;
    errorBanner = '';
    inManualWorkspaceTransition = true;
    const opSeq = ++workspaceOpSeq;
    try {
      const sum = await bridge.workspace.OpenWorkspace(path);
      if (opSeq !== workspaceOpSeq) return;
      lastManualSync = { hash: sum.workspaceHash, at: Date.now() };
      await applyOpenedWorkspace(sum, opSeq);
    } catch (err) {
      errorBanner = extractErrorMessage(err);
      try {
        config = await bridge.config.GetConfig();
      } catch {
        // Ignore secondary config refresh failure.
      }
    } finally {
      if (opSeq === workspaceOpSeq) {
        inManualWorkspaceTransition = false;
      }
    }
  }

  function openRecentWorkspace(path: string) {
    if (isBusy) return;
    guardHandoffBeforeWorkspaceChange(() => {
      void doOpenRecentWorkspace(path);
    });
  }

  async function doCloseWorkspace() {
    if (!workspace || isBusy) return;
    errorBanner = '';
    inManualWorkspaceTransition = true;
    const opSeq = ++workspaceOpSeq;
    try {
      await bridge.workspace.CloseWorkspace();
      if (opSeq !== workspaceOpSeq) return;
      clearWorkspaceUIState();
      config = await bridge.config.GetConfig();
    } catch (err) {
      errorBanner = extractErrorMessage(err);
    } finally {
      if (opSeq === workspaceOpSeq) {
        inManualWorkspaceTransition = false;
      }
    }
  }

  function closeWorkspace() {
    if (!workspace || isBusy) return;
    guardHandoffBeforeWorkspaceChange(() => {
      void doCloseWorkspace();
    });
  }

  async function handleRemoteOpened(sum: WorkspaceSummary) {
    errorBanner = '';
    gitProgress = null;
    inManualWorkspaceTransition = true;
    const opSeq = ++workspaceOpSeq;
    try {
      lastManualSync = { hash: sum.workspaceHash, at: Date.now() };
      await applyOpenedWorkspace(sum, opSeq);
    } catch (err) {
      errorBanner = extractErrorMessage(err);
    } finally {
      if (opSeq === workspaceOpSeq) {
        inManualWorkspaceTransition = false;
      }
    }
  }

  function openRemoteModalFresh() {
    if (isBusy || gitSyncing) return;
    guardHandoffBeforeWorkspaceChange(() => {
      gitProgress = null;
      remoteModalInitUrl = '';
      remoteModalInitBranch = '';
      remoteModalInitSsh = null;
      remoteModalOpen = true;
    });
  }

  async function doOpenRecentRemote(url: string, branch: string) {
    if (isBusy || gitSyncing) return;
    errorBanner = '';
    gitSyncing = true;
    inManualWorkspaceTransition = true;
    const opSeq = ++workspaceOpSeq;
    try {
      const sum = await bridge.git.OpenRemoteRepo(url, branch);
      if (opSeq !== workspaceOpSeq) return;
      lastManualSync = { hash: sum.workspaceHash, at: Date.now() };
      await applyOpenedWorkspace(sum, opSeq);
    } catch (err) {
      const msg = extractErrorMessage(err);
      const parsedPrompt = parseSSHHostKeyPrompt(msg);
      if (parsedPrompt) {
        remoteModalInitUrl = url;
        remoteModalInitBranch = branch;
        remoteModalInitSsh = parsedPrompt;
        remoteModalOpen = true;
      } else if (isPartialLegacyMigrationError(msg)) {
        try {
          const cur = await bridge.workspace.GetCurrentWorkspace();
          if (cur && opSeq === workspaceOpSeq) {
            lastManualSync = { hash: cur.workspaceHash, at: Date.now() };
            await applyOpenedWorkspace(cur, opSeq);
          } else {
            errorBanner = msg;
          }
        } catch {
          errorBanner = msg;
        }
      } else {
        errorBanner = msg;
      }
    } finally {
      gitSyncing = false;
      if (opSeq === workspaceOpSeq) {
        inManualWorkspaceTransition = false;
      }
    }
  }

  function openRecentRemote(url: string, branch: string) {
    if (isBusy || gitSyncing) return;
    guardHandoffBeforeWorkspaceChange(() => {
      void doOpenRecentRemote(url, branch);
    });
  }

  async function syncCurrentRemoteRepo() {
    if (!workspace || isBusy || gitSyncing) return;
    errorBanner = '';
    gitSyncing = true;
    inManualWorkspaceTransition = true;
    const opSeq = ++workspaceOpSeq;
    try {
      const sum = await bridge.git.SyncCurrentRemoteRepo();
      if (opSeq !== workspaceOpSeq) return;
      lastManualSync = { hash: sum.workspaceHash, at: Date.now() };
      workspace = sum;
      legacyMigrationWarning = sum.legacyMigrationWarning ?? null;
      await refreshWorkspaceSideData(sum.workspaceHash, opSeq);
      budgetRefreshTick += 1;
      if (attachedPaths.length > 0) {
        await refreshPreviewMeta(attachedPaths);
      }
    } catch (err) {
      errorBanner = extractErrorMessage(err);
      void handleWorkspaceMaybeDisconnected();
    } finally {
      gitSyncing = false;
      if (opSeq === workspaceOpSeq) {
        inManualWorkspaceTransition = false;
      }
    }
  }

  async function doSwitchRemoteBranch(branch: string) {
    if (!workspace || isBusy || gitSyncing) return;
    errorBanner = '';
    gitSyncing = true;
    inManualWorkspaceTransition = true;
    const opSeq = ++workspaceOpSeq;
    try {
      const sum = await bridge.git.SwitchRemoteBranch(branch);
      if (opSeq !== workspaceOpSeq) return;
      lastManualSync = { hash: sum.workspaceHash, at: Date.now() };
      await applyOpenedWorkspace(sum, opSeq);
    } catch (err) {
      const msg = extractErrorMessage(err);
      if (isPartialLegacyMigrationError(msg)) {
        try {
          const cur = await bridge.workspace.GetCurrentWorkspace();
          if (cur && opSeq === workspaceOpSeq) {
            lastManualSync = { hash: cur.workspaceHash, at: Date.now() };
            await applyOpenedWorkspace(cur, opSeq);
          } else {
            errorBanner = msg;
          }
        } catch {
          errorBanner = msg;
        }
      } else {
        errorBanner = msg;
        void handleWorkspaceMaybeDisconnected();
      }
    } finally {
      gitSyncing = false;
      if (opSeq === workspaceOpSeq) {
        inManualWorkspaceTransition = false;
      }
    }
  }

  function switchRemoteBranch(branch: string) {
    if (!workspace || isBusy || gitSyncing) return;
    guardHandoffBeforeWorkspaceChange(() => {
      void doSwitchRemoteBranch(branch);
    });
  }

  async function retryLegacyMigration() {
    const warn = legacyMigrationWarning;
    if (!warn || !workspace || isBusy || gitSyncing || legacyMigrationBusy) return;
    legacyMigrationBusy = true;
    errorBanner = '';
    try {
      const sum = await bridge.git.AdoptLegacyRemoteHistory(warn.legacyHash);
      workspace = sum;
      legacyMigrationWarning = sum.legacyMigrationWarning ?? null;
      await refreshWorkspaceSideData(sum.workspaceHash);
    } catch (err) {
      const msg = extractErrorMessage(err);
      if (isPartialLegacyMigrationError(msg)) {
        try {
          const cur = await bridge.workspace.GetCurrentWorkspace();
          if (cur) {
            workspace = cur;
            legacyMigrationWarning = cur.legacyMigrationWarning ?? null;
            await refreshWorkspaceSideData(cur.workspaceHash);
            return;
          }
        } catch {
          // Fall back to showing error banner if workspace read fails.
        }
      }
      errorBanner = msg;
    } finally {
      legacyMigrationBusy = false;
    }
  }

  async function handleWorkspaceMaybeDisconnected() {
    try {
      const cur = await bridge.workspace.GetCurrentWorkspace();
      if (!cur) {
        clearWorkspaceUIState();
      }
      config = await bridge.config.GetConfig();
    } catch {
      // Non-fatal sync error
    }
  }

  async function applyOpenedWorkspace(sum: WorkspaceSummary, opSeq?: number) {
    sessionOpSeq++;
    attachmentOpSeq++;
    workspace = sum;
    legacyMigrationWarning = sum.legacyMigrationWarning ?? null;
    attachedPaths = [];
    plannedAttachments = [];
    previewAttachmentError = '';
    serverBudget = null;
    activeSession = null;
    streamingMessage = null;
    skillDraftsByMsg = {};
    handoffDraft = null;
    handoffOpenDocId = '';
    handoffDirty = false;
    handoffSaving = false;
    const cfg = await bridge.config.GetConfig();
    if (opSeq !== undefined && opSeq !== workspaceOpSeq) return;
    config = cfg;
    await refreshWorkspaceSideData(sum.workspaceHash, opSeq);
    if (opSeq !== undefined && opSeq !== workspaceOpSeq) return;
    if (!workspace || workspace.workspaceHash !== sum.workspaceHash) return;

    let loadedSession: ChatSession | null = null;
    for (const sessMeta of sessions) {
      try {
        const candidate = await bridge.chat.LoadSession(sum.workspaceHash, sessMeta.sessionId);
        if (opSeq !== undefined && opSeq !== workspaceOpSeq) return;
        loadedSession = candidate;
        break;
      } catch {
        // Try next available session before falling back to CreateSession.
      }
    }
    if (loadedSession) {
      activeSession = loadedSession;
      syncTurnControlsFromSession(loadedSession, config);
    } else {
      const created = await bridge.chat.CreateSession(sum.workspaceHash, AdvisorModeID.ModeReview);
      if (opSeq !== undefined && opSeq !== workspaceOpSeq) return;
      const list = (await bridge.chat.ListSessions(sum.workspaceHash)) ?? [];
      if (opSeq !== undefined && opSeq !== workspaceOpSeq) return;
      activeSession = created;
      sessions = list;
      syncTurnControlsFromSession(created, config);
    }
  }

  async function refreshPreviewMeta(paths: string[]) {
    const seq = ++previewReqSeq;
    const attachSeq = attachmentOpSeq;
    const wsSeq = workspaceOpSeq;
    const wsHash = workspace?.workspaceHash ?? '';
    const sessSeq = sessionOpSeq;
    const targetSessId = activeSession?.sessionId ?? '';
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
      if (
        seq !== previewReqSeq ||
        attachSeq !== attachmentOpSeq ||
        !isSessionOpCurrent({
          wsSeq,
          currentWsSeq: workspaceOpSeq,
          wsHash,
          currentWsHash: workspace?.workspaceHash ?? '',
          sessSeq,
          currentSessSeq: sessionOpSeq,
          expectedSessionId: targetSessId,
          currentSessionId: activeSession?.sessionId ?? '',
        })
      ) {
        return;
      }
      plannedAttachments = res.attachments ?? [];
      attachmentBudget = res.budget;
      previewAttachmentError = '';
      if (staleErr && errorBanner === staleErr) {
        errorBanner = '';
      }
    } catch (err) {
      if (
        seq !== previewReqSeq ||
        attachSeq !== attachmentOpSeq ||
        !isSessionOpCurrent({
          wsSeq,
          currentWsSeq: workspaceOpSeq,
          wsHash,
          currentWsHash: workspace?.workspaceHash ?? '',
          sessSeq,
          currentSessSeq: sessionOpSeq,
          expectedSessionId: targetSessId,
          currentSessionId: activeSession?.sessionId ?? '',
        })
      ) {
        return;
      }
      const msg = extractErrorMessage(err);
      plannedAttachments = [];
      previewAttachmentError = msg;
      errorBanner = msg;
    }
  }

  async function addAttachment(relPath: string) {
    if (attachedPaths.includes(relPath) || !workspace) return;
    const wsSeq = workspaceOpSeq;
    const wsHash = workspace.workspaceHash;
    const sessSeq = sessionOpSeq;
    const targetSessId = activeSession?.sessionId ?? '';
    const attachSeq = ++attachmentOpSeq;
    const prevSeq = ++previewReqSeq;
    const next = [...attachedPaths, relPath];
    attachedPaths = next;
    serverBudget = null;
    const effectiveProv = turnProvider || config.activeProvider;
    const effectiveModel = turnModelId || turnSpec?.id || '';
    try {
      const res = await bridge.workspace.PreviewFileMetaForModel(
        effectiveProv,
        effectiveModel,
        next
      );
      if (
        attachSeq !== attachmentOpSeq ||
        prevSeq !== previewReqSeq ||
        !isSessionOpCurrent({
          wsSeq,
          currentWsSeq: workspaceOpSeq,
          wsHash,
          currentWsHash: workspace?.workspaceHash ?? '',
          sessSeq,
          currentSessSeq: sessionOpSeq,
          expectedSessionId: targetSessId,
          currentSessionId: activeSession?.sessionId ?? '',
        })
      ) {
        return;
      }
      plannedAttachments = res.attachments ?? [];
      attachmentBudget = res.budget;
      previewAttachmentError = '';
      serverBudget = null;
      errorBanner = '';
    } catch (err) {
      if (
        attachSeq === attachmentOpSeq &&
        prevSeq === previewReqSeq &&
        isSessionOpCurrent({
          wsSeq,
          currentWsSeq: workspaceOpSeq,
          wsHash,
          currentWsHash: workspace?.workspaceHash ?? '',
          sessSeq,
          currentSessSeq: sessionOpSeq,
          expectedSessionId: targetSessId,
          currentSessionId: activeSession?.sessionId ?? '',
        })
      ) {
        const msg = extractErrorMessage(err);
        const rolledBack = attachedPaths.filter((p) => p !== relPath);
        attachedPaths = rolledBack;
        plannedAttachments = plannedAttachments.filter((a) => a.relPath !== relPath);
        errorBanner = msg;
        if (rolledBack.length > 0) {
          void refreshPreviewMeta(rolledBack);
        } else {
          previewAttachmentError = '';
          attachmentBudget = resolveClientBudget(turnSpec, 0);
        }
      }
    }
  }

  async function removeAttachment(relPath: string) {
    attachmentOpSeq++;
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
      config = {
        ...config,
        window: {
          ...config.window,
          alwaysOnTop: next,
        },
      };
    } catch (err) {
      errorBanner = extractErrorMessage(err);
    }
  }

  async function changeContentScale(pct: number) {
    const target = normalizeContentScale(pct);
    contentScalePct = target;
    config = {
      ...config,
      window: {
        ...config.window,
        contentScalePct: target,
      },
    };
    const seq = ++scaleSaveSeq;
    try {
      const persisted = await bridge.window.SetContentScale(target);
      if (seq === scaleSaveSeq) {
        contentScalePct = normalizeContentScale(persisted);
      }
    } catch (err) {
      errorBanner = extractErrorMessage(err);
    }
  }

  async function persistPanelLayout(nextWidth: number, nextCollapsed: boolean) {
    const clampedW = clampRightPanelWidth(nextWidth);
    const seq = ++panelSaveSeq;
    try {
      const st = await bridge.window.SavePanelLayout(clampedW, nextCollapsed);
      if (seq === panelSaveSeq) {
        rightPanelWidth = clampRightPanelWidth(st.rightPanelWidth);
        rightPanelCollapsed = Boolean(st.rightPanelCollapsed);
      }
    } catch (err) {
      errorBanner = extractErrorMessage(err);
    }
  }

  function handleSplitterPointerDown(ev: PointerEvent) {
    if (ev.button !== 0 || !isWideLayout || rightPanelCollapsed) return;
    ev.preventDefault();
    const target = ev.currentTarget as HTMLElement | null;
    target?.setPointerCapture?.(ev.pointerId);
    const startX = ev.clientX;
    const startW = effectiveRightPanelWidth;
    isResizingPanel = true;

    const onMove = (moveEv: PointerEvent) => {
      const delta = startX - moveEv.clientX;
      const maxAllowed = Math.min(
        MAX_RIGHT_PANEL_WIDTH,
        Math.max(MIN_RIGHT_PANEL_WIDTH, window.innerWidth - MIN_LEFT_CANVAS_WIDTH - SPLITTER_WIDTH)
      );
      rightPanelWidth = Math.max(MIN_RIGHT_PANEL_WIDTH, Math.min(maxAllowed, Math.round(startW + delta)));
    };

    const finish = () => {
      if (!isResizingPanel) return;
      isResizingPanel = false;
      window.removeEventListener('pointermove', onMove);
      window.removeEventListener('pointerup', finish);
      window.removeEventListener('pointercancel', finish);
      void persistPanelLayout(rightPanelWidth, rightPanelCollapsed);
    };

    window.addEventListener('pointermove', onMove);
    window.addEventListener('pointerup', finish);
    window.addEventListener('pointercancel', finish);
  }

  function resetSplitterWidth() {
    rightPanelWidth = DEFAULT_RIGHT_PANEL_WIDTH;
    void persistPanelLayout(DEFAULT_RIGHT_PANEL_WIDTH, rightPanelCollapsed);
  }

  function handleSplitterKeyDown(ev: KeyboardEvent) {
    if (!isWideLayout || rightPanelCollapsed) return;
    const maxAllowed = Math.min(
      MAX_RIGHT_PANEL_WIDTH,
      Math.max(MIN_RIGHT_PANEL_WIDTH, viewportWidth - MIN_LEFT_CANVAS_WIDTH - SPLITTER_WIDTH)
    );
    if (ev.key === 'ArrowLeft') {
      ev.preventDefault();
      rightPanelWidth = Math.min(maxAllowed, effectiveRightPanelWidth + 20);
      void persistPanelLayout(rightPanelWidth, rightPanelCollapsed);
    } else if (ev.key === 'ArrowRight') {
      ev.preventDefault();
      rightPanelWidth = Math.max(MIN_RIGHT_PANEL_WIDTH, effectiveRightPanelWidth - 20);
      void persistPanelLayout(rightPanelWidth, rightPanelCollapsed);
    } else if (ev.key === 'Home') {
      ev.preventDefault();
      resetSplitterWidth();
    }
  }

  function isSettingsCurrentlyOpen(): boolean {
    if (isWideLayout) {
      return !rightPanelCollapsed && rightPanelTab === 'settings';
    }
    return activeDrawer === 'settings';
  }

  function isHandoffCurrentlyOpen(): boolean {
    if (isWideLayout) {
      return !rightPanelCollapsed && rightPanelTab === 'handoff';
    }
    return activeDrawer === 'handoff';
  }

  let dockLockReason = $derived(
    isSettingsCurrentlyOpen() && settingsBusy
      ? '설정 작업(모델 조회/저장) 완료 후 이동할 수 있습니다'
      : isHandoffCurrentlyOpen() && handoffSaving
        ? 'Hand-off 문서 저장 완료 후 이동할 수 있습니다'
        : ''
  );

  function isDockTabLocked(tab: DrawerID): boolean {
    if (isSettingsCurrentlyOpen() && tab !== 'settings' && settingsBusy) return true;
    if (isHandoffCurrentlyOpen() && tab !== 'handoff' && handoffSaving) return true;
    return false;
  }

  function navigatePanel(next: DrawerID, beforeOpen?: () => void) {
    const apply = () => {
      beforeOpen?.();
      if (isWideLayout) {
        if (next === 'none') {
          if (!rightPanelCollapsed) {
            rightPanelCollapsed = true;
            void persistPanelLayout(rightPanelWidth, true);
          }
          return;
        }
        rightPanelTab = next;
        if (rightPanelCollapsed) {
          rightPanelCollapsed = false;
          void persistPanelLayout(rightPanelWidth, false);
        }
        return;
      }
      activeDrawer = next;
    };
    if (isSettingsCurrentlyOpen() && next !== 'settings' && settingsBusy) {
      return;
    }
    if (isHandoffCurrentlyOpen() && next !== 'handoff' && handoffSaving) {
      return;
    }
    apply();
  }

  function toggleRightPanelCollapsed() {
    if (!isWideLayout) return;
    if (rightPanelCollapsed) {
      rightPanelCollapsed = false;
      void persistPanelLayout(rightPanelWidth, false);
      return;
    }
    navigatePanel('none');
  }

  function toggleDrawer(drawer: DrawerID) {
    if (isWideLayout) {
      navigatePanel(drawer);
      return;
    }
    const target: DrawerID = activeDrawer === drawer ? 'none' : drawer;
    navigatePanel(target);
  }

  function openSettingsTab(tab: SettingsTab) {
    navigatePanel('settings', () => {
      settingsInitialTab = tab;
      settingsTabSeq += 1;
    });
  }

  function applySkillsSnapshot(list: SkillMeta[], bytes?: number, exceeds?: boolean) {
    skills = list ?? [];
    const enabled = skills.filter((s) => s.enabled && s.valid);
    skillsExceedsRecommended = exceeds !== undefined ? exceeds : enabled.length > 20;
    if (bytes !== undefined) {
      skillsCatalogBytes = bytes;
    } else if (enabled.length === 0) {
      skillsCatalogBytes = 0;
    } else {
      const header =
        '필요 시 read_skill(name)으로 지침을 읽고, 참조 파일은 read_skill_resource(name, rel_path)로 조회하라(scripts/ 실행 불가):\n';
      const raw =
        header +
        enabled.map((s) => `- ${s.name}: ${(s.description || '').replace(/\s+/g, ' ').trim()}`).join('\n');
      skillsCatalogBytes = Math.min(8192, new TextEncoder().encode(raw).length);
    }
    serverBudget = null;
    budgetRefreshTick += 1;
  }

  async function toggleSkillGlobal(name: string, enabled: boolean) {
    try {
      const updated = await bridge.skills.SetSkillEnabled(name, enabled);
      applySkillsSnapshot(updated ?? []);
    } catch (err) {
      errorBanner = extractErrorMessage(err);
    }
  }

  function openSkillAuthor(
    draft: SkillDraft | null,
    editingExisting = false,
    existingResources: SkillResourceMeta[] = []
  ) {
    skillAuthorDraft = draft;
    skillAuthorEditingExisting = editingExisting;
    skillAuthorExistingResources = editingExisting ? existingResources : [];
    skillAuthorOpen = true;
  }

  async function approveSkillDraftCard(draft: SkillDraft) {
    await bridge.skills.SaveSkillDraft(draft, false, true);
    const updated = await bridge.skills.ListSkills();
    applySkillsSnapshot(updated ?? []);
  }

  async function draftSkillFromMessage(messageId: string) {
    if (!activeSession) return;
    errorBanner = '';
    try {
      const draft = await bridge.skills.DraftSkillFromMessage(activeSession.sessionId, messageId);
      openSkillAuthor(draft, false);
    } catch (err) {
      errorBanner = extractErrorMessage(err);
    }
  }

  async function createNewSession() {
    if (!workspace || isBusy) return;
    const wsHash = workspace.workspaceHash;
    const wsSeq = workspaceOpSeq;
    const sessSeq = ++sessionOpSeq;
    attachmentOpSeq++;
    errorBanner = '';
    streamingMessage = null;
    skillDraftsByMsg = {};
    try {
      const created = await bridge.chat.CreateSession(wsHash, AdvisorModeID.ModeReview);
      if (
        !isSessionOpCurrent({
          wsSeq,
          currentWsSeq: workspaceOpSeq,
          wsHash,
          currentWsHash: workspace?.workspaceHash ?? '',
          sessSeq,
          currentSessSeq: sessionOpSeq,
        })
      ) {
        return;
      }
      activeSession = created;
      attachedPaths = [];
      plannedAttachments = [];
      previewAttachmentError = '';
      serverBudget = null;
      syncTurnControlsFromSession(created, config);
      const list = (await bridge.chat.ListSessions(wsHash)) ?? [];
      if (
        !isSessionOpCurrent({
          wsSeq,
          currentWsSeq: workspaceOpSeq,
          wsHash,
          currentWsHash: workspace?.workspaceHash ?? '',
          sessSeq,
          currentSessSeq: sessionOpSeq,
        })
      ) {
        return;
      }
      sessions = list;
    } catch (err) {
      if (
        isSessionOpCurrent({
          wsSeq,
          currentWsSeq: workspaceOpSeq,
          wsHash,
          currentWsHash: workspace?.workspaceHash ?? '',
          sessSeq,
          currentSessSeq: sessionOpSeq,
        })
      ) {
        errorBanner = extractErrorMessage(err);
      }
    }
  }

  async function loadSession(sessionId: string) {
    if (!workspace || isBusy) return;
    const wsHash = workspace.workspaceHash;
    const wsSeq = workspaceOpSeq;
    const sessSeq = ++sessionOpSeq;
    attachmentOpSeq++;
    errorBanner = '';
    streamingMessage = null;
    skillDraftsByMsg = {};
    try {
      const loaded = await bridge.chat.LoadSession(wsHash, sessionId);
      if (
        !isSessionOpCurrent({
          wsSeq,
          currentWsSeq: workspaceOpSeq,
          wsHash,
          currentWsHash: workspace?.workspaceHash ?? '',
          sessSeq,
          currentSessSeq: sessionOpSeq,
        })
      ) {
        return;
      }
      activeSession = loaded;
      attachedPaths = [];
      plannedAttachments = [];
      previewAttachmentError = '';
      serverBudget = null;
      syncTurnControlsFromSession(loaded, config);
    } catch (err) {
      if (
        isSessionOpCurrent({
          wsSeq,
          currentWsSeq: workspaceOpSeq,
          wsHash,
          currentWsHash: workspace?.workspaceHash ?? '',
          sessSeq,
          currentSessSeq: sessionOpSeq,
        })
      ) {
        errorBanner = extractErrorMessage(err);
      }
    }
  }

  async function renameSession(sessionId: string, title: string) {
    if (!workspace || isBusy) return;
    const wsHash = workspace.workspaceHash;
    const wsSeq = workspaceOpSeq;
    const sessSeq = sessionOpSeq;
    const updated = await bridge.chat.RenameSession(wsHash, sessionId, title);
    if (
      wsSeq !== workspaceOpSeq ||
      (workspace?.workspaceHash ?? '') !== wsHash
    ) {
      return;
    }
    if (sessSeq === sessionOpSeq && activeSession && activeSession.sessionId === sessionId) {
      activeSession = updated;
    }
    const list = (await bridge.chat.ListSessions(wsHash)) ?? [];
    if (wsSeq === workspaceOpSeq && (workspace?.workspaceHash ?? '') === wsHash) {
      sessions = list;
    }
  }

  async function deleteSession(sessionId: string) {
    if (!workspace || isBusy) return;
    const wsHash = workspace.workspaceHash;
    const wsSeq = workspaceOpSeq;
    const sessSeq = ++sessionOpSeq;
    attachmentOpSeq++;
    try {
      await bridge.chat.DeleteSession(wsHash, sessionId);
    } catch (err) {
      if (
        isSessionOpCurrent({
          wsSeq,
          currentWsSeq: workspaceOpSeq,
          wsHash,
          currentWsHash: workspace?.workspaceHash ?? '',
          sessSeq,
          currentSessSeq: sessionOpSeq,
        })
      ) {
        if (activeSession && activeSession.sessionId === sessionId) {
          await refreshSessionAndList(wsHash, sessionId);
        } else {
          sessions = (await bridge.chat.ListSessions(wsHash)) ?? [];
        }
        errorBanner = extractErrorMessage(err);
      }
      throw err;
    }
    if (
      !isSessionOpCurrent({
        wsSeq,
        currentWsSeq: workspaceOpSeq,
        wsHash,
        currentWsHash: workspace?.workspaceHash ?? '',
        sessSeq,
        currentSessSeq: sessionOpSeq,
      })
    ) {
      return;
    }
    const nextList = (await bridge.chat.ListSessions(wsHash)) ?? [];
    if (
      !isSessionOpCurrent({
        wsSeq,
        currentWsSeq: workspaceOpSeq,
        wsHash,
        currentWsHash: workspace?.workspaceHash ?? '',
        sessSeq,
        currentSessSeq: sessionOpSeq,
      })
    ) {
      return;
    }
    sessions = nextList;
    if (activeSession && activeSession.sessionId === sessionId) {
      streamingMessage = null;
      attachedPaths = [];
      plannedAttachments = [];
      previewAttachmentError = '';
      serverBudget = null;
      if (nextList.length > 0) {
        const loaded = await bridge.chat.LoadSession(wsHash, nextList[0].sessionId);
        if (
          !isSessionOpCurrent({
            wsSeq,
            currentWsSeq: workspaceOpSeq,
            wsHash,
            currentWsHash: workspace?.workspaceHash ?? '',
            sessSeq,
            currentSessSeq: sessionOpSeq,
          })
        ) {
          return;
        }
        activeSession = loaded;
        syncTurnControlsFromSession(loaded, config);
      } else {
        const created = await bridge.chat.CreateSession(
          wsHash,
          AdvisorModeID.ModeReview
        );
        if (
          !isSessionOpCurrent({
            wsSeq,
            currentWsSeq: workspaceOpSeq,
            wsHash,
            currentWsHash: workspace?.workspaceHash ?? '',
            sessSeq,
            currentSessSeq: sessionOpSeq,
          })
        ) {
          return;
        }
        activeSession = created;
        const createdList = (await bridge.chat.ListSessions(wsHash)) ?? [];
        if (
          !isSessionOpCurrent({
            wsSeq,
            currentWsSeq: workspaceOpSeq,
            wsHash,
            currentWsHash: workspace?.workspaceHash ?? '',
            sessSeq,
            currentSessSeq: sessionOpSeq,
          })
        ) {
          return;
        }
        sessions = createdList;
        syncTurnControlsFromSession(created, config);
      }
    }
  }

  async function rescanWorkspace() {
    if (!workspace || isBusy) return;
    errorBanner = '';
    inManualWorkspaceTransition = true;
    const opSeq = ++workspaceOpSeq;
    try {
      const sum = await bridge.workspace.RescanWorkspace();
      if (opSeq !== workspaceOpSeq) return;
      lastManualSync = { hash: sum.workspaceHash, at: Date.now() };
      workspace = sum;
      await refreshWorkspaceSideData(sum.workspaceHash, opSeq);
      budgetRefreshTick += 1;
      if (attachedPaths.length > 0) {
        await refreshPreviewMeta(attachedPaths);
      }
    } catch (err) {
      errorBanner = extractErrorMessage(err);
      try {
        const cur = await bridge.workspace.GetCurrentWorkspace();
        if (!cur) {
          clearWorkspaceUIState();
          config = await bridge.config.GetConfig();
        }
      } catch {
        // Preserve original rescan error banner.
      }
    } finally {
      if (opSeq === workspaceOpSeq) {
        inManualWorkspaceTransition = false;
      }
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

  async function selectSearchEngine(engineId: string) {
    try {
      const current = config.search ?? {
        activeEngine: '',
        autoFallback: false,
        fallbackOrder: ['exa', 'tavily', 'serper', 'firecrawl', 'brave'],
        maxResults: 5,
      };
      const updated = await bridge.search.SaveSearchConfig({
        ...current,
        activeEngine: engineId || '',
      });
      config = updated;
      serverBudget = null;
      budgetRefreshTick += 1;
    } catch (err) {
      errorBanner = extractErrorMessage(err);
    }
  }

  async function sendMessage(prompt: string, allowHandoffWrite = false, explicitSkills: string[] = []) {
    if (!workspace || attachmentError.trim() !== '') return;
    errorBanner = '';
    streamingMessage = null;
    const attachList = [...attachedPaths];
    const skillsList = [...explicitSkills];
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
      const displayPrompt =
        skillsList.length > 0 && prompt.trim() === ''
          ? skillsList.map((n) => `/${n}`).join(' ')
          : prompt;
      const optimisticUser: ChatMessage = {
        messageId: `local_${Date.now()}`,
        role: 'user',
        mode: AdvisorModeID.ModeReview,
        modelId: effectiveModel,
        reasoningLevel: turnReasoning,
        promptProfileId: effectiveProfileId,
        promptProfileName: activeProfileName(effectiveProfileId),
        content: displayPrompt,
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
        explicitSkills: skillsList,
      });
    } catch (err) {
      errorBanner = extractErrorMessage(err);
      runState = ChatRunState.RunStateError;
      try {
        const cur = await bridge.workspace.GetCurrentWorkspace();
        if (!cur) {
          clearWorkspaceUIState();
          config = await bridge.config.GetConfig();
          return;
        }
      } catch {
        // Preserve send error message.
      }
      if (activeSession && workspace) {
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
    if (isSettingsCurrentlyOpen() && settingsBusy) return;
    try {
      const draft = await bridge.handoff.DraftHandoffFromSession(activeSession.sessionId, messageId);
      navigatePanel('handoff', () => {
        handoffDraft = draft;
      });
    } catch (err) {
      errorBanner = extractErrorMessage(err);
    }
  }

  function showExportNotice(msg: string) {
    exportNotice = msg;
    if (exportNoticeTimer) clearTimeout(exportNoticeTimer);
    exportNoticeTimer = setTimeout(() => {
      exportNotice = '';
    }, 4500);
  }

  async function handleExportContent(format: ExportFormat, source: ParentNode, titleHint: string) {
    pendingBlockExport = null;
    try {
      const { fileStem, displayTitle } = resolveDisplayExportTitle(source, titleHint, 'codementor_export');
      if (format === 'docx') {
        const blocks = await domToExportBlocks(source);
        const res = await bridge.export.ExportDOCX({
          title: displayTitle,
          suggestedName: `${fileStem}.docx`,
          blocks,
        });
        if (!res.canceled && res.savedPath) {
          showExportNotice(`${res.message || 'DOCX 저장 완료'} (${res.savedPath})`);
        }
        return;
      }

      if (format === 'png' || format === 'jpg') {
        const captured = await captureElementToDataURL(source, format, displayTitle);
        const res = await bridge.export.ExportImage({
          format: format as ImageFormat,
          dataBase64: captured.dataUrl,
          suggestedName: `${fileStem}.${format}`,
        });
        if (!res.canceled && res.savedPath) {
          showExportNotice(`${res.message || '이미지 저장 완료'} (${res.savedPath})`);
        }
        return;
      }

      const bodyHtml = await buildPrintableHTML(source);
      const res = await bridge.export.ExportPDF({
        title: displayTitle,
        bodyHtml,
        suggestedName: `${fileStem}.pdf`,
      });
      if (res.fallbackPrintRequired) {
        if (res.message) showExportNotice(res.message);
        triggerIsolatedPrint(bodyHtml, displayTitle);
      } else if (!res.canceled && res.savedPath) {
        showExportNotice(`${res.message || 'PDF 저장 완료'} (${res.savedPath})`);
      }
    } catch (err) {
      errorBanner = extractErrorMessage(err);
    }
  }

  function handleBlockExportTrigger(payload: BlockExportPayload) {
    pendingBlockExport = payload;
  }

  async function setBrowserMode(mode: BrowserMode, approvedLocalOrigin: string) {
    const st = await bridge.browser.SetMode(mode, approvedLocalOrigin);
    applyBrowserStatus(st);
    if (mode === BrowserMode.ModeLocalPreview) {
      try {
        config = await bridge.config.GetConfig();
      } catch {
        // Non-fatal; recentLocalPreviews syncs on next config refresh.
      }
    }
    serverBudget = null;
    budgetRefreshTick += 1;
  }

  async function disconnectBrowser() {
    invalidateBrowserCaptures();
    try {
      applyBrowserStatus(await bridge.browser.Disconnect());
      serverBudget = null;
      budgetRefreshTick += 1;
    } catch (err) {
      errorBanner = extractErrorMessage(err);
    }
  }

  async function testLocalPreview(rawOrigin: string): Promise<LocalProbeResult> {
    return bridge.browser.TestLocalPreview(rawOrigin);
  }

  async function saveBrowserImage(
    dataUri: string,
    mimeType: string,
    suggestedName: string,
    captureId?: string
  ) {
    if (!dataUri) return;
    try {
      let exportDataUri = dataUri;
      let exportMime = mimeType;
      const cleanCapID = (captureId || '').trim();
      if (cleanCapID) {
        const latest = await bridge.browser.GetCapturePreview(cleanCapID);
        if (!latest || latest.expired || !latest.dataUri) {
          zoomVisual = expireImageZoomPayload(zoomVisual, cleanCapID);
          browserCaptureRefreshTick += 1;
          errorBanner = '연결 해제 또는 만료로 인해 해당 캡처 이미지를 저장할 수 없습니다.';
          return;
        }
        exportDataUri = latest.dataUri;
        exportMime = latest.mimeType || exportMime;
      }

      const isJpeg = (exportMime || '').toLowerCase().includes('jpeg') || (exportMime || '').toLowerCase().includes('jpg');
      const fmt = isJpeg ? ImageFormat.ImageJPG : ImageFormat.ImagePNG;
      const ext = isJpeg ? '.jpg' : '.png';
      const cleanTitle = suggestExportTitle(suggestedName, 'browser_screenshot');
      const res = await bridge.export.ExportImage({
        format: fmt,
        dataBase64: exportDataUri,
        suggestedName: `${cleanTitle}${ext}`,
      });
      if (!res.canceled && res.savedPath) {
        showExportNotice(`${res.message || '이미지 저장 완료'} (${res.savedPath})`);
      }
    } catch (err) {
      errorBanner = extractErrorMessage(err);
    }
  }

  function openHandoffDoc(docId: string) {
    navigatePanel('handoff', () => {
      handoffOpenDocId = docId;
    });
  }
</script>

<main
  class="shell"
  class:is-wide={isWideLayout}
  class:is-resizing={isResizingPanel}
  style={`--content-scale: ${contentScalePct / 100};`}
>
  <div class="workbench-body" class:is-wide={isWideLayout}>
    <section class="chat-pane" class:is-wide-canvas={isWideLayout}>
      {#if isWideLayout}
        <HeaderBar
          layoutMode="wide"
          {activeDrawer}
          {alwaysOnTop}
          hasWorkspace={workspace !== null}
          handoffCount={handoffDocs.length}
          {handoffDirty}
          sessionCount={sessions.length}
          {isLocalEndpoint}
          {contentScalePct}
          {rightPanelCollapsed}
          rightPanelLocked={Boolean(dockLockReason)}
          onChangeContentScale={changeContentScale}
          onTogglePin={togglePin}
          onToggleDrawer={toggleDrawer}
          onToggleRightPanel={toggleRightPanelCollapsed}
        >
          <WorkspaceStrip
            layoutMode="wide"
            {workspace}
            disabled={isBusy || gitSyncing}
            syncing={gitSyncing}
            autoLoadWorkspaceRules={config.autoLoadWorkspaceRules}
            onSelectWorkspace={selectWorkspace}
            onOpenRemoteModal={openRemoteModalFresh}
            onSyncRemoteRepo={syncCurrentRemoteRepo}
            onSwitchRemoteBranch={switchRemoteBranch}
            onCloseWorkspace={closeWorkspace}
            onOpenSettings={() => openSettingsTab('general')}
          />
          <LocalPreviewBanner
            layoutMode="wide"
            status={browserStatus}
            onDisconnect={() => void disconnectBrowser()}
          />
        </HeaderBar>
      {:else}
        <HeaderBar
          layoutMode="compact"
          {activeDrawer}
          {alwaysOnTop}
          hasWorkspace={workspace !== null}
          handoffCount={handoffDocs.length}
          {handoffDirty}
          sessionCount={sessions.length}
          {isLocalEndpoint}
          onTogglePin={togglePin}
          onToggleDrawer={toggleDrawer}
        />

        <WorkspaceStrip
          layoutMode="compact"
          {workspace}
          disabled={isBusy || gitSyncing}
          syncing={gitSyncing}
          autoLoadWorkspaceRules={config.autoLoadWorkspaceRules}
          onSelectWorkspace={selectWorkspace}
          onOpenRemoteModal={openRemoteModalFresh}
          onSyncRemoteRepo={syncCurrentRemoteRepo}
          onSwitchRemoteBranch={switchRemoteBranch}
          onCloseWorkspace={closeWorkspace}
          onOpenSettings={() => openSettingsTab('general')}
        />

        <LocalPreviewBanner
          layoutMode="compact"
          status={browserStatus}
          onDisconnect={() => void disconnectBrowser()}
        />
      {/if}

      <ChatControlTelemetryBar
        layoutMode={isWideLayout ? 'wide' : 'compact'}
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
        {searchCaps}
        {searchStatuses}
        {skills}
        {browserStatus}
        recentLocalPreviews={config.recentLocalPreviews ?? []}
        {contentScalePct}
        disabled={isBusy}
        onSelectModel={(prov, mid) => {
          turnProvider = prov;
          turnModelId = mid;
          serverBudget = null;
          attachmentOpSeq++;
          void refreshPreviewMeta(attachedPaths);
        }}
        onSelectReasoning={(lvl) => (turnReasoning = lvl)}
        onSelectPromptProfile={selectPromptProfile}
        onSelectSearchEngine={selectSearchEngine}
        onToggleSkill={toggleSkillGlobal}
        onSetBrowserMode={setBrowserMode}
        onDisconnectBrowser={disconnectBrowser}
        onTestLocalPreview={testLocalPreview}
        onOpenSearchSettings={() => openSettingsTab('search')}
        onOpenBrowserSettings={() => openSettingsTab('browser')}
        onChangeContentScale={changeContentScale}
        onOpenSkillsSettings={() => openSettingsTab('skills')}
        onOpenSettings={() => openSettingsTab('model')}
      />

      <MessageFeed
        isWide={isWideLayout}
        {messages}
        {streamingMessage}
        {runState}
        {runDetail}
        {mediaStatus}
        {errorBanner}
        {vaultCorruptError}
        {legacyMigrationWarning}
        {legacyMigrationBusy}
        hasActiveModel={turnSpec !== null || turnModelId !== ''}
        hasWorkspace={workspace !== null}
        recentWorkspaces={config.recentWorkspaces ?? []}
        recentRemoteRepos={config.recentRemoteRepos ?? []}
        {searchCaps}
        {searchStatuses}
        {skillDraftsByMsg}
        {browserCaptureEpoch}
        {browserCaptureRefreshTick}
        onSwitchSearchEngine={selectSearchEngine}
        onDismissError={() => (errorBanner = '')}
        onRetryLegacyMigration={retryLegacyMigration}
        onDismissLegacyMigration={() => (legacyMigrationWarning = null)}
        onOpenGitSettings={() => openSettingsTab('git')}
        onOpenSearchSettings={() => openSettingsTab('search')}
        onOpenSettings={() => openSettingsTab('model')}
        onSelectWorkspace={selectWorkspace}
        onOpenRecentWorkspace={openRecentWorkspace}
        onOpenRemoteModal={openRemoteModalFresh}
        onOpenRecentRemote={openRecentRemote}
        onDraftHandoff={draftHandoff}
        onDraftSkillFromMessage={draftSkillFromMessage}
        onEditSkillDraft={(d) => openSkillAuthor(d, false)}
        onApproveSkillDraft={approveSkillDraftCard}
        onOpenHandoffDoc={openHandoffDoc}
        onZoomVisual={(v) => (zoomVisual = v)}
        onSaveBrowserImage={(dataUri, mimeType, suggestedName, captureId) =>
          void saveBrowserImage(dataUri, mimeType, suggestedName, captureId)
        }
        onExportContent={(fmt, src, titleHint) => handleExportContent(fmt, src, titleHint)}
        onExportBlock={handleBlockExportTrigger}
      />

      <Composer
        isWide={isWideLayout}
        {runState}
        hasWorkspace={workspace !== null}
        hasActiveModel={turnSpec !== null || turnModelId !== ''}
        {attachedPaths}
        {plannedAttachments}
        enabledSkills={skills.filter((s) => s.enabled && s.valid)}
        budget={combinedBudget}
        {attachmentError}
        {activeRemoteCount}
        onAddAttachment={addAttachment}
        onRemoveAttachment={removeAttachment}
        onOpenFilesDrawer={() => navigatePanel('files')}
        onNewSession={createNewSession}
        onCleanupRemoteFiles={cleanupRemoteFiles}
        onSend={sendMessage}
        onCancel={cancelRun}
      />
    </section>

    {#if isWideLayout && !rightPanelCollapsed}
      <!-- svelte-ignore a11y_no_noninteractive_element_interactions, a11y_no_noninteractive_tabindex -->
      <div
        class="panel-splitter"
        class:dragging={isResizingPanel}
        role="separator"
        aria-orientation="vertical"
        aria-label="우측 패널 너비 조절"
        aria-valuemin={MIN_RIGHT_PANEL_WIDTH}
        aria-valuemax={MAX_RIGHT_PANEL_WIDTH}
        aria-valuenow={effectiveRightPanelWidth}
        tabindex="0"
        title="드래그하여 너비 조절 (400~680px) · 더블클릭 시 480px 복원"
        onpointerdown={handleSplitterPointerDown}
        ondblclick={resetSplitterWidth}
        onkeydown={handleSplitterKeyDown}
      ></div>
    {/if}

    <aside
      class={isWideLayout ? 'right-dock-panel' : 'compact-drawer-host'}
      class:is-collapsed={isWideLayout && rightPanelCollapsed}
      style={isWideLayout && !rightPanelCollapsed ? `width: ${effectiveRightPanelWidth}px;` : undefined}
      aria-label={isWideLayout ? '우측 도킹 워크벤치 패널' : undefined}
    >
      {#if isWideLayout && !rightPanelCollapsed}
        <div class="dock-tabs" role="tablist" aria-label="우측 패널 탭">
          <button
            type="button"
            role="tab"
            class="dock-tab"
            class:is-active={rightPanelTab === 'sessions'}
            class:is-locked={isDockTabLocked('sessions')}
            aria-selected={rightPanelTab === 'sessions'}
            aria-disabled={isDockTabLocked('sessions')}
            data-panel-tab="sessions"
            title={isDockTabLocked('sessions') ? dockLockReason : undefined}
            onclick={() => navigatePanel('sessions')}
          >
            <span>대화</span>
            {#if sessions.length > 0}
              <span class="dock-tab-count mono">{sessions.length}</span>
            {/if}
          </button>
          <button
            type="button"
            role="tab"
            class="dock-tab"
            class:is-active={rightPanelTab === 'files'}
            class:is-locked={isDockTabLocked('files')}
            aria-selected={rightPanelTab === 'files'}
            aria-disabled={isDockTabLocked('files')}
            data-panel-tab="files"
            title={isDockTabLocked('files') ? dockLockReason : undefined}
            onclick={() => navigatePanel('files')}
          >
            <span>파일</span>
          </button>
          <button
            type="button"
            role="tab"
            class="dock-tab"
            class:is-active={rightPanelTab === 'handoff'}
            class:is-locked={isDockTabLocked('handoff')}
            aria-selected={rightPanelTab === 'handoff'}
            aria-disabled={isDockTabLocked('handoff')}
            data-panel-tab="handoff"
            title={isDockTabLocked('handoff') ? dockLockReason : handoffDirty ? '저장되지 않은 Hand-off 초안 있음' : undefined}
            onclick={() => navigatePanel('handoff')}
          >
            <span>문서</span>
            {#if handoffDirty}
              <span class="unsaved-dot" aria-label="미저장 초안 있음" title="저장되지 않은 Hand-off 초안 있음">•</span>
            {/if}
            {#if handoffDocs.length > 0}
              <span class="dock-tab-count mono">{handoffDocs.length}</span>
            {/if}
          </button>
          <button
            type="button"
            role="tab"
            class="dock-tab"
            class:is-active={rightPanelTab === 'settings'}
            class:is-locked={isDockTabLocked('settings')}
            aria-selected={rightPanelTab === 'settings'}
            aria-disabled={isDockTabLocked('settings')}
            data-panel-tab="settings"
            title={isDockTabLocked('settings') ? dockLockReason : undefined}
            onclick={() => navigatePanel('settings')}
          >
            <span>설정</span>
          </button>
        </div>
      {/if}

      <div class={isWideLayout ? 'dock-tab-body' : 'compact-drawer-contents'}>
        <SessionsDrawer
          docked={isWideLayout}
          open={isWideLayout ? !rightPanelCollapsed && rightPanelTab === 'sessions' : activeDrawer === 'sessions'}
          workspaceHash={workspace?.workspaceHash ?? ''}
          {sessions}
          activeSessionId={activeSession?.sessionId ?? ''}
          {activeSession}
          disabled={isBusy}
          onSelectSession={loadSession}
          onNewSession={createNewSession}
          onRenameSession={renameSession}
          onDeleteSession={deleteSession}
          onClose={() => navigatePanel('none')}
        />

        <FilesDrawer
          docked={isWideLayout}
          open={isWideLayout ? !rightPanelCollapsed && rightPanelTab === 'files' : activeDrawer === 'files'}
          {workspace}
          tree={fileTree}
          {attachedPaths}
          onToggleAttachment={toggleAttachment}
          onRescan={rescanWorkspace}
          onClose={() => navigatePanel('none')}
        />

        <HandoffDrawer
          bind:this={handoffDrawerRef}
          docked={isWideLayout}
          open={isWideLayout ? !rightPanelCollapsed && rightPanelTab === 'handoff' : activeDrawer === 'handoff'}
          workspaceHash={workspace?.workspaceHash ?? ''}
          isRemote={isRemoteWorkspace}
          docs={handoffDocs}
          incomingDraft={handoffDraft}
          openDocId={handoffOpenDocId}
          onDocsChanged={() => workspace && refreshWorkspaceSideData(workspace.workspaceHash)}
          onClearDraft={() => (handoffDraft = null)}
          onClearOpenDocId={() => (handoffOpenDocId = '')}
          onZoomVisual={(v) => (zoomVisual = v)}
          onExportContent={(fmt, src, titleHint) => handleExportContent(fmt, src, titleHint)}
          onExportBlock={handleBlockExportTrigger}
          onDirtyChange={(d) => (handoffDirty = d)}
          onSavingChange={(s) => (handoffSaving = s)}
          onClose={() => navigatePanel('none')}
        />

        <SettingsDrawer
          docked={isWideLayout}
          open={isWideLayout ? !rightPanelCollapsed && rightPanelTab === 'settings' : activeDrawer === 'settings'}
          initialTab={settingsInitialTab}
          initialTabSeq={settingsTabSeq}
          {config}
          {modelCache}
          {secretStatuses}
          {searchCaps}
          {searchStatuses}
          {promptProfiles}
          {skills}
          {skillsCatalogBytes}
          {skillsExceedsRecommended}
          {browserStatus}
          {vaultCorruptError}
          {contentScalePct}
          onChangeContentScale={changeContentScale}
          onConfigUpdated={(cfg) => {
            const prevAutoRules = config.autoLoadWorkspaceRules;
            const activeChanged =
              cfg.activeModelKey !== config.activeModelKey ||
              cfg.activeReasoningLevel !== config.activeReasoningLevel ||
              cfg.activeProvider !== config.activeProvider;
            const profileChanged = cfg.activePromptProfileId !== config.activePromptProfileId;
            config = cfg;
            if (cfg.window) {
              alwaysOnTop = Boolean(cfg.window.alwaysOnTop);
              if (cfg.window.contentScalePct) {
                contentScalePct = normalizeContentScale(cfg.window.contentScalePct);
              }
            }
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
            attachmentOpSeq++;
            void refreshPreviewMeta(attachedPaths);
          }}
          onBrowserStatusUpdated={(st) => applyBrowserStatus(st)}
          onPromptProfilesUpdated={(list) => (promptProfiles = list)}
          onCacheUpdated={(cache) => (modelCache = cache)}
          onStatusesUpdated={(st) => (secretStatuses = st)}
          onSearchCapsUpdated={(caps) => (searchCaps = caps)}
          onSearchStatusesUpdated={(st) => (searchStatuses = st)}
          onSkillsUpdated={(list) => applySkillsSnapshot(list)}
          onOpenSkillAuthor={openSkillAuthor}
          onWorkspaceDisconnected={handleWorkspaceMaybeDisconnected}
          onBusyChange={(b) => (settingsBusy = b)}
          onVaultCleared={() => (vaultCorruptError = '')}
          onClose={() => {
            if (!settingsBusy) navigatePanel('none');
          }}
        />
      </div>
    </aside>
  </div>

  <RemoteRepoModal
    open={remoteModalOpen}
    recentRemoteRepos={config.recentRemoteRepos ?? []}
    {gitProgress}
    initialUrl={remoteModalInitUrl}
    initialBranch={remoteModalInitBranch}
    initialSshPrompt={remoteModalInitSsh}
    onOpened={handleRemoteOpened}
    onOpenGitSettings={() => openSettingsTab('git')}
    onBusyChange={(b) => (remoteModalBusy = b)}
    onClose={() => {
      if (!remoteModalBusy) {
        remoteModalOpen = false;
        remoteModalInitUrl = '';
        remoteModalInitBranch = '';
        remoteModalInitSsh = null;
      }
    }}
  />

  <SkillAuthorModal
    open={skillAuthorOpen}
    initialDraft={skillAuthorDraft}
    editingExisting={skillAuthorEditingExisting}
    existingResources={skillAuthorExistingResources}
    hasWorkspace={workspace !== null}
    hasActiveModel={turnSpec !== null || turnModelId !== ''}
    onSaved={async () => {
      try {
        const list = await bridge.skills.ListSkills();
        applySkillsSnapshot(list ?? []);
      } catch {
        // EventSkillsUpdated will sync state
      }
    }}
    onBusyChange={(b) => (skillAuthorBusy = b)}
    onClose={() => {
      if (!skillAuthorBusy) skillAuthorOpen = false;
    }}
  />

  <SelectionToolbar
    zIndex={isWideLayout ? 60 : activeDrawer !== 'none' ? 56 : 30}
    onExportFragment={(fmt, frag, plain) => void handleExportContent(fmt, frag, plain || 'selection_export')}
  />

  {#if pendingBlockExport}
    {@const blk = pendingBlockExport}
    <div
      class="block-export-backdrop"
      role="presentation"
      onclick={() => (pendingBlockExport = null)}
    ></div>
    <div
      class="block-export-menu"
      role="menu"
      style={`top: ${Math.min(Math.max(8, blk.clientY), Math.max(8, (typeof window !== 'undefined' ? window.innerHeight : 680) - 138))}px; left: ${Math.min(Math.max(8, blk.clientX - 132), Math.max(8, viewportWidth - 148))}px;`}
    >
      <button type="button" role="menuitem" onclick={() => void handleExportContent('docx', blk.element, blk.suggestedTitle)}>
        Word 문서 (.docx)
      </button>
      <button type="button" role="menuitem" onclick={() => void handleExportContent('pdf', blk.element, blk.suggestedTitle)}>
        PDF 문서 (.pdf)
      </button>
      <button type="button" role="menuitem" onclick={() => void handleExportContent('png', blk.element, blk.suggestedTitle)}>
        PNG 이미지 (.png)
      </button>
      <button type="button" role="menuitem" onclick={() => void handleExportContent('jpg', blk.element, blk.suggestedTitle)}>
        JPG 이미지 (.jpg)
      </button>
    </div>
  {/if}

  {#if exportNotice}
    <div class="export-toast mono" role="status">
      <span>{exportNotice}</span>
      <button type="button" onclick={() => (exportNotice = '')} aria-label="알림 닫기">×</button>
    </div>
  {/if}

  <VisualZoomModal
    visual={zoomVisual}
    onSaveImage={(dataUri, mimeType, suggestedName, captureId) =>
      void saveBrowserImage(dataUri, mimeType, suggestedName, captureId)
    }
    onClose={() => (zoomVisual = null)}
  />
</main>

<div id="codementor-print-stage" aria-hidden="true"></div>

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

  .shell.is-resizing {
    cursor: col-resize;
    user-select: none;
  }

  .workbench-body {
    flex: 1;
    min-height: 0;
    width: 100%;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  .workbench-body.is-wide {
    flex-direction: row;
  }

  .chat-pane {
    flex: 1;
    min-width: 0;
    min-height: 0;
    display: flex;
    flex-direction: column;
    overflow: hidden;
    container-type: inline-size;
    container-name: chat-pane;
  }

  .chat-pane.is-wide-canvas {
    min-width: 520px;
  }

  .panel-splitter {
    width: var(--splitter-w);
    flex-shrink: 0;
    background: var(--border-hairline);
    cursor: col-resize;
    position: relative;
    transition: background-color var(--motion-press);
    touch-action: none;
  }

  .panel-splitter:hover,
  .panel-splitter:focus-visible,
  .panel-splitter.dragging {
    background: var(--accent-primary);
    outline: none;
  }

  .right-dock-panel {
    flex-shrink: 0;
    height: 100%;
    min-height: 0;
    display: flex;
    flex-direction: column;
    background: var(--bg-surface);
    overflow: hidden;
  }

  .right-dock-panel.is-collapsed {
    display: none;
  }

  .dock-tabs {
    height: var(--topbar-h);
    min-height: var(--topbar-h);
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    border-bottom: 1px solid var(--border-hairline);
    background: var(--bg-surface);
    flex-shrink: 0;
  }

  .dock-tab {
    height: 100%;
    padding: 0 8px;
    border: 0;
    border-right: 1px solid var(--border-hairline);
    border-radius: 0;
    background: var(--bg-canvas);
    color: var(--ink-secondary);
    font-size: 12px;
    font-weight: 500;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 5px;
    white-space: nowrap;
  }

  .dock-tab:last-child {
    border-right: 0;
  }

  .dock-tab:hover {
    color: var(--ink-primary);
    background: var(--bg-surface);
  }

  .dock-tab.is-active {
    background: var(--bg-surface);
    color: var(--accent-primary);
    font-weight: 700;
    box-shadow: inset 0 -2px 0 var(--accent-primary);
  }

  .dock-tab.is-locked {
    opacity: 0.45;
    cursor: not-allowed;
  }

  .dock-tab:focus-visible {
    outline: 2px solid var(--accent-primary);
    outline-offset: -2px;
  }

  .dock-tab-count {
    font-size: 10px;
    padding: 0 4px;
    background: var(--bg-subtle);
    color: var(--ink-secondary);
    border-radius: var(--radius-xs);
  }

  .unsaved-dot {
    color: var(--accent-primary);
    font-size: 14px;
    line-height: 1;
    font-weight: 700;
  }

  .dock-tab.is-active .dock-tab-count {
    background: var(--accent-tint);
    color: var(--accent-primary);
  }

  .dock-tab-body {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  .compact-drawer-host,
  .compact-drawer-contents {
    display: contents;
  }

  .block-export-backdrop {
    position: fixed;
    inset: 0;
    z-index: 64;
    background: transparent;
  }

  .block-export-menu {
    position: fixed;
    z-index: 65;
    width: 138px;
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    box-shadow: var(--shadow-elevated);
    display: flex;
    flex-direction: column;
  }

  .block-export-menu button {
    border: 0;
    border-bottom: 1px solid var(--border-hairline);
    background: transparent;
    padding: 5px 8px;
    text-align: left;
    font-size: 11px;
    color: var(--ink-primary);
  }

  .block-export-menu button:last-child {
    border-bottom: 0;
  }

  .block-export-menu button:hover {
    background: var(--accent-tint);
    color: var(--accent-primary);
  }

  .export-toast {
    position: fixed;
    left: 12px;
    right: 12px;
    bottom: 84px;
    z-index: 66;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 6px 10px;
    background: var(--bg-surface);
    border: 1px solid var(--accent-primary);
    box-shadow: var(--shadow-elevated);
    font-size: 11px;
    color: var(--ink-primary);
    word-break: break-all;
  }

  .shell.is-wide .export-toast {
    left: 20px;
    right: auto;
    max-width: min(640px, calc(100vw - 40px));
  }

  .export-toast button {
    border: 0;
    background: transparent;
    color: var(--ink-secondary);
    font-size: 14px;
    padding: 0 4px;
    flex-shrink: 0;
  }
</style>
