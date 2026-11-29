# Audit #9 시정 보고서 (`remediation_9.md`)

- **작성 시각**: 2026-11-29T22:01:00+09:00
- **대상 보고서**: [`docs/audit/audit_report_9.md`](audit_report_9.md) (원본 불변 유지 · `DBG-F014`는 9차 감사에서 **Verified** 종료됨)
- **대상 버전**: `0.6.0` (`bin/CodeMentor.exe` `23,106,560` bytes / `22.04 MiB`, SHA-256 `8518EEB7F0E5F43875F0FE0888759FE1CB021AFC9665321EC6075C52EA2B485D`)

---

## 1. Audit #9 발견 항목별 대조·원인 및 시정 내역

| 항목 | 심각도 | 핵심 원인 | 시정 내용 및 핵심 위치 |
| --- | --- | --- | --- |
| `DBG-F012` | Major | `SyncCurrentRemoteRepo`가 `ErrCacheRollbackFailed` 수신 시 활성 워크스페이스 연결(`setWorkspace(nil)`)은 끊었으나, 디스크 캐시 디렉터리(`2222222` 파일)와 옛 사이드카(`<repoKey>.meta.json`: `1111111`)가 남고 미복구 상태 표지나 실제 체크아웃 `HEAD` 대조가 없어 다음 `OpenRemoteRepo(url, branch)`(또는 앱 재시작 후 열기)에서 `CloneOrOpenWithHooks` 빠른 경로가 불일치 캐시를 정상 미러로 재사용 | [`internal/gitremote/mirror.go`](../../internal/gitremote/mirror.go#L677-L706)에 지속 미복구 마커(`<repoKey>.unrecovered`: `dirtyMarkerPath`, `isCacheUnrecovered`, `markCacheUnrecovered`, `clearCacheUnrecovered`) 추가. [`internal/gitremote/mirror.go`](../../internal/gitremote/mirror.go#L790-L809) `loadValidCachedMetaWithLimit`·`ListCachedRepos`·`VerifyCachedMetaVersion`은 `.unrecovered` 마커 존재 또는 `CommitSHA` 빈 값 시 `ErrCacheRollbackFailed`로 거부. [`internal/gitremote/mirror.go`](../../internal/gitremote/mirror.go#L708-L736) `verifyLiveCheckoutHead`가 실제 체크아웃 `git rev-parse --short=7 HEAD == meta.CommitSHA`를 검증하고 [`mirror.go`](../../internal/gitremote/mirror.go#L220-L234) 빠른 경로는 두 검사를 모두 통과할 때만 캐시를 재사용하며 미충족 시 새로 얕은 클론(`tmpDir`) 진행. [`mirror.go`](../../internal/gitremote/mirror.go#L338-L404) `CloneOrOpenWithHooks` 및 [`mirror.go`](../../internal/gitremote/mirror.go#L456-L540) `SyncRepo`는 `reset --hard FETCH_HEAD`·용량 측정·`HEAD` 조회·`saveCachedMeta` 실패 시 `origCommitSHA`/`prevHead` 대조 및 롤백 실패 시 `.unrecovered`를 마킹하고, 새 메타데이터 원자 저장 성공 직후에만 마커를 제거하며(`DeleteCachedRepo`는 [`mirror.go`](../../internal/gitremote/mirror.go#L593-L595)에서 마커 함께 정리) |
| `IMP-F016` | Major | `mountRemoteMirror`가 호출하는 `migrateIdentifiableLegacyHistory`가 `SessionStore.MigrateWorkspace`와 `HandoffStore.MigrateRemoteWorkspace` 반환 오류를 모두 무시해, `handoff_registry.json` 잠금 등으로 인계 문서 이관만 실패(`1/0` 현재, `0/1` 옛 위치)해도 `OpenRemoteRepo`가 오류/경고 없이 성공으로 종료됨 | [`internal/workspace/root_fs.go`](../../internal/workspace/root_fs.go#L20-L43), [`root_fs.go`](../../internal/workspace/root_fs.go#L196-L226), [`internal/workspace/scanner.go`](../../internal/workspace/scanner.go#L163-L173)에 `LegacyMigrationWarning`과 `WorkspaceSummary.LegacyMigrationWarning`·`SetLegacyMigrationWarning` 추가(재스캔 시 보존). [`internal/session/session_store.go`](../../internal/session/session_store.go#L406-L409) `MigrateWorkspace`는 원본 세션 삭제 실패 시 대상 복사본을 제거해 중복을 막고 오류 전파. [`internal/handoff/store.go`](../../internal/handoff/store.go#L846-L914) `MigrateRemoteWorkspace`는 원본 파일 읽기 오류(`firstReadErr`)를 묵살하지 않고 전파. [`internal/app/git_service.go`](../../internal/app/git_service.go#L20-L24)에 `ErrCodeLegacyMigrationPartial` / `ErrPartialLegacyMigration` 정의, [`git_service.go`](../../internal/app/git_service.go#L426-L486) `migrateLegacyBucket`가 남은 대화·인계 문서 수와 재시도 안내(`retryHint`)를 집계해 구조화 경고+오류 반환, [`git_service.go`](../../internal/app/git_service.go#L355-L403) `mountRemoteMirror` 및 [`git_service.go`](../../internal/app/git_service.go#L635-L648) `AdoptLegacyRemoteHistory`가 마운트 요약·`EventWorkspaceUpdated`에 경고를 반영한 뒤 `ErrPartialLegacyMigration` 반환. 프론트엔드 [`bridge.ts`](../../frontend/src/lib/bridge.ts#L154-L156), [`RemoteRepoModal.svelte`](../../frontend/src/components/RemoteRepoModal.svelte#L82-L130), [`App.svelte`](../../frontend/src/App.svelte#L885-L931), [`MessageFeed.svelte`](../../frontend/src/components/MessageFeed.svelte#L145-L185), [`SettingsDrawer.svelte`](../../frontend/src/components/SettingsDrawer.svelte#L994-L1014)에서 모달 닫힘 후 상단 부분 승계 배너(`남은 대화/인계 문서 수`, `[승계 재시도]`, `[Git 설정]`, 재열기 안내)를 노출하고 재시도 완료 시 배너 자동 해제 |

---

## 2. 상시 회귀 테스트 추가 내역

- [`internal/gitremote/gitremote_test.go`](../../internal/gitremote/gitremote_test.go#L1491-L1651):
  - `TestRollbackFailureTaintPersistsAcrossRestartAndLiveHeadCheck` (롤백 성공 대조군 캐시 재사용 vs. 롤백 실패 후 `NewManager` 앱 재시작 시 `.unrecovered`로 캐시/목록/버전검증 거부 및 재클론 정합성 회복 + 마커 제거, 마커 없이 디스크 `HEAD` 드리프트 발생 시 `verifyLiveCheckoutHead` 감지·재클론 회복)
- [`internal/app/app_test.go`](../../internal/app/app_test.go#L2796-L3075):
  - `TestAudit9StyleRollbackFailureReopenAndPartialLegacyMigration` (롤백 성공/실패 후 `NewRuntime` 앱 재시작 시 실패 클론 비마운트 및 정상 클론 정합성 검증; `handoff_registry.json` Windows 잠금 중 `ErrPartialLegacyMigration` + `LegacyMigrationWarning` 남은 수량/재시도 안내·`ListLegacyRemoteHistories` 노출 검증 및 잠금 해제 후 `OpenRemoteRepo`·`AdoptLegacyRemoteHistory` 양 경로 1/1·0/0 무중복 복구 검증)

---

## 3. 종합 검증 결과 (최종 수정 후 재실행 기준)

### 3.1 바인딩 · 정적 검사 · 단위/레이스 테스트 · 프론트엔드 · 릴리즈 빌드
| 검증 항목 | 명령 / 환경 | 결과 | 비고 |
| --- | --- | --- | --- |
| Wails 바인딩 | `wails3 generate bindings -clean=true -ts -i` | PASS | `275 Packages, 8 Services, 74 Methods, 9 Enums, 74 Models, 15 Events` (`5.4047231s`) |
| Go 단위 테스트 | `go test -count=1 ./internal/...` | PASS | `13/13` 패키지 전량 통과 |
| 프론트엔드 검사 | `npm run check` (`svelte-check`, `.\build.ps1 -Race` 내 실행) | PASS | `0 errors and 0 warnings` |
| 프론트엔드 단위 테스트 | `npm test` (`test-markdown.mjs` && `test-skill-markdown.mjs`) | PASS | `33.65ms for tricky fences` + `YAML 1.2 round-trip` PASS |
| 프론트엔드 프로덕션 빌드 | `npm run build` (`vite v8.4.0`, `.\build.ps1 -Race` 내 실행) | PASS | `1,876 modules transformed`, `46.59s` |
| Go 정적 검사 | `go vet ./...` (`.\build.ps1 -Race` 내 실행) | PASS | 경고 `0`건 |
| Go 데이터 레이스 | `CGO_ENABLED=1` (MinGW-w64 `C:\LocalDev\tools\mingw64\bin`) `go test -race -count=1 ./internal/...` | PASS | `13/13` 패키지 전량 통과 (`advisor 3.767s`, `app 7.816s`, `gitremote 2.895s`, `handoff 1.813s`, `llm 2.054s`, `llm/catalog 2.307s`, `llm/multimodal 4.530s`, `llm/providers 2.412s`, `search 2.460s`, `secret 1.843s`, `session 2.133s`, `skills 3.068s`, `workspace 2.242s` — 데이터 경합 `0`건) |
| Windows 실행 파일 빌드 | `.\build.ps1 -Race` (`412.95s`) | PASS | `bin/CodeMentor.exe` `23,106,560` bytes (`22.04 MiB`), `ProductVersion = 0.6.0`, `FileVersion = 0.6.0`, SHA-256 `8518EEB7F0E5F43875F0FE0888759FE1CB021AFC9665321EC6075C52EA2B485D` |

### 3.2 Audit #9 원본 반례 프로브 (`audit_9_recovery_probes.patch`, `-race`)
격리 임시 복사본에서 `D:/go/CodeMentor/docs/audit/evidence/audit_9_recovery_probes.patch`를 무수정 적용 후 `go test -race -count=1 -v -run '^TestAudit9' ./internal/app` 실행 결과:
- `TestAudit9ReopenAfterFailedRollback/rollbackFailure=false`: `disconnectedAfterSync=false reopened=true displayed=1111111 mounted=1111111` (**PASS**)
- `TestAudit9ReopenAfterFailedRollback/rollbackFailure=true`: `disconnectedAfterSync=true reopened=true displayed=1111111 mounted=1111111` (**PASS**)
- `TestAudit9MigrationRegistryFailure/registryLocked=false`:
  - `openSuccess=true mounted=true currentSession/Doc=1/1 oldSession/Doc=0/0`
  - `retry currentSession/Doc=1/1 oldSession/Doc=0/0` (**PASS**)
- `TestAudit9MigrationRegistryFailure/registryLocked=true`:
  - `openSuccess=false mounted=true currentSession/Doc=1/0 oldSession/Doc=0/1`
  - `retry currentSession/Doc=1/1 oldSession/Doc=0/0` (**PASS**)
- 함께 실행된 영구 테스트 `TestAudit9StyleRollbackFailureReopenAndPartialLegacyMigration` 4개 하위 케이스도 전량 **PASS** (`ok codementor/internal/app 3.850s`).

### 3.3 기존 회귀 유지: Audit #8 · Audit #7 · Audit #1~#4 전체
- **Audit #8 (`audit_8_probes.patch` + `audit8-fixture/skill-ui.cjs`)**:
  - `TestAudit8SyncRevisionReadback/lookupFailure=false`: `reportedSuccess=true reportedCommit=2222222 mountedRevision=2222222` (**PASS**)
  - `TestAudit8SyncRevisionReadback/lookupFailure=true`: `reportedSuccess=false reportedCommit=1111111 mountedRevision=1111111` (**PASS**)
  - `TestAudit8ExistingRemoteHistory`: `sameEndpoint=true sameHash=false oldSessions=0 oldDocs=0 visibleSessions=1 visibleDocs=1` (**PASS**)
  - `TestAudit8StyleSyncHeadReadbackAndLegacyMigration`: **PASS** (`ok codementor/internal/app 3.955s`)
  - Playwright `audit8-fixture/skill-ui.cjs`: `audit-standard`·`audit-custom`·`existing` 전부 `diskRetainsExpected: true`, `after: true`, `bodyEditSaved: true` (**PASS**)
- **Audit #7 (`audit_7_probes.patch`, `-race` + 최신 `bin/CodeMentor.exe` `8518EEB7...` + `audit7-fixture/skill-ui.cjs`)**:
  - `TestAudit7SeparateServicePorts`: `clones=2 sameSessionNamespace=false requested=https://code.example.test:9443/org/repo.git` (**PASS**)
  - `TestAudit7FailedRemountKeepsVersion`: `initial=1111111 restoredMetadata=1111111` (**PASS**)
  - `TestAudit7HTTPSPackagedPAT` (정상 대조군): `TLS loopback connected=true authorizedRequests=1` (**PASS**)
  - `TestAudit7EncryptedKeyConnection` (실 OpenSSH + 최신 `CodeMentor.exe`): `one-prompt control=false`·`true` 모두 `connected=true detail=연결 성공 (ssh_key)` (**PASS**)
  - Playwright `audit7-fixture/skill-ui.cjs`: `audit-direct`·`audit-block`·`audit-flow` 전부 `onDiskMetadata: true`, `bodyIntact: true`, `closedAfterSave: true`, `skillOnly.calls: 1`, `overflow: {"344": false, "404": false}` (**PASS**)
- **Audit #1~#4 (`audit_1..4_functional_probes.patch`, `-race`)**: **17/17 PASS**
  - `internal/advisor` (9): `TestAudit2CancelWhileProcessing`, `TestAudit2NeutralIntent`, `TestAudit2EmptyRulesPin`, `TestAudit2RulesUTF8`, `TestAudit3HandoffIntent` (4 subtests), `TestAudit4HandoffHistoryQuestion` (3 subtests), `TestAuditInterruptedAfterFirstDelta`, `TestAuditProjectMapCount`, `TestAuditRemoteRefOnTurnError` (`3.337s`)
  - `internal/app` (7): `TestAudit2DeleteWhenPreferencesUnreadable`, `TestAudit2PartialStreamAndSaveFailure`, `TestAudit3AttachmentBudget` (3 subtests), `TestAudit3ReferencesDuringPreparation`, `TestAudit4BudgetForRevisedPDF` (2 subtests), `TestAuditRefreshAfterNewFile`, `TestAuditServiceStreamOutcomes` (2 subtests)
  - `internal/llm/multimodal` (1): `TestAudit4ReattachEditedMedia` (`0.07s`)

### 3.4 실 WebView2(`CDP`) 화면·부분 승계·레이아웃 검증 (`420 × 680` & `360 × 540`)
실 `git init`/`git commit` 저장소, Windows 파일 잠금 핸들(`FileShare.ReadWrite`, `Delete` 비허용), 실제 Wails WebView2 프로덕션 번들을 이용해 확인:
- **실행 결과**: `ok: true`, `anyOverflow: false` (**16/16** 측정 레이아웃 — `420_empty`, `420_remote_modal`, `420_remote_main`, `420_open_menu`, `420_handoff_remote`, `420_settings_git`, `420_skill_author_modal`, `420_partial_migration_banner`, `360_partial_migration_banner`, `360_settings_{model,search,skills,git,general}`, `360_remote_main`, `360_remote_modal` 전부 가로 스크롤 `0`건)
- **원격 격리·보안·모달**: `repoPolluted: false`, `patClearedAndHidden: true`, `skillRawPreserved: true`, `remoteModalClosedAfterOpen: true`, `skillModalClosedAfterSave: true`
- **실시간 부분 승계 배너 & `[승계 재시도]` 검증**:
  - `handoff_registry.json` 잠금 중 `:8443` 저장소 열기 시 모달이 정상 종료되고 `.migration-banner`가 표시됨: `"구버전 원격 기록 일부 승계 미완료 (남은 대화 0개 · 남은 인계 문서 1개) 완료: 대화 1개 · 인계 문서 0개. 잠긴 파일이나 프로세스를 해제한 뒤 배너의 [승계 재시도]를 누르거나 같은 원격 저장소를 다시 열거나 [설정 > Git > 구버전 원격 기록 복구]에서 [승계]로 재시도하세요."`
  - 잠금 해제 후 배너의 `[승계 재시도]` 클릭 시 배너가 자동 해제되고 `Doc1`, `대화 세션 관리 (1개)`(`SessionsDrawer`·`HandoffDrawer` 내 이관 대화·인계 문서 모두 실확인) 및 디스크 카운트 `oldSessLeft=0, oldDocsLeft=0, newSessCount=1, newDocsCount=1` 확인.

---

## 4. 기존 감사 불변 파일 무결성 검증 (`docs/audit/`)

`git status --short docs/audit/` 기준 기존 파일 수정 `0`건이며, 기존 `30`개 파일의 SHA-256 해시는 아래와 같이 원본 그대로 유지되었습니다:

| 파일 경로 | 크기(bytes) | SHA-256 |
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
| `docs/audit/remediation_1.md` | 24,482 | `BF1B15B925F5474D3E5D53A3C54D3D4160CBDE0A842E307B4D81A27698ECF1A1` |
| `docs/audit/remediation_2.md` | 23,291 | `B67EF5664928E2E5611ADC5E0622CACBBA3F1155C831B6056BBC99BFCD5A8C57` |
| `docs/audit/remediation_3.md` | 18,917 | `0B85CF0133E643E1ED4F8F1F06C975B3D5D42C50080C5691A99BB3F7EC16FCEA` |
| `docs/audit/remediation_4.md` | 22,131 | `622A0375268A657933079902741B2962750FB97C93FCD34CBC3A7E69391655A6` |
| `docs/audit/remediation_5.md` | 17,554 | `E45FC702FF0B04FD4DBB088F8DCC9BFEC737AE5F1839DF3F7F2046D348C87AF6` |
| `docs/audit/remediation_6.md` | 23,095 | `7399140D0D66515CFCACAB496C6760C3CA1E253D0FA0ED249DF73BD61140942F` |
| `docs/audit/remediation_7.md` | 15,263 | `6936872FA50C120C2533DC1689AC9FB7EB40F7D0D7078182EB19488742F4BDEE` |
| `docs/audit/remediation_8.md` | 13,295 | `C0AD637946A11FE69F4B278EFE43C938EF5894F5E59535AFDB395A2D7DA28196` |
