import assert from 'node:assert/strict';

const {
  formatBrowserChipLabel,
  formatLocalPreviewPath,
  isValidLoopbackDraft,
  summarizeBrowserReads,
  shouldInvalidateCapturePreviews,
  expireImageZoomPayload,
  createCapturePreviewStore,
  describeExternalWebNotice,
} = await import('../src/lib/browserUi.ts');

assert.equal(formatBrowserChipLabel(null), 'OFF');
assert.equal(formatBrowserChipLabel({ mode: 'off' }), 'OFF');
assert.equal(formatBrowserChipLabel({ mode: 'external_web' }), 'WEB');
assert.equal(
  formatBrowserChipLabel({ mode: 'local_preview', approvedOrigin: 'http://localhost:5173' }),
  ':5173'
);
assert.equal(
  formatBrowserChipLabel({ mode: 'local_preview', approvedOrigin: 'http://127.0.0.1:8080' }),
  ':8080'
);
assert.equal(formatBrowserChipLabel({ mode: 'local_preview', approvedOrigin: '' }), 'LOCAL');

assert.equal(
  formatLocalPreviewPath('http://localhost:5173', 'http://localhost:5173/dashboard?tab=metrics#top'),
  '/dashboard?tab=metrics#top'
);
assert.equal(formatLocalPreviewPath('http://localhost:5173', 'http://localhost:5173/'), '');
assert.equal(formatLocalPreviewPath('http://localhost:5173', 'https://example.com/bad'), '');

assert.equal(isValidLoopbackDraft('http://localhost:5173'), true);
assert.equal(isValidLoopbackDraft('http://127.0.0.1:3000/'), true);
assert.equal(isValidLoopbackDraft('https://localhost:5173'), false);
assert.equal(isValidLoopbackDraft('http://localhost:5173/app'), false);
assert.equal(isValidLoopbackDraft('http://example.com:8080'), false);
assert.equal(isValidLoopbackDraft('http://169.254.169.254:80'), false);

const summary = summarizeBrowserReads([
  { mode: 'local_preview', consoleErrs: 1, networkErrs: 2 },
  { mode: 'local_preview', consoleErrs: 0, networkErrs: 1, errorCode: 'ERR_BROWSER_WRITE_BLOCKED' },
]);
assert.equal(summary.count, 2);
assert.equal(summary.modeLabel, 'local_preview');
assert.equal(summary.errCount, 4);
assert.equal(summary.failedCount, 1);

const extSummary = summarizeBrowserReads([{ mode: 'external_web', consoleErrs: 0, networkErrs: 0 }]);
assert.equal(extSummary.modeLabel, 'external_web');
assert.equal(extSummary.errCount, 0);

// IMP-F021: capture invalidation policy checks
assert.equal(
  shouldInvalidateCapturePreviews(
    { mode: 'local_preview', approvedOrigin: 'http://localhost:5173', captureEpoch: 1 },
    { mode: 'local_preview', approvedOrigin: 'http://localhost:5173', captureEpoch: 1 }
  ),
  false
);
assert.equal(
  shouldInvalidateCapturePreviews(
    { mode: 'local_preview', approvedOrigin: 'http://localhost:5173', captureEpoch: 1 },
    { mode: 'off', approvedOrigin: '', captureEpoch: 2 }
  ),
  true
);
assert.equal(
  shouldInvalidateCapturePreviews(
    { mode: 'local_preview', approvedOrigin: 'http://localhost:5173', captureEpoch: 1 },
    { mode: 'external_web', approvedOrigin: '', captureEpoch: 2 }
  ),
  true
);
assert.equal(
  shouldInvalidateCapturePreviews(
    { mode: 'local_preview', approvedOrigin: 'http://localhost:5173', captureEpoch: 1 },
    { mode: 'local_preview', approvedOrigin: 'http://localhost:5173', captureEpoch: 2 }
  ),
  true
);

// IMP-F021: zoom modal payload expiry leaves non-image visuals intact
const liveImgZoom = {
  kind: 'image',
  code: '',
  imageDataUri: 'data:image/png;base64,AAAA',
  imageMimeType: 'image/png',
  captureId: 'cap_1',
  imageExpired: false,
  title: 'cap',
};
const expiredZoom = expireImageZoomPayload(liveImgZoom);
assert.equal(expiredZoom?.imageExpired, true);
assert.equal(expiredZoom?.imageDataUri, '');
assert.equal(expireImageZoomPayload(liveImgZoom, 'cap_other')?.imageExpired, false);
assert.equal(expireImageZoomPayload(liveImgZoom, 'cap_1')?.imageExpired, true);
const chartZoom = { kind: 'chart', code: 'type: bar' };
assert.deepEqual(expireImageZoomPayload(chartZoom), chartZoom);

// IMP-F021: in-flight GetCapturePreview resolves AFTER invalidate() must NOT restore thumbnail
{
  let resolveSlow;
  let callCount = 0;
  const store = createCapturePreviewStore((id) => {
    callCount += 1;
    if (callCount === 1) {
      return new Promise((resolve) => {
        resolveSlow = resolve;
      });
    }
    return Promise.resolve({ captureId: id, expired: true, dataUri: '' });
  });

  const p1 = store.request('cap_live');
  assert.equal(store.getState().loading.cap_live, true);
  store.invalidate();
  assert.equal(Object.keys(store.getState().previews).length, 0);
  assert.equal(Object.keys(store.getState().loading).length, 0);

  resolveSlow({
    captureId: 'cap_live',
    expired: false,
    dataUri: 'data:image/png;base64,STALE_SHOULD_DROP',
  });
  await p1;
  assert.equal(store.getState().previews.cap_live, undefined);

  await store.request('cap_live');
  assert.equal(store.getState().previews.cap_live?.expired, true);
  assert.equal(store.getState().previews.cap_live?.dataUri, '');
}

// IMP-F021: ring-buffer eviction forceRevalidate supersedes stale fetch & expires evicted ID only
{
  let ringRev = 1;
  const store = createCapturePreviewStore((id) => {
    if (id === 'cap_old' && ringRev >= 2) {
      return Promise.resolve({ captureId: id, expired: true, dataUri: '' });
    }
    return Promise.resolve({
      captureId: id,
      expired: false,
      dataUri: `data:image/png;base64,LIVE_${id}`,
    });
  });

  await store.request('cap_old');
  await store.request('cap_new');
  assert.equal(store.getState().previews.cap_old?.expired, false);

  ringRev = 2;
  await store.request('cap_old', true);
  await store.request('cap_new', true);
  assert.equal(store.getState().previews.cap_old?.expired, true);
  assert.equal(store.getState().previews.cap_old?.dataUri, '');
  assert.equal(store.getState().previews.cap_new?.expired, false);
  assert.equal(store.getState().previews.cap_new?.dataUri, 'data:image/png;base64,LIVE_cap_new');
}

// Browser Mode A role clarification & SEARCH OFF notice across all 4 flag combinations
{
  const offStrict = describeExternalWebNotice({
    activeSearchEngine: '',
    allowArbitraryPublicHttps: false,
  });
  assert.equal(offStrict.showSearchNotice, true);
  assert.equal(offStrict.showBrowserSettingsAction, true);
  assert.equal(offStrict.noticeTitle, '브라우저는 웹페이지 열람 전용입니다 (키워드 검색 아님)');
  assert.ok(offStrict.shortSubtitle.includes('웹페이지 열람 전용(검색 아님)'));
  assert.ok(offStrict.shortSubtitle.includes('직접 입력 URL'));
  assert.ok(offStrict.noticeBody.includes('현재 SEARCH가 OFF입니다'));

  const offArbitrary = describeExternalWebNotice({
    activeSearchEngine: '   ',
    allowArbitraryPublicHttps: true,
  });
  assert.equal(offArbitrary.showSearchNotice, true);
  assert.equal(offArbitrary.showBrowserSettingsAction, false);
  assert.equal(offArbitrary.noticeTitle, '브라우저는 웹페이지 열람 전용입니다 (키워드 검색 아님)');
  assert.ok(offArbitrary.shortSubtitle.includes('임의 공인 HTTPS 허용'));
  assert.ok(offArbitrary.noticeBody.includes('상단 SEARCH 활성화가 필요합니다'));

  const onStrict = describeExternalWebNotice({
    activeSearchEngine: 'tavily',
    allowArbitraryPublicHttps: false,
  });
  assert.equal(onStrict.showSearchNotice, false);
  assert.equal(onStrict.showBrowserSettingsAction, true);
  assert.ok(onStrict.shortSubtitle.includes('직접 입력 URL'));

  const onArbitrary = describeExternalWebNotice({
    activeSearchEngine: 'tavily',
    allowArbitraryPublicHttps: true,
  });
  assert.equal(onArbitrary.showSearchNotice, false);
  assert.equal(onArbitrary.showBrowserSettingsAction, false);
  assert.ok(onArbitrary.shortSubtitle.includes('임의 공인 HTTPS 허용'));
}

console.log('browserUi assertions passed.');
