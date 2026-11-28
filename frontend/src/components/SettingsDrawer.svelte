<script lang="ts">
  import { untrack } from 'svelte';
  import {
    ProviderID,
    ReasoningLevel,
    type AppConfig,
    type ModelCache,
    type ModelSpec,
    type ModelUserOverride,
  } from '../../bindings/codementor/internal/session/models.js';
  import type { SecretStatus } from '../../bindings/codementor/internal/secret/models.js';
  import { bridge, extractErrorMessage } from '../lib/bridge.js';
  import { REASONING_LEVEL_OPTIONS, formatTokenCount } from '../lib/tokens.js';

  interface Props {
    open: boolean;
    config: AppConfig;
    modelCache: ModelCache;
    secretStatuses: SecretStatus[];
    vaultCorruptError: string;
    onConfigUpdated: (cfg: AppConfig) => void;
    onCacheUpdated: (cache: ModelCache) => void;
    onStatusesUpdated: (statuses: SecretStatus[]) => void;
    onVaultCleared: () => void;
    onClose: () => void;
  }

  let {
    open,
    config,
    modelCache,
    secretStatuses,
    vaultCorruptError,
    onConfigUpdated,
    onCacheUpdated,
    onStatusesUpdated,
    onVaultCleared,
    onClose,
  }: Props = $props();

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

  // Media settings
  let maxUploadMiB = $state(200);
  let inlineThresholdMiB = $state(15);
  let enableNativeOffice = $state(false);
  let autoDeleteRemote = $state(false);

  let busy = $state(false);
  let infoMsg = $state('');
  let errMsg = $state('');

  // Sync local form fields ONLY when drawer transitions from closed -> open.
  // Keeping selectedModelID/selectedSpec/modelCache untracked prevents user dropdown selections
  // from reverting back to config.activeModelKey or models[0].
  let wasOpen = false;
  $effect(() => {
    if (open && !wasOpen) {
      wasOpen = true;
      untrack(() => {
        const initialProv = config.activeProvider || ProviderID.ProviderGemini;
        selectedProvider = initialProv;
        defaultReasoning = config.activeReasoningLevel || ReasoningLevel.ReasoningDefault;
        syncProviderFields(initialProv);
        maxUploadMiB = config.media.maxUploadMiB;
        inlineThresholdMiB = config.media.inlineThresholdMiB;
        enableNativeOffice = config.media.enableGeminiNativeOffice;
        autoDeleteRemote = config.media.autoDeleteRemoteOnSessionClose;
        errMsg = '';
        infoMsg = '';
      });
    } else if (!open && wasOpen) {
      wasOpen = false;
    }
  });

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

  function switchProvider(p: ProviderID) {
    selectedProvider = p;
    rawKeyInput = '';
    errMsg = '';
    infoMsg = '';
    syncProviderFields(p);
  }

  async function saveKeyAndFetch() {
    if (!rawKeyInput.trim() || busy) return;
    busy = true;
    errMsg = '';
    infoMsg = '';
    const keyToSubmit = rawKeyInput;
    // Immediately wipe input state in WebView memory before awaiting IPC.
    rawKeyInput = '';
    try {
      await bridge.config.SetProviderAPIKey(selectedProvider, keyToSubmit, baseURLInput);
      const [statuses, updatedCfg] = await Promise.all([
        bridge.config.GetSecretStatuses(),
        bridge.config.GetConfig(),
      ]);
      onStatusesUpdated(statuses ?? []);
      onConfigUpdated(updatedCfg);
      infoMsg = 'DPAPI 암호화 저장 완료. 모델 목록을 불러오는 중...';
      await fetchModelsInternal();
    } catch (err) {
      errMsg = extractErrorMessage(err);
    } finally {
      busy = false;
    }
  }

  async function deleteKey() {
    if (busy) return;
    busy = true;
    errMsg = '';
    infoMsg = '';
    try {
      await bridge.config.DeleteProviderAPIKey(selectedProvider);
      const statuses = await bridge.config.GetSecretStatuses();
      onStatusesUpdated(statuses ?? []);
      infoMsg = '저장된 키를 삭제했습니다.';
    } catch (err) {
      errMsg = extractErrorMessage(err);
    } finally {
      busy = false;
    }
  }

  async function fetchModels() {
    if (busy) return;
    busy = true;
    errMsg = '';
    infoMsg = '';
    try {
      // Save endpoint change first if modified.
      await bridge.config.SavePreferences({
        window: config.window,
        media: config.media,
        endpoints: {
          ...config.endpoints,
          [selectedProvider]: baseURLInput,
        },
      });
      await fetchModelsInternal();
    } catch (err) {
      errMsg = extractErrorMessage(err);
    } finally {
      busy = false;
    }
  }

  async function fetchModelsInternal() {
    const models = (await bridge.config.FetchModels(selectedProvider)) ?? [];
    const latestCache = await bridge.config.GetModelCache();
    onCacheUpdated(latestCache);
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
        window: config.window,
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
      });
      onConfigUpdated(updatedCfg);
      infoMsg = '환경설정을 저장했습니다.';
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
      const statuses = await bridge.config.GetSecretStatuses();
      onStatusesUpdated(statuses ?? []);
      onVaultCleared();
      infoMsg = `손상된 Vault를 백업(${backup}) 후 초기화했습니다.`;
    } catch (err) {
      errMsg = extractErrorMessage(err);
    } finally {
      busy = false;
    }
  }
</script>

{#if open}
  <button type="button" class="drawer-backdrop" aria-label="Settings 드로어 닫기" onclick={onClose}></button>
  <aside class="drawer" aria-label="API 및 모델 설정" data-drawer="settings">
    <header class="drawer-head">
      <div class="head-title">
        <span class="title-main">Settings</span>
        <span class="sec-chip mono">DPAPI PROTECTED</span>
      </div>
      <button type="button" class="sm-btn" onclick={onClose}>닫기</button>
    </header>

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
              bind:value={selectedModelID}
              onchange={() =>
                syncOverrideFromModel(currentModels.find((m) => m.id === selectedModelID) ?? null)}
            >
              {#each currentModels as m (m.id)}
                <option value={m.id}>{m.displayName} ({m.id})</option>
              {/each}
            </select>
          </label>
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
          <span>멀티모달 & 미디어 정책</span>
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
    width: min(370px, 88vw);
    z-index: 50;
    background: var(--bg-surface);
    border-left: 1px solid var(--border-strong);
    display: flex;
    flex-direction: column;
  }

  .drawer-head {
    height: 44px;
    padding: 0 var(--space-3);
    border-bottom: 1px solid var(--border-hairline);
    display: flex;
    align-items: center;
    justify-content: space-between;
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

  .settings-scroll {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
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
  }

  .card-head {
    display: flex;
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
  select {
    height: 28px;
    padding: 0 8px;
    border: 1px solid var(--border-hairline);
    background: var(--bg-surface);
    font-size: 11.5px;
    min-width: 0;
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
</style>
