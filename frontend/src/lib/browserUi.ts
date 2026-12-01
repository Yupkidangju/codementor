export interface BrowserStatusLike {
  mode?: string;
  approvedOrigin?: string;
  captureEpoch?: number;
}

export interface CapturePreviewLike {
  captureId: string;
  url?: string;
  viewport?: string;
  mimeType?: string;
  dataUri?: string;
  width?: number;
  height?: number;
  expired: boolean;
}

export interface CapturePreviewStoreState {
  previews: Record<string, CapturePreviewLike>;
  loading: Record<string, boolean>;
}

export interface BrowserReadLike {
  mode?: string;
  consoleErrs?: number;
  networkErrs?: number;
  errorCode?: string;
}

export interface BrowserReadSummary {
  count: number;
  modeLabel: string;
  errCount: number;
  failedCount: number;
}

export function formatBrowserChipLabel(status: BrowserStatusLike | null | undefined): string {
  const mode = (status?.mode || '').trim();
  if (mode === 'external_web') {
    return 'WEB';
  }
  if (mode === 'local_preview') {
    const origin = (status?.approvedOrigin || '').trim();
    try {
      const parsed = new URL(origin);
      if (parsed.port) {
        return `:${parsed.port}`;
      }
      if (parsed.protocol === 'http:') return ':80';
      if (parsed.protocol === 'https:') return ':443';
    } catch {
      // Fallback below when origin cannot be parsed cleanly.
    }
    return 'LOCAL';
  }
  return 'OFF';
}

export function formatLocalPreviewPath(approvedOrigin: string, currentUrl: string): string {
  const base = (approvedOrigin || '').trim();
  const cur = (currentUrl || '').trim();
  if (!base || !cur) return '';
  try {
    const bu = new URL(base);
    const cu = new URL(cur);
    if (bu.origin.toLowerCase() !== cu.origin.toLowerCase()) {
      return '';
    }
    const rel = `${cu.pathname || '/'}${cu.search || ''}${cu.hash || ''}`;
    return rel === '/' ? '' : rel;
  } catch {
    return '';
  }
}

export function isValidLoopbackDraft(raw: string): boolean {
  const clean = (raw || '').trim();
  if (!clean) return false;
  try {
    const u = new URL(clean);
    if (u.protocol !== 'http:') return false;
    const host = u.hostname.toLowerCase();
    if (host !== 'localhost' && host !== '127.0.0.1') return false;
    if (!u.port) return false;
    if (u.pathname && u.pathname !== '/') return false;
    if (u.search || u.hash || u.username || u.password) return false;
    const portNum = Number(u.port);
    return Number.isInteger(portNum) && portNum >= 1 && portNum <= 65535;
  } catch {
    return false;
  }
}

export function summarizeBrowserReads(reads: BrowserReadLike[] | null | undefined): BrowserReadSummary {
  const list = reads ?? [];
  let hasExternal = false;
  let hasLocal = false;
  let errCount = 0;
  let failedCount = 0;
  for (const r of list) {
    if (r.mode === 'external_web') hasExternal = true;
    if (r.mode === 'local_preview') hasLocal = true;
    errCount += (r.consoleErrs || 0) + (r.networkErrs || 0);
    if (r.errorCode) failedCount += 1;
  }
  let modeLabel = 'off';
  if (hasLocal && hasExternal) modeLabel = 'web+local';
  else if (hasLocal) modeLabel = 'local_preview';
  else if (hasExternal) modeLabel = 'external_web';
  return {
    count: list.length,
    modeLabel,
    errCount,
    failedCount,
  };
}

export type CapturePreviewFetcher = (captureId: string) => Promise<CapturePreviewLike>;

export function shouldInvalidateCapturePreviews(
  prev: BrowserStatusLike | null | undefined,
  next: BrowserStatusLike | null | undefined
): boolean {
  if (!next) return false;
  if (!prev) {
    return (next.captureEpoch ?? 0) > 0;
  }
  if ((next.captureEpoch ?? 0) !== (prev.captureEpoch ?? 0)) return true;
  if ((next.mode || 'off') !== (prev.mode || 'off')) return true;
  if ((next.approvedOrigin || '') !== (prev.approvedOrigin || '')) return true;
  return false;
}

export function expireImageZoomPayload<
  T extends { kind: string; imageDataUri?: string; imageExpired?: boolean; captureId?: string },
>(visual: T | null, onlyCaptureId?: string): T | null {
  if (!visual || visual.kind !== 'image') return visual;
  if (onlyCaptureId && visual.captureId && visual.captureId !== onlyCaptureId) {
    return visual;
  }
  return {
    ...visual,
    imageDataUri: '',
    imageExpired: true,
  };
}

export function createCapturePreviewStore(
  fetcher: CapturePreviewFetcher,
  onChange?: (state: CapturePreviewStoreState) => void
) {
  let generation = 0;
  let destroyed = false;
  let reqSeq: Record<string, number> = {};
  let previews: Record<string, CapturePreviewLike> = {};
  let loading: Record<string, boolean> = {};

  function notify() {
    onChange?.({
      previews: { ...previews },
      loading: { ...loading },
    });
  }

  function invalidate() {
    generation += 1;
    reqSeq = {};
    previews = {};
    loading = {};
    notify();
  }

  function dispose() {
    destroyed = true;
    generation += 1;
    reqSeq = {};
    previews = {};
    loading = {};
  }

  function request(rawCaptureId: string, forceRevalidate = false): Promise<void> {
    const capID = (rawCaptureId || '').trim();
    if (!capID || destroyed) return Promise.resolve();
    if (loading[capID] && !forceRevalidate) return Promise.resolve();

    const existing = previews[capID];
    if (existing) {
      if (!forceRevalidate) return Promise.resolve();
      if (existing.expired) return Promise.resolve();
    }

    const myGen = generation;
    const mySeq = (reqSeq[capID] || 0) + 1;
    reqSeq[capID] = mySeq;

    if (!existing) {
      loading = { ...loading, [capID]: true };
      notify();
    }

    return fetcher(capID)
      .then((res) => {
        if (destroyed || myGen !== generation || reqSeq[capID] !== mySeq) return;
        const normalized: CapturePreviewLike =
          res && !res.expired && res.dataUri
            ? res
            : { captureId: capID, expired: true, dataUri: '' };
        previews = { ...previews, [capID]: normalized };
      })
      .catch(() => {
        if (destroyed || myGen !== generation || reqSeq[capID] !== mySeq) return;
        previews = {
          ...previews,
          [capID]: { captureId: capID, expired: true, dataUri: '' },
        };
      })
      .finally(() => {
        if (destroyed || myGen !== generation || reqSeq[capID] !== mySeq) return;
        if (loading[capID]) {
          const nextLoading = { ...loading };
          delete nextLoading[capID];
          loading = nextLoading;
        }
        notify();
      });
  }

  return {
    invalidate,
    dispose,
    request,
    getState: (): CapturePreviewStoreState => ({
      previews: { ...previews },
      loading: { ...loading },
    }),
  };
}

export interface ExternalWebNotice {
  shortSubtitle: string;
  showSearchNotice: boolean;
  noticeTitle: string;
  noticeBody: string;
  showBrowserSettingsAction: boolean;
}

export function describeExternalWebNotice(input: {
  activeSearchEngine?: string;
  allowArbitraryPublicHttps?: boolean;
}): ExternalWebNotice {
  const hasSearch = (input.activeSearchEngine || '').trim() !== '';
  const allowArbitrary = Boolean(input.allowArbitraryPublicHttps);
  return {
    shortSubtitle: allowArbitrary
      ? '웹페이지 열람 전용(검색 아님) · 임의 공인 HTTPS 허용 (사설 IP·HTTP 차단)'
      : '웹페이지 열람 전용(검색 아님) · 직접 입력 URL · 금턴 SEARCH 결과만 허용',
    showSearchNotice: !hasSearch,
    noticeTitle: '브라우저는 웹페이지 열람 전용입니다 (키워드 검색 아님)',
    noticeBody: allowArbitrary
      ? '임의 공인 HTTPS 페이지 열람은 허용되어 있으나, 키워드 웹 검색은 상단 SEARCH 활성화가 필요합니다.'
      : '현재 SEARCH가 OFF입니다. 키워드 웹 검색은 상단 SEARCH에서 검색엔진을 켜거나, 채팅에 https:// URL을 직접 입력해 주세요.',
    showBrowserSettingsAction: !allowArbitrary,
  };
}
