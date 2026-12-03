<script lang="ts">
  import {
    ProviderID,
    ReasoningLevel,
    type AppConfig,
    type ModelCache,
    type ModelSpec,
    type PromptProfile,
    type TokenUsage,
  } from '../../bindings/codementor/internal/session/models.js';
  import {
    BrowserMode,
    type LocalProbeResult,
    type Status as BrowserStatus,
  } from '../../bindings/codementor/internal/browser/models.js';
  import type { SearchCapabilities } from '../../bindings/codementor/internal/search/models.js';
  import type { SecretStatus, SlotStatus } from '../../bindings/codementor/internal/secret/models.js';
  import type { SkillMeta } from '../../bindings/codementor/internal/skills/models.js';
  import { describeExternalWebNotice, formatBrowserChipLabel } from '../lib/browserUi.js';
  import { broadcastTopbarPopoverOpen, setupTopbarPopoverListeners } from '../lib/topbarPopover.js';
  import {
    REASONING_LEVEL_OPTIONS,
    calcCacheHitRatePct,
    calcContextOccupancyPct,
    formatTokenCount,
  } from '../lib/tokens.js';

  interface Props {
    layoutMode?: 'wide' | 'compact';
    config: AppConfig;
    modelCache: ModelCache;
    secretStatuses: SecretStatus[];
    selectedProvider: ProviderID;
    selectedModelId: string;
    selectedReasoning: ReasoningLevel;
    activeSpec: ModelSpec | null;
    effectiveInputLimit: number;
    sessionUsage: TokenUsage | null;
    pinnedProjectMapToks: number;
    pinnedWorkspaceRulesToks?: number;
    promptProfiles?: PromptProfile[];
    selectedPromptProfileId?: string;
    searchCaps?: SearchCapabilities[];
    searchStatuses?: SlotStatus[];
    skills?: SkillMeta[];
    browserStatus?: BrowserStatus | null;
    recentLocalPreviews?: string[];
    contentScalePct?: number;
    disabled: boolean;
    onSelectModel: (provider: ProviderID, modelId: string) => void;
    onSelectReasoning: (level: ReasoningLevel) => void;
    onSelectPromptProfile?: (profileId: string) => void;
    onSelectSearchEngine?: (engineId: string) => void;
    onToggleSkill?: (name: string, enabled: boolean) => void;
    onSetBrowserMode?: (mode: BrowserMode, approvedLocalOrigin: string) => Promise<void>;
    onDisconnectBrowser?: () => Promise<void>;
    onTestLocalPreview?: (origin: string) => Promise<LocalProbeResult>;
    onOpenSearchSettings?: () => void;
    onOpenBrowserSettings?: () => void;
    onChangeContentScale?: (pct: number) => void;
    onOpenSkillsSettings?: () => void;
    onOpenSettings: () => void;
  }

  let {
    layoutMode = 'compact',
    config,
    modelCache,
    secretStatuses,
    selectedProvider,
    selectedModelId,
    selectedReasoning,
    activeSpec,
    effectiveInputLimit,
    sessionUsage,
    pinnedProjectMapToks,
    pinnedWorkspaceRulesToks = 0,
    promptProfiles = [],
    selectedPromptProfileId = 'builtin_default',
    searchCaps = [],
    searchStatuses = [],
    skills = [],
    browserStatus = null,
    recentLocalPreviews = [],
    contentScalePct = 100,
    disabled,
    onSelectModel,
    onSelectReasoning,
    onSelectPromptProfile,
    onSelectSearchEngine,
    onToggleSkill,
    onSetBrowserMode,
    onDisconnectBrowser,
    onTestLocalPreview,
    onOpenSearchSettings,
    onOpenBrowserSettings,
    onChangeContentScale,
    onOpenSkillsSettings,
    onOpenSettings,
  }: Props = $props();

  const providerLabels: Record<string, string> = {
    [ProviderID.ProviderGemini]: 'Gemini',
    [ProviderID.ProviderOpenAICompat]: 'OpenAI 호환',
    [ProviderID.ProviderAnthropic]: 'Anthropic',
  };

  const providerOrder: ProviderID[] = [
    ProviderID.ProviderGemini,
    ProviderID.ProviderOpenAICompat,
    ProviderID.ProviderAnthropic,
  ];

  let rootEl: HTMLElement | null = $state(null);
  let detailsOpen = $state(false);
  let optionsOpen = $state(false);
  let modelIdentityOpen = $state(false);
  let skillsPopoverOpen = $state(false);
  let browserPopoverOpen = $state(false);
  let scalePopoverOpen = $state(false);
  let localOriginDraft = $state('');
  let browserActionBusy = $state(false);
  let browserActionErr = $state('');
  let probeResult = $state<LocalProbeResult | null>(null);
  let enabledSkillCount = $derived(skills.filter((s) => s.enabled && s.valid).length);
  let browserMode = $derived(browserStatus?.mode || BrowserMode.ModeOff);
  let browserChipLabel = $derived(formatBrowserChipLabel(browserStatus));
  let browserAvail = $derived(browserStatus?.diagnostics?.available ?? true);

  function clampScale(next: number): number {
    return Math.min(200, Math.max(50, Math.round(next / 10) * 10));
  }

  function isProviderUsable(p: ProviderID): boolean {
    if (secretStatuses.some((s) => s.provider === p && s.configured)) {
      return true;
    }
    if (p === ProviderID.ProviderOpenAICompat) {
      const ep = config.endpoints?.[p] ?? '';
      return /^http:\/\/(localhost|127\.0\.0\.1|\[::1\])(?::\d+)?/i.test(ep);
    }
    return false;
  }

  interface ModelGroup {
    provider: ProviderID;
    label: string;
    models: Array<{ id: string; displayName: string }>;
  }

  let modelGroups = $derived.by<ModelGroup[]>(() => {
    const groups: ModelGroup[] = [];
    for (const p of providerOrder) {
      const cached = modelCache?.[p]?.models ?? [];
      const includeSelectedFallback = p === selectedProvider && selectedModelId !== '';
      const relevant = p === selectedProvider || p === config.activeProvider || isProviderUsable(p);
      if (!relevant) continue;

      const list: Array<{ id: string; displayName: string }> = cached.map((m) => ({
        id: m.id,
        displayName: m.displayName || m.id,
      }));
      if (includeSelectedFallback && !list.some((m) => m.id === selectedModelId)) {
        list.unshift({
          id: selectedModelId,
          displayName: activeSpec?.displayName || selectedModelId,
        });
      }
      if (list.length > 0) {
        groups.push({
          provider: p,
          label: providerLabels[p] ?? p,
          models: list,
        });
      }
    }
    return groups;
  });

  let selectedComposite = $derived(
    selectedProvider && selectedModelId ? `${selectedProvider}:${selectedModelId}` : ''
  );

  let selectedModelDisplayName = $derived(
    modelGroups.find((group) => group.provider === selectedProvider)
      ?.models.find((model) => model.id === selectedModelId)?.displayName || selectedModelId
  );
  let selectedModelFullLabel = $derived(
    selectedModelId
      ? `${providerLabels[selectedProvider] ?? selectedProvider} · ${selectedModelDisplayName}${selectedModelDisplayName !== selectedModelId ? ` (${selectedModelId})` : ''}`
      : ''
  );

  let reasoningUnsupported = $derived(
    activeSpec?.reasoningParamMode === 'none' || activeSpec?.override?.supportsReasoning === false
  );

  let ctxToks = $derived(sessionUsage?.contextTokens ?? 0);
  let inToks = $derived(sessionUsage?.inputTokens ?? 0);
  let outToks = $derived(sessionUsage?.outputTokens ?? 0);
  let thkToks = $derived(sessionUsage?.thoughtTokens ?? 0);
  let cacheRead = $derived(sessionUsage?.cachedReadTokens ?? 0);
  let cacheWrite = $derived(sessionUsage?.cacheWriteTokens ?? 0);

  let ctxPct = $derived(calcContextOccupancyPct(ctxToks, effectiveInputLimit));
  let hitPct = $derived(calcCacheHitRatePct(inToks, cacheRead));

  let configuredSearchEngines = $derived.by<SearchCapabilities[]>(() => {
    const configured = new Set(
      searchStatuses
        .filter((s) => s.configured && s.slot.startsWith('search:'))
        .map((s) => s.slot.slice('search:'.length))
    );
    return searchCaps.filter((c) => configured.has(c.engineId));
  });

  let activeSearchEngine = $derived(config.search?.activeEngine ?? '');
  let externalWebNotice = $derived(
    describeExternalWebNotice({
      activeSearchEngine,
      allowArbitraryPublicHttps: Boolean(config.browser?.allowArbitraryPublicHttps),
    })
  );
  let activeSearchDisplayName = $derived.by(() => {
    if (!activeSearchEngine) return 'OFF';
    return searchCaps.find((c) => c.engineId === activeSearchEngine)?.displayName || activeSearchEngine;
  });

  let optionSummary = $derived(
    `${promptProfiles.find((p) => p.id === selectedPromptProfileId)?.name || '기본 조언자'} · 추론 ${reasoningUnsupported ? '미지원' : (REASONING_LEVEL_OPTIONS.find((o) => o.value === selectedReasoning)?.shortLabel || selectedReasoning)} · 검색 ${activeSearchEngine ? activeSearchDisplayName : '꺼짐'} · 스킬 ${enabledSkillCount} · 브라우저 ${browserChipLabel}`
  );

  function handleModelChange(ev: Event) {
    const val = (ev.currentTarget as HTMLSelectElement).value;
    const idx = val.indexOf(':');
    if (idx <= 0) return;
    const prov = val.slice(0, idx) as ProviderID;
    const mid = val.slice(idx + 1);
    onSelectModel(prov, mid);
  }

  function handleSearchSelectChange(ev: Event) {
    const sel = ev.currentTarget as HTMLSelectElement;
    if (sel.value === '__open_search_settings__') {
      sel.value = activeSearchEngine;
      onOpenSearchSettings?.();
      return;
    }
    onSelectSearchEngine?.(sel.value);
  }

  function extractErrText(err: unknown): string {
    if (typeof err === 'string') return err;
    if (err && typeof err === 'object') {
      const anyErr = err as { message?: unknown; Message?: unknown };
      if (typeof anyErr.message === 'string' && anyErr.message.trim() !== '') return anyErr.message;
      if (typeof anyErr.Message === 'string' && anyErr.Message.trim() !== '') return anyErr.Message;
    }
    return '브라우저 모드 전환 중 오류가 발생했습니다.';
  }

  function toggleBrowserPopover() {
    optionsOpen = false;
    browserPopoverOpen = !browserPopoverOpen;
    if (browserPopoverOpen) {
      broadcastTopbarPopoverOpen('control');
      detailsOpen = false;
      skillsPopoverOpen = false;
      scalePopoverOpen = false;
      browserActionErr = '';
      probeResult = null;
      if (!localOriginDraft.trim()) {
        localOriginDraft = browserStatus?.approvedOrigin || recentLocalPreviews[0] || 'http://localhost:5173';
      }
    }
  }

  async function switchBrowserOff() {
    if (browserActionBusy || !onDisconnectBrowser) return;
    browserActionBusy = true;
    browserActionErr = '';
    probeResult = null;
    try {
      await onDisconnectBrowser();
      browserPopoverOpen = false;
    } catch (err) {
      browserActionErr = extractErrText(err);
    } finally {
      browserActionBusy = false;
    }
  }

  async function switchBrowserExternal() {
    if (browserActionBusy || !onSetBrowserMode) return;
    browserActionBusy = true;
    browserActionErr = '';
    probeResult = null;
    try {
      await onSetBrowserMode(BrowserMode.ModeExternalWeb, '');
      browserPopoverOpen = false;
    } catch (err) {
      browserActionErr = extractErrText(err);
    } finally {
      browserActionBusy = false;
    }
  }

  async function runLocalProbe() {
    if (browserActionBusy || !onTestLocalPreview) return;
    browserActionBusy = true;
    browserActionErr = '';
    probeResult = null;
    try {
      const res = await onTestLocalPreview(localOriginDraft.trim());
      probeResult = res;
      if (!res.reachable && res.error) {
        browserActionErr = res.error;
      }
    } catch (err) {
      browserActionErr = extractErrText(err);
    } finally {
      browserActionBusy = false;
    }
  }

  async function approveLocalPreview() {
    if (browserActionBusy || !onSetBrowserMode) return;
    browserActionBusy = true;
    browserActionErr = '';
    try {
      await onSetBrowserMode(BrowserMode.ModeLocalPreview, localOriginDraft.trim());
      browserPopoverOpen = false;
    } catch (err) {
      browserActionErr = extractErrText(err);
    } finally {
      browserActionBusy = false;
    }
  }

  $effect(() => {
    if (layoutMode === 'wide') {
      optionsOpen = false;
      scalePopoverOpen = false;
    }
  });

  $effect(() =>
    setupTopbarPopoverListeners({
      source: 'control',
      getRoot: () => rootEl,
      isAnyOpen: () => detailsOpen || optionsOpen || skillsPopoverOpen || browserPopoverOpen || scalePopoverOpen,
      closeAll: () => {
        detailsOpen = false;
        optionsOpen = false;
        skillsPopoverOpen = false;
        browserPopoverOpen = false;
        scalePopoverOpen = false;
      },
    })
  );
</script>

<section
  bind:this={rootEl}
  class="ctrl-telemetry"
  class:is-wide={layoutMode === 'wide'}
  aria-label="모델 제어 및 세션 토큰 현황"
>
  {#if layoutMode === 'wide'}
    <div class="wide-control-row">
      <div class="ctrl-field wide-model-field">
        <span class="ctrl-prefix mono">모델</span>
        {#if modelGroups.length === 0}
          <button type="button" class="unconfigured-btn wide-unconfigured mono" onclick={onOpenSettings}>
            모델 설정 열기
          </button>
        {:else}
          <select
            class="ctrl-select model-select mono"
            aria-label="대화 모델 선택"
            aria-describedby={modelIdentityOpen ? 'active-model-identity' : undefined}
            title={selectedModelFullLabel}
            {disabled}
            value={selectedComposite}
            onchange={handleModelChange}
          >
            {#if modelGroups.length === 1}
              {#each modelGroups[0].models as m (`${modelGroups[0].provider}:${m.id}`)}
                <option value={`${modelGroups[0].provider}:${m.id}`}>{m.displayName}</option>
              {/each}
            {:else}
              {#each modelGroups as grp (grp.provider)}
                <optgroup label={grp.label}>
                  {#each grp.models as m (`${grp.provider}:${m.id}`)}
                    <option value={`${grp.provider}:${m.id}`}>{m.displayName}</option>
                  {/each}
                </optgroup>
              {/each}
            {/if}
          </select>
        {/if}
        <button
          type="button"
          class="identity-toggle"
          disabled={!selectedModelId}
          aria-expanded={modelIdentityOpen}
          aria-controls="active-model-identity"
          title="현재 모델의 전체 이름과 ID 확인"
          onclick={() => (modelIdentityOpen = !modelIdentityOpen)}
        >
          ID {modelIdentityOpen ? '▴' : '▾'}
        </button>
      </div>

      <div class="ctrl-field wide-prompt-field">
        <span class="ctrl-prefix mono">프롬프트</span>
        <select
          class="ctrl-select prompt-select mono"
          aria-label="마스터 프롬프트 프로파일 선택"
          {disabled}
          value={selectedPromptProfileId}
          title="마스터 프롬프트 프로파일 선택 (전환 시 새 세션을 열지 않고 다음 턴부터 즉시 반영됨)"
          onchange={(ev) => onSelectPromptProfile?.((ev.currentTarget as HTMLSelectElement).value)}
        >
          {#if promptProfiles.length === 0}
            <option value="builtin_default">기본 조언자</option>
          {:else}
            {#each promptProfiles as prof (prof.id)}
              <option value={prof.id}>{prof.name}</option>
            {/each}
          {/if}
        </select>
      </div>

      <div class="ctrl-field wide-reasoning-field">
        <span class="ctrl-prefix mono">추론</span>
        <select
          class="ctrl-select reasoning-select mono"
          aria-label="추론 수준 선택"
          disabled={disabled || reasoningUnsupported}
          value={reasoningUnsupported ? ReasoningLevel.ReasoningDefault : selectedReasoning}
          title={reasoningUnsupported
            ? '이 모델은 추론 파라미터를 지원하지 않아 자동 비활성화됨'
            : '대화 턴별 추론(Thinking) 수준 변경'}
          onchange={(ev) => onSelectReasoning((ev.currentTarget as HTMLSelectElement).value as ReasoningLevel)}
        >
          {#each REASONING_LEVEL_OPTIONS as opt (opt.value)}
            <option value={opt.value}>{opt.shortLabel}</option>
          {/each}
        </select>
      </div>

      <div class="ctrl-field wide-search-field">
        <span class="ctrl-prefix mono">검색</span>
        <select
          class="ctrl-select search-select mono"
          class:search-on={activeSearchEngine !== ''}
          aria-label="웹 검색엔진 즉시 전환"
          {disabled}
          value={activeSearchEngine}
          title={configuredSearchEngines.length === 0
            ? '설정 > 검색 탭에서 무료 검색엔진 API 키를 등록하세요'
            : '웹 검색엔진 전환 시 새 세션을 열지 않고 다음 턴 스키마/하네스에 즉시 반영됨'}
          onchange={handleSearchSelectChange}
        >
          <option value="">꺼짐</option>
          {#each configuredSearchEngines as eng (eng.engineId)}
            <option value={eng.engineId}>{eng.displayName}</option>
          {/each}
          <option value="__open_search_settings__">⚙ 검색 키 설정…</option>
        </select>
      </div>

      <button
        type="button"
        class="skills-chip mono wide-chip"
        class:skills-on={enabledSkillCount > 0}
        aria-expanded={skillsPopoverOpen}
        {disabled}
        onclick={() => {
          skillsPopoverOpen = !skillsPopoverOpen;
          if (skillsPopoverOpen) {
            broadcastTopbarPopoverOpen('control');
            optionsOpen = false;
            detailsOpen = false;
            browserPopoverOpen = false;
            scalePopoverOpen = false;
          }
        }}
        title="활성 전역 스킬 빠르게 켜고 끄기 (다음 턴 Layer 6 즉시 반영)"
      >
        스킬 {enabledSkillCount} ▾
      </button>

      <button
        type="button"
        class="skills-chip browser-chip mono wide-chip"
        class:browser-web={browserMode === BrowserMode.ModeExternalWeb}
        class:browser-local={browserMode === BrowserMode.ModeLocalPreview}
        aria-expanded={browserPopoverOpen}
        onclick={toggleBrowserPopover}
        title="Agent Browser (웹페이지·로컬 UI 직접 열람 전용 · 키워드 웹 검색은 대화 옵션의 검색 사용)"
      >
        브라우저 {browserChipLabel} ▾
      </button>

      <button
        type="button"
        class="telemetry-btn mono wide-ctx-btn"
        aria-expanded={detailsOpen}
        onclick={() => {
          optionsOpen = false;
          detailsOpen = !detailsOpen;
          if (detailsOpen) {
            broadcastTopbarPopoverOpen('control');
            skillsPopoverOpen = false;
            browserPopoverOpen = false;
            scalePopoverOpen = false;
          }
        }}
        title="클릭하여 세션 토큰·캐시·웹 검색 상세 내역 보기"
      >
        <span class="t-ctx" class:warn={ctxPct >= 75 && ctxPct < 90} class:err={ctxPct >= 90}>
          문맥 {ctxPct}%
        </span>
      </button>
    </div>

    {#if modelIdentityOpen && selectedModelFullLabel}
      <div id="active-model-identity" class="model-identity mono">{selectedModelFullLabel}</div>
    {/if}
  {:else}
    <div class="controls-row">
      <div class="ctrl-field model-field">
        <span class="ctrl-prefix mono">모델</span>
        {#if modelGroups.length === 0}
          <button type="button" class="unconfigured-btn mono" onclick={onOpenSettings}>
            모델 선택을 위한 설정 열기
          </button>
        {:else}
          <select
            class="ctrl-select model-select mono"
            aria-label="대화 모델 선택"
            aria-describedby={modelIdentityOpen ? 'active-model-identity' : undefined}
            title={selectedModelFullLabel}
            {disabled}
            value={selectedComposite}
            onchange={handleModelChange}
          >
            {#if modelGroups.length === 1}
              {#each modelGroups[0].models as m (`${modelGroups[0].provider}:${m.id}`)}
                <option value={`${modelGroups[0].provider}:${m.id}`}>{m.displayName}</option>
              {/each}
            {:else}
              {#each modelGroups as grp (grp.provider)}
                <optgroup label={grp.label}>
                  {#each grp.models as m (`${grp.provider}:${m.id}`)}
                    <option value={`${grp.provider}:${m.id}`}>{m.displayName}</option>
                  {/each}
                </optgroup>
              {/each}
            {/if}
          </select>
        {/if}
      </div>
      <button type="button" class="identity-toggle" disabled={!selectedModelId}
        aria-expanded={modelIdentityOpen} aria-controls="active-model-identity"
        title="현재 모델의 전체 이름과 ID 확인"
        onclick={() => modelIdentityOpen = !modelIdentityOpen}>ID {modelIdentityOpen ? '▴' : '▾'}</button>
    </div>

    {#if modelIdentityOpen && selectedModelFullLabel}
      <div id="active-model-identity" class="model-identity mono">{selectedModelFullLabel}</div>
    {/if}

    <div class="telemetry-row">
      <button type="button" class="options-toggle" aria-expanded={optionsOpen} aria-controls="chat-options-panel"
        onclick={() => {
          optionsOpen = !optionsOpen;
          if (optionsOpen) broadcastTopbarPopoverOpen('control');
          detailsOpen = false;
          skillsPopoverOpen = false;
          browserPopoverOpen = false;
          scalePopoverOpen = false;
        }}>대화 옵션 {optionsOpen ? '▴' : '▾'}</button>
      <div class="row2-right">
        <button
          type="button"
          class="telemetry-btn mono"
          aria-expanded={detailsOpen}
          onclick={() => {
            optionsOpen = false;
            detailsOpen = !detailsOpen;
            if (detailsOpen) {
              broadcastTopbarPopoverOpen('control');
              skillsPopoverOpen = false;
              browserPopoverOpen = false;
              scalePopoverOpen = false;
            }
          }}
          title="클릭하여 세션 토큰·캐시·웹 검색 상세 내역 보기"
        >
          <span class="t-ctx" class:warn={ctxPct >= 75 && ctxPct < 90} class:err={ctxPct >= 90}>
            문맥 {ctxPct}%
          </span>
        </button>

        <button
          type="button"
          class="scale-chip mono"
          class:scale-custom={contentScalePct !== 100}
          aria-expanded={scalePopoverOpen}
          onclick={() => {
            optionsOpen = false;
            scalePopoverOpen = !scalePopoverOpen;
            if (scalePopoverOpen) {
              broadcastTopbarPopoverOpen('control');
              detailsOpen = false;
              skillsPopoverOpen = false;
              browserPopoverOpen = false;
            }
          }}
          title="본문 텍스트 크기 배율 (50% ~ 200%, 단축키 Ctrl + = / - / 0)"
        >
          본문 {contentScalePct}%
        </button>
      </div>
      <div class="option-summary">{optionSummary}</div>
    </div>

    {#if optionsOpen}
      <div id="chat-options-panel" class="options-panel" role="region" aria-label="대화 옵션">
        <div class="pop-head">
          <span>대화 옵션</span>
          <button type="button" class="pop-close" onclick={() => optionsOpen = false}>닫기</button>
        </div>
        <div class="options-grid">
      <div class="ctrl-field prompt-field">
        <span class="ctrl-prefix mono">프롬프트</span>
        <select
          class="ctrl-select prompt-select mono"
          aria-label="마스터 프롬프트 프로파일 선택"
          {disabled}
          value={selectedPromptProfileId}
          title="마스터 프롬프트 프로파일 선택 (전환 시 새 세션을 열지 않고 다음 턴부터 즉시 반영됨)"
          onchange={(ev) => onSelectPromptProfile?.((ev.currentTarget as HTMLSelectElement).value)}
        >
          {#if promptProfiles.length === 0}
            <option value="builtin_default">기본 조언자</option>
          {:else}
            {#each promptProfiles as prof (prof.id)}
              <option value={prof.id}>{prof.name}</option>
            {/each}
          {/if}
        </select>
      </div>
      <div class="ctrl-field reasoning-field">
        <span class="ctrl-prefix mono">추론</span>
        <select
          class="ctrl-select reasoning-select mono"
          aria-label="추론 수준 선택"
          disabled={disabled || reasoningUnsupported}
          value={reasoningUnsupported ? ReasoningLevel.ReasoningDefault : selectedReasoning}
          title={reasoningUnsupported
            ? '이 모델은 추론 파라미터를 지원하지 않아 자동 비활성화됨'
            : '대화 턴별 추론(Thinking) 수준 변경'}
          onchange={(ev) => onSelectReasoning((ev.currentTarget as HTMLSelectElement).value as ReasoningLevel)}
        >
          {#each REASONING_LEVEL_OPTIONS as opt (opt.value)}
            <option value={opt.value}>{opt.shortLabel}</option>
          {/each}
        </select>
      </div>

        <div class="ctrl-field search-field">
          <span class="ctrl-prefix mono">검색</span>
          <select
            class="ctrl-select search-select mono"
            class:search-on={activeSearchEngine !== ''}
            aria-label="웹 검색엔진 즉시 전환"
            {disabled}
            value={activeSearchEngine}
            title={configuredSearchEngines.length === 0
              ? '설정 > 검색 탭에서 무료 검색엔진 API 키를 등록하세요'
              : '웹 검색엔진 전환 시 새 세션을 열지 않고 다음 턴 스키마/하네스에 즉시 반영됨'}
            onchange={handleSearchSelectChange}
          >
            <option value="">꺼짐</option>
            {#each configuredSearchEngines as eng (eng.engineId)}
              <option value={eng.engineId}>{eng.displayName}</option>
            {/each}
            <option value="__open_search_settings__">⚙ 검색 키 설정…</option>
          </select>
        </div>

        <button
          type="button"
          class="skills-chip mono"
          class:skills-on={enabledSkillCount > 0}
          aria-expanded={skillsPopoverOpen}
          {disabled}
          onclick={() => {
            skillsPopoverOpen = !skillsPopoverOpen;
            if (skillsPopoverOpen) {
              broadcastTopbarPopoverOpen('control');
              optionsOpen = false;
              detailsOpen = false;
              browserPopoverOpen = false;
              scalePopoverOpen = false;
            }
          }}
          title="활성 전역 스킬 빠르게 켜고 끄기 (다음 턴 Layer 6 즉시 반영)"
        >
          스킬 {enabledSkillCount} ▾
        </button>

        <button
          type="button"
          class="skills-chip browser-chip mono"
          class:browser-web={browserMode === BrowserMode.ModeExternalWeb}
          class:browser-local={browserMode === BrowserMode.ModeLocalPreview}
          aria-expanded={browserPopoverOpen}
          onclick={toggleBrowserPopover}
          title="Agent Browser (웹페이지·로컬 UI 직접 열람 전용 · 키워드 웹 검색은 대화 옵션의 검색 사용)"
        >
          브라우저 {browserChipLabel} ▾
        </button>
        </div>
      </div>
    {/if}
  {/if}

  <div class="ctx-gauge-track" aria-hidden="true">
    <div
      class="ctx-gauge-fill"
      class:warn={ctxPct >= 75 && ctxPct < 90}
      class:err={ctxPct >= 90}
      style={`width: ${Math.min(100, ctxPct)}%`}
    ></div>
  </div>

  {#if detailsOpen}
    <div class="telemetry-popover mono" role="dialog" aria-label="세션 토큰 및 캐시 상세">
      <div class="pop-head">
        <span>세션 사용량</span>
        <button type="button" class="pop-close" onclick={() => (detailsOpen = false)}>닫기</button>
      </div>
      <div class="pop-grid">
        <span class="pk">마지막 컨텍스트 점유</span>
        <span class="pv">{ctxToks.toLocaleString('en-US')} / {effectiveInputLimit.toLocaleString('en-US')} ({ctxPct}%)</span>

        <span class="pk">누적 입력 토큰</span>
        <span class="pv">{inToks.toLocaleString('en-US')} tok</span>

        <span class="pk">누적 출력 토큰</span>
        <span class="pv">{outToks.toLocaleString('en-US')} tok</span>

        <span class="pk">누적 추론(Thinking)</span>
        <span class="pv">{thkToks.toLocaleString('en-US')} tok</span>

        <span class="pk">캐시 읽기 히트</span>
        <span class="pv">{cacheRead.toLocaleString('en-US')} tok ({hitPct}%)</span>

        {#if cacheWrite > 0}
          <span class="pk">캐시 생성 쓰기</span>
          <span class="pv">{cacheWrite.toLocaleString('en-US')} tok</span>
        {/if}

        <span class="pk">고정 Prefix 맵</span>
        <span class="pv">{pinnedProjectMapToks.toLocaleString('en-US')} tok</span>
        <span class="pk">로컬 규칙 맵</span>
        <span class="pv">{pinnedWorkspaceRulesToks.toLocaleString('en-US')} tok</span>
        <span class="pk">활성 웹 검색엔진</span>
        <span class="pv">{activeSearchDisplayName}</span>
        <span class="pk">활성 Read-Only 스킬</span>
        <span class="pv">{enabledSkillCount}개</span>
        <span class="pk">에이전트 브라우저</span>
        <span class="pv">
          {browserMode === BrowserMode.ModeLocalPreview
            ? `로컬 (${browserStatus?.approvedOrigin || ''})`
            : browserMode === BrowserMode.ModeExternalWeb
              ? '외부 웹 (HTTPS)'
              : 'OFF'}
        </span>
      </div>
    </div>
  {/if}

  {#if browserPopoverOpen}
    <div class="telemetry-popover browser-popover mono" role="dialog" aria-label="Agent Browser 모드 선택">
      <div class="pop-head">
        <span>브라우저</span>
        <div class="pop-head-actions">
          <button
            type="button"
            class="pop-close"
            onclick={() => {
              browserPopoverOpen = false;
              onOpenBrowserSettings?.();
            }}
          >
            설정
          </button>
          <button type="button" class="pop-close" onclick={() => (browserPopoverOpen = false)}>닫기</button>
        </div>
      </div>

      {#if !browserAvail}
        <div class="bp-warn">
          <span>시스템 Edge/Chrome 미탐지</span>
          <button
            type="button"
            class="pop-close"
            onclick={() => {
              browserPopoverOpen = false;
              onOpenBrowserSettings?.();
            }}
          >
            경로 지정
          </button>
        </div>
      {/if}

      <div class="bp-modes" role="radiogroup" aria-label="브라우저 그라운딩 모드">
        <button
          type="button"
          class="bp-mode-btn"
          class:active={browserMode === BrowserMode.ModeOff}
          disabled={browserActionBusy}
          onclick={switchBrowserOff}
        >
          <span class="bp-radio">{browserMode === BrowserMode.ModeOff ? '◉' : '○'}</span>
          <span class="bp-label">
            <strong>꺼짐 (OFF)</strong>
            <small>부팅 기본값 · 즉시 프로세스/임시프로필 정리</small>
          </span>
        </button>

        <button
          type="button"
          class="bp-mode-btn"
          class:active={browserMode === BrowserMode.ModeExternalWeb}
          disabled={browserActionBusy || disabled || !browserAvail}
          onclick={switchBrowserExternal}
        >
          <span class="bp-radio">{browserMode === BrowserMode.ModeExternalWeb ? '◉' : '○'}</span>
          <span class="bp-label">
            <strong>외부 웹 페이지 열람 (HTTPS)</strong>
            <small>{externalWebNotice.shortSubtitle}</small>
          </span>
        </button>

        {#if externalWebNotice.showSearchNotice}
          <div class="bp-search-note" role="note">
            <div class="bp-search-note-title">{externalWebNotice.noticeTitle}</div>
            <div class="bp-search-note-body">{externalWebNotice.noticeBody}</div>
            <div class="bp-search-note-actions">
              <button
                type="button"
                class="pop-close"
                onclick={() => {
                  browserPopoverOpen = false;
                  onOpenSearchSettings?.();
                }}
              >
                검색 설정
              </button>
              {#if externalWebNotice.showBrowserSettingsAction}
                <button
                  type="button"
                  class="pop-close"
                  onclick={() => {
                    browserPopoverOpen = false;
                    onOpenBrowserSettings?.();
                  }}
                >
                  자율 탐색 설정
                </button>
              {/if}
            </div>
          </div>
        {/if}

        <div class="bp-local-box" class:active={browserMode === BrowserMode.ModeLocalPreview}>
          <div class="bp-local-head">
            <span class="bp-radio">{browserMode === BrowserMode.ModeLocalPreview ? '◉' : '○'}</span>
            <strong>로컬 프리뷰 (LOCAL)</strong>
          </div>
          <div class="bp-local-note">단일 승인 http://localhost|127.0.0.1:&lt;port&gt; 전용 (타 로컬 포트 차단)</div>
          <input
            type="text"
            class="bp-input mono"
            placeholder="http://localhost:5173"
            bind:value={localOriginDraft}
            disabled={browserActionBusy}
          />
          {#if recentLocalPreviews.length > 0}
            <div class="bp-recent-row">
              {#each recentLocalPreviews as origin (origin)}
                <button
                  type="button"
                  class="bp-recent-chip"
                  disabled={browserActionBusy}
                  onclick={() => {
                    localOriginDraft = origin;
                    probeResult = null;
                    browserActionErr = '';
                  }}
                >
                  {origin}
                </button>
              {/each}
            </div>
          {/if}
          <div class="bp-local-actions">
            <button
              type="button"
              class="pop-close"
              disabled={browserActionBusy || !localOriginDraft.trim()}
              onclick={runLocalProbe}
            >
              연결 테스트
            </button>
            <button
              type="button"
              class="bp-connect-btn"
              disabled={browserActionBusy || disabled || !browserAvail || !localOriginDraft.trim()}
              onclick={approveLocalPreview}
            >
              {browserActionBusy ? '연결 중...' : '승인 및 연결'}
            </button>
          </div>
          {#if probeResult && probeResult.reachable}
            <div class="bp-probe-ok">
              ✓ HTTP {probeResult.statusCode} · {probeResult.title || '응답 확인'} ({probeResult.durationMs}ms)
            </div>
          {/if}
        </div>
      </div>

      {#if browserActionErr}
        <div class="bp-err">{browserActionErr}</div>
      {/if}
    </div>
  {/if}

  {#if skillsPopoverOpen}
    <div class="telemetry-popover skills-popover mono" role="dialog" aria-label="전역 스킬 빠른 토글">
      <div class="pop-head">
        <span>활성 스킬 ({enabledSkillCount})</span>
        <div class="pop-head-actions">
          <button
            type="button"
            class="pop-close"
            onclick={() => {
              skillsPopoverOpen = false;
              onOpenSkillsSettings?.();
            }}
          >
            관리
          </button>
          <button type="button" class="pop-close" onclick={() => (skillsPopoverOpen = false)}>닫기</button>
        </div>
      </div>
      {#if skills.length === 0}
        <div class="skills-empty">등록된 스킬이 없습니다. [관리]에서 추가하세요.</div>
      {:else}
        <ul class="skills-pop-list">
          {#each skills as sk (sk.name)}
            <li>
              <label class="skill-pop-row" class:disabled={!sk.valid}>
                <input
                  type="checkbox"
                  checked={sk.enabled}
                  disabled={!sk.valid || disabled}
                  onchange={(ev) => onToggleSkill?.(sk.name, (ev.currentTarget as HTMLInputElement).checked)}
                />
                <span class="skill-pop-name" title={sk.description || sk.validationError}>{sk.name}</span>
                {#if sk.hasScripts}
                  <span class="skill-ro-tag">RO</span>
                {/if}
              </label>
            </li>
          {/each}
        </ul>
      {/if}
    </div>
  {/if}

  {#if scalePopoverOpen}
    <div class="telemetry-popover scale-popover mono" role="dialog" aria-label="본문 텍스트 크기 배율">
      <div class="pop-head">
        <span>본문 크기 ({contentScalePct}%)</span>
        <div class="pop-head-actions">
          <button
            type="button"
            class="pop-close"
            disabled={contentScalePct === 100}
            onclick={() => onChangeContentScale?.(100)}
          >
            100%
          </button>
          <button type="button" class="pop-close" onclick={() => (scalePopoverOpen = false)}>닫기</button>
        </div>
      </div>
      <div class="scale-controls">
        <button
          type="button"
          class="scale-step-btn"
          disabled={contentScalePct <= 50}
          onclick={() => onChangeContentScale?.(clampScale(contentScalePct - 10))}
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
          oninput={(ev) => onChangeContentScale?.(clampScale(Number((ev.currentTarget as HTMLInputElement).value)))}
          aria-label="본문 텍스트 크기 배율 슬라이더"
        />
        <button
          type="button"
          class="scale-step-btn"
          disabled={contentScalePct >= 200}
          onclick={() => onChangeContentScale?.(clampScale(contentScalePct + 10))}
          aria-label="텍스트 배율 10% 확대"
        >
          +
        </button>
      </div>
      <div class="scale-hint">상단 바·드로어 헤더는 고정되며 대화·미리보기·입력창 텍스트만 비례 조절됩니다.</div>
    </div>
  {/if}
</section>

<style>
  .ctrl-telemetry {
    position: relative;
    z-index: 25;
    background: var(--bg-surface);
    border-bottom: 1px solid var(--border-hairline);
    user-select: none;
  }

  .controls-row {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 6px 8px;
  }

  .ctrl-field { display: flex; align-items: center; gap: 6px; min-width: 0; }
  .model-field { flex: 1; }
  .ctrl-prefix { font-size: 11px; font-weight: 600; color: var(--ink-secondary); flex-shrink: 0; }
  .ctrl-select {
    height: 30px; min-width: 0; padding: 0 6px;
    border: 1px solid var(--border-hairline); border-radius: var(--radius-xs);
    background: var(--bg-surface); color: var(--ink-primary); font-size: 12px;
  }
  .model-select {
    flex: 1;
    width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .model-identity {
    padding: 0 8px 7px; font-size: 11px; line-height: 1.45;
    color: var(--ink-secondary); overflow-wrap: anywhere; user-select: text;
  }
  .identity-toggle, .options-toggle, .scale-chip, .skills-chip {
    min-height: 28px; padding: 3px 7px; border: 1px solid var(--border-hairline);
    border-radius: var(--radius-xs); background: var(--bg-surface);
    color: var(--ink-secondary); font-size: 11.5px; white-space: nowrap;
  }
  .identity-toggle { padding: 3px 5px; flex-shrink: 0; }
  .options-toggle { font-weight: 600; }
  .telemetry-row {
    padding: 3px 8px 6px; display: flex; align-items: center;
    flex-wrap: wrap; gap: 4px 6px; background: var(--bg-canvas);
  }
  .row2-right { display: flex; align-items: center; justify-content: flex-end; gap: 6px; flex: 1; min-width: 0; }
  .option-summary {
    flex: 0 0 100%; min-width: 0; font-size: 11px; line-height: 1.45;
    color: var(--ink-secondary); overflow-wrap: anywhere;
  }
  .telemetry-btn {
    min-height: 28px; padding: 3px 4px; border: 0; background: transparent;
    color: var(--ink-secondary); font-size: 11.5px; white-space: nowrap;
  }
  .telemetry-btn:hover { color: var(--ink-primary); background: var(--bg-subtle); }
  .t-ctx.warn { color: var(--status-warn-ink); font-weight: 600; }
  .t-ctx.err { color: var(--status-err-ink); font-weight: 700; }
  .scale-chip.scale-custom, .skills-chip.skills-on, .skills-chip.browser-web,
  .search-select.search-on { border-color: var(--accent-primary); background: var(--accent-tint); color: var(--accent-primary); }
  .skills-chip.browser-local { border-color: var(--status-warn-ink); background: var(--status-warn-bg); color: var(--status-warn-ink); }
  .unconfigured-btn { min-height: 30px; padding: 4px 7px; border: 1px solid var(--border-hairline); color: var(--status-warn-ink); background: var(--status-warn-bg); font-size: 12px; }
  .options-panel {
    position: absolute; top: 100%; left: 8px; right: 8px; z-index: 38;
    padding: 10px; background: var(--bg-surface); border: 1px solid var(--border-strong);
    box-shadow: var(--shadow-elevated); max-height: 50vh; overflow-y: auto;
  }
  .options-grid { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: 8px; }
  .prompt-field { grid-column: 1 / -1; }
  .prompt-select, .reasoning-select, .search-select { flex: 1; width: 100%; }
  .skills-chip { white-space: normal; overflow-wrap: anywhere; }
  .ctrl-select:focus-visible, .identity-toggle:focus-visible, .options-toggle:focus-visible,
  .telemetry-btn:focus-visible, .scale-chip:focus-visible, .skills-chip:focus-visible {
    outline: 2px solid var(--accent-primary); outline-offset: 1px;
  }
  .ctx-gauge-track { height: 2px; width: 100%; background: var(--bg-subtle); }
  .ctx-gauge-fill { height: 100%; background: var(--accent-primary); transition: width 120ms linear; }
  .ctx-gauge-fill.warn { background: var(--status-warn-ink); }
  .ctx-gauge-fill.err { background: var(--status-err-ink); }

  .telemetry-popover {
    position: absolute;
    top: 100%;
    left: var(--space-3);
    right: var(--space-3);
    margin-top: 2px;
    z-index: 38;
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    padding: 8px 10px;
    font-size: 11px;
  }

  .pop-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding-bottom: 5px;
    margin-bottom: 6px;
    border-bottom: 1px solid var(--border-hairline);
    font-weight: 700;
    color: var(--ink-primary);
  }

  .pop-close {
    height: 20px;
    padding: 0 6px;
    font-size: 10px;
    background: var(--bg-canvas);
    border: 1px solid var(--border-hairline);
    color: var(--ink-secondary);
  }

  .pop-grid {
    display: grid;
    grid-template-columns: 1fr auto;
    row-gap: 4px;
    column-gap: 10px;
  }

  .pk {
    color: var(--ink-secondary);
  }

  .pv {
    color: var(--ink-primary);
    font-weight: 600;
    text-align: right;
  }

  .pop-head-actions {
    display: flex;
    gap: 4px;
  }

  .skills-empty {
    color: var(--ink-secondary);
    font-size: 11px;
    padding: 4px 0;
  }

  .skills-pop-list {
    margin: 0;
    padding: 0;
    list-style: none;
    max-height: 180px;
    overflow-y: auto;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  .skill-pop-row {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 11px;
    cursor: pointer;
    min-width: 0;
  }

  .skill-pop-row.disabled {
    opacity: 0.5;
  }

  .skill-pop-name {
    flex: 1;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .skill-ro-tag {
    padding: 0 4px;
    font-size: 9.5px;
    background: var(--status-warn-bg);
    color: var(--status-warn-ink);
    flex-shrink: 0;
  }

  .scale-controls {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .scale-controls input[type='range'] {
    flex: 1;
    min-width: 0;
    accent-color: var(--accent-primary);
  }

  .scale-step-btn {
    width: 24px;
    height: 22px;
    padding: 0;
    border: 1px solid var(--border-hairline);
    background: var(--bg-canvas);
    color: var(--ink-primary);
    font-weight: 700;
    font-size: 13px;
    flex-shrink: 0;
  }

  .scale-step-btn:hover:not(:disabled) {
    border-color: var(--accent-primary);
    color: var(--accent-primary);
  }

  .scale-hint {
    margin-top: 6px;
    font-size: 10px;
    color: var(--ink-secondary);
    line-height: 1.4;
  }

  .browser-popover {
    max-height: calc(100vh - 140px);
    overflow-y: auto;
  }

  .bp-warn {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
    margin-bottom: 6px;
    padding: 5px 7px;
    background: var(--status-warn-bg);
    border: 1px solid #f0d7a8;
    color: var(--status-warn-ink);
    font-size: 10.5px;
  }

  .bp-search-note {
    padding: 6px 7px;
    background: var(--status-warn-bg);
    border: 1px solid #f0d7a8;
    color: var(--status-warn-ink);
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  .bp-search-note-title {
    font-size: 10px;
    font-weight: 700;
    line-height: 1.35;
  }

  .bp-search-note-body {
    font-size: 9.5px;
    line-height: 1.4;
    word-break: break-word;
  }

  .bp-search-note-actions {
    display: flex;
    align-items: center;
    justify-content: flex-end;
    flex-wrap: wrap;
    gap: 4px;
  }

  .bp-modes {
    display: flex;
    flex-direction: column;
    gap: 5px;
  }

  .bp-mode-btn {
    width: 100%;
    padding: 6px 8px;
    text-align: left;
    border: 1px solid var(--border-hairline);
    background: var(--bg-canvas);
    display: flex;
    align-items: flex-start;
    gap: 7px;
    font-size: 11px;
    color: var(--ink-primary);
  }

  .bp-mode-btn.active {
    border-color: var(--accent-primary);
    background: var(--accent-tint);
  }

  .bp-radio {
    font-weight: 700;
    color: var(--accent-primary);
    flex-shrink: 0;
  }

  .bp-label {
    display: flex;
    flex-direction: column;
    gap: 1px;
    min-width: 0;
  }

  .bp-label small,
  .bp-local-note {
    font-size: 9.5px;
    color: var(--ink-secondary);
    line-height: 1.35;
    word-break: break-word;
  }

  .bp-local-box {
    padding: 6px 8px;
    border: 1px solid var(--border-hairline);
    background: var(--bg-canvas);
    display: flex;
    flex-direction: column;
    gap: 5px;
  }

  .bp-local-box.active {
    border-color: var(--status-warn-ink);
    background: var(--status-warn-bg);
  }

  .bp-local-head {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 11px;
    color: var(--ink-primary);
  }

  .bp-input {
    width: 100%;
    height: 24px;
    padding: 0 6px;
    font-size: 11px;
    border: 1px solid var(--border-hairline);
    background: var(--bg-surface);
    color: var(--ink-primary);
  }

  .bp-recent-row {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
  }

  .bp-recent-chip {
    padding: 1px 5px;
    font-size: 9.5px;
    border: 1px solid var(--border-hairline);
    background: var(--bg-surface);
    color: var(--ink-secondary);
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .bp-local-actions {
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: 5px;
  }

  .bp-connect-btn {
    height: 20px;
    padding: 0 8px;
    font-size: 10px;
    font-weight: 700;
    background: var(--accent-primary);
    border: 1px solid var(--accent-primary);
    color: var(--ink-on-accent);
  }

  .bp-probe-ok {
    font-size: 10px;
    color: var(--status-ro-ink);
    word-break: break-word;
  }

  .bp-err {
    margin-top: 6px;
    padding: 4px 6px;
    background: var(--status-err-bg);
    border: 1px solid #f5c2bf;
    color: var(--status-err-ink);
    font-size: 10px;
    word-break: break-word;
  }

  .ctrl-telemetry.is-wide {
    container-type: inline-size;
    background: var(--bg-canvas);
  }

  .wide-control-row {
    height: var(--controlbar-h, 36px);
    padding: 0 12px;
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: nowrap;
    min-width: 0;
    overflow: visible;
  }

  .wide-model-field {
    flex: 1.5 1 160px;
    min-width: 110px;
    max-width: 340px;
    gap: 4px;
  }

  .wide-prompt-field {
    flex: 1 1 120px;
    min-width: 82px;
    max-width: 220px;
    gap: 4px;
  }

  .wide-reasoning-field,
  .wide-search-field {
    flex: 0 1 auto;
    min-width: 0;
    gap: 4px;
  }

  .wide-control-row .ctrl-select {
    height: 24px;
    padding: 0 5px;
    font-size: 11.5px;
  }

  .wide-control-row .prompt-select {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .wide-control-row .reasoning-select {
    width: auto;
    min-width: 60px;
    max-width: 86px;
  }

  .wide-control-row .search-select {
    width: auto;
    min-width: 58px;
    max-width: 102px;
  }

  .wide-control-row .identity-toggle {
    min-height: 24px;
    height: 24px;
    padding: 0 5px;
    font-size: 11px;
  }

  .wide-control-row .wide-chip {
    min-height: 24px;
    height: 24px;
    padding: 0 7px;
    font-size: 11px;
    white-space: nowrap;
    overflow-wrap: normal;
    flex-shrink: 0;
  }

  .wide-control-row .wide-unconfigured {
    min-height: 24px;
    height: 24px;
    padding: 0 8px;
    font-size: 11px;
    white-space: nowrap;
  }

  .wide-ctx-btn {
    margin-left: auto;
    min-height: 24px;
    height: 24px;
    padding: 0 6px;
    font-size: 11px;
    border: 1px solid var(--border-hairline);
    border-radius: var(--radius-xs);
    background: var(--bg-surface);
    flex-shrink: 0;
  }

  .ctrl-telemetry.is-wide .telemetry-popover {
    left: auto;
    right: 12px;
    width: min(390px, calc(100% - 24px));
    z-index: 38;
    box-shadow: var(--shadow-elevated);
  }

  @container (max-width: 780px) {
    .wide-control-row {
      padding: 0 8px;
      gap: 4px;
    }

    .wide-control-row .ctrl-prefix {
      display: none;
    }

    .wide-model-field {
      flex: 1.3 1 90px;
      min-width: 84px;
    }

    .wide-prompt-field {
      flex: 1 1 70px;
      min-width: 64px;
    }

    .wide-control-row .reasoning-select {
      min-width: 52px;
      max-width: 68px;
    }

    .wide-control-row .search-select {
      min-width: 50px;
      max-width: 66px;
    }

    .wide-control-row .wide-chip {
      padding: 0 5px;
      font-size: 10.5px;
    }

    .wide-ctx-btn {
      padding: 0 5px;
      font-size: 10.5px;
    }
  }

  @container (max-width: 660px) {
    .wide-control-row {
      height: auto;
      min-height: var(--controlbar-h, 36px);
      padding: 4px 8px;
      flex-wrap: wrap;
      row-gap: 4px;
      column-gap: 5px;
    }
  }
</style>
