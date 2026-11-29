# Audit #8 시정 보고서 (`remediation_8.md`)

- **작성 시각**: 2026-11-29T21:17:00+09:00
- **대상 보고서**: [`docs/audit/audit_report_8.md`](audit_report_8.md) (원본 불변 유지)
- **대상 버전**: `0.6.0` (`bin/CodeMentor.exe` `23,084,544` bytes / `22.02 MiB`, SHA-256 `CBDAFD94CC69A7E0FB03C31DFB27ECF788380A19D00119D60EF1353E37C2C401`)

---

## 1. Audit #8 발견 항목별 대조·원인 및 시정 내역

| 항목 | 심각도 | 핵심 원인 | 시정 내용 및 핵심 위치 |
| --- | --- | --- | --- |
| `DBG-F012` | Major | `CloneOrOpenWithHooks` 및 `SyncRepo`가 `rev-parse --short=7 HEAD` 실패 또는 빈 결과 시 직전 `meta.CommitSHA`를 유지한 채 성공과 새 `SyncedAt`을 반환해 디스크 체크아웃(`2222222`)과 메타데이터 커밋(`1111111`)이 불일치 | [`internal/gitremote/mirror.go`](../../internal/gitremote/mirror.go#L311-L327)에서 클론 직후 `HEAD` 미식별 시 스왑 전 에러를 반환해 `.tmp-*`를 폐기하도록 보강. [`internal/gitremote/mirror.go`](../../internal/gitremote/mirror.go#L470-L514) `SyncRepo`는 `rollbackWorkingTree`를 도입해 `measureDirBytes`·`rev-parse --short=7 HEAD` 실패/빈 결과·`saveCachedMeta` 실패 모두 `fetch` 전 `prevHead`로 `git reset --hard` 롤백 후 오류 반환(롤백 불가 시 `ErrCacheRollbackFailed`). [`internal/app/git_service.go`](../../internal/app/git_service.go#L218-L227) `SyncCurrentRemoteRepo` 및 [`git_service.go`](../../internal/app/git_service.go#L294-L303) `SwitchRemoteBranch`는 실패 시 `VerifyCachedMetaVersion` 검증/재스캔 및 불일치·롤백실패 시 즉시 연결 해제(`setWorkspace(nil)`). [`mirror.go`](../../internal/gitremote/mirror.go#L662-L683) `LoadCachedMetaByKey` 추가 |
| `IMP-F016` | Major | `IMP-F015`의 URL 기반 캐시·워크스페이스 해시 도입 후, 구버전 `<host>/<slug>@<branch>` 해시 버킷에 저장된 대화·인계 문서가 동일 원격 저장소를 다시 열 때 승계되지 않음 | [`internal/session/session_store.go`](../../internal/session/session_store.go#L301-L407)에 `Count`, `ListWorkspaceHashes`, `MigrateWorkspace` 추가(기존 대상 덮어쓰기/중복 방지, 원자 저장 후 원본 제거). [`internal/handoff/store.go`](../../internal/handoff/store.go#L696-L904)에 `RemoteRegistryHashCounts`, `pickNonCollidingRemoteHandoffName`, `MigrateRemoteWorkspace` 추가(`DocID` 중복 건너뛰기, 파일명 충돌 시 비파괴 고유명 부여, 레지스트리 원자 이관 및 실패 시 롤백). [`internal/app/git_service.go`](../../internal/app/git_service.go#L349-L598) `mountRemoteMirror`·`migrateIdentifiableLegacyHistory`가 구버전 사이드카 메타의 정규화 URL 및 브랜치가 **모두** 일치할 때만 자동 승계(다른 포트/저장소는 격리 보존). 소유권이 모호한 고아 버킷은 보존 후 `ListLegacyRemoteHistories`·`AdoptLegacyRemoteHistory` 및 [`SettingsDrawer.svelte`](../../frontend/src/components/SettingsDrawer.svelte#L994-L1007), [`SettingsDrawer.svelte`](../../frontend/src/components/SettingsDrawer.svelte#L1971-L2000) UI에서 사용자가 확인 후 명시 승계 |
| `DBG-F014` | Major | 신규 원문 저장과 기존 확장 스킬 재열기·편집 시 Go의 `ValidateSkillDraft` / `ParseDraftFromRawMarkdown`가 `RenderSkillMarkdown`으로 알려진 필드만 재직렬화해 `x-workflow-owner` 등 확장 YAML 필드를 소실시키고, `SkillAuthorModal`이 기존 확장 스킬을 `form`으로 열어 원문을 재생성 | [`internal/skills/parser.go`](../../internal/skills/parser.go#L181-L214) `ParseSkillMarkdown`에서 `yaml.Node`로 최상위 및 `metadata` 중복 키를 거부하고 확장 필드를 허용 검증. [`internal/skills/parser.go`](../../internal/skills/parser.go#L323-L497) `normalizeRawSkillMarkdown`, `rawMatchesStructuredDraft`, `validateDraftInternal` 구현으로 `ParseDraftFromRawMarkdown` 및 `ValidateSkillDraft`가 검증된 원문 Frontmatter·확장 필드를 `RenderSkillMarkdown`으로 덮어쓰지 않고 보존. [`SkillAuthorModal.svelte`](../../frontend/src/components/SkillAuthorModal.svelte#L76-L100) 및 [`SkillAuthorModal.svelte`](../../frontend/src/components/SkillAuthorModal.svelte#L165-L185)에서 확장 키 포함 스킬은 열기 시 자동 `raw` 모드 진입 및 미수정 폼 전환 시 원문 유지 |

---

## 2. 상시 회귀 테스트 추가 내역

- [`internal/gitremote/gitremote_test.go`](../../internal/gitremote/gitremote_test.go):
  - `TestSyncRepoHeadReadbackFailureRollsBackTree` (`rev-parse --short=7 HEAD` 실패·빈 결과 롤백, 롤백 실패 시 `ErrCacheRollbackFailed`, 정상 동기화 대조)
- [`internal/skills/skills_test.go`](../../internal/skills/skills_test.go):
  - `TestSaveDraftPreservesExtendedFrontmatterAndRejectsDuplicateKeys` (신규 확장 필드 `x-workflow-owner` 원문 저장, 재조회 본문 수정 후 확장 필드 보존, 중복 YAML 키 fail-closed 차단)
- [`internal/app/app_test.go`](../../internal/app/app_test.go):
  - `TestAudit8StyleSyncHeadReadbackAndLegacyMigration` (정상/HEAD 조회 실패 롤백, `:9443` 열기 시 `:8443` 구버전 기록 비침해, `:8443` 자동 승계 및 재시도 멱등성, 모호한 고아 버킷 비자동병합 및 충돌 파일 비덮어쓰기 명시 `AdoptLegacyRemoteHistory` 검증)
- [`frontend/scripts/test-skill-markdown.mjs`](../../frontend/scripts/test-skill-markdown.mjs):
  - `x-workflow-owner: sample-owner-47` 기준 `allowUnknownKeys: false` 차단 및 `allowUnknownKeys: true` 허용 검증

---

## 3. 종합 검증 결과 (최종 수정 후 재실행 기준)

### 3.1 정적 분석 · 바인딩 · 패키지 단위/레이스 · 릴리즈 빌드
| 검증 항목 | 명령 / 환경 | 결과 | 비고 |
| --- | --- | --- | --- |
| Wails 바인딩 | `wails3 generate bindings -clean=true -ts -i` | PASS | `275 Packages, 8 Services, 74 Methods, 9 Enums, 73 Models, 15 Events` (`8.9849965s`) |
| Go 정적 검사 | `go vet ./...` | PASS | 경고 `0`건 |
| Go 단위 테스트 | `go test -count=1 ./internal/...` | PASS | `13/13` 패키지 전량 통과 |
| Go 데이터 레이스 | `CGO_ENABLED=1` (MinGW-w64 `C:\LocalDev\tools\mingw64\bin`) `go test -race -count=1 ./internal/...` | PASS | `13/13` 패키지 전량 통과, 데이터 레이스 `0`건 |
| 프론트엔드 검사 | `cd frontend; npm run check` (`svelte-check`) | PASS | `0 errors and 0 warnings` |
| 프론트엔드 단위 테스트 | `cd frontend; npm test` (`test-markdown.mjs` && `test-skill-markdown.mjs`) | PASS | `44.86ms` + `skillMarkdown.ts` PASS |
| 프론트엔드 프로덕션 빌드 | `cd frontend; npm run build` | PASS | `1,876 modules transformed`, `33.77s` |
| Windows 실행 파일 빌드 | `.\build.ps1` | PASS | `bin/CodeMentor.exe` `23,084,544` bytes (`22.02 MiB`), `ProductVersion = 0.6.0`, `FileVersion = 0.6.0`, `256.86s`, SHA-256 `CBDAFD94CC69A7E0FB03C31DFB27ECF788380A19D00119D60EF1353E37C2C401` |

### 3.2 기존 회귀 유지: Audit #1~#4 17건 & Audit #7 5사례
- **Audit #1~#4 (`-race`, 격리 복사본 `cm_audit14_v8`)**: **17/17 PASS**
  - `internal/advisor` (9): `TestAudit2CancelWhileProcessing`, `TestAudit2NeutralIntent`, `TestAudit2EmptyRulesPin`, `TestAudit2RulesUTF8`, `TestAudit3HandoffIntent` (`4` subtests), `TestAudit4HandoffHistoryQuestion` (`3` subtests), `TestAuditInterruptedAfterFirstDelta`, `TestAuditProjectMapCount`, `TestAuditRemoteRefOnTurnError`
  - `internal/app` (7): `TestAudit2DeleteWhenPreferencesUnreadable`, `TestAudit2PartialStreamAndSaveFailure`, `TestAudit3AttachmentBudget` (`3` subtests), `TestAudit3ReferencesDuringPreparation`, `TestAudit4BudgetForRevisedPDF` (`2` subtests), `TestAuditRefreshAfterNewFile`, `TestAuditServiceStreamOutcomes` (`2` subtests)
  - `internal/llm/multimodal` (1): `TestAudit4ReattachEditedMedia`
- **Audit #7 (`audit_7_probes.patch`, `-race` + 최신 `CodeMentor.exe` `CBDAFD94...` + Playwright `audit7-fixture/skill-ui.cjs`)**:
  - `TestAudit7SeparateServicePorts`: **PASS** (`clones=2 sameSessionNamespace=false requested=https://code.example.test:9443/org/repo.git`)
  - `TestAudit7FailedRemountKeepsVersion`: **PASS** (`initial=1111111 restoredMetadata=1111111`, 파일 일치)
  - `TestAudit7HTTPSPackagedPAT` (정상 대조군): **PASS** (`TLS loopback connected=true authorizedRequests=1`)
  - `TestAudit7EncryptedKeyConnection` (실 OpenSSH + 배포 EXE): **PASS** (`control=false`·`control=true` 모두 `connected=true detail=연결 성공 (ssh_key)`)
  - `audit7-fixture/skill-ui.cjs`: `audit-direct`·`audit-block`·`audit-flow` 전부 `onDiskMetadata: true`, `bodyIntact: true`, `closedAfterSave: true`, `skillOnly.calls: 1`, `overflow: {"344": false, "404": false}`

### 3.3 Audit #8 프로브 (`audit_8_probes.patch` & `audit8-fixture/skill-ui.cjs`) & WebView2 검증
- **Audit #8 Go 프로브 (`-race`, 격리 복사본 `cm_audit8_v8`)**: **2/2 PASS**
  - `TestAudit8SyncRevisionReadback/lookupFailure=false`: `reportedSuccess=true reportedCommit=2222222 mountedRevision=2222222` (**PASS**)
  - `TestAudit8SyncRevisionReadback/lookupFailure=true`: `reportedSuccess=false reportedCommit=1111111 mountedRevision=1111111` (**PASS**)
  - `TestAudit8ExistingRemoteHistory`: `sameEndpoint=true sameHash=false oldSessions=0 oldDocs=0 visibleSessions=1 visibleDocs=1` (**PASS**)
- **Audit #8 Playwright 프로브 (`audit8-fixture/skill-ui.cjs` + `-tags 'server,production'`)**: **PASS**
  - `audit-standard`: `{"wasOnRawAtSave":true,"rawContainsExpected":true,"blockedFormWarning":false,"diskRetainsExpected":true,"bodySaved":true}`
  - `audit-custom`: `{"wasOnRawAtSave":true,"rawContainsExpected":true,"blockedFormWarning":true,"diskRetainsExpected":true,"bodySaved":true}`
  - `existing`: `{"before":true,"reopened":true,"after":true,"bodyEditSaved":true}`
- **WebView2(`CDP`) 실창 레이아웃·모달 검증 (`420 × 680` & `360 × 540`, `run_wv2_audit7.mjs`)**: **PASS**
  - `ok: true`, `anyOverflow: false` (`14/14` 뷰포트 가로 스크롤 `0`건), `repoPolluted: false`, `patClearedAndHidden: true`, `skillRawPreserved: true`, `remoteModalClosedAfterOpen: true`, `skillModalClosedAfterSave: true`

---

## 4. 기존 감사 불변 파일 무결성 검증 (`docs/audit/`)

`git status --short docs/audit/` 기준 기존 파일 수정 `0`건이며, 기존 `26`개 파일의 SHA-256 해시는 아래와 같이 원본 그대로 유지되었습니다:

| 파일 경로 | SHA-256 |
| --- | --- |
| `docs/audit/audit_report_1.md` | `0FA1BF5599C1C3C49CAA09C8D0BE396C38769E9AE525ECCB012E63C380BCDAE8` |
| `docs/audit/audit_report_2.md` | `8EED2C98691242A84013F21DC6CF2B38C4543EC4FB934DABF0C46C06174028F7` |
| `docs/audit/audit_report_3.md` | `44F3653D68CCF681F6302B927E496A9AAB2C2B9DA3D3BE708716D681F53A7045` |
| `docs/audit/audit_report_4.md` | `1A45B3E27152D96DE8AFCC027E6635F5ADC93E85C1F533FF83D245C00E24FCCC` |
| `docs/audit/audit_report_5.md` | `945D42A1982A3A0B98B5FEEF953BE546C359C35BD88E90FF63F83170A235E642` |
| `docs/audit/audit_report_6.md` | `5CE9D4C83586863A9B98745ED5D72800D05AD3C14C5F7CEB3C7B38CE4785664D` |
| `docs/audit/audit_report_7.md` | `3A69B4097C251857D6985B9CC951543728AD4B673868623A92FC78ABD5681640` |
| `docs/audit/audit_report_8.md` | `E2C6E0F45B4BB00050B9E50B9068C3665C3D5163E63F5DFC9131D2EB3EB23E16` |
| `docs/audit/evidence/audit_1_functional_probes.patch` | `FE17C179DEAE9750E1709216E26CBC4371222283EECEABDD5A48A57585A919D6` |
| `docs/audit/evidence/audit_2_functional_probes.patch` | `D85F1DFC41D5DF89034E51D5028250107263B9A6FB6252F95D930E77AD249232` |
| `docs/audit/evidence/audit_2_webview.json` | `054D40E018FADCA84F4FA3EFE0762230E31EEE49C843BFD7528033584C78965B` |
| `docs/audit/evidence/audit_3_functional_probes.patch` | `65B8D743AA3EBF84C890710BB64AAEB60240E1C1A6F7A6D40CD314CDCA126DFC` |
| `docs/audit/evidence/audit_3_webview.json` | `A4D0AF7EF657C315013BBCF500A03743EF8ED0E34C67FE925477128C1AA932FF` |
| `docs/audit/evidence/audit_4_browser.json` | `50BC99581413D9AB80062D1FC37C2D751A5619B3CB2282E7BBEA70A2E9DCB7CB` |
| `docs/audit/evidence/audit_4_functional_probes.patch` | `E7937C904DFA458011CC94DA60EA2178284AB9710E001A613100D18C3F873827` |
| `docs/audit/evidence/audit_7_browser.json` | `191784DA12E99CC27290F7EF72F0E611B36933782C3F65C5993A633037C84CF9` |
| `docs/audit/evidence/audit_7_probes.patch` | `FF24601C56A609F833338E7C2ADF521A4D88D8F5C57A7D6BB1B018FE92FAA5F0` |
| `docs/audit/evidence/audit_8_browser.json` | `57397898DB4130E7AA4FA99E7DCABFEA00312AA72CFA34411314E780AE7E2BE7` |
| `docs/audit/evidence/audit_8_probes.patch` | `F5406B196FAB3BCDA8A695EB2167023C0C239E44B6B671182A14405901F771C9` |
| `docs/audit/remediation_1.md` | `BF1B15B925F5474D3E5D53A3C54D3D4160CBDE0A842E307B4D81A27698ECF1A1` |
| `docs/audit/remediation_2.md` | `B67EF5664928E2E5611ADC5E0622CACBBA3F1155C831B6056BBC99BFCD5A8C57` |
| `docs/audit/remediation_3.md` | `0B85CF0133E643E1ED4F8F1F06C975B3D5D42C50080C5691A99BB3F7EC16FCEA` |
| `docs/audit/remediation_4.md` | `622A0375268A657933079902741B2962750FB97C93FCD34CBC3A7E69391655A6` |
| `docs/audit/remediation_5.md` | `E45FC702FF0B04FD4DBB088F8DCC9BFEC737AE5F1839DF3F7F2046D348C87AF6` |
| `docs/audit/remediation_6.md` | `7399140D0D66515CFCACAB496C6760C3CA1E253D0FA0ED249DF73BD61140942F` |
| `docs/audit/remediation_7.md` | `6936872FA50C120C2533DC1689AC9FB7EB40F7D0D7078182EB19488742F4BDEE` |
