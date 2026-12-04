# CodeMentor Audit & Phase Gate Roadmap (`audit_roadmap.md`)

**문서 버전:** `0.8.3`  
**기준 표준:** [AI_AUDIT_DOC_STANDARD.md](AI_AUDIT_DOC_STANDARD.md), [AI_IMPLEMENTATION_DOC_STANDARD.md](AI_IMPLEMENTATION_DOC_STANDARD.md)

---

## 1. 4대 사전 감사 프레임워크 (Audit Dimensions)

### 1.1 일관성 감사 (Consistency Audit)
모든 Phase 게이트 통과 시 아래 4항목을 교차 검증한다.
1. `spec.md` §11의 **10개 Wails 서비스**·`17`개 이벤트명(`86`개 공개 서비스 메서드 포함)이 `internal/app/` 및 `frontend/src/lib/bridge.ts`·`frontend/bindings/`와 1:1 일치하는가?
2. `designs.md` §4의 CSS 토큰 hex 값과 창 규격(`1920×1080` 기본·`WorkArea` 클램핑·최소 `420×540`, `< 1024px` 컴팩트 폴백)이 `frontend/src/styles/tokens.css`, `internal/session/config_store.go`, `main.go`와 일치하는가?
3. `spec.md` §13의 토큰 추정 및 컨텍스트 예산 수식이 Go(`token_estimator.go`)와 TS(`tokens.ts`)에서 동일한 결과를 산출하는가?
4. 코드에 하드코딩된 모델 목록이나 모델명 기반 스펙 추측 테이블이 0건인가?

### 1.2 리스크 감사 (Risk Audit)
- `SEC-READONLY`: 심볼릭 링크 탈출(`../`, symlink junction), Hard Denylist 우회, 기존 파일 수정/삭제 경로 유무 검증.
- `SEC-HANDOFF`: `O_CREATE | O_EXCL` 누락 여부, `handoff_registry.json` 미등록 문서 수정 시도 차단 여부, SHA-256 충돌 검출 및 원격 `remote_handoffs/<wsHash>/` 분리·로컬 비선제 생성(`createIfMissing := ws.IsRemote()`) 검증.
- `SEC-SECRET`: `vault.bin` v2(`llm:`, `search:`, `git:pat:`, `git:ssh_passphrase:`) 평문 부재, `InstallSalt` 분리 저장, WebView IPC 응답 내 평문 키 부재, `Redactor` 마스킹(단일 토큰 URL·`ssh://user:pass@` 포함), `?key=` 쿼리 파라미터 미사용 검증.
- `SEC-MEDIA`: Read-Only 도구의 미디어 무단 업로드 차단, Zip-Bomb(`50 MiB` / `500` 엔트리) 방어 검증.
- `SEC-SEARCH`: `web_search` 쿼리 사전 마스킹(`secret.Sanitize`) + `400`자 상한, `web_extract` `https://` 강제·사설/메타데이터 IP(IPv4-mapped IPv6 포함) 차단·5회 초과 리다이렉트 `ERR_SEARCH_SSRF` 거부, `[UNTRUSTED WEB RESULT]` 인젝션 격리 검증.
- `SEC-SKILLS`: `%LOCALAPPDATA%\CodeMentor\skills\` `os.OpenRoot`+리파스 차단 격리, 프로젝트 내부 `.agents/skills` 자동 로드 금지, `scripts/` 실행 원천 차단, 64 KiB `io.LimitReader`/`os.SameFile` bounded 읽기, AI 초안 디스크 무작성 게이트(`SaveSkillDraft` `O_EXCL`) 검증.
- `SEC-GITREMOTE`: 호스트 바인딩 `AskPassServer` 프롬프트 대상 URL 검증(`403` 차단)·모드 분리, `GIT_CONFIG_GLOBAL` 격리·`http.followRedirects=false`·`protocol.allow=never`(+`https`/`ssh` 허용)·`filter.lfs.required=false`, `BatchMode=no` 패스프레이즈 전용 제한(`XPF-F003`), `ParseRepoURL` SSH 사용자명/퍼센트 인코딩 차단, `ConfirmSSHHostKey`/`ScanSSHHostKey` 호스트·포트·`--`·토큰 검증, `SyncRepo` 용량 초과 캐시 폐기 및 `SwitchRemoteBranch` 무폴백 전파(`XPF-F004`), `customGitPath`/`sshKeyPath` UNC/리파스/파일명 검증.
- `SEC-BROWSER`: `ValidateBrowserExecutablePath`/`ResolveBrowserExecutable`(UNC·심볼릭 링크·NTFS 정션 차단, `msedge.exe`/`chrome.exe` 한정, PDF 내보내기 공용), Headless 격리 프로필(`browser_tmp/`) + Windows Job Object + 유휴 종료 + 재시작 `OFF`, Go IP-pinned 강제 프록시(`--proxy-bypass-list=<-loopback>`) + CDP `Fetch.enable` 2중 게이트(Mode A/B 상호 배타, 타 로컬 포트·사설 IP·DNS Rebinding 차단, `POST`/`PUT`/`PATCH`/`DELETE`·다운로드·다이얼로그 차단, 6단계 `click_safe`, `allowArbitraryPublicHttps=false` 출처 검증, `[UNTRUSTED BROWSER SNAPSHOT]` 래핑, `BrowserService` LLM 미노출, 세션 JSON 내 이미지 `0B` 및 워크스페이스 전환·종료 시 즉시 파기).

### 1.3 아키텍처 감사 (Architecture Audit)
- `internal/workspace`가 `internal/handoff`나 `internal/llm`을 역참조하지 않는 단방향 의존성 유지 여부.
- UI 컴포넌트가 파일시스템이나 암호화 로직을 직접 수행하지 않고 Wails 서비스 바인딩만 호출하는지 검증.

### 1.4 로드맵 감사 (Roadmap Audit)
- 각 Phase는 아래 **Exit Gate(통과 조건)**를 모두 만족해 `PASS` 판정을 받기 전까지 다음 Phase로 넘어가지 않는다.

---

## 2. Phase별 목표, 구현 항목, 알고리즘 및 검증 게이트

### Phase 1: 코어 & 보안 백본 (Core & Security Backbone)
- **목표**: Wails v3 스캐폴딩을 완료하고 Read-Only 파일시스템 격리, DPAPI 키 저장소, Hand-off 전용 쓰기 엔진의 보안 경계를 단위 테스트로 확정한다.
- **구현 항목**:
  - Brownfield 스캐폴딩(`go.mod`, `build/config.yml`, `Taskfile.yml`, `main.go`, `frontend/` 초기 골격)
  - `internal/session/paths.go`, `config_store.go`
  - `internal/secret/dpapi_windows.go`, `zero.go`, `redactor.go`, `store.go`
  - `internal/workspace/root_fs.go`, `filter.go`, `scanner.go`, `reader.go`
  - `internal/handoff/validator.go`, `registry.go`, `store.go`
- **알고리즘 노트**:
  - `os.OpenRoot` 내부에서 상대 경로를 순회하며 심볼릭 링크가 루트 밖을 가리키면 즉시 에러로 건너뛴다.
  - `dpapi_windows.go`는 `HKCU\Software\CodeMentor\InstallSalt`와 도메인 태그를 결합한 Entropy로 `CryptProtectData`를 호출하고, `vault.bin`은 temp 파일 작성 후 atomic rename으로 저장한다.
- **검증 포인트 (Pass Criteria)**:
  1. `go test -v ./internal/secret/...`: DPAPI 암호화/복호화 왕복, `vault.bin` 내 평문 키 미포함, `Redactor`가 `Bearer`/`AIza`/`sk-` 치환, `WithDecryptedKey` 호출 후 버퍼 제로화 검증.
  2. `go test -v ./internal/workspace/...`: 루트 밖 심볼릭 링크 읽기 차단, `.env`/`*.pem`/`.git/` 차단, 300라인/64 KiB 절단 검증.
  3. `go test -v ./internal/handoff/...`: 기존 파일과 동명 생성 시 `O_EXCL` 실패, 미등록 `docId` 수정 시 `ERR_HANDOFF_NOT_OWNED`, 외부 수정 후 `ERR_HANDOFF_CONFLICT` 반환 검증.
  4. `go vet ./...` 및 빈 Wails `420 × 680` 창 기동 확인.

---

### Phase 2: 동적 모델 카탈로그 & Tier 1–2 조언자 MVP (Dynamic Catalog & Text/Image MVP)
- **목표**: 키 입력 → 실시간 모델 불러오기 → 사양 저장 → Tier 1(코드/텍스트) & Tier 2(이미지) 기반 제3자 조언 채팅까지 동작하는 첫 실사용 MVP를 완성한다.
- **구현 항목**:
  - `internal/llm/http_client.go`, `types.go`
  - `internal/llm/catalog/{discovery,gemini_catalog,anthropic_catalog,openai_catalog}.go`
  - `internal/llm/providers/{gemini,anthropic,openai_compat}.go` (SSE 스트리밍 + Tool Calling)
  - `internal/llm/multimodal/{router,token_estimator}.go` (Tier 1–2 지원)
  - `internal/advisor/{modes,loop}.go` (4종 모드 + 최대 8회 Read-Only Tool 루프)
  - `internal/app/{workspace,config_secret,chat,window}_service.go` & `events.go`
  - `frontend/src/*` (`HeaderBar`, `WorkspaceStrip`, `ChatControlTelemetryBar`, `MessageFeed`, `Composer`, `FilesDrawer`, `HandoffDrawer`, `SessionsDrawer`, `SettingsDrawer`, `tokens.css`)
- **알고리즘 노트**:
  - `gemini_catalog.go`는 `GET /v1beta/models`에서 `supportedGenerationMethods`에 `"generateContent"`가 포함된 모델만 필터링하고 `inputTokenLimit`/`outputTokenLimit`을 그대로 매핑한다.
  - `openai_catalog.go` 및 `anthropic_catalog.go`는 토큰 한계 미제공 시 `0`(`specsSource: "partial_api"`)을 저장하고, `ModelUserOverride`가 존재할 때만 우선 적용한다.
  - Tool Loop는 1턴당 호출 횟수 `<= 8`, 누적 바이트 `<= 48,000`에 도달하면 도구 실행을 중단하고 수집된 컨텍스트만으로 최종 답변을 강제 생성한다.
- **검증 포인트 (Pass Criteria)**:
  1. `httptest.NewServer` 기반 모의 테스트: 3종 제공자 `FetchModels` 페이지네이션·정규화, 스트리밍 취소(`CancelRun`), Tool Loop 8회 상한 캡, 리다이렉트 시 인증 헤더 제거 검증.
  2. `SettingsDrawer` 키 저장 직후 WebView DevTools Console/Network/LocalStorage에서 평문 API 키 미검출 수동 확인.
  3. `420 × 680` 및 `360 × 540` 창 크기에서 가로 스크롤바 없이 코드 블록·이미지 첨부 채팅 E2E 수동 확인.

---

### Phase 3: 문서 확장(PDF/Office) & Hand-off 워크플로우 (Tier 3 & Hand-off UX)
- **목표**: PDF(Inline + 대용량 Gemini Files API), `.docx`/`.xlsx`(Pure-Go 추출 + Gemini Native 폴백), Hand-off 문서 생성·편집 UI를 완성한다.
- **구현 항목**:
  - `internal/llm/multimodal/office_extract.go` (`.docx`/`.xlsx` Pure-Go XML 파서 + Zip-Bomb 방어)
  - `internal/llm/multimodal/gemini_files.go` (PDF > 15 MiB 업로드 경로 구현)
  - Tier 3A(PDF `binary_inline` 및 `gemini_files_api`)와 Tier 3B(OOXML `400` 시 자동 폴백) 라우터 통합
  - `internal/app/handoff_service.go` 및 `frontend/src/components/HandoffDrawer.svelte` (Markdown 편집/미리보기, 충돌 확인 모달, `Hand-off 초안 ↗` 연결)
- **알고리즘 노트**:
  - `office_extract.go`는 압축 해제 전/중 총 바이트 `50 MiB` 초과 또는 엔트리 `500`개 초과 시 즉시 읽기 스트림을 닫고 `ERR_ARCHIVE_LIMIT`를 반환한다.
  - `HandoffService.DraftHandoffFromSession`은 메시지 본문과 해당 메시지의 `ToolReadRecord` 파일 목록을 결합해 YAML Frontmatter가 포함된 표준 Markdown 초안을 생성한다.
- **검증 포인트 (Pass Criteria)**:
  1. Zip-Bomb 픽스처(압축 해제 크기 50 MiB 초과 모의 ZIP)에서 메모리 폭증 없이 `ERR_ARCHIVE_LIMIT` 반환 테스트 통과.
  2. 실제 `.docx` / `.xlsx` 샘플 파일에서 단락·표·다중 시트 CSV 변환 및 2,000행 절단 경고 검증.
  3. Gemini Native Office 모드에서 모의 `400 Unsupported MIME type` 응답 수신 시 Pure-Go 추출 재시도 자동 성공 테스트 통과.
  4. 대상 폴더 열기 직후 `_codementor_handoff/` 폴더 미존재 확인 → `Hand-off` 생성 시 폴더 지연 생성 및 `O_EXCL` 동작 확인.

---

### Phase 4: 오디오/비디오 멀티모달 & 릴리스 마감 (Tier 4 & Release Gate)
- **목표**: Gemini Files API Resumable Upload + `ACTIVE` 상태 폴링 + 48h TTL 정리로 오디오/비디오 조언을 지원하고 최종 단일 EXE 배포 게이트를 통과한다.
- **구현 항목**:
  - `gemini_files.go`의 오디오/비디오 Resumable Upload (`start` → `upload, finalize`), 진행률 이벤트(`codementor:media:status`), 백오프 폴링(`2s→3s→5s`, 180s 타임아웃) 완성
  - `ChatService.DeleteSession` 및 `CleanupRemoteFiles`에서 원격 `DELETE /v1beta/{file.name}` 연동 및 47h 로컬 만료 가드
  - `Always-on-Top` 상태 영속화, 예외 상황 복구 배너(`ERR_VAULT_UNREADABLE`), 최종 `wails3 build`
- **알고리즘 노트**:
  - 미디어 파일은 Read-Only Tool이 절대 자동 업로드할 수 없도록 `advisor/loop.go` 도구 계층에서 바이너리 MIME 차단 테스트를 유지한다.
  - 비-Gemini 제공자 선택 상태에서 오디오/비디오 첨부 시도 시 업로드 단계 진입 전 `ERR_PROVIDER_UNSUPPORTED_MEDIA`로 즉시 차단한다.
- **검증 포인트 (Pass Criteria)**:
  1. 모의 Gemini Files API 서버에서 `start` → `upload, finalize` → `PROCESSING` 2회 → `ACTIVE` 폴링 → `generateContent` `file_uri` 참조 → `CancelRun` 즉시 중단 → `DELETE` 정리 전 과정 테스트 통과.
  2. `go test -race ./...` 및 `cd frontend && npm run check && npm run build` 전체 통과.
  3. `wails3 build`로 생성된 `bin/CodeMentor.exe` 단독 실행 및 스위스 UI/Always-on-Top/키 영속성(재실행 후 마스터키 없이 즉시 사용) 최종 실기 점검.

---

### 확장 Phase 1 (`v0.4.0`): 공통 기반 + 무료 티어 웹 검색엔진 5종 (`Exa`, `Tavily`, `Brave`, `Serper`, `Firecrawl`)
- **목표**: Vault v2 네임스페이스화, 6-슬롯 프롬프트 계층, Settings 5탭 골격 및 SDK 무의존 HTTP 웹 검색/추출을 구현한다.
- **검증 포인트 (Exit Gate)**:
  1. `internal/secret/...`: Vault v1→v2 무손실 마이그레이션, `search:<engine>` 격리, `Redactor` 신규 패턴 및 크로스오리진 검색 헤더 스트리핑 검증.
  2. `internal/search/...`: 5종 검색 어댑터 동적 스키마, `ERR_SEARCH_QUOTA`·Opt-in 폴백, `web_extract` 사설 IP/IPv4-mapped IPv6/5회 초과 리다이렉트 `ERR_SEARCH_SSRF` 차단 검증.
  3. 턴 도중 검색 ON/OFF 및 엔진 전환 시 앞단 ①~③ Prefix 바이트 불변률 100% 검증.

---

### 확장 Phase 2 (`v0.5.0`): `agentskills.io` 표준 `SKILL.md` 앱 전용 Read-Only 스킬 시스템
- **목표**: 앱 전용 격리 스킬 저장소(`%LOCALAPPDATA%\CodeMentor\skills\`), Pure-Go `yaml.v3` 엄격 검증, Layer 6 3단계 점진적 로딩, 2종 AI 바이브 초안 및 명시 승인 저장(`O_EXCL`)을 구현한다.
- **검증 포인트 (Exit Gate)**:
  1. `internal/skills/...`: `os.OpenRoot`+리파스 차단, `scripts/` 실행 부재 및 배지 감지, `64 KiB` bounded 읽기, 중첩 `references/`·`assets/` 저장/롤백 검증.
  2. `internal/advisor/...`: `allowed-tools` 교집합 참고 축소 및 `SEC-F001` 승격 차단, Layer 6 `8 KiB` 상한 및 `12/80 KiB` 도구 상한 검증.
  3. AI 초안 생성(`GenerateSkillDraft`/`propose_skill_draft`) 시 디스크 무작성 확인 및 `SaveSkillDraft` 승인 후 `ChatMessage.SkillDrafts` 영속·복원 검증.

---

### 확장 Phase 3 (`v0.6.0`): GitHub / GitLab 원격 레포 패시브 그라운딩 & Audit #6 경화
- **목표**: 시스템 `git` + `gh`/`glab` 3단 인증 진단, 호스트 바인딩 `GIT_ASKPASS` IPC, SSH TOFU `known_hosts`, `--depth 1` `os.OpenRoot` Shallow Mirror, 원격 `remote_handoffs/` 분리 및 Audit #6 전 항목 경화를 완료한다.
- **검증 포인트 (Exit Gate)**:
  1. `internal/gitremote/...`: `AskPassServer` 호스트/모드 검증(`403` 차단), 강제 `git` 보안 플래그(`GIT_CONFIG_GLOBAL`, `http.followRedirects=false`, `protocol.allow=never`, `filter.lfs.required=false`), `XPF-F003` `BatchMode=no` 패스프레이즈 전용 조건, `ParseRepoURL` SSH 인젝션 차단, `Scan/ConfirmSSHHostKey` `--`/토큰 검증, `SyncRepo` 초과 캐시 폐기, `ValidateCustomGitPath`/`ValidateSSHKeyPath`, 롤백 실패 `.unrecovered` 마커 및 재사용 전 live `HEAD` 일치 검증.
  2. `internal/app/...`: `SwitchRemoteBranch` 실패 무폴백 전파(`XPF-F004`), Windows 열린 `os.Root` 핸들 교체 안전성 및 `SendMessage` 직렬화(`-race` 0건), `/skill` 단독 전송, `OpenHandoffFolder` 로컬 `createIfMissing=false`(`XPF-F005`), 구버전 원격 기록 부분 승계 시 `LegacyMigrationWarning` + `ERR_LEGACY_MIGRATION_PARTIAL` 보고 및 잠금 해제 후 재시도 일관성.
  3. 전체 게이트: `go vet ./...`, `go test -count=1 ./internal/...`, `go test -race -count=1 ./internal/...` (`CGO_ENABLED=1`), `frontend` `check`/`test`/`build`, `.\build.ps1`, WebView2 `420×680`·`360×540` 가로 스크롤 0건.

### v0.7.0 Phase 1 (`v0.6.1`): 원본 비수정 정비 + Pure-Go 문서 추출 + 스마트 프리뷰 + Grep 보강
- **목표**: 외부 Go 의존성 `0`개 추가 원칙 하에 `.pptx`/`.hwpx`/`.ipynb` 추출기, `CapExtractedDocument` 예산 연동 상한, 대용량 `CSV`/`TSV`/`JSON`/`LOG` 스마트 프리뷰, `read_file` 장문 1줄 수정, `search_text` `regex`/`path_prefix`/`context_lines`를 구현한다.
- **검증 포인트 (Exit Gate)**:
  1. `PPTX` 슬라이드 숫자 정렬(`slide2` < `slide10`)·표·발표자 노트 추출, `HWPX` `mimetype`/섹션/중첩 표 평탄화, `IPYNB` base64 이미지/HTML 제거 및 Zip-Bomb/스푸핑 거부 검증.
  2. `CapExtractedDocument` `64 KiB`/저사양 40%(`>= 8 KiB`) UTF-8 절단, 대용량 `CSV`/`TSV`/`JSON`/`LOG` 프리뷰 `EstimateSingleAttachment`↔`PrepareAttachments` 일치, `read_file` 1줄 100 KiB 비-0바이트 반환, `search_text` RE2/경로 탈출 차단 검증.
  3. 전체 게이트: `go vet ./...`, `go test -count=1 ./internal/...`, `go test -race -count=1 ./internal/...`, `frontend` `check`/`test`/`build`, `.\build.ps1`.

### v0.7.0 Phase 2 (`v0.6.2`): 콘텐츠 텍스트 배율(`50%~200%`) + 2-모드/TSV 복사 + 드래그 선택 바
- **목표**: 상단 크롬·드로어 헤더를 고정한 채 콘텐츠 텍스트 배율(`--content-scale`, `50%~200%`)을 영속 저장하고, `clipboard.ts` 기반 2-모드(서식 HTML/표 정렬 텍스트)+원문+표 `TSV` 복사 및 `SelectionToolbar`를 구현한다.
- **검증 포인트 (Exit Gate)**:
  1. `WindowService.SetContentScale` 10단위 정규화(`50..200`) 및 `config.json` 왕복 영속화 + `GetWindowState` 검증.
  2. `test-clipboard.mjs` (`jsdom` + `DOMPurify`): 인라인 CSS·`<script>`/버튼 제거, `eastAsianWidth` 기반 한글/ASCII 혼용 표 `|` 정렬, Markdown 기호 제거, `extractTableTSV` 검증.
  3. `50%`·`100%`·`200%` 배율에서 WebView2 `420×680` 및 `360×540` 가로 스크롤 0건, 팝오버/선택 바 상호 배타성, 전체 Go/Frontend/EXE 게이트 통과.

### v0.7.0 Phase 3 (`v0.7.0` 릴리스): UI 전용 내보내기(`DOCX`/`PNG·JPG`/`PDF`) + 한국어 PDF 텍스트 추출
- **목표**: LLM 도구에 미노출되는 `ExportService` 4메서드(OS `SaveFileDialog` 전용)와 스파이크 게이트 통과 Pure-Go 한국어 PDF 텍스트 추출(`pdf_extract.go`)을 완성한다.
- **검증 포인트 (Exit Gate)**:
  1. `ExportDOCX`: 생성 `.docx`를 `archive/zip` + `multimodal.ExtractDocx` 왕복 검증(한글·표·코드·검증된 PNG 임베드·XML 1.0 제어문자 정화).
  2. `ExportImage`: 매직 바이트 불일치 및 `25 MiB` 초과 거부 + `AtomicWriteFile` 정상 저장 검증.
  3. `ExportPDF`: `<script>`/`on*`/`javascript:` 제거, CSP 메타 주입, `tmp_export/` 즉시 정리, 미탐지 시 `FallbackPrintRequired: true` 및 Edge/Chrome 헤드리스 실제 PDF 생성 검증.
  4. `AdvisorToolDefsWithOptions`에 `ExportService` 관련 도구 0건, Pure-Go PDF 추출(Chrome/Word/한컴 한국어 PDF + `ERR_PDF_SCANNED_NO_TEXT` + Zlib 폭탄 거부), 전체 Go/`-race`/Frontend/`.\build.ps1`/WebView2 게이트 통과.

### v0.8.0 (Phase 1 `v0.7.1` → Phase 2 `v0.7.2` → Phase 3 `v0.8.0`): Agent Browser (Headless Edge/Chrome CDP 라이브 웹 · 로컬 프리뷰 멀티모달 그라운딩)
- **목표**: 외부 Chromium 번들링 없이 시스템 Edge/Chrome(`--headless=new`)을 2중 `RISK-12` 격리 하에 연동하고, Advisor 5종 도구·Mode A 출처 검증·3사 Vision `ToolResult.Parts`·UI 전용 `BrowserService` 및 `420×680` 컴팩트 UI를 완성한다.
- **검증 포인트 (Exit Gate)**:
  1. `internal/browser` & `internal/export`: `customBrowserPath` UNC/리파스/파일명 거부 및 유효 Edge/Chrome 공용, Mode A vs Mode B 2중(Go IP-pinned 프록시 + CDP `Fetch.enable`) SSRF·타 포트·DNS Rebinding·`POST`/다운로드 차단, 6단계 `click_safe`, `browser_tmp/` 즉시 정리.
  2. `internal/advisor` & `internal/llm/providers`: Mode A 사용자·금턴 검색 출처 외 오리진 `ERR_BROWSER_ORIGIN_NOT_GROUNDED` 차단, Layer 1~3 Prefix 바이트 불변, 6회/2캡처 상한, `[UNTRUSTED BROWSER SNAPSHOT]` 격리, Anthropic/Gemini/OpenAI-compat 멀티모달 `ToolResult.Parts` 직렬화 및 비-Vision `0B` 차단.
  3. `internal/app` & `frontend`: `BrowserService` LLM 미노출, 재시작 `OFF` 복귀, 워크스페이스 전환·닫기 자동 연결 해제, 세션 JSON 이미지 바이너리 `0B`, `SendMessage`+`SetMode`/`Disconnect` `-race` 통과, `svelte-check`/`npm test`(`test-browser-ui.mjs` 포함)/`vite build`/`.\build.ps1 -Clean` 통과.

### v0.8.1 ~ v0.8.2: 감사 경화 (`Audit #14~#16`, `Multi-Audit #1`) & 상단 UI 제안 B
- **목표**: 내보내기(편집/미리보기 동등 시각물·2D 폴백·PDF 배타 잠금·OMML/평문 수식 장식 보존), `.gitignore`(`/**/`·긴 주석·Fail-Closed·베이스명 `**`), 스킬 편집 리소스 보존, CDP 동시 이벤트 큐 분리, 프론트엔드 비동기 소유권·한국어 IME 조합 보호 및 상단 UI 제안 B를 완성한다.
- **검증 포인트 (Exit Gate)**:
  1. `docs/audit/remediation_14.md` · `docs/multi_audit/1/remediation_1.md` · `docs/audit/remediation_15.md` · `docs/audit/remediation_16.md` 각 회귀 프로브 및 정상 대조군 PASS.
  2. Node.js 지원 범위(`^22.22.2 || ^24.15.0 || >=26.0.0`) 및 Markdown 표 화면 가독성 검증 통과.

### v0.8.3: `1920×1080` 와이드 워크벤치 UI 리팩토링 & `UI-AUD-01`~`UI-AUD-10` 시정 (`Zero Feature Addition`)
- **목표**: 기존 10개 서비스 보안 경계·17종 이벤트 계약을 유지한 채 기본 `1920×1080`(`WorkArea` 클램핑·`LayoutVersion=2` 1회 승격·최소 `420×540`) 2-컬럼 와이드 워크벤치(`>= 1024px`) 및 `< 1024px` 컴팩트 폴백을 도입하고, `UI-AUD-01`~`UI-AUD-10` 순차 메뉴·비파괴 탭 전환·팝오버 계층·비클리핑 정합성을 확보한다.
- **검증 포인트 (Exit Gate)**:
  1. Go 백엔드: `WindowPreferences` `LayoutVersion=2` 승격·`ClampWindowSizeToWorkArea`·`WindowService.SavePanelLayout`(`400~680px` 정규화) 단위 테스트 및 `wails3 generate bindings -clean=true -ts -i` (`10 Services, 86 Methods, 17 Events`) 정합성 통과.
  2. 프론트엔드: `test-async-state.mjs` (`UI-AUD-01`~`UI-AUD-10` 회귀 어서션 포함 `7/7` 테스트 스크립트), `svelte-check` `0 errors / 0 warnings`, `vite build` 및 `.\build.ps1` 단일 EXE 검증 통과.

---

## 3. 체크포인트 판정 정책 (Checkpoint Policy)

- **PASS 조건**: 해당 Phase의 모든 구현 항목 완료 + 검증 명령 exit code `0` + 보안/경계 테스트 `0 failures` + 관련 문서(`CHANGELOG.md`, `IMPLEMENTATION_SUMMARY.md`) 동기화 완료.
- **BLOCK / FAIL 조건**: Read-Only 경계 우회 가능성 발견, 평문 키 노출, 하드코딩된 모델 목록 발견, 또는 race detector 실패 시 즉시 구현을 중지하고 수정 후 재감사를 수행한다.

---

## 4. 현재 주요 잔존 리스크 추적 (Tracked Residual Risks)

| 리스크 ID | 영향 Phase | 상태 | 모니터링/완화 계획 |
| --- | --- | --- | --- |
| `RISK-01` | v0.1.0–v0.6.0 | 수용(Mitigated) | `http.Header.Set`의 단기 문자열 복사본을 최소화하도록 `WithDecryptedKey` 범위를 HTTP 전송 직전으로 제한 |
| `RISK-02` | v0.1.0–v0.6.0 | 수용(Design Choice) | 마스터키 없는 Windows DPAPI 정책으로 수용하며 사용자 문서(`README.md`, `DESIGN_DECISIONS.md`)에 보안 범위를 투명하게 안내 |
| `RISK-03` | v0.2.0–v0.6.0 | 완화됨 | API 스펙 미제공 제공자에 대해 `32,000` tok 안전 예산 + `ModelUserOverride` 영구 저장 제공 |
| `RISK-04` | v0.3.0–v0.6.0 | 완화됨 | Pure-Go OOXML 추출을 기본 경로로 삼고 Gemini Native 옵션은 `400` 시 자동 폴백 |
| `RISK-05` | v0.4.0–v0.6.0 | 완화됨 | 5종 검색엔진 어댑터 격리 + 크레딧 절약 기본값 + `ERR_SEARCH_QUOTA` 원클릭 전환/Opt-in 폴백 |
| `RISK-06` | v0.4.0–v0.6.0 | 수용(External Limit) | `web_extract` 페이월·봇 차단 실패 시 명확한 오류 문자열 반환 및 타 검색 결과 우회 |
| `RISK-07` | v0.6.0 | 완화됨 | `git`/`gh`/`glab` 버전 차이 대비 `--version` 진단·타임아웃(`5s`/`120s`) 및 자체 PAT/SSH 분기 제공 |
| `RISK-08` | v0.6.0 | 완화됨 | `MaxRepoSizeMiB` (`100~2048 MiB`, 기본 `500 MiB`) 상한 초과 시 캐시 즉시 폐기 및 캐시 정리 UI 제공 |
| `RISK-09` | v0.7.0 | 완화됨 | 한국어 PDF 스파이크(Chrome/Word/한컴 100%) 통과 + 스캔/암호화 PDF `ERR_PDF_SCANNED_NO_TEXT`/`ERR_PDF_ENCRYPTED` 안내 및 네이티브 PDF 모델 자동 우선 유지 |
| `RISK-10` | v0.7.0 | 완화됨 | 2x PNG/JPG 단일 이미지 캡처 시 `16,384 px` 높이 상한 사전 검사 및 장문 `PDF`/`DOCX` 전환 안내 |
| `RISK-11` | v0.7.0 | 완화됨 | Edge/Chrome 미설치 Windows 환경에서도 `FallbackPrintRequired`로 `#codementor-print-stage` + `window.print()` 제공 |
| `RISK-12` | v0.8.0 | 완화됨 | Go IP-pinned 강제 프록시(`--proxy-bypass-list=<-loopback>`) + CDP `Fetch.enable` 2중 게이트 + 상호 배타 단일 모드 강제 |
| `RISK-13` | v0.8.0 | 완화됨 | `15s` 페이지 타임아웃, `idleTimeoutMinutes`(`3..30분`), Windows Job Object 자동 정리, 고아 `browser_tmp/*` 스윕, 뷰포트 3프리셋(`1280×800`/`768×1024`/`390×844` · 축별 `<= 1280×1024 px` · 총 픽셀 `<= 1,024,000 px` · `<= 2 MiB`) |
| `RISK-14` | v0.8.0 | 수용(Design Choice) | Headless 격리 프로필 전용으로 개인 쿠키 미접근 원칙 준수; 공개 웹·로컬 프리뷰 집중 안내 |
| `RISK-15` | v0.8.0 | 완화됨 | `[UNTRUSTED BROWSER SNAPSHOT]` 래핑, `SEC-F001` 격리, `secret.Sanitize`, Mode A 기본 출처 제한 |
