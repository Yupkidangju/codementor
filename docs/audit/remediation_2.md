# CodeMentor 제2차 감사 시정 및 재감사 보고서 (`v0.3.0`)

**종합 시정 상태:** `audit_report_2.md`의 재개 4건(`SEC-F001`, `DBG-F003`, `DBG-F005`, `XPF-F002`), 신규 발견 6건(`DBG-F006`~`008`, `IMP-F005`~`007`), 잔여 문서 불일치 1건(`IMP-F004`) 등 **총 11건을 코드·명세·회귀 테스트·DOM/WebView2 검증으로 시정 완료**했다. 1차 반례 5개와 2차 반례 6개(총 11개 프로브)는 기존 증빙 패치를 수정 없이 격리 사본에 적용한 실행에서 `-race` 기준 **11/11 PASS**를 달성했고, 별도 격리 WebView2 호스트 DOM 재감사에서도 Mermaid·KaTeX·사전 예산·부분 저장 실패 보존이 정상 통과했다.

> 작성 일시: `2026-11-29 KST` · 대상 경로: `D:\go\CodeMentor` · 제품 버전: `0.3.0`  
> 최종 빌드 바이너리: `bin\CodeMentor.exe` (`20,830,208` bytes, SHA-256 `67D409B48DBA68300B1AC6F10E75B223407354EF9D302DF5F81B70BA3CA22014`)  
> 미실행·수동 게이트(`RISK-01`~`04`, 실 유료 API, Windows `arm64` 실기, 특권 `os.Symlink`, `SEC-F003` 동시 교체 TOCTOU, 배포 EXE 직접 E2E)는 §4에 구분 표기함. Git 커밋·푸시는 수행하지 않음.

---

## 1. 명세·코드 대조 및 발견별 시정 요약

| ID | 구분·심각도 | 감사 지적 요지 (`audit_report_2.md`) | 시정 후 명세·코드 조치 | 검증 결과 |
| --- | --- | --- | --- | --- |
| `SEC-F001` | 재개 · Major | `modes.go`가 주제 명사와 동사 부분 문자열만 결합 검사해 설명 요청까지 Hand-off 쓰기로 오승인 | `PromptRequestsHandoffWrite`에 코드블록·인용 제거, 한국어 메타 설명 명사(규칙·형식·방법·설명 등)·부정문 배제 및 명령/요청 어미 판별, 영문 설명 메타 패턴 차단 적용 (`spec.md` §9.3, `internal/advisor/modes.go`) | 영구 단위 테스트 + 2차 반례 `TestAudit2NeutralIntent` PASS |
| `DBG-F003` | 재개 · Major | Gemini Files API 업로드 후 `PROCESSING` 상태에서 취소/폴링 오류 시 `RemoteFileRef` 유실 | 서버가 `file.name`을 발급한 즉시 `processing` 상태 `RemoteFileRef` 추적·반환하고 오류/취소 시에도 보존(`PrepareAttachments`가 비활성 참조는 채팅 파트에서 제외, 정리/만료 추적으로만 전달) (`internal/llm/multimodal/{gemini_files.go,router.go}`) | `multimodal` `-race` 테스트 + `TestAudit2CancelWhileProcessing` & `TestAuditRemoteRefOnTurnError` PASS |
| `DBG-F005` | 재개 · Major | 부분 델타 수신 후 스트림 오류와 세션 저장 실패가 겹치면 `ERR_CHAT_RUN`(`Retryable: true`)만 반환해 화면 부분 응답 소실 | `internal/app/chat_service.go`가 부분 응답 + 저장 실패 복합 상황에서 `ERR_SESSION_SAVE_FAILED`(`Retryable: false`) 송출; `App.svelte`·`MessageFeed.svelte`가 `status: 'error'` 비스트리밍 상태로 전환해 본문·오류 노트·복사 버튼 보존 (`spec.md` §11.3, §12.3) | `app` `-race` 테스트 + `TestAudit2PartialStreamAndSaveFailure` + WebView2 `saveFailAudit` PASS |
| `XPF-F002` | 재개 · Major | `DeleteSession`이 `config.json` 또는 기존 세션 JSON 읽기 실패 시 원격 정리 정책을 건너뛰고 로컬 세션 삭제 | `config.json` 읽기 실패 또는 비-`os.ErrNotExist` 세션 읽기 실패 시 즉시 오류 반환(Fail-Closed), 로컬 세션 및 미정리 참조 보존 (`spec.md` §11.3, `internal/app/chat_service.go`) | `app` `-race` 테스트 + `TestAudit2DeleteWhenPreferencesUnreadable` PASS |
| `DBG-F006` | 신규 · Major | DOMPurify가 `data-visual-code`/`data-copy-code`의 `-->`를 제거해 Mermaid 렌더링·코드 보기·복사 손실, `<foreignObject>` 정화로 라벨 소실, 실패 시 `body` 잔여 SVG 누적 | 원문을 속성이 아닌 `<pre class="md-visual-source md-visual-raw"><code>` 텍스트 노드로 이동(`readVisualSource`/`readCopySource`); Mermaid `htmlLabels: false`, `flowchart.htmlLabels: false`, `suppressErrorRendering: true` 및 `finally` 스크래치 노드 정리 (`frontend/src/lib/{markdown.ts,richRender.ts}`) | `npm test`(`jsdom`) + WebView2 채팅·확대·Hand-off 미리보기 (`A[Start] --> B[Finish]` 라벨/간선/복사, 잔여 SVG `0`) PASS |
| `DBG-F007` | 신규 · Major | DOMPurify SVG 프로필 부재로 KaTeX `.katex-html` 내 근호·악센트 `<svg><path>` 도형 소실(`.katex-mathml`만 남아 누락 은폐) | DOMPurify에 `USE_PROFILES: { html: true, mathMl: true, svg: true }`와 명시적 `FORBID_TAGS`/`FORBID_ATTR` 허용/차단 정책 적용 (`frontend/src/lib/markdown.ts`, `spec.md` §12.3) | `npm test` + WebView2 (`.katex-html svg path` 채팅 `4`·미리보기 `2`, `msqrt` `1`, XSS `0`) PASS |
| `IMP-F005` | 신규 · Major | 프론트엔드 전송 전 예산(`App.svelte` 고정 상수 `480`)에 활성 프로파일·백엔드 규칙이 빠졌고 차단 임계치가 불일치 | 단일 `advisor.AssembleAndEvaluateBudget` 기반 `ChatService.EstimateTurnBudget` 신설(5서비스·38메서드) 및 `App.svelte` `serverBudget` 연동 (`spec.md` §10.1·§11.3) | `app` `-race` 테스트 + WebView2 (`12KB` 프로파일 `4,556 / 2,304` 차단, 전송 비활성, 요청 `0`건; 전환 시 `1,139 / 2,304` 복구) PASS |
| `IMP-F006` | 신규 · Major | 빈 초기 규칙(`""`)과 미캡처를 구분하지 않아 이후 추가·재스캔된 `AGENTS.md`가 기존 세션에 유입 | `ChatSession.PinnedWorkspaceRulesCaptured` 도입으로 규칙 `0`개 세션도 최초 턴 스냅샷 완료 표기 후 세션 범위 고정 유지 (`spec.md` §10.4·§11.2, `session_store.go`, `advisor/loop.go`, `chat_service.go`) | `advisor`/`app` `-race` 테스트 + `TestAudit2EmptyRulesPin` PASS |
| `IMP-F007` | 신규 · Major | `IsLikelyText`가 8 KiB 표본 길이와 전체 길이를 혼용(`len(head)-len(sample) >= 4`)해 27 KB 한글 UTF-8 규칙을 거부, `grounding.go`가 24 KiB 바이트 경계 절단으로 잘못된 UTF-8 생성 | `TrimTrailingPartialUTF8` 공용 헬퍼 도입으로 표본·규칙 끝부분 불완전 멀티바이트 구분 및 `truncateUTF8Bytes` 문자 경계 절단 적용 (`internal/workspace/{filter.go,grounding.go}`) | `workspace` `-race` 테스트 + `TestAudit2RulesUTF8` (`27,001B`·`35,192B` 각 1파일, 유효 UTF-8 `true`) PASS |
| `DBG-F008` | 신규 · Minor | `IMPLEMENTATION_SUMMARY.md`에 적힌 `test_markdown.mjs` 미존재 및 `jsdom`+DOMPurify 재현·CI 게이트 부재 | `frontend/scripts/test-markdown.mjs` (`jsdom` + 활성 `DOMPurify` + `enhanceRichMarkdown`), `frontend/package.json` `"test"` 스크립트, `build.ps1`·`.github/workflows/ci.yml` 게이트 추가 | `npm test` 로컬·빌드 스크립트 연동 PASS (`24.77ms for tricky fences`) |
| `IMP-F004` | 잔여 문서 · Minor | `audit_roadmap.md` 메서드 수(`33`)가 현행 바인딩과 불일치 | `audit_roadmap.md` 버전(`0.3.0`)·메서드(`38`) 및 `spec.md`(§§9.3·10.1·10.3·10.4·11.2·11.3·12.3) 현행 코드·바인딩과 동기화 | 문서 대조 및 `wails3 generate bindings`(`38 Methods`) 일치 확인 |

---

## 2. 세부 수정 내역

### 2.1 보안 경계·원격 파일·영속성 복원 (`SEC-F001`, `DBG-F003`, `DBG-F005`, `XPF-F002`)

1. **`SEC-F001` (`internal/advisor/modes.go` — `PromptRequestsHandoffWrite`)**
   - 기존에는 핸드오프/문서 주제 키워드와 동사가 문장 어디서나 공존하면 즉시 `true`를 반환했다.
   - 수정 후 백틱 코드 펜스·인라인 코드·큰따옴표·작은따옴표/겹낫표 등 인용 구간(`reQuotedFence`, `reQuotedInline`, `reDoubleQuoted`, `reSingleQuoted`)을 먼저 제거하고, 부정 표지(`하지 마`, `작성하지`, `don't write` 등)와 설명·질문 메타 표현(한국어 `규칙`, `형식`, `방법`, `정책`, `설명`, `안내` 등 및 영문 `explain/describe/how/rules/...` 메타 절)을 분리한 뒤 실제 파일 작성·저장·생성·갱신 요청만 승인한다.
   - `modes.go`의 `reSingleQuoted` 이스케이프 오류(`\‘` -> `‘`)를 교정해 Go 정규식 초기화(`advisor`, `app`) 이상 없음을 확인했다.

2. **`DBG-F003` (`internal/llm/multimodal/{gemini_files.go,router.go}`)**
   - `startResumableSession` 및 `uploadFinalize` 직후 서버가 `remoteName`을 발급한 순간 `state: RemoteStateProcessing` 참조를 추적하도록 변경했고, `UploadAndAwaitActive`가 `PROCESSING -> ACTIVE` 폴링 중 컨텍스트 취소·타임아웃·오류로 실패해도 발급된 `RemoteFileRef`(`processing` 또는 `failed`)를 함께 반환한다.
   - `PrepareAttachments`는 업로드 실패/취소 시에도 반환된 참조를 `Result.NewRemoteRefs`에 축적해 호출자가 세션에 저장·정리할 수 있게 하며, 실제 `PartFileURI` 모델 전달은 엄격히 `RemoteStateActive`일 때만 허용한다.

3. **`DBG-F005` (`internal/app/chat_service.go`, `frontend/src/App.svelte`, `frontend/src/components/MessageFeed.svelte`)**
   - `RunChatTurn`에서 부분 응답 델타가 생성된 상태에서 스트림이 중단되고, 이어진 `appendAssistantAndSave`마저 실패하면 `chat:error`를 `Code: "ERR_SESSION_SAVE_FAILED"`, `Retryable: false`로 송출한다.
   - `App.svelte`는 `ERR_SESSION_SAVE_FAILED` 수신 시 `streamingMessage`를 초기화하거나 `refreshSessionAndList`로 덮어쓰지 않고 `status: 'error'` 및 `errorMessage`를 부여해 보존하며, `MessageFeed.svelte`는 `isStreaming={streamingMessage.status !== 'error' && isBusy}` 조건으로 완료·오류 메시지를 전환해 `복사` 버튼과 `.msg-error-note`를 즉시 노출한다.

4. **`XPF-F002` (`internal/app/chat_service.go` — `DeleteSession`)**
   - 세션 삭제 시 `ConfigStore.LoadConfig()`가 실패하거나, 기존 세션 로드 중 `os.ErrNotExist` 이외의 읽기·파싱 오류가 발생하면 즉시 오류를 반환해 로컬 세션 파일과 원격 정리 대기 참조가 유실되지 않도록 Fail-Closed 경계를 적용했다.

### 2.2 리치 Markdown 렌더링·정화·테스트 재현 (`DBG-F006`, `DBG-F007`, `DBG-F008`)

1. **`DBG-F006` (`frontend/src/lib/{markdown.ts,richRender.ts}`)**
   - DOMPurify가 속성 내 HTML 주석 종료 토큰(`-->`)을 검출해 `data-visual-code`와 `data-copy-code`를 제거하던 문제를 해결하기 위해 원문 전달 경로를 `<pre class="md-visual-source md-visual-raw"><code>` 텍스트 노드로 일원화하고 `readVisualSource`·`readCopySource`·`button[data-copy-action="code"]`로 읽는다.
   - Mermaid 초기화에서 `securityLevel: 'strict'`, `htmlLabels: false`, `flowchart: { htmlLabels: false }`, `suppressErrorRendering: true`를 설정해 `<foreignObject>` 의존을 제거하고, `finally` 블록에서 `removeMermaidScratchNodes(renderId, container)`와 라이프사이클 `destroyed` 가드를 수행해 실패한 다이어그램이 `document.body`에 SVG를 남기지 않도록 했다.

2. **`DBG-F007` (`frontend/src/lib/markdown.ts`)**
   - KaTeX의 `output: 'htmlAndMathml'`이 `.katex-html`에 생성하는 가변 근호·악센트 `<svg><path>` 도형이 제거되지 않도록 DOMPurify 정화 설정을 `USE_PROFILES: { html: true, mathMl: true, svg: true }`로 확장하고, `FORBID_TAGS` (`script`, `style`, `iframe`, `object`, `embed`, `foreignObject`, `animate*`, `set` 등) 및 `FORBID_ATTR` (`on*`, `srcdoc` 등) 방어 목록을 명시했다.

3. **`DBG-F008` (`frontend/scripts/test-markdown.mjs`, `frontend/package.json`, `build.ps1`, `.github/workflows/ci.yml`)**
   - `jsdom`을 `frontend` `devDependencies`로 추가하고 `npm test`(`node --experimental-strip-types ./scripts/test-markdown.mjs`)에서 실제 `window`/`document` 전역을 장착한 뒤 활성 `DOMPurify`·`highlight.js`·`KaTeX`·`Mermaid` 블록·복사·XSS 차단 회귀를 검증하도록 `build.ps1`과 CI 워크플로에 통합했다.

### 2.3 예산 단일 진실 원천·규칙 스냅샷·UTF-8 경계·문서 정합 (`IMP-F005`, `IMP-F006`, `IMP-F007`, `IMP-F004`)

1. **`IMP-F005` (`internal/advisor/loop.go`, `internal/app/chat_service.go`, `frontend/src/App.svelte`)**
   - 백엔드의 시스템 프롬프트·활성 프로파일·고정 프로젝트 맵·고정 규칙·대화 이력·첨부 합산 로직을 `advisor.AssembleAndEvaluateBudget` 및 `PromptAssembly` 구조체로 단일화했다.
   - `ChatService.EstimateTurnBudget(EstimateTurnBudgetRequest)` Wails RPC를 신설해 UI(`App.svelte` `serverBudget` `$effect`)가 실제 전송과 동일한 백엔드 예산(`usableInputBudget`, `totalProjectedTokens`, 차단 임계)을 표시·제어한다.

2. **`IMP-F006` (`internal/session/session_store.go`, `internal/advisor/loop.go`, `internal/app/chat_service.go`)**
   - `ChatSession`에 `PinnedWorkspaceRulesCaptured bool` (`json:"pinnedWorkspaceRulesCaptured,omitempty"`) 필드를 추가했다.
   - 첫 턴에서 워크스페이스에 규칙 파일이 없어도(`""`) 캡처 완료 플래그를 세션에 저장해 이후 동일 세션에서 새로 생긴 `AGENTS.md`/`CLAUDE.md`가 중간 주입되지 않게 고정했다.

3. **`IMP-F007` (`internal/workspace/{filter.go,grounding.go}`)**
   - `TrimTrailingPartialUTF8`를 추가해 8 KiB 표본 말단의 불완전 UTF-8 선행 바이트(최대 3바이트)만 잘라 검증하고 기존 `len(head)-len(sample) >= 4` 오류 조건을 제거했다.
   - `grounding.go`의 24 KiB 규칙 합산 상한 절단도 `truncateUTF8Bytes`로 UTF-8 룬 경계까지만 유지하도록 수정했다.

4. **`IMP-F004` (`audit_roadmap.md`, `spec.md`)**
   - `audit_roadmap.md` 버전을 `0.3.0`, 공개 메서드 수를 `38`개로 현행화했고, `spec.md`(§§9.3, 10.1, 10.3, 10.4, 11.2, 11.3, 12.3)에 `PromptRequestsHandoffWrite`, `EstimateTurnBudget`, `PinnedWorkspaceRulesCaptured`, Fail-Closed `DeleteSession`, `ERR_SESSION_SAVE_FAILED`, SVG+MathML+HTML DOMPurify 계약을 반영했다.

---

## 3. 재감사 실행 기록 및 관측 결과

> [!NOTE]
> 아래 수치는 모두 마지막 코드 수정(`internal/advisor/modes.go:16`) 이후 실제 실행한 명령과 격리 WebView2 CDP 계측에서 직접 관측한 값이다.

### 3.1 본 저장소 전체 빌드·테스트 검증 (`.\build.ps1 -Race`)

- **실행 환경:** `go version go1.27.1 windows/amd64`, `node v24.22.1`, `wails3 v3.1.0`, `C:\LocalDev\tools\mingw64\bin` (`WinLibs GCC UCRT`), `Version metadata: 0.3.0`
- **종료 코드:** `0` (`Elapsed: 43.90s`)

| 검증 단계 | 실행 결과 |
| --- | --- |
| `npm run check` | `svelte-check found 0 errors and 0 warnings` (종료 코드 `0`) |
| `npm test` (`frontend/scripts/test-markdown.mjs`) | `markdown.ts + DOMPurify(jsdom) verification PASS (24.77ms for tricky fences)` — `highlight.js` 코드 복사(`-->`), 미종료 펜스, `<script>`/`<svg onload>`/`<foreignObject>`/`javascript:` 차단, KaTeX `\sqrt{x}`·`\sqrt[3]{x^2+1}`·`\widehat{abc}` SVG+MathML 보존, Mermaid `A[Start] --> B[Finish]` 토글·복사·확대 PASS |
| `npm run build` (`vite build --mode production`) | `✓ 1792 modules transformed`, `✓ built in 2.90s` |
| `go vet ./...` | 오류 없음 (종료 코드 `0`) |
| `go test -race -count=1 ./internal/...` | **`10/10` 패키지 PASS, 데이터 경합 0건** (`advisor 3.012s`, `app 4.075s`, `handoff 1.590s`, `llm 1.871s`, `llm/catalog 1.991s`, `llm/multimodal 3.631s`, `llm/providers 2.072s`, `secret 1.653s`, `session 1.668s`, `workspace 1.808s`) |
| `wails3 generate bindings` & `wails3 build` | `Processed: 264 Packages, 5 Services, 38 Methods, 8 Enums, 43 Models, 10 Events`; `bin\CodeMentor.exe` (`20,830,208` bytes, SHA-256 `67D409B48DBA68300B1AC6F10E75B223407354EF9D302DF5F81B70BA3CA22014`, `ProductVersion 0.3.0`, `FileVersion 0.3.0`) |

### 3.2 격리 사본 1차(5개) + 2차(6개) 기능 반례 재실행 (`11/11 PASS`)

임시 디렉터리에 본 작업본을 복사해 `audit_1_functional_probes.patch`와 `audit_2_functional_probes.patch`를 무수정 순서대로 `git apply` 후 `go test -race -count=1 -v -run '^TestAudit' ./internal/advisor ./internal/app`를 실행하고 임시 디렉터리를 정리했다. (`advisor 2.687s`, `app 3.118s`, 종료 코드 `0`)

| 출처 · 프로브 함수 | 대응 ID | 실제 관측 출력 및 판정 |
| --- | --- | --- |
| 2차 · `TestAudit2NeutralIntent` | `SEC-F001` | **PASS** (`0.00s`) — 설명/비쓰기 요청 오승인 0건 |
| 2차 · `TestAudit2CancelWhileProcessing` | `DBG-F003` | **PASS** (`0.05s`) — `upload finalizations=1; stream calls=0; cleanup calls=0; returned refs=1; err=context canceled` |
| 2차 · `TestAudit2EmptyRulesPin` | `IMP-F006` | **PASS** (`0.01s`) — `first rules bytes=0; second contains later rule=false` |
| 2차 · `TestAudit2RulesUTF8` | `IMP-F007` | **PASS** (`0.02s`) — `input bytes=27001, rule files=1, result valid UTF8=true`; `input bytes=35192, rule files=1, result valid UTF8=true` |
| 2차 · `TestAudit2DeleteWhenPreferencesUnreadable` | `XPF-F002` | **PASS** (`0.06s`) — `delete success=false, session preserved=true` |
| 2차 · `TestAudit2PartialStreamAndSaveFailure` | `DBG-F005` | **PASS** (`0.10s`) — 복합 실패 시 `ERR_SESSION_SAVE_FAILED` 반환 및 부분 내용 전달 확인 |
| 1차 · `TestAuditInterruptedAfterFirstDelta` | `DBG-F001` | **PASS** (`0.00s`) — `delta chars=13; returned chars=13; cancelled=true` |
| 1차 · `TestAuditProjectMapCount` | `IMP-F001` | **PASS** (`0.01s`) — `map=1084 composed=3702 reportedArithmetic=4786 usable=3980 providerCalls=1 err=<nil>` |
| 1차 · `TestAuditRemoteRefOnTurnError` | `DBG-F003` | **PASS** (`0.02s`) — `upload finalizations=1; stream calls=1; cleanup calls=0; returned refs=1` |
| 1차 · `TestAuditRefreshAfterNewFile` | `IMP-F003` | **PASS** (`0.03s`) — `tree entries after refresh=1, search matches=1, files after reopen=1` |
| 1차 · `TestAuditServiceStreamOutcomes` | `DBG-F002` | **PASS** (`0.19s`) — `overload=false` & `overload=true` 모두 기대 결과 일치 |

### 3.3 실제 Microsoft Edge WebView2 DOM 재감사 (격리 테스트 호스트 + 루프백 CDP)

동일한 프로덕션 `frontend/dist`와 Go 백엔드 서비스를 포함하는 임시 복사본에 시험 전용 `WindowsOptions`(`WebviewUserDataPath`, `--remote-debugging-port`)와 창 리사이즈 제어 엔드포인트만 추가해 격리된 `LOCALAPPDATA`·합성 워크스페이스·루프백 OpenAI 호환 서버 환경에서 실 WebView2 DOM을 검증한 뒤 임시 프로세스·디렉터리를 정리했다.

| 검증 영역 | `audit_2_webview.json` (시정 전 `0.3.0`) | 시정 후 실제 WebView2 DOM 관측값 |
| --- | --- | --- |
| **채팅 Mermaid (`A[Start] --> B[Finish]`)** (`DBG-F006`) | `svg: false`, 구문 오류, 속성 `null`, 복사 `null` | `mermaidSvgCount: 1`, `mermaidError: null`, 라벨 `"Start"`·`"Finish"` 포함, `mermaidPaths: 8`, 코드 토글(`mermaidToggledSourceVisible: true`, `-->` 포함)·복사(`mermaidCopiedHasArrow: true`) 정상 |
| **확대 모달(`VisualZoomModal`)** (`DBG-F006`) | Mermaid 빈 소스 구문 오류 | `zoomStageSvgCount: 1`, `"Start"`·`"Finish"` 라벨 존재, `zoomErrorCount: 0`, 소스 토글 `-->` 포함; Chart.js `zoomChartCanvas: 1` |
| **오류 Mermaid 잔여 SVG & `RULES`** (`DBG-F006`) | `orphanSvg: 2` | `.md-visual-error` 표시 및 **`orphanSvgs: 0`**; `RULES` 팝오버 `AGENTS.md` 표시(`rulesVisible: true`) |
| **Hand-off 미리보기** (`DBG-F006`·`007`) | 화살표 블록 `svg: 0`, 단일 노드 라벨 빈 문자열, `sqrtSvg: [0]` | 단일 노드 `singleNodeSvg: 1`(`"Start"`), 화살표 `arrowSvg: 1`(`"Start"`·`"Finish"`, `arrowError: null`), `orphanSvgsAfterPreview: 0`, `previewKatexHtmlSvgPaths: 2`, `previewKatexMathmlMsqrt: 1` |
| **KaTeX 근호·구문 강조·XSS 방어** (`DBG-F007`) | 채팅 `.katex-html` 근호 SVG 손실 | `katexHtmlSvgPaths: 4`, `katexMathmlMsqrt: 1`, Go `hljs` 스팬 `9`개 + `// A --> B` 복사 일치, `xssGlobal: null`, `dangerousNodesInBody: 0` |
| **전송 전 예산 일치** (`IMP-F005`) | 12 KB 프로파일에서 `484 / 2,304` 표시, 전송 활성화 | `long_profile` 선택 시 **`4,556 / 2,304` 표시 + 경고 배너 + 전송 버튼 비활성(`sendDisabled: true`) + 차단 중 제공자 요청 `0`건**; `builtin_default` 복귀 시 `1,139 / 2,304` & `sendDisabled: false` |
| **부분 스트림 + 저장 실패 UI 보존** (`DBG-F005`) | 재조회로 부분 답변 소실 | `.msg-error-note` + `.error-banner`에 `부분 답변 저장 실패 — 화면의 응답을 복사해 보존하세요` 표시, `.stream-cursor` 미노출(`false`), `"Partial streamed content"` 유지(`true`), `복사` 버튼 활성(`true`) |
| **창 크기 `420×680` & `360×540` 오버플로** | `344×501`에서 `windowOverflow: false` | `420×680`(뷰포트 `404×641`, `docWidth: 404`, `overflow420: false`) 및 `360×540`(뷰포트 `344×501`, `docWidth: 344`, `windowOverflow: false`, `overflowControls: []`) 양쪽 가로 넘침 `0` |

### 3.4 기존 감사 문서·증빙 무결성 확인

| 파일 경로 | SHA-256 (시정 후 재확인) | 상태 |
| --- | --- | --- |
| `docs/audit/audit_report_1.md` | `0FA1BF5599C1C3C49CAA09C8D0BE396C38769E9AE525ECCB012E63C380BCDAE8` | 원형 보존 |
| `docs/audit/audit_report_2.md` | `8EED2C98691242A84013F21DC6CF2B38C4543EC4FB934DABF0C46C06174028F7` | 원형 보존 |
| `docs/audit/remediation_1.md` | `BF1B15B925F5474D3E5D53A3C54D3D4160CBDE0A842E307B4D81A27698ECF1A1` | 원형 보존 |
| `docs/audit/evidence/audit_1_functional_probes.patch` | `FE17C179DEAE9750E1709216E26CBC4371222283EECEABDD5A48A57585A919D6` | 원형 보존 |
| `docs/audit/evidence/audit_2_functional_probes.patch` | `D85F1DFC41D5DF89034E51D5028250107263B9A6FB6252F95D930E77AD249232` | 원형 보존 |
| `docs/audit/evidence/audit_2_webview.json` | `054D40E018FADCA84F4FA3EFE0762230E31EEE49C843BFD7528033584C78965B` | 원형 보존 |

---

## 4. 수용 리스크(`RISK-01`~`04`) 및 잔여 미검증 범위

다음 항목은 1차에서 수용한 설계 전제 및 현재 비특권·오프라인 감사 범위 밖 요소로 명시한다.

1. **수용 리스크(`RISK-01`~`04`):** Gemini Files API 원격 48시간 TTL, `.git/HEAD` 단순 문자열 파싱 한계, Windows 일반 사용자 메모리 덤프 영역 및 `clipboard.writeText` 호출 성격은 1차 감사 문서(`audit_report_1.md`, `remediation_1.md`)의 조건부 수용 범위를 유지한다.
2. **특권 파일 심볼릭 링크(`os.Symlink`) 및 Windows `arm64` 실기:** 비관리자/Developer Mode 비활성 호스트 제약으로 파일 `os.Symlink` 생성 테스트는 조기 반환되며(`mklink /J` 디렉터리 Junction 차단 회귀는 `-race` 테스트 통과), `windows/arm64` 실기 런타임은 미실행 상태다.
3. **`SEC-F003` 동시 대상 교체 경계(TOCTOU):** `handoff/store.go` 삭제 경로는 `os.OpenRoot` 하위 핸들 및 해시 검증 이후 이름 기반으로 삭제하므로 검사 직후 극소 시간 창 동시 교체까지 파일 핸들 단위로 잠그는 수준은 미보증이다(현재까지 실경계 이탈 관측 없음).
4. **실 유료 제공자·배포 EXE 직접 E2E:** 이번 WebView2 재감사 역시 격리된 합성 앱 상태와 루프백 HTTP 모의 서버를 사용했으며, 실제 상용 제공자(Gemini·Anthropic·OpenAI) 키 통신 및 디버그 플래그 없는 배포 `bin\CodeMentor.exe`의 전체 수동 시각/키보드 E2E는 사용자 검증 영역으로 남는다.
