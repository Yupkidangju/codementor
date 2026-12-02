# CodeMentor 15차 감사 시정 기록 (Remediation #15)

- **작성일**: 2026-12-02
- **기준 커밋 (수정 전 Clean HEAD)**: `56723aef59dc092cdb9e6977015c2f3ea28f910a` (`v0.8.1`)
- **감사 원본 기준 문서 (무변조 확인)**:
  - `docs/audit/audit_report_15.md` (SHA-256: `3A5DDC332DA849439EF6B97D1EEA9C55C3E04F26DCB1287FE71391A101F2EF28`)
  - `docs/audit/ui_improvement_proposal_15.md` (SHA-256: `B607D2446D2A50D4A55FCBA5863186A2C3B060EF89B6E0D0171DC86E2EE39C69`)
- **시정 범위**: `audit_report_15.md` 전 10건(`Critical 1`, `Major 7`, `Minor 2`) 및 `ui_improvement_proposal_15.md` 제안 B 통합.

---

## 1. 감사 지적 항목별 시정 및 전후 비교 요약

| ID | 심각도 | 원인군 및 결함 요약 | 주요 수정 파일·심볼 | 수정 전 실패 조건 | 수정 후 검증 결과 및 정상 대조군 |
| --- | --- | --- | --- | --- | --- |
| `A15-DBG-001` | Critical | 스킬 덮어쓰기 저장 시 미전송(`nil`/부분) 리소스 및 읽기 전용 `scripts/` 유실 | `internal/skills/types.go` (`DeleteResources`, `ReplaceAllResources`), `internal/skills/parser.go` (`normalizeDeletableResourceRelPath`, `validateDeleteResourcesList`), `internal/skills/author.go` (`RefineDraft`), `internal/skills/store.go` (`collectPreservedSkillResources`, `SaveDraft`, `ImportFromPath`), `SettingsDrawer.svelte` (`editSkill`), `App.svelte` (`openSkillAuthor`), `SkillAuthorModal.svelte` (`deletedResources`), `internal/skills/skills_test.go` | 메타데이터·본문만 수정 저장(`resources: null`) 또는 LLM 다듬기 시 기존 `references/`·`assets/`·`scripts/`가 통째로 삭제됨 | `SaveDraft(overwrite=true && !ReplaceAllResources)`가 `*os.Root` 기반으로 기존 검증 리소스·`scripts/`를 보존·병합하고 `DeleteResources`만 선택 삭제, 병합 충돌 시 `FIN-F003` 원자성 유지(`ImportFromPath`는 `ReplaceAllResources=true` 유지). `TestSaveDraftPreservesExistingResourcesAndSupportsExplicitDelete` 포함 `internal/skills` 7종 PASS (`0` skip) |
| `A15-SEC-001` | Major | `.gitignore` 중간 globstar(`/**/`) 미지원 및 64 KiB 초과 줄에서 `bufio.Scanner` 조기 중단 | `internal/workspace/filter.go` (`parseGitIgnoreRules` `bufio.Reader`, `matchGitIgnoreSegmentsDP`), `internal/workspace/workspace_test.go` | `private/**/hidden.txt` 깊이에 따라 누락, 70,000B 주석 뒤 `secret_after_comment.txt` 파싱 중단 | `private/hidden.txt`·`private/a/hidden.txt`·`private/a/b/hidden.txt` 및 장문 `#` 주석 뒤 규칙 차단(`ReadFileLines`/`InspectAttachment`/`SearchText` 모두 `ErrDeniedPath`), 대조군 `private/a/allowed.txt`·`public/hidden.txt`·`!neg/keep/drop.txt` 정상 허용 |
| `A15-SEC-002` | Major | `512 KiB`/`256`개/`2 MiB`/64 KiB 비주석 줄 한도 초과·오류 scope가 무검증 상태로 인덱싱/직접 읽기 허용 | `internal/workspace/filter.go` (`GitIgnoreMatcher` 미검증 scope 추적, `WarningSummary`), `internal/workspace/root_fs.go` (`WorkspaceSummary.GitIgnoreWarning`, `openSafeRegularFileOpts`), `internal/workspace/scanner.go` (`inspectGitIgnoreScope`, `ensureGitIgnoreVerifiedForPath`, `Rescan`, `FindEntry`), `internal/workspace/reader.go` (`SearchTextWithOptions`, `isUnverifiedScope`), `FilesDrawer.svelte`, `WorkspaceStrip.svelte` | 257번째 `.gitignore`(`p256`) 또는 512 KiB 초과 `.gitignore`가 경고 없이 통과되어 비밀 파일 노출 | 한도 초과·리파스·비주석 >64 KiB 줄·읽기 오류 scope는 Fail-Closed(`p256`·대용량 루트 하위 트리 인덱스 제외, 직접 읽기/첨부/검색 `ErrDeniedPath` 차단, `GitIgnoreWarning` UI 배너 노출), 조기 인덱스 중단 시 온디맨드 조상 검증. 대조군 `p255/allowed.txt` 정상 접근, `internal/workspace` 18종 PASS |
| `A15-DBG-002` | Major | 세션·첨부·제공자 모델 목록 비동기 응답 역전 시 최신 UI 상태 오염 | `frontend/src/lib/asyncGuard.ts` (`isSessionOpCurrent`, `shouldApplyModelFetch`), `App.svelte` (`sessionOpSeq`, `attachmentOpSeq`, `loadSession`/`createNewSession`/`deleteSession`/`refreshSessionAndList`/`addAttachment`/`removeAttachment`/`refreshPreviewMeta`/`onChatDone`/`applyOpenedWorkspace`), `SettingsDrawer.svelte` (`modelFetchSeq`, `switchProvider`, `fetchModelsInternal`), `frontend/scripts/test-async-state.mjs` | 느린 `loadSession(A)`·`addAttachment`·`FetchModels(P1)`이 뒤늦게 도착해 최신 선택과 `selectedModelID` 덮어씀 | 단조 시퀀스/소유권 가드로 역전 응답 UI 반영 차단(`onCacheUpdated` 백그라운드 캐시 저장은 유지), 단일 순차 요청 대조군 정상 동작. `test-async-state.mjs` (`FE-PROBE-01`/`02`/`04`) PASS |
| `A15-DBG-003` | Major | Hand-off 비동기 읽기 역전, 저장 중 이탈, 미저장 초안 무경고 폐기 | `frontend/src/lib/asyncGuard.ts` (`isHandoffDirty`, `shouldApplyHandoffRead`, `resolveHandoffNav`), `frontend/src/components/HandoffDrawer.svelte` (`editorGen`, `pendingNavAction`, `disabled={saving}`, `.confirm-bar`), `frontend/scripts/test-async-state.mjs` | `ReadHandoffDoc` 지연 응답이 `+ 새 문서` 화면을 덮어쓰거나 미저장 편집 중 `목록`/`닫기` 시 경고 없이 손실 | `editorGen` 만료 가드로 지연 읽기 차단, `saving` 중 네비/백드롭 잠금, dirty 상태에서 인라인 확인 바(`계속 편집` / `변경 버리기`) 요구. `test-async-state.mjs` (`FE-PROBE-06`) PASS |
| `FIN-F012 — Re-audit #1` | Major | 수식 장식 기호(`\hat`, `\bar`, `\overline`, `\vec` 등) 및 미지원 명령 `\` 누락 | `internal/export/docx_math.go` (`<m:acc>`, `<m:bar>`, `default` `\` 보존), `internal/llm/multimodal/office_extract.go` (`decodeDocxOMMLElement` `acc`/`bar`), `frontend/src/lib/mathFormat.ts` (`formatTexSegment`), `export_test.go`, `multimodal_test.go`, `test-export.mjs` | `\hat{x}`→`x`, `\overline{x+y}`→`x+y`, `\customop{w}`→`customop`로 수학적 의미 소실 | DOCX OOXML `<m:acc>`·`<m:bar>` 생성 및 `ExtractDocx` 왕복(`hat(x)`, `bar(y)`, `overline(x+y)`, `underline(u)`, `vec(v)`), 미지원 명령 `\` 보존, 평문 변환 일치 및 Word 16.0 COM `OMaths=7` 검증. `internal/export` 9종·`internal/llm/multimodal` 19종·`test-export.mjs` PASS |
| `A15-DBG-005` | Major | CDP `readLoop` 내 `concurrentSem` 16 슬롯 블로킹으로 인한 콜백 RPC 데드락 | `internal/browser/cdp.go` (`ErrCDPEventQueueOverflow`, `concurrentCh` cap `256` + `16` 워커 풀 `concurrentEventLoop`, `abortWithError`), `internal/browser/browser_test.go` (`TestCDPClientDecoupledWorkerPoolBurstAndOverflow`) | 동시 `Fetch.requestPaused` 17건 이상 유입 시 17번째에서 `readLoop`가 정지해 `Call()` 응답 수신 불가 | `readLoop` 비블로킹 큐(`256`) + 고정 워커 풀(`16`) 분리로 `burst_1`, `burst_16`, `burst_17`, `burst_48` 모두 수십 ms 내 완료, 포화(`320`건) 시 Fail-Closed(`ErrCDPEventQueueOverflow`). `internal/browser` 9종 PASS (`24.845s`) |
| `A15-DBG-004` | Major | 한국어 IME 조합 중 `Enter` 입력 시 미완성 음절 조기 전송 | `frontend/src/lib/composerKeyGuard.ts` (`isIMEComposingKeyEvent`), `frontend/src/components/Composer.svelte` (`oncompositionstart`/`oncompositionend`/`onblur` + `handleKeyDown` 최상단 가드), `frontend/scripts/test-async-state.mjs` | 한글 조합 중 `Enter` 또는 `keyCode === 229`·`key === 'Process'`에서 멘션 선택/전송 실행 | 조합 중 4가지 조건 모두 `0`회 전송 및 입력 유지, 확정 후 `Enter` `1`회 전송, `Shift+Enter` 줄바꿈 정상 동작 (`test-async-state.mjs` 및 실 Edge Chromium CDP 검증 PASS) |
| `A15-IMP-002` | Minor | 문서·빌드·패키지 버전 및 서비스 메서드 수·Node 기준 불일치 | `spec.md`, `BUILD_GUIDE.md`, `build.ps1`, `README.md`, `IMPLEMENTATION_SUMMARY.md`, `CHANGELOG.md`, `frontend/package.json` | `BUILD_GUIDE`/`README`/`package.json`의 Node 하한·버전·`npm test` 스크립트 및 `GitService` 메서드 문서 누락 | Node `>=22.22.2`(`24+` 권장), `0.8.1`, Wails `3.1.0`, `10 서비스 / 85 메서드 / 17 이벤트 / 90 모델 / 13 열거형`, `GitService` 2개 메서드(`ListLegacyRemoteHistories`, `AdoptLegacyRemoteHistory`)·`test-mermaid-repair.mjs`·`test-async-state.mjs` 동기화 |
| `A15-IMP-001` | Minor | 상단 크롬 및 설정 드로어 정보 밀도·긴 모델 ID 가독성 저하 (UI 제안 B) | `designs.md`, `HeaderBar.svelte`, `WorkspaceStrip.svelte`, `ChatControlTelemetryBar.svelte`, `SettingsDrawer.svelte` | 360~420px 폭에서 영문 대문자·이모지·5줄 스택과 `370px` 설정 드로어·잘린 모델 ID로 가독성 저하 | 제안 B(`파일/문서/대화/설정 + Pin`, `정보 ▾` 토글, 모델 select + `ID ▾`, `대화 옵션 ▾` 팝오버, `480px`/3×2 설정 탭·전체 모델 ID 표시) 병합 적용 + `.model-select` 생략·`.ws-gitignore-warn`·3×2 구분선 보완 |

---

## 2. UI 제안 B 패치 병합 및 기능·보안 회귀 대조

`docs/audit/evidence/audit_15/ui/codementor_ui_redesign_proposal.patch` 적용 전후로 `SettingsDrawer.svelte`의 기능·보안 수정이 덮어씌워지지 않았음을 직접 확인했습니다.
- 패치 대상 Hunk는 `HeaderBar.svelte`, `WorkspaceStrip.svelte`, `ChatControlTelemetryBar.svelte`와 `SettingsDrawer.svelte`의 모델 선택/전체 ID 블록(`#settings-model-identity`) 및 CSS(`.drawer`, `.settings-tabs`, `.settings-tab`, `.card-head`)에 한정됩니다.
- `SettingsDrawer.svelte` 내 Phase 1(`SkillResourceMeta` 전달 `editSkill`, L776) 및 Phase 3(`shouldApplyModelFetch` / `modelFetchSeq` / `switchProvider` / `fetchModelsInternal`, L28·L339~L483) 코드는 모두 손상 없이 유지되었습니다.
- 추가 보완:
  - `ChatControlTelemetryBar.svelte`: `.model-select`에 `overflow: hidden; text-overflow: ellipsis; white-space: nowrap;` 적용해 86자 모델 ID 선택 상태에서도 `ID ▾` 버튼을 밀어내지 않도록 보장.
  - `WorkspaceStrip.svelte`: `#workspace-details` 내부에 `workspace.gitIgnoreWarning` 경고 블록(`.ws-gitignore-warn`) 추가.
  - `SettingsDrawer.svelte`: `@media (max-width: 400px)` 3×2 탭 그리드 상단 행 하단 경계선(`nth-child(-n+3)`) 추가.

---

## 3. 문서 선행 갱신 내역

- `spec.md`: `10 서비스 / 85 메서드 / 17 이벤트`, `SkillDraft.DeleteResources`/`ReplaceAllResources`(`A15-DBG-001`), `WorkspaceSummary.GitIgnoreWarning` 및 `.gitignore` `/**/`·긴 `#` 주석·Fail-Closed 정책(`A15-SEC-001`, `A15-SEC-002`), 수식 악센트·CDP 디커플링·비동기 선택/Hand-off·IME 조합 가드 계약 반영.
- `designs.md`: UI 제안 B 기반 상단 구조·`SettingsDrawer` 3×2 탭 및 전체 모델 ID·`HandoffDrawer` dirty/saving 가드·`Composer` IME 가드·`FilesDrawer`/`WorkspaceStrip` `.gitignore` 경고 반영.
- `BUILD_GUIDE.md`, `build.ps1`, `README.md`, `IMPLEMENTATION_SUMMARY.md`, `CHANGELOG.md`, `frontend/package.json`: Node `>=22.22.2`(`24+`), `wails3@v3.1.0`, `0.8.1`, `GitService` 메서드 2종, `test-mermaid-repair.mjs` 및 `test-async-state.mjs` 테스트 스크립트 반영.

---

## 4. 통합 품질 게이트 및 실물 검증 결과

### 4.1 Wails TS 바인딩 및 프론트엔드 순차 게이트 (`d:\go\CodeMentor\frontend`)
- **바인딩 재생성**: `wails3 generate bindings -clean=true -ts -i` → **PASS**
  - 출력: `Processed: 282 Packages, 10 Services, 85 Methods, 13 Enums, 90 Models, 17 Events in 16.8154421s`
  - `frontend/bindings/codementor/internal/skills/models.ts`(`deleteResources`, `replaceAllResources`), `frontend/bindings/codementor/internal/workspace/models.ts`(`gitIgnoreWarning`) 반영 확인.
- **`npm test` (7종 순차 실행)**: **PASS** (`exit 0`)
  1. `test-markdown.mjs` PASS (`24.00ms`)
  2. `test-skill-markdown.mjs` PASS
  3. `test-clipboard.mjs` PASS
  4. `test-export.mjs` PASS (악센트·미지원 명령 보존 포함)
  5. `test-browser-ui.mjs` PASS
  6. `test-mermaid-repair.mjs` PASS
  7. `test-async-state.mjs` PASS (세션/첨부/프로바이더 모델/Hand-off 비동기 가드 + 한국어 IME 가드)
- **`npm run check`**: `svelte-check --tsconfig ./tsconfig.json` → **PASS** (`0 errors and 0 warnings`)
- **`npm run build`**: `vite v8.4.0 building client environment for production` → **PASS** (`1891 modules transformed`, `built in 5m 56s`)

### 4.2 백엔드 정적 검사·`-race` 전체 테스트·프로덕션 빌드 (`d:\go\CodeMentor`)
- **`go vet`**: `go vet . ./internal/...` → **PASS** (`0` errors)
  - 참고: 감사 원본 보존이 요구된 `docs/audit/evidence/audit_15/probes/` 폴더 안에 서로 다른 패키지명(`export`, `skills`, `main`)의 프로브 파일이 공존해 `go vet ./...` 호출 시 해당 감사 폴더의 패키지 혼합 오류가 보고되므로, 감사 폴더를 변조하지 않고 애플리케이션 전체 패키지 범위(`. ./internal/...`)로 검증했습니다.
- **`go test -p=1 -parallel=1 -v -race -count=1 ./internal/...`**: **PASS** (`15/15` 패키지 모두 통과, `FAIL_COUNT=0`, `SKIP_COUNT=0`)
  - `codementor/internal/advisor` (`3.087s`), `internal/app` (`13.429s`), `internal/browser` (`24.845s`), `internal/export` (`3.871s`), `internal/gitremote` (`4.933s`), `internal/handoff` (`1.894s`), `internal/llm` (`2.311s`), `internal/llm/catalog` (`2.506s`), `internal/llm/multimodal` (`9.985s`), `internal/llm/providers` (`2.754s`), `internal/search` (`2.750s`), `internal/secret` (`1.865s`), `internal/session` (`2.290s`), `internal/skills` (`3.019s`), `internal/workspace` (`6.788s`).
  - 비고: `TestSymlinkEscapeBlockedByOsRoot`는 Windows 비개발자 모드 OS 권한 제약으로 심볼릭 링크 생성 분기에서 `t.Logf`("skipping OS symlink creation...": `PRIVILEGE_LOG_COUNT=1`) 후 `--- PASS`로 종료되며, 동일 목적의 `TestWindowsJunctionExternalAndInternalSecretDefense`는 실제 NTFS 정션 차단까지 실행·통과했습니다.
- **프로덕션 네이티브 빌드 (`bin/CodeMentor.exe`)**:
  - 시정 전 (`v0.8.1`): `24,331,264 bytes` | SHA-256 `EED373207A401429E18C889F5DC0FFE93CFB2F93B933D3B924B2BADBEB1352F6`
  - 시정 후: `24,394,240 bytes` | SHA-256 `987A8A45DED909BC0DA65EBD47B75EE87658058A36BC6A6BC40D9999E4B19750`

### 4.3 실 Windows 환경 동적 검증 (`$env:TEMP` 격리 실행 후 정리 완료)
1. **Microsoft Word `16.0` COM 수식 렌더링 검증 (`FIN-F012`)**:
   - `export.BuildDOCX`로 `\hat{x}`, `\bar{y}`, `\overline{x+y}`, `\vec{v}`, `\tilde{z}`, `\customop{w} + \unknown`, `E = mc^2` 포함 `.docx`를 생성해 `Word.Application` COM(`Version=16.0`, 읽기 전용)으로 열기 검증.
   - 결과: 복구/XML 오류 없이 정상 열림, `OMaths=7`, `PARAS=2`, `OMATH_1..7` 모두 인식 확인.
2. **실 `bin/CodeMentor.exe` 네이티브 Windows 창 실행·리사이즈 검증**:
   - 격리된 임시 `LOCALAPPDATA`에 86자 긴 모델 ID(`enterprise/custom-long-namespace/code-mentor-reasoning-preview-2026-12-02-v99-extended`)와 임시 워크스페이스를 시드해 실행.
   - 결과: `[WebView2] Environment created successfully`, `WIN_TITLE=CodeMentor`, `RESPONDING=True`. Win32 `MoveWindow`로 3개 창 크기 검증 모두 크래시·무응답 없음:
     - `360×540` (실제 클라이언트 `344×501`) → `responding=True`, `exited=False`
     - `420×680` (실제 클라이언트 `404×641`) → `responding=True`, `exited=False`
     - `600×800` (실제 클라이언트 `584×761`) → `responding=True`, `exited=False`
   - 참고: 프로덕션 WebView2 바이너리는 보안상 CDP 원격 디버깅 포트(`9233`)를 노출하지 않음(`WV2_CDP=CDP_UNAVAILABLE`).
3. **실 Microsoft Edge Chromium CDP 기반 제안 B DOM·긴 모델명·한국어 IME 검증**:
   - 실제 빌드 산출물(`frontend/dist`)을 로컬 임시 HTTP + Wails `/wails/runtime` RPC 스텁으로 서빙하고 Headless Edge CDP에 연결해 검증.
   - 뷰포트 `344×501`, `360×540`, `420×680`, `600×800`: 모두 가로 오버플로 없음(`scrollW === innerW`), 헤더 버튼(`파일,문서,대화,설정,항상 위에 고정`) 클리핑 없음, `.identity-toggle` 활성화.
   - `360×540` 제안 B 상세·긴 모델명(86자): `ID ▾` 클릭 시 `#active-model-identity`에 86자 전체 모델 ID가 수평 잘림 없이 표시(`idFits=true`), `정보 ▾` 전체 경로 표시, `대화 옵션 ▾` 패널(`#chat-options-panel`) 열림, `설정` 드로어 3×2 탭(`cols=3`, 가로 오버플로 없음) 및 `#settings-model-identity` 전체 86자 모델 ID 표시(`settingsFits=true`).
   - 한국어 IME 조합 입력(`Composer.svelte` `<textarea>`): `Input.imeSetComposition("한")` + `compositionstart` + `rawKeyDown(Process/229)` + `Enter` → `SendMessage` `0`회; 확정(`"한글 테스트"`, `compositionend`) 후 `Enter` → `1`회 정상 전송; `"첫줄"` + `Shift+Enter` + `"둘째줄"` → 전송 `0`회 추가(`"첫줄\n둘째줄"`).

---

## 5. 남은 한계 및 미검증 범위

1. **고배율(125%/150%) OS DPI 실기기 미검증**: 현재 검증 호스트의 OS 배율이 `96 DPI (100%)`이므로 `125%`·`150%` OS 디스플레이 스케일링 상태의 실 Windows 네이티브 렌더링은 직접 측정하지 않았습니다(클라이언트 뷰포트 `344×501`~`600×800` 및 CSS `50%~200%` 구조로 대응).
2. **네이티브 WebView2 내부 DOM/IME vs Chromium Edge CDP 분리 검증**: 프로덕션 `bin/CodeMentor.exe`가 원격 디버깅 포트를 열지 않으므로, 네이티브 창 기동·리사이즈·응답성은 `bin/CodeMentor.exe` 실물에서 직접 확인하고 DOM 레이아웃·86자 모델 ID·`Input.imeSetComposition`은 동일 Blink 엔진 계열의 실 Edge Chromium CDP + 빌드된 `frontend/dist`로 검증했습니다.
3. **Windows NTFS 심볼릭 링크 OS 권한**: 비개발자 모드 Windows 호스트 제약으로 `TestSymlinkEscapeBlockedByOsRoot`의 OS 심볼릭 링크 생성 분기는 권한 로그를 남겼으며, 실제 Windows 정션 우회 차단은 `TestWindowsJunctionExternalAndInternalSecretDefense`에서 검증되었습니다.
4. **미커밋 작업 트리 상태**: 요청에 따라 별도 `git commit`·`tag`·`push`는 수행하지 않았습니다.
