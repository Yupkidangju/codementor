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
  import type { SearchCapabilities } from '../../bindings/codementor/internal/search/models.js';
  import type { SecretStatus, SlotStatus } from '../../bindings/codementor/internal/secret/models.js';
  import type { SkillMeta } from '../../bindings/codementor/internal/skills/models.js';
  import {
    REASONING_LEVEL_OPTIONS,
    calcCacheHitRatePct,
    calcContextOccupancyPct,
    formatTokenCount,
  } from '../lib/tokens.js';

  interface Props {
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
    contentScalePct?: number;
    disabled: boolean;
    onSelectModel: (provider: ProviderID, modelId: string) => void;
    onSelectReasoning: (level: ReasoningLevel) => void;
    onSelectPromptProfile?: (profileId: string) => void;
    onSelectSearchEngine?: (engineId: string) => void;
    onToggleSkill?: (name: string, enabled: boolean) => void;
    onChangeContentScale?: (pct: number) => void;
    onOpenSkillsSettings?: () => void;
    onOpenSettings: () => void;
  }

  let {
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
    contentScalePct = 100,
    disabled,
    onSelectModel,
    onSelectReasoning,
    onSelectPromptProfile,
    onSelectSearchEngine,
    onToggleSkill,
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

  let detailsOpen = $state(false);
  let skillsPopoverOpen = $state(false);
  let scalePopoverOpen = $state(false);
  let enabledSkillCount = $derived(skills.filter((s) => s.enabled && s.valid).length);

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
  let activeSearchDisplayName = $derived.by(() => {
    if (!activeSearchEngine) return 'OFF';
    return searchCaps.find((c) => c.engineId === activeSearchEngine)?.displayName || activeSearchEngine;
  });

  function handleModelChange(ev: Event) {
    const val = (ev.currentTarget as HTMLSelectElement).value;
    const idx = val.indexOf(':');
    if (idx <= 0) return;
    const prov = val.slice(0, idx) as ProviderID;
    const mid = val.slice(idx + 1);
    onSelectModel(prov, mid);
  }
</script>

<section class="ctrl-telemetry" aria-label="모델 제어 및 세션 토큰 현황">
  <div class="controls-row">
    <div class="ctrl-field model-field">
      <span class="ctrl-prefix mono">MODEL</span>
      {#if modelGroups.length === 0}
        <button type="button" class="unconfigured-btn mono" onclick={onOpenSettings}>
          모델 미설정 · Settings 열기
        </button>
      {:else}
        <select
          class="ctrl-select model-select mono"
          aria-label="대화 모델 선택"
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

    <div class="ctrl-field prompt-field">
      <span class="ctrl-prefix mono">PROMPT</span>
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
      <span class="ctrl-prefix mono">THINK</span>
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
  </div>

  <div class="telemetry-row">
    <div class="row2-left">
      <div class="ctrl-field search-field">
        <span class="ctrl-prefix mono">SEARCH</span>
        <select
          class="ctrl-select search-select mono"
          class:search-on={activeSearchEngine !== ''}
          aria-label="웹 검색엔진 즉시 전환"
          {disabled}
          value={activeSearchEngine}
          title={configuredSearchEngines.length === 0
            ? 'Settings > 검색 탭에서 무료 검색엔진 API 키를 등록하세요'
            : '웹 검색엔진 전환 시 새 세션을 열지 않고 다음 턴 스키마/하네스에 즉시 반영됨'}
          onchange={(ev) => onSelectSearchEngine?.((ev.currentTarget as HTMLSelectElement).value)}
        >
          <option value="">OFF</option>
          {#each configuredSearchEngines as eng (eng.engineId)}
            <option value={eng.engineId}>{eng.displayName}</option>
          {/each}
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
            detailsOpen = false;
            scalePopoverOpen = false;
          }
        }}
        title="활성 전역 스킬 빠르게 켜고 끄기 (다음 턴 Layer 6 즉시 반영)"
      >
        SKILLS {enabledSkillCount}▾
      </button>
    </div>

    <div class="row2-right">
      <button
        type="button"
        class="telemetry-btn mono"
        aria-expanded={detailsOpen}
        onclick={() => {
          detailsOpen = !detailsOpen;
          if (detailsOpen) {
            skillsPopoverOpen = false;
            scalePopoverOpen = false;
          }
        }}
        title="클릭하여 세션 토큰·캐시·웹 검색 상세 내역 보기"
      >
        <span class="t-ctx" class:warn={ctxPct >= 75 && ctxPct < 90} class:err={ctxPct >= 90}>
          CTX {ctxPct}%
        </span>
        <span class="t-sep t-sep-io" aria-hidden="true">│</span>
        <span class="t-io">
          IN {formatTokenCount(inToks)}
        </span>
        <span class="t-sep" aria-hidden="true">│</span>
        <span class="t-cache" class:hit={cacheRead > 0}>
          CACHE {hitPct}%
        </span>
      </button>

      <button
        type="button"
        class="scale-chip mono"
        class:scale-custom={contentScalePct !== 100}
        aria-expanded={scalePopoverOpen}
        onclick={() => {
          scalePopoverOpen = !scalePopoverOpen;
          if (scalePopoverOpen) {
            detailsOpen = false;
            skillsPopoverOpen = false;
          }
        }}
        title="본문 텍스트 크기 배율 (50% ~ 200%, 단축키 Ctrl + = / - / 0)"
      >
        {contentScalePct}%
      </button>
    </div>
  </div>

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
        <span>SESSION TELEMETRY</span>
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
      </div>
    </div>
  {/if}

  {#if skillsPopoverOpen}
    <div class="telemetry-popover skills-popover mono" role="dialog" aria-label="전역 스킬 빠른 토글">
      <div class="pop-head">
        <span>ACTIVE SKILLS ({enabledSkillCount})</span>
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
        <span>CONTENT SCALE ({contentScalePct}%)</span>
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
    background: var(--bg-surface);
    border-bottom: 1px solid var(--border-hairline);
    user-select: none;
  }

  .controls-row {
    height: 30px;
    padding: 0 var(--space-3);
    display: flex;
    align-items: center;
    gap: 6px;
    border-bottom: 1px solid var(--border-hairline);
  }

  .ctrl-field {
    display: flex;
    align-items: center;
    gap: 4px;
    min-width: 0;
  }

  .model-field {
    flex: 1;
  }

  .prompt-field,
  .reasoning-field {
    flex-shrink: 0;
  }

  .ctrl-prefix {
    font-size: 9.5px;
    font-weight: 700;
    color: var(--ink-muted);
    letter-spacing: 0.03em;
    flex-shrink: 0;
  }

  .ctrl-select {
    height: 22px;
    padding: 0 4px;
    border: 1px solid var(--border-hairline);
    border-radius: var(--radius-xs);
    background: var(--bg-canvas);
    font-size: 11px;
    color: var(--ink-primary);
    min-width: 0;
  }

  .ctrl-select:focus {
    outline: none;
    border-color: var(--accent-primary);
  }

  .model-select {
    width: 100%;
    text-overflow: ellipsis;
  }

  .prompt-select {
    width: 78px;
    text-overflow: ellipsis;
  }

  .reasoning-select {
    width: 66px;
  }

  .telemetry-row {
    height: 26px;
    padding: 0 var(--space-3);
    background: var(--bg-canvas);
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
  }

  .row2-left {
    display: flex;
    align-items: center;
    gap: 5px;
    flex-shrink: 0;
    min-width: 0;
  }

  .search-field {
    flex-shrink: 0;
  }

  .search-select {
    width: 68px;
    text-overflow: ellipsis;
  }

  .skills-chip {
    height: 22px;
    padding: 0 5px;
    border: 1px solid var(--border-hairline);
    border-radius: var(--radius-xs);
    background: var(--bg-surface);
    font-size: 10px;
    font-weight: 700;
    color: var(--ink-secondary);
    white-space: nowrap;
    flex-shrink: 0;
  }

  .skills-chip.skills-on {
    border-color: var(--accent-primary);
    background: var(--accent-tint);
    color: var(--accent-primary);
  }

  @media (max-width: 390px) {
    .t-io,
    .t-sep-io {
      display: none;
    }
  }

  .row2-right {
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: 4px;
    flex: 1;
    min-width: 0;
  }

  .scale-chip {
    height: 20px;
    padding: 0 5px;
    border: 1px solid var(--border-hairline);
    border-radius: var(--radius-xs);
    background: var(--bg-surface);
    font-size: 10px;
    font-weight: 700;
    color: var(--ink-secondary);
    white-space: nowrap;
    flex-shrink: 0;
  }

  .scale-chip:hover {
    border-color: var(--border-strong);
    color: var(--ink-primary);
  }

  .scale-chip.scale-custom {
    border-color: var(--accent-primary);
    background: var(--accent-tint);
    color: var(--accent-primary);
  }

  .search-select.search-on {
    border-color: var(--accent-primary);
    background: var(--accent-tint);
    color: var(--accent-primary);
    font-weight: 700;
  }

  .unconfigured-btn {
    height: 22px;
    padding: 0 7px;
    border: 1px solid #f3d4a5;
    background: var(--status-warn-bg);
    color: var(--status-warn-ink);
    font-size: 10.5px;
    font-weight: 600;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .telemetry-btn {
    flex: 1;
    min-width: 0;
    height: 24px;
    padding: 0 2px;
    border: 0;
    border-radius: 0;
    background: transparent;
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: 5px;
    font-size: 10.5px;
    color: var(--ink-secondary);
    text-align: right;
  }

  .telemetry-btn:hover {
    background: var(--bg-subtle);
    color: var(--ink-primary);
  }

  .t-ctx,
  .t-io {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .t-ctx.warn {
    color: var(--status-warn-ink);
    font-weight: 600;
  }

  .t-ctx.err {
    color: var(--status-err-ink);
    font-weight: 700;
  }

  .t-sep {
    color: var(--border-strong);
    flex-shrink: 0;
  }

  .t-cache {
    flex-shrink: 0;
    padding: 0 4px;
    font-size: 10px;
    border-radius: var(--radius-xs);
  }

  .t-cache.hit {
    background: var(--status-ro-bg);
    color: var(--status-ro-ink);
    font-weight: 700;
  }

  .ctx-gauge-track {
    height: 2px;
    width: 100%;
    background: var(--bg-subtle);
  }

  .ctx-gauge-fill {
    height: 100%;
    background: var(--accent-primary);
    transition: width 120ms linear;
  }

  .ctx-gauge-fill.warn {
    background: var(--status-warn-ink);
  }

  .ctx-gauge-fill.err {
    background: var(--status-err-ink);
  }

  .telemetry-popover {
    position: absolute;
    top: 100%;
    left: var(--space-3);
    right: var(--space-3);
    margin-top: 2px;
    z-index: 20;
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
</style>
