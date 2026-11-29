# CodeMentor 제5차 전체 감사 보고서 (Audit Report #5)

- **작성 일시:** 2026-11-29 (로컬 기준)
- **감사 대상:** `CodeMentor` (`v0.3.0`, Git `main` @ `94c955e`)
- **감사 기준:** `AGENTS.md`, `AI_AUDIT_DOC_STANDARD.md`, `spec.md`, `designs.md`, `DESIGN_DECISIONS.md`
- **감사 범위:** 전체 3-Pass 정적/동적 감사(Pass 1: 명세·UX·완성도, Pass 2: 상태 일관성·레이스·동시성, Pass 3: 보안·신뢰 경계·DoS) 및 사용자 제보("실행 시 키/최근 폴더는 남아 있으나 폴더가 실제 연결되지 않고 오류 발생, 재선택 시 정상 동작") 심층 원인 분석
- **선행 조치 판정 (Remediations 적용 전):** **HOLD (조건부 보류 — Major 4건, Minor 3건 시정 후 재검증 필요)**

---

## 1. 기준선(Baseline) 검증 현황 (`94c955e`)

| 검증 항목 | 실행 명령 / 대상 | 결과 |
| --- | --- | --- |
| Go 정적 검사 & 단위 테스트 | `go vet ./...; go test -count=1 ./internal/...` | PASS (`10/10` 패키지 통과) |
| Svelte 타입 체크 | `svelte-check --tsconfig ./tsconfig.json` | PASS (`0 errors`, `0 warnings`) |
| Markdown 보안 검증 스크립트 | `node --experimental-strip-types frontend\scripts\test-markdown.mjs` | PASS (`26.56ms for tricky fences`) |
| 기존 배포 바이너리 확인 | `bin\CodeMentor.exe` | 존재 (`20,866,048` bytes, `ProductVersion 0.3.0`, SHA-256 `402824D9A29A8C877B88CAA55027A61800266CFB65FB15C90662E2A95922C56A`) |
| 1~4차 감사 불변 산출물 | `docs/audit/audit_report_1..4.md`, `remediation_1..4.md`, `docs/audit/evidence/*` (총 14개) | 보존 중 (수정 금지) |

> **참고:** 1~4차 감사에서 종결된 핵심 방어 항목(`os.OpenRoot` Read-Only 샌드박스, Hard Denylist, Windows Reparse Point 차단, DPAPI 암호화 금고 및 Redactor, ZIP-bomb 상한, SSE 취소 전파 등)은 현재 기준선에서 모두 유지되고 있음을 확인하였다.

---

## 2. 사용자 제보 이슈 심층 분석 요약

사용자가 제보한 3가지 증상은 단일 구조 결함(`IMP-F008`) 및 연관 상태 동기화 결함(`DBG-F010`)에서 기인한다.

1. **증상 1 — "실행해보니 기존 입력된 키값과 폴더 정보가 저장되어 있음":**
   - `frontend/src/App.svelte`의 `bootstrapState()`가 `GetConfig()`, `GetModelCache()`, `GetWindowState()`, `ListPromptProfiles()`, `GetSecretStatuses()`를 호출하므로 DPAPI 금고의 API 키 상태와 `config.recentWorkspaces` 목록은 정상 복원된다.
2. **증상 2 — "폴더가 지정된 것처럼 표시는 되는데 안 되고 오류 같은 게 뜰 때도 있음":**
   - Go 백엔드 `Runtime.ws`는 앱 시작 시 항상 `nil`이며, `AppConfig`에 마지막 연결 폴더(`lastWorkspace`) 필드도 없고 `WorkspaceService`에 자동 복원(`RestoreLastWorkspace`)이나 현재 연결 상태 조회(`GetCurrentWorkspace`) RPC도 존재하지 않는다.
   - 그럼에도 프론트엔드 `MessageFeed.svelte`는 디스크 실존 여부가 검증되지 않은 `recentWorkspaces` 경로 버튼들을 그대로 노출하고, `Composer.svelte`는 `!hasWorkspace` 상태에서도 `새 대화` 버튼과 입력 `<textarea>`를 `disabled={isRunning}` 조건만으로 활성화해 둔다. 사용자가 이를 보고 연결된 것으로 오인해 대화를 시도하면 `SendMessage` (`"먼저 로컬 프로젝트 폴더를 선택하세요"`) 등 연결 부재 오류가 발생한다.
3. **증상 3 — "다시 폴더를 지정하면 정상 동작":**
   - `SelectWorkspace` 또는 `OpenWorkspace`를 수동 호출해야만 비로소 `workspace.Open(path)` -> `rt.setWorkspace(ws)`가 실행되어 `Runtime.ws`가 바인딩되기 때문이다.
   - 추가로 디스크에서 삭제되거나 이동된 폴더가 `recentWorkspaces`에 죽은 경로로 잔존하며, 런타임 중 연결된 폴더가 외부에서 삭제/이동되었을 때도 `GetWorkspaceTree`/`RescanWorkspace`/`SendMessage`가 이를 감지해 연결을 깨끗하게 비우지 못한다.

---

## 3. 감사 발견 사항 (Pass 1 ~ Pass 3)

### Pass 1. 명세·UX·완성도 (IMP)

#### [IMP-F008] 앱 시작 시 작업 폴더 자동 복원/유효성 검증 부재 및 미연결 UI 오인 유발 (Major)
- **위치:**
  - `internal/session/config_store.go` (`AppConfig`)
  - `internal/app/bootstrap.go:41` (`Runtime.ws`), `internal/app/workspace_service.go`
  - `frontend/src/App.svelte:404-432` (`bootstrapState`)
  - `frontend/src/components/WorkspaceStrip.svelte:144-150`
  - `frontend/src/components/MessageFeed.svelte:114-129`
  - `frontend/src/components/Composer.svelte:318, 329`
- **상세:**
  - `AppConfig`에 `lastWorkspace` 필드가 없어 마지막 연결 상태와 단순 방문 기록이 구분되지 않는다.
  - 시작 시 `RestoreLastWorkspace`가 없어 유효한 기존 폴더가 자동 재연결되지 않으며, 반면 존재하지 않는 `recentWorkspaces` 경로가 정리되지 않고 메인 피드에 남아 있고 `Composer`의 입력창/`새 대화`가 활성화되어 실제 미연결 상태를 사용자가 오인한다.
- **요구 시정:**
  - `AppConfig`에 `LastWorkspace string` (`json:"lastWorkspace"`, `omitempty` 미사용)을 추가하고, 기존 설정 파일(`"lastWorkspace"` 키 미포함)에 한해 1회성 마이그레이션(`recentWorkspaces[0]`)을 적용한다.
  - `WorkspaceService`에 `GetCurrentWorkspace()`, `RestoreLastWorkspace()`, `CloseWorkspace()`를 추가하여 유효한 폴더는 시작 시 자동 연결하고, 폴더가 삭제/무효화된 경우 `lastWorkspace`를 `""`로 비우며 죽은 경로를 `recentWorkspaces`에서 정리(Prune)한다.
  - 단, 디스크 실존 여부 검증 기반 정리(`PruneInvalidWorkspaces`)는 `WorkspaceService` 계층에서만 수행해 기존 `session` 단위 테스트의 비실존 임시 경로 계약과 충돌하지 않도록 한다.
  - UI에서 `WorkspaceStrip`은 연결 상태 표시(녹색 점 + `해제` 버튼)와 미연결 시 `"연결된 폴더 없음"` 빈 상태를 명확히 구분하고, `MessageFeed`는 `!hasWorkspace`일 때만 검증된 최근 폴더를 `"최근 사용한 폴더 (클릭하여 연결)"`로 표시하며, `Composer`는 `!hasWorkspace`일 때 `새 대화`와 `<textarea>`를 비활성화한다.

#### [IMP-F009] 메인 화면에서 Vault 복호화 오류(`ERR_VAULT_UNREADABLE`) 미노출 (Minor)
- **위치:** `frontend/src/App.svelte:421-431, 851`, `frontend/src/components/MessageFeed.svelte:79-86`
- **상세:**
  - `bootstrapState()`가 `vaultCorruptError`를 포착해 상태 변수에 저장하지만, `MessageFeed`에 전달되지 않아 사용자가 설정 서랍을 열기 전까지는 저장된 키 손상(`ERR_VAULT_UNREADABLE`) 상태를 알 수 없다.
- **요구 시정:** `vaultCorruptError`를 `MessageFeed`에 전달해 메인 화면 상단에 복구 안내 배너와 `설정 열기` 버튼을 표시한다.

#### [IMP-F010] 정의되지 않은 CSS 토큰, 고아 Wails 옵션, Anthropic `*bool` 누락 및 문서 드리프트 (Minor)
- **위치:**
  - `frontend/src/styles/tokens.css`, `WorkspaceStrip.svelte:296`, `VisualZoomModal.svelte:124` (`--shadow-elevated` 미정의)
  - `main.go:48` (`EnableFileDrop: true` 핸들러 미연결)
  - `internal/llm/catalog/anthropic_catalog.go:28-35, 96-107` (`Capabilities`가 `bool`이어서 명시적 `false` 무시)
  - `spec.md:127`, `audit_roadmap.md:37` (`wails.yaml` vs 실제 `build/config.yml`), `BUILD_GUIDE.md` (구버전 v0.2.0 / `AttachWindow` / 포트 `5173` 표기)
- **요구 시정:** `--shadow-elevated` 토큰 정의, `EnableFileDrop: false` 정리, `Capabilities.{Vision,PDF,ToolUse,Thinking}`를 `*bool`로 변경해 명시적 `false` 반영, 문서 메타데이터/포트/계약 현행화.

---

### Pass 2. 상태 일관성·레이스·동시성 (DBG)

#### [DBG-F010] 작업 폴더 전환/재스캔 중 3중 `Rescan`, 이벤트 경합, 활성 실행 중 핸들 종료 및 부분 실패 상태 비동기 (Major)
- **위치:**
  - `internal/app/bootstrap.go:133-141` (`setWorkspace`)
  - `internal/app/workspace_service.go:48-83` (`OpenWorkspace`, `RescanWorkspace`, `GetWorkspaceTree`)
  - `internal/app/chat_service.go:385-389` (`SendMessage`)
  - `frontend/src/App.svelte:372-375, 434-505, 675`
  - `frontend/src/components/{FilesDrawer.svelte,HandoffDrawer.svelte,WorkspaceStrip.svelte,SettingsDrawer.svelte}`
- **상세:**
  1. `OpenWorkspace` 실행 시 `workspace.Open()`이 1차 스캔을 수행한 뒤 `EventWorkspaceUpdated`를 발행해 프론트엔드 `onWorkspaceUpdated`가 `GetWorkspaceTree`(=2차 스캔)를 호출하고, 곧이어 `applyOpenedWorkspace`가 다시 `refreshWorkspaceSideData` -> `GetWorkspaceTree`(=3차 스캔)를 호출하는 3중 스캔과 비동기 초기화 경합이 발생한다.
  2. `GetWorkspaceTree`가 `ws.Rescan()` 반환 오류를 `_ = ws.Rescan()`으로 삼키며, 열린 `os.Root`의 루트 디렉터리 실존/접근성을 검사하지 않는다.
  3. `setWorkspace`가 실행 중인 스트리밍/어드바이저 턴(`activeRuns`) 유무를 확인하지 않고 기존 `os.Root`를 즉시 `Close()`한다.
  4. `refreshWorkspaceSideData`가 `Promise.all`을 사용하여 3개 중 1개라도 실패하면 나머지 데이터(`fileTree`, `handoffDocs`, `sessions`) 갱신이 통째로 누락된다.
  5. 폴더 전환 시 `FilesDrawer`, `HandoffDrawer`, `WorkspaceStrip`의 로컬 UI 상태(필터, 편집기 모달/입력값, 규칙 패널 열림 등)가 초기화되지 않으며, `SettingsDrawer.fetchModels()`는 `SavePreferences`의 반환 `AppConfig`를 상위로 반영하지 않는다.
- **요구 시정:**
  - `Runtime.hasActiveRuns()`를 추가해 활성 실행 중에는 `SelectWorkspace`/`OpenWorkspace`/`CloseWorkspace` 전환을 차단한다.
  - `Workspace.VerifyRootAccessible()`(`os.Stat`, `w.root.Stat(".")`, `os.SameFile`)를 도입해 `RescanWorkspace`/`GetWorkspaceTree`/`SendMessage`에서 런타임 중 폴더 삭제/치환 시 즉시 연결 해제(`disconnectStaleWorkspace`) 및 오류 반환을 수행한다.
  - `OpenWorkspace`는 폴더 실존을 사전 검증하고 부재 시 dead path를 정리하며, 프론트엔드 `App.svelte`는 `workspaceOpSeq` / `inManualWorkspaceTransition` 가드, `Promise.allSettled`, 세션 로드 fallback 루프, 서랍 `workspaceHash` 기반 상태 리셋을 적용한다.

---

### Pass 3. 보안·신뢰 경계·DoS (SEC)

#### [SEC-F005] XLSX `parseColumnIndex` 무제한 열 인덱스 파싱으로 인한 메모리 고갈 DoS 가능 (Major)
- **위치:** `internal/llm/multimodal/office_extract.go:501-505, 535-538, 555-574`
- **상세:**
  - 악의적 XLSX 셀의 `r="ZZZZZ1"`과 같은 비정상 열 참조에 대해 `parseColumnIndex`가 자리수/상한 검사 없이 큰 정수를 반환하며, `for len(curRow) <= cellCol { curRow = append(curRow, "") }` 루프가 거대 슬라이스 할당(OOM/지연 DoS)을 유발한다.
- **요구 시정:** Excel 표준 최대 열 상한(`XFD` = `16384`, 0-based `16383`) 및 행당 최대 추출 열 수(`MaxXlsxColsPerRow = 256`)를 도입하고, 4글자 이상 또는 `16384` 초과 열 참조 시 `ErrArchiveLimit` 오류를 반환한다.

#### [SEC-F006] Markdown 상대/프로토콜-상대 URL 허용, DOMPurify 이후 Mermaid `bindFunctions`, 비검증 `Chart.js` 옵션 병합 (Major)
- **위치:**
  - `frontend/src/lib/markdown.ts:114-121` (`isSafeHref`)
  - `frontend/src/lib/richRender.ts:147-149` (`bindFunctions`), `205-210` (`spec.options`)
- **상세:**
  1. `isSafeHref`가 스킴 없는 상대 URL(`/path`, `//evil.example`)을 허용해 Wails WebView 내부 프레임 내비게이션 또는 외부 스킴리스 URL 이동 위험이 존재한다.
  2. Mermaid 렌더링 시 `DOMPurify.sanitize` 이후 `bindFunctions(container)`를 호출해 정제 이후 DOM 이벤트 바인딩 표면이 열린다.
  3. Chart.js 옵션 병합 시 `spec.options` 타입 검증과 `devicePixelRatio` 상한 제한이 없어 비객체 주입이나 과도한 캔버스 DPR 할당이 가능하다.
- **요구 시정:**
  - `isSafeHref`는 `#` 내부 앵커 및 `http:`/`https:`/`mailto:` 스킴만 허용한다(`/` 및 `//` 거부).
  - `richRender.ts`에서 `bindFunctions` 호출을 제거하고, `spec.options` 평면 객체 검증 및 `devicePixelRatio` 상한(`Math.min(window.devicePixelRatio || 1, 2)`)을 강제한다.

#### [SEC-F007] `.gitignore` 열기 시 심볼릭 링크/리파스 포인트 검사 및 크기 상한 미적용 (Minor)
- **위치:** `internal/workspace/scanner.go:36-38`
- **상세:**
  - `w.root.Open(".gitignore")` 호출 전 `Lstat` 기반 일반 파일/리파스 포인트 여부 확인과 `io.LimitReader` 크기 제한이 없어 비정상적인 거대 `.gitignore`나 특수 파일 처리 방어가 약하다.
- **요구 시정:** `w.root.Lstat(".gitignore")`로 일반 파일 및 비-리파스 포인트(`isReparsePoint`) 여부를 검증한 뒤 `io.LimitReader(f, 512*1024)`로 제한해 읽는다.

---

## 4. Coder Handoff

다음 순서(Document-First)로 시정을 진행한다.

1. **문서 선행 동기화:** `spec.md` (`wails.yaml` -> `build/config.yml`, `MaxXlsxColsPerRow=256`, `richRender`/`markdown` 보안 규칙, `AppConfig.lastWorkspace`, `WorkspaceRestoreResult`, `WorkspaceService` `41` 메서드 계약), `designs.md`, `audit_roadmap.md`, `BUILD_GUIDE.md` 갱신.
2. **백엔드 시정:** `config_store.go`, `workspace/{root_fs.go,scanner.go}`, `app/{bootstrap.go,workspace_service.go,chat_service.go}`, `office_extract.go`, `anthropic_catalog.go`, `main.go` 수정 후 `wails3 generate bindings -ts -d frontend/bindings` 실행.
3. **프론트엔드 시정:** `tokens.css`, `markdown.ts`, `richRender.ts`, `App.svelte`, `WorkspaceStrip.svelte`, `MessageFeed.svelte`, `Composer.svelte`, `HandoffDrawer.svelte`, `FilesDrawer.svelte`, `SettingsDrawer.svelte` 수정.
4. **회귀 검증 및 종결 문서:** 신규 단위/회귀 테스트 추가, `.\build.ps1 -Race` 전체 빌드/테스트 통과 확인, 1~4차 17개 Audit Probe 회귀 통과 확인, 14개 불변 감사 파일 SHA-256 무결성 대조, `docs/audit/remediation_5.md` 및 `IMPLEMENTATION_SUMMARY.md`, `CHANGELOG.md`, `README.md` 작성.
