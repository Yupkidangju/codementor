# CodeMentor Architecture & Security Decision Records (`DESIGN_DECISIONS.md`)

**문서 버전:** `0.3.0`  
**기준일:** 2026-11-28

---

## ADR-001: 데스크톱 셸로 Wails v3 채택
- **Context (배경)**: Go 언어로 백엔드를 작성하면서 Windows 환경에서 단일 실행 파일로 가볍게 배포되고, 작은 대화형 창(Always-on-Top 포함)을 빠르게 띄울 수 있는 GUI 프레임워크가 필요하다.
- **Decision (결정)**: 최신 정식 릴리스인 **Wails v3** (`github.com/wailsapp/wails/v3`, `wails3` CLI)를 사용한다.
- **Alternatives and Reasons for Rejection (대안 및 기각 사유)**:
  - *Wails v2*: 유지보수 모드로 전환되었고 다중 창·서비스 바인딩·모던 이벤트 구조가 v3 대비 제한적이므로 신규 프로젝트 기준으로 부적합하다.
  - *Electron*: Chromium 번들로 인해 바이너리 크기(100MB 이상)와 유휴 메모리 점유율이 과도하여 "작업창 옆 가벼운 조언자" 콘셉트에 어긋난다.
  - *Tauri (Rust)*: 사용자가 Go 언어 기반을 명시했고 백엔드 생태계(Go `os.Root`, 표준 `archive/zip`)와 직접 맞지 않는다.
- **Consequences (영향)**: Go `1.26+`가 필요하며(로컬 환경 `go1.27.1` 확인됨), Windows 10/11의 내장 Edge WebView2 Runtime을 활용해 수십 MB 수준의 경량 바이너리와 네이티브 폴더 다이얼로그/`AlwaysOnTop` 제어를 얻는다.

---

## ADR-002: Windows DPAPI + InstallSalt 기반 무마스터키 보안 및 메모리 위생
- **Context (배경)**: 사용자는 매번 마스터 비밀번호를 입력하는 번거로움 없이 편의성 위주로 사용하되, 로컬 디스크에 평문 키가 남지 않고 메모리 누출 및 외부 유출을 막기를 원한다.
- **Decision (결정)**:
  1. Windows 네이티브 `CryptProtectData` / `CryptUnprotectData` (Current User 스코프 + `CRYPTPROTECT_UI_FORBIDDEN`)를 사용한다.
  2. 애플리케이션 고정 도메인 태그(`SHA-256("CodeMentor.DPAPI.Entropy.v1")`) + 설치 시 생성한 32바이트 난수 솔트(`HKCU\Software\CodeMentor\InstallSalt`)를 결합한 Optional Entropy를 적용한다.
  3. 저장된 평문 키를 Go struct/전역 변수나 WebView로 절대 재조회(Read-back)하지 않고, 요청 시점에만 `WithDecryptedKey`로 `[]byte` 복호화 후 `defer ZeroBytes` (`clear` + `runtime.KeepAlive`)로 즉시 지우며 Win32 `CryptUnprotectData` 비관리 버퍼도 `LocalFree` 전 `clear`로 덮어쓴다. (신규 키 최초 입력에 한해 편의형 데스크톱 UX를 위해 `Settings` `password` 입력창을 일시 경유하되 IPC 전송 직전 입력값을 빈 문자열로 즉시 소거한다.)
- **Alternatives and Reasons for Rejection (대안 및 기각 사유)**:
  - *바이너리 내 고정 키 기반 AES-GCM 자체 암호화*: 마스터키 없이 실행 파일 안에 고정 키를 두면 역컴파일로 키가 즉시 추출되므로 암호화가 아닌 단순 난독화에 불과하다.
  - *마스터 비밀번호 잠금 해제*: 보안성은 높으나 사용자 요구사항("마스터키 언락이나 이중암호 배제, 편의성 위주")에 정면 위배된다.
  - *Go `runtime/secret` 패키지*: Go 1.26+의 실험적 기능이나 현재 Linux(`linux/amd64`, `linux/arm64`) 전용이므로 Windows 타깃에서는 동작하지 않는다.
- **Consequences (영향)**: 동일 Windows 사용자 세션 내 상승 권한 디버거의 순간 힙 덤프까지는 막을 수 없다는 현실적 한계(`RISK-02`)와 Go `net/http` 헤더 문자열 생성 시 단기 불변 문자열 존재(`RISK-01`)는 잔존 리스크로 명시한다. 대신 평문 디스크 저장 제로, WebView 노출 제로, 로그/리다이렉트 유출 제로를 달성한다. OS 추상화 인터페이스(`SecretStore`)를 두어 향후 macOS Keychain / Linux Secret Service 확장을 가능하게 한다.

---

## ADR-003: Read-Only 강제(`os.OpenRoot`) 및 `_codementor_handoff/` 전용 쓰기(B안)
- **Context (배경)**: LLM의 조언이 사용자 코드를 임의로 망가뜨리지 않아야 하며, 오직 앱이 만든 Hand-off 새 문서만 대상 폴더 내에 안전하게 저장·수정할 수 있어야 한다.
- **Decision (결정)**:
  1. 대상 폴더 읽기는 Go `os.OpenRoot`를 사용해 심볼릭 링크 탈출과 경로 순회(`../`)를 차단하고, 수정/삭제 메서드를 백엔드에 구현하지 않는다.
  2. Hand-off 문서는 사용자 선택(B안)에 따라 `<workspaceRoot>/_codementor_handoff/`에 저장하되, 첫 문서 생성 시에만 디렉터리를 지연 생성한다.
  3. 신규 생성은 `os.O_CREATE | os.O_EXCL | os.O_WRONLY`를 강제하고, 수정은 `%LOCALAPPDATA%\CodeMentor\handoff_registry.json`에 등록된 `docId` + SHA-256 해시 일치 검증을 통과한 경우에만 허용한다.
- **Alternatives and Reasons for Rejection (대안 및 기각 사유)**:
  - *시스템 프롬프트에만 "수정하지 마라" 지시*: 프롬프트 인젝션이나 도구 호출 오류 시 무력하므로 보안 경계가 될 수 없다.
  - *A안 (`%LOCALAPPDATA%` 내부에만 저장 후 Export)*: 대상 프로젝트 폴더가 깨끗하지만, 사용자가 바로 같은 프로젝트에서 코딩 에이전트나 동료에게 Hand-off 문서를 전달하는 2차 단계가 번거롭다는 사용자 선택(B안)에 따라 채택하지 않았다.
- **Consequences (영향)**: 폴더를 열기만 했을 때는 대상 폴더에 `_codementor_handoff/`가 생성되지 않아 Git 워킹 트리를 어지럽히지 않는다. Hand-off 문서가 외부 편집기로 수정된 경우에도 앱이 무작정 덮어쓰지 않고 충돌 알림(`ERR_HANDOFF_CONFLICT`)을 띄운다.

---

## ADR-004: Zero-Hardcoding 동적 모델 카탈로그 및 `ModelUserOverride`
- **Context (배경)**: AI 모델 세대가 빠르게 교체되므로 코드에 모델 목록이나 스펙을 하드코딩하면 구형 모델에 묶이거나 신규 모델을 사용할 수 없다.
- **Decision (결정)**: 코드 내 정적 모델 배열·스펙 테이블을 전면 금지한다. API 키 저장 시 제공자별 조회 엔드포인트(Gemini `GET /v1beta/models`, Anthropic `GET /v1/models`, OpenAI 호환 `GET /v1/models`)를 실시간 호출해 `model_cache.json`에 정규화 저장하고, API가 토큰 한계나 모달리티를 제공하지 않을 때만 `inputTokenLimit: 0`(`"API 미제공 — 기본 안전 예산 32,000 tok"`)으로 표시하며 사용자가 직접 `ModelUserOverride`를 저장할 수 있게 한다.
- **Alternatives and Reasons for Rejection (대안 및 기각 사유)**:
  - *모델 ID 접두사 기반 휴리스틱(예: `"gpt-4*"`면 128k 가정)*: 신규 모델이나 커스텀 프록시 모델에서 오작동하며 사용자가 명시적으로 금지한 하드코딩의 변형이다.
  - *외부 커뮤니티 JSON(예: LiteLLM 가격표 URL) 원격 다운로드*: 오프라인/폐쇄망 또는 커스텀 API 환경에서 신뢰성이 떨어지고 불필요한 외부 네트워크 의존을 만든다.
- **Consequences (영향)**: Gemini API는 `inputTokenLimit`, `outputTokenLimit`, `supportedGenerationMethods`를 API가 직접 내려주므로 완전 자동 인식(`specsSource: "api"`)되며, OpenAI 호환 API처럼 스펙 필드가 빈약한 제공자도 사용자가 한 번 수치만 입력하면 즉시 맞춤형 예산 제어가 작동한다.

---

## ADR-005: Gemini 기준 4-Tier 멀티모달 & Office Pure-Go 추출 아키텍처
- **Context (배경)**: 사용자는 Gemini의 멀티모달 장점을 활용해 코드/텍스트뿐 아니라 이미지, PDF, `.docx`, `.xlsx`, 오디오, 비디오까지 단계적으로 읽기를 원한다.
- **Decision (결정)**:
  1. 파일을 크기와 특성별 **4개 Tier**로 분리한다: Tier 1(텍스트), Tier 2(이미지 `<= 15 MiB` `inline_data`), Tier 3A(PDF Inline + `> 15 MiB` Gemini Files API), Tier 3B(`.docx`/`.xlsx`), Tier 4(오디오/비디오 Gemini Files API Resumable Upload + `ACTIVE` 상태 폴링).
  2. `.docx`/`.xlsx`는 모든 제공자 호환성과 안정성을 위해 Go 표준 `archive/zip` + `encoding/xml` 기반 **Pure-Go 텍스트/CSV 추출기를 1차 기본 경로**로 두고, Gemini 전용 Native OOXML 전송은 선택 토글(`400 Unsupported MIME` 시 자동 폴백)로 설계한다.
  3. 모든 바이너리 미디어는 Read-Only Tool이 자율 업로드하지 못하고 **사용자의 명시적 첨부 시에만 전송**한다.
- **Alternatives and Reasons for Rejection (대안 및 기각 사유)**:
  - *모든 파일을 base64 Inline으로 전송*: 대용량 PDF·오디오·비디오에서 HTTP 페이로드 한도와 메모리 사용량이 폭증한다.
  - *LibreOffice/Python/Pandoc 외부 설치 강제*: "단일 실행 앱"의 배포 편의성을 크게 해친다.
  - *Gemini에만 모든 Office 파일을 무조건 Native 전송*: 구형 Gemini 모델이나 Anthropic/OpenAI 전환 시 `400` 오류가 발생한다.
- **Consequences (영향)**: Phase 1–2에서 코드·텍스트·이미지를 빠르게 출시하고, Phase 3에서 PDF/Office, Phase 4에서 오디오/비디오 Resumable Upload와 48h TTL 정리를 아키텍처 변경 없이 순차 적재할 수 있다.

---

## ADR-006: Vector DB 없는 2단계 경량 컨텍스트 엔진
- **Context (배경)**: CodeMentor는 소형 단일 GUI 앱으로, 무거운 로컬 임베딩 모델이나 벡터 DB 없이도 프로젝트 구조를 파악해 빠르고 정확한 조언을 제공해야 한다.
- **Decision (결정)**: (1) `2,000` 토큰 상한의 프로젝트 요약 맵(트리 + 진입 문서)을 자동 제공하고, (2) 대화 중에는 Read-Only Tool(`list_dir`, `read_file`, `search_text`, 턴당 최대 8회) + 사용자 `@파일` 핀 고정으로 필요한 범위만 정확히 읽는다.
- **Alternatives and Reasons for Rejection (대안 및 기각 사유)**:
  - *로컬 RAG/임베딩 DB*: 초기 인덱싱 지연, 임베딩 모델 의존성, 검색 누락 디버깅 어려움이 크다.
  - *전체 폴더 파일 일괄 프롬프트 주입*: 토큰 한도 초과 및 API 비용 급증, 민감 파일 유출 위험이 크다.
- **Consequences (영향)**: 조언자가 실제로 어떤 파일의 몇 번째 줄을 읽고 답했는지 UI(`READ` 바)에 100% 투명하게 표시되어 제3자 리뷰의 신뢰성이 높아진다.

---

## ADR-007: 카카오톡형 단일 컬럼 + 슬라이드 오버 드로어 UI
- **Context (배경)**: 기본 폭 `420px`의 작은 창에서 파일 트리, 채팅, Hand-off 편집기, 설정을 동시에 배치해야 한다.
- **Decision (결정)**: 주 화면을 단일 컬럼 채팅에 할당하고, 부가 UI를 우측 오버레이 드로어(`Files`, `Hand-off`, `Sessions`, `Settings`) 4종으로 분리하며 차분한 기업형 스위스 디자인(`#0F4C81` Cobalt + `#F6F7F8` 캔버스 + `1px` 헤어라인)을 적용한다.
- **Alternatives and Reasons for Rejection (대안 및 기각 사유)**:
  - *IDE형 3패널 레이아웃*: `420px` 폭에서 각 패널이 `140px` 미만이 되어 사용 불가능하다.
  - *다중 팝업 창 남발*: 작은 보조 도구 컨셉에서 창 관리 피로도가 증가한다.
- **Consequences (영향)**: IDE 옆에 고정(`AlwaysOnTop`)해 두고 대화 중심 흐름을 유지하면서도, 필요 시 1클릭으로 문서 편집과 파일 첨부를 오갈 수 있다.

---

## ADR-008: 프론트엔드로 Svelte 5 + Vite + Pure CSS Tokens 채택
- **Context (배경)**: Wails v3 WebView2 위에서 번들 크기와 초기 렌더링 지연을 최소화하면서 스위스 디자인 토큰을 픽셀 단위로 통제해야 한다.
- **Decision (결정)**: **TypeScript + Svelte 5 + Vite + Pure CSS Custom Properties(`tokens.css`)**를 사용한다.
- **Alternatives and Reasons for Rejection (대안 및 기각 사유)**:
  - *React + 거대 UI 컴포넌트 라이브러리(MUI/AntD)*: 번들 크기 증가, 과도한 기본 스타일 재정의 비용 발생.
  - *Tailwind CSS*: 가능하나 스위스 그리드 수준의 절제된 15개 내외 컴포넌트에서는 외부 유틸리티 의존 없이 `tokens.css`만으로 충분하고 빌드 파이프라인이 단순하다.
- **Consequences (영향)**: 프론트엔드 의존성이 극소화되며 Wails v3 공식 바인딩(`@wailsio/runtime`)과 바로 결합된다.

---

## ADR-009: 통합 자연어 조언자 + 샌드박스 Hand-off 도구, Prefix Pinning 프롬프트 캐싱, 적응형 추론 파라미터
- **Context (배경)**: 상단 고정 4모드 탭은 좁은 창에서 불필요한 클릭을 유발하고, 매 턴 시스템 프롬프트에 최신 파일 트리를 재생성하면 Gemini Implicit Caching 및 Anthropic/OpenAI 프롬프트 캐시 Prefix가 깨진다. 또한 Gemini 2.5(`thinkingBudget`)와 Gemini 3/4(`thinkingLevel`)는 추론 파라미터 스키마가 서로 다르다.
- **Decision (결정)**:
  1. 상단 4모드 탭을 제거하고 통합 제3자 조언자 프롬프트를 사용하며, 사용자가 요청할 때만 `handoff.Store`의 `_codementor_handoff/` + `O_CREATE|O_EXCL` + 소유권 검증을 그대로 통과하는 `create_handoff_doc` / `update_handoff_doc` 도구를 즉시 실행(A안)한다.
  2. 세션 첫 턴에 생성한 `ProjectMap`을 `ChatSession.PinnedProjectMap`에 고정해 Prefix 일관성을 유지하고, Gemini `cachedContentTokenCount`·Anthropic `cache_control: ephemeral`·OpenAI `cached_tokens`를 수집해 캐시 히트율을 표시한다.
  3. 추론 수준(`default~xhigh`)은 Settings 기본값과 채팅창 즉시 전환을 모두 지원하되, Gemini에서는 `thinkingLevel` 우선 전송 후 `400` 거부 시 `thinkingBudget`으로 자동 적응 및 프로필 캐싱한다.
- **Alternatives and Reasons for Rejection (대안 및 기각 사유)**:
  - *모델 ID 문자열 prefix로 `thinkingLevel` vs `thinkingBudget` 하드코딩 분기*: 신규 모델 출시 시 즉시 구식이 되며 Zero-Hardcoding 원칙(`ADR-004`)에 위배된다.
  - *매 턴 `ProjectMap` 재생성*: 파일 1개 변경만으로 수천 토큰 캐시가 무효화된다.
- **Consequences (영향)**: Read-Only 보안 경계는 전혀 약화되지 않으면서도 자연스러운 대화→즉시 Hand-off 저장 흐름과 높은 프롬프트 캐시 히트율을 동시에 확보한다.

---

## ADR-010: 제1차 독립 감사 보완 결정 (전송 TLS·내부 링크·Hand-off 턴 게이트·세션/원격참조 무결성)
- **Context (배경)**: 제1차 독립 감사(`audit_report_1.md`)에서 후속 HTTP/업로드 URL의 TLS 다운그레이드 방어, 워크스페이스 내부 심볼릭 링크/정션 및 Hand-off `os.Root` 결속, 모델의 Hand-off 도구 무단 호출 차단, 중단/오류 시 부분 응답·원격 파일 참조·영속화 무결성, 턴별 모델 첨부/새로고침/예산 계산/Markdown 진행 불변성이 지적되었다.
- **Decision (결정)**:
  1. **전송 TLS 및 오리진 바인딩(`SEC-F002`)**: `CheckRedirect`에서 HTTPS → 비-HTTPS 다운그레이드 리다이렉트를 전면 차단하고, 인증 헤더는 `Scheme+Host` 오리진이 정확히 일치할 때만 유지한다. `GeminiFilesClient.uploadFinalize` 역시 `X-Goog-Upload-URL`의 `https` 스킴을 요청 전 검증한다.
  2. **워크스페이스 & Hand-off 커널 핸들 결속(`SEC-F003`, `SEC-F004`)**: Hand-off 생성·읽기·수정·삭제를 `os.OpenRoot(workspace)` → `wsRoot.OpenRoot("_codementor_handoff")` 핸들에 묶고, 삭제/수정 시 SHA-256 동일성 검증(`ErrHandoffConflict`)을 수행한다. 워크스페이스 `ReadFileLines`·`ReadBoundedMedia`·`SearchText`·인덱서는 세그먼트별 `os.Root.Lstat` + Windows Reparse Point(NTFS 정션 포함) 검사 + 정규화 실제 경로의 Hard Denylist 재검증을 동일하게 강제한다.
  3. **서버 측 Hand-off 쓰기 승인 게이트(`SEC-F001`)**: `create_handoff_doc`/`update_handoff_doc`는 신뢰된 사용자 입력(`AllowHandoffWrite` 또는 `PromptRequestsHandoffWrite(userPrompt)`)에서 작성/갱신 의사가 확인된 턴에만 도구 정의를 발행하고 실행 시에도 재검증한다.
  4. **부분 응답·원격 참조·영속화 무결성(`DBG-F001~005`, `XPF-F002`)**: Provider SSE 오류 이벤트 및 비정상 EOF를 오류로 전파하되 이미 스트리밍된 본문·업로드 완료 `RemoteFileRef`는 세션에 즉시 보존(`status="error"`/`"cancelled"`)하고, 세션 저장 실패 시 `chat:done`을 발행하지 않는다. 세션 삭제 시 `AutoDeleteRemoteOnSessionClose` 설정을 준수하며 원격 삭제 실패 시 로컬 세션을 보존한다.
- **Consequences (영향)**: 모든 보안 경계가 프롬프트 지시가 아닌 Go 서버/OS 핸들 수준에서 검증되며, 네트워크/취소 장애 시에도 대화 본문과 원격 파일 정리 경로가 유실되지 않는다.

---

## ADR-011: 오프라인 리치 Markdown(KaTeX·Mermaid·Chart.js) 및 확장 가능한 그라운딩 바
- **Context (배경)**: 코드/아키텍처 조언 중 수식, 시퀀스/플로우차트(`mermaid`), 수치 차트(`chart`), 코드 구문 강조를 외부 CDN 없이 단일 Windows EXE 안에서 즉시 렌더링하고, 사용자가 현재 어떤 로컬 경로·브랜치·규칙을 그라운딩 중인지 명확히 인지할 필요가 있다.
- **Decision (결정)**:
  1. `markdown-it`(`html: false`) + `DOMPurify` + `KaTeX` + `highlight.js` + `Mermaid`(`securityLevel: 'strict'`) + `Chart.js`(`chart` JSON 블록)를 프론트엔드 번들에 내장하고, `Mermaid`/`Chart.js`는 동적 `import()`로 지연 로드하며 확대 모달·코드 토글을 제공한다.
  2. `WorkspaceSummary.Grounding` (`kind: "local_fs"`, `targetPath`, `.git/HEAD` 읽기 전용 브랜치 힌트, `AGENTS.md`/`CLAUDE.md` 규칙 목록)을 정의해 향후 Git 워크트리/커밋 그라운딩으로 확장 가능한 UI·도메인 계약을 둔다.
- **Consequences (영향)**: 완전 오프라인 단일 EXE 환경에서도 다이어그램·차트·수식이 렌더링되며, `html: false` + `DOMPurify` + `securityLevel: 'strict'`로 스크립트 인젝션을 차단한다.

---

## ADR-012: 마스터 프롬프트 프로파일 실시간 전환 및 `AGENTS.md`/`CLAUDE.md` 신뢰 계층
- **Context (배경)**: 사용자가 페르소나나 코드 분석 규칙을 여러 프로파일로 저장해 대화 도중 갈아끼워 기존 컨텍스트에 즉시 반영하고 싶으며, 동시에 프로젝트 내 `AGENTS.md`/`CLAUDE.md` 자동 인식이 앱의 Read-Only·Hand-off 보안 경계를 침해하지 않아야 한다.
- **Decision (결정)**:
  1. 마스터 프롬프트 프로파일을 `%LOCALAPPDATA%\CodeMentor\prompt_profiles.json`에 저장하고, 시스템 프롬프트를 ① Core Safety → ② `PinnedProjectMap` → ③ `PinnedWorkspaceRules` → ④ `[Active Master Prompt]` 순서로 조립한다.
  2. 프로파일이 가장 마지막 계층에 위치하고 매 턴 서버가 시스템 프롬프트를 조립하므로 세션을 새로 열지 않고도 다음 턴에 즉시 새 페르소나/룰이 반영되며, 앞단(`Core`+`ProjectMap`+`Rules`)의 KV 캐시 프리픽스를 재활용할 수 있다.
  3. 로컬 `AGENTS.md`, `CLAUDE.md`, `.claude/CLAUDE.md`는 `os.Root` + Reparse 차단 + `24 KiB` 상한으로 읽되 참고용 규칙으로만 취급하며, `SEC-F001` Hand-off 쓰기 권한에는 절대 영향을 미치지 않는다.
- **Consequences (영향)**: 기존 대화 맥락을 버리지 않고도 조언 관점을 전환할 수 있고, 외부 저장소의 `CLAUDE.md`가 보안 정책이나 마스터 프롬프트를 덮어쓸 수 없다.
