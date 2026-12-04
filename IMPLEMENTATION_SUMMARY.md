# CodeMentor Implementation Summary (`IMPLEMENTATION_SUMMARY.md`)

**문서 버전:** `0.8.3`  
**기준 명세:** [spec.md](spec.md), [designs.md](designs.md), [DESIGN_DECISIONS.md](DESIGN_DECISIONS.md)

---

## 1. 전체 런타임 흐름 (Overall Runtime Flow)

1. **앱 초기화 (`main.go`)**:
   - 최상단 `CODEMENTOR_ASKPASS_MODE == "1"` 분기 시 즉시 루프백 `GIT_ASKPASS` 응답 출력 후 종료(`RunAskPassClient` + `ZeroBytes`).
   - `%LOCALAPPDATA%\CodeMentor\` 경로 확보 및 Redacted 로거 초기화.
   - `SecretStore`(`dpapi_windows.go`)가 `HKCU\Software\CodeMentor\InstallSalt`를 읽거나 최초 실행 시 32바이트 난수 솔트를 생성한다.
   - `config.json`, `model_cache.json`, `handoff_registry.json` 로드 후 `InitialWindowPrefs()` (`1920 × 1080 px` 기본, `LayoutVersion=2` 1회 승격, 최소 `420 × 540 px`, `WindowShow` 시 활성 모니터 `WorkArea` 클램핑) 기준으로 Wails v3 `WebviewWindow`를 생성하고 10개 서비스(`WorkspaceService`, `ConfigSecretService`, `SearchService`, `SkillService`, `GitService`, `ChatService`, `HandoffService`, `WindowService`, `ExportService`, `BrowserService`)를 등록한다(부팅 시 브라우저는 항상 `OFF`).
2. **초기 설정 및 모델·검색·스킬·Git 조회 (`ConfigSecretService` / `SearchService` / `SkillService` / `GitService`)**:
   - UI가 `GetConfig()`와 `GetSecretStatuses()`를 호출해 키 등록 여부만 확인한다(평문 미전달).
   - 사용자가 API 키/검색 키/Git PAT/SSH 패스프레이즈를 입력하면 DPAPI + Entropy로 암호화해 `vault.bin` v2(`llm:`, `search:`, `git:pat:`, `git:ssh_passphrase:`)에 기록하고, UI는 입력값과 미저장 시크릿 입력 상태를 즉시 소거한다.
   - `FetchModels(provider)`가 제공자 API를 동적 조회해 `supportsReasoning` 등 정규화 스펙을 `model_cache.json`에 저장하며, 사용자는 모델·기본 `ReasoningLevel`·선택적 `ModelUserOverride`를 `SaveActiveModel`로 저장한다.
3. **폴더·원격 Git 레포 열기 및 탐색 (`WorkspaceService` / `GitService`)**:
   - `FilesDrawer` 새로고침(`RescanWorkspace`) 및 `PreviewFileMetaForModel`로 턴별 선택 모델 기준 첨부 미리보기·인덱스 최신화 동기화
   - `SelectWorkspace()` / `OpenWorkspace(path)` 또는 `GitService.OpenRemoteRepo(rawURL, branch)`(3단 인증 분기 + 호스트 바인딩 `GIT_ASKPASS` + SSH TOFU + `--depth 1` `os.OpenRoot` Shallow Mirror)가 전환 직렬화 락 하에서 `os.OpenRoot` 핸들을 열고, Hard Denylist + `.gitignore` 필터로 스캔해 `codementor:workspace:updated`를 발행한다.
4. **통합 조언자 대화, 6-슬롯 프리픽스 캐싱, 웹 검색·스킬 및 4-Tier 멀티모달 실행 (`ChatService` → `advisor.Loop`)**:
   - 사용자가 질문·`@파일`·`/스킬`·미디어 첨부를 전송하면(대화창에서 모델·추론 수준·검색엔진·활성 스킬 즉시 전환 가능), `multimodal.Router`가 크기·매직바이트·제공자 지원 여부를 검증하고 완료된 원격 파일 참조(`OnRemoteRefsCreated`)를 즉시 세션에 저장한다.
   - 6-슬롯 계층(고정 Prefix ① Core + ② `PinnedProjectMap` + ③ `PinnedWorkspaceRules` → 동적 Tail ④ MasterPrompt + ⑤ Web Search + ⑥ Skills Catalog)을 유지해 KV 캐시 히트를 극대화하며 예산 계산은 조립된 시스템 프롬프트 기준 1회만 합산한다.
   - `SecretVault.WithDecryptedKey` 콜백 안에서만 HTTP 요청 헤더를 구성하고 즉시 `ZeroBytes`로 소거하며, `CheckSafeRedirect` 및 `ValidateFollowUpTransferURL`이 리다이렉트·후속 업로드 HTTPS 및 오리진 경계를 강제한다.
   - HTTP 400 추론 파라미터 거부 시 `thinkingLevel` → `thinkingBudget` → `none`으로 자동 폴백 및 학습(`LearnedReasoningParamMode`)한다.
   - 스트리밍 중 Read-Only Tool(`list_dir`, `read_file`, `search_text`), 조건부 웹 검색/추출(`web_search`, `web_extract`), 스킬 도구(`read_skill`, `read_skill_resource`, `propose_skill_draft`) 및 신뢰된 사용자 입력으로 승인된 경우에만 제공되는 샌드박스 Hand-off Tool(`create_handoff_doc`, `update_handoff_doc`)을 실행(기본 8회/`48 KiB`, 웹 또는 스킬 ON `10/64 KiB`, 동시 ON `12/80 KiB`)하며 취소·SSE 오류(`ErrUnexpectedStreamEOF`) 시에도 누적 부분 본문·`SkillDrafts`·상태를 보존한다.
5. **Hand-off 문서 작성·관리 (`HandoffService` & `SessionsDrawer`)**:
   - 대화 중 명시적 요청 시 AI가 로컬 `<workspaceRoot>/_codementor_handoff/` 또는 원격 `%LOCALAPPDATA%\CodeMentor\remote_handoffs\<wsHash>\`에 `os.OpenRoot` 경계 내 `O_CREATE | O_EXCL` 및 SHA-256 검증으로 `YYYY-MM-DD_<slug>.md`를 생성·갱신하며, `HandoffDrawer`에서 편집·미리보기·충돌 검사 기반 삭제(`DeleteHandoffDoc` / `ForceDeleteHandoffDoc`) 및 `[폴더 열기]`를 지원한다.
   - 이전 대화는 `SessionsDrawer`에서 검색·이름변경(`RenameSession`)·삭제(`DeleteSession`: `AutoDeleteRemoteOnSessionClose` 정책 반영 및 원격 실패 시 세션 보존·재시도)·Markdown 내보내기를 수행한다.

---

## 2. 시스템 분해표 (System Decomposition Table)

| 모듈 경로 | 핵심 책임 | 의존 대상 | 비의존(금지) 대상 |
| --- | --- | --- | --- |
| `internal/secret` | Windows DPAPI 암복호화, `HKCU` 솔트, `vault.bin` v2 네임스페이스 슬롯(`llm:`, `search:`, `git:`) & v1 무손실 자동 마이그레이션, JIT 복호화, `ZeroBytes`, 확장 `SecretRedactor` | `golang.org/x/sys/windows` | WebView, `workspace`, `handoff` |
| `internal/workspace` | `os.OpenRoot` Read-Only 탐색, 리파스·ADS 차단, 정식 경로 재검증, `.gitignore`+Denylist, ProjectMap, `GroundingContext`(`local_fs`/`git_github`/`git_gitlab`/`git_custom`, `.git/HEAD` 읽기전용 힌트·`AGENTS.md`/`CLAUDE.md` `24 KiB` 수집), `OpenWithGrounding`, `read_file`(장문 1줄 Prefix 보존)/`search_text`(RE2·하위경로·문맥), 대용량 `CSV`/`TSV`/`JSON`/`LOG` 스마트 프리뷰(`structured_preview.go`) | 표준 `os`, `io/fs` | 쓰기/삭제 syscall, LLM API |
| `internal/handoff` | `os.OpenRoot` 격리, 로컬 `_codementor_handoff/` 지연 생성 및 원격 `remote_handoffs/<wsHash>/` 분리 저장, `O_EXCL` 신규 작성, `handoff_registry.json`, 수정·삭제 SHA-256 충돌 검출 | `crypto/sha256`, `os` | 일반 프로젝트·클론 파일 경로 |
| `internal/gitremote` | 3단 Git 환경 진단(`git.exe` → `gh`/`glab` CLI → SSH Agent/Vault), URL 정규화 & 호스트 바인딩, `GIT_ASKPASS` 일회성 Loopback IPC, 악성 레포 보안 플래그 & SSH TOFU(`known_hosts`), `repos/<repoKey>` 원자적 Shallow Mirror(`--depth 1`, `500 MiB` 상한) | `internal/secret`, `internal/session`, `internal/workspace` | URL/인자/임시파일 토큰 노출, `StrictHostKeyChecking=no`, 원격 commit/push |
| `internal/search` | 무료 티어 웹 검색 5종(`exa`, `tavily`, `brave`, `serper`, `firecrawl`) 직접 REST 연동, `SearchCapabilities`, SSRF 가드(`IsPublicIP`/리다이렉트/다이얼 검증), 쿼리 `Sanitize`+`400`자·`12K`/`16K` 캡·`[UNTRUSTED WEB RESULT]` 래핑·Opt-in 폴백 | `internal/secret`, `internal/llm`, `internal/session` | 외부 검색 SDK, 파일시스템 쓰기 |
| `internal/skills` | `agentskills.io` 표준 앱 전용 `SKILL.md` 파서·검증기(`gopkg.in/yaml.v3`), `%LOCALAPPDATA%\CodeMentor\skills\` `os.OpenRoot`+리파스 포인트 격리 저장소, 3단계 점진적 로딩(Catalog `8 KiB`/Body `32 KiB`/Resource `32 KiB` `references/`·`assets/`), `scripts/` 실행 영구 비활성, `allowed-tools` Read-Only 교집합, 2종 AI 바이브 초안 생성기(디스크 미기록) | `gopkg.in/yaml.v3`, `internal/llm`, `internal/session` | `scripts/` subprocess 실행, 리포 로컬 `.agents/skills`/`.claude/skills` 자동 로딩, Hand-off 승격 |
| `internal/llm/catalog` | 3종 제공자 `/models` 동적 조회 및 `ModelSpec`(`supportsReasoning` 포함) 정규화 (Zero-Hardcoding) | `internal/secret`, `internal/llm` | 정적 모델 목록 상수 |
| `internal/llm/multimodal` | 4-Tier 분류, 매직바이트 검증, Pure-Go OOXML(`.docx`/`.xlsx`/`.pptx`)·HWPX(`.hwpx`)·Jupyter(`.ipynb`)·PDF(`pdf_extract.go` 한국어 `ToUnicode`/CIDFont) 추출 + `CapExtractedDocument` 상한, 대용량 텍스트 스마트 프리뷰 연계, HTTPS/오리진 검증 기반 Gemini Files API 업로드/폴링/삭제 | `archive/zip`, `encoding/xml`, `internal/secret` | 외부 CLI 프로세스, 무허가 파일 읽기 |
| `internal/export` | Pure-Go OOXML `.docx` 생성(`Malgun Gothic`/`Consolas`, PNG 임베드), `PNG`/`JPG` 매직·용량 검증, `internal/browser` 공용 Edge/Chrome 로케이터 위임 + 강제 CSP HTML `--headless=new --print-to-pdf` | `archive/zip`, `encoding/xml`, `image/png`, `internal/browser`, `internal/session` | 워크스페이스 자동 쓰기, LLM 도구 등록 |
| `internal/browser` | 공용 Windows Edge/Chrome 탐색·보안 검증(`customBrowserPath` UNC/리파스 차단), `--headless=new` + Windows Job Object + `browser_tmp/` 격리 프로필, `127.0.0.1` IP-pinned 강제 프록시 + CDP `Fetch.enable` 2중 게이트(`external_web`/`local_preview`), `POST`/다운로드/다이얼로그 차단, 6단계 `click_safe`, 메모리 링 버퍼(`20`장) 캡처 | `github.com/coder/websocket`, `internal/search`, `internal/secret`, `internal/session` | 개인 브라우저 프로필·쿠키, 세션 JSON 이미지 저장, 무제한/타 로컬 포트 접근 |
| `internal/llm/providers` | Gemini / Anthropic / OpenAI-compat SSE 스트리밍(오류·비정상 EOF 처리), 추론 파라미터/시그니처, 3사 멀티모달 `ToolResult.Parts` 이미지 어댑터, 프롬프트 캐싱·Tool Call 직렬화 | `internal/llm`, `internal/secret` | 파일시스템 직접 접근 |
| `internal/advisor` | 6-슬롯 계층 시스템 프롬프트(고정 Prefix ①~③ + 동적 Tail ④~⑥: 마스터 프롬프트 · 웹 검색 · 스킬 카탈로그 · Agent Browser 상태/정책), 동적 `web_search`/`web_extract` · `read_skill`/`propose_skill_draft` · `browser_*` 5종 도구(Mode A 출처 검증, 턴당 브라우저 `6`회/캡처 `2`장, 합산 `+4회/+24 KiB`, `[UNTRUSTED BROWSER SNAPSHOT]` 격리, 비-Vision `0B` 보호), 턴별 Hand-off 이중 승인 | `internal/workspace`, `internal/handoff`, `internal/search`, `internal/skills`, `internal/browser`, `internal/llm/*` | 워크스페이스 일반 파일 쓰기, 스킬 스크립트 실행, `ExportService`/`BrowserService` UI 메서드 노출 |
| `internal/session` | `%LOCALAPPDATA%\CodeMentor\` 내 설정(`WindowPreferences` `LayoutVersion=2`/`RightPanelWidth`/`RightPanelCollapsed`/`ContentScalePct`, `LastExportDir`, `SearchConfig`·`SkillsConfig`·`GitConfig`·`BrowserConfig`·`RecentRemoteRepos`·`RecentLocalPreviews`)·확장 `Paths`(`skills/`, `repos/`, `remote_handoffs/`, `known_hosts`, `browser_tmp/`)·모델캐시·`prompt_profiles.json`·세션(`Status`/`FinishReason`/`SearchReads`·`SkillReads`·`BrowserReads` `0B` 메타 전용)·텔레메트리 | `encoding/json`, `os` | 사용자 프로젝트 폴더 쓰기, 런타임 브라우저 활성 모드 영속화 |
| `internal/app` | Wails v3 `10`개 서비스(`86` 메서드) 파사드(`SearchService` 6, `SkillService` 10, `GitService` 16, `WindowService` 4, `ExportService` 4, `BrowserService` 6 포함), 통합 모델 해석(`resolveModelTarget`), 백엔드 단일 예산(`EstimateTurnBudget`), `17`개 이벤트 송출, 워크스페이스 전환/종료 시 브라우저 자동 파기 및 창 리사이즈 디바운스/플러시 | 위 모든 `internal/*` | 비즈니스 로직 중복 구현 |
| `frontend/src` | 와이드 워크벤치(`>= 1024px` 2-컬럼 + 전고 4탭 도킹 패널) 및 `< 1024px` 컴팩트 폴백 UI, `HeaderBar`/`WorkspaceStrip`/`LocalPreviewBanner`, `RemoteRepoModal`, `ChatControlTelemetryBar`(1줄 제어 바·팝오버·`본문 n%` 배율), `MessageItem`(`▸ SEARCH`·`▸ SKILL`·`▸ BROWSER` 지연 메모리 썸네일·`Skill 초안 카드`·`[복사 ▾]`·`[저장 ▾]`), `SelectionToolbar`, `VisualZoomModal`, `Composer`(IME 보호), `SkillAuthorModal`, `SettingsDrawer` 6탭(`모델`·`검색` 1단계 키 등록 최상단·`스킬`·`Git`·`브라우저`·`일반`), `HandoffDrawer`(비파괴 탭 전환·`•` 표시·파괴적 이탈 가드), `#codementor-print-stage` 격리 인쇄 | `@wailsio/runtime`, Wails 생성 바인딩 | 평문 API 키·PAT 보관, 파일 IO, 이미지 바이너리 디스크 기록 |

---

## 3. 경계 계약 요약 (Boundary-Contract Summary)

### 3.1 Wails v3 Service Bindings (`internal/app`)
- **`WorkspaceService`**: `SelectWorkspace`, `OpenWorkspace`, `GetCurrentWorkspace`, `RestoreLastWorkspace`, `CloseWorkspace`, `RescanWorkspace`, `GetWorkspaceTree`, `SearchFiles`, `PreviewFileMeta`, `PreviewFileMetaForModel`
- **`ConfigSecretService`**: `GetConfig`, `SavePreferences`, `SetProviderAPIKey`, `DeleteProviderAPIKey`, `GetSecretStatuses`, `FetchModels`, `SaveActiveModel` (`defaultReasoning` 포함), `GetModelCache`, `ResetCorruptVault`, `ListPromptProfiles`, `SavePromptProfile`, `DeletePromptProfile`, `SetActivePromptProfile`
- **`SearchService`** *(Phase 1 / v0.4.0)*: `GetSearchCapabilities`, `GetSearchStatuses`, `SetSearchAPIKey`, `DeleteSearchAPIKey`, `TestSearchEngine`, `SaveSearchConfig`
- **`SkillService`** *(Phase 2 / v0.5.0)*: `ListSkills`, `GetSkillDetail`, `SetSkillEnabled`, `GenerateSkillDraft`, `RefineSkillDraft`, `DraftSkillFromMessage`, `SaveSkillDraft`, `DeleteSkill`, `ImportSkillFromDialog`, `OpenSkillFolder`
- **`GitService`** *(Phase 3 / v0.6.0)*: `DiagnoseGitEnv`, `SaveGitConfig`, `SetGitHostPAT`, `DeleteGitHostPAT`, `SetSSHKeyPassphrase`, `DeleteSSHKeyPassphrase`, `TestGitHostConnection`, `OpenRemoteRepo`, `ConfirmSSHHostKey`, `SyncCurrentRemoteRepo`, `ListRemoteBranches`, `SwitchRemoteBranch`, `ListCachedRepos`, `DeleteCachedRepo`, `ListLegacyRemoteHistories`, `AdoptLegacyRemoteHistory`
- **`ChatService`**: `EstimateTurnBudget`, `ListSessions`, `LoadSession`, `CreateSession`, `RenameSession`, `DeleteSession`, `SendMessage`, `CancelRun`, `CleanupRemoteFiles`
- **`HandoffService`**: `ListHandoffDocs`, `ReadHandoffDoc`, `CreateHandoffDoc`, `UpdateHandoffDoc`, `DeleteHandoffDoc`, `ForceDeleteHandoffDoc`, `DraftHandoffFromSession`, `OpenHandoffFolder`
- **`WindowService`**: `SetAlwaysOnTop`, `GetWindowState`, `SetContentScale`, `SavePanelLayout`
- **`ExportService`** *(v0.7.0 Phase 3 · UI 전용)*: `GetExportCapabilities`, `ExportDOCX`, `ExportImage`, `ExportPDF`
- **`BrowserService`** *(v0.8.0 · UI 전용)*: `GetStatus`, `SetMode`, `Disconnect`, `TestLocalPreview`, `GetCapturePreview`, `SaveBrowserConfig`

### 3.2 Wails v3 Event Channels (`internal/app/events.go`)
- `codementor:chat:state` (`ChatStateEvent`)
- `codementor:chat:delta` (`ChatDeltaEvent`)
- `codementor:chat:thought_delta` (`ChatThoughtDeltaEvent`)
- `codementor:chat:tool_read` (`ToolReadEvent`)
- `codementor:chat:search_read` (`SearchReadEvent`)
- `codementor:chat:skill_read` (`SkillReadEvent`)
- `codementor:chat:skill_draft` (`SkillDraftEvent`)
- `codementor:chat:handoff_action` (`HandoffActionEvent`)
- `codementor:chat:browser_read` (`BrowserReadEvent`)
- `codementor:chat:done` (`ChatDoneEvent`)
- `codementor:chat:error` (`ChatErrorEvent`)
- `codementor:media:status` (`MediaStatusEvent`)
- `codementor:workspace:updated` (`WorkspaceUpdatedEvent`)
- `codementor:handoff:updated` (`HandoffUpdatedEvent`)
- `codementor:skills:updated` (`SkillsUpdatedEvent`)
- `codementor:git:progress` (`GitProgressEvent`)
- `codementor:browser:status` (`BrowserStatusEvent`)

---

## 4. 파일별 책임 (File Responsibilities)

| 파일 | 상세 책임 |
| --- | --- |
| `main.go` | `CODEMENTOR_ASKPASS_MODE=1` 조기 종료 훅, `application.New`, `InitialWindowPrefs()` 기반 `WebviewWindowOptions{Width: initWin.Width, Height: initWin.Height, MinWidth: 420, MinHeight: 540}` (`1920×1080` 기본 + `WorkArea` 클램핑), 10개 서비스 등록, 종료 훅 연결 |
| `internal/secret/dpapi_windows.go` | `CryptProtectData` / `CryptUnprotectData` Win32 호출, `copyAndFreeDataBlob` 비관리 메모리 소거(`clear`+`LocalFree`), `HKCU\Software\CodeMentor\InstallSalt` 관리 |
| `internal/secret/zero.go` | `ZeroBytes(b []byte)` (`clear(b)` + `runtime.KeepAlive(b)`) |
| `internal/secret/redactor.go` | 로그/에러/검색 쿼리 문자열에서 API 키·PAT·단일 토큰 URL·`ssh://user:pass@` 패턴 마스킹 (`[REDACTED]`) |
| `internal/workspace/{root_fs,reparse_*}.go` | `os.OpenRoot` 래퍼, `ComputeRemoteWorkspaceHash`, ADS/후행 점·공백 차단, 세그먼트 리파스/심볼릭 차단, `EvalSymlinks` 정식 경로 재검사 |
| `internal/workspace/filter.go` | Hard Denylist + `.gitignore` 매처 + 매직 바이트 기반 `AttachmentKind` 판별 |
| `internal/workspace/scanner.go` | 최대 10,000 엔트리 트리 인덱싱, 깊이 4 / 2,000 tok `ProjectMap` 빌더(원격 경로 마스킹 & UTF-8 안전 절단) |
| `internal/workspace/reader.go` | `read_file`(300라인/64 KiB, 장문 1줄 Prefix 보존), `search_text`(RE2·하위경로·문맥 0~2줄, 50건/3,000ms, UTF-8 안전 절단), `ReadBoundedMedia` 구현 |
| `internal/workspace/structured_preview.go` | 대용량 `CSV`/`TSV`/`JSON`/`LOG`(`> 16 KiB` 또는 `> 150줄`) 스키마·타입·요약·tail/에러 스마트 프리뷰(`<= 24 KiB`) 구현 |
| `internal/handoff/{validator,reparse_*}.go` | 파일명 정규식(`YYYY-MM-DD_<slug>.md`), Windows 리파스 포인트·심볼릭 검사, 하위 경로 포함 검증 |
| `internal/handoff/store.go` | `os.OpenRoot` 기반 `O_CREATE \| O_EXCL` 생성 및 실패 롤백, `handoff_registry.json` 원자적 갱신, 원격 `remote_handoffs/` 분리, 수정·삭제 SHA-256 충돌 검출 |
| `internal/search/*.go` | 5종 무료 티어 검색 REST 어댑터(`exa`/`tavily`/`brave`/`serper`/`firecrawl`), `NewSSRFProtectedClient`, `ProbeExtractURLRedirects` |
| `internal/skills/*.go` | `agentskills.io` `SKILL.md` 파서(`gopkg.in/yaml.v3`), `os.OpenRoot` 저장소(중첩 `references/`·`assets/`/`scripts/`), `64 KiB` bounded 읽기, AI 초안 생성 |
| `internal/gitremote/*.go` | URL 파싱/SSH 사용자명 주입 차단, `ValidateCustomGitPath`/`ValidateSSHKeyPath`, 호스트 바인딩 `AskPassServer`, `GIT_CONFIG_GLOBAL`/보안 플래그, SSH TOFU, `--depth 1` 원자적 미러 |
| `internal/llm/http_client.go` | TLS 1.2+, `CheckSafeRedirect`(다운그레이드 차단 + 오리진 불일치 인증·검색 헤더 제거), `ValidateFollowUpTransferURL`, 루프백 예외 검증 |
| `internal/llm/catalog/*.go` | `gemini_catalog.go`, `anthropic_catalog.go`, `openai_catalog.go` API 응답 → `ModelSpec` 변환 |
| `internal/llm/multimodal/office_extract.go` | Pure-Go `.docx`/`xlsx`/`.pptx`/`.hwpx`/`.ipynb` 추출, `CapExtractedDocument` (`64 KiB`/가용 예산 40% 연동·하한 `8 KiB`) + Zip-Bomb 방어 |
| `internal/llm/multimodal/gemini_files.go` | `POST /upload/v1beta/files` Resumable Upload, `ACTIVE` 폴링, `DELETE` 정리 |
| `internal/browser/{types,policy,fetch_guard,proxy,cdp,snapshot,capture,console,interact,locator,manager,process_*,reparse_*}.go` | Headless Edge/Chrome CDP 연결·세션 수명주기·동시 이벤트 큐 분리(`256`/`16` 워커, Fail-Closed), Fail-Closed `OFF` 기본값, 루프백/SSRF·이그레스 가드, 메모리 한정 캡처 미리보기(`browser_tmp/` 격리), idle/워크스페이스 전환 자동 해제 |
| `internal/app/window_service.go` | `WindowService` (`SetAlwaysOnTop`, `GetWindowState`, `SetContentScale`, `SavePanelLayout`) 및 사용자 리사이즈 영속화(`LayoutVersion=2`) |
| `internal/app/browser_service.go` | UI 전용 `BrowserService` (`GetStatus`, `SetMode`, `Disconnect`, `TestLocalPreview`, `GetCapturePreview`, `SaveBrowserConfig`) 및 상태 이벤트 발행 |
| `internal/export/{types,docx_writer,docx_math,image_export,pdf_export,browser_locator,lock_*,exec_*,reparse_*}.go` | Pure-Go `.docx`·OMML 수식 생성, `PNG`/`JPG` 검증, 헤드리스 PDF 동시 실행 배타 잠금(`pdf-*.lock`) 및 Agent Browser `customBrowserPath` 공용 탐색 위임(`ResolveBrowserExecutable`) |
| `internal/advisor/{modes,browser_guard,loop}.go` | `SendMessage` 비동기 파이프라인, 6-슬롯 계층 & Prefix Pinning, Read-Only/웹/브라우저(Mode A 출처 검증)/스킬/Hand-off Tool 루프(`8`~`12`회), 적응형 추론 폴백, 취소 컨텍스트 관리 |
| `frontend/src/styles/tokens.css` | `designs.md` §4의 모든 CSS 변수, 와이드 워크벤치 레이아웃·표 가독성 및 `--content-scale` 콘텐츠 전용 배율 토큰 정의 |
| `frontend/src/lib/{asyncGuard,bridge,browserUi,clipboard,composerKeyGuard,exportCapture,markdown,mathFormat,mermaidRepair,richRender,skillMarkdown,tokens,topbarPopover}.ts` | 비동기 순번·소유권·Hand-off dirty(CRLF)·설정 탭 보존 가드, Wails `10` 서비스·`17` 이벤트 래퍼, 브라우저 칩/루프백/캡처 만료 헬퍼, 3모드/TSV 클립보드, 한국어 IME 조합 보호, DOCX/2x 이미지/A4 인쇄 내보내기 캡처, `markdown-it`+`DOMPurify`+`highlight.js`+`KaTeX`+`Mermaid`(구문 자동 보정)+`Chart.js` 오프라인 렌더러, 수식 장식 포맷터, YAML 1.2 스킬 파서, 토큰/캐시 계산, 상단 팝오버 상호 배타·외부 클릭·캡처 `Escape` 리스너 |
| `frontend/src/components/` | `HeaderBar`, `WorkspaceStrip`, `LocalPreviewBanner`, `ChatControlTelemetryBar`, `MessageFeed`, `MessageItem`, `Composer`, `SelectionToolbar`, `VisualZoomModal`, `SkillAuthorModal`, `RemoteRepoModal`, `FilesDrawer`, `HandoffDrawer`, `SessionsDrawer`, `SettingsDrawer` |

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
   - `.xlsx`: `xl/sharedStrings.xml`과 `xl/workbook.xml`을 먼저 매핑한 뒤 `sheet*.xml`을 최대 `20`시트, 시트당 `2,000`행·행당 `256`열(`XFD`/`16,384` 초과 열 참조 시 `ERR_ARCHIVE_LIMIT`)까지 CSV 블록으로 직렬화(`truncated` 표기 포함).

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

1. **Step 1**: [BUILD_GUIDE.md](BUILD_GUIDE.md) 절차에 따라 임시 폴더 스캐폴딩 후 `go.mod`, `build/config.yml`, `build/windows/info.json`, `Taskfile.yml`, `main.go`, `frontend/` 병합.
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

> 감사 v0.2.0 상세 대조는 [docs/audit/remediation_1.md](docs/audit/remediation_1.md), v0.3.0 2·3·4·5차 재감사 및 시정 내역은 [docs/audit/remediation_2.md](docs/audit/remediation_2.md) · [docs/audit/remediation_3.md](docs/audit/remediation_3.md) · [docs/audit/remediation_4.md](docs/audit/remediation_4.md) · [docs/audit/remediation_5.md](docs/audit/remediation_5.md) 참조.

### 10.1 구현 산출물 요약
- **Go 백엔드**: `main.go`, `internal/session/{paths,config_store,prompt_store,session_store}.go`, `internal/secret/{dpapi_windows,store,zero,redactor}.go`, `internal/workspace/{root_fs,reparse_windows,reparse_other,filter,scanner,grounding,reader}.go`, `internal/handoff/{validator,reparse_windows,reparse_other,registry,store}.go`, `internal/llm/{types,http_client}.go`, `internal/llm/catalog/*.go`, `internal/llm/multimodal/*.go`, `internal/llm/providers/*.go`, `internal/advisor/{modes,loop}.go`, `internal/app/{events,bootstrap,workspace_service,config_secret_service,chat_service,handoff_service,window_service}.go`
- **Svelte 5 프론트엔드**: `frontend/index.html`, `frontend/src/main.ts`, `frontend/src/styles/tokens.css`, `frontend/src/lib/{bridge,tokens,markdown,richRender}.ts`, `frontend/src/App.svelte`, `frontend/src/components/{HeaderBar,WorkspaceStrip,ChatControlTelemetryBar,MessageFeed,MessageItem,Composer,VisualZoomModal,FilesDrawer,HandoffDrawer,SessionsDrawer,SettingsDrawer}.svelte`
- **실행 바이너리**: `bin/CodeMentor.exe` (`20,899,840` bytes / `19.93 MiB`, SHA-256 `CF959143AFAC953E0F9C72CD598100E18DF10E6005B95C754803B3CC708E2E48`, `ProductVersion = 0.3.0`, `FileVersion = 0.3.0`)

### 10.2 실행된 검증 명령 및 결과
1. `cd frontend && npm run check`: 통과 (`0 errors`, `0 warnings`)
2. `cd frontend && npm test` (`frontend/scripts/test-markdown.mjs`): 통과 (`36.80ms for tricky fences`, `jsdom` 전역 + 활성 `DOMPurify` SVG/MathML/HTML 정화, `highlight.js` 코드 복사(`-->`), 미종료 펜스, XSS/상대·프로토콜-상대 링크(`/`, `//`) 차단 및 `#`/`http:`/`https:`/`mailto:` 허용, `richRender.ts` `bindFunctions` 미호출 및 `devicePixelRatio` 클램핑, GFM 표·체크리스트, KaTeX `\sqrt{x}`·`\sqrt[3]{x^2+1}`·`\widehat{abc}` SVG+MathML 보존, Mermaid `A[Start] --> B[Finish]` 토글·복사·확대 검증)
3. `cd frontend && npm run build`: 통과 (`vite v8.4.0`, `1,792 modules transformed`, `18.01s`, `wails3 build` 내 재빌드 `8.33s`, 오프라인 번들 `frontend/dist/` 생성)
4. `go vet ./...`: 통과 (경고 `0`건)
5. `.\build.ps1 -Race` (`WinLibs GCC UCRT` + `CGO_ENABLED=1 go test -race -count=1 ./internal/...`): `10/10` 테스트 패키지 전체 통과 (`advisor 3.690s`, `app 6.756s`, `handoff 1.914s`, `llm 2.292s`, `llm/catalog 2.445s`, `llm/multimodal 5.225s`, `llm/providers 2.580s`, `secret 1.898s`, `session 2.085s`, `workspace 2.428s` — 데이터 경합 `0`건; 제5차 감사 회귀: `LastWorkspace` 시작 자동 복원·실존 검증·죽은 경로 정리·명시 `해제`(`CloseWorkspace`)·스탈 루트 자동 해제·활성 실행 중 폴더 전환 차단, XLSX `256`열/`XFD` DoS 방어, Anthropic `*bool` capability 반영, `.gitignore` `512 KiB`/리파스 바운드 포함)
6. 1~4차 격리 반례 프로브 (`go test -race -count=1 -v -run '^TestAudit'`): **17/17 PASS** (`Audit 1`: 5, `Audit 2`: 6, `Audit 3`: 3, `Audit 4`: 3)
7. `wails3 build` (`.\build.ps1 -Race`): 통과 (`Processed: 264 Packages, 5 Services, 41 Methods, 8 Enums, 44 Models, 10 Events in 2.8393884s.`, `bin/CodeMentor.exe` 생성 및 Windows `VersionInfo` `0.3.0` 확인)
8. 제1~4차 기존 감사 산출물 `14`개 파일 SHA-256 무결성 검증: 전원 원형 보존 확인 (`remediation_5.md §3.4`)

### 10.3 미실행 검증 및 잔존 리스크
- **미실행 항목 (잔여 게이트):**
  - `TestSymlinkEscapeBlockedByOsRoot`: Windows 비관리자 계정 권한 제약으로 테스트 내 파일 단위 OS 심볼릭 링크 생성 단계가 건너뛰어짐(단, 비특권 Windows NTFS 디렉터리 Junction `mklink /J` 차단 테스트는 `internal/handoff` 및 `internal/workspace`에서 `.claude/` 정션 포함 실제 실행·통과함).
  - GUI 실창 인터랙션(`VisualZoomModal` 확대, Mermaid SVG/Chart.js Canvas 실렌더링, `RULES` 팝오버, Pin 재기동 복원, 실제 DPAPI 왕복) 및 실제 외부 LLM API 키(Gemini/OpenAI/Anthropic) 라이브 통신 E2E 테스트는 로컬 모의 `httptest` 서버·Node/Vite 번들 검증으로 대체되었으며, 실서버 연동과 가시 창 검증은 사용자 환경에서 확인이 필요함.
- **수용된 잔존 리스크**: [spec.md §18](spec.md) (`RISK-01` ~ `RISK-04`) 기준 유지.

---

## 11. 구현 및 검증 증빙 (`v0.4.0` Phase 1)

### 11.1 Phase 1 신규·확장 산출물
- **공통 선행 기반**: `internal/secret/{store,redactor,secret_test}.go` (Vault v2 네임스페이스 슬롯 & v1 무손실 자동 마이그레이션, GitHub/GitLab PAT·PEM·URL 자격증명·검색 헤더 Redactor), `internal/llm/http_client.go` (`X-Subscription-Token`/`Private-Token` 크로스오리진 제거), `internal/session/{paths,config_store,session_store,session_test}.go` (`SkillsDir`, `ReposDir`, `RemoteHandoffsDir`, `KnownHostsFile`, `SearchConfig`, `SearchReadRecord`).
- **웹 검색엔진 5종 패키지 (`internal/search/`)**: `{types,ssrf,router,exa,tavily,brave,serper,firecrawl,search_test}.go`.
- **조언자·서비스·바인딩**: `internal/advisor/{modes,loop,advisor_test}.go` (6-슬롯 계층 `BuildLayeredSystemPromptFull`, 동적 `web_search` 스키마·조건부 `web_extract`, 웹 `4`/총 `10`/`64 KiB` 상한), `internal/app/{search_service,bootstrap,chat_service,events,app_test}.go`, `main.go`.
- **프론트엔드 UI**: `frontend/src/lib/bridge.ts`, `frontend/src/App.svelte`, `frontend/src/components/{SettingsDrawer,ChatControlTelemetryBar,MessageItem,MessageFeed}.svelte`.
- **실행 바이너리**: `bin/CodeMentor.exe` (`21,118,464` bytes / `20.14 MiB`, SHA-256 `9288A0302AA632AD2607695550D033CC04BE8DC40C39FD06AB91EDDD7153C939`, `ProductVersion = 0.4.0`, `FileVersion = 0.4.0`).

### 11.2 실행된 Phase 1 검증 게이트
1. `wails3 generate bindings -clean=true -ts -i`: 통과 (`Processed: 272 Packages, 6 Services, 47 Methods, 9 Enums, 51 Models, 11 Events in 3.2707179s.`).
2. `go test ./...`: 통과 (`internal/{advisor,app,handoff,llm,llm/catalog,llm/multimodal,llm/providers,search,secret,session,workspace}` 전 패키지 PASS — `search` 5종 모의 TLS·SSRF 17종·리다이렉트 우회·Redactor·`429` 폴백, `advisor` Prefix 불변성·`UNTRUSTED WEB RESULT` Hand-off 차단 포함).
3. `go test -race -count=1 ./internal/...` (`CGO_ENABLED=1`, WinLibs `gcc`): `11/11` 패키지 데이터 경합 `0`건 통과.
4. `go vet ./...`: 통과 (경고 `0`건).
5. `cd frontend; npm run check; npm test; npm run build`: `svelte-check` (`0 errors`, `0 warnings`), `npm test` (`41.59ms`), `vite build` (`1,794 modules`, `1m 25s`, `.\build.ps1` 내 `18.21s`) 전체 통과.
6. `.\build.ps1`: 통과 (`Version metadata: 0.4.0`, 경고 `0`건, `105.48s`).
7. 격리 WebView2(`CDP`) 레이아웃·보안·기능 검증 (`420 × 680 px` & `360 × 540 px`): `8/8` 측정 뷰(`420_main`, `420_settings_{model,search,general}`, `360_settings_{model,search,general}`, `360_main`) 가로 스크롤 `0`건(`docOverflow: false`, `drawerOverflow: false`, `settingsOverflow: false`), 5종 크레딧 고지 확인, 쓰기 전용 키 입력 즉시 소거 및 DOM/`localStorage` 평문 유출 `0`건, `SEARCH` 퀵 전환 및 `ERR_SEARCH_QUOTA` 인라인 `[Tavily로 전환]` 즉시 반영 확인.

### 11.3 Phase 1 잔여 확인 사항
- 외부 상용 검색 API(`api.exa.ai`, `api.tavily.com`, `api.search.brave.com`, `google.serper.dev`, `api.firecrawl.dev`)와의 실제 유료/무료 티어 live 키 통신은 로컬 `httptest.NewTLSServer` 모의 어댑터 검증으로 대체되었으며, 실서버 응답 확인은 사용자 실환경 키 등록 후 `[연결 테스트]`로 확인한다.

---

## 12. 구현 및 검증 증빙 (`v0.5.0` Phase 2)

### 12.1 Phase 2 신규·확장 산출물
- **스킬 패키지 (`internal/skills/`)**: `{types,parser,store,author,reparse_windows,reparse_other,skills_test}.go` (`gopkg.in/yaml.v3` YAML Frontmatter 파싱·명세 검증, `os.OpenRoot`+리파스 차단 저장소, `O_CREATE|O_EXCL` 신규 저장, 3단계 Progressive Disclosure, `scripts/` 탐지/실행 차단, `allowed-tools` Read-Only 교집합, LLM 2종 바이브 초안/수정/대화 추출 생성기).
- **세션·조언자·서비스·바인딩**: `internal/session/{config_store,session_store,session_test}.go` (`SkillsConfig`, `SkillReadRecord`), `internal/advisor/{modes,loop,advisor_test}.go` (Layer 6 카탈로그·명시 슬래시 힌트, `read_skill`/`read_skill_resource`/`propose_skill_draft`, Prefix Layer 1~3 바이트 불변, 동시 활성 시 `12/80 KiB` 상한, `SEC-F001` 승격 차단), `internal/app/{skill_service,bootstrap,chat_service,events,app_test}.go` (`SkillService` 10메서드, `EventSkillsUpdated`/`EventChatSkillRead`/`EventChatSkillDraft`), `main.go` (7개 서비스 등록).
- **프론트엔드 UI**: `frontend/src/lib/bridge.ts`, `frontend/src/App.svelte`, `frontend/src/components/{SkillAuthorModal,SettingsDrawer,ChatControlTelemetryBar,Composer,MessageItem,MessageFeed}.svelte` (`SettingsDrawer` 4탭 `모델`·`검색`·`스킬`·`일반`, `SKILLS N▾` 팝오버, `/` 슬래시 자동완성·`[/ 스킬]` 칩, `▸ SKILL` 아코디언, 인라인 `Skill 초안 승인 카드`, `<390px` 텔레메트리 컴팩트 전환).
- **실행 바이너리**: `bin/CodeMentor.exe` (`21,697,536` bytes / `20.69 MiB`, SHA-256 `406B78DCD64033A89AD7E1525CE98D9F30C0518D0C5F0B3BEE8D790B9D786267`, `ProductVersion = 0.5.0`, `FileVersion = 0.5.0`).

### 12.2 실행된 Phase 2 검증 게이트
1. `wails3 generate bindings -clean=true -ts -i`: 통과 (`Processed: 274 Packages, 7 Services, 57 Methods, 9 Enums, 60 Models, 14 Events`).
2. `go test ./...`: 통과 (`12/12` 패키지 PASS — `internal/skills` `SKILL.md` 파서·리파스·경로탈출·`scripts/` 비활성·`32 KiB` 캡·`O_EXCL` 충돌 보호·2종 AI 바이브 디스크 미기록, `internal/advisor` Layer 6 ON/OFF 즉시 반영·`allowed-tools` Write 차단·Prefix 바이트 불변, `internal/app` `TestSkillServiceAndChatIntegration` 포함).
3. `go test -race -count=1 ./internal/...` (`CGO_ENABLED=1`, WinLibs `gcc`): `12/12` 패키지 데이터 경합 `0`건 통과.
4. `go vet ./...`: 통과 (경고 `0`건).
5. `cd frontend; npm run check; npm test; npm run build`: `svelte-check` (`0 errors`, `0 warnings`), `npm test` (`22.75ms`), `vite build` (`1,798 modules`) 전체 통과.
6. `.\build.ps1`: 통과 (`Version metadata: 0.5.0`, 경고 `0`건, `ProductVersion = 0.5.0`).
7. 격리 WebView2(`CDP`) 실창 레이아웃·바이브 안전성·상태 반영 검증 (`420 × 680 px` & `360 × 540 px`): `12/12` 측정 레이아웃(`420_main`, `420_skills_popover`, `420_slash_autocomplete`, `420_settings_{model,search,skills,general}`, `420_skill_author_modal`, `360_settings_skills`, `360_skill_author_modal`, `360_main`, `360_slash_autocomplete`) 가로 스크롤 `0`건 확인, AI 바이브 초안 생성·대화 내 `[스킬 초안 ↗]` 열기 시 `[저장]` 전 디스크 파일 미생성(`wroteBeforeSave: false`, `wroteChatDraftBeforeSave: false`) 및 명시적 `[저장 + 켜기]` 후 `config.json` 즉시 반영(`enabledIds: ["chat-suggested-audit","go-audit","vibe-sql-check"]`) 검증.

---

## 13. 구현 및 검증 증빙 (`v0.6.0` Phase 3 & Audit #6/#7/#8/#9 경화)

### 13.1 Phase 3 신규·확장 산출물 및 Audit #6/#7/#8/#9 보강
- **원격 Git 미러링 패키지 (`internal/gitremote/`)**: `{types,urlparse,askpass,diag,runner,mirror,exec_windows,exec_other,reparse_windows,reparse_other,gitremote_test,meta_lock_windows_test,meta_lock_other_test}.go` (URL 파서·퍼센트 인코딩/SSH 사용자명 주입 차단, `CanonicalRemoteEndpoint`·`ComputeRepoKeyForURL` 포트/스킴/SCP 정규화, 3단 `git`/`gh`/`glab`/SSH·Vault 진단 & `ValidateCustomGitPath`/`ValidateSSHKeyPath`, 호스트 바인딩 `AskPassServer` + 모드 분리 & `RunAskPassClient` 리다이렉트/루프백 검증, `GIT_CONFIG_GLOBAL`·`http.followRedirects=false`·`protocol.allow=never`·`filter.lfs.required=false`, `XPF-F003/DBG-F011` `ssh_key` 패스프레이즈 전용 `BatchMode=no -o NumberOfPasswordPrompts=1 -o PreferredAuthentications=publickey`, SSH TOFU `--`/토큰/포트 검증·`ssh-keyscan.exe` 폴백, `--depth 1` `500 MiB` 트랜잭션 스왑/메타 선행 저장·롤백(`ErrCacheRollbackFailed`, `VerifyCachedMetaVersion`, `LoadCachedMetaByKey`), `CloneOrOpen`/`SyncRepo` `rev-parse --short=7 HEAD` 실패/빈 결과 시 이전 `prevHead` 롤백 및 롤백 실패 시 `<repoKey>.unrecovered` 지속 마커 기록·앱 재시작 후 재사용 차단·캐시 재사용 전 `verifyLiveCheckoutHead` 일치 검증).
- **워크스페이스·Hand-off 분리·스킬·검색·서비스·세션**: `main.go` (`CODEMENTOR_ASKPASS_MODE=1` 조기 종료 훅 & 8서비스 등록), `internal/session/{config_store,session_store}.go` (`GitConfig`, `SkillDraftRecord`, `CanonicalRemoteEndpoint`·`recentRemoteEntryKey`, `Count`·`ListWorkspaceHashes`·`MigrateWorkspace` 원본 삭제 실패 시 복사본 롤백 무중복 승계), `internal/workspace/{grounding,root_fs,scanner,reader}.go` (`OpenWithGrounding`, `ComputeRemoteWorkspaceHashForURL` 비기본 포트/브랜치 대소문자 보존, `countRemoteHandoffDocs`, 원격 `BuildProjectMap` 경로 마스킹, `TrimTrailingPartialUTF8`, `LegacyMigrationWarning`), `internal/handoff/{validator,store}.go` (`remote_handoffs/<wsHash>/` 분리 저장, `Create` 실패 롤백, `RemoteRegistryHashCounts`·`MigrateRemoteWorkspace` 충돌 회피·원본 읽기 오류 전파·레지스트리 원자 이관/롤백), `internal/search/ssrf.go` (5회 초과 리다이렉트 `ERR_SEARCH_SSRF`), `internal/secret/redactor.go` (단일 토큰 URL·`ssh://user:pass@`), `internal/skills/{parser,store}.go` (`yaml.Node` 중복 키 차단, `ParseDraftFromRawMarkdown`/`ValidateSkillDraft` 검증된 원문 확장 YAML 무손실 보존, `64 KiB` bounded 읽기, 중첩 `references/`·`assets/`/`scripts/` 및 `!overwrite` 롤백), `internal/advisor/{modes,loop}.go` (`allowed-tools` 참고 교집합 + write/shell 차단 명확화, 10/64·12/80 KiB 안내), `internal/app/{git_service,handoff_service,chat_service,workspace_service,bootstrap,events,app_test,meta_lock_windows_test,meta_lock_other_test}.go` (전환 직렬화 락, 재마운트·동기화 실패 시 `VerifyCachedMetaVersion` 검증/연결 해제, `SwitchRemoteBranch` URL 일치 검증·실패 무폴백, 구버전 원격 대화·인계 문서 검증 기반 자동 승계 & 일부 실패 시 `LegacyMigrationWarning` + `ErrPartialLegacyMigration`/`ERR_LEGACY_MIGRATION_PARTIAL` 보고 + `ListLegacyRemoteHistories`/`AdoptLegacyRemoteHistory` 명시 복구, `/skill` 단독 전송, `ChatMessage.SkillDrafts` 영속화, `OpenHandoffFolder` 로컬 비선제 생성).
- **프론트엔드 UI**: `frontend/src/lib/{bridge.ts,skillMarkdown.ts}` (`parseSSHHostKeyPrompt`, `isPartialLegacyMigrationError`, `yaml` YAML 1.2 무손실 `SKILL.md` 파서/직렬화기), `frontend/src/App.svelte` (모달 `busy` Esc 가드, 최근 SSH TOFU 전달, 연결 해제 동기화, 부분 승계 경고 동기화 & `retryLegacyMigration`), `frontend/src/components/{RemoteRepoModal,WorkspaceStrip,SkillAuthorModal,MessageFeed,SettingsDrawer,HandoffDrawer}.svelte` (`SkillAuthorModal` YAML 1.2 플로우/블록 매핑 및 확장 필드 원문 자동 진입/미수정 폼 전환 무손실 보존·fail-closed 전환·`finally` `busy` 해제 후 `onClose`, `RemoteRepoModal` `finally` `busy` 해제 후 `onClose`·부분 승계 마운트 완료 처리·최근 레포 포트별 키, `MessageFeed` 부분 승계 경고·`[승계 재시도]` 배너, `Settings > Git` 구버전 원격 기록 명시 승계 카드·부분 실패 후 목록 갱신·미저장 경고/자동 저장·인라인 TOFU, 모달/드로어 `busy` 닫힘 차단·시크릿 즉시 소거, 브랜치 팝오버 stale 응답 차단).
- **실행 바이너리**: `bin/CodeMentor.exe` (`23,106,560` bytes / `22.04 MiB`, SHA-256 `8518EEB7F0E5F43875F0FE0888759FE1CB021AFC9665321EC6075C52EA2B485D`, `ProductVersion = 0.6.0`, `FileVersion = 0.6.0`).

### 13.2 실행된 Phase 3 + Audit #6/#7/#8/#9 마감 검증 게이트
1. `wails3 generate bindings -clean=true -ts -i`: 통과 (`Processed: 275 Packages, 8 Services, 74 Methods, 9 Enums, 74 Models, 15 Events in 5.4047231s.`).
2. `go test -count=1 ./internal/...` & `.\build.ps1 -Race` (`go vet ./...`, `CGO_ENABLED=1` MinGW-w64 `gcc` `-race` `13/13` 패키지 전량 통과, 데이터 경합 `0`건, `Audit #1~#9` 영구 회귀 테스트 포함): 통과 (`412.95s`).
3. `cd frontend; npm run check; npm test; npm run build`: `svelte-check` (`0 errors and 0 warnings`), `npm test` (`test-markdown.mjs` `33.65ms` + `test-skill-markdown.mjs` PASS), `vite build` (`1,876 modules`, `46.59s`) 전체 통과.
4. `.\build.ps1 -Race` Windows 프로덕션 바이너리: `bin/CodeMentor.exe` (`23,106,560` bytes / `22.04 MiB`, `ProductVersion = 0.6.0`, `FileVersion = 0.6.0`, SHA-256 `8518EEB7F0E5F43875F0FE0888759FE1CB021AFC9665321EC6075C52EA2B485D`).
5. 격리 Audit #1~#4 17건 회귀 프로브 (`go test -race -count=1 -v -run '^TestAudit' ./internal/...`): **17/17 PASS** (`advisor` 9, `app` 7, `llm/multimodal` 1).
6. 격리 Audit #7 회귀 프로브 (`audit_7_probes.patch` + `audit7-fixture/skill-ui.cjs`): `TestAudit7SeparateServicePorts`, `TestAudit7FailedRemountKeepsVersion`, `TestAudit7HTTPSPackagedPAT`, `TestAudit7EncryptedKeyConnection`(실 OpenSSH + 최신 `CodeMentor.exe` `8518EEB7...`) 및 `skill-ui.cjs` (`audit-direct`/`audit-block`/`audit-flow`, `skillOnly.calls: 1`, `overflow: {344: false, 404: false}`) 전부 **PASS**.
7. 격리 Audit #8 프로브 (`audit_8_probes.patch` + `audit8-fixture/skill-ui.cjs`): `TestAudit8SyncRevisionReadback`, `TestAudit8ExistingRemoteHistory` (`-race`) 및 Playwright `skill-ui.cjs` (`audit-standard`·`audit-custom`·`existing` 확장 YAML 보존) 전부 **PASS**.
8. 격리 Audit #9 프로브 (`audit_9_recovery_probes.patch`, `-race`): `TestAudit9ReopenAfterFailedRollback/{rollbackFailure=false,rollbackFailure=true}` (`rollbackFailure=true` 재열기 `displayed=1111111 mounted=1111111`), `TestAudit9MigrationRegistryFailure/{registryLocked=false,registryLocked=true}` (`openSuccess=false mounted=true currentSession/Doc=1/0 oldSession/Doc=0/1` → unlock retry `1/1`, `0/0`) 전부 **PASS**.
9. 격리 WebView2(`CDP`) 실창 검증 (`420 × 680 px` & `360 × 540 px`, `run_wv2_audit9.mjs`): 실 Git 체크아웃·Windows `handoff_registry.json` 잠금(`FileShare.ReadWrite`)·`[승계 재시도]` 배너·`SessionsDrawer`/`HandoffDrawer` 승계 반영(`Doc1`, `대화 세션 관리 (1개)`)·`SkillAuthorModal` 원문/폼 보존·PAT 비노출 및 `16/16` 측정 레이아웃 가로 스크롤 `0`건(`anyOverflow: false`) 확인.
10. 기존 `docs/audit/` 불변 파일(`30`개) SHA-256 무수정 유지 및 Audit #9 상세 조치 증빙 기록: [docs/audit/remediation_9.md](docs/audit/remediation_9.md).

### 13.3 Phase 3 잔여 확인 사항
- 실제 인터넷상 GitHub/GitLab 유료/사내 서버에 대한 SSH/HTTPS 클론 및 `gh`/`glab` 실제 키체인 연동은 로컬 mock CLI/bare 동작 검증으로 대체되었으며, 실환경 검증은 대상 호스트 URL 연결 및 `Settings > Git > [연결 테스트]`로 확인한다.

---

## 14. 구현 및 검증 증빙 (`v0.8.0` Agent Browser)

### 14.1 Phase 1~3 핵심 구현 요약 (`docs/handoff/v0.8_roadmap_handoff.md` 기준)
- **Go 백엔드 (`internal/browser/`, `internal/export/browser_locator.go`, `internal/session/`, `internal/advisor/`, `internal/app/`)**: Headless Edge/Chrome CDP 세션 관리(`OFF` Fail-Closed 기본 부팅, `TestLocalPreview` 루프백 검증 및 `SetMode` 상호배타 전환), UI 전용 `BrowserService`(`GetStatus`, `SetMode`, `Disconnect`, `TestLocalPreview`, `GetCapturePreview`, `SaveBrowserConfig`)와 채팅 어드바이저 도구 경계 분리, `config.browser.customBrowserPath`의 PDF 내보내기·브라우저 간 경로 공유(`ResolveBrowserExecutable`), 워크스페이스 전환/닫기·앱 `Shutdown` 시 자동 `Disconnect`, 메모리 한정 캡처 미리보기(`Disconnect` 시 만료 및 세션 JSON 바이너리 `0B` 유지), `codementor:chat:browser_read`·`codementor:browser:status` 포함 `17`개 이벤트 채널 연동.
- **프론트엔드 UI (`frontend/src/`)**: `bridge.ts` (`10` 서비스·`17` 이벤트 래퍼), `browserUi.ts` 순수 포맷·검증 헬퍼, `LocalPreviewBanner.svelte`(`ModeLocalPreview` 상시 연결 해제 배너), `ChatControlTelemetryBar.svelte` (`BROWSER` 칩/3-모드 팝오버/`420×680`·`360px` 반응형 줄바꿈), `SettingsDrawer.svelte` (`브라우저` 6번째 탭), `MessageItem.svelte` (`BROWSER · N건` 접이식 트레이스·지연 캡처 조회·만료 placeholder), `VisualZoomModal.svelte` (스크린샷 확대 및 이미지 저장).

### 14.2 `v0.8.0` 마감 검증 게이트 및 바이너리 산출물
1. **클린 Windows 릴리즈 빌드 & 통합 `-race` 검증 (`$env:GOFLAGS="-p=1"; .\build.ps1 -Clean -Race`, MinGW `gcc`, `Elapsed: 2,074.66s`)**:
   - `Version metadata`: `0.8.0`
   - `npm run check` (`svelte-check --tsconfig ./tsconfig.json`): `0 errors and 0 warnings`
   - `npm test`: `5/5` 스크립트 통과 (`markdown.ts + DOMPurify(jsdom)` `44.57ms`, `skillMarkdown.ts`, `test-clipboard.mjs`, `test-export.mjs`, `browserUi assertions passed.`)
   - `npm run build` (`vite v8.4.0`): `1887 modules transformed` (`7m` / `419.9s`)
   - `go vet ./...`: 경고 `0`건 통과
   - `go test -race -count=1 ./internal/...`: `15/15` 패키지 전체 통과, 데이터 경합 `0`건 (`advisor` `2.463s`, `app` `10.029s`, `browser` `15.280s`, `export` `4.101s`, `gitremote` `2.756s`, `handoff` `1.846s`, `llm` `2.166s`, `llm/catalog` `2.387s`, `llm/multimodal` `9.708s`, `llm/providers` `2.539s`, `search` `2.570s`, `secret` `1.966s`, `session` `2.276s`, `skills` `2.832s`, `workspace` `2.335s`)
   - `wails3 generate bindings -f '-tags production -trimpath -buildvcs=false -ldflags="-w -s -H windowsgui"' -clean=true -ts -i`: `Processed: 275 Packages, 10 Services, 85 Methods, 13 Enums, 90 Models, 17 Events in 13.3052997s` (`frontend/bindings/` 잔여 `.js` `0`건)
2. **프로덕션 실행 파일 (`D:\go\CodeMentor\bin\CodeMentor.exe`)**:
   - 크기: `24,145,408 bytes (23.03 MiB)`
   - SHA-256: `DDB48253B1AA8098BF62D7DA0E6FACD6C0AA1DB01C4C7450F90C42F17782EAB1`
   - 버전 메타데이터: `ProductName = CodeMentor`, `ProductVersion = 0.8.0`, `FileVersion = 0.8.0`
3. **감사 시정 기록**:
   - 12차 감사: [`docs/audit/remediation_12.md`](file:///d:/go/CodeMentor/docs/audit/remediation_12.md) (`DBG-F023`, `IMP-F021`, `SEC-F016`, `XPF-F006` 시정)
   - 13차 감사: [`docs/audit/remediation_13.md`](file:///d:/go/CodeMentor/docs/audit/remediation_13.md) (`DBG-F023` 잔여 — `64+` 하위 프레임 로드 및 동일 문서 `#` 프래그먼트 이동 본문 HTTP 상태 보존 시정, 13차·12차 통합 회귀 PASS)

### 14.3 `v0.8.0` 잔여 수동 확인 사항
- 가시적 Windows 데스크톱 WebView2 실창(`420×680` / `360×540`)에서의 라이브 HTTPS 대상 및 로컬 개발 서버 E2E 렌더링·상호작용 확인은 수동 데스크톱 실행 점검 항목으로 남아 있다.

---

## 15. 구현 및 검증 증빙 (`v0.8.1`~`v0.8.3` 감사 경화 & 와이드 워크벤치 리팩토링)

### 15.1 `v0.8.1`~`v0.8.2` 감사 경화 (`Audit #14~#16`, `Multi-Audit #1`)
- **내보내기·수식·PDF 동시성 (`v0.8.1`, `docs/audit/remediation_14.md`, `docs/multi_audit/1/remediation_1.md`)**: `internal/export/docx_math.go` (OMML `<m:oMath>`/`<m:acc>`/`<m:bar>`), `lock_{windows,other}.go` (`pdf-*.lock` 배타 잠금), `frontend/src/lib/{mathFormat,mermaidRepair}.ts`, `internal/llm/providers/sse.go` (WHATWG 다중 `data:` 프레이밍) 및 세션·Hand-off·스킬 원자 저장 보강.
- **보안·비동기·IME·상단 UI 제안 B (`v0.8.2`, `docs/audit/remediation_15.md`, `docs/audit/remediation_16.md`)**: 기존 스킬 편집/다듬기 리소스 보존(`DeleteResources`/`ReplaceAllResources`), `.gitignore` `/**/`·긴 주석·불완전 정책 Fail-Closed·베이스명 `**` 수정, `internal/browser/cdp.go` 이벤트 큐 분리(`256`/`16` 워커), `frontend/src/lib/{asyncGuard,composerKeyGuard}.ts`, Node.js 지원 범위(`^22.22.2 || ^24.15.0 || >=26.0.0`)·Markdown 표 가독성 보강 및 상단 UI 제안 B 적용.

### 15.2 `v0.8.3` 와이드 워크벤치 리팩토링 & UI 감사 시정 (`UI-AUD-01`~`UI-AUD-10`)
- **Go 백엔드 (`internal/session/config_store.go`, `internal/app/{window_service,bootstrap}.go`, `main.go`)**: 기본 창 규격 `1920 × 1080 px` (최소 `420 × 540 px`), `WindowShow` 시 Wails DIP `Screen.WorkArea` 클램핑, `LayoutVersion = 2` 1회 승격(`alwaysOnTop`/`contentScalePct` 보존), `WindowService.SavePanelLayout(rightPanelWidth, collapsed)` 추가(`10 Services, 86 Methods, 13 Enums, 90 Models, 17 Events`; 보안 경계·기존 이벤트 계약 불변), 최소화/최대화 제외 `500ms` 리사이즈 디바운스·종료 플러시 구현.
- **프론트엔드 UI (`App.svelte`, `topbarPopover.ts`, `asyncGuard.ts`, `tokens.css`, 컴포넌트 전반)**: `>= 1024px` 2-컬럼 와이드 워크벤치(`44px` `INFO & STATUS` 통합 바 + `36px` 1줄 제어 바 + `980px`/`100%` 하이브리드 가독성 + `1120px` 입력창 + `4px` 리사이즈 스플리터 + `400~680px` 기본 `480px` 전고 4탭 도킹 패널) 및 `< 1024px` 컴팩트 폴백 구현. 이어 `UI-AUD-01`~`UI-AUD-10`으로 `Promise.allSettled` 부팅·`설정 > 검색` 1단계 키 등록 최상단/지연 로드, `문서` 비파괴 탭 전환(`•` 표시)·파괴적 이탈 가드(`guardHandoffBeforeWorkspaceChange`), 설정 하위 탭 유지(`resolveSettingsTabOnOpen`), 상단 팝오버 계층(`20→22→25→28→30→38`)·상호 배타·외부 클릭/`Esc` 닫힘, `ERR_SEARCH_QUOTA`/`⚙ 검색 키 설정…` 직행, `togglePin` `config.window.alwaysOnTop` 동기화, 좁은 와이드(`1024px`) 비클리핑 및 잠금 시각 피드백을 완료.
- **검증 게이트**: `go vet ./...`, `go test -count=1 ./...` (`15`개 Go 패키지 전량 PASS), `cd frontend && npm run check && npm test && npm run build` (`svelte-check` `0 errors / 0 warnings`, `7/7` JS 테스트 스크립트 PASS), `.\build.ps1` (`bin/CodeMentor.exe`, `ProductVersion = 0.8.3`, `FileVersion = 0.8.3`).
