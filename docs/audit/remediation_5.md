# CodeMentor 제5차 감사 시정 및 재검증 보고서 (Remediation Report #5)

- **작성 일시:** 2026-11-29 (로컬 기준)
- **대상 버전:** `CodeMentor v0.3.0` (`windows/amd64` 단일 EXE 및 소스 트리)
- **기준 감사 보고서:** [docs/audit/audit_report_5.md](file:///d:/go/CodeMentor/docs/audit/audit_report_5.md)
- **최종 재검증 판정:** **PASS — 5차 감사 전 항목(`IMP-F008`~`IMP-F010`, `DBG-F010`, `SEC-F005`~`SEC-F007`) 시정 완료, `.\build.ps1 -Race` (`10/10` `-race` 패키지 + 프론트엔드 검증) 및 1~4차 반례 프로브 `17/17 PASS` 확인**

---

## 1. 사용자 제보 및 제5차 감사 시정 내역 (`7`건)

### 1.1 작업 폴더 상태 명료화·자동 복원 및 미연결 UI 오인 해소 (`IMP-F008`)
- **근본 원인 해결:**
  1. [config_store.go](file:///d:/go/CodeMentor/internal/session/config_store.go): `AppConfig`에 `LastWorkspace string` (`json:"lastWorkspace"`, `omitempty` 미사용)을 추가해 명시적 연결 해제(`""`)와 레거시 미설정 상태를 구분하고, `loadConfigUnlocked()`에서 `"lastWorkspace"` 키가 없는 기존 설정에 한해 1회성 마이그레이션(`recentWorkspaces[0]`)을 적용함. 또한 `SetLastWorkspace`, `RemoveWorkspacePath`, `PruneInvalidWorkspaces`를 뮤텍스 보호 하에 원자적으로 구현하고 기존 `session` 단위 테스트 계약과 충돌하지 않도록 디스크 `Stat` 호출은 `WorkspaceService` 계층에만 한정함.
  2. [workspace_service.go](file:///d:/go/CodeMentor/internal/app/workspace_service.go): `GetCurrentWorkspace()`, `RestoreLastWorkspace()`, `CloseWorkspace()` (`WorkspaceRestoreResult` 포함)를 추가해 `WorkspaceService` 계약을 `41`개 메서드로 확장. 앱 기동 시 `RestoreLastWorkspace()`가 유효한 `lastWorkspace`만 `os.OpenRoot`로 자동 재연결하고, 디스크에서 삭제/이동된 폴더는 `lastWorkspace = ""`로 비운 뒤 죽은 경로를 `recentWorkspaces`에서 자동 정리해 `ClearedReason`을 반환함. `OpenWorkspace` 역시 사전 디렉터리 실존 검증 및 실패 시 dead path 정리를 수행함.
  3. [App.svelte](file:///d:/go/CodeMentor/frontend/src/App.svelte), [WorkspaceStrip.svelte](file:///d:/go/CodeMentor/frontend/src/components/WorkspaceStrip.svelte), [MessageFeed.svelte](file:///d:/go/CodeMentor/frontend/src/components/MessageFeed.svelte), [Composer.svelte](file:///d:/go/CodeMentor/frontend/src/components/Composer.svelte):
     - `bootstrapState()`가 시작 시 `RestoreLastWorkspace()`를 호출해 유효 폴더는 즉시 연결하고, 부재/해제 시 `clearWorkspaceUIState()`로 빈 상태를 유지하며 상단에 사유 배너만 안내.
     - `WorkspaceStrip`에 연결 상태 녹색 점 + `해제`(`CloseWorkspace`) 버튼을 추가하고 미연결 문구를 `"연결된 폴더 없음"`으로 명료화(`360px` 폭 레이아웃 overflow 0).
     - `MessageFeed`는 `!hasWorkspace`일 때만 검증된 `"최근 사용한 폴더 (클릭하여 연결)"` 목록을 노출.
     - `Composer`는 `!hasWorkspace` 상태에서 `새 대화` 버튼과 `<textarea>`를 비활성화해 미연결 상태에서 대화가 가능한 것처럼 보이는 오인을 제거.

### 1.2 메인 화면 Vault 복구 배너 노출 (`IMP-F009`)
- [App.svelte](file:///d:/go/CodeMentor/frontend/src/App.svelte)와 [MessageFeed.svelte](file:///d:/go/CodeMentor/frontend/src/components/MessageFeed.svelte)를 연결해 `ERR_VAULT_UNREADABLE` (`vaultCorruptError`) 발생 시 메인 화면 상단에도 즉시 경고 배너와 `설정에서 복구` CTA를 노출함.

### 1.3 CSS 토큰·고아 Wails 옵션·Anthropic `*bool` 및 문서 드리프트 정렬 (`IMP-F010`)
- [tokens.css](file:///d:/go/CodeMentor/frontend/src/styles/tokens.css): `WorkspaceStrip.svelte` 및 `VisualZoomModal.svelte`에서 참조하던 `--shadow-elevated` CSS 변수 정의 추가.
- [main.go](file:///d:/go/CodeMentor/main.go): 미연결 드롭 핸들러 정리 차원에서 `EnableFileDrop: false`로 정렬.
- [anthropic_catalog.go](file:///d:/go/CodeMentor/internal/llm/catalog/anthropic_catalog.go): `Capabilities.{Vision,PDF,ToolUse,Thinking}`를 `*bool`로 변경해 API가 명시적 `false`를 반환한 경우 기본값 `true`를 정확히 덮어쓰도록 수정.
- [spec.md](file:///d:/go/CodeMentor/spec.md), [designs.md](file:///d:/go/CodeMentor/designs.md), [audit_roadmap.md](file:///d:/go/CodeMentor/audit_roadmap.md), [BUILD_GUIDE.md](file:///d:/go/CodeMentor/BUILD_GUIDE.md): `wails.yaml` → `build/config.yml`, `WorkspaceService` 메서드 수 `38` → `41`, `VisualZoomModal` z-index `80/85`, `BUILD_GUIDE.md` `v0.3.0`·`prompt_profiles.json`·`AttachApp`·Vite 포트 `9245` 동기화.

### 1.4 동시성 가드, 루트 실시간 접근 검증 및 프론트엔드 상태 일관성 (`DBG-F010`)
- [bootstrap.go](file:///d:/go/CodeMentor/internal/app/bootstrap.go): `hasActiveRuns()` 추가 및 `setWorkspace` 자기 자신 덮어쓰기 가드(`old != ws`).
- [root_fs.go](file:///d:/go/CodeMentor/internal/workspace/root_fs.go): `VerifyRootAccessible()` (`os.Stat`, `w.root.Stat(".")`, `os.SameFile`) 추가.
- [workspace_service.go](file:///d:/go/CodeMentor/internal/app/workspace_service.go) & [chat_service.go](file:///d:/go/CodeMentor/internal/app/chat_service.go): 활성 실행 중 `SelectWorkspace`/`OpenWorkspace`/`CloseWorkspace` 차단; `RescanWorkspace`, `GetWorkspaceTree`, `PreviewFileMetaForModel`, `SendMessage`에서 `VerifyRootAccessible()` 실패 시 즉시 `disconnectStaleWorkspace` 호출 및 오류 반환; `GetWorkspaceTree`의 `_ = ws.Rescan()` 오류 삼킴 제거 및 디스크 재스캔 오류 전파 유지(`IMP-F003` 호환).
- [App.svelte](file:///d:/go/CodeMentor/frontend/src/App.svelte) & 서랍 컴포넌트들: `workspaceOpSeq`/`inManualWorkspaceTransition`/`lastManualSync` 가드로 `EventWorkspaceUpdated`와 수동 초기화(`applyOpenedWorkspace`/`rescanWorkspace`) 간 중복 스캔·경합 해소, `Promise.allSettled` 기반 부분 실패 분리 처리, 세션 로드 fallback 루프, [HandoffDrawer.svelte](file:///d:/go/CodeMentor/frontend/src/components/HandoffDrawer.svelte)·[FilesDrawer.svelte](file:///d:/go/CodeMentor/frontend/src/components/FilesDrawer.svelte)·[WorkspaceStrip.svelte](file:///d:/go/CodeMentor/frontend/src/components/WorkspaceStrip.svelte)의 `workspaceHash` 전환 시 로컬 상태 초기화, [SettingsDrawer.svelte](file:///d:/go/CodeMentor/frontend/src/components/SettingsDrawer.svelte) `fetchModels()` 내 `SavePreferences` 반환 `AppConfig` 상위 동기화 반영.

### 1.5 XLSX 열 인덱스 OOM DoS 방어 (`SEC-F005`)
- [office_extract.go](file:///d:/go/CodeMentor/internal/llm/multimodal/office_extract.go): `MaxXlsxColsPerRow = 256` 및 Excel 표준 최대 열 `maxExcelColIndex = 16384` (`XFD`) 상한을 도입하고 `parseColumnIndex(cellRef) (int, error)`가 4글자 이상(`ZZZZZ1`) 또는 `XFD` 초과(`XFE1`) 열 참조에 대해 `ErrArchiveLimit` 오류를 반환하며, `256`열 초과 유효 셀은 행 확장을 중단하고 `# [truncated after 256 columns]` 주석을 기록함.

### 1.6 Markdown 링크 스킴·Mermaid `bindFunctions`·Chart.js 옵션 정화 (`SEC-F006`)
- [markdown.ts](file:///d:/go/CodeMentor/frontend/src/lib/markdown.ts): `isSafeHref`에서 `/`·`\\`·스킴 없는 상대/프로토콜-상대 URL(`//evil.example`)을 차단하고 `#` 내부 앵커와 `http:`/`https:`/`mailto:`만 허용함.
- [richRender.ts](file:///d:/go/CodeMentor/frontend/src/lib/richRender.ts): DOMPurify 이후 `bindFunctions(container)` 호출 제거, `spec.options` 평면 객체 검증, `devicePixelRatio` `[1, 2]` 클램핑 적용.

### 1.7 `.gitignore` 안전 열기 및 크기 제한 (`SEC-F007`)
- [scanner.go](file:///d:/go/CodeMentor/internal/workspace/scanner.go): `.gitignore` 열기 전 `w.root.Lstat(".gitignore")`·`f.Stat()`·`os.SameFile`·`isReparseOrSymlink`·일반 파일 검증과 `io.LimitReader(f, maxGitIgnoreBytes)`(`512 KiB`)를 적용함.

---

## 2. 문서 기준선 동기화 요약

- [spec.md](file:///d:/go/CodeMentor/spec.md): §8(`build/config.yml`), §10.3(`MaxXlsxColsPerRow = 256` / `XFD`), §10.4(`isSafeHref`·Mermaid·Chart 보안), §11.2(`WorkspaceRestoreResult`, `LastWorkspace`), §11.3(`5` 서비스/`41` 메서드), §12.2~12.3, §14.1 갱신 완료.
- [designs.md](file:///d:/go/CodeMentor/designs.md): §3.2(`VisualZoomModal` `80/85`), §4(`--shadow-elevated`), §5~6(`WorkspaceStrip` 연결 점·`해제`·`"연결된 폴더 없음"`, `MessageFeed` 금고 복구 배너·`!hasWorkspace` 최근 폴더, `Composer` 미연결 비활성화) 갱신 완료.
- [audit_roadmap.md](file:///d:/go/CodeMentor/audit_roadmap.md), [BUILD_GUIDE.md](file:///d:/go/CodeMentor/BUILD_GUIDE.md): 메서드 수(`41`), `build/config.yml`, `v0.3.0`, `AttachApp`, `EnableFileDrop: false`, Vite 포트 `9245` 반영 완료.

---

## 3. 최종 검증 증빙 (마지막 코드 수정 이후 재실행)

### 3.1 `.\build.ps1 -Race` 전체 파이프라인

| 검증 단계 | 실행 명령 / 도구 | 실제 관측 결과 |
| --- | --- | --- |
| 프론트엔드 타입 체크 | `npm run check` (`svelte-check --tsconfig ./tsconfig.json`) | **PASS** — `svelte-check found 0 errors and 0 warnings` |
| 프론트엔드 Markdown/보안 테스트 | `npm test` (`node --experimental-strip-types ./scripts/test-markdown.mjs`) | **PASS** — `markdown.ts + DOMPurify(jsdom) verification PASS (36.80ms for tricky fences)` |
| 프론트엔드 프로덕션 번들 | `npm run build` (`vite v8.4.0`) | **PASS** — `✓ 1792 modules transformed`, `✓ built in 18.01s` (`wails3 build` 내 재빌드 `✓ built in 8.33s`) |
| Go 정적 분석 | `go vet ./...` | **PASS** — 경고/오류 `0` (종료 코드 `0`) |
| Go 전체 `-race` 테스트 | `go test -race -count=1 ./internal/...` | **PASS (`10/10` 패키지)** — `advisor 3.690s`, `app 6.756s`, `handoff 1.914s`, `llm 2.292s`, `llm/catalog 2.445s`, `llm/multimodal 5.225s`, `llm/providers 2.580s`, `secret 1.898s`, `session 2.085s`, `workspace 2.428s` |
| Wails 바인딩 및 단일 EXE 빌드 | `wails3 build` (`.\build.ps1 -Race`, `amd64`) | **PASS** — `Processed: 264 Packages, 5 Services, 41 Methods, 8 Enums, 44 Models, 10 Events in 2.8393884s.`; `bin\CodeMentor.exe` (`20,899,840 bytes` / `19.93 MiB`, SHA-256 `CF959143AFAC953E0F9C72CD598100E18DF10E6005B95C754803B3CC708E2E48`, `ProductVersion 0.3.0`, `FileVersion 0.3.0`, 총 `77.73s`) |

### 3.2 격리 사본 1~4차 반례 프로브 회귀 검증 (`17/17 PASS`)

임시 사본(`D:\go\_codementor_probe_tmp_5`)에 원형 패치 `audit_1..4_functional_probes.patch` 4종을 모두 적용하고 `go test -race -count=1 -v -run '^TestAudit' ./internal/advisor ./internal/app ./internal/llm/multimodal` 실행 후 임시 폴더를 삭제해 회귀 `0`건을 확인함(`advisor 3.086s`, `app 4.433s`, `multimodal 2.034s`, 종료 코드 `0`).

> 참고: 중간 1차 점검에서 `GetWorkspaceTree`에 `HasScanned()` 생략 최적화를 넣었을 때 `TestAuditRefreshAfterNewFile`이 실패해 즉시 생략 분기를 제거하고 디스크 재스캔·오류 전파 계약을 복원한 뒤 `17/17 PASS` 및 `.\build.ps1 -Race`를 재통과함.

| 차수 · 테스트 | 관측 결과 | 판정 |
| --- | --- | --- |
| 1차 · `TestAuditInterruptedAfterFirstDelta` | `delta chars=13; returned chars=13; cancelled=true` | **PASS** (`0.00s`) |
| 1차 · `TestAuditProjectMapCount` | `map=1083 composed=3702 reportedArithmetic=4785 usable=3980 providerCalls=1 err=<nil>` | **PASS** (`0.01s`) |
| 1차 · `TestAuditRemoteRefOnTurnError` | `upload finalizations=1; stream calls=1; cleanup calls=0; returned refs=1` | **PASS** (`0.03s`) |
| 1차 · `TestAuditRefreshAfterNewFile` | `tree entries after refresh=1, search matches=1, files after reopen=1` | **PASS** (`0.03s`) |
| 1차 · `TestAuditServiceStreamOutcomes` | `overload=false` & `overload=true` 모두 PASS | **PASS** (`0.24s`) |
| 2차 · `TestAudit2NeutralIntent` | PASS | **PASS** (`0.00s`) |
| 2차 · `TestAudit2CancelWhileProcessing` | `upload finalizations=1; stream calls=0; cleanup calls=0; returned refs=1; err=context canceled` | **PASS** (`0.07s`) |
| 2차 · `TestAudit2EmptyRulesPin` | `first rules bytes=0; second contains later rule=false` | **PASS** (`0.01s`) |
| 2차 · `TestAudit2RulesUTF8` | `27001`/`35192` bytes, `rule files=1, result valid UTF8=true` | **PASS** (`0.04s`) |
| 2차 · `TestAudit2DeleteWhenPreferencesUnreadable` | `delete success=false, session preserved=true` | **PASS** (`0.08s`) |
| 2차 · `TestAudit2PartialStreamAndSaveFailure` | PASS | **PASS** (`0.11s`) |
| 3차 · `TestAudit3HandoffIntent` | `4/4` 하위 케이스 PASS | **PASS** (`0.00s`) |
| 3차 · `TestAudit3AttachmentBudget` | `short.txt`(`1264`/`2304`), `notes.txt`(`1969`/`2304`), `minutes.docx`(`3829`/`2304` 차단·`network=0`) | **PASS** (`0.36s`) |
| 3차 · `TestAudit3ReferencesDuringPreparation` | `issued=2 persisted_while_processing=2 persisted_after_cancel=2 provider_chat_or_poll=0` | **PASS** (`0.21s`) |
| 4차 · `TestAudit4HandoffHistoryQuestion` | `3/3` 하위 케이스 PASS | **PASS** (`0.01s`) |
| 4차 · `TestAudit4BudgetForRevisedPDF` | `replaced=false`(`1511`/`2304`), `replaced=true`(`2919`/`2304` 차단·`provider=0`) | **PASS** (`0.23s`) |
| 4차 · `TestAudit4ReattachEditedMedia` | `same byte length=1644; uploads=2` | **PASS** (`0.08s`) |

### 3.3 신규 제5차 감사 회귀 테스트 추가
- [session_test.go](file:///d:/go/CodeMentor/internal/session/session_test.go): `TestLastWorkspacePersistenceAndLegacyMigration` (`LastWorkspace` 빈 값 보존, 1회성 레거시 마이그레이션, `SetLastWorkspace`, `RemoveWorkspacePath`, `PruneInvalidWorkspaces`)
- [workspace_test.go](file:///d:/go/CodeMentor/internal/workspace/workspace_test.go): `TestVerifyRootAccessibleAndGitIgnoreSafety` (`VerifyRootAccessible` 실존·식별자 검증, `512 KiB` 초과 `.gitignore` 바운드 및 비일반 `.gitignore` 스킵)
- [app_test.go](file:///d:/go/CodeMentor/internal/app/app_test.go): `TestWorkspaceRestoreClosePruneAndLiveGuards` (자동 복원, `CloseWorkspace` 후 비연결 유지·유효 이력 보존, 삭제 폴더 정리 및 `ClearedReason`, 활성 실행 중 차단, 스탈 핸들 `GetWorkspaceTree`/`SendMessage` 자동 해제)
- [multimodal_test.go](file:///d:/go/CodeMentor/internal/llm/multimodal/multimodal_test.go): `TestExtractXlsxRejectsExcessiveColumnRefAndCapsWidth` (`ZZZZZ1`/`XFE1` `ErrArchiveLimit`, `KN1` `256`열 상한)
- [catalog_test.go](file:///d:/go/CodeMentor/internal/llm/catalog/catalog_test.go): `TestAnthropicCapabilitiesExplicitFalseRespected`
- [test-markdown.mjs](file:///d:/go/CodeMentor/frontend/scripts/test-markdown.mjs): `/`, `//evil.example`, 상대 경로 차단 vs `#`·`https:`·`mailto:` 허용 및 `richRender.ts` 정적 보안 점검

### 3.4 기존 `1~4`차 감사 문서 및 증빙 `14`개 파일 원형 무결성 확인

| 파일 경로 | SHA-256 (`remediation_4.md §3.4` 대조 결과) | 상태 |
| --- | --- | --- |
| `docs/audit/audit_report_1.md` | `0FA1BF5599C1C3C49CAA09C8D0BE396C38769E9AE525ECCB012E63C380BCDAE8` | 원형 보존 |
| `docs/audit/audit_report_2.md` | `8EED2C98691242A84013F21DC6CF2B38C4543EC4FB934DABF0C46C06174028F7` | 원형 보존 |
| `docs/audit/audit_report_3.md` | `44F3653D68CCF681F6302B927E496A9AAB2C2B9DA3D3BE708716D681F53A7045` | 원형 보존 |
| `docs/audit/audit_report_4.md` | `1A45B3E27152D96DE8AFCC027E6635F5ADC93E85C1F533FF83D245C00E24FCCC` | 원형 보존 |
| `docs/audit/remediation_1.md` | `BF1B15B925F5474D3E5D53A3C54D3D4160CBDE0A842E307B4D81A27698ECF1A1` | 원형 보존 |
| `docs/audit/remediation_2.md` | `B67EF5664928E2E5611ADC5E0622CACBBA3F1155C831B6056BBC99BFCD5A8C57` | 원형 보존 |
| `docs/audit/remediation_3.md` | `0B85CF0133E643E1ED4F8F1F06C975B3D5D42C50080C5691A99BB3F7EC16FCEA` | 원형 보존 |
| `docs/audit/evidence/audit_1_functional_probes.patch` | `FE17C179DEAE9750E1709216E26CBC4371222283EECEABDD5A48A57585A919D6` | 원형 보존 |
| `docs/audit/evidence/audit_2_functional_probes.patch` | `D85F1DFC41D5DF89034E51D5028250107263B9A6FB6252F95D930E77AD249232` | 원형 보존 |
| `docs/audit/evidence/audit_2_webview.json` | `054D40E018FADCA84F4FA3EFE0762230E31EEE49C843BFD7528033584C78965B` | 원형 보존 |
| `docs/audit/evidence/audit_3_functional_probes.patch` | `65B8D743AA3EBF84C890710BB64AAEB60240E1C1A6F7A6D40CD314CDCA126DFC` | 원형 보존 |
| `docs/audit/evidence/audit_3_webview.json` | `A4D0AF7EF657C315013BBCF500A03743EF8ED0E34C67FE925477128C1AA932FF` | 원형 보존 |
| `docs/audit/evidence/audit_4_browser.json` | `50BC99581413D9AB80062D1FC37C2D751A5619B3CB2282E7BBEA70A2E9DCB7CB` | 원형 보존 |
| `docs/audit/evidence/audit_4_functional_probes.patch` | `E7937C904DFA458011CC94DA60EA2178284AB9710E001A613100D18C3F873827` | 원형 보존 |

---

## 4. 잔존 리스크 및 미검증 범위

- [spec.md §18](file:///d:/go/CodeMentor/spec.md) 수용 리스크(`RISK-01` ~ `RISK-04`) 기준 유지.
- **본 5차 감사에서 미실행된 범위:**
  - 실제 데스크톱 Microsoft Edge WebView2 GUI 창 육안 인터랙션(금번 검증은 Go 백엔드 헤드리스 `-race` 통합 테스트, `17`종 반례 프로브, `svelte-check`, `jsdom+DOMPurify` 테스트 및 `wails3 build`까지 실행; 실창 렌더링·실유료 API 키 라이브 E2E 및 `windows/arm64` 실기는 미실행).
  - 비관리자 Windows OS 파일 심볼릭 링크 생성 권한 제약 구간(`TestSymlinkEscapeBlockedByOsRoot`는 비특권 환경에서 스킵되며 디렉터리 Junction 정션 차단은 통과함).
