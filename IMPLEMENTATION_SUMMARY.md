# CodeMentor Implementation Summary (`IMPLEMENTATION_SUMMARY.md`)

**문서 버전:** `0.3.0`  
**기준 명세:** [spec.md](spec.md), [designs.md](designs.md), [DESIGN_DECISIONS.md](DESIGN_DECISIONS.md)

---

## 1. 전체 런타임 흐름 (Overall Runtime Flow)

1. **앱 초기화 (`main.go`)**:
   - `%LOCALAPPDATA%\CodeMentor\` 경로 확보 및 Redacted 로거 초기화.
   - `SecretStore`(`dpapi_windows.go`)가 `HKCU\Software\CodeMentor\InstallSalt`를 읽거나 최초 실행 시 32바이트 난수 솔트를 생성한다.
   - `config.json`, `model_cache.json`, `handoff_registry.json` 로드 후 `420 × 680 px` Wails v3 `WebviewWindow`를 생성하고 5개 서비스를 등록한다.
2. **초기 설정 및 모델·추론 조회 (`ConfigSecretService`)**:
   - UI가 `GetConfig()`와 `GetSecretStatuses()`를 호출해 키 등록 여부만 확인한다(평문 미전달).
   - 사용자가 API 키를 입력하면 `SetProviderAPIKey`가 DPAPI + Entropy로 암호화해 `vault.bin`에 기록하고, UI는 입력값을 즉시 지운다.
   - `FetchModels(provider)`가 제공자 API를 동적 조회해 `supportsReasoning` 등 정규화 스펙을 `model_cache.json`에 저장하며, 사용자는 모델·기본 `ReasoningLevel`·선택적 `ModelUserOverride`를 `SaveActiveModel`로 저장한다.
3. **폴더 열기 및 탐색 (`WorkspaceService`)**:
   - `FilesDrawer` 새로고침(`RescanWorkspace`) 및 `PreviewFileMetaForModel`로 턴별 선택 모델 기준 첨부 미리보기·인덱스 최신화 동기화
   - `SelectWorkspace()` 또는 `OpenWorkspace(path)`가 `os.OpenRoot` 핸들을 열고, Hard Denylist + `.gitignore` 필터로 스캔해 `codementor:workspace:updated`를 발행한다.
4. **통합 조언자 대화, 프리픽스 캐싱 및 4-Tier 멀티모달 실행 (`ChatService` → `advisor.Loop`)**:
   - 사용자가 메시지와 선택적 `@파일`·미디어 첨부를 전송하면(대화창에서 모델·추론 수준 턴별 오버라이드 가능), `multimodal.Router`가 크기·매직바이트·제공자 지원 여부를 검증하고 완료된 원격 파일 참조(`OnRemoteRefsCreated`)를 즉시 세션에 저장한다.
   - 세션 첫 턴에 생성된 `PinnedProjectMap`을 세션에 고정해 후속 턴에서도 시스템/맵 프리픽스 바이트를 유지(KV 캐시 히트 최적화)하며 예산 계산은 조립된 시스템 프롬프트 기준 1회만 합산한다.
   - `SecretVault.WithDecryptedKey` 콜백 안에서만 HTTP 요청 헤더를 구성하고 즉시 `ZeroBytes`로 소거하며, `CheckSafeRedirect` 및 `ValidateFollowUpTransferURL`이 리다이렉트·후속 업로드 HTTPS 및 오리진 경계를 강제한다.
   - HTTP 400 추론 파라미터 거부 시 `thinkingLevel` → `thinkingBudget` → `none`으로 자동 폴백 및 학습(`LearnedReasoningParamMode`)한다.
   - 스트리밍 중 Read-Only Tool(`list_dir`, `read_file`, `search_text`)과 사용자 신뢰 입력(`AllowHandoffWrite || PromptRequestsHandoffWrite`)으로 승인된 경우에만 제공되는 샌드박스 Hand-off Tool(`create_handoff_doc`, `update_handoff_doc`)을 턴당 최대 8회까지 실행하며 취소·SSE 오류(`ErrUnexpectedStreamEOF`) 시에도 누적 부분 본문과 상태를 보존한다.
5. **Hand-off 문서 작성·관리 (`HandoffService` & `SessionsDrawer`)**:
   - 대화 중 명시적 요청 시 AI가 `<workspaceRoot>/_codementor_handoff/YYYY-MM-DD_<slug>.md`를 `os.OpenRoot` 경계 내 `O_CREATE | O_EXCL` 및 SHA-256 검증으로 생성·갱신하며, `HandoffDrawer`에서 편집·미리보기·충돌 검사 기반 삭제(`DeleteHandoffDoc` / `ForceDeleteHandoffDoc`)를 지원한다.
   - 이전 대화는 `SessionsDrawer`에서 검색·이름변경(`RenameSession`)·삭제(`DeleteSession`: `AutoDeleteRemoteOnSessionClose` 정책 반영 및 원격 실패 시 세션 보존·재시도)·Markdown 내보내기를 수행한다.

---

## 2. 시스템 분해표 (System Decomposition Table)

| 모듈 경로 | 핵심 책임 | 의존 대상 | 비의존(금지) 대상 |
| --- | --- | --- | --- |
| `internal/secret` | Windows DPAPI 암복호화, `HKCU` 솔트, JIT 복호화, `ZeroBytes`(`clear`+`runtime.KeepAlive`), `SecretRedactor` | `golang.org/x/sys/windows` | WebView, `workspace`, `handoff` |
| `internal/workspace` | `os.OpenRoot` Read-Only 탐색, 리파스·ADS 차단, 정식 경로 재검증, `.gitignore`+Denylist, ProjectMap, `GroundingContext`(`.git/HEAD` 읽기전용 힌트·`AGENTS.md`/`CLAUDE.md` `24 KiB` 수집), `read_file`/`search_text` | 표준 `os`, `io/fs` | 쓰기/삭제 syscall, LLM API |
| `internal/handoff` | `os.OpenRoot` 격리, `_codementor_handoff/` 지연 생성, `O_EXCL` 신규 작성, `handoff_registry.json`, 수정·삭제 SHA-256 충돌 검출 | `crypto/sha256`, `os` | 일반 프로젝트 파일 경로 |
| `internal/llm/catalog` | 3종 제공자 `/models` 동적 조회 및 `ModelSpec`(`supportsReasoning` 포함) 정규화 (Zero-Hardcoding) | `internal/secret`, `internal/llm` | 정적 모델 목록 상수 |
| `internal/llm/multimodal` | 4-Tier 분류, 매직바이트 검증, Pure-Go OOXML 추출, HTTPS/오리진 검증 기반 Gemini Files API 업로드/폴링/삭제 | `archive/zip`, `encoding/xml`, `internal/secret` | 외부 CLI 프로세스, 무허가 파일 읽기 |
| `internal/llm/providers` | Gemini / Anthropic / OpenAI-compat SSE 스트리밍(오류·비정상 EOF 처리), 추론 파라미터/시그니처, 프롬프트 캐싱·Tool Call 직렬화 | `internal/llm`, `internal/secret` | 파일시스템 직접 접근 |
| `internal/advisor` | 4계층 시스템 프롬프트(Layer 1 도구/렌더러 하네스 → PinnedMap → PinnedRules → MasterPrompt), 턴별 Hand-off 이중 승인, 마스터 프롬프트 라이브 전환, 8회 도구 루프 | `internal/workspace`, `internal/handoff`, `internal/llm/*` | 워크스페이스 일반 파일 쓰기 |
| `internal/session` | `%LOCALAPPDATA%\CodeMentor\` 내 설정·모델캐시·`prompt_profiles.json` 프로파일 CRUD·세션·텔레메트리·원격파일 ref 영속화 | `encoding/json`, `os` | 사용자 프로젝트 폴더 쓰기 |
| `internal/app` | Wails v3 5개 서비스(`38` 메서드) 파사드, 통합 모델 해석(`resolveModelTarget`), 백엔드 단일 예산(`EstimateTurnBudget`), `10`개 이벤트 송출(저장 실패 `ERR_SESSION_SAVE_FAILED` 분리) | 위 모든 `internal/*` | 비즈니스 로직 중복 구현 |
| `frontend/src` | 스위스 컴팩트 UI, `WorkspaceStrip`(`LOCAL`+브랜치+`RULES`), `ChatControlTelemetryBar`(`PROMPT` 빠른 전환), 오프라인 Markdown/highlight.js/KaTeX/Mermaid/Chart.js+`VisualZoomModal`, 4종 드로어 | `@wailsio/runtime`, Wails 생성 바인딩 | 평문 API 키 보관, 파일 IO |

---

## 3. 경계 계약 요약 (Boundary-Contract Summary)

### 3.1 Wails v3 Service Bindings (`internal/app`)
- **`WorkspaceService`**: `SelectWorkspace`, `OpenWorkspace`, `RescanWorkspace`, `GetWorkspaceTree`, `SearchFiles`, `PreviewFileMeta`, `PreviewFileMetaForModel`
- **`ConfigSecretService`**: `GetConfig`, `SavePreferences`, `SetProviderAPIKey`, `DeleteProviderAPIKey`, `GetSecretStatuses`, `FetchModels`, `SaveActiveModel` (`defaultReasoning` 포함), `GetModelCache`, `ResetCorruptVault`, `ListPromptProfiles`, `SavePromptProfile`, `DeletePromptProfile`, `SetActivePromptProfile`
- **`ChatService`**: `EstimateTurnBudget`, `ListSessions`, `LoadSession`, `CreateSession`, `RenameSession`, `DeleteSession`, `SendMessage`, `CancelRun`, `CleanupRemoteFiles`
- **`HandoffService`**: `ListHandoffDocs`, `ReadHandoffDoc`, `CreateHandoffDoc`, `UpdateHandoffDoc`, `DeleteHandoffDoc`, `ForceDeleteHandoffDoc`, `DraftHandoffFromSession`
- **`WindowService`**: `SetAlwaysOnTop`, `GetWindowState`

### 3.2 Wails v3 Event Channels (`internal/app/events.go`)
- `codementor:chat:state` (`ChatStateEvent`)
- `codementor:chat:delta` (`ChatDeltaEvent`)
- `codementor:chat:thought_delta` (`ChatThoughtDeltaEvent`)
- `codementor:chat:tool_read` (`ToolReadEvent`)
- `codementor:chat:handoff_action` (`HandoffActionEvent`)
- `codementor:chat:done` (`ChatDoneEvent`)
- `codementor:chat:error` (`ChatErrorEvent`)
- `codementor:media:status` (`MediaStatusEvent`)
- `codementor:workspace:updated` (`WorkspaceUpdatedEvent`)
- `codementor:handoff:updated` (`HandoffUpdatedEvent`)

---

## 4. 파일별 책임 (File Responsibilities)

| 파일 | 상세 책임 |
| --- | --- |
| `main.go` | `application.New`, `WebviewWindowOptions{Width: 420, Height: 680, MinWidth: 360, MinHeight: 540}`, 5개 서비스 등록, 종료 훅 연결 |
| `internal/secret/dpapi_windows.go` | `CryptProtectData` / `CryptUnprotectData` Win32 호출, `copyAndFreeDataBlob` 비관리 메모리 소거(`clear`+`LocalFree`), `HKCU\Software\CodeMentor\InstallSalt` 관리 |
| `internal/secret/zero.go` | `ZeroBytes(b []byte)` (`clear(b)` + `runtime.KeepAlive(b)`) |
| `internal/secret/redactor.go` | 로그/에러 문자열에서 API 키·토큰 패턴 마스킹 (`[REDACTED]`) |
| `internal/workspace/{root_fs,reparse_*}.go` | `os.OpenRoot` 래퍼, ADS/후행 점·공백 차단, 세그먼트 리파스/심볼릭 차단, `EvalSymlinks` 정식 경로 재검사 |
| `internal/workspace/filter.go` | Hard Denylist + `.gitignore` 매처 + 매직 바이트 기반 `AttachmentKind` 판별 |
| `internal/workspace/scanner.go` | 최대 10,000 엔트리 트리 인덱싱, 깊이 4 / 2,000 tok `ProjectMap` 빌더 |
| `internal/workspace/reader.go` | `read_file`(300라인/64 KiB), `search_text`(50건/3,000ms), `ReadBoundedMedia` 구현 |
| `internal/handoff/{validator,reparse_*}.go` | 파일명 정규식(`YYYY-MM-DD_<slug>.md`), Windows 리파스 포인트·심볼릭 검사, 하위 경로 포함 검증 |
| `internal/handoff/store.go` | `os.OpenRoot` 기반 `O_CREATE \| O_EXCL` 생성, `handoff_registry.json` 원자적 갱신, 수정·삭제 SHA-256 충돌 검출(`DeleteWithOptions`) |
| `internal/llm/http_client.go` | TLS 1.2+, `CheckSafeRedirect`(다운그레이드 차단 + 오리진 불일치 인증 제거), `ValidateFollowUpTransferURL`, 루프백 예외 검증 |
| `internal/llm/catalog/*.go` | `gemini_catalog.go`, `anthropic_catalog.go`, `openai_catalog.go` API 응답 → `ModelSpec` 변환 |
| `internal/llm/multimodal/office_extract.go` | Pure-Go `.docx`(`word/document.xml`) & `.xlsx`(`xl/workbook.xml`, `xl/sharedStrings.xml`, `xl/worksheets/sheet*.xml`) 추출 + Zip-Bomb 방어 |
| `internal/llm/multimodal/gemini_files.go` | `POST /upload/v1beta/files` Resumable Upload, `ACTIVE` 폴링, `DELETE` 정리 |
| `internal/advisor/loop.go` | `SendMessage` 비동기 파이프라인, Prefix Pinning, Read-Only + 샌드박스 Hand-off Tool 8회 상한 루프, 적응형 추론 폴백, 취소 컨텍스트 관리 |
| `frontend/src/styles/tokens.css` | `designs.md` §4의 모든 CSS 변수 단일 정의 |
| `frontend/src/lib/{bridge,tokens,markdown,richRender}.ts` | Wails 서비스·이벤트(`10`개) 래퍼, 토큰·캐시·컨텍스트 점유율 계산, `markdown-it`+`DOMPurify`+`highlight.js`+`KaTeX`+`Mermaid`+`Chart.js` 오프라인 렌더러 |
| `frontend/src/components/` | `HeaderBar`, `WorkspaceStrip`, `ChatControlTelemetryBar`, `MessageFeed`, `MessageItem`, `Composer`, `VisualZoomModal`, `FilesDrawer`, `HandoffDrawer`, `SessionsDrawer`, `SettingsDrawer` |

---

## 5. 핵심 알고리즘 노트 (Algorithm Notes)

1. **JIT 키 복호화 및 소거 (`WithDecryptedKey`)**:
   - `vault.bin`에서 해당 제공자의 암호화 블롭을 읽어 `CryptUnprotectData`로 `keyBytes []byte` 복호화.
   - `defer secureZero(keyBytes)` 등록 직후 콜백 `fn(keyBytes)` 실행.
   - `fn` 내부에서는 `http.Request.Header` 설정 외 어떠한 구조체·채널·로그에도 `keyBytes`를 복사하지 않는다.
2. **Gemini Files API Resumable Upload & 폴링 (`gemini_files.go`)**:
   - 1단계: `POST {baseURL}/upload/v1beta/files` with headers `x-goog-api-key`, `X-Goog-Upload-Protocol: resumable`, `X-Goog-Upload-Command: start`, `X-Goog-Upload-Header-Content-Length`, `X-Goog-Upload-Header-Content-Type`. 응답 헤더 `X-Goog-Upload-URL` 획득.
   - 2단계: `POST <Upload-URL>` with `X-Goog-Upload-Offset: 0`, `X-Goog-Upload-Command: upload, finalize` + 스트림 바디(청크 단위 진행률 `codementor:media:status` 발행).
   - 3단계: 응답 `file.state == "PROCESSING"`이면 백오프(`2s×3 → 3s×7 → 5s`, 최대 `180s`)로 `GET {baseURL}/v1beta/{file.name}` 폴링. `"ACTIVE"` 도달 시 `file_uri` 반환, `"FAILED"` 시 즉시 중단.
3. **Pure-Go OOXML 추출 (`office_extract.go`)**:
   - `archive/zip.OpenReader` 열기 후 엔트리 순회 전 **압축 해제 크기 합계 `<= 50 MiB`**, **엔트리 수 `<= 500`** 검사 (`io.LimitReader`로 엔트리당 추가 제한).
   - `.docx`: `word/document.xml`의 `<w:p>`, `<w:t>`, `<w:tbl>` 토큰 파싱으로 단락·표 구조를 Markdown으로 직렬화.
   - `.xlsx`: `xl/sharedStrings.xml`과 `xl/workbook.xml`을 먼저 매핑한 뒤 `sheet*.xml`을 최대 `20`시트, 시트당 `2,000`행까지 CSV 블록으로 직렬화(`truncated` 표기 포함).

---

## 6. 확정 수식 요약 (Summary of Settled Formulas)

`spec.md` §13과 동일한 수식을 백엔드(`internal/llm/multimodal/token_estimator.go`)와 프론트엔드(`frontend/src/lib/tokens.ts`)가 공유한다.
- 텍스트/코드: `ceil(utf8Bytes / 3.5)`
- 이미지: `768` / PDF: `max(258, ceil(fileBytes / 1200))`
- 오디오: `ceil(durationSec * 32)` (미확인 시 `ceil(fileBytes / 500)`)
- 비디오: `ceil(durationSec * 263)` (미확인 시 `ceil(fileBytes / 2000)`)
- 가용 입력 예산: `usableInputBudget = max(2048, floor(effectiveInputLimit * 0.80) - min(effectiveOutputLimit, 8192))`
- 경고(`>= 0.75`), 전송 차단(`> 0.95`), API 스펙 미제공 시 기본 한도 `32,000` tok.
- 캐시 히트율(`spec.md §13.5`): `cacheHitRatePct = round((cachedReadTokens / inputTokens) * 1000) / 10` (`0` 이하 시 `0`)
- 컨텍스트 점유율(`spec.md §13.5`): `contextOccupancyPct = round((contextTokens / effectiveInputLimit) * 1000) / 10` (`0` 이하 시 `0`)

---

## 7. 최초 실행 가능 버전 최소 범위 (First Runnable Version — Phase 1 + Phase 2 MVP)

첫 사용자 테스트 가능한 버전(MVP)은 다음 항목만 포함하여 빠르게 동작을 검증한다:
- Windows DPAPI 키 저장/삭제 및 마스킹 상태 표시
- 3종 제공자 `FetchModels` 동적 조회 및 모델 선택 저장
- `os.OpenRoot` 폴더 열기, Hard Denylist 필터링, `@파일` 검색
- Tier 1(텍스트/코드) + Tier 2(이미지 `<= 15 MiB`) 채팅 스트리밍 & Read-Only Tool Loop
- `420 × 680` 스위스 단일 창 + `Pin(Always-on-Top)` + `SettingsDrawer` + `FilesDrawer`

---

## 8. 권장 구현 순서 (Recommended Implementation Order)

1. **Step 1**: [BUILD_GUIDE.md](BUILD_GUIDE.md) 절차에 따라 임시 폴더 스캐폴딩 후 `go.mod`, `wails.yaml`, `Taskfile.yml`, `main.go`, `frontend/` 병합.
2. **Step 2**: `internal/session/paths.go`, `internal/secret/*` 구현 및 DPAPI·`secureZero`·`Redactor` 단위 테스트 통과.
3. **Step 3**: `internal/workspace/*` 구현 및 심볼릭 링크 탈출·Denylist·라인 읽기 테스트 통과.
4. **Step 4**: `internal/handoff/*` 구현 및 `O_EXCL`·소유권·SHA-256 충돌 테스트 통과.
5. **Step 5**: `internal/llm/http_client.go`, `catalog/*`, `providers/*`, `advisor/*` 구현 및 mock HTTP 서버 스트리밍/Tool 루프 테스트 통과.
6. **Step 6**: `internal/app/*` 서비스 연결 후 `wails3 generate bindings` 실행, `frontend/src/*` 스위스 UI 및 3종 드로어 구현.
7. **Step 7**: Phase 3(`office_extract.go`, PDF `binary_inline` + `gemini_files.go`, `HandoffDrawer` 완성) 및 Phase 4(오디오/비디오 Resumable Upload, TTL 정리, `wails3 build` 단일 EXE 검증) 순차 진행.

---

## 9. 유지보수 규칙 (Maintenance Rules)

- 새로운 Wails 서비스 메서드나 이벤트를 추가할 때는 `internal/app/` 수정 전 반드시 `spec.md` §11과 `designs.md` §5–6을 먼저 업데이트한다.
- 새로운 비밀 파일 패턴이 발견되면 `internal/workspace/filter.go`와 `spec.md` §10.1의 Hard Denylist를 동시에 갱신하고 단위 테스트를 추가한다.
- 어떠한 경우에도 `internal/llm/catalog`에 정적 모델 ID 배열이나 모델명 기반 토큰 추측 함수를 추가하지 않는다.

---

## 10. 구현 및 검증 증빙 (`v0.3.0`)

> 감사 v0.2.0 상세 대조는 [docs/audit/remediation_1.md](docs/audit/remediation_1.md), v0.3.0 2·3·4차 재감사 및 WebView2 DOM 시정 내역은 [docs/audit/remediation_2.md](docs/audit/remediation_2.md) · [docs/audit/remediation_3.md](docs/audit/remediation_3.md) · [docs/audit/remediation_4.md](docs/audit/remediation_4.md) 참조.

### 10.1 구현 산출물 요약
- **Go 백엔드**: `main.go`, `internal/session/{paths,config_store,prompt_store,session_store}.go`, `internal/secret/{dpapi_windows,store,zero,redactor}.go`, `internal/workspace/{root_fs,reparse_windows,reparse_other,filter,scanner,grounding,reader}.go`, `internal/handoff/{validator,reparse_windows,reparse_other,registry,store}.go`, `internal/llm/{types,http_client}.go`, `internal/llm/catalog/*.go`, `internal/llm/multimodal/*.go`, `internal/llm/providers/*.go`, `internal/advisor/{modes,loop}.go`, `internal/app/{events,bootstrap,workspace_service,config_secret_service,chat_service,handoff_service,window_service}.go`
- **Svelte 5 프론트엔드**: `frontend/index.html`, `frontend/src/main.ts`, `frontend/src/styles/tokens.css`, `frontend/src/lib/{bridge,tokens,markdown,richRender}.ts`, `frontend/src/App.svelte`, `frontend/src/components/{HeaderBar,WorkspaceStrip,ChatControlTelemetryBar,MessageFeed,MessageItem,Composer,VisualZoomModal,FilesDrawer,HandoffDrawer,SessionsDrawer,SettingsDrawer}.svelte`
- **실행 바이너리**: `bin/CodeMentor.exe` (`20,866,048` bytes / `19.9 MiB`, SHA-256 `402824D9A29A8C877B88CAA55027A61800266CFB65FB15C90662E2A95922C56A`, `ProductVersion = 0.3.0`, `FileVersion = 0.3.0`)

### 10.2 실행된 검증 명령 및 결과
1. `cd frontend && npm run check`: 통과 (`0 errors`, `0 warnings`)
2. `cd frontend && npm test` (`frontend/scripts/test-markdown.mjs`): 통과 (`47.21ms for tricky fences`, `jsdom` 전역 + 활성 `DOMPurify` SVG/MathML/HTML 정화, `highlight.js` 코드 복사(`-->`), 미종료 펜스, XSS/위험 URL 차단, GFM 표·체크리스트, KaTeX `\sqrt{x}`·`\sqrt[3]{x^2+1}`·`\widehat{abc}` SVG+MathML 보존, Mermaid `A[Start] --> B[Finish]` 토글·복사·확대 검증)
3. `cd frontend && npm run build`: 통과 (`vite v8.4.0`, `1,792 modules transformed`, KaTeX 폰트·Mermaid 청크·Chart.js 오프라인 번들 `frontend/dist/` 생성)
4. `go vet ./...`: 통과 (경고 `0`건)
5. `.\build.ps1 -Race` (`WinLibs GCC UCRT` + `CGO_ENABLED=1 go test -race -count=1 ./internal/...`): `10/10` 테스트 패키지 전체 통과 (`advisor 3.320s`, `app 5.851s`, `handoff 1.812s`, `llm 2.103s`, `llm/catalog 2.255s`, `llm/multimodal 4.340s`, `llm/providers 2.378s`, `secret 1.838s`, `session 1.871s`, `workspace 2.070s` — 데이터 경합 `0`건; `SEC-F001` Option A Fail-Closed 긍정 allow-list + 턴별 `AllowHandoffWrite`, `IMP-F005` `InspectAttachment` live PDF 교체·모델 전환 `AttachmentError`·단독 사용자 메시지 방지, `DBG-F009` `ContentSHA256` 해시 재사용, `DBG-F003` 파일 단위 원격 참조 즉시 영속화, `PromptProfileStore` CRUD/잠금, `AGENTS.md`/`CLAUDE.md`/`.claude/CLAUDE.md` `24 KiB`·정션 차단, `.git/HEAD` 읽기전용 힌트·`.git/` 도구 차단 유지, 열린 세션 내 라이브 프로파일 전환 검증 포함)
6. 1~4차 격리 반례 프로브 (`go test -race -count=1 -v -run '^TestAudit'`): **17/17 PASS** (`Audit 1`: 5, `Audit 2`: 6, `Audit 3`: 3, `Audit 4`: 3) 및 실 WebView2 DOM 재감사 통과(교체 2MB PDF 차단, 이미지 첨부 모델 왕복/제거 복구, `Hand-off 쓰기` 토글 및 전송 후 리셋, `360×540` 넘침 `0`)
7. `wails3 build` (`.\build.ps1`): 통과 (`Processed: 264 Packages, 5 Services, 38 Methods, 8 Enums, 43 Models, 10 Events`, `bin/CodeMentor.exe` 생성 및 Windows `VersionInfo` `0.3.0` 확인)
8. 정적 보안/규칙 점검: 프로덕션 Go/TS 소스 내 `?key=` 쿼리 인증 `0`건, 정적 모델 ID 하드코딩 `0`건, `ModeSegmentedBar` 잔존 `0`건

### 10.3 미실행 검증 및 잔존 리스크
- **미실행 항목 (잔여 게이트):**
  - `TestSymlinkEscapeBlockedByOsRoot`: Windows 비관리자 계정 권한 제약으로 테스트 내 파일 단위 OS 심볼릭 링크 생성 단계가 건너뛰어짐(단, 비특권 Windows NTFS 디렉터리 Junction `mklink /J` 차단 테스트는 `internal/handoff` 및 `internal/workspace`에서 `.claude/` 정션 포함 실제 실행·통과함).
  - GUI 실창 인터랙션(`VisualZoomModal` 확대, Mermaid SVG/Chart.js Canvas 실렌더링, `RULES` 팝오버, Pin 재기동 복원, 실제 DPAPI 왕복) 및 실제 외부 LLM API 키(Gemini/OpenAI/Anthropic) 라이브 통신 E2E 테스트는 로컬 모의 `httptest` 서버·Node/Vite 번들 검증으로 대체되었으며, 실서버 연동과 가시 창 검증은 사용자 환경에서 확인이 필요함.
- **수용된 잔존 리스크**: [spec.md §18](spec.md) (`RISK-01` ~ `RISK-04`) 기준 유지.
