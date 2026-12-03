# Changelog

All notable changes to **CodeMentor** will be documented in this file.  
The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [0.8.3] - 2026-12-03 (Wide Workbench UI Refactoring Release)

### Changed
- **Adaptive Wide Workbench & Compact Fallback (`1024px` Breakpoint)**:
  - Upgraded the default desktop window to `1920 × 1080 px` (minimum `420 × 540 px`) with runtime clamping against the active display `WorkArea` (`GetScreen` / `Size` / `SetSize` / `Center`) so smaller monitors never clip off-screen.
  - At viewport width `>= 1024px`, switches automatically from the single-column drawer overlay to a 2-column Wide Workbench: left main chat canvas + `4px` draggable/keyboard splitter (`400~680px`, default `480px`) + full-height right docked panel defaulting to the `대화` (`sessions`) tab (`대화 · 파일 · 문서 · 설정`, collapsible via header `◫`).
  - Consolidated the top chrome into a `44px` integrated `INFO & STATUS` bar (`HeaderBar` + inline `WorkspaceStrip` + compact `LocalPreviewBanner` warning badge + `본문 n%` scale popover + `Pin` + `◫`) and a single-row `36px` `ChatControlTelemetryBar` (`모델 · 프롬프트 · 추론 · 검색 · 스킬 · 브라우저`).
  - Applied hybrid markdown typography in wide mode: readable prose paragraphs/lists/headings stay centered within `980px` (composer `1120px`) while Mermaid diagrams, wide tables, code blocks, and KaTeX blocks expand to `100%` of the chat canvas.
  - Preserved full `v0.8.2` compact overlay-drawer UI (`420 × 680` ergonomics) automatically whenever viewport width drops `< 1024px`.
- **Guards & One-Time Layout Migration (`Zero Feature Addition`)**:
  - Added `WindowPreferences` `layoutVersion` (`CurrentWindowLayoutVersion = 2`), `rightPanelWidth`, and `rightPanelCollapsed` persistence in `configStore` with one-time `1920 × 1080` upgrade for legacy `v0.8.2` configs while preserving `alwaysOnTop` and `contentScalePct`, plus minimized/maximized resize guard and shutdown flush.
  - Added `WindowService.SavePanelLayout(rightPanelWidth, collapsed)` (`10` services, `86` methods, `17` events; security boundaries and existing tool contracts unchanged).
  - Kept `settingsBusy` and `HandoffDrawer` `saving` locks during docked tab switching, right-panel collapse, and `openHandoffDoc` (which auto-expands a collapsed wide panel), while preserving unsaved Hand-off drafts in memory across non-destructive tab switches (`•` unsaved indicator) and prompting `requestLeave` on destructive internal/workspace transitions; kept `Escape` scoped to transient overlays only in wide mode.

### Fixed (`UI-AUD-01` ~ `UI-AUD-10`)
- **`설정 > 검색` 키 등록 가시성 및 초기화 내결함성 복구 (`UI-AUD-01`, `SettingsDrawer.svelte`, `App.svelte`)**:
  - `bootstrapState()` 메타데이터 조회를 `Promise.allSettled`로 분리하고 `검색` 탭 진입 시 `refreshSearchMeta()` 지연 로드 및 재시도 안내를 추가했으며, `1단계 · 검색엔진 API 키 등록` 엔진 선택·키 입력 카드를 최상단에 배치하고 `.drawer-head`/`.sec-card`에 `flex-shrink: 0`을 적용
- **`문서` 탭 비파괴 전환·미저장 점(`•`)·워크스페이스 전환 보호 (`UI-AUD-02`, `UI-AUD-06`, `HandoffDrawer.svelte`, `App.svelte`, `asyncGuard.ts`)**:
  - `문서` 탭 미저장 초안(`isDirty`) 상태에서 우측 타 탭(`대화`/`파일`/`설정`) 및 `◫` 접기를 차단하지 않고 초안을 메모리에 유지한 채 이동 허용(`•` 인디케이터 및 `handoffDrawerRef` null 안전 분기 추가, `isHandoffDirty` CRLF 정규화)하고, `목록`/`+ 새 문서`/타 문서/워크스페이스 변경·해제(`guardHandoffBeforeWorkspaceChange`) 등 파괴적 이탈 시에만 `requestLeave` 확인을 요구하도록 수정
- **순차 메뉴 연결 및 `Pin` 상태 영속화 정비 (`UI-AUD-03`, `UI-AUD-05`, `UI-AUD-07`, `App.svelte`, `SettingsDrawer.svelte`, `MessageItem.svelte`, `ChatControlTelemetryBar.svelte`)**:
  - 우측 `설정` 도킹 탭 클릭 시 직전 하위 탭(`activeTab`)을 보존하고, 한도 초과 배너(`onOpenSearchSettings`) 및 제어 바 `검색` 드롭다운(`⚙ 검색 키 설정…`)이 정확히 `설정 > 검색`으로 이동하도록 수정했으며, `togglePin()` 호출 시 `config.window.alwaysOnTop`을 함께 동기화
- **상단 팝오버 계층·좁은 와이드(`1024px`) 비클리핑·`Escape`·문구 정비 (`UI-AUD-04`, `UI-AUD-08`, `UI-AUD-09`, `UI-AUD-10`, `topbarPopover.ts`)**:
  - `.header-bar`(`z-index: 30`)·`.ws-strip`(`z-index: 28`)·`.ctrl-telemetry`(`z-index: 25`) 스태킹 계층과 `setupTopbarPopoverListeners` 바깥 클릭/`Escape`/`stopPropagation()`·상호 배타 규칙을 적용하고, 좁은 와이드 폭에서 `LocalPreviewBanner`·보조 배지·`문맥 %`가 클리핑되지 않도록 반응형 축약 및 래핑을 보강했으며 `.search-err` → `.test-note.err` 교체 및 UI 안내 문구를 현행화

## [0.8.2] - 2026-12-02 (Audit #15–16 Hardening & Header UI Redesign Release)

### Fixed (16차 감사 `audit_report_16.md` 시정)
- **`.gitignore` 베이스명 `**` 와일드카드 하위 폴더 누락 수정 (`A16-SEC-001`, `internal/workspace/filter.go`)**:
  - `matchRulePath`에서 `!r.hasSlash && !r.anchored` 규칙을 DP 세그먼트 분기보다 먼저 평가하고 `collapseDoubleStarsInSeg(pat)`로 정규화해 `report**.txt`가 루트뿐 아니라 모든 하위 디렉터리(`deep/report-child.txt`)에서도 Git과 동일하게 차단되도록 수정
- **Hand-off 생성 중 타이핑 보존 및 전역 `Escape`/드로어 전환 가드 통합 (`A15-DBG-003`, `HandoffDrawer.svelte`, `App.svelte`)**:
  - `createDoc`/`saveEdit`/`deleteDoc`에 `editorGen` 소유권 검사 및 제출 시점 `title`/`content` 스냅샷 비교를 적용해 생성 중 추가 입력과 `isDirty` 상태를 보존(생성 중 slug 입력 잠금)
  - 전역 `Escape` 및 상위 드로어 전환(`toggleDrawer`/`openSettingsTab`/`onOpenFilesDrawer`)을 `HandoffDrawer`의 `requestLeave`/`handleEscape`(`saving` 중 차단·`isDirty` 확인 바) 경로로 통합
- **연속 파일 첨부 비동기 선택 상태 분리 (`A15-DBG-002`, `App.svelte`)**:
  - `addAttachment`에서 사용자 선택 상태(`attachedPaths`)를 즉시 갱신하고 `PreviewFileMetaForModel`은 최신 선택/예산만 반영하며 실패 시 해당 파일만 롤백하도록 분리해 빠른 연속 체크(`A`→`B`)가 응답 완료 순서와 무관하게 `[A, B]`를 유지하도록 수정
- **기존 스킬 편집 모달 기존 리소스 전달 복구 (`A16-IMP-001`, `App.svelte`)**:
  - `SettingsDrawer` `onOpenSkillAuthor` 콜백이 3번째 인자 `existingResources`를 `openSkillAuthor`까지 전달하도록 수정해 `SkillAuthorModal`에서 기존 `references/`·`assets/`·`scripts/` 목록과 삭제 토글이 정상 노출되도록 복구
- **Node.js 지원 범위 정합 및 Markdown 표 가독성 보완 (`A15-IMP-002`, `A16-IMP-002`, `spec.md`, `frontend/package.json`, `frontend/package-lock.json`, `README.md`, `BUILD_GUIDE.md`, `build.ps1`, `tokens.css`)**:
  - `spec.md`·`BUILD_GUIDE.md`·`README.md`·`build.ps1`·`package.json`·`package-lock.json` 루트 `engines`를 잠금 의존성(`jsdom@31.0.1` 등) 기준 `^22.22.2 || ^24.15.0 || >=26.0.0`(권장 `24.15.0+`)으로 통일
  - 화면 전용 `.md-body .md-table-wrap` 내부 표에 `width: max-content; min-width: 100%`, 셀 최소 폭/단어 줄바꿈(`min-width: 84px; max-width: 280px; word-break: keep-all`), 셀 내부 인라인 코드 `white-space: nowrap`을 적용해 식별자·숫자 세로 분절을 방지(페이지 가로 스크롤 `0` 및 인쇄/PDF 스타일 비변경)

### Fixed (15차 감사 `audit_report_15.md` 시정)
- **기존 스킬 편집/다듬기 리소스 파일 보존 (`A15-DBG-001`, `internal/skills/`, `SettingsDrawer.svelte`, `SkillAuthorModal.svelte`)**:
  - `SkillDraft`에 `DeleteResources`·`ReplaceAllResources`를 도입하고 기존 스킬 덮어쓰기 시 미지정 `references/`·`assets/`·읽기 전용 `scripts/` 파일을 스테이징(`.stage-*`)에 자동 보존해 무변경/설명/원문 편집·`RefineDraft`에서 리소스가 소실되지 않도록 수정(명시적 삭제 토글·전체 폴더 재가져오기만 제거/전체 교체, `FIN-F003` 실패 원자성 유지)
- **`.gitignore` 재귀 `/**/` 해석 및 불완전 정책 Fail-Closed (`A15-SEC-001`, `A15-SEC-002`, `internal/workspace/`, `FilesDrawer.svelte`)**:
  - `filter.go` `matchRulePath`에 Git 의미의 중간 `/**/`(`0`개 이상 디렉터리) 매칭을 구현하고, `bufio.Scanner` `64 KiB` 행 길이 제한 대신 스트리밍 줄 판독을 도입해 `70,000`자 이상 긴 주석 뒤 규칙이 누락되지 않도록 수정
  - `512 KiB`/`256`파일/`2 MiB` 한도 또는 파싱 오류로 검증하지 못한 `.gitignore` scope는 인덱싱 제외·직접 `read_file`/첨부/`search_text` Fail-Closed 차단 및 `WorkspaceSummary.GitIgnoreWarning` 노출(조기 중단 시 조상 `.gitignore` 온디맨드 검증 포함)
- **비동기 선택 소유권 및 Hand-off 초안 보호 (`A15-DBG-002`, `A15-DBG-003`, `App.svelte`, `SettingsDrawer.svelte`, `HandoffDrawer.svelte`)**:
  - `App.svelte` 첨부 낙관적 추가·제거 순번 가드 및 `sessionOpSeq`/작업공간 소유권 검증으로 지연 응답이 최신 첨부·세션을 덮어쓰는 경합 제거
  - `SettingsDrawer.svelte` `modelFetchSeq`·제공자 일치 검사로 탭 전환 후 이전 제공자 모델 목록이 현재 선택/override를 덮지 않도록 수정(캐시 백그라운드 갱신은 유지)
  - `HandoffDrawer.svelte` `editorGen`·저장 중 이동 비활성화·`isDirty` 미저장 전환 확인으로 저장 응답이 새 초안 B를 덮어쓰지 않도록 보호
- **수식 의미 장식 기호 보존 (`FIN-F012 — Re-audit #1`, `internal/export/docx_math.go`, `internal/llm/multimodal/office_extract.go`, `frontend/src/lib/mathFormat.ts`)**:
  - `\hat`/`\widehat`/`\bar`/`\overline`/`\vec`/`\tilde`/`\widetilde`/`\dot`/`\ddot`/`\underline`를 DOCX `<m:acc>`/`<m:bar>`(`ExtractDocx` 왕복 디코드 포함) 및 평문·2D 폴백 명시 표기(`hat(x)`, `bar(x)`, `overline(x)`, `vec(x)` 등)로 보존하고 미지원 명령 `\` 접두사 유지
- **CDP 동시 이벤트 큐 분리 및 한국어 IME 조합 보호 (`A15-DBG-005`, `A15-DBG-004`, `internal/browser/cdp.go`, `Composer.svelte`)**:
  - `cdp.go` `readLoop`와 `Fetch.requestPaused` 워커 풀(`16`, 버퍼 `256`)을 비차단 분리(포화 시 Fail-Closed `ErrCDPEventQueueOverflow`)해 `17`건 이상 동시 이벤트에서 `Call()` 응답 수신 정체 제거
  - `Composer.svelte`에 `compositionstart`/`compositionend`, `isComposing`, `Process`, `keyCode 229` 가드를 추가해 한국어 IME 조합 중 Enter가 전송/자동완성으로 처리되지 않도록 수정
- **문서·환경·계약 정합성 동기화 (`A15-IMP-002`, `spec.md`, `BUILD_GUIDE.md`, `README.md`, `IMPLEMENTATION_SUMMARY.md`, `build.ps1`, `frontend/package.json`)**:
  - `Node >= 22.22.2` (`24+` 권장)·`wails3@v3.1.0`·`0.8.1` 기준, `10`서비스/`85`메서드/`17`이벤트 요약(`GitService` 2개 legacy 메서드 포함), `ChatDoneEvent.status`·`BrowserStatusEvent.captureEpoch` 반영

### Changed (상단 UI 리디자인 제안 B `A15-IMP-001`)
- **`HeaderBar` · `WorkspaceStrip` · `ChatControlTelemetryBar` · `SettingsDrawer` 재구성 (`ui_improvement_proposal_15.md` 제안 B)**:
  - 상단 주 메뉴 한국어 라벨(`파일`/`문서`/`대화`/`설정` + 우측 핀 아이콘), 작업공간 경로+`정보 ▾`(전체 경로·branch/규칙/파일수 접힘), 독립 전체 폭 모델 행+`ID ▾`(전체 이름·ID 선택 복사), `대화 옵션 ▾` 오버레이(`프롬프트`/`추론`/`검색`/`스킬`/`브라우저`)+현재 선택 요약+`문맥 n%`/`본문 n%`, 설정 창 `min(480px, calc(100vw-16px))` 및 `400px` 이하 `3×2` 탭 배치·전체 모델 ID 표시 적용 (`designs.md` 선행 반영)

## [0.8.1] - 2026-12-02 (Audit #14 & Multi-Audit #1 Hardening Release)

### Fixed (멀티 감사 1회 `final_audit_report_1.md` 시정)
- **세션·Hand-off·스킬 동시성 및 실패 원자성 강화 (`FIN-F001`~`FIN-F005`)**:
  - `SessionStore.Update` 필드 단위 병합으로 원격 파일 정리(`CleanupRemoteFiles`)와 채팅 저장/삭제 경합 유실·부활 방지(`FIN-F001`)
  - Hand-off 수정·삭제 시 레지스트리 쓰기 실패하면 디스크 파일 역복구·임시 휴지통 복원(`FIN-F002`), 스킬 덮어쓰기 스테이징 디렉터리 선검증·원자 교체(`FIN-F003`)
  - `ChatMessage.FinishReason` 영속화 및 `truncated`/`blocked` 상태·UI 배지·Hand-off 경고 배너 보존(`FIN-F004`), 3사 어댑터 WHATWG 다중 행 `data:` SSE 프레이밍·손상 JSON 오류 보존(`FIN-F005`)
- **제공자 계약·문서 추출·`.gitignore` 정확성 (`FIN-F006`~`FIN-F010`, `FIN-F016`)**:
  - Anthropic `/v1/models` 객체/불리언 혼합 `capabilities` 파싱(`FIN-F006`), `thinking`+`signature`+`redacted_thinking` 블록 순서 보존 왕복(`FIN-F007`), `max_tokens <= effectiveOutputLimit` 강제 및 사전 거부(`FIN-F008`)
  - OpenAI 호환 `o1`/`o3`/`o4`/`gpt-5` `max_completion_tokens` 선택 및 400 자동 적응(`FIN-F009`), XLSX 미계산 수식 `[formula <좌표>: =<수식> (uncached)]` 보존(`FIN-F010`), 중첩 하위 `.gitignore` 스캔/읽기/검색/첨부 전수 적용(`FIN-F016`)
- **내보내기 충실도·수식·PDF 텍스트·중복 제목·충돌 UX (`FIN-F011`~`FIN-F015`, `FIN-F017`~`FIN-F018`, `A04-F004`)**:
  - `blockquote`/`list` 내부 중첩 차트·이미지 순서·색상 보존(`FIN-F011`), 수식 원문(`data-math-tex`)·단일 `<math>`·DOCX `<m:oMath>`·Unicode 읽기용 포맷 일원화(`FIN-F012`), Shadow DOM CSS 격리 높이 측정으로 `<foreignObject>` PNG/JPG 꼬리 잘림 제거(`FIN-F013`)
  - PDF 폰트 폭/커서 기반 단어 경계 판별로 영단어 내부 공백 제거(`FIN-F014`)·단문 안내 보강(`A04-F004`), `read_file` 정확한 전체 줄 수/하한 표기(`FIN-F015`), 첫 Markdown 제목 중복 헤더 제거(`FIN-F017`), 동날 Hand-off 초안 슬러그 자동 순번 제안 및 한국어 안내(`FIN-F018`)

### Fixed (14차 감사 `audit_report_14.md` 시정)
- **Hand-off 편집 탭 4형식 차트·다이어그램 동등 내보내기 (`IMP-F022`, `frontend/src/components/HandoffDrawer.svelte`, `frontend/src/lib/richRender.ts`, `frontend/src/lib/clipboard.ts`, `frontend/src/App.svelte`)**:
  - `renderVisualsInContainer`/`destroyVisualsInContainer` 및 비동기 오프스크린 렌더링 라이프사이클(`withRenderedHandoffSource`)을 도입해 편집 탭·미리보기 탭 모두 `DOCX`/`PDF`/`PNG`/`JPG` 저장 및 서식 복사 전에 `Chart.js`/`Mermaid` 시각물 렌더링 완료를 대기·정리하며, 파싱 오류 블록(`.md-visual-error`)은 오류 제목과 원문 코드를 보존
- **`PNG`/`JPG` 2D 캔버스 폴백 이미지 렌더링·폰트 일치 래핑·높이 한도 가드 (`DBG-F024`, `frontend/src/lib/exportCapture.ts`)**:
  - `foreignObject` 렌더 실패 폴백(`renderBlocksCanvasFallback`)이 이미 인라인화된 `image_png` 차트·다이어그램 비트맵을 디코드·배치(`drawImage`)하고, 측정(`probeCtx`)과 그리기(`ctx`) 폰트를 일치시켜 오른쪽 텍스트 잘림 없이 래핑(`right <= pixelWidth`)하며, 텍스트+이미지 합산 높이 `16,384 px` 초과 시 절단 저장 대신 오류를 반환
- **동시 기동 시 진행 중 헤드리스 PDF 작업 디렉터리 보호 (`DBG-F025`, `internal/export/pdf_export.go`, `internal/export/lock_windows.go`, `internal/export/lock_other.go`)**:
  - 작업 디렉터리(`tmp_export/pdf-*`) 생성 전 형제 OS 배타 잠금 파일(`pdf-*.lock`) 선행 획득 및 프로세스 내 활성 맵 보호를 적용해 동시 인스턴스 `CleanupStaleExportTemp`가 활성 작업의 `doc.html`/디렉터리를 삭제하지 않도록 차단하면서 비정상 종료 고아 디렉터리와 잠금 파일은 정상 회수
- **인쇄 폴백 5열 가로 방향 및 1페이지 표 시작 보정 (`IMP-F023`, `frontend/src/lib/exportCapture.ts`, `frontend/src/styles/tokens.css`)**:
  - `triggerIsolatedPrint`가 `5`열 이상 표 감지 시 `@page { size: A4 landscape; margin: 14mm; }`를 동적 주입하고, `#codementor-print-stage`의 `table`/`pre` `break-inside: avoid`를 해제·`thead { display: table-header-group; }`·`tr { break-inside: avoid; }`를 적용해 1페이지 제목 직후 1행부터 출력

### Fixed
- **Gemini 도구 선언 JSON Schema HTTP 400 수정 (`internal/llm/providers/gemini.go`, `internal/advisor/modes.go`, `internal/advisor/loop.go`)**:
  - `propose_skill_draft.resources`의 `additionalProperties` 사용으로 Gemini `v1beta` API에서 발생하던 `HTTP 400 INVALID_ARGUMENT (Unknown name "additionalProperties")` 오류를 수정하고, `resources`를 `{path, content}` 객체 배열 스키마로 교체(`parseSkillDraftResources`는 배열·레거시 맵·JSON 문자열 모두 호환 파싱)
  - `buildGeminiPayload`에 `sanitizeGeminiToolParameters`를 도입해 Gemini 미지원 키워드(`additionalProperties`, `$schema`, `$defs`, `default` 등)를 재귀 제거하고, 무인자 도구(`browser_snapshot`, `browser_console_network`)의 빈 루트 `object` `parameters` 생략 및 중첩 빈 `object`의 문자열 스키마 변환을 적용(원본 `ToolDef.Parameters` 및 Anthropic/OpenAI 스키마 비변경)
- **Mermaid Flowchart/Graph 파싱 실패 자동 보정 폴백 (`frontend/src/lib/mermaidRepair.ts`, `frontend/src/lib/richRender.ts`, `internal/advisor/modes.go`)**:
  - 1차 `mermaid.render()` 실패 시에만 `repairMermaidForRender`가 동작해 `A[...]`/`B(...)` 등 미인용 노드·`subgraph`·엣지 라벨의 괄호/콜론/슬래시 등 특수문자를 큰따옴표로 보정해 1회 재렌더링(`securityLevel: 'strict'`, `htmlLabels: false`, `DOMPurify` SVG 정화 동일 유지; 정상 다이어그램·비-Flowchart 무영향)
  - Layer 1 Mermaid 프롬프트 규칙에 모든 노드 라벨 큰따옴표(`A["Auth (Go)"]`/`B("API: v1")`) 권장 예시를 보강
- **헤드리스 PDF 내보내기 실패(`out.pdf` 미생성) 및 임시 프로필 누수 수정 (`internal/export/`, `internal/browser/locator.go`, `internal/app/export_service.go`, `bootstrap.go`)**:
  - Edge `--headless=new` 신규 프로필 초기화 중 `doc.html` 미적재로 종료 코드 `0`과 함께 `out.pdf`가 누락되던 문제를 해결하기 위해 백그라운드 기능 비활성 플래그·`30s` 타임아웃·Windows Job Object(`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`) 자식 프로세스 정리·신규 프로필 `1`회 재시도(`profile-1`/`profile-2`) 및 `customBrowserPath` 미지정 시 보조 설치 브라우저(예: Chrome) 자동 폴백(`LocateAllSystemBrowsers`)을 추가하고, 앱 기동 시 잔존 `tmp_export/pdf-*` 자동 스윕(`CleanupStaleExportTemp`)을 연결
- **저장 폴더 기억 (`lastExportDir`) 복원 수정 (`internal/session/config_store.go`, `internal/app/export_service.go`)**:
  - `DOCX`/`PNG`/`JPG`/`PDF` 저장 성공 시 선택한 폴더를 메모리와 `config.json`(`lastExportDir`)에 저장해 다음 `SaveFileDialog`가 매번 `Documents`로 초기화되지 않도록 수정(폴더 미설정·삭제 시에만 `Documents` 폴백)

### Changed
- **전체 4종 내보내기(`DOCX`·`PDF`·`PNG`·`JPG`) 공통 전체 내용 표시 문서 레이아웃 개선 (`frontend/src/lib/clipboard.ts`, `exportCapture.ts`, `App.svelte`, `internal/export/pdf_export.go`, `docx_writer.go`)**:
  - 사이드바(`420px`) 기준 축소 대신 SVG 자연 `viewBox` 치수로 다이어그램 래스터화, `PNG`/`JPG` 문서 제목 헤더 및 `920~1280px` 폭 자동 확장(2D 폴백 줄바꿈 포함), `PDF`/`DOCX`의 `5`열 이상 광폭 표 자동 A4 가로 방향(`landscape`)·표 헤더 반복(`thead`/`<w:tblHeader/>`)·비절단 페이지 분할·비율 열 너비(`autofit`/`<w:tblGrid>`) 공통 적용
- **시스템 프롬프트 하네스 정합 보강 (`internal/advisor/modes.go`, `internal/advisor/browser_guard.go`, `internal/advisor/loop.go`)**:
  - **Layer 1**에 `[UNTRUSTED BROWSER SNAPSHOT]` 우선순위 규칙, 대용량 `CSV`/`JSON`/`LOG` 스마트 프리뷰·`.pptx`/`.hwpx`/`.ipynb`/`.pdf` 첨부 및 UI 전용 `[저장 ▾]` 내보내기 경계, `propose_skill_draft` 명시 요청·비디스크 저장 경계, Agent Browser 턴 예산 보너스(`+4회/+24 KiB`)·`OFF` 상태 상단 `BROWSER` 칩 연결 안내 추가(Layer 1–3 KV 캐시 Prefix 바이트 불변 유지)
  - **Layer 6**(`BrowserPromptContext`)에 현재 열린 페이지 `CurrentURL`·`PageTitle`·`Viewport`/`DefaultViewport` 상태, `browser_open` 선행·`browser_console_network` 오류 추적·최신 스냅샷 `target_id` 기반 `click_safe` 작업 순서, 비로그인 격리 프로필 한계(`RISK-14`) 동적 주입 추가
- **Agent Browser `외부 웹 페이지 열람 (HTTPS)` 역할 구분 안내 보완 (`frontend/src/lib/browserUi.ts`, `ChatControlTelemetryBar.svelte`, `SettingsDrawer.svelte`, `App.svelte`)**:
  - `BROWSER` 칩 툴팁·팝오버(`외부 웹 페이지 열람 (HTTPS)`) 및 `Settings > 브라우저` 안내 문구에 브라우저는 키워드 웹 검색기가 아니라 웹페이지 직접 열람 도구임을 명시하고, `SEARCH`가 `OFF`일 때 `[검색 설정]` / `[자율 탐색 설정]` 바로가기가 포함된 안내 배너를 표시하도록 보완

## [0.8.0] - 2026-12-01 (Agent Browser Release)

### Added
- **Agent Browser 코어 및 공용 실행기 보안 (`Phase 1 · v0.7.1`, `internal/browser/`, `internal/export/browser_locator.go`)**:
  - Windows 시스템 Edge/Chrome 탐색 및 `ValidateBrowserExecutablePath`/`ResolveBrowserExecutable`(UNC·심볼릭 링크·NTFS 정션 차단, `msedge.exe`/`chrome.exe` 한정, Fail-Closed)을 PDF 내보내기와 공용으로 통합
  - `--headless=new` 격리 실행기(`%LOCALAPPDATA%\CodeMentor\browser_tmp\<rand>` 임시 프로필), Windows Job Object(`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`), 유휴 자동 종료(`3..30분`, 기본 `10분`), 메모리 전용 링 버퍼(`20`장) 및 재시작 `OFF` 기본값 구현
  - **2중 `RISK-12` 격리**: `--proxy-bypass-list=<-loopback>` + Go 루프백 강제 프록시(IP-pinned `DialContext` DNS Rebinding 방어) + CDP `Fetch.enable` 이중 게이트로 **외부 웹(`external_web`: `https://` 공인 IP 전용)** vs **로컬 프리뷰(`local_preview`: 단일 승인 `http://localhost|127.0.0.1:<port>` + 동일 오리진 `ws://` HMR + 공인 `https://` 서브요청, 타 로컬 포트/사설 IP/메타데이터 차단)** 상호 배타 모드 적용
  - `POST`/`PUT`/`PATCH`/`DELETE` 쓰기 차단, 다운로드·권한·JS 다이얼로그·파일 선택기 차단, `SecretRedactor.Sanitize` 정화, 스냅샷 발급 `target_id` 기반 6단계 허용 목록 `click_safe` / `scroll` / `viewport` (최대 `1,024,000 px`, `1280×800` / `768×1024` / `390×844` 반응형 프리셋) 가드레일 구현
- **Advisor 5종 브라우저 도구 · Mode A 출처 검증 · 3사 프로바이더 Vision 연동 (`Phase 2 · v0.7.2`, `internal/advisor/`, `internal/llm/`)**:
  - `BrowserMode != off && SupportsTools`일 때만 `browser_open`, `browser_snapshot`(`<= 24 KiB`), `browser_screenshot`(`<= 2 MiB`), `browser_console_network`(`<= 16 KiB`), `browser_interact` 5종 도구 노출(턴당 브라우저 최대 `6`회·스크린샷 `2`장, 합산 턴 예산 `+4회 / +24 KiB`)
  - `AllowArbitraryPublicHttps == false`(기본값)에서 사용자 발화(`role == "user"`) 및 같은 턴 `web_search` 결과 오리진만 허용하는 Mode A 출처 경계(`ERR_BROWSER_ORIGIN_NOT_GROUNDED`), Layer 6 동적 주입(Layer 1~3 KV 캐시 Prefix 바이트 100% 불변), `[UNTRUSTED BROWSER SNAPSHOT]` 신뢰 경계 래핑
  - `llm.ToolResult.Parts` 확장 및 Anthropic(`tool_result` 블록 배열)·Gemini(형제 `inlineData`)·OpenAI 호환(연속 `role: "tool"` 후 단일 합성 `role: "user"` `image_url`) 멀티모달 스크린샷 전달 + 비-Vision 모델 `0B` 차단
- **UI 전용 `BrowserService` & `420×680` 컴팩트 브라우저 UI (`Phase 3 · v0.8.0`, `internal/app/browser_service.go`, `frontend/`)**:
  - Wails `10`번째 서비스 `BrowserService` (`GetStatus`, `SetMode`, `Disconnect`, `TestLocalPreview`, `GetCapturePreview`, `SaveBrowserConfig` — LLM 도구 미노출) 및 `codementor:chat:browser_read` / `codementor:browser:status` 이벤트 (`17`종) 추가
  - 앱 종료·워크스페이스 전환·닫기·원격 브랜치 전환 시 실행 중인 브라우저 및 `browser_tmp/` 자동 파기(`go test -race` 레이스 `0`건, 세션 JSON 내 이미지 바이너리 `0B` 불변)
  - `LocalPreviewBanner.svelte`(Mode B `28px` 고대비 배너 + 원클릭 `[연결 해제]`), `ChatControlTelemetryBar.svelte`(`BROWSER` 칩 & `z=20` 3단 상호 배타 팝오버 + `360px`/`420px` 반응형 래핑), `SettingsDrawer.svelte` 6번째 **`브라우저`** 탭(Edge/Chrome 진단·`customBrowserPath`·뷰포트·유휴 시간·Mode A 고급 토글), `MessageItem.svelte` 접이식 `BROWSER · N건` 트레이스(지연 메모리 썸네일 & 만료 안내), `VisualZoomModal.svelte` 스크린샷 확대 및 `ExportService.ExportImage` 저장 연동

### Fixed (12·13차 감사 `audit_report_12.md` / `audit_report_13.md` 시정)
- **최상위 문서 HTTP 상태 독립 보존 (`DBG-F023`, `internal/browser/console.go`, `internal/browser/manager.go`)**: `mainDocResponses`·`confirmedMainStatus`와 `unclassifiedDocs`(인덱스 0 보존)를 서브프레임 `Document` 응답 목록과 독립적으로 분리해 `64`개 이상 하위 프레임 순차 로드에서도 본문 `200`/`404` 상태를 보존하며, 동일 문서 내 `#` 프래그먼트 이동(`loaderId == ""` · 해시 일치) 시 직전 확정 상태를 유지하고 서브프레임 `>= 400` 오류는 `ConsoleAndNetwork`에 계속 집계 (`docs/audit/remediation_13.md`)
- **연결 해제·모드 전환 시 캡처 즉시 만료 (`IMP-F021`, `internal/browser/`, `frontend/src/`)**: `Status.CaptureEpoch` 전파 및 세대/시퀀스 가드(`createCapturePreviewStore`, `expireImageZoomPayload`, `App.svelte` / `MessageItem.svelte` / `VisualZoomModal.svelte`)를 통해 열린 트레이스 카드 썸네일·저장 버튼과 `VisualZoomModal`을 즉시 만료시키고 지연 비동기 `GetCapturePreview` 복원을 차단
- **브라우저 URL 시크릿 마스킹 (`SEC-F016`, `internal/browser/capture.go`, `internal/advisor/loop.go`, `internal/session/session_store.go`, `internal/app/`)**: 스크린샷·트레이스 이벤트 및 `SessionStore.Save` JSON 기록 시 `secret.Sanitize`를 적용해 URL 내 민감 쿼리·토큰을 마스킹
- **반응형 뷰포트 및 모델 캡처 치수 기준 명확화 (`XPF-F006`, `spec.md`, `v0.8_roadmap_handoff.md`, `DESIGN_DECISIONS.md`, `audit_roadmap.md`, `SettingsDrawer.svelte`)**: 세로형 프리셋(`768×1024`, `390×844`)과 모델 전달 상한(`width <= 1280 px`, `height <= 1024 px`, 총 픽셀 `<= 1,024,000 px`, `<= 2 MiB`)을 분리 정의 (`docs/audit/remediation_12.md`)

## [0.7.0] - 2026-11-30 (v0.7.0 Phase 3 Release)

### Added
- **UI 전용 결과물 파일 내보내기 (`ExportService`, `internal/export/`, `frontend/src/lib/exportCapture.ts`)**:
  - `GetExportCapabilities`, `ExportDOCX`, `ExportImage`, `ExportPDF` 추가(Wails `SaveFileDialog` + `AtomicWriteFile` 전용, **LLM 도구 스키마 미등록**)
  - **Pure-Go `.docx` 생성 (`docx_writer.go`, 외부 의존성 0)**: 제목/문단/인라인 서식(`Runs`/`ItemRuns` 기반 `w:b`·`w:i`·`w:strike`·인라인 코드)/목록/표(`#D8DDE3` 테두리·`#F1F3F5` 헤더)/코드 블록(`#F6F7F8`, `Consolas`)/인용/한글(`Malgun Gothic`)/검증된 PNG 이미지(`image/png.DecodeConfig`, ≤5 MiB/개·≤20개) 임베드 및 XML 1.0 금지 제어문자 정화
  - **2x 고해상도 이미지 내보내기 (`image_export.go`)**: 프론트엔드 2x 캡처(`16,384 px` 높이 가드, SVG/Canvas/CSS 인라인화) 후 백엔드 base64 ≤ 25 MiB 및 `PNG`/`JPEG` 매직 바이트 재검증 저장
  - **격리 헤드리스 PDF & 인쇄 폴백 (`pdf_export.go`, `browser_locator.go`)**: UNC/리파스 포인트를 차단한 표준 Edge/Chrome 탐색 + Go 측 `<script>`/`on*`/`javascript:` 재차단·강제 CSP 메타(`default-src 'none'`) + `--headless=new --disable-javascript --print-to-pdf`(`15s`, `HideWindow: true`, `tmp_export/` 즉시 정리); 미탐지 환경에서는 `FallbackPrintRequired: true` → `#codementor-print-stage` `window.print()` 자동 폴백
  - **UI 저장 진입점 확장**: 메시지 하단 `[저장 ▾]`, 개별 코드·다이어그램/차트 블록 `저장`, `SelectionToolbar` 선택 영역 `[저장 ▾]`, `HandoffDrawer` `[저장 ▾]` 제공
- **Pure-Go 한국어 PDF 텍스트 레이어 추출 (`internal/llm/multimodal/pdf_extract.go`)**:
  - 2026-11-30 스파이크 검증 통과(실제 Chrome headless 한국어 PDF 204/204 `100.0%`, Word 스타일 `beginbfchar` 36/36 `100.0%`, 한컴 스타일 `beginbfrange` 40/40 `100.0%`, 스캔 PDF 탐지, Zlib 폭탄 차단, 외부 Go 의존성 0개)
  - 비-PDF 지원 모델 및 비-Gemini 대용량 PDF에 대해 `TransportOfficeExtractedText` 자동 폴백(`MaxPDFArchiveBytes = 25 MiB`, `MaxPDFPages = 100`, `CapExtractedDocument` 예산 연동), 텍스트 비공백 `< 40`자 시 `ERR_PDF_SCANNED_NO_TEXT` 반환

### Changed / Fixed (Audit #10 시정)
- **PPTX 발표 순서 추출 계약 갱신 (`office_extract.go`, `spec.md`, `DESIGN_DECISIONS.md`)**: 단순 `slideN.xml` 파일명 숫자순 대신 `_rels/.rels` → `ppt/presentation.xml` (`p:sldIdLst`) + `presentation.xml.rels` 기준 발표 순서로 슬라이드와 발표자 노트를 추출하고 표시 순번(`## Slide 1`, `## Slide 2`)을 부여하도록 변경(`sldIdLst` 부재 시 숫자순 폴백 유지)
- **DOCX 인라인 서식 구간 보존 (`exportCapture.ts`, `docx_writer.go`)**: `TextRun`(`bold`/`italic`/`code`/`strike`) 직렬화·OOXML `<w:rPr>` 생성을 추가해 문단·인용·목록 내 굵게/기울임/코드/취소선 혼합 서식을 Word에서 그대로 유지
- **단독 차트·시각/코드 블록 4형식 내보내기 수정 (`clipboard.ts`, `exportCapture.ts`)**: `.md-visual-block`/`.md-code-block` 루트 요소 직접 전달 시 `cloneSourceIntoSandbox`·`cloneCleanSandbox`·`inlineVisualsAsPNG`가 루트 자체를 보존·래스터화하도록 수정해 DOCX·PDF·PNG·JPG 블록 단독 저장에서 차트 누락 해소
- **PDF 반복 Form XObject 추출 수정 (`pdf_extract.go`)**: 페이지 단위 공유 `visitedForms` 대신 재귀 활성 스택(`delete` unwind)으로 전환하고 호출(`256`)·깊이(`8`)·페이지 출력(`128 KiB`) 가드를 유지해 동일 양식 반복 문구(`Do`)가 매번 정상 추출되도록 수정

### Changed / Fixed (Audit #11 시정)
- **선택 영역 라이브 차트/시각 요소 실체화 (`clipboard.ts`, `SelectionToolbar.svelte`)**: `Range.cloneContents()` 전 선택 범위에 교차하는 라이브 `<canvas>`/`<svg>`/`.md-visual-block`을 임시 식별(`data-cm-live-*`, `finally` 즉시 정리)하는 `materializeRangeFragment`를 도입해 `SelectionToolbar`의 `서식 복사`·`DOCX`/`PDF`/`PNG`/`JPG` 저장 시 선택된 차트 실제 픽셀을 유지하고 미선택 차트는 제외하도록 수정
- **선택 영역 내 단일 단어/부분 인라인 조상 서식 보존 (`clipboard.ts`)**: `Range` 경계가 단일 텍스트 노드 내부에 머무를 때도 `[data-selectable-content="true"]` 경계까지 감싸는 `<strong>`/`<em>`/`<code>`/`<del>` 조상 스타일을 선택 조각에 복원해 Word `<w:b>`/`<w:i>`/`<w:strike>`/인라인 코드 서식을 선택 밖 텍스트 누출 없이 보존
- **Word 다단계 중첩 목록 계층·들여쓰기 보존 (`exportCapture.ts`, `internal/export/`)**: `ExportBlock.ListItems`(`ListItem`: `Text`/`Runs`/`Depth`/`Ordered`/`Index`) 및 `docx_writer.go` 깊이별 들여쓰기(`w:left = 360 * (depth + 1)`)·불릿(`•`/`◦`/`▪`) 출력을 추가해 중첩 하위 항목 병합 없이 계층과 인라인 서식을 함께 유지

## [0.6.2] - 2026-11-30 (v0.7.0 Phase 2)

### Added
- **콘텐츠 전용 텍스트 배율 (`50% ~ 200%`)**:
  - `WindowPreferences.ContentScalePct` (기본 `100`, `50..200`, 10단위 정규화) 및 `WindowService.SetContentScale` Wails 메서드(`config.json` 즉시 영속화) 추가
  - `ChatControlTelemetryBar` 2행 우측 `[100%]` 배율 칩 & 팝오버(`[-]`, 슬라이더, `[+]`, `[100%]` 초기화), `Settings > 일반` 배율 슬라이더 및 전역 단축키(`Ctrl + =`/`+`/`-`/`0`) 추가
  - `--content-scale` CSS 변수를 `.md-body`·사용자 메시지·`THINKING`·`HandoffDrawer`·`Composer` 텍스트에만 적용하고 상단 크롬/드로어 헤더를 고정해 `200%`에서도 `360×540`/`420×680` 창 붕괴 방지
- **클립보드 2-모드 + 원문 복사 및 표 TSV (`frontend/src/lib/clipboard.ts`)**:
  - `copyRichHTML` (DOMPurify 정화 + 인라인 CSS + Mermaid SVG/Chart Canvas 2x PNG 인라인·코드 폴백 + `ClipboardItem`), `copyPlainTextPreservingTables` (Markdown 기호 제거 + `eastAsianWidth` 동아시아 문자폭 표 정렬), `copyMarkdownRaw` 및 표 상단 1클릭 `TSV` 복사 버튼 추가
  - `MessageItem`·`HandoffDrawer` 복사 버튼을 `[복사 ▾]` (`서식 복사` / `텍스트 복사` / `Markdown 원문`) 메뉴로 통합
- **드래그 선택 플로팅 툴바 (`SelectionToolbar.svelte`)**:
  - `.md-body` 및 `HandoffDrawer` 미리보기에서 텍스트 드래그 선택 시 선택 영역 상/하단에 `z-index: 30` 플로팅 바(`서식 복사` / `텍스트 복사`) 표시

## [0.6.1] - 2026-11-30 (v0.7.0 Phase 1)

### Changed
- **앱 정체성 용어 정비 ("원본 코드·로컬 데이터 비수정")**:
  - `README.md`, `spec.md`, `designs.md`, Layer 1 시스템 프롬프트(`modes.go`), `WorkspaceService.SelectWorkspace` 및 프론트엔드 배지(`WorkspaceStrip` `[비수정]`, `FilesDrawer` `[비수정 · RO]`, `HeaderBar`, `MessageFeed`, `Composer`) 전반을 `"원본 코드·로컬 데이터 비수정 (Zero-Edit)"` 기준으로 통일하고 `"Read-Only"`를 파일 탐색 도구 경계(`list_dir`, `read_file`, `search_text`)로 명확화

### Added
- **Pure-Go 문서·노트북 추출기 3종 확장 (외부 Go 의존성 0개)**:
  - `.pptx` (`office_pptx`): `openBoundedZip` 재사용, 슬라이드 파일 숫자 오름차순(`slide2` < `slide10`, 최대 `100`장) 정렬·문단/표·대응 `notesSlide` 발표자 노트 추출
  - `.hwpx` (`office_hwpx`): `openBoundedZip` 재사용, `mimetype`(`application/hwp+zip`)/`Contents/section0.xml` 검증·섹션 숫자 오름차순(최대 `50`개)·중첩 표 평탄화 지원
  - `.ipynb` (`notebook_ipynb`): UTF-8 JSON + `cells` 검증(`<= 10 MiB`, 최대 `300`셀), 커널 언어 감지, 마크다운·코드·짧은 `stream`/`error` 텍스트(`<= 1 KiB`/셀) 추출 및 `image/*`·`text/html`·대용량 base64 출력 완전 제거
- **공통 추출 텍스트 상한 & 구조 목차 (`CapExtractedDocument`)**:
  - `.docx`/`.xlsx`/`.pptx`/`.hwpx`/`.ipynb` 전체에 `64 KiB` 기본 상한(저사양 모델 가용 예산 `40%` 연동 축소, 하한 `8 KiB`) + UTF-8 룬 경계 절단(`TrimTrailingPartialUTF8`) + 상단 `[Document Outline]` 적용
- **대용량 `CSV`/`TSV`/`JSON`/`LOG` 스마트 프리뷰 (`internal/workspace/structured_preview.go`)**:
  - `16 KiB` 또는 `150`줄 초과 시 최대 `2 MiB` 스캔으로 스키마/타입 추론/샘플/tail 및 에러 라인 요약(`<= 24 KiB`)을 생성하며 `EstimateSingleAttachment`와 `PrepareAttachments`가 동일 `buildTextInlinePart` 경로 공유
- **`search_text` Grep형 보강 (`reader.go`, `advisor`)**:
  - 기존 `query`·`glob_filter`와 100% 하위 호환을 유지하며 선택 파라미터 `regex`(Go RE2 `(?i)`, 패턴 `<= 200`자), `path_prefix`(경로 탈출 차단), `context_lines`(`0..2`) 추가

### Fixed
- **`read_file` 단일 장문 줄 `0`바이트 절단 버그 수정 (`internal/workspace/reader.go`)**:
  - 첫 줄(또는 단일 줄) 자체가 `64 KiB`를 초과하는 100 KiB minified JSON/텍스트 읽기 시 빈 출력을 반환하지 않고 UTF-8 룬 경계 이내 Prefix + `[single line truncated at 64 KiB]`를 안전 반환

## [0.6.0] - 2026-11-29 (Phase 3)

### Added
- **GitHub / GitLab 원격 레포 패시브 그라운딩 (`internal/gitremote/`, `GitService`)**:
  - `DiagnoseGitEnv`로 1층(`git.exe`)·2층(`gh`/`glab` CLI 인증 상태, `--show-token` 미사용)·3층(SSH Agent/키·Vault 슬롯) 3단 환경 진단 및 `GitHostConfig`(`github.com`, `gitlab.com`, 사내 Self-hosted 호스트)별 인증 모드(`auto`/`cli`/`vault_pat`/`ssh_key`/`anonymous`) 지원
  - URL 정규화(`urlparse.go`): GitHub HTTPS/브라우저 `/tree/<branch>`, GitLab 다단계 서브그룹/`/-/tree/<branch>`, SSH `git@host:path.git`·`ssh://host[:port]/path.git` 지원 및 `GroundingKind`(`git_github`, `git_gitlab`, `git_custom`) 자동 판별
  - `%LOCALAPPDATA%\CodeMentor\repos\<repoKey>\` 원자적 Shallow Mirror(`--depth 1 --single-branch --no-recurse-submodules`, `120s` 타임아웃, 기본 `500 MiB` 상한 `100~2048` 조정) 및 `workspace.OpenWithGrounding`으로 기존 `os.OpenRoot`·Hard Denylist·`AGENTS.md`/`CLAUDE.md` 인식 재사용
  - `GitService` 14개 메서드 및 `codementor:git:progress` 이벤트 추가 (`8` 서비스/`72` 메서드/`15` 이벤트)
  - `SettingsDrawer` 5탭(`모델`·`검색`·`스킬`·`Git`·`일반`) 완성, `WorkspaceStrip` 원격 배지·클릭 복사·`⎇ branch@sha ▾` 브랜치 전환 팝오버·`[↻]` 수동 동기화·컴팩트 `[열기 ▾]` 메뉴, `RemoteRepoModal.svelte`(URL/최근 원격 레포/진행률 바/SSH TOFU 확인 모달) 구현
- **원격 Hand-off 저장소 분리 (`internal/handoff/`, `HandoffService.OpenHandoffFolder`)**:
  - 원격 워크스페이스에서 생성·편집·삭제되는 Hand-off 문서를 `%LOCALAPPDATA%\CodeMentor\remote_handoffs\<workspaceHash>\`에 `os.OpenRoot` + `O_CREATE|O_EXCL` + SHA-256 검증으로 분리 보관해 클론 캐시 무오염 및 `git reset --hard` 시 유실 방지
  - `HandoffDrawer` 원격 시 `"로컬 앱 보관함 저장 (레포 무오염)"` 배너 및 **`[폴더 열기]`**(`explorer.exe`) 추가

### Security
- **자체 PAT `GIT_ASKPASS` 호스트 바인딩 Loopback IPC & 악성 레포 방어**:
  - URL 내 자격증명(`https://user:pass@`), `http://` 평문 URL, 퍼센트 인코딩(`%20`/`%0a`)·비허용 SSH 사용자명, 명령줄/환경변수 토큰 평문 노출을 모두 차단하고 `127.0.0.1:0` 난수 `nonce`·호스트 바인딩 검증(`https://<expectedHost>` 불일치 시 `403`) 기반 `AskPassServer`(Git PAT/SSH 패스프레이즈 모드 분리) + `main.go` `CODEMENTOR_ASKPASS_MODE=1` 조기 종료 훅으로만 자격증명 전달 후 즉시 `ZeroBytes` 소거
  - 모든 `git` 실행에 `GIT_TERMINAL_PROMPT=0`, `GIT_CONFIG_NOSYSTEM=1`, `GIT_CONFIG_GLOBAL=<.empty_gitconfig>`, `-c core.symlinks=false`, `-c core.hooksPath=<empty>`, `-c core.fsmonitor=false`, `-c http.followRedirects=false`, `-c protocol.allow=never`, `-c protocol.ext.allow=never`, `-c protocol.file.allow=never`, `-c protocol.http.allow=never`, `-c protocol.https.allow=always`, `-c protocol.ssh.allow=always`, `-c filter.lfs.smudge=`, `-c filter.lfs.process=`, `-c filter.lfs.required=false`, `StrictHostKeyChecking=yes` 강제 (`ssh_key`+패스프레이즈 시에만 `BatchMode=no` + `PasswordAuthentication=no` + `KbdInteractiveAuthentication=no` + `NumberOfPasswordPrompts=1` + `PreferredAuthentications=publickey` + `SSH_ASKPASS_REQUIRE=force`, 그 외 `BatchMode=yes` 유지)
  - `SaveGitConfig`·실행 시점 `customGitPath`(`git.exe` 로컬 비리파스 정규 파일, UNC 금지)·`sshKeyPath` 검증 및 SSH TOFU(`ConfirmSSHHostKey`/`ScanSSHHostKey` 호스트·포트·`--`·`fields[0]` 검증, `ssh-keyscan.exe` 폴백) 강제
  - `SyncRepo` 용량 초과 시 대상 캐시 즉시 폐기, 캐시 재로드 크기 재검증, `SwitchRemoteBranch` 실패 은폐 폴백 제거, `Search` 5회 초과 리다이렉트 `ERR_SEARCH_SSRF` 거부, `ImportFromPath` 64 KiB `io.LimitReader`/`os.SameFile` bounded 읽기, `OpenHandoffFolder` 로컬 비선제 생성, 원격 `BuildProjectMap` 로컬 경로 마스킹 및 `SecretRedactor` 단일 토큰/`ssh://` URL 마스킹 적용
  - 기존 세션 `SyncCurrentRemoteRepo()` 수행 후에도 `PinnedProjectMap`/`PinnedWorkspaceRules` 불변으로 유지해 Prefix KV 캐시 무결성 보존

### Fixed
- **Audit #6 (`SEC-F008..F015`, `DBG-F011..F019`, `XPF-F003..F005`, `IMP-F011..F014`) 해소**:
  - 워크스페이스/Git 전환과 `SendMessage` 간 직렬화 가드 및 동일 원격 미러 재열기 시 Windows `os.Root` 핸들 선행 해제 + 2단계 스왑
  - `/skill` 단독 전송 시 `Composer.svelte`·`ChatService.SendMessage` 일치화, `propose_skill_draft` 카드 세션 영속화(`ChatMessage.SkillDrafts`), `handoff.Store.Create` 레지스트리 저장 실패 시 고아 파일 롤백
  - `SkillAuthorModal` `raw <-> form` 편집 보존 및 `editingExisting` 타 스킬 덮어쓰기 차단, 모달/드로어 `busy` 중 닫힘 방지·시크릿 입력 즉시 소거·브랜치 팝오버 stale 응답 차단, 최근 SSH TOFU 재열기·`Settings > Git` 미저장 알림/인라인 TOFU 복구
  - `skills.Store` 중첩 `references/`·`assets/`/`scripts/` 처리 및 롤백, 한국어 UTF-8 룬 경계 절단(`scanner.go`·`reader.go`), 원격 브랜치 대소문자 보존 `ComputeRemoteWorkspaceHash`, 원격 `WorkspaceSummary.HandoffCount`·`DraftHandoffFromSession` 슬러그 동기화
- **Audit #7 (`DBG-F011/XPF-F003`, `DBG-F012`, `IMP-F015`, `DBG-F014`, `DBG-F019`) 해소**:
  - OpenSSH 10.2p1 암호화 개인키 `SSH_ASKPASS` 인증 복구(`-o NumberOfPasswordPrompts=1 -o PreferredAuthentications=publickey`)
  - `CloneOrOpenWithHooks`/`SyncRepo` 트랜잭션 메타 저장 & 실패 시 체크아웃 트리 롤백(`ErrCacheRollbackFailed`), `openRemoteRepoUnlocked` 디스크 메타 버전 검증(`VerifyCachedMetaVersion`) 후 재마운트 및 빈 워크스페이스 이벤트 차단
  - `CanonicalRemoteEndpoint`·`ComputeRepoKeyForURL`·`ComputeRemoteWorkspaceHashForURL` 도입으로 HTTPS/SSH 비기본 포트(`:8443` vs `:9443`) 캐시·워크스페이스·최근 레포 목록·UI 리스트 키 완전 격리
  - `SkillAuthorModal` `yaml` 패키지 기반 무손실 YAML 1.2 파서·직렬화기(`skillMarkdown.ts`) 적용 및 `SkillAuthorModal`·`RemoteRepoModal` `finally` `busy` 해제 후 모달 정상 닫힘 수정
- **Audit #8 (`DBG-F012`, `IMP-F016`, `DBG-F014`) 해소**:
  - `CloneOrOpenWithHooks`·`SyncRepo`에서 `rev-parse --short=7 HEAD` 실패/빈 결과 시 성공 반환 금지 및 이전 `prevHead` 트리 롤백(`VerifyCachedMetaVersion` 재검증/연결 해제)
  - 구버전 원격 해시 대화·인계 문서 안전 승계(`SessionStore.MigrateWorkspace` · `HandoffStore.MigrateRemoteWorkspace` — 엔드포인트 URL/브랜치 검증 시 자동 승계, 모호한 버킷 보존 후 `GitService.ListLegacyRemoteHistories`/`AdoptLegacyRemoteHistory` 및 `Settings > Git` 명시 복구 UI 제공)
  - 백엔드 `ParseSkillMarkdown` 중복 키 차단 + `ParseDraftFromRawMarkdown`/`ValidateSkillDraft` 검증된 원문 Frontmatter 확장 필드(`x-workflow-owner` 등) 무손실 보존 및 `SkillAuthorModal` 확장 필드 원문 모드 자동 진입·미수정 `form -> raw` 전환 보존
- **Audit #9 (`DBG-F012`, `IMP-F016`) 해소**:
  - 롤백 실패 캐시에 `<repoKey>.unrecovered` 지속 마커 기록 및 `loadValidCachedMetaWithLimit`/`ListCachedRepos`/`VerifyCachedMetaVersion` 거부 + `CloneOrOpenWithHooks` 캐시 재사용 시 live `rev-parse --short=7 HEAD` == `CommitSHA` 대조로 앱 재시작 후에도 미복구·불일치 캐시 재사용 차단 및 재클론 완료 후 마커 해제
  - 자동·수동 구버전 원격 기록 승계 시 원본 삭제 실패 롤백·파일 읽기 오류 전파를 적용하고, 일부 실패 시 `WorkspaceSummary.LegacyMigrationWarning`에 남은 대화/인계 수량과 재시도 방법을 기록해 `ERR_LEGACY_MIGRATION_PARTIAL` 반환 및 메인 화면 `[승계 재시도]` 배너·`Settings > Git` 즉시 갱신 제공

## [0.5.0] - 2026-11-29 (Phase 2)

### Added
- **`agentskills.io` 표준 앱 전용 Read-Only 스킬 시스템 (`internal/skills/`, `SkillService`)**:
  - `%LOCALAPPDATA%\CodeMentor\skills\<slug>\SKILL.md` 전용 `os.OpenRoot`+리파스 포인트 차단 저장소 및 `gopkg.in/yaml.v3` YAML Frontmatter 파서·검증기(`name` 정규식·폴더명 일치, `description` 1..1024B, 본문 64 KiB/참조 32 KiB 상한) 구현
  - `SkillService`(10개 메서드: `ListSkills`, `GetSkillDetail`, `SetSkillEnabled`, `SaveSkillDraft`, `DeleteSkill`, `ImportSkillFromDialog`, `OpenSkillFolder`, `GenerateSkillDraft`, `RefineSkillDraft`, `DraftSkillFromMessage`) 및 3개 이벤트(`codementor:skills:updated`, `codementor:chat:skill_read`, `codementor:chat:skill_draft`) 추가 (`7` 서비스/`57` 메서드/`14` 이벤트)
- **3단계 점진적 로딩(Progressive Disclosure) & 열린 대화 즉시 전환**:
  - Layer 6(`8 KiB`/20개 권장 상한)에 활성 스킬 카탈로그와 `/스킬` 명시 호출 힌트를 주입해 앞단 Prefix ①~③ KV 캐시 바이트 100% 보존
  - `read_skill`·`read_skill_resource`(`references/`·`assets/` 전용 `32 KiB` 상한) 도구 추가 및 웹 검색·스킬 동시 활성 시 턴당 도구 상한 `12`회/`80 KiB` 자동 확장
  - `ChatControlTelemetryBar` 2행에 `SKILLS N▾` 빠른 ON/OFF 팝오버(`390px` 미만 자동 컴팩트), `Composer`에 `[/ 스킬]`·`/` 인라인 자동완성 및 `SKILL` 칩, `MessageItem`에 접힘식 `▸ SKILL` 아코디언 추가
- **2종 AI 바이브 생성·승인 저장 플로우 (`SkillAuthorModal.svelte`)**:
  - ① `Settings > 스킬` 탭 `[+ AI로 스킬 만들기]` 모달 및 ② 채팅 중 모델 `propose_skill_draft` 카드(`[편집 후 저장]`/`[저장+켜기]`) 구현
  - 모든 AI 생성·수정·대화 추출 초안은 메모리/UI 미리보기로만 반환되며 사용자가 명시적으로 **`[저장]`**을 클릭하기 전에는 디스크에 기록하지 않음 (`O_CREATE|O_EXCL` 신규 충돌 보호 포함)

### Security
- **스킬 실행 비활성 및 권한 경계 격리**:
  - 외부 프로젝트 리포지토리 내 `.agents/skills/`·`.claude/skills/` 자동 로드를 배제하고 `%LOCALAPPDATA%\CodeMentor\skills\`만 허용
  - 스킬 폴더 내 `scripts/`·실행 파일이 감지되어도 `HasScripts` 안내 배지(`Read-Only · 스크립트 실행 비활성`)만 표시하며 어떤 서브프로세스 실행도 제공하지 않음
  - Frontmatter `allowed-tools`는 기존 읽기 전용 도구 집합과 교집합(`IntersectAllowedTools`)으로만 축소 해석해 `SEC-F001`(Hand-off 쓰기)이나 웹/파일 권한을 승격시킬 수 없도록 차단

### Fixed
- **테스트·UI 다듬기**: `SkillAuthorModal.svelte` `role="dialog"` 컨테이너를 `<div role="dialog">`로 정렬해 `svelte-check` 경고 `0`건 달성, `MessageItem` 푸터 `flex-wrap` 적용으로 `360 × 540 px` 가로 스크롤 `0`건 유지

## [0.4.0] - 2026-11-29 (Phase 1)

### Added
- **공통 선행 기반 확장 (`Vault` v2 · `SecretRedactor` · `Paths` · `6-슬롯` 프롬프트 · `SettingsDrawer` 탭)**:
  - `vault.bin` v2 네임스페이스 키(`llm:<provider>`, `search:<engine>`, `git:pat:<host>`, `git:ssh_passphrase:<host>`) 도입 및 기존 v1 무접두어 키의 `"llm:"` 무손실 자동 마이그레이션 구현 (`internal/secret/store.go`)
  - `SecretRedactor`에 GitHub(`ghp_`, `github_pat_`, `gho_`, `ghu_`)·GitLab(`glpat-`)·Tavily(`tvly-`) 토큰, `X-Subscription-Token`/`Private-Token` 헤더, PEM 개인키 블록, URL 자격증명(`https://user:pass@`) 마스킹 패턴 추가 및 `CheckSafeRedirect` 크로스오리진 헤더 스트리핑 확장
  - `Paths`에 차기 Phase용 디렉터리/경로(`SkillsDir`, `ReposDir`, `RemoteHandoffsDir`, `KnownHostsFile`) 추가
  - 6-슬롯 계층 시스템 프롬프트(`BuildLayeredSystemPromptFull`: 고정 Prefix ①~③ + 동적 Tail ④ 마스터 프롬프트 → ⑤ 웹 검색 하네스 → ⑥ 스킬 예약) 및 5단 우선순위 규칙 고정
  - `SettingsDrawer` 상단 수평 탭 바(`모델` · `검색` · `일반`) 도입 (`360 × 540 px` 가로 스크롤 0건)
- **무료 티어 웹 검색엔진 5종 & 열린 대화 즉시 전환 (`internal/search/`, `SearchService`)**:
  - `Exa`, `Tavily`, `Brave`, `Serper`, `Firecrawl` 공식 HTTP REST 직접 연동(SDK 무의존, `15s` 타임아웃, `1 MiB` 응답 읽기 상한, 크레딧 절약 기본 요청 파라미터) 및 `SearchService`(6개 메서드)·`codementor:chat:search_read` 이벤트 추가(`6` 서비스/`47` 메서드/`11` 이벤트)
  - 활성 엔진의 `SearchCapabilities`에 따라 `web_search` JSON 스키마(`category`, `search_depth`, `vertical`, `country`/`language`, `time_range`, `include_domains`/`exclude_domains`)와 조건부 `web_extract` 도구(`Exa`/`Tavily`/`Firecrawl` 전용) 및 Layer 5 하네스를 매 턴 동적 재구성 — 앞단 Prefix ①~③ 바이트 불변률 100% 보존
  - `ChatControlTelemetryBar` 2행에 `SEARCH` 퀵 전환 드롭다운, `MessageItem`에 접힘식 `▸ SEARCH` 근거·출처 링크 목록(`noopener noreferrer`), 한도 초과(`ERR_SEARCH_QUOTA`) 시 인라인 원클릭 타 엔진 전환 바 및 Settings Opt-in `AutoFallback` 지원

### Security
- **SSRF·쿼리 유출·인젝션 3중 방어**:
  - `web_extract` 호출 및 리다이렉트 전 홉/소켓 다이얼에 대해 `https://` 스킴·userinfo 배제 및 `IsPublicIP`(IPv4-mapped IPv6 언매핑 포함, 루프백·RFC1918·링크로컬 `169.254.0.0/16`/`fe80::/10`·CGNAT `100.64.0.0/10`·ULA `fc00::/7`·멀티캐스트 차단) 강제 검증(`ERR_SEARCH_SSRF`)
  - 모든 검색 쿼리는 HTTP 송신 직전 `secret.Sanitize` + `400`자 상한 적용, 검색 결과(`12 KiB`/`16 KiB` UTF-8 경계 절단)는 `--- [UNTRUSTED WEB RESULT] ---` 경계로 감싸며 `SEC-F001`(`PromptRequestsHandoffWrite`) 승격 대상에서 완전 분리

### Fixed
- **제5차 감사 및 시작·작업 폴더 연결 상태 시정 (`docs/audit/remediation_5.md`)**:
  - `IMP-F008`: `AppConfig.LastWorkspace` 및 `WorkspaceService.{GetCurrentWorkspace,RestoreLastWorkspace,CloseWorkspace}` (`5` 서비스/`41` 메서드)를 추가해 앱 재실행 시 유효한 기존 작업 폴더는 자동 재연결하고, 디스크에서 삭제된 폴더나 명시적 `해제` 이후에는 `"연결된 폴더 없음"` 빈 상태로 깔끔하게 비우며 죽은 최근 폴더 경로를 자동 정리
  - `IMP-F008` UI: `WorkspaceStrip`에 연결 상태 표시 점 + `해제` 버튼을 추가하고, `MessageFeed`의 최근 폴더 목록은 미연결(`!hasWorkspace`)일 때만 노출하며, `Composer`는 미연결 시 `새 대화` 버튼과 입력창을 비활성화
  - `IMP-F009`: `ERR_VAULT_UNREADABLE` (`vaultCorruptError`) 복호화 오류 배너 및 `설정에서 복구` 버튼을 메인 `MessageFeed` 상단에도 노출
  - `IMP-F010`: `--shadow-elevated` CSS 토큰 정의, `EnableFileDrop: false` 정리, Anthropic `Capabilities.{Vision,PDF,ToolUse,Thinking}` `*bool` 역직렬화로 명시적 `false` 반영, `spec.md`/`designs.md`/`audit_roadmap.md`/`BUILD_GUIDE.md` 계약·포트(`9245`) 동기화
  - `DBG-F010`: `Workspace.VerifyRootAccessible()`로 런타임 중 폴더 소실·치환 감지 시 자동 연결 해제, 활성 실행 중 폴더 전환/해제 차단(`hasActiveRuns`), `GetWorkspaceTree` 오류 전파, `App.svelte` 전환 시퀀스(`workspaceOpSeq`/`inManualWorkspaceTransition`)·`Promise.allSettled`·세션 fallback·서랍 상태 초기화 및 `SettingsDrawer.fetchModels()` 설정 동기화 적용
  - `SEC-F005`: `office_extract.go` `.xlsx` 열 인덱스 `XFD`(`16,384`) 상한 초과(`ZZZZZ1`, `XFE1`) 시 `ErrArchiveLimit` 차단 및 행당 `MaxXlsxColsPerRow = 256` 제한
  - `SEC-F006`: `markdown.ts` `isSafeHref`에서 `/`·`\\`·스킴 없는 상대/프로토콜-상대 URL 차단, `richRender.ts` Mermaid `bindFunctions` 제거 및 `Chart.js` `spec.options` 검증·`devicePixelRatio`(`[1, 2]`) 상한 적용
  - `SEC-F007`: `scanner.go` `.gitignore` 열기 시 `Lstat`/`f.Stat`/`os.SameFile`/리파스 포인트 검사 및 `512 KiB` `io.LimitReader` 적용

## [0.3.0] - 2026-11-29

### Added
- **100% 오프라인 리치 Markdown·구문 강조·수식·Mermaid·차트 렌더링 엔진 (`1-B`)**:
  - `markdown-it`(`html: false`, `linkify`, GFM 표/체크리스트) + `DOMPurify` 정화 파이프라인에 `highlight.js/lib/core`(Go, TS/TSX, JS/JSX, Python, Rust, Java, Kotlin, Swift, C/C++, C#, Ruby, PHP, JSON, YAML, Bash/Shell/PowerShell/CMD, SQL, GraphQL, Protobuf, CSS/SCSS, HTML/XML/Svelte/Vue, Markdown, Diff, Dockerfile, Makefile, INI/TOML, Lua, Dart, HTTP 및 Swiss Light `.hljs-*` 색상 토큰), `KaTeX`(`$...$`, `$$...$$`, `\(...\)`, `\[...\]`, 화폐 `\$`·코드 스팬 제외), `Mermaid`(`securityLevel: 'strict'`), `Chart.js v4`(```` ```chart ```` / ```` ```chartjs ```` 순수 JSON 객체 파싱) 오프라인 번들 임베드
  - 스트리밍 중 미완성 `mermaid`/`chart` 블록은 `"다이어그램/차트 생성 중..."` raw placeholder로 깜빡임을 방지하고, 턴 완료 후 정식 SVG/Canvas 및 `코드`/`렌더` 전환·전체 확대 모달(`VisualZoomModal`) 제공 (`MessageItem`, `HandoffDrawer` 미리보기 공통 지원)
- **확장 가능한 로컬 그라운딩 표시 스트립 (`2-A`)**:
  - `GroundingContext`(`kind: "local_fs"`, 향후 Git 워크트리·원격 그라운딩 확장 대비) 도입 및 `WorkspaceStrip`에 `LOCAL` 배지, 전체 경로 가운데 생략 표시(클릭 복사 + 풀패스 툴팁), `.git/HEAD` 읽기 전용 브랜치 힌트(`⎇ branch`), 감지된 규칙 파일 수(`RULES N`) 팝오버 표시
- **워크스페이스 로컬 규칙(`AGENTS.md` / `CLAUDE.md`) 자동 인식 (`4-A`)**:
  - 워크스페이스 스캔 시 `AGENTS.md`, `CLAUDE.md`, `.claude/CLAUDE.md`를 `os.OpenRoot`·리파스 포인트 차단·Hard Denylist 경계 내에서 합산 `24 KiB` 상한으로 감지·주입(`.claude/CLAUDE.md`만 개인 로컬 룰 활용을 위해 `.gitignore` 예외 허용)
  - 세션 첫 턴 `PinnedWorkspaceRules` 고정으로 KV 캐시 히트율 유지 및 `SettingsDrawer` `로컬 AGENTS.md / CLAUDE.md 자동 인식` 토글(기본 `true`) 추가
- **마스터 프롬프트 프로파일 CRUD 및 열린 대화 즉시 전환 (`3/5-A`)**:
  - `%LOCALAPPDATA%\CodeMentor\prompt_profiles.json`(`PromptProfileStore`) 및 기본 스타터 3종(`기본 제3자 조언자`, `보안·방어적 코드 리뷰어`, `아키텍트·구조 단순화 검토자`) 제공(`builtin_default` 삭제 보호, 본문 최대 `32 KiB`)
  - `SettingsDrawer` 내 프로파일 생성·수정·삭제·활성화 UI + `ChatControlTelemetryBar` 상단 `PROMPT` 빠른 전환 드롭다운 추가
  - 전환 시 새 세션을 열지 않고 현재 열린 대화의 다음 턴부터 즉시 새 페르소나/분석 규칙이 반영되며(`ProfileSwitched` 전환 안내 1줄 자동 삽입), 메시지 헤더에 적용된 프로파일 칩 표시
- **Composer 턴별 `Hand-off 쓰기` 토글 (`SEC-F001` Option A)**:
  - 입력창 메타 바에 턴 단위 `Hand-off 쓰기` 토글(`AllowHandoffWrite`, 기본 `false`, 전송 후 자동 리셋)을 추가해 모호한 자연어를 쓰기로 승인해야 할 때 사용자가 UI에서 명시적으로 1턴 쓰기 권한을 부여 가능
- **Layer 1 내장 하네스 도구·렌더러 인지 프롬프트**:
  - `BuildLayeredSystemPrompt` 불변 1계층에 `[사용 가능 도구 및 경계]`(`list_dir`, `read_file`, `search_text` 상한 및 첨부/Hand-off 격리)와 `[지원 출력 포맷 및 내장 오프라인 렌더러]`(`KaTeX`, `Mermaid strict`, `Chart.js 순수 JSON` 규격)를 명시해 모든 모델이 UI 기능과 문법 제약을 정확히 인지하도록 개선

### Changed
- **시스템 프롬프트 4계층 구조(`BuildLayeredSystemPrompt`) 및 우선순위 고정**:
  - `① Core Safety/Tool/Renderer Harness` → `② PinnedProjectMap` → `③ PinnedWorkspaceRules` → `④ Active Master Prompt Profile` 순서로 조립해 **Core 보안 > 사용자 마스터 프롬프트 > 로컬 `AGENTS.md`/`CLAUDE.md`** 신뢰 우선순위를 보장하면서 프로파일 전환 시 앞단 KV 캐시 프리픽스를 보존
- Wails v3 바인딩 확장 (`5`개 서비스, `38`개 메서드, `8`개 Enum, `43`개 모델, `10`개 이벤트) 및 패키지/Windows `VersionInfo`를 `0.3.0`으로 업데이트
- 구버전 `config.json` 마이그레이션 시 `AutoLoadWorkspaceRules: true`, `ActivePromptProfileID: "builtin_default"` 안전 기본값 자동 보정

### Security
- `.git/HEAD` 읽기 전용 브랜치 힌트는 `os.Root.Lstat` + 리파스/심볼릭 포인트 차단 + `256B` 상한으로만 추출하며, `.git/` 디렉터리 전체는 여전히 인덱싱·`read_file`·`search_text`·첨부 경로에서 영구 차단
- `AGENTS.md` / `CLAUDE.md` 내 악의적 Hand-off 유도 문구가 있어도 `SEC-F001`(`AllowHandoffWrite || PromptRequestsHandoffWrite`) 쓰기 권한 승인에 절대 영향을 주지 않음을 테스트로 검증

### Fixed
- **제2차 감사 시정 (`docs/audit/remediation_2.md`)**:
  - `SEC-F001`: `PromptRequestsHandoffWrite`에서 코드/인용 제거, 부정문 및 한국어·영어 메타 설명 표현 차단으로 설명 요청 오승인 제거
  - `DBG-F003` · `DBG-F005` · `XPF-F002`: Gemini Files `PROCESSING` 취소 시 `RemoteFileRef` 보존(`ACTIVE`만 모델 전달), 부분 스트림 오류+저장 실패 복합 시 `ERR_SESSION_SAVE_FAILED` 분리 및 화면 부분 응답·복사 보존, `DeleteSession` 설정/세션 읽기 오류 시 Fail-Closed 보존
  - `DBG-F006` · `DBG-F007` · `DBG-F008`: `<pre class="md-visual-source">` 원문 복원으로 DOMPurify `-->` 손실 차단, Mermaid `htmlLabels: false`·`finally` 스크래치 SVG 정리, DOMPurify `svg` 프로필+명시적 차단 목록으로 KaTeX 근호/악센트 `<svg><path>` 보존, `npm test`(`jsdom`+`DOMPurify`) 로컬·CI 게이트 추가
  - `IMP-F005` · `IMP-F006` · `IMP-F007` · `IMP-F004`: `ChatService.EstimateTurnBudget` 단일 예산 일치(`480` 고정 상수 제거), `ChatSession.PinnedWorkspaceRulesCaptured`로 빈 초기 규칙 세션 고정, UTF-8 불완전 말단/24 KiB 문자 경계 절단(`TrimTrailingPartialUTF8`·`truncateUTF8Bytes`), `audit_roadmap.md` 및 `spec.md` 계약 정렬

- **제3차 감사 시정 (`docs/audit/remediation_3.md`)**:
  - `SEC-F001`: `PromptRequestsHandoffWrite`를 절 단위 대상-행위 결합 판별로 개편해 읽기+채팅 요약(`채팅에 세 줄로 정리`) 오승인을 차단하고 격식 작성 명령(`작성하세요` 등)을 정확히 허용
  - `IMP-F005`: `EstimateAttachments`/`EstimateSingleAttachment` 공용 로컬 파이프라인으로 `EstimateTurnBudget`, `PreviewFileMetaForModel`, `SendMessage` 간 `300`줄 텍스트 절단·Pure-Go OOXML 추출·미디어 토큰 일치(원격 업로드 `0`회)
  - `DBG-F003`: `UploadAndAwaitActiveTracked`/`OnRemoteRefUpdate` 도입으로 `file.name` 발급(`PROCESSING` 포함) 직후 상태 이벤트 송출 전 파일 단위 세션 저장 및 `ErrRemoteRefPersist` → `ERR_SESSION_SAVE_FAILED`(`Retryable: false`) 전파

- **제4차 감사 시정 (`docs/audit/remediation_4.md`)**:
  - `SEC-F001` (Option A): `PromptRequestsHandoffWrite`를 절 시작 앵커 기반 Fail-Closed 긍정 Allow-List로 개편해 과거 사실 조회(`"Did we create a handoff document yesterday?"`, `"어제 인계 문서를 작성했나요?"`)와 파일명 내 `.` 분할 오탐을 차단하고 `Composer` 턴별 `Hand-off 쓰기` 토글 추가
  - `IMP-F005`: `Workspace.InspectAttachment`로 미리보기·예산·전송 모두 `os.Root` 기반 live 크기·매직 바이트 검사(`2MB` 교체 PDF 즉시 반영), `BudgetCheckResult.AttachmentError`로 미지원 모델 전환 시 전송 버튼 차단 및 첨부 제거/지원 모델 재선택 시 복구, `SendMessage` 사전 검증으로 실패 턴 단독 사용자 메시지 저장 방지
  - `DBG-F009`: `RemoteFileRef.ContentSHA256` 도입으로 Gemini Files API 재사용 시 동일 경로·동일 크기라도 수정된 미디어 또는 레거시 무해시 참조를 안전하게 재업로드하고 이전 원격 파일 정리 가능성 유지
  - 릴리스 워크플로(`.github/workflows/release.yml`)에도 `npm test`(`jsdom`+`DOMPurify`) 게이트 동기화

## [0.2.0] - 2026-11-28

### Added
- **동적 추론 수준(`ReasoningLevel`) 설정 및 대화 중 전환**:
  - `SettingsDrawer`에서 모델별 `supportsReasoning` 스펙 표시/보정 및 기본 추론 수준(`default`, `off`, `minimal`, `low`, `medium`, `high`, `xhigh`) 저장 지원 (`SaveActiveModel` 시그니처 확장)
  - `ChatControlTelemetryBar`에서 현재 활성 키/제공자의 캐시된 모델 및 추론 수준을 대화 중 턴 단위로 즉시 변경 가능
  - HTTP 400 추론 파라미터 거부 시 `thinkingLevel` → `thinkingBudget` → `none` 자동 학습 및 `modelProfiles.reasoningParamMode` 영속화
- **실시간 토큰·컨텍스트·캐시 히트율 텔레메트리**:
  - 세션 첫 턴 `PinnedProjectMap` 고정(Prefix Pinning) 및 Anthropic `cache_control: ephemeral` 3-point 브레이크포인트 적용으로 KV 캐시 재사용성 강화
  - 3종 제공자 응답의 `cachedReadTokens`, `cacheWriteTokens`, `thoughtTokens`, `contextTokens` 집계 및 상단 `ChatControlTelemetryBar` 상세 팝오버·메시지 하단 표시
- **접힘식 추론 요약 (`▸ THINKING`)**:
  - 스트리밍 이벤트 `codementor:chat:thought_delta` 추가 및 메시지 내 본문과 분리된 기본 접힘 아코디언 렌더링
- **대화 중 자동 Hand-off 저장 (`Option A`)**:
  - 통합 조언자 루프 내 샌드박스 도구(`create_handoff_doc`, `update_handoff_doc`)를 통해 `<workspace>/_codementor_handoff/`에 `O_CREATE | O_EXCL` 및 SHA-256 소유권 검증으로 즉시 생성·갱신
  - `codementor:chat:handoff_action` 이벤트, 메시지 내 `HAND-OFF SAVED / UPDATED` 카드(원클릭 열기), `HandoffDrawer` 내 소유 문서 삭제(`DeleteHandoffDoc`) 추가
- **전용 대화 세션 관리 (`SessionsDrawer`)**:
  - `HeaderBar` `Sessions` 버튼 + 드로어 신설: 제목·모델 검색, 새 대화 생성, 인라인 제목 변경(`RenameSession`), 삭제(`DeleteSession` 시 원격 Gemini 업로드 파일 정리 옵션 반영), 세션별 누적 토큰·캐시 히트율 표시, 전체 대화 Markdown 복사
- **감사 시정 추가 기능 (`remediation_1.md`)**:
  - `WorkspaceService.RescanWorkspace` (디스크 추가·삭제 즉시 반영) 및 `WorkspaceService.PreviewFileMetaForModel` (턴별 모델/오버라이드 기준 첨부 미리보기)
  - `HandoffService.ForceDeleteHandoffDoc` (외부 수정 충돌 감지 후 사용자 명시 확인 시 강제 삭제)

### Changed
- 상단 4종 모드 탭(`ModeSegmentedBar`: `Review`/`Design`/`Evaluate`/`Hand-off`) 제거 및 통합 제3자 조언자 프롬프트로 일원화
- `MessageFeed` 상단 `HISTORY` 6개 칩 스트립 제거(세션 관리를 `SessionsDrawer`로 이관)
- Wails v3 바인딩 확장 (`5`개 서비스, `33`개 메서드, `7`개 Enum, `39`개 모델, `10`개 이벤트) 및 Windows `VersionInfo`(`build/config.yml`, `build/windows/info.json`, `frontend/package.json`)를 `0.2.0`으로 정렬
- 세션 삭제 원격 정리 계약을 `SettingsDrawer` `AutoDeleteRemoteOnSessionClose` 체크박스와 일치시키고, 원격 삭제 실패 시 세션을 보존해 `failed` 상태·`deleteError` 재시도 가능화 (`XPF-F002`)
- WebView API 키 입력의 단방향(저장 후 DOM 즉시 소거, 저장 키 재조회 불허) 및 Go 1.27 `ZeroBytes`/`LocalFree` 메모리 소거 계약 명문화 (`XPF-F001`)

### Security
- **HTTPS 후속 전송 및 오리진 기반 자격증명 경계 강화 (`SEC-F002`)**: `ValidateFollowUpTransferURL`, `SameOrigin`, `CheckSafeRedirect`를 통해 `https→http` 리다이렉트 및 평문 `X-Goog-Upload-URL`을 사전 거부하고 교차 오리진 시 `Authorization`/`x-api-key`/`x-goog-api-key` 헤더 제거
- **Hand-off `os.Root` 격리 및 삭제 정체성 검증 (`SEC-F003`)**: `_codementor_handoff/` 파일 생성·읽기·수정·삭제를 `os.OpenRoot` 핸들·Windows 리파스 포인트 차단·SHA-256 일치 검증에 결속
- **워크스페이스 내부 정션·ADS 비밀 우회 차단 (`SEC-F004`)**: `NormalizeRelPath` + `openSafeRegularFile`로 Windows ADS(`:`), 말단 `.`/공백, 세그먼트 리파스 포인트, `EvalSymlinks` 정식 경로 기반 Hard Denylist/`.gitignore` 재검사를 인덱싱·읽기·검색·첨부 전 경로에 통합 적용
- **Hand-off 쓰기 도구 이중 승인 게이트 (`SEC-F001`)**: 신뢰된 사용자 입력 기반 `AllowHandoffWrite || PromptRequestsHandoffWrite` 판정으로 미승인 턴에서 쓰기 도구 정의를 생략하고 실행 단계에서도 `ERR_HANDOFF_WRITE_NOT_AUTHORIZED` 차단

### Fixed
- **`SettingsDrawer` 모델 선택 되돌림 버그 수정**: 모델 드롭다운 변경 시 `$effect`가 `selectedModelID`/`selectedSpec`을 반응형으로 추적해 저장된 활성 모델 또는 첫 번째 모델로 즉시 되돌아가던 결함을 드로어 열림 경계(`open` false→true) + `untrack()` 초기화로 해결
- **컨텍스트 예산 이중 계산·모델별 첨부 불일치·새로고침 정적 인덱스 수정 (`IMP-F001..F003`)**: `loop.go`의 `projectMapToks` 중복 합산 제거, `App.svelte` 예산 식 정렬, `PreviewFileMetaForModel` 턴별 모델 연동, `RescanWorkspace` 연결
- **중단/오류/저장실패 유실 및 Markdown 무한루프 수정 (`DBG-F001..F005`)**: 취소·오류 시 누적 스트림 응답/사고 및 완료된 Gemini 원격 참조(`persistRemoteRefs`) 보존, SSE `error`/비정상 EOF(`ErrUnexpectedStreamEOF`) 처리, 최종 세션 저장 실패 시 `EventChatDone` 억제 및 `ERR_SESSION_SAVE_FAILED` 발행, `markdown.ts` 코드 펜스/문단 소비 가드 추가

## [0.1.0] - 2026-11-28

### Added
- **Phase 1 — 코어 & 보안 백본**:
  - Wails v3.1.0(`wails3`) 기반 Windows 프로젝트 스캐폴딩(`main.go`, `go.mod`, `Taskfile.yml`, `build/`)
  - `internal/session`: `%LOCALAPPDATA%\CodeMentor\` 경로 관리, 원자적 파일 쓰기, `DefaultConfig()`(Zero-Hardcoding), 세션 CRUD
  - `internal/secret`: Windows DPAPI(`CryptProtectData` Current User + `HKCU\Software\CodeMentor\InstallSalt` 결합 Entropy), `WithDecryptedKey` JIT 복호화 + `ZeroBytes`, `SecretRedactor`
  - `internal/workspace`: `os.OpenRoot` Read-Only 탐색, Hard Denylist, `.gitignore` 파서, 매직바이트 분류, 토큰 추정, 300라인/64 KiB 읽기 상한
  - `internal/handoff`: `_codementor_handoff/` 지연 생성, `os.O_CREATE|os.O_EXCL` 신규 생성, `handoff_registry.json` 소유권 및 SHA-256 충돌 검증
- **Phase 2–4 — 동적 모델 카탈로그, 멀티모달, 조언자 엔진 & 스위스 UI**:
  - `internal/llm/catalog`: Gemini(`/v1beta/models`), Anthropic(`/v1/models`), OpenAI 호환(`/v1/models`) 실시간 동적 조회 및 `ModelUserOverride` 병합
  - `internal/llm/multimodal`: 4-Tier 수집 파이프라인, Pure-Go `.docx`/`.xlsx` 추출기(Zip-Bomb `50 MiB`/`500`엔트리 방어), Gemini Files API Resumable Upload & `ACTIVE` 폴링
  - `internal/llm/providers`: Gemini, Anthropic, OpenAI 호환 SSE 스트리밍 및 Tool Calling 어댑터
  - `internal/advisor`: 4종 모드(`review`, `design`, `evaluate`, `handoff`) 및 Read-Only Tool(`list_dir`, `read_file`, `search_text`) 최대 8회 루프, Gemini Native OOXML HTTP 400 자동 폴백
  - `internal/app` & `frontend/src/`: 5개 Wails v3 서비스 + 8개 타입 안전 이벤트, `420 × 680` 기업형 스위스 Svelte 5 UI(`HeaderBar`, `WorkspaceStrip`, `ModeSegmentedBar`, `MessageFeed`, `Composer`, `FilesDrawer`, `HandoffDrawer`, `SettingsDrawer`) 및 단일 실행 파일 `bin/CodeMentor.exe` 빌드 완료

## [0.1.0-spec] - 2026-11-28

### Added
- Document-first 초기 설계 및 구현 명세 기준선 수립:
  - [spec.md](spec.md): 마스터 명세 (Wails v3 + Go 1.27 + Windows DPAPI + `os.OpenRoot` Read-Only + `_codementor_handoff/` `O_EXCL` 정책 + Zero-Hardcoding 동적 모델 카탈로그 + 4-Tier Gemini 멀티모달 파이프라인)
  - [designs.md](designs.md): `420 × 680` 카카오톡형 컴팩트 창 및 차분한 기업형 스위스 디자인 토큰·드로어 UX 명세
  - [DESIGN_DECISIONS.md](DESIGN_DECISIONS.md): 8건의 아키텍처 및 보안 결정 기록(`ADR-001` ~ `ADR-008`)
  - [IMPLEMENTATION_SUMMARY.md](IMPLEMENTATION_SUMMARY.md): 패키지 구조, 알고리즘 노트, 구현 순서
  - [BUILD_GUIDE.md](BUILD_GUIDE.md): Wails v3 Windows 빌드 가이드 및 안전 Brownfield 스캐폴딩 절차
  - [audit_roadmap.md](audit_roadmap.md): 4단계 구현 및 감사 게이트 로드맵
  - [README.md](README.md): 프로젝트 개요 및 문서 내비게이션
