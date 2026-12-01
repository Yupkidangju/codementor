# 13차 감사(`audit_report_13.md`) 시정 조치 및 회귀 검증 기록

- **작성 일시**: 2026-12-01 (KST)
- **대상 감사 보고서**: [`docs/audit/audit_report_13.md`](file:///d:/go/CodeMentor/docs/audit/audit_report_13.md) (`v0.8.0`)
- **검증 빌드 기준**: `CodeMentor v0.8.0` ([`bin/CodeMentor.exe`](file:///d:/go/CodeMentor/bin/CodeMentor.exe), `24,145,408 bytes (23.03 MiB)`, SHA-256 `DDB48253B1AA8098BF62D7DA0E6FACD6C0AA1DB01C4C7450F90C42F17782EAB1`)
- **유지된 종료 항목 및 선행 회귀**: 12차([`remediation_12.md`](file:///d:/go/CodeMentor/docs/audit/remediation_12.md))에서 종료 검증된 `IMP-F021`, `SEC-F016`, `XPF-F006` 및 단일 프레임/리디렉션 회귀 전체

---

## 1. 잔여 지적 항목 시정 내역 (`DBG-F023`)

### 1.1 원인 요약
- [`internal/browser/console.go`](file:///d:/go/CodeMentor/internal/browser/console.go)의 `Network.responseReceived`가 최상위 `Document` 응답과 `<iframe>` 하위 문서의 `Document` 응답을 동일한 64개 링 버퍼(`docResponses`)에 함께 기록하고, `recomputeMainDocStatusLocked()`가 해당 목록을 역순 탐색해 `navLoaderID`가 밀려나면 이미 확정했던 `lastDocStatus`를 `0`으로 덮어썼다. 이로 인해 하위 문서 `63`개까지는 본문 상태(`200`/`404`)가 유지되지만 `64`개부터는 본문 응답이 버퍼에서 탈락하여 정상(`200`) 및 오류(`404`) 본문이 모두 `status=0`으로 보고됐다.
- 또한 동일 문서 내 프래그먼트(`#index`) 이동 시 `Page.navigate`가 `loaderId == ""`를 반환하고 추가 HTTP 요청이 발생하지 않는데도 [`internal/browser/manager.go`](file:///d:/go/CodeMentor/internal/browser/manager.go)의 `Open`이 무조건 `resetTelemetry()`로 상태를 `0`으로 비웠다.

### 1.2 시정 내용 및 수정 파일
| 구분 | 수정 파일 | 시정 상세 |
| --- | --- | --- |
| 백엔드 상태 격리 | [`internal/browser/console.go`](file:///d:/go/CodeMentor/internal/browser/console.go) | 공용 `docResponses`를 제거하고 최상위 전용 `mainDocResponses`와 프레임 ID 확정 전 임시 버퍼 `unclassifiedDocs`(가득 찰 때 인덱스 `0` 보존, `1..63` 롤링 및 `mainFrameID` 확정 시 `promoteUnclassifiedDocsLocked`로 최상위 항목만 승격)로 분리. 확정된 최상위 프레임·로더·상태를 `confirmedMainFrameID`·`confirmedMainLoader`·`confirmedMainStatus`에 독립 보관해 이후 `64`개 이상(임의 개수)의 서브프레임 `Document` 응답이 수신되어도 이미 확정된 본문 상태가 `0`으로 초기화되지 않고, 새 최상위 탐색(`navLoaderID` 전환)이 시작될 때만 상태를 갱신. `recordDocResponseLocked`에서 비-최상위(`iframe`) 응답은 `mainDocResponses`에서 제외하되 `p.Response.Status >= 400` 분기는 유지하여 `networkErrCount` 및 `networkEvents`(`ConsoleAndNetwork`)에 그대로 집계. |
| 탐색·프래그먼트 보존 | [`internal/browser/manager.go`](file:///d:/go/CodeMentor/internal/browser/manager.go) | `Open`에서 `resetTelemetry()` 직전 `snapshotCommittedMainDoc()`으로 직전 확정 상태를 스냅샷하고, `Page.navigate`가 `loaderId == ""`를 반환하면서 `#` 프래그먼트를 제거한 URL의 SHA-256 해시(`hashURLWithoutFragment` / `lastDocBaseHash`)가 직전 확정 문서와 일치하면 `restoreCommittedMainDoc`으로 본문 HTTP 상태를 복원(원문 쿼리 문자열 비보관). |
| 명세·설계 동기화 | [`spec.md`](file:///d:/go/CodeMentor/spec.md), [`DESIGN_DECISIONS.md`](file:///d:/go/CodeMentor/DESIGN_DECISIONS.md) | `spec.md` §17.7 및 `DESIGN_DECISIONS.md` `ADR-019` 4항에 최상위 전용 응답 이력(`mainDocResponses`)·확정 상태(`confirmedMainStatus`)와 서브프레임 `Document` 분리 및 `#` 프래그먼트 상태 보존 규칙을 명시. |

---

## 2. 상시 회귀 테스트 추가 및 대상 검증 결과

[`internal/browser/browser_test.go`](file:///d:/go/CodeMentor/internal/browser/browser_test.go)에 아래 단위·통합 회귀 테스트를 추가하고 `GOFLAGS="-p=1"` 조건에서 `-count=2`로 반복 통과를 확인했다.

1. **`TestTopLevelDocumentStatusIgnoresSubframesAndPreservesSubframeErrors` 추가 서브테스트**:
   - `Main200And404Survive100Subframes`: 본문 `200` 뒤 서브프레임 `100`개(200/404 혼합 `34`건 오류), 이후 최상위 클라이언트 리디렉션 `404` 뒤 서브프레임 `100`개(`200`)에서도 `mainDocResponses`가 각각 `1`, `2`건으로 격리되며 본문 `200`·`404` 및 서브프레임 HTTP 오류가 유실되지 않음을 검증; 새 `setNavigationTarget("F_MAIN", "L_MAIN_PENDING")` 시작 시에는 즉시 `0`으로 전환됨을 검증.
   - `EmptyMainFrameIDFallbackPreservesFirstDocAcross100Subframes`: `mainFrameID` 미수신 상태에서 본문 `200` 이후 서브프레임 `404` `100`개가 이어져도 초기 본문 응답(인덱스 `0`)이 보존되어 `setNavigationTarget` 시 `200`·`netErrs=100`으로 복원됨을 검증.
   - `SameDocumentFragmentPreservesCommittedStatus`: `200`/`404` 문서 스냅샷·프래그먼트 복원 및 후속 새 탐색 시작 시 `0` 초기화를 검증.
2. **신규 라이브 Edge 테스트 `TestTopLevelDocumentStatusSurvives63And64SubframesAndRedirects`**:
   - `redirect_302_to_404` (`/go` → `404`, `children=1`, `NetworkErrs=1`), `63_previews_main_200` (`StatusCode=200`, `children=63`, `NetworkErrs=0`), `64_previews_main_200` (`StatusCode=200`, `children=64`, `NetworkErrs=0`), `64_previews_main_404` (`StatusCode=404`, `children=64`, `NetworkErrs=1`), `64_previews_main_200_with_subframe_404` (`StatusCode=200`, `children=64`, `NetworkErrs=1`, `ConsoleAndNetwork` 내 `/sample?item=0&missing=yes` 기록), `same_document_fragment` (`200` → `#index` `200`, 추가 문서 요청 `0`회).
3. **최신 대상 실행 결과 (`GOFLAGS="-p=1"`)**:
   - `go vet ./internal/...` 및 `go vet ./...`: exit `0`
   - `go test -p=1 -count=2 -v -run 'TestTopLevelDocumentStatus|TestScreenshotURLSanitizationPresetHeadersAndCaptureEpoch' ./internal/browser`: 2회 실행 모두 PASS (`codementor/internal/browser 23.335s`; 1회 `2.19s`/`1.37s`/`7.20s`, 2회 `2.23s`/`1.36s`/`7.45s`)
   - `go test -p=1 -count=1 -v -run 'TestBrowserScreenshotURLSanitizedInEventsAndSessionJSON' ./internal/app`: PASS (`1.549s`)
   - `go test -p=1 -count=1 -v -run 'TestSessionStoreSaveSanitizesBrowserReadURLs' ./internal/session`: PASS (`0.729s`)

---

## 3. 종합 검증 결과

### 3.1 클린 Windows `-race` 릴리즈 빌드 (`GOFLAGS="-p=1"`, `.\build.ps1 -Clean -Race`, `Elapsed: 2,074.66s`)
- `svelte-check --tsconfig ./tsconfig.json`: `svelte-check found 0 errors and 0 warnings`
- `npm test`: `5/5` 통과 (`markdown.ts + DOMPurify(jsdom)` `44.57ms`, `skillMarkdown.ts`, `test-clipboard.mjs`, `test-export.mjs`, `browserUi assertions passed.`)
- `npm run build` (`vite v8.4.0`): `1887 modules transformed` (`7m` / `419.9s`)
- `go vet ./...`: 경고 `0`건 통과
- `go test -race -count=1 ./internal/...` (`GOFLAGS="-p=1"`): `15/15` 패키지 전체 통과, 데이터 경합 `0`건:
  `advisor` `2.463s`, `app` `10.029s`, `browser` `15.280s`, `export` `4.101s`, `gitremote` `2.756s`, `handoff` `1.846s`, `llm` `2.166s`, `llm/catalog` `2.387s`, `llm/multimodal` `9.708s`, `llm/providers` `2.539s`, `search` `2.570s`, `secret` `1.966s`, `session` `2.276s`, `skills` `2.832s`, `workspace` `2.335s`
- 프로덕션 Wails 바인딩(`-clean=true -ts -i`): `Processed: 275 Packages, 10 Services, 85 Methods, 13 Enums, 90 Models, 17 Events in 13.3052997s.` (`frontend/bindings/` 내 잔여 `.js` `0`건)
- 산출 실행 파일 [`bin/CodeMentor.exe`](file:///d:/go/CodeMentor/bin/CodeMentor.exe): `24,145,408 bytes (23.03 MiB)`, SHA-256 `DDB48253B1AA8098BF62D7DA0E6FACD6C0AA1DB01C4C7450F90C42F17782EAB1`, `ProductName = CodeMentor`, `ProductVersion = 0.8.0`, `FileVersion = 0.8.0`

### 3.2 13차 감사 공식 탐색 프로브 수정 전·후 (`TestAudit13TopLevelNavigation`, `-count=2`, 격리 사본)
| 케이스 | 수정 전 ([`audit_13_results.json`](file:///d:/go/CodeMentor/docs/audit/evidence/audit_13_results.json)) | 수정 후 1차 (`6.08s`) | 수정 후 2차 (`6.25s`) |
| --- | --- | --- | --- |
| `redirect` (`302` → `404`, 자식 `1`) | `top=404 observed=404` (PASS) | `top=404 observed=404 children=1 title="Gallery"` (`1.16s`) **PASS** | `top=404 observed=404 children=1 title="Gallery"` (`1.12s`) **PASS** |
| `63_previews` (본문 `200`, 자식 `63`) | `top=200 observed=200` (PASS) | `top=200 observed=200 children=63 title="Gallery"` (`1.38s`) **PASS** | `top=200 observed=200 children=63 title="Gallery"` (`1.32s`) **PASS** |
| `64_previews` (본문 `200`, 자식 `64`) | `top=200 observed=0` (**FAIL**) | `top=200 observed=200 children=64 title="Gallery"` (`1.23s`) **PASS** | `top=200 observed=200 children=64 title="Gallery"` (`1.39s`) **PASS** |
| `64_previews_on_404` (본문 `404`, 자식 `64`) | `top=404 observed=0` (**FAIL**) | `top=404 observed=404 children=64 title="Gallery"` (`1.41s`) **PASS** | `top=404 observed=404 children=64 title="Gallery"` (`1.52s`) **PASS** |
| `same_document` (`/gallery?items=0#index`) | `first=200 fragment=0 additionalHTTPRequests=0` | `first=200 fragment=200 additionalHTTPRequests=0` (`0.67s`) **PASS** | `first=200 fragment=200 additionalHTTPRequests=0` (`0.70s`) **PASS** |
- 패키지 전체 결과: `ok codementor/internal/browser 14.093s` (`-count=2` 모두 PASS)

### 3.3 종료된 12차·13차 회귀 유지 확인 (격리 사본)
1. **12차 네이티브 프로브 (`TestAudit12ApprovedPreview`, `3.01s`, 패키지 `4.399s`)**:
   - `plain200` (`main=200 reported=200 networkErrors=0`), `frame404` (`main=200 reported=200 networkErrors=1`), `plain404` (`main=404 reported=404 networkErrors=1`), `frame200` (`main=404 reported=404 networkErrors=1`), `same-origin live update visible=true`, `disconnected=true previewExpired=true profiles=0` PASS.
   - 디코딩 PNG 헤더·치수·픽셀·SHA-256:
     - `desktop`: `1280×800` (`1,024,000` px), `16,203` bytes, SHA-256 `BE9D3E157E5B585932E4225C1498974E0B5FCDA09F8F6D9E958CA5DA77133DE4`
     - `tablet`: `768×1024` (`786,432` px), `16,004` bytes, SHA-256 `F133797C7F25556964D68E22F6AB33BFE7016FB12B6B6C7A3362BE71D560E4D0`
     - `mobile`: `390×844` (`329,160` px), `13,699` bytes, SHA-256 `586E44CB9D920A840192B51E5E16C50F1C254EB6E5CA5061167BC7F760F95410`
2. **카드 캡처 만료 (`audit12-fixture/screen.cjs`)**: `probe: true`, `connected: true`, `liveImage: true`, `backend: {empty: true, expired: true, ok: true}`, `oldImageVisible: false`, `oldSaveVisible: false`, `freshExpired: true`, `oldExpired: true` PASS.
3. **확대 창 열린 상태 연결 해제 (`audit13-fixture/setup-zoom.py` → `zoom.cjs`)**: `probe: true`, `connected: true`, `liveImage: true`, `openZoomImage: true`, `openZoomSave: true`, `backend: {empty: true, expired: true, ok: true}`, `zoomExpired: true`, `zoomImageAfter: false`, `zoomSaveAfter: false`, `cardExpired: true` PASS.
4. **URL 마스킹 오버레이 (`audit13-fixture/observe-url.py` + `TestBrowserScreenshotURLSanitizedInEventsAndSessionJSON`, `1.39s`, 패키지 `1.584s`)**: `successfulScreenshotEvent=true sameCaptureOnDisk=true safeQueryKept=true syntheticValueMasked=true` PASS.

---

## 4. 기존 `docs/audit/` 파일 무결성 검증 (SHA-256 대조)

기존 `docs/audit/` 하위 보고서·증빙 53개 파일 전체에 대한 수정·삭제 `0`건을 확인하였다.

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
| `docs/audit/audit_report_13.md` | 9,610 | `8422FCCF509B41A2A3825F7F15351D7B4C54B4A052006D36046C518CEEA64EF3` |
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
| `docs/audit/evidence/audit_13_probes.patch` | 8,646 | `5A3F16BB2D7A6A00AF3AD51483797AA9384CFAF096349B2DEFE5B2999F278B6A` |
| `docs/audit/evidence/audit_13_results.json` | 7,726 | `77451562C9E0EFF06E8BD23EC57476403FBFB7430C215CFEE4A7974354EAAED9` |
| `docs/audit/evidence/audit_13_samples.zip` | 96,415 | `177103E21837856ABF0541B009CDAA5B5EAAE4FD6A2978EA35EDE9AEBA3ECD3F` |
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
| `docs/audit/remediation_12.md` | 21,389 | `63EED0F2170F295FA2AF3F51D697FC9032171E1E86ACDC09F3B48C6C62640007` |
