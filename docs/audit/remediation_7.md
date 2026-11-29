# Audit #7 시정 보고서 (`remediation_7.md`)

- **작성 시각**: 2026-11-29T20:38:00+09:00
- **대상 보고서**: [`docs/audit/audit_report_7.md`](audit_report_7.md) (원본 불변 유지)
- **대상 버전**: `0.6.0` (`bin/CodeMentor.exe` `23,030,272` bytes / `21.96 MiB`, SHA-256 `9B31CB7CA7CD8CB53844216DF19D30FD8C8CF097755374232701D8A91C8388AB`)

---

## 1. Audit #7 발견 항목별 대조·원인 및 시정 내역

| 항목 | 심각도 | 핵심 원인 | 시정 내용 및 핵심 위치 |
| --- | --- | --- | --- |
| `DBG-F011 / XPF-F003` | Major | `buildBaseSecurityArgsAndEnv`가 암호화 개인키 + Vault 패스프레이즈 모드에서도 `-o NumberOfPasswordPrompts=0`을 주입해 OpenSSH 10.2p1이 초기 빈 패스프레이즈 시도 후 `SSH_ASKPASS` 호출을 차단하고 `Permission denied (publickey)`로 실패 | [`internal/gitremote/runner.go`](../../internal/gitremote/runner.go#L48-L61)에서 `auth.useSSHAskPassForced == true`일 때 `-o BatchMode=no`, `-o PasswordAuthentication=no`, `-o KbdInteractiveAuthentication=no`, `-o NumberOfPasswordPrompts=1`, `-o PreferredAuthentications=publickey`를 설정하고 그 외 모든 모드는 `-o BatchMode=yes` 보존. `spec.md`·`DESIGN_DECISIONS.md`(`ADR-015`)·`CHANGELOG.md` 동기화 |
| `DBG-F012` | Major | `CloneOrOpenWithHooks`가 `.old-*` 백업을 먼저 삭제한 뒤 `saveCachedMeta`를 호출해 `.meta.json` 잠금 실패 시 새 디스크 체크아웃(`2222222`)과 구 메타(`1111111`)가 불일치하고, `openRemoteRepoUnlocked`가 검증 없이 `prevMeta`를 재마운트 | [`internal/gitremote/types.go`](../../internal/gitremote/types.go#L16-L26)에 `ErrCodeGitCacheRollbackFailed`/`ErrCacheRollbackFailed` 추가. [`internal/gitremote/mirror.go`](../../internal/gitremote/mirror.go#L355-L379)에서 `.old-*` 삭제 전 `saveCachedMeta`를 먼저 수행하고 실패 시 새 체크아웃을 `.failed-*`로 격리 후 `.old-*` 복원(복구 실패 시 `ErrCacheRollbackFailed`). [`mirror.go`](../../internal/gitremote/mirror.go#L427-L490)의 `SyncRepo`는 `fetch` 전 `prevHead`를 확보해 메타 저장 실패 시 `git reset --hard <prevHead>` 롤백. [`mirror.go`](../../internal/gitremote/mirror.go#L638-L650) `VerifyCachedMetaVersion` 추가 및 [`internal/app/git_service.go`](../../internal/app/git_service.go#L160-L173), [`git_service.go`](../../internal/app/git_service.go#L217-L223)에서 `ErrCacheRollbackFailed` 또는 메타/디스크 불일치 시 연결 해제(빈 `WorkspaceUpdatedEvent{}` 미발행) |
| `IMP-F015` | Major | `ComputeRepoKey`, `ComputeRemoteWorkspaceHash`, `RecentRemoteEntry` 중복 제거 키, Svelte `{#each}` 키가 스킴 및 비기본 포트(`:8443` vs `:9443`)를 생략해 서로 다른 서버 저장소가 동일 캐시/핸드오프/최근 레포 항목으로 충돌 | [`internal/session/config_store.go`](../../internal/session/config_store.go#L21-L66)에 `CanonicalRemoteEndpoint`·`recentRemoteEntryKey` 신설(스킴/호스트 소문자화, HTTPS `:443`·SSH `:22` 기본 포트 생략, 비기본 포트·경로 대소문자 보존, SCP `git@host:path`↔`ssh://git@host/path.git` 정규화). [`internal/gitremote/urlparse.go`](../../internal/gitremote/urlparse.go#L189-L203) `ComputeRepoKeyForURL` 및 [`internal/gitremote/mirror.go`](../../internal/gitremote/mirror.go#L218-L225), [`mirror.go`](../../internal/gitremote/mirror.go#L317) 캐시 키·URL 일치 검증 적용. [`internal/app/git_service.go`](../../internal/app/git_service.go#L276-L282) `SwitchRemoteBranch` 포트 일치 검증, [`internal/workspace/root_fs.go`](../../internal/workspace/root_fs.go#L69-L175) `ComputeRemoteWorkspaceHashForURL` 적용, [`frontend/src/components/RemoteRepoModal.svelte`](../../frontend/src/components/RemoteRepoModal.svelte#L247)·[`MessageFeed.svelte`](../../frontend/src/components/MessageFeed.svelte#L188) 리스트 키를 `(rr.url + '@' + rr.branch)`로 변경 |
| `DBG-F014` | Major | `SkillAuthorModal.svelte`의 자체 줄 단위 파서가 `metadata: {team: docs}` 등 YAML 플로우 매핑을 파싱하지 못해 `raw -> form -> raw -> save` 전환 시 `metadata`가 유실됨 | [`frontend/package.json`](../../frontend/package.json)에 `yaml` (`2.9.1`) 추가, [`frontend/src/lib/skillMarkdown.ts`](../../frontend/src/lib/skillMarkdown.ts#L158-L277) `parseRawSkillMarkdown` / `buildSkillMarkdown` (`parseYAML(..., { uniqueKeys: true })`, `stringifyYAML(..., { lineWidth: 0 })`)로 YAML 1.2 블록·플로우 스칼라/맵 및 `extraAllowedTools` 무손실 왕복 구현(`raw -> form` 전환 시 중첩 `metadata`/미지원 최상위 키는 fail-closed 거부). [`frontend/src/components/SkillAuthorModal.svelte`](../../frontend/src/components/SkillAuthorModal.svelte#L7-L125) 연동 및 [`frontend/scripts/test-skill-markdown.mjs`](../../frontend/scripts/test-skill-markdown.mjs) 단위 테스트 추가 |
| `DBG-F019` | Minor | `SkillAuthorModal.svelte` `handleSave`가 `finally { busy = false; }` 실행 전에 `try` 내부에서 `onClose()`를 호출해 부모 `App.svelte`의 `if (!skillAuthorBusy)` 닫힘 가드가 닫기 요청을 무시 | [`frontend/src/components/SkillAuthorModal.svelte`](../../frontend/src/components/SkillAuthorModal.svelte#L330-L337)에서 `finally`에서 `busy = false; onBusyChange?.(false);` 선행 해제 후 `await onSaved(savedMeta); onClose();` 호출하도록 수정. [`frontend/src/components/RemoteRepoModal.svelte`](../../frontend/src/components/RemoteRepoModal.svelte#L84-L114) `openRepo`/`confirmSSHAndRetry`에도 동일 가드 순서 적용 |

---

## 2. 상시 회귀 테스트 추가 내역

- [`internal/gitremote/gitremote_test.go`](../../internal/gitremote/gitremote_test.go):
  - `TestGitSecurityFlagsAndSSHAskPassBatchModeSplit` (갱신: `NumberOfPasswordPrompts=1`, `PreferredAuthentications=publickey` 검증)
  - `TestComputeRepoKeyForURLAndCanonicalEndpoint` (`:8443` vs `:9443`, `ssh` `:2222` vs `:2223`, HTTPS `:443` 및 SCP/SSH `:22` 정규화)
  - `TestCloneOrOpenAndSyncMetaFailureRollsBackTree` (`windows.CreateFile` `FILE_SHARE_DELETE` 제외 잠금 헬퍼 [`meta_lock_windows_test.go`](../../internal/gitremote/meta_lock_windows_test.go)로 `.meta.json` 교체 실패 시 `CloneOrOpen` 및 `SyncRepo` working tree 롤백·`VerifyCachedMetaVersion` 일치 검증)
- [`internal/app/app_test.go`](../../internal/app/app_test.go):
  - `TestAudit7StyleMetaLockRollbackAndPortIsolation` (`:9443`과 `:8443` 캐시·워크스페이스 해시·파일 격리 및 Windows 메타 잠금 실패 후 `1111111` 메타·디스크 파일 일치 재마운트 검증, 헬퍼 [`meta_lock_windows_test.go`](../../internal/app/meta_lock_windows_test.go))
- [`internal/workspace/workspace_test.go`](../../internal/workspace/workspace_test.go):
  - `TestComputeRemoteWorkspaceHashForURLPortIsolation` (`:8443` vs `:9443`, `:443` 생략 정규화, 브랜치 대소문자 보존)
- [`internal/session/session_test.go`](../../internal/session/session_test.go):
  - `TestRecentRemoteRepoPortIsolation` (`RecentRemoteRepos` `:8443`·`:9443` 분리 및 `.git` 유무 정규화 중복 제거)
- [`frontend/scripts/test-skill-markdown.mjs`](../../frontend/scripts/test-skill-markdown.mjs):
  - YAML 1.2 플로우 매핑(`metadata: {team: docs}`), 블록 매핑, `allowed-tools` 배열/문자열, 중첩 객체·미지원 키 fail-closed 거부, 무손실 직렬화 왕복 검증

---

## 3. 종합 검증 결과 (최종 수정 후 재실행 기준)

### 3.1 정적 분석 · 바인딩 · 패키지 단위/레이스 · 릴리즈 빌드
| 검증 항목 | 명령 / 환경 | 결과 | 비고 |
| --- | --- | --- | --- |
| Wails 바인딩 | `wails3 generate bindings -clean=true -ts -i` | PASS | `275 Packages, 8 Services, 72 Methods, 9 Enums, 72 Models, 15 Events` (`5.9053507s`) |
| Go 정적 검사 | `go vet ./...` | PASS | 경고 `0`건 |
| Go 단위 테스트 | `go test -count=1 ./internal/...` | PASS | `13/13` 패키지 전량 통과 |
| Go 데이터 레이스 | `CGO_ENABLED=1` (MinGW-w64 `C:\LocalDev\tools\mingw64\bin`) `go test -race -count=1 ./internal/...` | PASS | `13/13` 패키지 전량 통과, 데이터 레이스 `0`건 |
| 프론트엔드 검사 | `cd frontend; npm run check` (`svelte-check`) | PASS | `0 errors and 0 warnings` |
| 프론트엔드 단위 테스트 | `cd frontend; npm test` (`test-markdown.mjs` && `test-skill-markdown.mjs`) | PASS | `42.45ms` + `skillMarkdown.ts` PASS |
| 프론트엔드 프로덕션 빌드 | `cd frontend; npm run build` | PASS | `1,876 modules transformed`, `49.40s` |
| Windows 실행 파일 빌드 | `.\build.ps1` | PASS | `bin/CodeMentor.exe` `23,030,272` bytes (`21.96 MiB`), `ProductVersion = 0.6.0`, `FileVersion = 0.6.0`, `206.44s`, SHA-256 `9B31CB7CA7CD8CB53844216DF19D30FD8C8CF097755374232701D8A91C8388AB` |

### 3.2 Audit #1~#4 기존 회귀 프로브 17건 (격리 복사본 `cm_audit14_verify` + `-race`)
- **실행 명령**: `go test -race -count=1 -v -run '^TestAudit' ./internal/...` (`audit_1..4_functional_probes.patch` 순차 적용 후 검증 완료, 임시 디렉터리 정리)
- **결과**: **17/17 PASS** (영구 테스트 `TestAudit7StyleMetaLockRollbackAndPortIsolation` 포함 전체 PASS)
  - `internal/advisor` (9): `TestAudit2CancelWhileProcessing`, `TestAudit2NeutralIntent`, `TestAudit2EmptyRulesPin`, `TestAudit2RulesUTF8`, `TestAudit3HandoffIntent` (`4` subtests), `TestAudit4HandoffHistoryQuestion` (`3` subtests), `TestAuditInterruptedAfterFirstDelta`, `TestAuditProjectMapCount`, `TestAuditRemoteRefOnTurnError`
  - `internal/app` (7): `TestAudit2DeleteWhenPreferencesUnreadable`, `TestAudit2PartialStreamAndSaveFailure`, `TestAudit3AttachmentBudget` (`3` subtests), `TestAudit3ReferencesDuringPreparation`, `TestAudit4BudgetForRevisedPDF` (`2` subtests), `TestAuditRefreshAfterNewFile`, `TestAuditServiceStreamOutcomes` (`2` subtests)
  - `internal/llm/multimodal` (1): `TestAudit4ReattachEditedMedia`

### 3.3 Audit #7 프로브 (`audit_7_probes.patch`), OpenSSH 부정 대조군, HTTPS PAT 대조군 & 브라우저 검증
- **실행 환경**: 격리 복사본 `cm_audit7_verify` (`golang.org/x/crypto@v0.57.0`), `CM_AUDIT_RELEASE=D:\go\CodeMentor\bin\CodeMentor.exe`, `CGO_ENABLED=1` `-race`
- **Go / 실제 OpenSSH / TLS 루프백 결과**:
  - `TestAudit7SeparateServicePorts`: **PASS** (`clones=2 sameSessionNamespace=false requested=https://code.example.test:9443/org/repo.git displayed=https://code.example.test:9443/org/repo.git file=https://code.example.test:9443/org/repo.git 1111111`)
  - `TestAudit7FailedRemountKeepsVersion`: **PASS** (`initial=1111111 restoredMetadata=1111111 restoredFile=https://code.example.test/org/repo.git 1111111`)
  - `TestAudit7HTTPSPackagedPAT` (정상 HTTPS PAT 대조군): **PASS** (`TLS loopback connected=true authorizedRequests=1`)
  - `TestAudit7EncryptedKeyConnection` (실제 `ssh.exe` + `git.exe` + 패키징 `CodeMentor.exe`): **PASS** (`control=false connected=true detail=연결 성공 (ssh_key)`, `control=true connected=true detail=연결 성공 (ssh_key)`)
  - `TestAudit7EncryptedKeyNegativeControls` (실제 OpenSSH 부정 대조군 2종, 행 없이 제한 시간 내 종료 확인): **PASS**
    - `wrong_passphrase`: `ok=false latencyMs=349 msg=git@127.0.0.1: Permission denied (publickey)`
    - `unregistered_public_key`: `ok=false latencyMs=143 msg=git@127.0.0.1: Permission denied (publickey)`
- **Playwright 브라우저 프로브 (`audit7-fixture/skill-ui.cjs` + `-tags 'server,production'`)**: **PASS**
  - `audit-direct` (`modeSwitch: false`): `onDiskMetadata: true`, `bodyIntact: true`, `closedAfterSave: true`
  - `audit-block` (`modeSwitch: true`): `afterSwitchMetadata: true`, `onDiskMetadata: true`, `bodyIntact: true`, `closedAfterSave: true`
  - `audit-flow` (`modeSwitch: true`, `metadata: {team: docs}`): `afterSwitchMetadata: true`, `onDiskMetadata: true`, `bodyIntact: true`, `closedAfterSave: true`
  - `skillOnly`: `remainingInput: ""`, `enabled: true`, `calls: 1`, `skillTools: ["read_skill","read_skill_resource","propose_skill_draft"]`
  - `overflow`: `{ "344": false, "404": false }`
- **격리 WebView2(`CDP`) 실창 검증 (`420 × 680` & `360 × 540`, `run_wv2_audit7.mjs`)**: **PASS**
  - `ok: true`, `anyOverflow: false` (`14/14` 레이아웃 가로 스크롤 `0`건), `repoPolluted: false`, `patClearedAndHidden: true`, `skillRawPreserved: true`(`metadata: {team: docs}` 왕복 보존), `remoteModalClosedAfterOpen: true`, `skillModalClosedAfterSave: true`

---

## 4. 기존 감사 불변 파일 무결성 검증 (`docs/audit/`)

`git status --short docs/audit/` 기준 기존 추적 파일 변경 `0`건이며, 기존 파일 `23`개의 SHA-256 해시는 아래와 같이 원본 그대로 유지되었습니다:

| 파일 경로 | SHA-256 |
| --- | --- |
| `docs/audit/audit_report_1.md` | `0FA1BF5599C1C3C49CAA09C8D0BE396C38769E9AE525ECCB012E63C380BCDAE8` |
| `docs/audit/audit_report_2.md` | `8EED2C98691242A84013F21DC6CF2B38C4543EC4FB934DABF0C46C06174028F7` |
| `docs/audit/audit_report_3.md` | `44F3653D68CCF681F6302B927E496A9AAB2C2B9DA3D3BE708716D681F53A7045` |
| `docs/audit/audit_report_4.md` | `1A45B3E27152D96DE8AFCC027E6635F5ADC93E85C1F533FF83D245C00E24FCCC` |
| `docs/audit/audit_report_5.md` | `945D42A1982A3A0B98B5FEEF953BE546C359C35BD88E90FF63F83170A235E642` |
| `docs/audit/audit_report_6.md` | `5CE9D4C83586863A9B98745ED5D72800D05AD3C14C5F7CEB3C7B38CE4785664D` |
| `docs/audit/audit_report_7.md` | `3A69B4097C251857D6985B9CC951543728AD4B673868623A92FC78ABD5681640` |
| `docs/audit/audit_report_8.md` | `18A6AA79A85817F1E99AE02551C70FFBD4AB6EDC87011F70DDD5EB079450674D` |
| `docs/audit/evidence/audit_1_functional_probes.patch` | `FE17C179DEAE9750E1709216E26CBC4371222283EECEABDD5A48A57585A919D6` |
| `docs/audit/evidence/audit_2_functional_probes.patch` | `D85F1DFC41D5DF89034E51D5028250107263B9A6FB6252F95D930E77AD249232` |
| `docs/audit/evidence/audit_2_webview.json` | `054D40E018FADCA84F4FA3EFE0762230E31EEE49C843BFD7528033584C78965B` |
| `docs/audit/evidence/audit_3_functional_probes.patch` | `65B8D743AA3EBF84C890710BB64AAEB60240E1C1A6F7A6D40CD314CDCA126DFC` |
| `docs/audit/evidence/audit_3_webview.json` | `A4D0AF7EF657C315013BBCF500A03743EF8ED0E34C67FE925477128C1AA932FF` |
| `docs/audit/evidence/audit_4_browser.json` | `50BC99581413D9AB80062D1FC37C2D751A5619B3CB2282E7BBEA70A2E9DCB7CB` |
| `docs/audit/evidence/audit_4_functional_probes.patch` | `E7937C904DFA458011CC94DA60EA2178284AB9710E001A613100D18C3F873827` |
| `docs/audit/evidence/audit_7_browser.json` | `191784DA12E99CC27290F7EF72F0E611B36933782C3F65C5993A633037C84CF9` |
| `docs/audit/evidence/audit_7_probes.patch` | `FF24601C56A609F833338E7C2ADF521A4D88D8F5C57A7D6BB1B018FE92FAA5F0` |
| `docs/audit/remediation_1.md` | `BF1B15B925F5474D3E5D53A3C54D3D4160CBDE0A842E307B4D81A27698ECF1A1` |
| `docs/audit/remediation_2.md` | `B67EF5664928E2E5611ADC5E0622CACBBA3F1155C831B6056BBC99BFCD5A8C57` |
| `docs/audit/remediation_3.md` | `0B85CF0133E643E1ED4F8F1F06C975B3D5D42C50080C5691A99BB3F7EC16FCEA` |
| `docs/audit/remediation_4.md` | `622A0375268A657933079902741B2962750FB97C93FCD34CBC3A7E69391655A6` |
| `docs/audit/remediation_5.md` | `E45FC702FF0B04FD4DBB088F8DCC9BFEC737AE5F1839DF3F7F2046D348C87AF6` |
| `docs/audit/remediation_6.md` | `7399140D0D66515CFCACAB496C6760C3CA1E253D0FA0ED249DF73BD61140942F` |
