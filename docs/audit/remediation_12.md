# 12차 감사(`audit_report_12.md`) 시정 조치 및 회귀 검증 기록

- **작성 일시**: 2026-12-01 (KST)
- **대상 감사 보고서**: [`docs/audit/audit_report_12.md`](file:///d:/go/CodeMentor/docs/audit/audit_report_12.md) (`v0.8.0`)
- **검증 빌드 기준**: `CodeMentor v0.8.0` ([`bin/CodeMentor.exe`](file:///d:/go/CodeMentor/bin/CodeMentor.exe), `24,133,120 bytes (23.02 MiB)`, SHA-256 `92B90BE2F17D81D16FC0EB27ADD7F1EC61282C2691C49BAB1EAFAABE410D9305`)
- **유지된 선행 회귀 기준**: 11차([`remediation_11.md`](file:///d:/go/CodeMentor/docs/audit/remediation_11.md)), 10차([`remediation_10.md`](file:///d:/go/CodeMentor/docs/audit/remediation_10.md)), 9차([`remediation_9.md`](file:///d:/go/CodeMentor/docs/audit/remediation_9.md))

---

## 1. 감사 지적 항목별 시정 내역 (`DBG-F023`, `IMP-F021`, `SEC-F016`, `XPF-F006`)

| ID | 심각도 | 원인 요약 | 시정 내용 및 수정 파일 |
| --- | --- | --- | --- |
| `DBG-F023` | Major | `Network.responseReceived`가 `<iframe>` 등 서브프레임의 `Document` 응답까지 `lastDocStatus`에 덮어써 정상 `200` 페이지의 `iframe 404`가 `404`로, `404` 페이지의 `iframe 200`이 `200`으로 오인됨 | **백엔드([`internal/browser/console.go`](file:///d:/go/CodeMentor/internal/browser/console.go), [`internal/browser/manager.go`](file:///d:/go/CodeMentor/internal/browser/manager.go))**: `docResponseEntry`, `pendingReqInfo` (`FrameID`, `LoaderID`), `setMainFrameID`, `getMainFrameID`, `setNavigationTarget`, `hasDocResponseForLocked`, `recomputeMainDocStatusLocked` 추가. `enableCDPGuards` 이후 `Page.getFrameTree`(및 `Open` 내 지연 fallback), `Page.navigate`의 `LoaderID` 추적, `Page.frameNavigated`(서브프레임 `parentId != ""` 및 `about:blank` 무시)를 통해 최상위 프레임/로더의 `Document` 응답만 `lastDocStatus`에 반영하고 서브프레임 `>= 400` 오류는 `networkEvents`와 `networkErrCount`에 유지.<br>**문서**: [`spec.md`](file:///d:/go/CodeMentor/spec.md)(§17.7, §18 `RISK-13`), [`DESIGN_DECISIONS.md`](file:///d:/go/CodeMentor/DESIGN_DECISIONS.md)(`ADR-019` 4항). |
| `IMP-F021` | Major | 브라우저 연결 해제 또는 모드 전환 후에도 이미 펼쳐진 트레이스 카드의 `capturePreviews` 썸네일·저장 버튼과 열린 `VisualZoomModal` 이미지가 남아 있거나 늦은 비동기 `GetCapturePreview` 응답이 만료 화면을 복원할 수 있음 | **백엔드([`internal/browser/types.go`](file:///d:/go/CodeMentor/internal/browser/types.go), [`internal/browser/capture.go`](file:///d:/go/CodeMentor/internal/browser/capture.go), [`internal/browser/manager.go`](file:///d:/go/CodeMentor/internal/browser/manager.go), [`internal/app/events.go`](file:///d:/go/CodeMentor/internal/app/events.go))**: `Status.CaptureEpoch` (`captureEpoch,omitempty`) 도입, `clearCaptures()` 호출 시 `captureEpoch++` 증가 및 `BrowserStatusEvent` 전파, `teardownBrowserResourcesLocked`에서 `mainFrameID` 초기화, `wails3 generate bindings -clean=true -ts -i`로 TS 바인딩 갱신([`frontend/bindings/codementor/internal/browser/models.ts`](file:///d:/go/CodeMentor/frontend/bindings/codementor/internal/browser/models.ts)).<br>**프론트엔드([`frontend/src/lib/richRender.ts`](file:///d:/go/CodeMentor/frontend/src/lib/richRender.ts), [`frontend/src/lib/browserUi.ts`](file:///d:/go/CodeMentor/frontend/src/lib/browserUi.ts), [`frontend/src/components/MessageItem.svelte`](file:///d:/go/CodeMentor/frontend/src/components/MessageItem.svelte), [`frontend/src/components/MessageFeed.svelte`](file:///d:/go/CodeMentor/frontend/src/components/MessageFeed.svelte), [`frontend/src/components/VisualZoomModal.svelte`](file:///d:/go/CodeMentor/frontend/src/components/VisualZoomModal.svelte), [`frontend/src/App.svelte`](file:///d:/go/CodeMentor/frontend/src/App.svelte))**: `VisualZoomPayload`에 `captureId?`·`imageExpired?` 추가, `shouldInvalidateCapturePreviews`·`expireImageZoomPayload` 및 세대/시퀀스 가드 기반 `createCapturePreviewStore`(만료 전 느린 `GetCapturePreview` 비동기 복원 차단 + 링 버퍼 축출 대응 `forceRevalidate`) 구현. `captureEpoch` 변경 시 카드 캐시를 즉시 비우고 `"만료된 캡처 (메타데이터만 보관 · ...)"` 표시, `VisualZoomModal`은 `imageExpired \|\| !imageDataUri`일 때 `<img class="zoom-image">`와 `[이미지 저장]`을 숨기고 `.zoom-expired` 상태 박스(`"연결 해제 또는 세션 만료로 이미지를 표시할 수 없습니다 (메타데이터만 보관)"`) 표시, `App.svelte`의 `saveBrowserImage`도 `ExportImage` 전 `GetCapturePreview(cleanCapID)` 재확인.<br>**문서**: [`spec.md`](file:///d:/go/CodeMentor/spec.md)(§17.7, §18 `RISK-13`), [`DESIGN_DECISIONS.md`](file:///d:/go/CodeMentor/DESIGN_DECISIONS.md)(`ADR-021` 3항). |
| `SEC-F016` | Major | `Screenshot` / `BrowserReadRecord.URL`이 `currentPageURL` → `capture.go` → `loop.go` → `chat_service.go` → `SessionStore.Save` JSON 경로를 거치면서 URL 쿼리 토큰·시크릿이 비마스킹 상태로 저장될 수 있음 | **백엔드([`internal/browser/capture.go`](file:///d:/go/CodeMentor/internal/browser/capture.go), [`internal/advisor/loop.go`](file:///d:/go/CodeMentor/internal/advisor/loop.go), [`internal/app/browser_service.go`](file:///d:/go/CodeMentor/internal/app/browser_service.go), [`internal/app/chat_service.go`](file:///d:/go/CodeMentor/internal/app/chat_service.go), [`internal/session/session_store.go`](file:///d:/go/CodeMentor/internal/session/session_store.go), [`internal/app/bootstrap.go`](file:///d:/go/CodeMentor/internal/app/bootstrap.go))**: `takeScreenshotLocked`의 `curURL := secret.Sanitize(m.currentPageURL(ctx))`, `GetCapturePreview`의 `URL: secret.Sanitize(frame.URL)`, `loop.go`의 브라우저 5종 도구 URL 기록 및 Vision `SourceRelPath` 정화, `OnBrowserRead`·`appendAssistantAndSave`의 `BrowserReadRecord.URL` 정화 적용. 순환 의존성 없이 `SessionStore.SetTextSanitizer(fn func(string) string)`를 추가(`json.MarshalIndent` 전 `Messages`/`BrowserReads` 복제 후 `BrowserReads[j].URL` 정화)하고 `NewRuntime`에서 `secret.Sanitize` 연결.<br>**문서**: [`spec.md`](file:///d:/go/CodeMentor/spec.md)(§17.7), [`docs/handoff/v0.8_roadmap_handoff.md`](file:///d:/go/CodeMentor/docs/handoff/v0.8_roadmap_handoff.md)(§3.4), [`DESIGN_DECISIONS.md`](file:///d:/go/CodeMentor/DESIGN_DECISIONS.md)(`ADR-019` 4항). |
| `XPF-F006` | Minor | 명세 문구 `<= 1280×800`이 세로형 반응형 프리셋(`tablet 768×1024`, `mobile 390×844`)과 모순됨 | **문서([`spec.md`](file:///d:/go/CodeMentor/spec.md) §17.7·§18 `RISK-13`, [`docs/handoff/v0.8_roadmap_handoff.md`](file:///d:/go/CodeMentor/docs/handoff/v0.8_roadmap_handoff.md) §1.2·§2·§3.4·§4.1·§6.4, [`DESIGN_DECISIONS.md`](file:///d:/go/CodeMentor/DESIGN_DECISIONS.md) `ADR-019` 4항, [`audit_roadmap.md`](file:///d:/go/CodeMentor/audit_roadmap.md) `RISK-13`)**: 반응형 뷰포트 프리셋(`desktop 1280×800`, `tablet 768×1024`, `mobile 390×844`, `deviceScaleFactor=1`, `fullPage=false`)과 모델 전달 이미지 상한(`width <= 1280 px`, `height <= 1024 px`, 총 픽셀 `<= 1,024,000 px`, `<= 2 MiB`)으로 명확히 재정의.<br>**코드·UI([`internal/browser/types.go`](file:///d:/go/CodeMentor/internal/browser/types.go), [`internal/browser/capture.go`](file:///d:/go/CodeMentor/internal/browser/capture.go), [`internal/advisor/modes.go`](file:///d:/go/CodeMentor/internal/advisor/modes.go), [`frontend/src/components/SettingsDrawer.svelte`](file:///d:/go/CodeMentor/frontend/src/components/SettingsDrawer.svelte))**: `MaxViewportWidth = 1280`, `MaxViewportHeight = 1024`, `MaxScreenshotPixels = 1280 * 800` 상수 추가, `capture.go` 디코딩 PNG 바운드 검증, 설정 탭 라벨을 `기본 뷰포트 프리셋 (최대 1,024,000 px)`로 통일. |

---

## 2. 상시 회귀 테스트 추가 내역

| 대상 파일 | 추가/갱신 테스트 | 검증 범위 및 최신 실행 결과 |
| --- | --- | --- |
| [`internal/browser/browser_test.go`](file:///d:/go/CodeMentor/internal/browser/browser_test.go) | `TestTopLevelDocumentStatusIgnoresSubframesAndPreservesSubframeErrors`, `TestScreenshotURLSanitizationPresetHeadersAndCaptureEpoch` + L504 픽셀 상한 단언 갱신 | 단위 서브프레임 격리(`UnitEventOrderingAndSubframeIsolation` `0.00s`) 및 라이브 Edge 4개 케이스(`plain200` `1.09s`, `frame404` `0.37s`, `plain404` `0.28s`, `frame200` `0.37s`) PASS (`2.30s`), 스크린샷 URL 마스킹·3개 프리셋 디코딩 PNG 헤더·`captureEpoch` 증가 확인 PASS (`1.58s`) (`internal/browser` `5.585s`) |
| [`internal/session/session_test.go`](file:///d:/go/CodeMentor/internal/session/session_test.go) | `TestSessionStoreSaveSanitizesBrowserReadURLs` | `SessionStore.Save`가 원본 호출자 슬라이스를 변형하지 않으면서 저장 JSON의 `BrowserReads[].URL` 내 토큰·비밀값을 정화하는지 검증 PASS (`0.01s`, 패키지 `0.984s`) |
| [`internal/app/browser_service_test.go`](file:///d:/go/CodeMentor/internal/app/browser_service_test.go) | `TestBrowserScreenshotURLSanitizedInEventsAndSessionJSON` | 앱 이벤트·세션 JSON 전반에서 브라우저 스크린샷 URL이 정화되어 기록되는지 검증 PASS (`1.57s`, 패키지 `1.848s`) |
| [`frontend/scripts/test-browser-ui.mjs`](file:///d:/go/CodeMentor/frontend/scripts/test-browser-ui.mjs) | `shouldInvalidateCapturePreviews`, `expireImageZoomPayload`, 지연 `GetCapturePreview` 레이스 차단, 링 버퍼 축출 `forceRevalidate` 단언 추가 | `npm test` 내 `browserUi assertions passed.` 통과 |

---

## 3. 시정 후 종합 검증 결과

### 3.1 정적 검사 · 바인딩 · 레이스 검출 · 클린 Windows 릴리즈 빌드
1. **프론트엔드 타입/단위 테스트 (`cd frontend && npm run check && npm test`)**:
   - `svelte-check --tsconfig ./tsconfig.json`: `0 errors and 0 warnings`
   - `npm test`: `5/5` 통과 (`markdown.ts + DOMPurify(jsdom)` `29.05ms`(클린 빌드 내) / `36.59ms`(단독), `skillMarkdown.ts`, `test-clipboard.mjs`, `test-export.mjs`, `browserUi assertions passed.`)
2. **Go 레이스 검출기 (`$env:CGO_ENABLED="1"; go test -race -count=1 ./internal/...`)**:
   - `15/15` 패키지 전체 통과, 데이터 경합 `0`건: `advisor` `4.868s`, `app` `15.147s`, `browser` `9.386s`, `export` `6.473s`, `gitremote` `3.729s`, `handoff` `2.002s`, `llm` `2.197s`, `llm/catalog` `2.439s`, `llm/multimodal` `14.239s`, `llm/providers` `2.638s`, `search` `2.722s`, `secret` `2.004s`, `session` `3.081s`, `skills` `4.227s`, `workspace` `3.597s`.
3. **클린 Windows 릴리즈 빌드 (`.\build.ps1 -Clean`, `Elapsed: 1,383.28s`)**:
   - `Version metadata: 0.8.0`
   - `npm run build` (`vite v8.4.0`): `1887 modules transformed` (`7m 37s`; `wails3 build` 내 프로덕션 번들 `2m 11s`)
   - `go vet ./...`: 경고 `0`건 통과
   - `go test -count=1 ./internal/...`: `15/15` 패키지 전체 통과 (`advisor` `1.306s`, `app` `11.237s`, `browser` `9.904s`, `export` `4.903s`, `gitremote` `4.784s`, `handoff` `1.625s`, `llm` `3.354s`, `llm/catalog` `3.602s`, `llm/multimodal` `4.383s`, `llm/providers` `3.116s`, `search` `3.048s`, `secret` `2.338s`, `session` `2.980s`, `skills` `4.011s`, `workspace` `3.298s`)
   - 프로덕션 바인딩(`wails3 generate bindings -f '-tags production -trimpath -buildvcs=false -ldflags="-w -s -H windowsgui"' -clean=true -ts -i`): `Processed: 275 Packages, 10 Services, 85 Methods, 13 Enums, 90 Models, 17 Events in 14.8566848s.` (`frontend/bindings/` 내 잔여 `.js` 파일 `0`건)
   - 산출물 [`bin/CodeMentor.exe`](file:///d:/go/CodeMentor/bin/CodeMentor.exe): `24,133,120 bytes (23.02 MiB)`, SHA-256 `92B90BE2F17D81D16FC0EB27ADD7F1EC61282C2691C49BAB1EAFAABE410D9305`, `ProductName = CodeMentor`, `ProductVersion = 0.8.0`, `FileVersion = 0.8.0`.

### 3.2 12차 감사 프로브 수정 전·후 비교 및 확장 검증 (임시 격리 워크스페이스)
1. **네이티브 Browser 프로브 (`TestAudit12ApprovedPreview`, `5.028s`)**:
   - `DBG-F023` (수정 전 [`audit_12_results.json`](file:///d:/go/CodeMentor/docs/audit/evidence/audit_12_results.json) vs 수정 후):
     - `plain200`: `main=200 reported=200 networkErrors=0 title="Design review"` (`1.07s`) PASS
     - `frame404`: 수정 전 `reported=404` → **수정 후 `main=200 reported=200 networkErrors=1 title="Design review"` (`0.36s`) PASS**
     - `plain404`: `main=404 reported=404 networkErrors=1 title="Design review"` (`0.28s`) PASS
     - `frame200`: 수정 전 `reported=200` → **수정 후 `main=404 reported=404 networkErrors=1 title="Design review"` (`0.39s`) PASS**
   - `XPF-F006` 3개 프리셋 디코딩 PNG 실측:
     - `desktop.png`: PNG `1280×800` (`1,024,000` px), `16,203` bytes, SHA-256 `BE9D3E157E5B585932E4225C1498974E0B5FCDA09F8F6D9E958CA5DA77133DE4`
     - `tablet.png`: PNG `768×1024` (`786,432` px), `16,004` bytes, SHA-256 `F133797C7F25556964D68E22F6AB33BFE7016FB12B6B6C7A3362BE71D560E4D0`
     - `mobile.png`: PNG `390×844` (`329,160` px), `13,699` bytes, SHA-256 `586E44CB9D920A840192B51E5E16C50F1C254EB6E5CA5061167BC7F760F95410`
   - 동일 오리진 라이브 갱신(`same-origin live update visible=true`), 연결 해제 정리(`disconnected=true previewExpired=true profiles=0`) PASS.
2. **프론트엔드 UI 프로브 (`audit12-fixture/screen.cjs` + 확장 시나리오 `ext_ui.cjs`)**:
   - `screen.cjs`: 수정 전 [`audit_12_results.json`](file:///d:/go/CodeMentor/docs/audit/evidence/audit_12_results.json)(`firstUI`/`secondUI` 모두 `oldImageVisible: true`, `oldSaveVisible: true`, `oldExpired: false`) → **수정 후 `probe: true`, `connected: true`, `liveImage: true`, `backend: {empty: true, expired: true, ok: true}`, `oldImageVisible: false`, `oldSaveVisible: false`, `freshExpired: true`, `oldExpired: true` PASS**.
   - 확장 UI 3종 시나리오(`ext_ui.cjs`):
     - `caseA_alreadyOpenCard`: `liveBefore: true` → 연결 해제 후 `imgVisibleAfter: false`, `saveVisibleAfter: false`, `expiredTextVisibleAfter: true` PASS.
     - `caseB_openZoomModalBackendDisconnect`: `liveImgBefore: true`, `liveSaveBefore: true` → 백엔드 `Disconnect` 후 `modalImgAfter: false`, `modalSaveAfter: false`, `modalExpiredTextAfter: true`, `cardExpiredTextAfter: true` PASS.
     - `caseC_modeSwitch`: `liveBefore: true` → 모드 전환 후 `chipAfter: "BROWSER WEB▾"`, `imgVisibleAfter: false`, `saveVisibleAfter: false`, `expiredTextVisibleAfter: true` PASS.

### 3.3 11차·10차·9차 선행 회귀 유지 검증 (임시 격리 워크스페이스)
- **Go 감사 회귀 (`TestAudit(9|10|11)`)**: `internal/app` (`1.247s`), `internal/llm/multimodal` (`2.048s`) 모두 PASS (`TestAudit9StyleRollbackFailureReopenAndPartialLegacyMigration`, `TestAudit9ReopenAfterFailedRollback`, `TestAudit9MigrationRegistryFailure`, `TestAudit10PresentationOrder`, `TestAudit10ReusablePDFText`, `TestAudit11AdjacentDocuments`).
- **11차 회귀 (`decode-adjacent.py` + `verify-extra.py`)**:
  - `decode-adjacent.py`: `16/16` PASS
  - `verify-extra.py`: PASS (`DOCXSecondChart`: `embeddedImages=1, redPixels=0, bluePixels=32015`; `partialWord`: `[["OLDM", true]]`; `nestedListIndentsTwips`: `{"• PARENT_A": 360, "◦ CHILD_ONE": 720, "◦ CHILD_TWO": 720, "• PARENT_B": 360}`)
- **10차 내보내기 회귀 (`verify-export.py`)**: `17/17` PASS.

---

## 4. 기존 `docs/audit/` 파일 무결성 검증 (SHA-256 대조)

기존 `docs/audit/` 하위 보고서·증빙 48개 파일 전체에 대한 수정·삭제 `0`건을 확인하였다.

| 파일 경로 | 크기 (Bytes) | SHA-256 |
| --- | ---: | --- |
| `docs/audit/audit_report_1.md` | 19,496 | `0FA1BF5599C1C3C49CAA09C8D0BE396C38769E9AE525ECCB012E63C380BCDAE8` |
| `docs/audit/audit_report_2.md` | 16,784 | `8EED2C98691242A84013F21DC6CF2B38C4543EC4FB934DABF0C46C06174028F7` |
| `docs/audit/audit_report_3.md` | 11,143 | `44F3653D68CCF681F6302B927E496A9AAB2C2B9DA3D3BE708716D681F53A7045` |
| `docs/audit/audit_report_4.md` | 10,808 | `1A45B3E27152D96DE8AFCC027E6635F5ADC93E85C1F533FF83D245C00E24FCCC` |
| `docs/audit/audit_report_5.md` | 14,150 | `945D42A1982A3A0B98B5FEEF953BE546C359C35BD88E90FF63F83170A235E642` |
| `docs/audit/audit_report_6.md` | 83,700 | `5CE9D4C83586863A9B98745ED5D72800D05AD3C14C5F7CEB3C7B38CE4785664D` |
| `docs/audit/audit_report_7.md` | 14,335 | `3A69B4097C251857D6985B9CC951543728AD4B673868623A92FC78ABD5681640` |
| `docs/audit/audit_report_8.md` | 10,228 | `E2C6E0F45B4BB00050B9E50B9068C3665C3D5163E63F5DFC9131D2EB3EB23E16` |
| `docs/audit/audit_report_9.md` | 8,231 | `8DA1C250757047D4DF73B5084AA6F763BEA91875741A788071A5C622F032E291` |
| `docs/audit/audit_report_10.md` | 13,301 | `E18FD75D356FC987A6BB60EF1F617F8BC4FEB24F8688624BDD15316447FE3AB1` |
| `docs/audit/audit_report_11.md` | 11,906 | `458CBB04718D4E3BA2A68A9DB0B6B9B277C9522E59AA45A99C8ACCB99C91741C` |
| `docs/audit/audit_report_12.md` | 11,695 | `A9DC2ED42C2E1B7B9FBAEB383BAC49638F10B7F1BC80341C4796E5A583AB1839` |
| `docs/audit/evidence/audit_1_functional_probes.patch` | 10,293 | `FE17C179DEAE9750E1709216E26CBC4371222283EECEABDD5A48A57585A919D6` |
| `docs/audit/evidence/audit_2_functional_probes.patch` | 11,278 | `D85F1DFC41D5DF89034E51D5028250107263B9A6FB6252F95D930E77AD249232` |
| `docs/audit/evidence/audit_2_webview.json` | 3,348 | `054D40E018FADCA84F4FA3EFE0762230E31EEE49C843BFD7528033584C78965B` |
| `docs/audit/evidence/audit_3_functional_probes.patch` | 8,742 | `65B8D743AA3EBF84C890710BB64AAEB60240E1C1A6F7A6D40CD314CDCA126DFC` |
| `docs/audit/evidence/audit_3_webview.json` | 1,639 | `A4D0AF7EF657C315013BBCF500A03743EF8ED0E34C67FE925477128C1AA932FF` |
| `docs/audit/evidence/audit_4_browser.json` | 1,322 | `50BC99581413D9AB80062D1FC37C2D751A5619B3CB2282E7BBEA70A2E9DCB7CB` |
| `docs/audit/evidence/audit_4_functional_probes.patch` | 9,620 | `E7937C904DFA458011CC94DA60EA2178284AB9710E001A613100D18C3F873827` |
| `docs/audit/evidence/audit_7_browser.json` | 1,144 | `191784DA12E99CC27290F7EF72F0E611B36933782C3F65C5993A633037C84CF9` |
| `docs/audit/evidence/audit_7_probes.patch` | 16,911 | `FF24601C56A609F833338E7C2ADF521A4D88D8F5C57A7D6BB1B018FE92FAA5F0` |
| `docs/audit/evidence/audit_8_browser.json` | 1,641 | `57397898DB4130E7AA4FA99E7DCABFEA00312AA72CFA34411314E780AE7E2BE7` |
| `docs/audit/evidence/audit_8_probes.patch` | 9,354 | `F5406B196FAB3BCDA8A695EB2167023C0C239E44B6B671182A14405901F771C9` |
| `docs/audit/evidence/audit_9_recovery_probes.patch` | 6,791 | `C6547571869AF2B6F8E9462AE19067B6A93B77D1C7614014E505901E1333C082` |
| `docs/audit/evidence/audit_9_results.json` | 2,418 | `FA99789F5D2085CED792E931F893F7AB1F553D27C2BFD05616CB029873D72022` |
| `docs/audit/evidence/audit_10_probes.patch` | 17,930 | `223BC1B19C6CDFECDE52A8525365C272D1032E6F2D954E3085DB422DF08CC06D` |
| `docs/audit/evidence/audit_10_results.json` | 11,096 | `8F6F53B6A77C26C23EFE0D87AA8B3437A4DDCAE7359D4EABEED6FBD098ED0D66` |
| `docs/audit/evidence/audit_10_samples.zip` | 243,940 | `F65E9A31397B004626BFDCB560BD9ED0CDE6F7C61B8D6A80A7902E3CAA2F766D` |
| `docs/audit/evidence/audit_10_visual.png` | 37,474 | `DF5B3BF9DDE624844AA54F8CBCE4AE3EF914BFB7A1BDF8D99623A3058DFDDBFF` |
| `docs/audit/evidence/audit_11_probes.patch` | 15,736 | `958C88FDE2F1DAC371730D98745E7C0AA35E829F338B2A796F8C051B7828EC0E` |
| `docs/audit/evidence/audit_11_results.json` | 27,400 | `8A8E8F39C398320B13FA46411CB0AC44DC1924464FC20899C14C05974876980D` |
| `docs/audit/evidence/audit_11_samples.zip` | 166,709 | `6298416F492054DB0D7BC729CE5F15C7400B793476488442A480E1CDE6D59A5A` |
| `docs/audit/evidence/audit_11_visual.png` | 21,318 | `8A11D5AEC7E839D437D177503594328D2862F418257D60E62D6437266F9CB6DB` |
| `docs/audit/evidence/audit_12_capture.png` | 20,215 | `EFD41526401F4605CAA7964CCA832BE17EFE6AD541F9E12D69DC43A37EC910B9` |
| `docs/audit/evidence/audit_12_probes.patch` | 17,966 | `5932E25670A3B482D933F9B760CEC8EDDF353213E0A68FBA03ADC385DAD547CB` |
| `docs/audit/evidence/audit_12_results.json` | 6,600 | `DA10360439963730CAC2A77A783AF045A4F8263F71E669DE628729E867C2B90E` |
| `docs/audit/evidence/audit_12_samples.zip` | 105,551 | `0605D55D1078751E421F3C22F4A9A3B8F03A6A3652319270FBF06A448EF1A6B5` |
| `docs/audit/remediation_1.md` | 24,482 | `BF1B15B925F5474D3E5D53A3C54D3D4160CBDE0A842E307B4D81A27698ECF1A1` |
| `docs/audit/remediation_2.md` | 23,291 | `B67EF5664928E2E5611ADC5E0622CACBBA3F1155C831B6056BBC99BFCD5A8C57` |
| `docs/audit/remediation_3.md` | 18,917 | `0B85CF0133E643E1ED4F8F1F06C975B3D5D42C50080C5691A99BB3F7EC16FCEA` |
| `docs/audit/remediation_4.md` | 22,131 | `622A0375268A657933079902741B2962750FB97C93FCD34CBC3A7E69391655A6` |
| `docs/audit/remediation_5.md` | 17,554 | `E45FC702FF0B04FD4DBB088F8DCC9BFEC737AE5F1839DF3F7F2046D348C87AF6` |
| `docs/audit/remediation_6.md` | 23,095 | `7399140D0D66515CFCACAB496C6760C3CA1E253D0FA0ED249DF73BD61140942F` |
| `docs/audit/remediation_7.md` | 15,263 | `6936872FA50C120C2533DC1689AC9FB7EB40F7D0D7078182EB19488742F4BDEE` |
| `docs/audit/remediation_8.md` | 13,295 | `C0AD637946A11FE69F4B278EFE43C938EF5894F5E59535AFDB395A2D7DA28196` |
| `docs/audit/remediation_9.md` | 17,050 | `152D9A250A604268F4E2E137A96D8D9755A13CE38102C2F05CFA3A1379279456` |
| `docs/audit/remediation_10.md` | 18,755 | `2CF8DFCF0F73A4914B2835D8D9F31B85CDBE77792CC725DAEFF21E87FAE1A358` |
| `docs/audit/remediation_11.md` | 17,978 | `563EA5F69C8C750BDD733733DF507CC4370B2C9F88867D17620AE5E13C15CC14` |
