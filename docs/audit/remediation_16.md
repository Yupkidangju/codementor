# 16차 감사 (`audit_report_16.md`) 시정 보고서 (`remediation_16.md`)

**작성일:** 2026-12-02  
**기준 감사 문서:** [`audit_report_16.md`](file:///d:/go/CodeMentor/docs/audit/audit_report_16.md) (불변 SHA-256: `848169D030BD82C717E1E3BAEACE6D3953A9DE9D96FBEBFD573454F39DCE59C4`)  
**보존 대상 선행 시정:** [`audit_report_15.md`](file:///d:/go/CodeMentor/docs/audit/audit_report_15.md) (`3A5DDC332DA849439EF6B97D1EEA9C55C3E04F26DCB1287FE71391A101F2EF28`) 및 [`ui_improvement_proposal_15.md`](file:///d:/go/CodeMentor/docs/audit/ui_improvement_proposal_15.md) (`B607D2446D2A50D4A55FCBA5863186A2C3B060EF89B6E0D0171DC86E2EE39C69`)의 시정 내역(스킬 리소스 보존 `A15-DBG-001`, 수식 의미 보존 `FIN-F012`, CDP 워커 풀 분리 `A15-DBG-005`, `.gitignore` `/**/`·긴 주석·Fail-Closed `A15-SEC-001`/`A15-SEC-002`, 한국어 IME 가드 `A15-DBG-004`, 상단 B안 `A15-IMP-001`)  
**커밋·푸시·배포:** 미수행 (사용자 요청 없음; 작업 트리 상태 유지)

---

## 1. 시정 범위 요약 (Major 4 · Minor 2 + 테스트 하네스 동기화 1)

| ID | 심각도 | 분류 | 핵심 원인 | 시정 결과 및 대상 |
| --- | --- | --- | --- | --- |
| **`A16-SEC-001`** | **Major** | 신규 회귀 (보안) | `internal/workspace/filter.go` `matchRulePath`에서 `strings.Contains(pat, "**")` 분기가 `!r.hasSlash && !r.anchored` 보다 먼저 실행되어 `report**.txt`가 2단계 이상 경로 `deep/report-child.txt`에서 누락됨 | `!r.hasSlash && !r.anchored` 분기를 선행 평가하고 `collapseDoubleStarsInSeg(pat)`로 `base` 매칭하도록 수정; `TestGitIgnoreBasenameDoubleStarSubdirectory`(`git check-ignore` 대조 포함) 추가 |
| **`A15-DBG-003`** | **Major** | 잔여 (실행 안정성) | (A) `HandoffDrawer.svelte` `createDoc`가 성공 응답 후 `title`/`content`를 무조건 서버 응답으로 덮어 생성 중 추가 타이핑 및 `isDirty` 소실<br>(B) `App.svelte` 전역 `Escape` 및 상위 드로어 전환이 `HandoffDrawer`의 `saving`/`isDirty` 가드를 우회 | `createDoc`·`saveEdit`·`deleteDoc`에 `editorGen` 소유권 검사 + 제출 시점 스냅샷 비교 보존(미변경 필드만 서버 정규화 반영, `slug`는 `disabled={saving}`) 적용; `HandoffDrawer` `requestLeave`/`handleEscape`/`resetEditorToList`를 노출해 `App.svelte` 전역 `Escape`, `toggleDrawer`, `openSettingsTab`, `Composer` 파일 드로어 전환까지 단일 가드로 통합 |
| **`A15-DBG-002`** | **Major** | 잔여 (비동기 정합성) | `App.svelte` `addAttachment`가 `PreviewFileMetaForModel` 응답 대기 후 `attachedPaths = next`를 반영해 연속 A→B 선택 시 A가 소실됨 | 사용자 선택 `attachedPaths`를 호출 시점에 즉시 반영하고 `attachmentOpSeq`/`previewReqSeq`/`isSessionOpCurrent`로 늦은 미리보기·예산 덮어쓰기 차단(단일 실패 시 실패 경로만 롤백 후 잔여 선택 재계산); `clearWorkspaceUIState`/`onSelectModel`/`onConfigUpdated` 시퀀스 정합성 보강 |
| **`A16-IMP-001`** | **Major** | 신규 (UI 배선) | `App.svelte` `SettingsDrawer` `onOpenSkillAuthor` 람다가 3번째 인수 `existingResources`를 누락해 `SkillAuthorModal`에 빈 배열 전달 | `onOpenSkillAuthor={openSkillAuthor}`로 직접 연결해 기존 리소스(`references/`, `assets/`, `scripts/`) 목록과 `[삭제 예정]`/`[유지 복구]` 토글 정상 노출 |
| **`A15-IMP-002`** | **Minor** | 잔여 (문서/빌드 정합) | `spec.md:87`의 `Node.js 20+` 잔류 및 `package.json`/`README.md`/`BUILD_GUIDE.md`/`build.ps1`/`package-lock.json` 루트 `engines`와 잠긴 `jsdom@31.0.1`·`w3c-xmlserializer` 범위(`^22.22.2 \|\| ^24.15.0 \|\| >=26.0.0`) 불일치 | 문서·스크립트·`package.json`·`package-lock.json` `packages[""].engines`를 모두 `^22.22.2 \|\| ^24.15.0 \|\| >=26.0.0`(권장 `24.15.0+`, 검증 `v24.22.1`)로 통일 |
| **`A16-IMP-002`** | **Minor** | 신규 (표 가독성) | `.md-body`의 `word-break: break-word; overflow-wrap: anywhere`와 `table { width: 100% }` 조합으로 좁은 창에서 표 내 인라인 식별자·코드(`merkle-audit-ledger`, `Redact`, `WORM-Lock`, `$4,100.00`)가 세로로 분절됨 | 화면 전용 `.md-body .md-table-wrap` 내부 표에 `width: max-content; min-width: 100%`, sticky `.md-table-bar`, 셀 `min-width: 84px; max-width: 280px; word-break: keep-all; overflow-wrap: break-word`, 표 셀 내 `code.md-inline-code` `white-space: nowrap; word-break: normal` 적용(일반 본문 및 `#codementor-print-stage` 인쇄/PDF CSS 비변경) |
| *(검증 중 발견)* | 테스트 동기화 | 기준선 `-race` 게이트 | `TestCDPClientDecoupledWorkerPoolBurstAndOverflow`에서 모의 서버가 `cdp.SetEventHandlers` 등록 완료 전 `Fetch.requestPaused` 버스트를 송신해 `-race` 스케줄링 시 첫 이벤트 1건 유실 | 제품 코드(`internal/browser/cdp.go`)는 미변경 유지, `internal/browser/browser_test.go` 모의 서버에 `ready` 채널 핸드셰이크를 추가해 `-race -count=3` 및 전체 패키지 통과 확인 |

---

## 2. 문서·계약 선행 갱신 내역

D3D 문서 선행 원칙에 따라 코드 수정에 앞서 계약·설계·변경 문서를 먼저 갱신했습니다.

- [`spec.md`](file:///d:/go/CodeMentor/spec.md#L87): 기술 스택 Node.js 요구 범위를 `^22.22.2 || ^24.15.0 || >=26.0.0` (권장 `24.15.0+`, 현재 검증 환경: `v24.22.1`)로 수정
- [`README.md`](file:///d:/go/CodeMentor/README.md#L69), [`BUILD_GUIDE.md`](file:///d:/go/CodeMentor/BUILD_GUIDE.md#L15), [`BUILD_GUIDE.md`](file:///d:/go/CodeMentor/BUILD_GUIDE.md#L192), [`build.ps1`](file:///d:/go/CodeMentor/build.ps1#L70), [`frontend/package.json`](file:///d:/go/CodeMentor/frontend/package.json#L5-L7), [`frontend/package-lock.json`](file:///d:/go/CodeMentor/frontend/package-lock.json#L31-L33): Node 지원 범위 `^22.22.2 || ^24.15.0 || >=26.0.0` 통일 (`package-lock.json` 잠긴 패키지 버전·무결성 해시 비변경)
- [`designs.md`](file:///d:/go/CodeMentor/designs.md#L161): 화면 전용 Markdown 표 가독성 정책(`.md-table-wrap` 단독 가로 스크롤·sticky 바·셀 폭/줄바꿈·표 내 인라인 코드 비분절) 추가, [`designs.md`](file:///d:/go/CodeMentor/designs.md#L179) 및 [`designs.md`](file:///d:/go/CodeMentor/designs.md#L268) `HandoffDrawer` 전역 `Escape`/상위 드로어 전환 가드 및 생성 중 추가 입력 보존 명시
- [`CHANGELOG.md`](file:///d:/go/CodeMentor/CHANGELOG.md#L8-L21): `[Unreleased]`에 16차 감사 시정 내역 기록(버전 미상향)

---

## 3. 원인별 시정 상세 (Before → After)

### 3.1 `A16-SEC-001` — `.gitignore` 일반 파일명 `**` 와일드카드 하위 경로 차단 복구
- **수정 파일:** [`internal/workspace/filter.go`](file:///d:/go/CodeMentor/internal/workspace/filter.go#L572-L588), [`internal/workspace/workspace_test.go`](file:///d:/go/CodeMentor/internal/workspace/workspace_test.go#L1115-L1209)
- **Before:** `matchRulePath`가 `strings.Contains(pat, "**")`를 최우선 검사해 `!r.hasSlash && !r.anchored` 패턴(`report**.txt`)도 1세그먼트 DP로 전달되었고 `deep/report-child.txt`(2세그먼트)에서 `false`를 반환했습니다.
- **After:** `pat == "**"` 체크 직후 `!r.hasSlash && !r.anchored` 분기를 먼저 실행하여 `path.Match(collapseDoubleStarsInSeg(pat), base)`로 평가합니다. `/anchored**.txt`(`anchored=true`)와 `private/**/hidden.txt`(`hasSlash=true`)는 기존과 동일하게 경로 세그먼트 DP(`matchGitIgnoreSegmentsDP`)를 사용합니다.
- **검증 결과 (`go test -v -race -count=1 -run "TestGitIgnore" ./internal/workspace`):**
  - `TestGitIgnoreBasenameDoubleStarSubdirectory`: `report**.txt`, `single*.txt`, `/anchored**.txt`에 대해 `report-root.txt`, `deep/report-child.txt`, `deep/single-child.txt`, `anchored-root.txt`가 `FindEntry`/`ReadFileLines`(`ErrDeniedPath`)/`InspectAttachment`(`ErrDeniedPath`)/`SearchText`(0 hits) 모두에서 차단되고, `deep/public.txt`, `deep/anchored-child.txt`는 정상 허용되며 `git check-ignore --no-index --quiet` 판정과 6/6 일치했습니다.
  - 기존 `TestGitIgnoreGlobstarLongCommentsAndFailClosed256ScopeLimit`(`private/**/hidden.txt` 깊이 0·1·2, 70KB 주석, 256 scope limit fail-closed)도 그대로 PASS했습니다.

### 3.2 `A15-DBG-003` — Hand-off 생성 중 타이핑 보존 및 전역 `Escape`/드로어 전환 가드 통합
- **수정 파일:** [`frontend/src/components/HandoffDrawer.svelte`](file:///d:/go/CodeMentor/frontend/src/components/HandoffDrawer.svelte#L223-L558), [`frontend/src/App.svelte`](file:///d:/go/CodeMentor/frontend/src/App.svelte#L159-L163), [`App.svelte`](file:///d:/go/CodeMentor/frontend/src/App.svelte#L688-L699), [`App.svelte`](file:///d:/go/CodeMentor/frontend/src/App.svelte#L1348-L1369), [`App.svelte`](file:///d:/go/CodeMentor/frontend/src/App.svelte#L2108-L2127), [`frontend/scripts/test-async-state.mjs`](file:///d:/go/CodeMentor/frontend/scripts/test-async-state.mjs#L486-L580)
- **Before:**
  1. `createDoc` 완료 시 현재 `title`·`content`를 응답 객체 `created.title`·`created.content`로 무조건 덮어써 제출 후 응답 전에 입력한 추가 텍스트와 `isDirty` 상태가 소실되었습니다.
  2. `App.svelte`의 전역 `Escape` 리스너 및 `toggleDrawer`·`openSettingsTab`·`Composer.onOpenFilesDrawer`가 `HandoffDrawer`의 `saving`/`isDirty` 가드를 거치지 않고 `activeDrawer`를 직접 변경했습니다.
- **After:**
  1. `createDoc`·`saveEdit`·`deleteDoc` 모두 요청 전 `editorGen`과 제출 시점 `submittedTitle`·`submittedContent`를 캡처하고, 응답 완료 시 `reqGen === editorGen` 소유권 확인 후 **아직 사용자 추가 수정이 없는 필드(`title === submittedTitle` / `content === submittedContent`)에만** 서버 정규화 값을 반영합니다. 요청 중 사용자가 추가 타이핑을 했다면 입력값이 보존되고 `savedTitle`/`savedContent` 기준값과의 차이로 `isDirty === true`가 유지됩니다(`slug` 입력란은 생성 요청 중 `disabled={saving}`).
  2. `HandoffDrawer`에서 `requestLeave(actionFn)`, `handleEscape(onAllowClose)`, `resetEditorToList()`를 export하고, `incomingDraft` 수신 `$effect`·배경 클릭·`목록`·`닫기`와 `App.svelte`의 전역 `Escape`·`navigateDrawer`/`toggleDrawer`/`openSettingsTab`/`Composer.onOpenFilesDrawer`를 모두 `handoffDrawerRef`의 `saving`/`isDirty` 확인 경로로 통일했습니다(`handoffDrawerRef` 미참조 시 fail-closed).

### 3.3 `A15-DBG-002` — 연속 파일 첨부 선택 상태 분리
- **수정 파일:** [`frontend/src/App.svelte`](file:///d:/go/CodeMentor/frontend/src/App.svelte#L253-L256), [`App.svelte`](file:///d:/go/CodeMentor/frontend/src/App.svelte#L1160-L1294), [`App.svelte`](file:///d:/go/CodeMentor/frontend/src/App.svelte#L2034-L2040), [`App.svelte`](file:///d:/go/CodeMentor/frontend/src/App.svelte#L2192-L2196), [`frontend/scripts/test-async-state.mjs`](file:///d:/go/CodeMentor/frontend/scripts/test-async-state.mjs#L387-L484)
- **Before:** `addAttachment`가 `PreviewFileMetaForModel` 완료 후에만 `attachedPaths = next`를 대입하여, 첫 번째 체크가 응답 대기 중일 때 두 번째 파일을 체크하면 두 번째 요청에도 첫 번째 파일이 빠진 `[second.txt]`만 요청되고 양쪽 완료 순서 모두 `[second.txt]`만 남았습니다.
- **After:** `addAttachment`에서 `attachedPaths = [...attachedPaths, relPath]`와 `serverBudget = null`을 비동기 호출 전에 즉시 반영해 연속 체크가 `[first.txt]`, `[first.txt, second.txt]`를 순차 질의하도록 분리했습니다. `attachSeq`/`previewReqSeq`/`isSessionOpCurrent` 검사로 구형·타 세션·타 작업공간의 늦은 미리보기 응답이 최신 `plannedAttachments`·`attachmentBudget`을 덮어쓰지 못하며, 단일 파일 검증 실패 시에는 실패한 `relPath`만 선택 목록에서 롤백하고 잔여 파일의 미리보기를 재조회합니다. `clearWorkspaceUIState`, `onSelectModel`, `onConfigUpdated`에서도 `attachmentOpSeq`/`previewReqSeq` 시퀀스를 함께 갱신합니다.

### 3.4 `A16-IMP-001` — 기존 스킬 편집 모달 리소스 전달 복구
- **수정 파일:** [`frontend/src/App.svelte`](file:///d:/go/CodeMentor/frontend/src/App.svelte#L2201), [`frontend/scripts/test-async-state.mjs`](file:///d:/go/CodeMentor/frontend/scripts/test-async-state.mjs#L582-L625)
- **Before:** `onOpenSkillAuthor={(draft, editingExisting) => openSkillAuthor(draft, editingExisting)}`에서 3번째 인수 `existingResources`가 전달되지 않아 `openSkillAuthor` 기본값 `[]`로 대체되었습니다.
- **After:** `onOpenSkillAuthor={openSkillAuthor}`로 변경해 `SettingsDrawer.editSkill`이 넘기는 `det.resources ?? []`가 `SkillAuthorModal.existingResources`까지 손실 없이 전달되도록 수정했습니다.

### 3.5 `A15-IMP-002` — Node.js 지원 범위 문서·설정·Lock 루트 정합
- **수정 파일:** [`spec.md`](file:///d:/go/CodeMentor/spec.md#L87), [`README.md`](file:///d:/go/CodeMentor/README.md#L69), [`BUILD_GUIDE.md`](file:///d:/go/CodeMentor/BUILD_GUIDE.md#L15), [`build.ps1`](file:///d:/go/CodeMentor/build.ps1#L70), [`frontend/package.json`](file:///d:/go/CodeMentor/frontend/package.json#L5-L7), [`frontend/package-lock.json`](file:///d:/go/CodeMentor/frontend/package-lock.json#L31-L33)
- **Before:** `spec.md`는 `Node.js 20+`, 나머지 문서·스크립트·`package.json`은 `22.22.2+`/`>=22.22.2`였으나 잠긴 `jsdom@31.0.1`·`w3c-xmlserializer`는 `^22.22.2 || ^24.15.0 || >=26.0.0`을 요구하며 `package-lock.json` 루트 `packages[""]`에는 `engines`가 누락되어 있었습니다.
- **After:** 모든 문서·스크립트·`package.json`·`package-lock.json` 루트를 `^22.22.2 || ^24.15.0 || >=26.0.0`(권장 `24.15.0+`)로 일치시켰습니다.

### 3.6 `A16-IMP-002` — 화면 Markdown 표 식별자·수치 세로 분절 해소
- **수정 파일:** [`frontend/src/styles/tokens.css`](file:///d:/go/CodeMentor/frontend/src/styles/tokens.css#L230-L275)
- **Before:** `.md-body`의 `word-break: break-word; overflow-wrap: anywhere`가 `width: 100%` 표 셀에 상속되어 5열 이상 표에서 인라인 코드와 수치가 1~3글자씩 세로로 찢어졌습니다.
- **After:** `.md-body .md-table-wrap`에 `max-width: 100%`, sticky `.md-table-bar`, 내부 `table`에 `width: max-content; min-width: 100%`, `th`/`td`에 `min-width: 84px; max-width: 280px; vertical-align: top; word-break: keep-all; overflow-wrap: break-word`, 그리고 `.md-body th code.md-inline-code, .md-body td code.md-inline-code`에 `white-space: nowrap; word-break: normal; overflow-wrap: normal`을 적용했습니다. 일반 `.md-body` 본문과 `@media print` `#codementor-print-stage` 규칙 및 `exportCapture.ts` 인쇄/PDF 스타일은 변경하지 않았습니다.

### 3.7 기준선 `-race` 게이트 중 확인된 테스트 하네스 보완 (`browser_test.go`)
- **수정 파일:** [`internal/browser/browser_test.go`](file:///d:/go/CodeMentor/internal/browser/browser_test.go#L1219-L1364)
- **내용:** 전체 `./internal/...` `-race` 순차 실행 중 `TestCDPClientDecoupledWorkerPoolBurstAndOverflow/burst_16`에서 `handled=15 acks=15` 실패가 관측되었습니다. 원인 확인 결과 프로덕션 [`internal/browser/cdp.go`](file:///d:/go/CodeMentor/internal/browser/cdp.go)의 워커 풀(`A15-DBG-005`) 결함이 아니라 테스트 모의 서버가 클라이언트 `cdp.SetEventHandlers(...)` 호출 완료를 기다리지 않고 WebSocket 연결 직후 16건 버스트를 송신하여 `-race` 스케줄링 시 첫 이벤트 1건이 핸들러 등록 직전에 도착(`onConcurrent == nil`)한 테스트 경합이었습니다. 모의 서버에 `ready` 채널 대기를 추가해 `SetEventHandlers` 이후 송신하도록 맞췄으며 `cdp.go` 프로덕션 코드는 변경하지 않았습니다.
- **함께 관측된 단발 냉기동 타임아웃 재확인:** 동일 최초 전체 실행에서 `internal/app` `TestBrowserChatIntegrationSessionZeroBinaryAndRaceSafety`가 1회 `ERR_BROWSER_TIMEOUT` (`13057ms`, cold-start Edge `DevToolsActivePort` 지연)으로 실패했으나, 단독 재실행(`go test -v -race -count=1 -run TestBrowserChatIntegrationSessionZeroBinaryAndRaceSafety ./internal/app` → `1.60s` PASS) 및 이후 전체 `./internal/...` 재실행에서 재발 없이 통과했습니다.

---

## 4. 15차 감사 시정 항목 보존 확인

- **`A15-DBG-001` (스킬 리소스 보존):** `internal/skills/` 스테이징 보존·명시적 삭제 토글(`DeleteResources`/`ReplaceAllResources`) 비변경 및 `A16-IMP-001` 복구로 설정 UI에서 실제 도달·전달 확인.
- **`A15-SEC-001` / `A15-SEC-002` (`.gitignore` 및 Fail-Closed):** `private/**/hidden.txt` 깊이 0·1·2, 70KB 주석 후 규칙, 256 scope limit fail-closed 및 온디맨드 조상 검증 테스트 모두 통과.
- **`FIN-F012` (수식 의미 보존):** `internal/export/docx_math.go`, `internal/llm/multimodal/office_extract.go`, `frontend/src/lib/mathFormat.ts` 비변경, `internal/export`·`internal/llm/multimodal`·`test-export.mjs` 전체 통과.
- **`A15-DBG-005` (CDP 워커 풀 분리):** `internal/browser/cdp.go` 비변경, `TestCDPClientDecoupledWorkerPoolBurstAndOverflow` `-race -count=3` 및 전체 `internal/browser` 통과.
- **`A15-DBG-004` (한국어 IME 가드):** `Composer.svelte`·`composerKeyGuard.ts` 비변경, `test-async-state.mjs` 합성 키 이벤트 검사 통과.
- **`A15-IMP-001` (상단 B안 UI):** `HeaderBar`, `WorkspaceStrip`, `ChatControlTelemetryBar`, `SettingsDrawer` 레이아웃 및 `360×540` 좁은 창 무오버플로(`docOverflow = 0`) 유지 확인.

---

## 5. 실행 명령 및 검증 결과

### 5.1 검증 성격 구분표 (핵심)

| 검증 계층 | 실행 환경 / 조건 | 검증 항목 | 직접 확인된 한계 (미포함 범위) |
| --- | --- | --- | --- |
| **실제 Windows 네이티브 앱 창 스모크** | 재빌드된 [`bin/CodeMentor.exe`](file:///d:/go/CodeMentor/bin/CodeMentor.exe) + 격리 `$env:TEMP` `LOCALAPPDATA`, Win32 `MoveWindow`/`GetWindowRect` | 창 기동(`title=CodeMentor`), `Responding=True`, `360×540`·`420×680`·`587×623`·`600×800` 리사이즈 안정성 | 네이티브 WebView2 내부 DOM 조작·실제 수동 한글 IME 입력 및 125%/150% OS DPI 배율은 이 단계에서 미수행 |
| **Headless Edge Chromium CDP 렌더링 DOM·상호작용** | Edge `--headless=new` CDP + 빌드된 `frontend/dist` HTTP 서빙 + **합성 Wails `/wails/runtime` HTTP RPC 목** | `A16-IMP-002` 표 레이아웃(`360×540`·`587×623`), `A16-IMP-001` 스킬 기존 리소스 2건 노출/토글/저장 payload(`["references/rules.md"]`), `A15-DBG-003` Hand-off 생성 중 입력 보존 & CDP `Input.dispatchKeyEvent(Escape)`/상단 `파일` 전환 확인 바, `A15-DBG-002` 연속 파일 체크(`[1,0]`/`[0,1]`), Proposal B 상단 3×2 탭·`ID ▾`·`대화 옵션 ▾` | 실제 `CodeMentor.exe` WebView2 프로세스가 아니며 백엔드는 합성 목 응답(실제 파일시스템/실제 Windows IME 조합 상태 아님) |
| **Go `-race` · 정적 검사 · JS 함수/합성 이벤트** | `Go go1.27.1 windows/amd64` + `Node v24.22.1` | `TestGitIgnore*`(`git check-ignore` 대조 포함), `go vet ./...`, `./internal/...` 15개 패키지 `-race`, `npm test`(실제품 추출 함수 포함 7종), `svelte-check`, `vite build` | `TestSymlinkEscapeBlockedByOsRoot`는 Windows 권한(`A required privilege is not held by the client`)으로 OS 링크 생성 단계를 생략(`workspace_test.go:122`)하고 PASS |

### 5.2 실행 명령·측정 수치 상세

1. **Workspace `.gitignore` 표적 재현 및 정상 대조 (`A16-SEC-001`, `A15-SEC-001/002`):**
   - 명령: `go test -v -race -count=1 -run "TestGitIgnore" ./internal/workspace`
   - 결과: **PASS** (`6.073s`) — `TestGitIgnoreGlobstarLongCommentsAndFailClosed256ScopeLimit` (`3.45s`), `TestGitIgnoreBasenameDoubleStarSubdirectory` (`0.65s`, `git check-ignore` 6/6 일치 포함).
2. **프론트엔드 계약·전체 테스트·타입 검사·프로덕션 빌드:**
   - 명령 (`d:\go\CodeMentor\frontend`): `node -e "const pkg=JSON.parse(require('fs').readFileSync('package.json','utf8')); const lock=JSON.parse(require('fs').readFileSync('package-lock.json','utf8')); console.log('pkg:', pkg.engines, 'lock:', lock.packages[''].engines)"; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }; npm test`
   - 결과: **PASS** — `pkg`·`lock` 모두 `{ node: '^22.22.2 || ^24.15.0 || >=26.0.0' }`; 7개 스크립트(`test-markdown`, `test-skill-markdown`, `test-clipboard`, `test-export`, `test-browser-ui`, `test-mermaid-repair`, `test-async-state` + 신규 제품 함수 3종) 전부 통과.
   - 명령 (`d:\go\CodeMentor\frontend`): `npm run check; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }; npm run build`
   - 결과: **PASS** — `svelte-check found 0 errors and 0 warnings`, `vite v8.4.0` 프로덕션 번들 빌드 성공 (`6m 47s`).
3. **CDP 테스트 경합 재검증 + 전체 Go 정적 검사 및 순차 `-race` 게이트:**
   - 명령: `go test -v -race -count=3 -run TestCDPClientDecoupledWorkerPoolBurstAndOverflow ./internal/browser` → **PASS** (`17.476s`, 3/3 회 전 서브테스트 통과).
   - 명령: `go vet ./...; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }; go test -p=1 -parallel=1 -race -count=1 ./internal/...` → **PASS** (`exit 0`, 15/15 패키지 통과, 실패 0건).
   - 별도 확인: `go test -v -count=1 -run TestSymlinkEscapeBlockedByOsRoot ./internal/workspace` → OS 심볼릭 링크 권한 미보유 skip 로그 확인 후 `--- PASS`.
4. **프로덕션 실행 파일 재빌드 (`bin/CodeMentor.exe`):**
   - 명령: `wails3 generate syso -arch amd64 -icon build/windows/icon.ico -manifest build/windows/wails.exe.manifest -info build/windows/info.json -out wails_windows_amd64.syso` 후 `$env:CGO_ENABLED='0'; go build -tags production -trimpath -buildvcs=false -ldflags="-w -s -H windowsgui" -o "bin/CodeMentor.exe" .` (임시 `.syso` 즉시 삭제).
   - 바이너리 해시 비교:
     - **시정 전:** `24,394,240 bytes`, `SHA256 = 987A8A45DED909BC0DA65EBD47B75EE87658058A36BC6A6BC40D9999E4B19750`
     - **시정 후:** `24,395,264 bytes`, `SHA256 = 6800E6A51C6802E859E701FA4D4EDDDC66EBA7119192B6F92313D60321B49EEB`
5. **분리 런타임 검증 (실제 네이티브 창 vs Headless Edge CDP):**
   - **네이티브 창 스모크 (`bin/CodeMentor.exe`):** `LAUNCH ready=True pid=37120 title=CodeMentor responding=True`, `360x540`·`420x680`·`587x623`·`600x800` 모두 `responding=True` 확인 후 종료 및 임시 폴더 삭제.
   - **Headless Edge CDP DOM/상호작용 검증 (합성 Wails RPC):**
     - `A16-IMP-002` 표 (`360×540` / `587×623`): `docOverflow: 0`, `wrapClientW: 328 / 555`, `wrapScrollW: 733`, 긴 설명 셀 `280px × 67px` 자연 줄바꿈, 표 내 인라인 코드 6종(`WORM-Lock`, `merkle-audit-ledger`, `$4,100.00`, `Redact`, `SecretRedactor.Sanitize`, `99.999%`) 모두 `rects: 1`, `height: 18px` (`allCodesSingleRect: true`).
     - `A16-IMP-001` 스킬 모달: `references/rules.md`, `assets/template.txt` 2행 렌더링 확인 및 후속 clean mock 검증에서 `[삭제 예정]` 토글(`유지 복구` 전환) + `[저장]` 호출 시 `deleteResources: ["references/rules.md"]`, `overwrite: true` 확인. *(주: 두 번째 최소 목에서 `SkillMeta` 선택 필드 생략으로 발생한 목 기인 `toLocaleString` 예외 1건 외 실앱 오류 없음).*
     - `A15-DBG-003` Hand-off: 생성 중 `slugDisabled: true`, `closeDisabled: true`, CDP `Escape`·`파일` 클릭 시 차단(`handoffOpen: true, filesOpen: false`), 추가 타이핑 후 완료 시 `'Title A + extra'`/`'Content A + extra'` 보존 및 `saveDisabled: false`, `isDirty` 상태 CDP `Escape` → `.confirm-bar` 노출, `계속 편집` 취소, 상단 `파일` 버튼 → `.confirm-bar` 노출, `변경 버리기` → `FilesDrawer` 전환 확인.
     - `A15-DBG-002` 연속 파일 첨부: `[1, 0]` 및 `[0, 1]` 응답 순서 모두 `reqOrder: [["first.txt"], ["first.txt", "second.txt"]]`, `checked: [true, true]`, Composer 칩 2종(`TEXT first.txt 128B ×`, `TEXT second.txt 128B ×`) 유지 확인.
     - `A15-IMP-001` Proposal B (`360×540`): 헤더 버튼 4종(`파일`, `문서`, `대화`, `설정`), `ID ▴` 펼침(`docOverflow: 0`), `대화 옵션 ▾` 펼침(`docOverflow: 0`), 설정 상단 6탭(`y=44` 3개 + `y=76` 3개 = 3×2 래핑) 확인.

---

## 6. 남은 제한 및 후속 안내

1. **실제 Windows 네이티브 WebView2 창 내 수동 한국어 IME 검증:** `Composer`의 IME 가드(`A15-DBG-004`)는 유지되었으며 함수·합성 키 이벤트 테스트를 통과했으나, 실제 Windows 한글 입력기 조합·확정 직후 `Enter` UX는 사용자 수동 확인 영역으로 남습니다.
2. **물리 125% / 150% Windows OS DPI 배율 화면:** 본 호스트(96 DPI)에서는 CSS 뷰포트 `360×540`·`587×623`·`600×800` 및 네이티브 창 리사이즈만 확인했으며, 고배율 OS 스케일 실화면 검증은 남습니다.
3. **Windows 심볼릭 링크 권한:** 일반 사용자 권한 호스트 특성상 `TestSymlinkEscapeBlockedByOsRoot`의 OS 심볼릭 링크 생성 구문은 skip 되며(PASS 보고), Windows Developer Mode 또는 관리자 권한 환경에서 추가 실행할 수 있습니다.
4. **감사 원본 무결성:** `audit_report_16.md`, `audit_report_15.md`, `ui_improvement_proposal_15.md`의 SHA-256 해시 불변 및 `$env:TEMP` 신규 임시 폴더(`cm-win16-*`, `cm-cdp16-*`) 전량 정리 확인 완료.
