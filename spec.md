# CodeMentor Master Specification (`spec.md`)

**문서 버전:** `0.3.0`  
**기준일:** 2026-11-29  
**상태:** v0.3.0 Specification (리치 오프라인 Markdown/Mermaid/Chart.js/KaTeX, 그라운딩 컨텍스트, `AGENTS.md`/`CLAUDE.md` 자동 인식, 마스터 프롬프트 프로파일 실시간 전환)

---

## 1. 문서 운영 규칙 (Document Operating Rules)

1. 이 문서는 **CodeMentor** 구현의 단일 진실 원천(Single Source of Truth)이다.
2. 우선순위는 `AGENTS.md` Section 0(플랫폼/보안 제약 → 사용자 최신 요청 → `spec.md` 및 설계 문서 → `AGENTS.md` → 코드 관례)를 따른다.
3. `spec.md`, `designs.md`, `IMPLEMENTATION_SUMMARY.md`, `BUILD_GUIDE.md`, `audit_roadmap.md`에 등장하는 모든 ID, 열거형, 이벤트명, Wails 서비스 메서드명, 수식, 제한 상수는 문서 간 1:1로 일치해야 한다.
4. 코드 작성 중 경계 계약·파일 경로·보안 정책이 변경되면 코드를 먼저 수정하지 않고 이 문서를 갱신한 뒤 동기화한다.

---

## 2. 프로젝트 정체성 (Project Identity)

| 항목 | 확정 값 |
| --- | --- |
| **프로젝트명** | `CodeMentor` |
| **기준 버전** | `0.3.0` |
| **제품 성격** | 로컬 폴더 기반 Read-Only AI 코드·산출물 리뷰/설계 조언자 데스크톱 앱 |
| **실행 형태** | 단일 GUI 데스크톱 애플리케이션 (Windows 10/11 우선 지원) |
| **대상 사용자** | IDE나 작업창 옆에 작은 창을 띄워 독립된 제3자의 코드 리뷰, 설계 트레이드오프 검토, 산출물 평가, Hand-off 문서 초안 작성을 받고 싶은 개발자/기획자 |
| **타깃 환경** | `windows/amd64`, `windows/arm64` (Windows 10/11 + Edge WebView2 Runtime) |

---

## 3. 목표 및 성공 기준 (Objectives and Success Criteria)

### 3.1 핵심 목표
1. **안전한 Read-Only 조언**: 지정한 로컬 폴더의 코드·텍스트·멀티모달 산출물을 읽기 전용으로 탐색·분석해 독립된 제3자 관점의 조언을 제공한다.
2. **제어된 Hand-off 문서 생성**: 사용자가 승인·지시한 신규 Hand-off Markdown 문서만 대상 폴더 내부의 격리된 `_codementor_handoff/` 경로에 생성하고, 본 앱이 생성한 문서에 한해 수정할 수 있다.
3. **무마스터키 실용 보안**: 마스터 비밀번호 입력이나 2차 인증 없이 Windows 사용자 계정에 종속된 DPAPI 암호화로 API 키를 저장하고, WebView 비노출 및 JIT 복호화 후 메모리 소거를 수행한다.
4. **Zero-Hardcoding 동적 모델 관리**: 모델 ID·토큰 한계·지원 모달리티를 코드에 하드코딩하지 않고, API 키 입력 시 제공자 API에서 실시간 조회·선택·저장한다.
5. **멀티모달 확장성**: 코드/텍스트/이미지부터 PDF, Office(`.docx`, `.xlsx`), 오디오, 비디오까지 Gemini 중심의 4단계 수집 파이프라인으로 일관되게 처리한다.

### 3.2 정량적 성공 기준
- 폴더 선택 후 기존 프로젝트 파일 수정·삭제·이름변경이 시스템 호출 수준에서 0건 발생해야 한다.
- Hard Denylist(`.env*`, `*.pem`, `*.key`, `.git/` 등)에 포함된 파일은 Read-Only 도구와 인덱서에서 100% 차단되어야 한다.
- 앱 재실행 후에도 마스터키 입력 없이 저장된 제공자 목록과 활성 모델 프로필이 복원되어야 하며, 저장된 키 평문이 WebView로 다시 조회되거나 DOM·로컬 스토리지·로그 파일에 남지 않아야 한다. (신규 키 입력 시 Settings 쓰기 전용 입력 필드는 전송 직전 즉시 소거한다.)
- 모델 카탈로그 새로고침(`FetchModels`)만으로 신규 출시된 모델을 코드 수정/재빌드 없이 즉시 선택해 채팅할 수 있어야 한다.
- 기본 창 크기 `420 × 680 px`(최소 `360 × 540 px`)에서 가로 스크롤바 없이 모든 채팅, 컨텍스트 조회, Hand-off 문서 편집, 설정 기능이 동작해야 한다.

---

## 4. 비목표 (Non-Goals)

다음 항목은 본 프로젝트의 범위에서 명시적으로 제외한다.
1. 기존 프로젝트 소스 코드를 직접 수정·리팩터링·패치하거나 Git 커밋·셸 명령을 자동 실행하는 자율 코딩 에이전트 기능.
2. 로컬 임베딩 모델 구동, 벡터 데이터베이스(Chroma, Qdrant 등) 구축, 대용량 다중 저장소 상시 인덱싱.
3. 사용자 마스터 비밀번호 잠금 해제 UI, 하드웨어 보안키(FIDO2) 연동, 원격 클라우드 키 동기화.
4. 클라우드 팀 공유, 실시간 다중 사용자 동시 편집, 원격 서버 백엔드 운영.
5. 코드 내 정적 모델 목록 배열 또는 모델명 문자열 기반 컨텍스트 크기 추측 테이블 보유.
6. LibreOffice, Python, FFmpeg 등 외부 무거운 바이너리를 앱 설치 필수 조건으로 강제하는 문서/미디어 변환.

---

## 5. 확정 핵심 결정 (Settled Key Decisions)

| 결정 영역 | 확정 내용 | 참조 ADR |
| --- | --- | --- |
| 데스크톱 프레임워크 | **Wails v3** (`github.com/wailsapp/wails/v3`, `wails3` CLI) | `ADR-001` |
| 타깃 OS 범위 | **Windows 우선** 구현 (`windows/amd64`, `windows/arm64`), `SecretStore`·경로 계층은 인터페이스로 추상화 | `ADR-002` |
| API 키 보호 | **Windows DPAPI** (`CryptProtectData`, Current User + App Entropy + `HKCU` 설치 솔트) + JIT 복호화 + `secureZero` | `ADR-002` |
| Read-Only 강제 | Go `os.OpenRoot(workspacePath)` + 수정/삭제 API 부재 + Hard Denylist | `ADR-003` |
| Hand-off 쓰기 정책 (B안) | `<workspaceRoot>/_codementor_handoff/` 지연 생성, `os.O_CREATE \| os.O_EXCL`, `handoff_registry.json` 소유권 검증 | `ADR-003` |
| LLM 제공자 및 모델 카탈로그 | `gemini`, `openai_compat`, `anthropic` 3종 어댑터; **Zero-Hardcoding** 동적 조회 + `UserOverride` | `ADR-004` |
| 멀티모달 수집 파이프라인 | 4-Tier 파이프라인 (Tier 1 텍스트, Tier 2 이미지, Tier 3 PDF/Office, Tier 4 오디오/비디오 Gemini Files API) | `ADR-005` |
| 컨텍스트 탐색 | 2단계 경량 엔진 (프로젝트 요약 맵 2,000 tok + Read-Only Tool 루프 + `@파일` 명시 첨부) | `ADR-006` |
| UI/UX 스타일 | `420 × 680 px` 카카오톡형 컴팩트 창 + **차분한 기업형 스위스 디자인** (`#0F4C81` Cobalt 포인트) + 슬라이드 오버 드로어 4종(`Files`, `Doc`, `Sessions`, `Settings`) | `ADR-007`, `ADR-008` |
| 조언자·추론·캐시 | 통합 자연어 조언자 + 샌드박스 Hand-off 도구(`create_handoff_doc`/`update_handoff_doc`) + 적응형 추론 수준(`default~xhigh`) + Prefix Pinning 프롬프트 캐싱 | `ADR-009` |

---

## 6. 기술 스택 및 아키텍처 원칙 (Technology Stack & Architectural Principles)

### 6.1 기술 스택
- **언어 및 런타임**: Go `1.26+` (현재 검증 환경: `go1.27.1 windows/amd64`), Node.js `20+` (현재 검증 환경: `v24.22.1`)
- **데스크톱 셸**: Wails v3 (`github.com/wailsapp/wails/v3/pkg/application`), Edge WebView2 Runtime
- **프론트엔드**: TypeScript + Svelte 5 + Vite + Pure CSS Custom Properties (`tokens.css`)
- **Windows 시스템 API**: `golang.org/x/sys/windows` (`CryptProtectData`, `CryptUnprotectData`, `RtlSecureZeroMemory`, Windows Registry `HKCU`)
- **Office 문서 파싱(Phase 3)**: Go 표준 `archive/zip` + `encoding/xml` 기반 Pure-Go 추출기 (외부 바이너리 무의존)
- **로컬 상태 저장**: `%LOCALAPPDATA%\CodeMentor\` 하위 JSON 파일 및 DPAPI 암호화 바이너리(`vault.bin`)

### 6.2 아키텍처 5원칙
1. **Trust Boundary Isolation**: WebView(JS/DOM)는 비신뢰 UI 영역으로 간주하며, 저장된 API 키의 재조회(Read-back)와 원시 파일시스템 핸들은 Go 백엔드 경계를 절대 벗어나지 않는다. 단, 마스터키 없는 편의형 데스크톱 UX(`ADR-002`)에 따라 사용자가 `Settings`의 `password` 입력창에 신규 키를 최초 입력해 `SetProviderAPIKey`로 넘기는 순간에만 일시적인 UI 입력 경유를 허용하며, 전송 직전 입력 상태를 빈 문자열로 즉시 소거해 DOM/스토리지 잔류를 차단한다.
2. **Capabilities by Absence**: 기존 파일을 덮어쓰거나 삭제하는 백엔드 메서드를 구현하지 않음으로써 프롬프트 인젝션이나 UI 버그로 인한 파일 손상을 원천 봉쇄한다.
3. **Explicit User Consent for Binary Egress**: 텍스트/코드는 AI의 Read-Only 도구가 자율 조회할 수 있으나, 이미지·PDF·Office·오디오·비디오 바이너리 업로드는 사용자가 명시적으로 첨부한 경우에만 외부 API로 전송한다.
4. **Zero Model Hardcoding**: 모델 목록·토큰 한계·기능 플래그는 제공자 API 응답에서 정규화하고, API 미제공 필드만 사용자 설정(`UserOverride`) 또는 중립 기본 안전 예산(`32,000` tok)으로 처리한다.
5. **Single-Column Clarity**: 좁은 창에서 정보 과밀을 막기 위해 주 화면은 단일 채팅 컬럼에 집중하고, 부가 패널은 오버레이 드로어로 격리한다.

---

## 7. 런타임 및 빌드 파이프라인 (Runtime & Build Pipeline)

1. **개발 모드**: `wails3 dev` 실행 → `Taskfile.yml`이 Vite 개발 서버(`frontend/`)를 기동하고 Go 백엔드를 핫 리로드로 연결한다.
2. **바인딩 생성**: `wails3 generate bindings` 실행 → `internal/app`에 등록된 Wails 서비스(`WorkspaceService`, `ConfigSecretService`, `ChatService`, `HandoffService`, `WindowService`)의 TypeScript 클라이언트 바인딩을 `frontend/bindings/`에 자동 생성한다.
3. **프로덕션 빌드**: `frontend` 번들(`vite build`)을 `go:embed`로 Go 바이너리에 내장해 단일 실행 파일 `bin/CodeMentor.exe`를 산출한다.
4. **단일 인스턴스/종료·세션 삭제 수명주기**:
   - 앱 종료(`WindowClose` 또는 `AppShutdown`) 시 진행 중인 LLM 스트리밍·미디어 폴링 `context.Context`를 취소하고 열린 워크스페이스 핸들을 닫는다(앱 종료 자체는 원격 파일을 자동 삭제하지 않는다).
   - 세션 삭제(`ChatService.DeleteSession`) 시 `AppConfig.Media.AutoDeleteRemoteOnSessionClose == true`인 경우에만 활성/대기/삭제실패 상태의 `RemoteFileRef`에 대해 원격 `DELETE`를 시도한다. 하나라도 원격 삭제에 실패하면 남아 있는 참조를 보존한 채 오류를 반환해 사용자가 재시도하거나 수동 정리(`CleanupRemoteFiles`)할 수 있게 한다(`XPF-F002`).

---

## 8. 디렉터리 구조 (Directory Structure)

```text
CodeMentor/
├── AGENTS.md
├── AI_AUDIT_DOC_STANDARD.md
├── AI_CODING_STANDARD.md
├── AI_IMPLEMENTATION_DOC_STANDARD.md
├── README.md
├── CHANGELOG.md
├── spec.md
├── designs.md
├── DESIGN_DECISIONS.md
├── IMPLEMENTATION_SUMMARY.md
├── BUILD_GUIDE.md
├── audit_roadmap.md
├── go.mod
├── go.sum
├── main.go                              # Wails v3 엔트리포인트 (420x680 창, 서비스 등록)
├── wails.yaml                           # Wails v3 프로젝트 설정
├── Taskfile.yml                         # dev, build, bindings, test 태스크 정의
├── internal/
│   ├── app/                             # Wails v3 서비스 파사드 및 이벤트 브리지
│   │   ├── workspace_service.go
│   │   ├── config_secret_service.go
│   │   ├── chat_service.go
│   │   ├── handoff_service.go
│   │   ├── window_service.go
│   │   └── events.go
│   ├── workspace/                       # os.Root 기반 Read-Only 스캐너, Denylist, 검색
│   │   ├── root_fs.go
│   │   ├── filter.go
│   │   ├── reparse_windows.go
│   │   ├── reparse_other.go
│   │   ├── grounding.go                 # GroundingContext, .git/HEAD 읽기전용 힌트, AGENTS.md/CLAUDE.md 탐색
│   │   ├── scanner.go
│   │   └── reader.go
│   ├── handoff/                         # _codementor_handoff/ 전용 생성(O_EXCL) 및 소유권 관리
│   │   ├── registry.go
│   │   ├── validator.go
│   │   └── store.go
│   ├── secret/                          # Windows DPAPI, HKCU 솔트, JIT 복호화, 메모리 소거, 마스킹
│   │   ├── store.go
│   │   ├── dpapi_windows.go
│   │   ├── zero.go
│   │   └── redactor.go
│   ├── llm/
│   │   ├── types.go                     # Provider 공통 요청/응답/스트리밍/도구 계약
│   │   ├── http_client.go               # TLS 1.2+, Redirect 헤더 제거, Redactor 연동
│   │   ├── catalog/                     # Zero-Hardcoding 동적 모델 조회 및 정규화
│   │   │   ├── discovery.go
│   │   │   ├── gemini_catalog.go
│   │   │   ├── anthropic_catalog.go
│   │   │   └── openai_catalog.go
│   │   ├── providers/                   # Gemini / Anthropic / OpenAI-compat 채팅 스트리밍 어댑터
│   │   │   ├── gemini.go
│   │   │   ├── anthropic.go
│   │   │   └── openai_compat.go
│   │   └── multimodal/                  # 4-Tier 첨부 처리, Gemini Files API, Pure-Go OOXML 추출
│   │       ├── router.go
│   │       ├── token_estimator.go
│   │       ├── gemini_files.go
│   │       └── office_extract.go
│   ├── advisor/                         # 통합 제3자 조언자, 적응형 추론, Read-Only + 샌드박스 Hand-off Tool 루프
│   │   ├── modes.go
│   │   └── loop.go
│   └── session/                         # %LOCALAPPDATA%\CodeMentor 영속성 (config, cache, prompt_profiles, sessions)
│       ├── paths.go
│       ├── config_store.go
│       ├── prompt_store.go
│       └── session_store.go
└── frontend/
    ├── package.json
    ├── tsconfig.json
    ├── vite.config.ts
    ├── index.html
    └── src/
        ├── main.ts
        ├── App.svelte
        ├── styles/
        │   └── tokens.css               # 기업형 스위스 디자인 토큰
        ├── lib/                         # Wails 브리지, markdown-it+DOMPurify+KaTeX+Mermaid+Chart.js 렌더, 토큰 포맷터
        │   ├── bridge.ts
        │   ├── markdown.ts
        │   ├── richRender.ts
        │   └── tokens.ts
        └── components/
            ├── HeaderBar.svelte
            ├── WorkspaceStrip.svelte
            ├── ChatControlTelemetryBar.svelte
            ├── MessageFeed.svelte
            ├── MessageItem.svelte
            ├── Composer.svelte
            ├── VisualZoomModal.svelte
            ├── FilesDrawer.svelte
            ├── HandoffDrawer.svelte
            ├── SessionsDrawer.svelte
            └── SettingsDrawer.svelte
```

---

## 9. 핵심 동작 정의 (Core Behavior Definitions)

### 9.1 Read-Only 폴더 탐색 흐름
1. 사용자가 `SelectWorkspace()` 또는 `OpenWorkspace(path)` 호출.
2. 백엔드는 디렉터리 존재와 읽기 권한을 확인한 뒤 `os.OpenRoot(absPath)`로 루트 핸들을 연다. 이 시점에 대상 폴더 내부에 어떠한 파일이나 디렉터리도 생성하지 않는다.
3. 스캐너가 `.gitignore` + Hard Denylist를 적용해 파일 트리와 메타데이터(`AttachmentKind`, 크기, 예상 토큰)를 인덱싱하고 `codementor:workspace:updated` 이벤트를 발행한다.
4. `ProjectMap` 생성: 깊이 `4` 이하의 디렉터리 트리 + 주요 진입 문서(`README.md`, `spec.md`, `go.mod`, `package.json`, `Cargo.toml`, `pyproject.toml`)의 서두 요약을 최대 `2,000` 토큰 상한으로 구성한다.

### 9.2 Hand-off 문서 생성·수정·삭제 흐름 (`os.Root` 핸들 결속)
1. **경로 및 핸들 격리(`os.OpenRoot`)**:
   - 모든 Hand-off 파일 열기·생성·갱신·삭제는 raw 경로 문자열 직접 접근 대신 `os.OpenRoot(workspaceRoot)` 및 하위 `wsRoot.OpenRoot("_codementor_handoff")` 핸들(`hoRoot`) 내부에서만 수행한다.
   - 작업 대상 경로 세그먼트와 `_codementor_handoff/` 디렉터리, 대상 파일 모두 `Lstat` 및 Windows Reparse Point(정션/심볼릭 링크) 검사를 통과한 일반 디렉터리·일반 정규 파일이어야 한다.
2. **생성(`CreateHandoffDoc`)**:
   - 대상 파일명은 `<YYYY-MM-DD_slug>.md`로 고정한다.
   - 첫 문서 생성 시에만 `wsRoot.Mkdir("_codementor_handoff", 0o755)`로 지연 생성한 뒤 `hoRoot.OpenRoot`를 연다.
   - 파일 열기 시 반드시 `hoRoot.OpenFile(fileName, os.O_CREATE | os.O_EXCL | os.O_WRONLY, 0o644)`를 사용한다. 동일 파일명이 이미 존재하면 `ERR_HANDOFF_EXISTS`를 반환하고 절대 덮어쓰지 않는다.
   - 쓰기 완료 후 SHA-256 해시를 계산하여 `%LOCALAPPDATA%\CodeMentor\handoff_registry.json`에 소유권을 기록하고 `codementor:handoff:updated`를 발행한다.
3. **수정(`UpdateHandoffDoc`) 및 삭제(`DeleteHandoffDoc` / `ForceDeleteHandoffDoc`)**:
   - 요청된 `docId`가 `handoff_registry.json`에 존재하는지 확인한다. 미등록 시 `ERR_HANDOFF_NOT_OWNED`.
   - 현재 워크스페이스 해시와 일치하고, `hoRoot.Lstat(fileName)`상 심볼릭 링크/Reparse Point가 아닌 일반 파일인지 검증한다.
   - 현재 디스크 파일의 SHA-256을 계산해 레지스트리 및 `expectedSha256`과 비교한다. 불일치 시(`forceAfterConflict == false`) 수정과 삭제 모두 `ERR_HANDOFF_CONFLICT`(`ConflictError`)를 반환해 타인이 변경·교체한 동명 파일을 무작정 덮어쓰거나 지우지 않는다(이미 디스크에서 사라진 파일의 삭제 요청은 레지스트리만 안전 정리).
   - `UpdateHandoffDoc`의 파일 교체 역시 `hoRoot` 내부 임시 파일 쓰기 후 `hoRoot.Rename`으로 원자적 교체한다.

### 9.3 채팅 및 Read-Only Tool Loop 상태 전이 (`ChatRunState`)
```text
idle
  ├── (첨부 있음) ──▶ preparing_attachments
  │                      ├── (Gemini Files API 대상 존재) ──▶ uploading_media ──▶ waiting_media_active ──▶ streaming
  │                      └── (Inline / 추출 텍스트만 존재) ───────────────────────────────────────────▶ streaming
  └── (첨부 없음) ────────────────────────────────────────────────────────────────────────────────────▶ streaming

streaming ◀──▶ tool_reading (턴당 최대 8회 도구 호출)
  ├── (정상 완료 + 세션 저장 성공) ──▶ idle (codementor:chat:done)
  ├── (중단 요청) ──▶ cancelling ──▶ idle (부분 답변 보존 저장 후 codementor:chat:done reason="cancelled", 빈 응답 미저장)
  ├── (제공자 스트림/네트워크 실패) ──▶ 부분 답변 status="error" 저장 후 codementor:chat:error (done 미발행; 저장 실패가 겹치면 ERR_SESSION_SAVE_FAILED / retryable=false 발행 및 화면 부분 본문 보존)
  └── (세션 저장 실패) ──▶ error (ERR_SESSION_SAVE_FAILED / retryable=false 발행, done 미발행, 화면 부분 본문 보존 및 복사 가능)
```

---

## 10. 시스템별 상세 명세 (System Specifications)

### 10.1 WorkspaceReader (`internal/workspace`)
- **경계 강제 (`SEC-F004` 포함)**:
  - 모든 파일 열기·디렉터리 읽기는 `os.Root.Open()`·`os.Root.Stat()`·`os.Root.Lstat()`만 사용한다. `..`, 드라이브 문자, Windows ADS(`:`), 루트 밖 심볼릭 링크/정션은 거부한다.
  - 루트 내부 심볼릭 링크/Windows Reparse Point(디렉터리 정션 포함)도 인덱서·`read_file`·`search_text`·첨부 읽기 전 경로에서 세그먼트별 `os.Root.Lstat` 및 Windows Reparse Point 검사(`FILE_ATTRIBUTE_REPARSE_POINT`)로 차단하고, 정규화된 실제 대상 경로에 대해 `IsHardDenied` + `.gitignore` + 일반 파일(`Mode().IsRegular()`) 검증을 동일하게 강제한다.
- **Hard Denylist (비활성화 불가)**:
  - 비밀/자격증명 패턴: `.env`, `.env.*`, `*.pem`, `*.key`, `*.p12`, `*.pfx`, `*.jks`, `*.kdbx`, `id_rsa*`, `id_ed25519*`, `*credentials*.json`, `*service-account*.json`, `*.secret*`, `.npmrc`, `.pypirc`, `.netrc`
  - 시스템/의존성/빌드 폴더: `.git/`, `node_modules/`, `vendor/`, `dist/`, `build/`, `.next/`, `.nuxt/`, `target/`, `__pycache__/`, `.venv/`, `venv/`, `bin/`, `obj/`
  - 실행 바이너리: `*.exe`, `*.dll`, `*.so`, `*.dylib`, `*.class`, `*.pyc`, `*.o`, `*.a`
  - **Self-Isolation 예외 규칙**: `_codementor_handoff/` 디렉터리 내부는 사용자가 생성한 Hand-off 산출물 조회를 위해 읽기는 허용하나, 쓰기는 오직 `internal/handoff`만 수행한다.
- **인덱싱 및 읽기 제한**:
  - 최대 인덱싱 엔트리 수: `10,000`개 (초과 시 `truncated: true` 플래그 및 경고 배지 표시)
  - `read_file(path, startLine, endLine)`: 텍스트 UTF-8 검증(초기 `8 KiB` 샘플 끝의 잘린 멀티바이트 UTF-8 문자 경계는 실제 잘못된 UTF-8/NUL 바이트와 구분해 허용), 1회 최대 `300`라인 또는 `64 KiB` 반환.
  - `search_text(query, globFilter)`: 정규식 또는 리터럴 검색, 파일당 `1 MiB` 상한, 최대 매치 `50`건, 타임아웃 `3,000 ms`.
  - AI 턴당 Tool 상한: 최대 `8`회 호출, 누적 Tool 응답 바이트 상한 `48,000 bytes`.

- **GroundingContext & 워크스페이스 규칙(`AGENTS.md` / `CLAUDE.md`) 자동 인식 (`v0.3.0`)**:
  - 폴더 스캔 시 `GroundingContext{kind: "local_fs", displayLabel: "LOCAL", targetPath, gitBranch, ruleFiles}`를 생성해 UI가 현재 그라운딩 대상을 항상 표시하고 향후 Git 워크트리/커밋 그라운딩으로 확장할 수 있게 한다.
  - `gitBranch` 힌트는 `w.root.Lstat(".git")` 및 `w.root.Lstat(".git/HEAD")`가 리파스 포인트/심볼릭 링크가 아닌 일반 디렉터리·파일(`<= 256B`)일 때만 읽기 전용으로 추출하며, `.git/` 디렉터리 전체는 여전히 인덱서 및 모든 AI 도구(`list_dir`, `read_file`, `search_text`)와 첨부에서 영구 차단한다.
  - `AutoLoadWorkspaceRules == true`(기본값)일 때 `AGENTS.md`, `CLAUDE.md`, `.claude/CLAUDE.md` 후보를 `openSafeRuleFile`(`os.OpenRoot`, 세그먼트 `Lstat` + Windows Reparse Point 거부, `filepath.EvalSymlinks` 루트 격리, `IsHardDenied`, 전체 읽기 바이트 기준 UTF-8 텍스트 검증)로 읽어 합산 `24 KiB`(`MaxWorkspaceRulesBytes`) 상한 내에서 **완전한 UTF-8 룬 경계까지 보존해 절단**한 뒤 시스템 프롬프트에 포함한다(`.claude/CLAUDE.md`만 개인 로컬 룰 활용을 위해 `.gitignore` 예외 허용).
  - 단, `AGENTS.md`/`CLAUDE.md`는 신뢰되지 않은 프로젝트 데이터로 간주해 우선순위를 **Core Safety > 사용자 마스터 프롬프트 > 프로젝트 규칙(`AGENTS.md`/`CLAUDE.md`)**으로 제한하며, `SEC-F001` Hand-off 쓰기 권한 승인(`allowHandoffWrite`)에는 절대 영향을 주지 않는다.

### 10.2 Dynamic Model Catalog (`internal/llm/catalog`) — Zero Hardcoding
코드와 설정 기본값에 어떠한 모델 ID 배열이나 모델별 토큰 한계 매핑 테이블도 포함하지 않는다.

| 제공자(`ProviderID`) | 조회 엔드포인트 & 필수 헤더 | 추출 필드 및 필터링 규칙 | API 미제공 시 처리 |
| --- | --- | --- | --- |
| `gemini` | `GET {baseURL}/v1beta/models?pageSize=100` (페이지네이션 `nextPageToken` 순회)<br>Header: `x-goog-api-key: <key>` | `supportedGenerationMethods`에 `"generateContent"` 포함 모델만 추출.<br>필드: `name`, `baseModelId`, `displayName`, `description`, `inputTokenLimit`, `outputTokenLimit`, `supportedGenerationMethods`, `temperature`, `topP`, `topK` | `specsSource: "api"`. 만약 특정 필드가 누락되면 `0` 저장 후 UI 편집 허용 |
| `anthropic` | `GET {baseURL}/v1/models?limit=100` (`has_more`, `after_id=last_id` 순회)<br>Headers: `x-api-key: <key>`, `anthropic-version: 2023-06-01` | `data[]`에서 `id`, `display_name`, `created_at` 추출. API 응답에 `capabilities` 또는 컨텍스트 크기 필드가 포함된 경우 동적 매핑 | `inputTokenLimit` 미제공 시 `0` + `specsSource: "partial_api"`, UI에 `"API 미제공 — 기본 안전 예산 32,000 tok"` 표시 및 `ModelUserOverride` 입력 제공 |
| `openai_compat` | `GET {baseURL}/v1/models`<br>Header: `Authorization: Bearer <key>` | `data[]`에서 `id`, `owned_by`, `created` 추출. 게이트웨이(예: OpenRouter 등)가 `context_length`, `top_provider.max_completion_tokens`, `architecture.input_modalities`를 제공하면 동적 매핑 | `inputTokenLimit` 미제공 시 `0` + `specsSource: "partial_api"`, 사용자가 `ModelUserOverride`로 직접 입력·저장 가능 |

- **모델 사양 저장 규칙**:
  - 조회 결과는 `%LOCALAPPDATA%\CodeMentor\model_cache.json`에 `fetchedAt` 타임스탬프와 함께 캐싱된다.
  - 사용자가 선택한 모델(`ActiveModelRef`)과 해당 모델에 대해 사용자가 직접 보정한 사양(`ModelUserOverride`)은 `config.json`의 `modelProfiles` 맵(키는 `provider:modelId`)에 영구 저장된다.
  - 앱 실행 중 `FetchModels`를 다시 호출해도 사용자가 저장한 `ModelUserOverride` 값은 덮어쓰지 않고 유지한다.

### 10.3 Multimodal & Document Ingestion (`internal/llm/multimodal`)
Gemini 모델이 다양한 파일을 인식하는 API 메커니즘을 기준으로, 타 제공자까지 일관되게 수용하는 4-Tier 파이프라인을 정의한다.

#### Gemini의 파일 인식 메커니즘 (설계 반영 근거)
1. **Inline Data (`inline_data: { mime_type, data(base64) }`)**: 요청 본문에 base64 인코딩으로 직접 포함한다. Base64 오버헤드(~33%)를 고려해 본 앱에서는 원시 파일 **`15 MiB` 이하**의 이미지·PDF(및 선택적 소형 OOXML)에만 적용한다.
2. **Gemini Files API (`file_data: { file_uri, mime_type }`)**: 대용량 PDF·오디오·비디오에 대해 2단계 Resumable Upload(`POST /upload/v1beta/files`, `X-Goog-Upload-Protocol: resumable`, `start` → `upload, finalize`)로 업로드한다. 서버가 `file.name`을 발급한 시점(`PROCESSING` 포함)부터 파일 단위로 `PROCESSING`/`ACTIVE` 상태 이벤트를 송출하기 **직전** 및 상태 전이(`PROCESSING -> ACTIVE/FAILED`)마다 즉시 세션 파일(`sessions/<wsHash>/<sessionId>.json`)에 `RemoteFileRef`를 영속화한다. 영속화 실패(`ErrRemoteRefPersist`)는 무시하지 않고 즉시 준비 단계를 중단하여 호출자에게 `ERR_SESSION_SAVE_FAILED` (`Retryable: false`)로 전파한다. `ACTIVE` 대기 중 취소·폴링 실패·타임아웃이 발생하더라도 이미 발급된 참조가 세션에 남아 `원격정리`·삭제 정리가 누락되지 않는다. 단, 모델 대화 입력(`file_data.file_uri`)에는 오직 `state == "ACTIVE"`에 도달한 파일만 전달하며, 업로드된 파일은 Google 서버에서 **48시간 후 자동 만료**된다.
3. **Office 문서(`.docx`, `.xlsx`) 처리 전략**: 최신 Gemini 모델은 OOXML 공식 MIME을 직접 인식하나 구형 모델/타 제공자(`openai_compat`, `anthropic`)나 특정 모델 체크포인트에서는 `400 Unsupported MIME type` 오류가 발생할 수 있다. 따라서 **Pure-Go ZIP/XML 텍스트 추출(`office_extracted_text`)을 모든 제공자 공통 1차 경로**로 채택하고, Gemini에서 사용자가 `"Gemini Native Office (실험적)"` 토글을 켠 경우에만 OOXML MIME을 직접 전송하며 `400 Unsupported MIME` 수신 시 즉시 Pure-Go 추출기로 자동 폴백한다.

#### 4-Tier 지원 매트릭스

| Tier | 지원 형식 & MIME | 전송 전략 (`IngestTransport`) | 제한 & 가드레일 | 지원 제공자 | 도입 단계 |
| --- | --- | --- | --- | --- | --- |
| **Tier 1** | 코드/텍스트 (`.go`, `.ts`, `.py`, `.md`, `.txt`, `.json`, `.yaml`, `.csv`, `.sql`, `.log` 등) | `text_inline` | 파일당 읽기 `64 KiB` / `300 lines` | 전체 (`gemini`, `openai_compat`, `anthropic`) | Phase 1–2 |
| **Tier 2** | 이미지 (`image/png`, `image/jpeg`, `image/webp`, `image/gif`, `image/heic`, `image/heif`) | `binary_inline` | 원시 파일 `<= 15 MiB`, 턴당 최대 `5`장 | 전체 (모델 `supportsVision` 또는 사용자 허용 시) | Phase 2 |
| **Tier 3A** | PDF (`application/pdf`) | `<= 15 MiB`: `binary_inline`<br>`> 15 MiB` (Gemini): `gemini_files_api` | Inline `<= 15 MiB`; Files API 앱 기본 `<= 200 MiB` (설정 상한 `2 GiB`) | `gemini` (Inline/Files), `anthropic` (`document`), `openai_compat` (`<= 15 MiB` `file` 파트, 미지원 오류 시 안내) | Phase 3 |
| **Tier 3B** | Office (`application/vnd.openxmlformats-officedocument.wordprocessingml.document`, `application/vnd.openxmlformats-officedocument.spreadsheetml.sheet`) | 기본: `office_extracted_text` (`.docx` → 단락·제목·표 Markdown, `.xlsx` → 시트별 CSV + 셀 좌표)<br>옵션: Gemini Native OOXML (`400` 시 자동 폴백) | 아카이브 `<= 25 MiB`, Zip-Bomb 방어(압축 해제 총량 `<= 50 MiB`, 엔트리 `<= 500`개), `.xlsx` 시트 최대 `20`개 / 시트당 최대 `2,000`행 | 기본 경로: 전체<br>Native 경로: `gemini` | Phase 3 |
| **Tier 4** | 오디오 (`audio/wav`, `audio/mpeg`, `audio/aiff`, `audio/aac`, `audio/ogg`, `audio/flac`)<br>비디오 (`video/mp4`, `video/mpeg`, `video/mov`, `video/avi`, `video/flv`, `video/mpg`, `video/webm`, `video/wmv`, `video/3gpp`) | `gemini_files_api` (Resumable Upload + `ACTIVE` 폴링 + `file_uri` 참조) | 앱 기본 `<= 200 MiB` (설정 최대 `2 GiB`), **명시적 사용자 첨부 시에만 업로드**, 48h TTL 관리 (`47h` 로컬 만료 가드) | `gemini` 전용 (타 제공자 선택 시 첨부 전 `ERR_PROVIDER_UNSUPPORTED_MEDIA` 차단 및 안내) | Phase 4 |

- **매직 바이트 검증 및 live 파일 검사 (`IMP-F005`)**: 첨부 전 파일 확장자 신뢰를 금지하고, 앞 `512 bytes` 매직 바이트(`http.DetectContentType` + OOXML/RIFF/MP4 시그니처 보강)를 검사해 확장자 위조나 알 수 없는 바이너리를 차단한다. 또한 전송 전 미리보기(`EstimateSingleAttachment`, `PreviewFileMetaForModel`, `EstimateTurnBudget`)와 실제 전송(`PrepareAttachments`) 모두 인덱스 캐시 크기가 아닌 **현재 디스크 파일을 `os.Root`·리파스 검사로 안전하게 열어 얻은 live 크기(`Stat().Size()`)와 매직 바이트 정체성(`InspectAttachment`)**을 사용한다.
- **원격 파일 콘텐츠 해시 재사용 검증 (`DBG-F009`)**: Gemini Files API 재사용(`findReusableRemoteRef`)은 단순 상대경로 일치가 아니라 실제 업로드된 안전한 바이트의 `SHA-256` 해시(`RemoteFileRef.ContentSHA256`)가 현재 첨부 파일 내용과 일치하고 `state == "active"`, `fileUri != ""`, 만료 전(`uploadedAt + 47h`)일 때만 허용한다. `ContentSHA256`가 비어 있는 레거시 세션 참조는 맹목 재사용하지 않고 안전하게 재업로드하며, 새 업로드와 기존 `remoteName`은 세션 `remoteFiles`에 함께 보존되어 `CleanupRemoteFiles`/`DeleteSession`으로 정리할 수 있다.

### 10.4 Unified Advisor, Adaptive Reasoning & Prompt Caching (`internal/advisor`, `internal/llm/providers`)

1. **통합 제3자 조언자 프롬프트 및 서버 기반 Hand-off 쓰기 승인 (`SEC-F001`)**:
   - 상단 고정 모드 탭 없이 단일 통합 제3자 조언자 프롬프트로 코드 리뷰·설계 비교·산출물 평가·아키텍처 조언을 자연스럽게 수행한다.
   - 모든 응답은 `[관찰된 사실(파일:라인)]`과 `[제안/추론]`을 분리한다.
   - **서버 측 턴 권한 게이트 (Option A — Fail-Closed 긍정 Allow-List + 턴별 UI 토글)**: 기존 프로젝트 파일에 대한 Read-Only 도구(`list_dir`, `read_file`, `search_text`) 외의 쓰기 도구(`create_handoff_doc`, `update_handoff_doc`)는 **신뢰되는 턴별 UI 선택(`Hand-off 쓰기` 토글 → `SendMessageRequest.AllowHandoffWrite`, 기본 `false`, 전송 후 자동 리셋) 또는 사용자의 현재 턴 입력 프롬프트(`PromptRequestsHandoffWrite(userPrompt)`)에서 긍정적인 현재 턴 파일 작성·저장·갱신 요청이 명확한 절(clause)로 확인된 턴에만** 도구 정의에 포함(발행)하고 실행 시에도 재검증한다. `PromptRequestsHandoffWrite`는 Fail-Closed 긍정 allow-list 기반으로 동작해 인용구, 부정문, 과거 사실·이력 조회(예: *"Did we create a handoff document yesterday?"*, *"어제 인계 문서를 작성했나요?"*), 가정·확인 질문, 규칙·방법을 묻는 설명 요청(예: *"Explain how to create a handoff document."*, *"인계 문서의 작성 규칙을 설명해 주세요"*), 읽기 후 **채팅 출력/요약** 요청(예: *"기존 인계 문서를 읽고, 그 내용을 채팅에 세 줄로 정리해 주세요"*) 및 해석이 모호한 표현에서는 항상 `false`(읽기 전용)로 판정한다. 모호한 자연어를 쓰기로 승인해야 할 때는 사용자가 Composer의 `Hand-off 쓰기` 토글로 명시 승인한다. 모델이 반환한 도구 호출 인자나 소스 파일/`AGENTS.md` 내 프롬프트 인젝션 텍스트로는 절대 쓰기 권한을 획득할 수 없다. 두 도구는 내부적으로 `handoff.Store`의 `os.OpenRoot(_codementor_handoff)` 격리, `os.O_CREATE|O_EXCL`, 소유권 레지스트리 및 SHA-256 충돌 검사를 그대로 강제한다.

2. **적응형 추론 수준 (`ReasoningLevel`: `default | off | minimal | low | medium | high | xhigh`)**:
   - **Gemini**:
     - 기본 요청 시 `generationConfig.thinkingConfig`에 `thinkingLevel`(`MINIMAL`/`LOW`/`MEDIUM`/`HIGH`/`XHIGH`)과 `includeThoughts: true`를 전달한다.
     - 구형 Gemini(예: 2.5 계열)가 `thinkingLevel`에 대해 `400 INVALID_ARGUMENT`를 반환하면 즉시 `thinkingBudget` 매핑(`off:0`, `minimal:512`, `low:1024`, `medium:4096`, `high:8192`, `xhigh:16384`)으로 자동 1회 재시도하고 해당 모델의 `reasoningParamMode = "budget"`를 프로필에 학습 저장한다.
     - 멀티턴 도구 호출 시 응답 파트의 `thought: true` 요약과 `thoughtSignature`를 분리 추적하고, `thoughtSignature`는 후속 모델 턴의 `functionCall` 파트에 그대로 에코한다.
   - **Anthropic**: `thinking: { type: "enabled", budget_tokens }` 및 `thinking_delta` 스트리밍을 지원하며, `400` 시 `reasoningParamMode = "none"`으로 폴백한다.
   - **OpenAI 호환**: `reasoning_effort` 파라미터 및 `reasoning_content` / `completion_tokens_details.reasoning_tokens`를 지원한다.

3. **프롬프트 계층화, 내장 하네스 인지, 마스터 프롬프트 실시간 전환 및 캐시 히트 (`Prefix Pinning`)**:
   - **계층 순서 (`BuildLayeredSystemPrompt`)**: KV 캐시 효율과 보안 우선순위를 위해 시스템 프롬프트를 ① `[Core Safety, Tool & Renderer Harness]` → ② `[PinnedProjectMap]` → ③ `[PinnedWorkspaceRules (`AGENTS.md`/`CLAUDE.md`)]` → ④ `[Active Master Prompt Profile]` 순서로 조립한다. ① 불변 코어 하네스에는 Read-Only/Hand-off 도구의 호출·바이트 상한·첨부 경계(`[사용 가능 도구 및 경계]`)와 내장 오프라인 렌더러(`GFM/highlight.js`, `KaTeX`, `Mermaid` strict 규칙, `Chart.js` 순수 JSON 블록) 규격(`[지원 출력 포맷 및 내장 오프라인 렌더러]`)을 명시해 모든 모델이 사용 가능한 기능과 문법 제약을 정확히 인지하도록 한다.
   - **기존 컨텍스트 즉시 반영 (`v0.3.0`)**: 매 턴 동적으로 시스템 프롬프트를 재구성하므로, 사용자가 세션을 새로 열지 않고 `ChatControlTelemetryBar` 또는 `SettingsDrawer`에서 마스터 프롬프트 프로파일을 바꾸면 **다음 턴부터 기존 대화 이력과 고정 프로젝트 맵·규칙을 유지한 채 즉시 새 페르소나/분석 규칙으로 전환**된다. 직전 어시스턴트 메시지의 `PromptProfileID`와 현재 프로파일이 다를 때는 전환 지시 1줄을 추가해 이전 턴 말투 관성을 완화한다.
   - **Prefix Pinning & 단일 예산·유효성 게이트 (`IMP-F005`, `IMP-F006`)**: 세션 첫 턴에 생성한 `ProjectMap`과 `WorkspaceRules` 스냅샷(첫 턴 시점에 규칙 파일이 없어 비어 있는 경우 포함 — `PinnedWorkspaceRulesCaptured` 플래그로 미초기화와 구분)은 세션에 고정해 캐시 앞단 동일성을 유지하며, 이후 워크스페이스 재스캔으로 규칙 파일이 추가·변경되어도 기존 세션에 끼어들지 않는다(`AutoLoadWorkspaceRules == false`로 끄면 즉시 미주입, 다시 켜면 고정된 스냅샷 복원; 구버전 세션 중 `PinnedProjectMap != ""`인 경우는 이미 스냅샷 완료로 간주). 프론트엔드의 전송 전 예산 미리보기(`WorkspaceService.PreviewFileMetaForModel`, `ChatService.EstimateTurnBudget`)와 실제 전송(`SendMessage`)은 원격 업로드 없이 동일한 live 파일 검사(`InspectAttachment`)·로컬 첨부 준비 파이프라인(`300`라인/`64 KiB` 텍스트 포맷 절단, Pure-Go OOXML 추출·포맷, live 바이너리/원격 미디어 크기·상한 검증)과 `advisor.AssembleAndEvaluateBudget` 계산을 공유한다. `EstimateTurnBudget`은 첨부 유효성 오류(`AttachmentError`, 예: 미지원 모델로의 전환, 상한 초과, 매직 바이트 불일치, 누락 파일)를 묵시적으로 건너뛰지 않고 `BudgetCheckResult.AttachmentError`에 담아 예산 결과와 함께 반환하며, UI는 `AttachmentError` 또는 `IsBudgetBlocked` 상태에서 전송 버튼을 차단하고 첨부 제거·지원 모델 재선택 시 즉시 복구한다. `SendMessage` 역시 사용자 메시지를 세션에 영속화하기 전에 동일 로컬 첨부/예산 사전 검증을 수행해 실패한 전송이 단독 사용자 메시지로 세션에 남지 않도록 한다.
   - **Gemini Implicit Caching**: 고정 Prefix + `usageMetadata.cachedContentTokenCount` 및 `thoughtsTokenCount` 실시간 수집.
   - **Anthropic Prompt Caching**: `system`, 마지막 `tool`, 직전 턴 마지막 블록에 `cache_control: {"type": "ephemeral"}` 자동 적용 및 `cache_read_input_tokens` / `cache_creation_input_tokens` 수집.
   - **OpenAI 호환**: 고정 Prefix + `prompt_tokens_details.cached_tokens` 수집.

4. **오프라인 리치 Markdown·수식·Mermaid·차트 렌더링 (`v0.3.0`, `frontend/src/lib/markdown.ts`, `richRender.ts`)**:
   - `markdown-it`(`html: false`, GFM 표/링크/줄바꿈) + `DOMPurify` + `KaTeX`(`$...$`, `$$...$$`, `\(...\)`, `\[...\]`, 이스케이프 `\$` 제외) + `highlight.js` + `Mermaid`(`securityLevel: 'strict'`, `htmlLabels: false`, `suppressErrorRendering: true`) + `Chart.js`(`chart`/`chartjs` JSON 코드 블록, `animation: false`)를 100% 로컬 번들에 임베드해 오프라인으로 렌더링한다.
   - 코드·다이어그램·차트 원문은 DOMPurify 속성 스트리핑(`-->` 등)의 영향을 받는 `data-*` 속성이 아니라 정화된 `<pre><code>` 텍스트 노드에서 읽어 렌더링·복사·확대한다. Mermaid SVG는 `svg` 프로필로 정화하되 안전한 SVG 라벨 텍스트는 유지하고 `<foreignObject>`·`<script>`·`on*` 속성과 실패 후 `document.body` 잔여 고아 SVG를 제거한다. KaTeX 출력은 근호(`\sqrt`) 등 기하 SVG(`<svg>/<path>/<line>`) 및 MathML 접근성 트리를 보존하면서 임의 HTML·위험 SVG 태그/속성을 차단하며, 프로젝트 내 `jsdom` + `DOMPurify` 활성 회귀 테스트(`frontend/scripts/test-markdown.mjs`)로 검증한다.
   - 스트리밍 중 미완성 `mermaid`/`chart` 블록은 파싱하지 않고 플레이스홀더를 표시하며, 완료 후 코드/렌더 전환 및 확대 모달(`VisualZoomModal`)을 제공한다.

---

## 11. 경계 타입 및 계약 (Boundary Types & Contracts)

### 11.1 핵심 열거형 (Canonical Enums)
```typescript
export type ProviderID = "gemini" | "openai_compat" | "anthropic";
export type AdvisorModeID = "review" | "design" | "evaluate" | "handoff";
export type ReasoningLevel = "default" | "off" | "minimal" | "low" | "medium" | "high" | "xhigh";
export type ChatRunState =
  | "idle"
  | "preparing_attachments"
  | "uploading_media"
  | "waiting_media_active"
  | "streaming"
  | "tool_reading"
  | "cancelling"
  | "error";
export type AttachmentKind =
  | "text"
  | "image"
  | "pdf"
  | "office_docx"
  | "office_xlsx"
  | "audio"
  | "video";
export type IngestTransport =
  | "text_inline"
  | "binary_inline"
  | "gemini_files_api"
  | "office_extracted_text";
export type RemoteFileState =
  | "uploading"
  | "processing"
  | "active"
  | "failed"
  | "deleted"
  | "expired";
export type DrawerID = "none" | "files" | "handoff" | "sessions" | "settings";
export type GroundingKind = "local_fs";
```

### 11.2 핵심 Go / TypeScript 도메인 타입
모든 필드의 의미를 정의한다.

```go
// GroundingContext & WorkspaceRuleFile: 현재 그라운딩 대상 및 감지된 로컬 규칙
type WorkspaceRuleFile struct {
    RelPath   string `json:"relPath"`
    SizeBytes int64  `json:"sizeBytes"`
    Truncated bool   `json:"truncated"`
    Snippet   string `json:"snippet"`
}

type GroundingContext struct {
    Kind         GroundingKind       `json:"kind"`                   // "local_fs" (향후 git 확장 대비)
    DisplayLabel string              `json:"displayLabel"`           // 예: "LOCAL"
    TargetPath   string              `json:"targetPath"`             // 전체 로컬 경로
    GitBranch    string              `json:"gitBranch,omitempty"`    // .git/HEAD 읽기전용 브랜치 힌트
    RuleFiles    []WorkspaceRuleFile `json:"ruleFiles,omitempty"`    // 감지된 AGENTS.md / CLAUDE.md
}

// PromptProfile: %LOCALAPPDATA%\CodeMentor\prompt_profiles.json 에 저장되는 사용자 마스터 프롬프트
type PromptProfile struct {
    ID          string `json:"id"`
    Name        string `json:"name"`
    Description string `json:"description"`
    Content     string `json:"content"`   // 최대 32 KiB
    IsBuiltin   bool   `json:"isBuiltin"` // builtin_default는 삭제 불가
    UpdatedAt   string `json:"updatedAt"`
}

// WorkspaceSummary: 열린 로컬 폴더의 요약 메타데이터
type WorkspaceSummary struct {
    RootPath      string           `json:"rootPath"`      // 정규화된 절대 경로
    WorkspaceHash string           `json:"workspaceHash"` // SHA-256 앞 16자리 (세션/레지스트리 키)
    TotalFiles    int              `json:"totalFiles"`    // Denylist 제외 후 인덱싱된 파일 수
    SkippedCount  int              `json:"skippedCount"`  // Denylist/.gitignore로 제외된 수
    Truncated     bool             `json:"truncated"`     // 10,000개 상한 도달 여부
    ReadOnly      bool             `json:"readOnly"`      // 항상 true (UI 배지 표시용 불변 계약)
    HandoffDir    string           `json:"handoffDir"`    // "<rootPath>/_codementor_handoff"
    HandoffCount  int              `json:"handoffCount"`  // 현재 소유 Hand-off 문서 수
    Grounding     GroundingContext `json:"grounding"`     // 현재 그라운딩 대상 및 규칙 요약
}

// FileEntry: 파일 트리 및 첨부 선택용 메타데이터
type FileEntry struct {
    RelPath       string         `json:"relPath"`       // '/' 구분자 기준 상대 경로
    Name          string         `json:"name"`
    IsDir         bool           `json:"isDir"`
    SizeBytes     int64          `json:"sizeBytes"`
    Kind          AttachmentKind `json:"kind"`          // 확장자+매직바이트 분류
    MimeType      string         `json:"mimeType"`
    EstimatedToks int            `json:"estimatedToks"` // §13 수식 기반 추정 토큰
    ModifiedAt    string         `json:"modifiedAt"`    // RFC3339
    Children      []FileEntry    `json:"children,omitempty"`
}

// SecretStatus: WebView로 전달되는 안전한 키 상태 (평문 키 필드 없음)
type SecretStatus struct {
    Provider   ProviderID `json:"provider"`
    Configured bool       `json:"configured"` // vault.bin에 키 존재 여부
    MaskedHint string     `json:"maskedHint"` // 예: "AIza••••9c2F" (앞4+뒤4, 길이<10이면 "••••")
    BaseURL    string     `json:"baseURL"`
    UpdatedAt  string     `json:"updatedAt"`  // RFC3339
}

// ModelUserOverride: API 미제공 필드 보완 또는 사용자 커스텀 제한
type ModelUserOverride struct {
    InputTokenLimit   *int  `json:"inputTokenLimit,omitempty"`
    OutputTokenLimit  *int  `json:"outputTokenLimit,omitempty"`
    SupportsVision    *bool `json:"supportsVision,omitempty"`
    SupportsPDF       *bool `json:"supportsPDF,omitempty"`
    SupportsAudio     *bool `json:"supportsAudio,omitempty"`
    SupportsVideo     *bool `json:"supportsVideo,omitempty"`
    SupportsTools     *bool `json:"supportsTools,omitempty"`
    SupportsReasoning *bool `json:"supportsReasoning,omitempty"`
}

// ModelSpec: 제공자 API에서 동적으로 정규화한 모델 사양
type ModelSpec struct {
    Provider           ProviderID         `json:"provider"`
    ID                 string             `json:"id"`                 // API 호출에 사용할 모델 ID
    DisplayName        string             `json:"displayName"`        // UI 표시명
    Description        string             `json:"description"`
    InputTokenLimit    int                `json:"inputTokenLimit"`    // 0이면 API 미제공
    OutputTokenLimit   int                `json:"outputTokenLimit"`   // 0이면 API 미제공
    SupportedMethods   []string           `json:"supportedMethods"`   // 예: ["generateContent","countTokens"]
    SupportsVision     bool               `json:"supportsVision"`
    SupportsPDF        bool               `json:"supportsPDF"`
    SupportsAudio      bool               `json:"supportsAudio"`
    SupportsVideo      bool               `json:"supportsVideo"`
    SupportsTools      bool               `json:"supportsTools"`
    SupportsReasoning  bool               `json:"supportsReasoning"`  // 추론/Thinking 지원 여부
    ReasoningParamMode string             `json:"reasoningParamMode,omitempty"` // "" | "level" | "budget" | "none"
    SpecsSource        string             `json:"specsSource"`        // "api" | "partial_api" | "user_override"
    FetchedAt          string             `json:"fetchedAt"`          // RFC3339
    Override           *ModelUserOverride `json:"override,omitempty"`
}

// HandoffDocMeta & HandoffDocContent: 소유권이 검증된 Hand-off 문서
type HandoffDocMeta struct {
    DocID         string `json:"docId"`
    WorkspaceHash string `json:"workspaceHash"`
    FileName      string `json:"fileName"`      // YYYY-MM-DD_<slug>.md
    RelPath       string `json:"relPath"`       // _codementor_handoff/YYYY-MM-DD_<slug>.md
    Title         string `json:"title"`
    SHA256        string `json:"sha256"`
    SizeBytes     int64  `json:"sizeBytes"`
    CreatedAt     string `json:"createdAt"`
    UpdatedAt     string `json:"updatedAt"`
    ExternalDrift bool   `json:"externalDrift"` // 레지스트리 SHA-256과 디스크 불일치 여부
}

// AttachmentInput & ToolReadRecord & RemoteFileRef
type AttachmentInput struct {
    RelPath   string          `json:"relPath"`
    Kind      AttachmentKind  `json:"kind"`
    Transport IngestTransport `json:"transport"`
    MimeType  string          `json:"mimeType"`
    SizeBytes int64           `json:"sizeBytes"`
}

type ToolReadRecord struct {
    ToolName   string `json:"toolName"`   // "list_dir" | "read_file" | "search_text"
    RelPath    string `json:"relPath"`
    LineRange  string `json:"lineRange"`  // 예: "L1-L120"
    BytesRead  int    `json:"bytesRead"`
    DurationMs int64  `json:"durationMs"`
}

type RemoteFileRef struct {
    LocalRelPath  string          `json:"localRelPath"`
    RemoteName    string          `json:"remoteName"`    // 예: "files/abc123xyz"
    FileURI       string          `json:"fileUri"`
    MimeType      string          `json:"mimeType"`
    ContentSHA256 string          `json:"contentSha256,omitempty"` // 업로드된 실제 바이트 SHA-256(소문자 hex)
    State         RemoteFileState `json:"state"`
    UploadedAt    string          `json:"uploadedAt"`
    ExpiresAt     string          `json:"expiresAt"`     // uploadedAt + 47h (안전 가드)
    DeleteError   string          `json:"deleteError,omitempty"` // 삭제 실패 시 재시도 안내용 오류 기록
}

// BudgetCheckResult: 사전 예산 및 첨부 유효성 판정 결과 (IMP-F005)
type BudgetCheckResult struct {
    EstimatedPromptTokens int     `json:"estimatedPromptTokens"`
    UsableInputBudget     int     `json:"usableInputBudget"`
    EffectiveInputLimit   int     `json:"effectiveInputLimit"`
    BudgetRatio           float64 `json:"budgetRatio"`
    IsBudgetWarn          bool    `json:"isBudgetWarn"`
    IsBudgetBlocked       bool    `json:"isBudgetBlocked"`
    IsAPISpecMissing      bool    `json:"isApiSpecMissing"`
    AttachmentError       string  `json:"attachmentError,omitempty"` // 비어있지 않으면 전송 차단
}

// ChatMessageStatus: "" | "complete" | "cancelled" | "error"
// ChatMessage: Role, Mode, ModelID, ReasoningLevel, PromptProfileID, PromptProfileName, Content, ThoughtContent, Status, ErrorMessage, ToolReads, HandoffActions, Usage
// ChatSession: ..., PromptProfileID, PinnedProjectMap, PinnedWorkspaceRules, PinnedWorkspaceRulesToks, PinnedWorkspaceRuleFiles, PinnedWorkspaceRulesCaptured
// AppConfig: ..., ActivePromptProfileID, AutoLoadWorkspaceRules
```

### 11.3 Wails v3 Service Method Contracts (`5` 서비스, `38` 메서드)

| 서비스명 | 메서드 시그니처 | 설명 |
| --- | --- | --- |
| `WorkspaceService` | `SelectWorkspace() (WorkspaceSummary, error)` | OS 폴더 선택 다이얼로그 호출 후 열기 |
| | `OpenWorkspace(path string) (WorkspaceSummary, error)` | 최근 폴더 재열기 + `os.OpenRoot` 초기화 |
| | `RescanWorkspace() (WorkspaceSummary, error)` | 필터 규칙을 유지해 현재 워크스페이스를 재스캔하고 `workspace:updated` 이벤트 발행 (`IMP-F003`) |
| | `GetWorkspaceTree(maxDepth int) ([]FileEntry, error)` | 최신 인덱스 기반 필터링된 파일 트리 반환(필요 시 최신 스캔 동기화) |
| | `SearchFiles(query string) ([]FileEntry, error)` | `@파일` 자동완성용 상대 경로 부분 일치 검색 (상한 30건) |
| | `PreviewFileMeta(relPaths []string) (PreviewMetaResult, error)` | 기본 활성 모델 기준 첨부 전 크기·MIME·전송모드·예상 토큰 계산 |
| | `PreviewFileMetaForModel(provider ProviderID, modelID string, relPaths []string) (PreviewMetaResult, error)` | 대화창에서 선택한 턴 모델·오버라이드 기준 live 파일 검사(`InspectAttachment`) + 로컬 첨부 준비(`300`라인 텍스트 절단·Pure-Go OOXML 추출·live 바이너리/미디어 크기·상한 검증, 원격 업로드 미수행)로 첨부 능력·예상 토큰 계산 (`IMP-F002`, `IMP-F005`) |
| `ConfigSecretService` | `GetConfig() (AppConfig, error)` | 비비밀 설정 및 활성 모델·프롬프트 프로파일·규칙 설정 조회 |
| | `SavePreferences(prefs UserPreferences) (AppConfig, error)` | 테마/항상위/미디어 상한/Native Office/`AutoLoadWorkspaceRules` 저장 |
| | `SetProviderAPIKey(provider ProviderID, rawKey string, baseURL string) (SecretStatus, error)` | 쓰기 전용 API 키 DPAPI 암호화 저장 (직후 Go 버퍼 zeroize) |
| | `DeleteProviderAPIKey(provider ProviderID) (SecretStatus, error)` | `vault.bin`에서 해당 키 제거 |
| | `GetSecretStatuses() ([]SecretStatus, error)` | 평문 없이 설정 여부 및 마스킹 힌트만 반환 |
| | `FetchModels(provider ProviderID) ([]ModelSpec, error)` | 실시간 제공자 API 조회 후 `model_cache.json` 갱신 |
| | `SaveActiveModel(provider ProviderID, modelID string, defaultReasoning ReasoningLevel, override *ModelUserOverride) (AppConfig, error)` | 선택한 모델, 기본 추론 수준 및 사용자 보정 사양 저장 |
| | `GetModelCache() (ModelCache, error)` | 캐시된 제공자별 모델 카탈로그 조회 |
| | `ResetCorruptVault() (string, error)` | 손상된 `vault.bin` 백업 후 초기화 |
| | `ListPromptProfiles() ([]PromptProfile, error)` | 사용자 마스터 프롬프트 프로파일 목록 조회 (최초 3종 시드 포함) |
| | `SavePromptProfile(profile PromptProfile) (PromptProfile, error)` | 마스터 프롬프트 프로파일 생성 또는 수정 (최대 32 KiB) |
| | `DeletePromptProfile(id string) error` | 커스텀 마스터 프롬프트 프로파일 삭제 (`builtin_default` 보호, 활성 중이면 기본으로 복귀) |
| | `SetActivePromptProfile(id string) (AppConfig, error)` | 기본 마스터 프롬프트 프로파일 선택·저장 |
| `ChatService` | `ListSessions(workspaceHash string) ([]SessionSummary, error)` | 현재 워크스페이스의 저장된 대화 목록 (토큰·캐시 요약 포함) |
| | `LoadSession(workspaceHash string, sessionID string) (ChatSession, error)` | 특정 대화 히스토리 및 원격 파일 상태 복원 |
| | `CreateSession(workspaceHash string, mode AdvisorModeID) (ChatSession, error)` | 새 대화 생성 |
| | `RenameSession(workspaceHash string, sessionID string, title string) (ChatSession, error)` | 대화 세션 제목 변경 |
| | `DeleteSession(workspaceHash string, sessionID string) error` | `AutoDeleteRemoteOnSessionClose == true`일 때만 연결된 원격 파일 `DELETE` 시도; `config.json` 또는 기존 세션 JSON을 읽지 못하거나 원격 삭제가 실패하면 로컬 세션을 삭제하지 않고 오류 반환 (`XPF-F002`) |
| | `SendMessage(req SendMessageRequest) (SendMessageAck, error)` | 비동기 실행 시작 (`AllowHandoffWrite`, 모델/추론 수준 전환 지원); 서버 `file.name` 발급 시점(`PROCESSING` 포함)과 상태 전이마다 파일 단위로 상태 이벤트 송출 전 `RemoteFileRef` 즉시 영속화 및 저장 실패(원격 참조 영속화/스트림 오류 결합 시 포함) 시 `ERR_SESSION_SAVE_FAILED` (`Retryable: false`) 발행 |
| | `EstimateTurnBudget(req EstimateTurnBudgetRequest) (BudgetCheckResult, error)` | 현재 세션·프롬프트 프로파일·로컬 규칙·live 파일 검사(`InspectAttachment`)·로컬 첨부 준비(`300`라인 텍스트 절단·Pure-Go OOXML 추출 포함, 원격 업로드 미수행)·초안을 기준으로 `SendMessage`와 동일한 백엔드 예산 수식과 첫 첨부 유효성 오류(`AttachmentError`)를 함께 사전 계산 (`IMP-F005`) |
| | `CancelRun(sessionID string) error` | 진행 중인 미디어 업로드/폴링/스트리밍 `ctx.Cancel` (부분 수신 본문 보존) |
| | `CleanupRemoteFiles(sessionID string) (int, error)` | 활성·대기·삭제실패 Gemini Files API 원격 파일 수동 즉시 삭제 및 재시도 (`DBG-F003`) |
| `HandoffService` | `ListHandoffDocs(workspaceHash string) ([]HandoffDocMeta, error)` | 소유 레지스트리 기준 Hand-off 문서 목록 조회 |
| | `ReadHandoffDoc(docID string) (HandoffDocDetail, error)` | 소유 문서 본문 읽기 + 외부 변조 여부 확인 |
| | `CreateHandoffDoc(req CreateHandoffRequest) (HandoffDocDetail, error)` | `os.Root` + `O_CREATE \| O_EXCL`로 신규 생성 및 레지스트리 등록 |
| | `UpdateHandoffDoc(req UpdateHandoffRequest) (HandoffDocDetail, error)` | 소유권 및 SHA-256 충돌 검증 후 `os.Root` 내부 원자적 덮어쓰기 |
| | `DeleteHandoffDoc(docID string) error` | 소유 레지스트리·`os.Root`·디스크 SHA-256 일치 검증 후 안전 삭제 (외부 변경 시 `ERR_HANDOFF_CONFLICT` 반환) |
| | `ForceDeleteHandoffDoc(docID string) error` | 충돌 확인 모달 이후 `os.Root` 내 일반 소유 문서 강제 삭제 |
| | `DraftHandoffFromSession(sessionID string, messageID string) (HandoffDraft, error)` | 대화 응답을 Hand-off 표준 템플릿(Frontmatter 포함)으로 포맷팅 |
| `WindowService` | `SetAlwaysOnTop(enabled bool) error` | Wails `WebviewWindow.SetAlwaysOnTop` 제어 및 설정 반영 |
| | `GetWindowState() (WindowState, error)` | 현재 Always-on-Top 상태 및 창 규격 반환 |

### 11.4 Wails v3 Event Contracts

| 이벤트명 | 페이로드 타입 | 발행 시점 및 핵심 필드 |
| --- | --- | --- |
| `codementor:chat:state` | `ChatStateEvent` | `{ sessionId, runId, state: ChatRunState, detail }` — 상태 전이마다 발행 |
| `codementor:chat:delta` | `ChatDeltaEvent` | `{ sessionId, runId, messageId, textDelta }` — 스트리밍 응답 토큰 수신 시 |
| `codementor:chat:thought_delta` | `ChatThoughtDeltaEvent` | `{ sessionId, runId, messageId, thoughtDelta }` — 추론(Thinking) 요약 스트리밍 시 |
| `codementor:chat:tool_read` | `ToolReadEvent` | `{ sessionId, runId, messageId, record: ToolReadRecord }` — Read-Only 도구 실행 직후 |
| `codementor:chat:handoff_action` | `HandoffActionEvent` | `{ sessionId, runId, messageId, action: HandoffActionRecord }` — AI가 `_codementor_handoff/` 문서 자동 생성/갱신 직후 |
| `codementor:chat:done` | `ChatDoneEvent` | `{ sessionId, runId, messageId, finishReason, usage: TokenUsage, handoffEligible }` |
| `codementor:chat:error` | `ChatErrorEvent` | `{ sessionId, runId, code, message, retryable }` (Redactor 통과 필수) |
| `codementor:media:status` | `MediaStatusEvent` | `{ sessionId, runId, relPath, remoteName, state: RemoteFileState, progressPct, message }` |
| `codementor:workspace:updated` | `WorkspaceUpdatedEvent` | `{ summary: WorkspaceSummary }` — 폴더 열기/재스캔 완료 시 |
| `codementor:handoff:updated` | `HandoffUpdatedEvent` | `{ workspaceHash, docs: []HandoffDocMeta }` — 생성/수정/삭제 직후 |

---

## 12. 영속성, 설정 및 수명주기 정책 (Persistence & Lifecycle Policies)

1. **저장 위치 원칙**: 모든 앱 상태(`vault.bin`, `config.json`, `model_cache.json`, `prompt_profiles.json`, `handoff_registry.json`, `sessions/`, `logs/`)는 `%LOCALAPPDATA%\CodeMentor\`에 저장한다. 사용자 프로젝트 폴더에는 사용자가 명시적으로 생성한 `_codementor_handoff/*.md` 외 어떤 파일도 쓰지 않는다.
2. **초기 기본값 (`AppConfig` Defaults)**:
   - `activeProvider`: `""` (미설정 상태로 시작, 첫 실행 시 Settings 드로어 안내 배너 노출)
   - `activePromptProfileId`: `"builtin_default"`
   - `autoLoadWorkspaceRules`: `true`
   - `endpoints`:
     - `gemini`: `"https://generativelanguage.googleapis.com"`
     - `anthropic`: `"https://api.anthropic.com"`
     - `openai_compat`: `"https://api.openai.com"`
   - `window`: `{ width: 420, height: 680, alwaysOnTop: false }`
   - `media`: `{ maxUploadMiB: 200, inlineThresholdMiB: 15, enableGeminiNativeOffice: false, autoDeleteRemoteOnSessionClose: false }`
   - `recentWorkspaces`: 최대 `5`개 보관
3. **초기화/복구 정책**:
   - `vault.bin` 손상 또는 다른 Windows 사용자 계정 복사본으로 DPAPI 복호화 실패 시: 앱 크래시 대신 `ERR_VAULT_UNREADABLE` 배너를 띄우고, 사용자 확인 후 `vault.bin` 재초기화(기존 손상 파일은 `vault.bin.corrupt.<ts>`로 백업) 경로를 제공한다.
   - `RemoteFileRef` 수명주기: Gemini Files API의 48시간 만료를 고려해 로컬에서는 `uploadedAt + 47h` 시점부터 `expired`로 간주하여 재전송 시 재업로드한다. 또한 재첨부 시에는 `LocalRelPath`뿐 아니라 live 파일 바이트의 `ContentSHA256` 해시 일치까지 확인해 수정된 동일 크기 미디어가 이전 원격 URI를 재사용하지 못하게 하며(`DBG-F009`), 이전 참조와 새 참조 모두 `remoteFiles`에 유지되어 삭제·정리가 가능하다. 서버가 `file.name`을 발급한 시점(`PROCESSING` 포함)부터 파일 단위로 상태 이벤트를 UI에 알리기 직전 및 상태 전이(`PROCESSING -> ACTIVE/FAILED`) 시마다 즉시 세션 `remoteFiles`에 영속화하며, 영속화 오류는 즉시 준비 실패(`ERR_SESSION_SAVE_FAILED`, `Retryable: false`)로 전파하여 배치 실행 중이나 취소·타임아웃·오류 시에도 세션만으로 고아 파일을 복구·정리할 수 있게 한다.
   - `DeleteSession` 시 정책 파일(`config.json`) 또는 기존 세션 파일을 읽지 못하면 원격 정리 여부를 확정할 수 없으므로 세션을 삭제하지 않고 오류를 반환한다. `media.autoDeleteRemoteOnSessionClose == true`일 때 원격 삭제가 1건이라도 실패하면 `DeleteError`를 기록하고 세션을 남겨 재시도 가능 상태를 보장한다.

---

## 13. 확정 수식 (Settled Formulas)

### 13.1 첨부 및 프롬프트 토큰 추정
- **텍스트/코드**: `estimatedTokens = ceil(utf8ByteLength / 3.5)`
- **이미지 (`binary_inline`)**: `estimatedTokens = 768` (Gemini 단일 타일 258 기준에 다중 타일·타 제공자 여유분을 반영한 보수적 추정치)
- **PDF**: `estimatedTokens = max(258, ceil(fileBytes / 1200))`
- **오디오**:
  - 길이(`durationSec`) 메타 확인 시: `estimatedTokens = ceil(durationSec * 32)`
  - 길이 미확인(업로드 전): `estimatedTokens = ceil(fileBytes / 500)`
- **비디오**:
  - 길이(`durationSec`) 메타 확인 시: `estimatedTokens = ceil(durationSec * 263)`
  - 길이 미확인(업로드 전): `estimatedTokens = ceil(fileBytes / 2000)`

### 13.2 컨텍스트 예산 및 경고 플래그
```text
effectiveInputLimit  = model.override?.inputTokenLimit
                    ?? (model.inputTokenLimit > 0 ? model.inputTokenLimit : 32000)

effectiveOutputLimit = model.override?.outputTokenLimit
                    ?? (model.outputTokenLimit > 0 ? model.outputTokenLimit : 4096)

reservedOutputTokens = min(effectiveOutputLimit, 8192)
usableInputBudget    = max(2048, floor(effectiveInputLimit * 0.80) - reservedOutputTokens)

// composedSystemPrompt = BuildUnifiedSystemPrompt(projectMap) (ProjectMap 이미 내장 → 1회만 합산)
estimatedPromptTokens = composedSystemPromptTokens
                      + historyTokens
                      + sum(attachments.estimatedToks)
                      + userMessageTokens

budgetRatio          = estimatedPromptTokens / usableInputBudget
isBudgetWarn         = budgetRatio >= 0.75
isBudgetBlocked      = budgetRatio > 0.95
isApiSpecMissing     = (model.inputTokenLimit == 0 && model.override?.inputTokenLimit == null)
```

### 13.3 Gemini Files API 폴링 백오프
- 폴링 주기: `1~3회차 = 2,000 ms`, `4~10회차 = 3,000 ms`, `11회차 이후 = 5,000 ms`
- 최대 대기 시간: `180,000 ms` (`180s`), 사용자 `CancelRun` 호출 시 즉시 중단.

### 13.4 마스킹 힌트 공식
- 키 문자열 길이 `L >= 10`: `prefix(4) + "••••" + suffix(4)` (예: `AIza••••9c2F`)
- 키 문자열 길이 `L < 10`: `"••••••••"` (평문 일부 노출 방지)

### 13.5 캐시 히트율 및 컨텍스트 점유율 공식
```text
cacheHitRatePct       = (inputTokens > 0 && cachedReadTokens > 0)
                        ? round((cachedReadTokens / inputTokens) * 1000) / 10
                        : 0

contextOccupancyPct   = (effectiveInputLimit > 0 && contextTokens > 0)
                        ? round((contextTokens / effectiveInputLimit) * 1000) / 10
                        : 0
```

---

## 14. 실제 데이터 참조 테이블 (Real-Data Reference Samples)

> 아래 JSON 내 모델 ID 및 토큰 수치는 **하드코딩 기본값이 아니며, 런타임에 제공자 API(`/v1beta/models`, `/v1/models`)를 호출해 동적으로 저장한 응답 결과의 예시**다.

### 14.1 `config.json` (사용자 런타임 저장 예시)
```json
{
  "schemaVersion": 1,
  "activeProvider": "gemini",
  "activeModelKey": "gemini:gemini-2.5-flash",
  "endpoints": {
    "gemini": "https://generativelanguage.googleapis.com",
    "anthropic": "https://api.anthropic.com",
    "openai_compat": "https://api.openai.com"
  },
  "modelProfiles": {
    "gemini:gemini-2.5-flash": {
      "provider": "gemini",
      "id": "gemini-2.5-flash",
      "displayName": "Gemini 2.5 Flash",
      "specsSource": "api",
      "inputTokenLimit": 1048576,
      "outputTokenLimit": 65536
    },
    "openai_compat:gpt-4.1-mini": {
      "provider": "openai_compat",
      "id": "gpt-4.1-mini",
      "displayName": "gpt-4.1-mini",
      "specsSource": "user_override",
      "inputTokenLimit": 0,
      "outputTokenLimit": 0,
      "override": {
        "inputTokenLimit": 128000,
        "outputTokenLimit": 16384,
        "supportsVision": true,
        "supportsTools": true
      }
    }
  },
  "window": {
    "width": 420,
    "height": 680,
    "alwaysOnTop": true
  },
  "media": {
    "maxUploadMiB": 200,
    "inlineThresholdMiB": 15,
    "enableGeminiNativeOffice": false,
    "autoDeleteRemoteOnSessionClose": false
  },
  "recentWorkspaces": [
    "D:\\go\\SampleWebApi"
  ]
}
```

### 14.2 `model_cache.json` (API 동적 조회 정규화 결과 예시)
```json
{
  "gemini": {
    "fetchedAt": "2026-11-28T21:10:00+09:00",
    "models": [
      {
        "provider": "gemini",
        "id": "gemini-2.5-flash",
        "displayName": "Gemini 2.5 Flash",
        "description": "Fast multimodal model fetched from GET /v1beta/models",
        "inputTokenLimit": 1048576,
        "outputTokenLimit": 65536,
        "supportedMethods": ["generateContent", "countTokens", "createCachedContent"],
        "supportsVision": true,
        "supportsPDF": true,
        "supportsAudio": true,
        "supportsVideo": true,
        "supportsTools": true,
        "specsSource": "api",
        "fetchedAt": "2026-11-28T21:10:00+09:00"
      }
    ]
  },
  "anthropic": {
    "fetchedAt": "2026-11-28T21:10:05+09:00",
    "models": [
      {
        "provider": "anthropic",
        "id": "claude-sonnet-4-20250514",
        "displayName": "Claude Sonnet 4",
        "description": "Fetched from GET /v1/models",
        "inputTokenLimit": 0,
        "outputTokenLimit": 0,
        "supportedMethods": ["messages"],
        "supportsVision": true,
        "supportsPDF": true,
        "supportsAudio": false,
        "supportsVideo": false,
        "supportsTools": true,
        "specsSource": "partial_api",
        "fetchedAt": "2026-11-28T21:10:05+09:00"
      }
    ]
  },
  "openai_compat": {
    "fetchedAt": "2026-11-28T21:10:09+09:00",
    "models": [
      {
        "provider": "openai_compat",
        "id": "gpt-4.1-mini",
        "displayName": "gpt-4.1-mini",
        "description": "Owned by openai (GET /v1/models)",
        "inputTokenLimit": 0,
        "outputTokenLimit": 0,
        "supportedMethods": ["chat.completions"],
        "supportsVision": false,
        "supportsPDF": false,
        "supportsAudio": false,
        "supportsVideo": false,
        "supportsTools": true,
        "specsSource": "partial_api",
        "fetchedAt": "2026-11-28T21:10:09+09:00"
      }
    ]
  }
}
```

### 14.3 `handoff_registry.json` (실제 소유권 매니페스트 예시)
```json
{
  "schemaVersion": 1,
  "documents": [
    {
      "docId": "ho_9f3c2a1b8d40",
      "workspaceHash": "7a4e19c0b2d811f3",
      "fileName": "2026-11-28_auth-review.md",
      "relPath": "_codementor_handoff/2026-11-28_auth-review.md",
      "canonicalPath": "D:\\go\\SampleWebApi\\_codementor_handoff\\2026-11-28_auth-review.md",
      "title": "인증 미들웨어 에러 처리 및 타임아웃 개선 Hand-off",
      "sha256": "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
      "sizeBytes": 1482,
      "createdAt": "2026-11-28T21:15:10+09:00",
      "updatedAt": "2026-11-28T21:15:10+09:00"
    }
  ]
}
```

### 14.4 Hand-off 출력 Markdown 샘플 (`2026-11-28_auth-review.md`)
```markdown
---
generated_by: CodeMentor
doc_id: ho_9f3c2a1b8d40
mode: handoff
workspace: SampleWebApi
created_at: 2026-11-28T21:15:10+09:00
source_files:
  - internal/http/auth_middleware.go
  - internal/config/timeouts.go
---

# 인증 미들웨어 에러 처리 및 타임아웃 개선 Hand-off

## 1. 관찰된 사실 (Observed Facts)
- `internal/http/auth_middleware.go:42-58`: 토큰 검증 실패 시 내부 DB 에러 문자열을 HTTP 500 응답 본문에 그대로 직렬화하고 있음.
- `internal/config/timeouts.go:19`: 외부 JWKS 조회 클라이언트에 `Timeout`이 지정되지 않아 기본 무제한 대기(`0`) 상태임.

## 2. 권장 변경 사항 (Recommended Actions)
1. 클라이언트 응답은 표준 오류 코드(`ERR_UNAUTHORIZED`)로 고정하고, 상세 원인은 서버 내부 로그에만 기록.
2. JWKS HTTP 클라이언트에 `Timeout: 5 * time.Second` 및 `DialContext` 타임아웃 적용.

## 3. 다음 담당자 체크리스트
- [ ] `auth_middleware_test.go`에 만료/위조 토큰 401 응답 회귀 테스트 추가
- [ ] JWKS 엔드포인트 지연 6초 모킹 시 타임아웃 실패 검증
```

### 14.5 Wails v3 이벤트 페이로드 샘플
```json
// codementor:chat:tool_read
{
  "sessionId": "sess_01jdw9x",
  "runId": "run_88a1",
  "messageId": "msg_04",
  "record": {
    "toolName": "read_file",
    "relPath": "internal/http/auth_middleware.go",
    "lineRange": "L1-L94",
    "bytesRead": 2840,
    "durationMs": 4
  }
}

// codementor:media:status
{
  "sessionId": "sess_01jdw9x",
  "runId": "run_88a2",
  "relPath": "assets/demo_walkthrough.mp4",
  "remoteName": "files/k9m2p8q1",
  "state": "active",
  "progressPct": 100,
  "message": "Gemini 서버 처리 완료 (ACTIVE)"
}

// codementor:chat:delta
{
  "sessionId": "sess_01jdw9x",
  "runId": "run_88a1",
  "messageId": "msg_04",
  "textDelta": "## 1. 관찰된 문제 (`auth_middleware.go:42`)\n"
}
```

---

## 15. 단계별 로드맵 (Phased Roadmap)

| 단계 | 목표 | 핵심 산출물 |
| --- | --- | --- |
| **Phase 1** | 코어 & 보안 백본 | Wails v3 스캐폴딩, `os.Root` Read-Only 스캐너, DPAPI `SecretVault`, `handoff` O_EXCL 엔진, 단위/보안 경계 테스트 |
| **Phase 2** | 동적 카탈로그 & Tier 1–2 조언자 MVP | 3종 제공자 `FetchModels` + 스트리밍, Read-Only Tool Loop, Tier 1(텍스트)·Tier 2(이미지), 스위스 UI 단일 창 |
| **Phase 3** | 문서 확장 & Hand-off 워크플로우 | Tier 3A(PDF Inline + Files API), Tier 3B(Pure-Go `.docx`/`.xlsx` 추출 + Gemini Native 폴백), Hand-off 드로어 |
| **Phase 4** | 오디오/비디오 멀티모달 & 릴리스 마감 | Tier 4(Gemini Files API Resumable Upload + `ACTIVE` 폴링 + TTL/정리), Always-on-Top 마감, 단일 EXE 빌드 검증 |

---

## 16. 명령 및 검증 기준 (Commands & Verification Criteria)

| 검증 항목 | 실행 명령 | 통과 기준 |
| --- | --- | --- |
| 전체 Go 테스트 및 경계 보안 | `go test ./...` | 0 failures (심볼릭 링크 탈출, Denylist, DPAPI 왕복, `O_EXCL` 덮어쓰기 거부, Redactor 포함) |
| 레이스 컨디션 검사 | `go test -race ./internal/...` | Data race 0건 (스트리밍 취소, 동시 이벤트, `WithDecryptedKey` 동시 호출) |
| 프론트엔드 타입 및 빌드 | `cd frontend && npm run check && npm run build` | TypeScript 오류 0건, Vite 번들 성공 |
| 정적 분석 | `go vet ./...` | 경고 0건 |
| Wails v3 통합 빌드 | `wails3 build` | `bin/CodeMentor.exe` 생성 및 창 실행 확인 |

---

## 17. 보안 및 구현 경계 (Security & Implementation Boundaries)

1. **Windows DPAPI & Entropy 분리**:
   - `CryptProtectData`는 반드시 Current User 스코프(`0x0`) + `CRYPTPROTECT_UI_FORBIDDEN(0x1)`를 사용한다. `CRYPTPROTECT_LOCAL_MACHINE` 사용 금지.
   - Optional Entropy = `SHA-256("CodeMentor.DPAPI.Entropy.v1") || InstallSalt(32B)`. `InstallSalt`는 `crypto/rand`로 생성해 `HKCU\Software\CodeMentor\InstallSalt`에 저장함으로써 `vault.bin` 단일 파일 탈취만으로 복호화되지 않게 분리한다.
2. **JIT 복호화 & 메모리 소거 (`XPF-F001` 명확화)**:
   - 신규 API 키 입력 시 WebView의 `password` 입력 필드는 전송 직전 `rawKeyInput = ""`로 즉시 비우며 DOM·LocalStorage·로그에 남기지 않는다. 저장 이후 어떤 IPC 응답도 키 평문을 WebView로 재노출하지 않는다.
   - Go 백엔드에서는 `WithDecryptedKey` 내부에서만 mutable `[]byte`로 복호화하고 `defer ZeroBytes(buf)`(`clear(buf)` + `runtime.KeepAlive(buf)`)로 소거하며, DPAPI Unprotect가 할당한 비관리 Win32 버퍼는 `LocalFree` 전 `clear(src)`로 즉시 덮어쓴다.
3. **API 키·첨부 전송 보안 (`SEC-F002` 강화)**:
   - Gemini API 인증은 반드시 HTTP 헤더 `x-goog-api-key`를 사용하며 URL 쿼리 파라미터(`?key=`) 사용을 금지한다.
   - HTTP 클라이언트는 TLS 1.2 이상을 강제한다. `CheckRedirect`는 `https://` 요청이 `http://` 등 비암호화 스킴으로 다운그레이드 리다이렉트되는 것을 **즉시 거부**하고, 초기 요청과 **오리진(`Scheme + Host`)이 정확히 일치하지 않는** 모든 리다이렉트에서 `Authorization`, `x-api-key`, `x-goog-api-key` 헤더를 즉시 삭제한다.
   - Gemini Resumable Upload의 `X-Goog-Upload-URL` 역시 전송 전 `https://` 스킴을 강제 검증해 비-HTTPS 목적지로의 업로드·키 전달을 `0`회로 차단하며, `x-goog-api-key`는 초기 `baseURL`과 `Scheme + Host` 오리진이 완전히 일치할 때만 부착한다.
   - `openai_compat`에 한해서만 루프백(`http://127.0.0.1`, `http://localhost`, `http://[::1]`) 평문 HTTP를 허용하고 UI에 `LOCAL` 배지를 표시한다(루프백 예외에서도 외부 호스트로의 리다이렉트는 거부). 그 외 모든 원격 Base URL은 `https://`만 허용한다.
4. **로그 및 에러 마스킹 (`SecretRedactor`)**:
   - 모든 로그와 `codementor:chat:error` 이벤트는 출력 전 `Redactor.Sanitize(s)`를 거쳐 `Bearer \S+`, `AIza[0-9A-Za-z\-_]{20,}`, `sk-[0-9A-Za-z\-_]{16,}`, `x-goog-api-key`, `x-api-key` 값을 `[REDACTED]`로 치환한다.
5. **OOXML Zip-Bomb 방어**:
   - `.docx`/`.xlsx` ZIP 파싱 시 압축 해제 총 바이트 `50 MiB`, 엔트리 수 `500`개, 중첩 깊이 `1`을 초과하면 즉시 `ERR_ARCHIVE_LIMIT`로 중단한다.
6. **미디어 프라이버시 경계**:
   - Read-Only Tool(`list_dir`, `read_file`, `search_text`)은 미디어 파일의 존재와 크기만 조회할 수 있으며, 바이너리 파일을 자동으로 외부 API에 업로드하거나 base64로 전송할 수 없다.

---

## 18. 잔존 리스크 (Residual Risks)

| 리스크 ID | 내용 | 완화책 |
| --- | --- | --- |
| `RISK-01` | Go 표준 `net/http`의 `http.Header.Set`이 `string` 인자를 받으므로 API 요청 찰나에 불변 문자열 복사본이 Go 힙에 잠시 존재할 수 있음 (`runtime/secret`은 현재 Linux 전용) | 키 평문을 구조체/전역 변수에 보관하지 않고 JIT 복호화 창을 HTTP 호출 지점으로 최소화하여 덤프 노출 확률을 극소화함 |
| `RISK-02` | 마스터키가 없는 편의성 구조이므로, 동일 Windows 사용자 세션 내 상승 권한 디버거/악성코드의 메모리 덤프 공격까지 완벽히 차단할 수는 없음 | 사용자 편의성과 OS 표준 보안의 균형으로 수용하며 `DESIGN_DECISIONS.md` (`ADR-002`)에 명확히 고지 |
| `RISK-03` | `openai_compat` 일부 서드파티 게이트웨이가 `/v1/models`에 `context_length`를 제공하지 않으면 정확한 토큰 상한을 자동 인식할 수 없음 | `specsSource: "partial_api"`로 투명하게 표시하고 `32,000` 기본 안전 예산 + 사용자 직접 수치 저장(`ModelUserOverride`) 제공 |
| `RISK-04` | 구형 Gemini 모델 또는 비-Gemini 제공자는 `.docx`/`.xlsx` 네이티브 MIME을 거부(`400`)함 | Pure-Go OOXML 텍스트 추출을 1차 기본 경로로 고정하여 모든 제공자에서 무중단 동작 보장 |
