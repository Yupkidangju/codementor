# CodeMentor Architecture & Security Decision Records (`DESIGN_DECISIONS.md`)

**문서 버전:** `0.8.3`  
**기준일:** 2026-12-04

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

## ADR-007: 카카오톡형 단일 컬럼 + 슬라이드 오버 드로어 UI *(v0.8.3에서 `< 1024px` 컴팩트 폴백 모드로 유지 — 와이드 확장: `ADR-022`)*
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

---

## ADR-013: Vault v2 네임스페이스 금고, 5종 무료 티어 웹 검색 직접 HTTP 연동 및 SSRF/인젝션 격리 (`v0.4.0`)
- **Context (배경)**: Phase 1(`v0.4.0`)에서 실시간 외부 기술/문서 그라운딩을 위해 무료 티어를 제공하는 주요 웹 검색엔진 5종(`Exa`, `Tavily`, `Brave`, `Serper`, `Firecrawl`)의 API 키를 추가 보관하고, 열린 대화 컨텍스트를 끊지 않으면서도 검색엔진 ON/OFF 및 전환 시 해당 엔진의 지원 능력과 하네스·도구 스키마가 즉시 반영되어야 한다. 또한 향후 `SKILL.md`(v0.5.0)와 Git 원격 레포(v0.6.0)까지 확장 가능한 공통 비밀 금고·프롬프트 계층·설정 UI 골격이 필요하다.
- **Decision (결정)**:
  1. **Vault v2 네임스페이스 키 (`internal/secret`)**: `vault.bin` 포맷을 `version: 2`로 확장해 `llm:<providerID>`, `search:<engineID>`, `git:pat:<host>`, `git:ssh_passphrase:<host>` 슬롯을 통합 관리한다. 기존 v1 파일의 무접두어 키는 로드 시 메모리에서 `"llm:"` 접두사로 무손실 자동 마이그레이션하며 다음 저장 시 v2 포맷으로 원자적 저장한다. `SecretRedactor`에는 GitHub/GitLab PAT, `x-subscription-token`, `private-token`, PEM 개인키, URL 자격증명 패턴을 선제 확장하고 `CheckSafeRedirect` 오리진 불일치 시 검색 헤더(`X-Subscription-Token`, `Private-Token`)도 스트리핑한다.
  2. **SDK 무의존 공식 HTTP REST 직접 연동 (`internal/search`)**: 외부 서드파티 검색 SDK를 두지 않고 `llm.NewSecureHTTPClient(15s)` 기반으로 5종 엔진 어댑터(`exa`, `tavily`, `brave`, `serper`, `firecrawl`)를 직접 구현한다. 각 어댑터는 크레딧 절약 기본값(Exa `highlights` 1,200자 기본·Tavily `search_depth: "basic"`·Firecrawl 검색 시 `scrapeOptions` 생략·`max_results` 기본 5건)과 자기 기술형 `SearchCapabilities`를 제공한다.
  3. **동적 스키마 + 6-슬롯 계층 Layer 5 배치**: `BuildLayeredSystemPromptFull`에서 고정 Prefix ①~③(`Core` + `PinnedProjectMap` + `PinnedWorkspaceRules`) 뒤에 동적 Tail ④(`MasterPrompt`) → ⑤(`Active Search Engine Harness`) → ⑥(`Skills Catalog`, v0.5.0 예약) 순서로 조립해 검색 ON/OFF 및 엔진 전환 시에도 앞단 Prefix 바이트 불변률 100%를 유지하면서 열린 세션의 다음 턴에 `web_search` 파라미터 스키마·`web_extract` 유무(`exa`/`tavily`/`firecrawl` 전용)·Layer 5 가이드를 즉시 반영한다.
  4. **SSRF·쿼리 유출·인젝션 3중 방어**: 송신 전 검색 쿼리에 `secret.Sanitize` + `400`자 상한을 적용하고, `web_extract`는 `https://` 스킴만 허용하며 DNS 해석 결과의 모든 IP(IPv4-mapped IPv6 포함)와 리다이렉트 모든 홉에 대해 루프백·RFC1918·링크로컬(`169.254.0.0/16`, `fe80::/10`)·CGNAT(`100.64.0.0/10`)·ULA(`fc00::/7`)·멀티캐스트를 차단(`ERR_SEARCH_SSRF`)한다. 모든 웹 반환 문자열은 `12 KiB`/`16 KiB` UTF-8 경계 절단 후 `--- [UNTRUSTED WEB RESULT: ...] ---` 경계로 감싸며 `PromptRequestsHandoffWrite`에 절대 투입하지 않는다.
  5. **한도 초과(`429`/`402`) 처리**: 기본 모드(`AutoFallback: false`)에서는 `ERR_SEARCH_QUOTA` 이벤트와 채팅 인라인 원클릭 타 엔진 전환 버튼을 제공하고, Settings에서 `AutoFallback`을 명시 활성화한 경우에만 `FallbackOrder` 내 다음 키 등록 엔진으로 1회 자동 재시도한다.
- **Alternatives and Reasons for Rejection (대안 및 기각 사유)**:
  - *공식 Go SDK 다수 도입*: 공급사별 SDK 의존성 비대화, HTTP 클라이언트/리다이렉트/레드액터 보안 정책 통제 분산 문제가 발생한다.
  - *고정 1종 검색엔진 또는 동일 공통 스키마 강제*: 각 엔진 고유의 특화 파라미터(`category`, `search_depth`, `vertical`, `country`/`lang`)와 본문 추출(`web_extract`) 유무 차이를 살리지 못하며 무료 티어 한도 초과 시 유연한 전환이 어렵다.
  - *실패 시 무조건 무고지 자동 폴백*: 사용자가 의도치 않은 유료/다른 엔진 크레딧이 소모될 수 있으므로 원클릭 전환을 기본값으로 두고 자동 폴백은 명시적 Opt-in으로 제한한다.
- **Consequences (영향)**: 무료 티어만으로도 5종 검색엔진을 목적에 따라 즉시 갈아끼우며 최신 문서·이슈 그라운딩이 가능하고, Vault v2·Redactor·`Paths`·6-슬롯 프롬프트·`SettingsDrawer` 탭 골격이 준비되어 Phase 2(`SKILL.md`)와 Phase 3(Git 원격 레포)를 일관된 아키텍처 위에 바로 적재할 수 있다.

---

## ADR-014: `agentskills.io` 표준 `SKILL.md` 앱 전용 Read-Only 저장, 3단계 점진적 로딩 및 AI 바이브 승인 저장 게이트 (`v0.5.0`)
- **Context (배경)**: 사용자가 반복적인 코드 리뷰·아키텍처 점검 지침을 `agentskills.io` 표준 `SKILL.md` 형식으로 재사용하고 싶으나, (1) 외부 오픈소스 프로젝트 내부의 `.agents/skills/`·`.claude/skills/`를 자동 신뢰하면 악성 프롬프트 인젝션이나 `scripts/` 임의 실행 위험이 발생하고, (2) 모든 스킬 본문을 매 턴 시스템 프롬프트에 전부 삽입하면 토큰 낭비와 Prefix KV 캐시 무효화가 일어나며, (3) AI가 생성한 스킬 초안을 사용자 확인 없이 디스크에 바로 저장하면 의도치 않은 영속 상태 오염·파일 충돌이 발생할 수 있다.
- **Decision (결정)**:
  1. **앱 전용 저장 격리 & `Capabilities by Absence` (`internal/skills`)**: 모든 스킬은 `%LOCALAPPDATA%\CodeMentor\skills\<skill-name>\` 아래에만 저장·로드하며 `os.OpenRoot` + 세그먼트별 `Lstat` + Windows `FILE_ATTRIBUTE_REPARSE_POINT` 검사로 경로 이탈·정션·심볼릭 링크를 차단한다. 분석 대상 프로젝트 폴더 내부의 `.agents/skills/`·`.claude/skills/`는 자동 로드하지 않으며(명시적 가져오기만 허용), `scripts/` 실행 기능은 백엔드·도구 어디에도 구현하지 않고 `HasScripts` 감지만 수행해 UI에 `Read-Only · 스크립트 실행 비활성` 배지를 표기한다. `allowed-tools` Frontmatter는 현재 턴 Read-Only 도구 집합(`list_dir`, `read_file`, `search_text`, `web_search`, `web_extract`, `read_skill`, `read_skill_resource`)과의 교집합 축소로만 해석하며 `SEC-F001` Hand-off 쓰기 권한을 절대 승격하지 않는다.
  2. **Pure-Go `gopkg.in/yaml.v3` 및 프론트엔드 `yaml` 무손실 검증**: 백엔드는 `yaml.Node`로 중복 키를 거부하며 Frontmatter의 `name` (`^[a-z0-9]+(?:-[a-z0-9]+)*$`, 1~64자, 폴더명 일치), `description` (비공백 1~1024자), `compatibility` (`<= 500`자), `allowed-tools` (공백 구분 문자열·배열 모두 지원), 파일 크기 `<= 64 KiB`, 유효 UTF-8·NUL 부재를 검증하고, `ParseDraftFromRawMarkdown` / `ValidateSkillDraft`는 검증된 원문 Frontmatter·확장 필드(예: `x-workflow-owner`)를 재직렬화로 손실시키지 않고 그대로 저장한다. 프론트엔드 `SkillAuthorModal`은 자체 줄 단위 파서 대신 `yaml` 패키지 기반 YAML 1.2 파서/직렬화기(`skillMarkdown.ts`)를 사용해 플로우 맵(`metadata: {k: v}`)·블록 스칼라·추가 도구를 무손실 보존하며, `raw -> form` 전환 시 중첩 객체·미지원 키를 fail-closed로 거부하고 확장 키가 있는 기존 스킬은 처음부터 `'raw'` 모드로 열어 보존한다(`DBG-F014`).
  3. **Layer 6 3단계 점진적 로딩(Progressive Disclosure)**: ① Layer 6에 활성(`ON`) 스킬의 `name`+1줄 요약(`8 KiB` UTF-8 상한, 권장 `20`개 이하)만 배치해 Layers 1~3 Prefix 캐시 바이트 불변률을 100% 보존하고, ② 필요 시 `read_skill`/`read_skill_resource`(`32 KiB` 상한, `references/`/`assets/`만 허용) 또는 Composer `/스킬` 명시 호출로 본문을 로드하며, ③ `EventChatSkillRead`와 `▸ SKILL` 접힘 바로 투명하게 감사 추적한다.
  4. **2종 AI 바이브 초안 작성 & 명시적 `[저장]` 게이트**: `Settings > 스킬`의 `SkillAuthorModal`(`GenerateSkillDraft`/`RefineSkillDraft`)과 채팅 중 `propose_skill_draft`·`DraftSkillFromMessage`는 모두 `ValidateSkillDraft` 검증과 미리보기/승인 카드만 생성하며 **디스크에는 어떤 파일도 쓰지 않는다**. 오직 사용자가 `[저장]` 또는 `[저장 후 켜기]` 버튼을 클릭할 때만 `SaveSkillDraft`가 `O_CREATE | os.O_EXCL`(비덮어쓰기 시 `ERR_SKILL_EXISTS`)로 원자 기록한다. `SkillAuthorModal`·`RemoteRepoModal`은 저장/열기 후 `finally`에서 `busy`를 먼저 해제한 뒤 `onClose`를 호출해 닫힘 가드와 경합하지 않는다(`DBG-F019`).
- **Alternatives and Reasons for Rejection (대안 및 기각 사유)**:
  - *프로젝트 내부 `.agents/skills` 자동 로딩 및 `scripts/` 샌드박스 실행*: 비신뢰 저장소 리뷰 시 공급망/프롬프트 인젝션 및 임의 명령 실행 표면이 열린다.
  - *모든 활성 스킬 본문을 시스템 프롬프트에 정적 주입*: 컨텍스트 예산을 빠르게 고갈시키고 스킬 본문이 길어질수록 비효율적이다.
  - *AI가 `propose_skill_draft` 호출 시 즉시 디스크에 `SKILL.md` 저장*: AI 오동작이나 인젝션 시 사용자 승인 없이 영구 지침이 설치된다.
- **Consequences (영향)**: Prefix 캐시를 깨지 않고도 열려 있는 대화 도중 `SKILLS` 팝오버나 `Settings`에서 스킬을 즉시 켜고 끄며 `/스킬`로 정밀 호출할 수 있고, 비개발자·바쁜 개발자도 AI와 대화하거나 바이브 생성 모달을 통해 표준 규격 `SKILL.md`를 안전하게 제작·검증·관리할 수 있다.

---

## ADR-015: GitHub/GitLab 패시브 원격 그라운딩, 3단 CLI·자체 PAT 분기 및 원격 Hand-off 저장 분리 (`v0.6.0`)
- **Context (배경)**: 사용자가 로컬에 미리 clone하지 않은 GitHub/GitLab 또는 사내 Self-hosted Git 저장소를 직접 CodeMentor로 열어 리뷰·조언을 받고자 하나, (1) 모든 사용자가 `gh`/`glab` CLI를 설치·로그인한 상태는 아니며, (2) HTTPS PAT를 URL(`https://token@host/...`)이나 `git -c http.extraHeader=...` 명령줄 인자로 넘기면 Windows 프로세스 명령줄 조회·에러 로그에 평문이 노출될 수 있고, (3) 악성 원격 레포의 심볼릭 링크·`post-checkout` 훅·`ext::` 프로토콜·HTTP 리다이렉트·글로벌 `.gitconfig` `insteadOf`·LFS smudge 필터·무검증 SSH 호스트 키(`StrictHostKeyChecking=no`)가 위험할 수 있으며, (4) 원격 캐시 디렉터리 내부에 Hand-off 문서를 쓰면 클론 캐시가 오염되거나 `git reset --hard` 동기화 시 손실될 수 있다.
- **Decision (결정)**:
  1. **시스템 `git.exe` + `gh`/`glab` 3단 환경 진단 및 호스트 바인딩 분기 (`internal/gitremote`)**: `DiagnoseGitEnv`로 1층(`git.exe`)·2층(`gh auth status` / `glab auth status` — `--show-token` 금지)·3층(SSH Agent·`~/.ssh/`·Vault 슬롯)을 비파괴 `5s` 타임아웃 내 진단한다. `customGitPath`와 `sshKeyPath`는 `SaveGitConfig`와 실행 시점 모두에서 UNC(`\\`)·리파스 포인트·비정규 파일·비-`git.exe`를 차단(`ValidateCustomGitPath`, `ValidateSSHKeyPath`)한다. 호스트(`github.com`, `gitlab.com`, 사내 호스트)별 `authMode`(`auto`/`cli`/`vault_pat`/`ssh_key`/`anonymous`)는 파싱된 URL(퍼센트 인코딩·제어문자·SSH 사용자명 주입 거부)의 `NormalizedHost`가 등록된 호스트와 정확히 일치할 때만 자격증명을 공급한다.
  2. **URL/인자/임시파일 노출 0건 `GIT_ASKPASS` 호스트 바인딩 Loopback IPC (`askpass.go` + `main.go`)**: 자체 PAT 및 선택적 SSH 패스프레이즈는 `vault.bin` v2(`git:pat:<host>`, `git:ssh_passphrase:<host>`)에 DPAPI 보관하며, Git 실행 직전 `127.0.0.1:0`에 일회성 난수 `nonce` 및 모드(`AskPassModeGitPAT` / `AskPassModeSSHPassphrase`)로 분리된 짧은 수명의 HTTP 서버를 열고 `GIT_ASKPASS=<CodeMentor.exe>` + `CODEMENTOR_ASKPASS_MODE=1`을 자식 프로세스에만 주입한다. Git PAT 요청 시 프롬프트 대상 URL이 기대 호스트(`https://<expectedHost>`)와 일치하지 않으면 `403`으로 차단하고, 클라이언트는 루프백 URL 검증·리다이렉트 차단을 거쳐 stdout으로 응답한 뒤 즉시 `ZeroBytes` 소거한다.
  3. **악성 원격 레포 방어 플래그·SSH `BatchMode` 분기 & SSH TOFU (`known_hosts`)**: 모든 `git` 호출에 `GIT_TERMINAL_PROMPT=0`, `GIT_CONFIG_NOSYSTEM=1`, `GIT_CONFIG_GLOBAL=<.empty_gitconfig>`, `-c core.symlinks=false`, `-c core.hooksPath=<빈 더미 경로>`, `-c core.fsmonitor=false`, `-c http.followRedirects=false`, `-c protocol.allow=never`, `-c protocol.ext.allow=never`, `-c protocol.file.allow=never`, `-c protocol.http.allow=never`, `-c protocol.https.allow=always`, `-c protocol.ssh.allow=always`, `-c filter.lfs.smudge=`, `-c filter.lfs.process=`, `-c filter.lfs.required=false`를 강제한다. `StrictHostKeyChecking=yes`를 항상 유지하며, `-i <key>`는 `ssh_key` 모드 전용, `-o BatchMode=no -o PasswordAuthentication=no -o KbdInteractiveAuthentication=no -o NumberOfPasswordPrompts=1 -o PreferredAuthentications=publickey` + `SSH_ASKPASS_REQUIRE=force`는 Vault 패스프레이즈가 등록된 `ssh_key` 모드에서만 활성화해(OpenSSH 10.2p1 `SSH_ASKPASS` 패스프레이즈 프롬프트 허용 및 서버 비밀번호 인증 차단) 그 외 모든 경우 `BatchMode=yes`를 보존한다(`DBG-F011/XPF-F003`). 미등록 SSH 호스트는 검증된 `host`/`port`와 `--` 구분자 및 Git for Windows `ssh-keyscan.exe` 폴백으로 SHA-256 핑거프린트 계산 및 호스트 토큰 일치 검증 후 `ERR_SSH_HOST_KEY_UNKNOWN`으로 UI 확인 모달(`ConfirmSSHHostKey`)을 거쳐 `Paths.KnownHostsFile`에 저장한다.
  4. **Shallow Mirror `os.OpenRoot` 재사용, 트랜잭션 교체/HEAD 식별 실패 롤백·미복구 마커, 포트 격리, 구버전 기록 승계(부분 실패 보고) & 원격 Hand-off 저장 분리**: `%LOCALAPPDATA%\CodeMentor\repos\<repoKey>\`에 `CanonicalRemoteEndpoint(url) + "@" + branch` 기반 해시 키(HTTPS `:443`·SSH `:22` 기본 포트 생략, 비기본 포트 보존, SCP/SSH 정규화, `IMP-F015`)로 `--depth 1 --single-branch --no-recurse-submodules` (`120s` 타임아웃, 기본 `500 MiB` 상한 `100~2048`) 원자 클론 후 `workspace.OpenWithGrounding`을 마운트한다. `SyncRepo` 중 상한 초과 시 대상 캐시를 즉시 폐기하고 `SwitchRemoteBranch`는 동기화 실패를 `OpenRemoteRepo` 폴백으로 은폐하지 않는다(`XPF-F004`). 워크스페이스/Git 전환과 `SendMessage` 간 직렬화 가드를 두고, 동일 캐시 교체 시 열린 `os.Root` 핸들을 먼저 해제한 뒤 `.old-*` 백업 삭제 전에 `rev-parse --short=7 HEAD` 식별 및 사이드카 메타데이터를 먼저 저장하며, `CloneOrOpen`·`SyncRepo`에서 `HEAD` 식별 실패/빈 결과·용량 측정 실패·메타 저장 실패 시 새 체크아웃을 격리 후 `.old-*` 백업(또는 `SyncRepo` 이전 `HEAD`)을 롤백한다. 복구가 실패하면 `<repoKey>.unrecovered` 지속 마커를 기록하고 `ErrCacheRollbackFailed`를 반환해 다음 열기·앱 재시작 후에도 정상 캐시로 재사용하지 않으며, `CloneOrOpenWithHooks` 캐시 재사용 경로는 실제 체크아웃 `git rev-parse --short=7 HEAD`가 사이드카 `CommitSHA`와 일치할 때만 재사용(불일치·미복구 시 새로 클론 후 성공 저장 시점에만 마커 해제)한다(`DBG-F012`). `openRemoteRepoUnlocked`·`SyncCurrentRemoteRepo`는 실패 복구 시 `VerifyCachedMetaVersion` 통과 시에만 기존 캐시를 유지/재마운트하며 불일치 시 연결 해제한다. `SyncCurrentRemoteRepo` 후에도 열린 세션의 `PinnedProjectMap`/`PinnedWorkspaceRules`는 Prefix Cache 유지를 위해 불변으로 둔다. 구버전 `<host>/<slug>@<branch>` 해시 버킷의 대화·인계 문서는 구버전 사이드카 메타가 현재 정규화 엔드포인트·브랜치와 일치할 때만 중복/덮어쓰기 없이 자동 승계하고(`IMP-F016`), 일부 항목 이관이 실패(잠금 등)하면 `WorkspaceSummary.LegacyMigrationWarning`에 남은 수량과 재시도 안내를 채우고 `ERR_LEGACY_MIGRATION_PARTIAL` 오류를 반환해 UI 배너 `[승계 재시도]`·재열기·`Settings > Git`에서 후속 복구할 수 있게 하며, 모호한 버킷은 보존 후 `ListLegacyRemoteHistories`/`AdoptLegacyRemoteHistory`로 명시 복구한다. 원격 워크스페이스에서 작성되는 모든 Hand-off 문서는 `ComputeRemoteWorkspaceHashForURL`(비기본 포트·대소문자 구분 브랜치 포함)을 키로 `%LOCALAPPDATA%\CodeMentor\remote_handoffs\<workspaceHash>\`에 격리 저장하며, `OpenHandoffFolder`는 `createIfMissing := ws.IsRemote()`로 분기한다(`XPF-F005`).
- **Alternatives and Reasons for Rejection (대안 및 기각 사유)**:
  - *`git` 실행 인자 `-c http.extraHeader=Authorization:...` 또는 URL 토큰 결합*: Windows 프로세스 명령줄 조회·Git 오류 메시지로 토큰이 노출될 수 있다.
  - *Pure-Go `go-git` 단독 사용*: Windows 사내 프록시·GCM·`gh`/`glab` CLI credential helper·SSH Agent/PKCS 연동 호환성이 떨어진다.
  - *SSH `StrictHostKeyChecking=no` 또는 `go-git` `InsecureIgnoreHostKey`*: MITM 공격에 무방비하므로 명시적 TOFU 확인 모달로 대체한다.
  - *원격 클론 캐시 내부 `_codementor_handoff/` 기록*: `git fetch` + `reset --hard` 동기화나 캐시 삭제 시 사용자 Hand-off 문서가 유실·오염될 위험이 있다.
- **Consequences (영향)**: `git` CLI나 `gh`/`glab` 인증 유무에 상관없이 3단 인증 분기로 즉시 원격 GitHub/GitLab/사내 저장소를 Read-Only 그라운딩할 수 있고, 원격 저장소 파일·Hand-off 문서·자격증명이 로컬과 완전히 안전하게 분리된다.

---

## ADR-016: 원본 비수정 정체성 정비, Pure-Go 문서 확장(`PPTX`/`HWPX`/`IPYNB`), 대용량 구조화 프리뷰 및 Grep 보강 (`v0.6.1`)
- **Context (배경)**: `v0.7.0` 1단계(`v0.6.1`)에서 (1) 향후 `v0.7.0` 내보내기(`SaveFileDialog`) 및 `v0.8.0+` 확장과 일관성을 맞추기 위해 앱 전체 정체성을 단순 `"Read-Only 앱"`에서 **"원본 코드·로컬 데이터 비수정 (Zero-Edit)"**으로 명확히 구분하고 `"Read-Only"`를 파일 탐색 도구 경계로 한정할 필요가 있으며, (2) Gemini Files API에 의존할 수 없는 저사양 로컬 모델(`openai_compat`) 및 텍스트 모델에서도 `.pptx`, `.hwpx`, `.ipynb`와 대용량 `.csv`/`.tsv`/`.json`/`.log`를 컨텍스트 폭발 없이 읽을 수 있어야 하고, (3) 1줄 64 KiB 초과 minified 파일에서 `read_file`이 `bufio.Scanner` 한계로 0바이트를 반환하는 문제와 `search_text`의 정규식/하위 경로/문맥 줄 부족을 해소해야 한다.
- **Decision (결정)**:
  1. **외부 Go 의존성 0개 Pure-Go 추출기 확장 (`office_extract.go`)**: 기존 `openBoundedZip` (`25 MiB` 아카이브, `50 MiB` 압축 해제, `500` 엔트리 상한)을 재사용해 `.pptx`(`office_pptx`, 발표 순서 `p:sldIdLst` + `presentation.xml.rels` 기준 표시 순번 및 미존재 시 `slideN.xml` 숫자순 폴백 `<= 100`장·표·슬라이드 관계 기반 발표자 노트), `.hwpx`(`office_hwpx`, `mimetype`/`Contents/section0.xml` 검증·섹션 숫자 오름차순 `<= 50`·중첩 표 평탄화), `.ipynb`(`notebook_ipynb`, `<= 10 MiB` JSON + `cells` `<= 300` 검증, `image/*`·`text/html`·base64 출력 완전 제거 및 셀당 텍스트 출력 `<= 1 KiB`)를 구현하고 기존 `TransportOfficeExtractedText` 경로를 재사용한다.
  2. **공통 추출 캡 & 저사양 예산 연동 (`CapExtractedDocument`)**: `.docx`/`.xlsx`/`.pptx`/`.hwpx`/`.ipynb` 추출 결과를 모두 `CapExtractedDocument(outline, body, maxBytes)`로 통과시켜 상단에 구조 목차를 제공하고 `EffectiveExtractedTextCap(spec)` = `clamp(floor(usableBudget * 3.5 * 0.40), 8 KiB, 64 KiB)` UTF-8 룬 경계로 절단한다.
  3. **대용량 `CSV`/`TSV`/`JSON`/`LOG` 스마트 프리뷰 (`structured_preview.go`)**: `16 KiB` 또는 `150`줄 초과 시 최대 `2 MiB` 스캔으로 스키마·추론 타입·요약·샘플·에러 라인을 `<= 24 KiB`로 추출하고, `EstimateSingleAttachment`와 `PrepareAttachments`가 동일 `buildTextInlinePart` 경로를 공유한다.
  4. **`read_file` 장문 1줄 복구 & `search_text` 하위 호환 확장 (`reader.go`, `advisor`)**: `read_file`을 스트리밍 라인 리더로 전환해 첫 줄 `64 KiB` 초과 시에도 UTF-8 안전 Prefix와 `[single line truncated at 64 KiB]`를 반환하며, `search_text`에 선택 파라미터 `regex`(Go RE2 `(?i)`, `<= 200`자)·`path_prefix`(경로 탈출 차단)·`context_lines`(`0..2`)를 추가한다.
- **Alternatives and Reasons for Rejection (대안 및 기각 사유)**:
  - *외부 CGo/Python/Pandoc 기반 문서 파서 도입*: 단일 Windows EXE 무설치 배포성과 Zip-Bomb 제어력을 훼손한다.
  - *소형 CSV/JSON/LOG 파일까지 무조건 요약으로 대체*: 16 KiB 이하 소형 설정·픽스처 파일의 정확한 원문 가독성을 해친다.
- **Consequences (영향)**: 외부 Go 의존성 증가 `0`개로 한국어 실무 포맷(`.hwpx`, `.pptx`, `.ipynb`, 대용량 로그/데이터)을 로컬·클라우드 모델 모두에서 안전하게 분석할 수 있으며 UI 예상 토큰과 실제 전송 토큰이 100% 일치한다.

---

## ADR-017: 콘텐츠 전용 텍스트 배율(`50%~200%`), 2-모드 클립보드·TSV 및 드래그 선택 바 (`v0.6.2`)
- **Context (배경)**: `420 × 680 px`(최소 `360 × 540 px`) 세로 창에서 가독성 확대(`> 100%`)를 지원할 때 상단 툴바와 드로어 크롬까지 함께 커지면 가로 오버플로가 발생하며, Office/메신저용 서식 붙여넣기·터미널/메모장용 표 정렬 텍스트 붙여넣기·엑셀용 TSV·부분 드래그 선택 복사를 일관되게 제공해야 한다.
- **Decision (결정)**:
  1. **콘텐츠 전용 CSS 스케일링 + 영속 설정**: `WindowPreferences.ContentScalePct` (`50..200`, 10단위 반올림, 기본 `100`)와 `WindowService.SetContentScale`을 추가해 `config.json`에 즉시 저장하고, `.shell`의 `--content-scale` 변수를 `.md-body`(제목·문단·목록·표·인용구·인라인 코드·코드 블록·KaTeX)·사용자 메시지·`THINKING`·`HandoffDrawer` 미리보기/편집기·`Composer` 입력창에만 적용한다. `HeaderBar`, `WorkspaceStrip`, `ChatControlTelemetryBar`, 드로어 헤더/버튼 크롬은 고정한다.
  2. **공용 2-모드 + 원문 클립보드 (`clipboard.ts`)**: `copyRichHTML`(DOMPurify 정화 유지, Word/Outlook/Notion용 인라인 `style` 주입, Mermaid `<svg>` 및 Chart `<canvas>` 2x PNG data URI 인라인 + 실패 시 코드 폴백, `ClipboardItem`), `copyPlainTextPreservingTables`(Markdown 기호 제거 + `eastAsianWidth` 동아시아 문자폭 `|`/`─` 정렬 표), `extractTableTSV`, `copyMarkdownRaw`를 단일 모듈로 통합한다.
  3. **드래그 선택 플로팅 바 (`SelectionToolbar.svelte`)**: `.md-body` 및 `HandoffDrawer` 미리보기에서 비어 있지 않은 선택(`Range`) 시 `z-index: 30` 플로팅 바로 `서식 복사` / `텍스트 복사`를 제공한다.
- **Alternatives and Reasons for Rejection (대안 및 기각 사유)**:
  - *WebView `ZoomFactor` 또는 루트 `html` 폰트 크기 일괄 변경*: 좁은 `360px`/`420px` 상단 헤더·컨트롤 바까지 커져 가로 스크롤바와 줄바꿈 붕괴를 일으킨다.
  - *클립보드에 원문 Markdown 단일 포맷만 제공*: 일반 업무 문서·엑셀·메일 붙여넣기 시 마크다운 기호나 표 깨짐 문제가 남는다.
- **Consequences (영향)**: `50%~200%` 전 배율에서 창 레이아웃 무결성(가로 오버플로 0건)과 실무형 다중 포맷 복사 UX를 동시에 확보한다.

---

## ADR-018: UI 전용 결과물 파일 내보내기(`ExportService`) 및 Pure-Go 한국어 PDF 텍스트 추출 통합 (`v0.7.0`)
- **Context (배경)**: `v0.7.0` 최종 단계에서 사용자가 조언자 응답, 코드/다이어그램 블록, Hand-off 미리보기, 또는 드래그 선택 영역을 Word(`.docx`)·고해상도 이미지(`.png`/`.jpg`)·인쇄용 벡터 `.pdf`로 직접 저장할 수 있어야 하며, 동시에 `v0.7.0` §5.2 스파이크 게이트 결과에 따라 로컬/비-PDF 지원 모델에서도 한국어 PDF 첨부를 안전하게 읽을 수 있어야 한다.
- **Decision (결정)**:
  1. **UI 전용 `ExportService` (AI 도구 비노출)**: `ExportService`(`GetExportCapabilities`, `ExportDOCX`, `ExportImage`, `ExportPDF`)는 오직 프론트엔드 클릭 + OS `SaveFileDialog`를 통해서만 경로를 확정하며, `AdvisorToolDefs` / `AdvisorToolDefsWithOptions`에 절대 등록하지 않아 LLM이 임의 경로에 파일을 기록하지 못하게 차단한다.
  2. **Pure-Go `.docx` / 매직 검증 이미지 / 격리 헤드리스 PDF + 인쇄 폴백**:
     - `.docx`(`docx_writer.go`): 외부 의존성 없이 `archive/zip`+`encoding/xml`로 `Malgun Gothic`/`Consolas`/표(`#D8DDE3`, 헤더 `#F1F3F5`)/코드음영(`#F6F7F8`)/XML 1.0 제어문자 정화 및 검증된 PNG 임베드(`image/png.DecodeConfig`, ≤5 MiB/장, ≤20장)를 생성하며, `ExportBlock.Runs`/`ItemRuns`(`TextRun`: `bold`/`italic`/`code`/`strike`) 및 재귀 중첩 목록 `ExportBlock.ListItems`(`ListItem`: `Depth`·`Ordered`·`Index`·`Runs`, `w:left = 360 * (depth + 1)` 들여쓰기 및 깊이별 불릿 `•`/`◦`/`▪`)을 통해 한 문단·목록·인용구 안의 인라인 서식과 다단계 계층을 보존한다(`Text`/`Items` 평문 입력과 하위 호환).
     - `.png`/`.jpg`(`image_export.go`, `clipboard.ts`, `exportCapture.ts`, `SelectionToolbar.svelte`): 단독 블록(`.md-visual-block`, `.md-code-block`) 루트 전달 시 외곽 래퍼와 캔버스/SVG 실체를 유지하고, 드래그 선택(`Range`) 전달 시 `materializeRangeFragment`가 `cloneContents()` 전 교차하는 라이브 `<canvas>`/`<svg>`/`.md-visual-block`을 임시 식별(`data-cm-live-*`, `finally` 즉시 정리)해 실제 픽셀을 `2x PNG` `<img>`로 실체화(미선택 차트 제외)하며 선택을 감싸는 인라인 조상(`strong`/`em`/`code`/`del`, `[data-selectable-content="true"]` 경계 이내)까지 복원한 뒤 2x 캡처(`16,384 px` 높이 가드, 이미지 디코딩 완료 대기) 후 백엔드 `25 MiB` 상한·`PNG`/`JPEG` 매직 바이트 재검증을 거쳐 `AtomicWriteFile`로 저장한다.
     - `.pdf`(`pdf_export.go`, `browser_locator.go`): UNC/리파스 포인트를 제외한 표준 Edge/Chrome을 탐지해 DOMPurify 결과에 `<script>`/`on*`/`javascript:` Go 측 재차단 및 강제 CSP(`<meta ... content="default-src 'none'; img-src data:; style-src 'unsafe-inline'; font-src data:;">`)를 주입한 임시 HTML을 `--headless=new --disable-javascript --print-to-pdf`(`15s`, `HideWindow: true`, `tmp_export/` 즉시 삭제)로 변환한다. 브라우저 미탐지 시 `FallbackPrintRequired: true`를 반환해 `#codementor-print-stage` 격리 인쇄(`window.print()`)로 자동 폴백한다.
  3. **한국어 PDF 텍스트 레이어 추출 게이트 통과 및 통합 (`pdf_extract.go`)**: 2026-11-30 스파이크 검증 결과(실제 Chrome headless 한국어 PDF 204/204 = `100.0%`, Word 스타일 `Identity-H`/`beginbfchar` 36/36 = `100.0%`, 한컴 스타일 `beginbfrange`/`TJ` 40/40 = `100.0%`, 스캔 이미지 PDF `ERR_PDF_SCANNED_NO_TEXT` 탐지, Zlib 폭탄/손상 입력 0 패닉 · 외부 Go 의존성 0개)가 기준(≥ 95%)을 충족했으므로 `!caps.SupportsPDF` 모델 및 비-Gemini 대용량 PDF에 대해 `TransportOfficeExtractedText` 자동 폴백(`MaxPDFArchiveBytes = 25 MiB`, `MaxPDFPages = 100`, `CapExtractedDocument` 예산 연동, 비공백 `< 40`자 시 `ERR_PDF_SCANNED_NO_TEXT`)을 통합한다. 동일 페이지에서 반복 호출되는 Form XObject(`/Do`)는 재귀 활성 스택(`delete(activeForms, ref.num)` 해제)으로 순환 참조만 차단하고 정상 재사용 문구는 깊이(`8`)·호출 수(`256`)·페이지 출력(`128 KiB`) 한도 내에서 매 호출마다 온전히 추출한다.
- **Alternatives and Reasons for Rejection (대안 및 기각 사유)**:
  - *외부 `dslipak/pdf` 또는 headless Chromium 번들링*: 외부 의존성(BSD/구버전 `/ObjStm` 한계)과 100MB+ 바이너리 비대화를 피하고 단일 EXE 경량성(`Apache-2.0` 무오염)을 유지한다.
  - *`ExportService`를 LLM Tool로 겸용 노출*: 모델이 `SaveFileDialog` 없이 자율 쓰기를 시도할 위험이 생긴다.
- **Consequences (영향)**: 외부 Go 의존성 추가 없이 `.docx`/`.png`/`.jpg`/`.pdf` 내보내기와 로컬 한국어 PDF 분석을 모두 단일 EXE로 제공한다.

---

## ADR-019: Agent Browser 공용 탐색기, Headless CDP 코어 및 2중 네트워크·비파괴 보안 게이트 (`v0.7.1`)
- **Context (배경)**: `v0.8.0` Agent Browser 구현의 첫 단계(`Phase 1 · v0.7.1`, `docs/handoff/v0.8_roadmap_handoff.md` §3)로서, 무거운 Chromium 번들링 없이 이미 설치된 Windows 시스템 Edge/Chrome을 안전하게 실행하고, 외부 웹(`external_web`) SSRF·DNS Rebinding 및 로컬 프리뷰(`local_preview`) 타 포트/사설 IP 침투(`RISK-12`), 상태 변경(`POST`/`PUT`/`PATCH`/`DELETE`), 비안전 DOM 클릭 위험을 코어 엔진 계층에서 선행 차단해야 한다. 또한 PDF 내보내기(`internal/export`)와 에이전트 브라우저(`internal/browser`)가 동일한 실행 파일 보안 검증 로직을 공유해야 한다.
- **Decision (결정)**:
  1. **공용 실행기 탐색·검증 승격 (`internal/browser/locator.go` + `internal/export/browser_locator.go` 위임)**: `ValidateBrowserExecutablePath`/`LocateSystemBrowser`/`ResolveBrowserExecutable`/`DiagnoseBrowser`의 단일 진실 공급원을 `internal/browser`에 두고, `internal/export`는 기존 센티널 오류(`export.ErrBrowserUnavailable`, `export.ErrUnsafeBrowserPath`)를 유지하는 위임 래퍼로 연결한다. `customBrowserPath`가 지정된 경우 UNC·심볼릭 링크·NTFS 리파스 포인트·비-`msedge.exe`/`chrome.exe`를 거부하고, 실패 시 시스템 기본 브라우저로 무음 폴백하지 않는다(Fail-Closed).
  2. **Headless 전용(`--headless=new`) + Windows Job Object + 유휴 수명주기 (`manager.go`, `process_windows.go`)**: 개인 브라우저 프로필과 분리된 `%LOCALAPPDATA%\CodeMentor\browser_tmp\<rand>` 임시 프로필을 사용하고, `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE` 커널 보호·`IdleTimeoutMinutes`(`3..30분`, 기본 `10분`) 워치독·`Disconnect`/`SetMode` 시 즉시 프로세스 종료 및 임시 폴더 삭제를 강제한다. `github.com/coder/websocket`만 직접 의존성으로 승격해 순수 Go CDP 클라이언트(`16 MiB` 읽기 상한, 비동기 이벤트 디스패치로 `Fetch.requestPaused` 데드락 방지)를 구현한다.
  3. **2중 네트워크·비파괴 격리 (`RISK-12`, `proxy.go` + `fetch_guard.go`)**:
     - 제1방어선: `--proxy-server=http://127.0.0.1:<ephemeral>` 및 `--proxy-bypass-list=<-loopback>`을 결합한 Go 로컬 루프백 강제 프록시. Mode A(`external_web`)는 `https://` 공인 IP만 허용하며 검증된 IP로 직접 다이얼(IP Pinning)해 DNS Rebinding TOCTOU를 차단한다. Mode B(`local_preview`)는 단일 승인 루프백 오리진(`http://localhost:<port>` 또는 `http://127.0.0.1:<port>`, 동일 오리진 `ws://` HMR 포함)과 `search.IsPublicIP` 검증을 통과한 공인 `https://` `GET`/`HEAD` 서브요청만 허용하고 타 로컬 포트·사설 IP·메타데이터를 전면 차단한다.
     - 제2방어선: CDP `Fetch.enable`로 모든 요청·리다이렉트·위험 스킴(`file://`, `chrome://`, userinfo 등)과 비-읽기 메서드(`POST`/`PUT`/`PATCH`/`DELETE`)를 차단하고, 다운로드·권한·JS 다이얼로그·파일 선택기를 자동 거부/취소한다.
  4. **관찰 & 6단계 `click_safe` 가드레일 (`snapshot.go`, `capture.go`, `console.go`, `interact.go`)**: AX Tree 스냅샷(`<= 24 KiB`), 콘솔/네트워크 요약(`<= 16 KiB`, `secret.Sanitize`), 최상위 문서 전용 응답 이력(`mainDocResponses`) 및 확정 상태(`confirmedMainStatus`)와 서브프레임 `Document` 응답 분리 격리(`64+` 하위 프레임 로드 및 동일 문서 `#` 프래그먼트 이동에서도 본문 HTTP 상태 독립 보존), 뷰포트 스크린샷(반응형 측정 3프리셋 `desktop 1280×800` · `tablet 768×1024` · `mobile 390×844`, 축별 `<= 1280×1024 px`, 총 픽셀 `<= 1,024,000 px`, `<= 2 MiB`, `secret.Sanitize` URL, 메모리 링 버퍼 `20`장 전용) 및 `scroll`·`viewport`·스냅샷 발급 `target_id` 기반 6단계 허용 목록 `click_safe`만 허용한다.
  5. **선행 세션·설정 스키마 정합 (`paths.go`, `config_store.go`, `session_store.go`)**: `Paths.BrowserTmpDir`, `BrowserConfig`, `RecentLocalPreviews`, `BrowserReadRecord`(이미지 바이너리/base64 `0B` 메타데이터 전용)을 먼저 고정한다. 활성 런타임 모드·승인 로컬 오리진은 디스크에 영속화하지 않아 앱 재시작 시 항상 `OFF`로 부팅한다.
- **Alternatives and Reasons for Rejection (대안 및 기각 사유)**:
  - *Headless Chromium 또는 Playwright/Puppeteer 바이너리 번들링*: 단일 EXE 배포 크기 급증(100MB+) 및 외부 런타임 의존성 도입을 초래한다.
  - *가시(Headed) 창 + 개인 프로필/수동 로그인 허용*: 개인 쿠키·인증 토큰 노출 및 비파괴 경계 붕괴 위험이 크다.
  - *CDP URL 검사 단독 의존*: Chromium 내부 리다이렉트·루프백 우회·DNS Rebinding에 취약하므로 Go IP-pinned 강제 프록시와 2중으로 잠근다.
- **Consequences (영향)**: 외부 무거운 브라우저 의존성 없이 `v0.7.2`(Advisor 5종 도구·Mode A 출처 검증·3사 Vision 연동)와 `v0.8.0`(UI/`BrowserService`)이 안전하게 결합할 수 있는 검증된 코어 보안 백본이 완성된다.

---

## ADR-020: Agent Browser 도구 루프, Mode A URL 출처 경계 및 3사 프로바이더 Vision 전달 (`v0.7.2`)
- **Context (배경)**: Phase 1 (`v0.7.1`)의 `internal/browser` 코어 백본을 실제 LLM 조언자 대화 루프(`internal/advisor`) 및 3사 스트리밍 프로바이더(`internal/llm/providers`)에 안전하게 연결해야 한다. 특히 ① 비공개 워크스페이스 코드 유출 방지를 위한 Mode A 임의 URL 탐색 차단, ② 브라우저 미활성 시 KV 캐시 앞단(`Layer 1~3`) 불변성 유지, ③ `[UNTRUSTED BROWSER SNAPSHOT]`의 `SEC-F001` 권한 승격 차단, ④ OpenAI Chat Completions의 `role: "tool"` 문자열 전용 제약을 포함한 3사 멀티모달 `ToolResult.Parts` 전달 규격 정합이 필요하다.
- **Decision (결정)**:
  1. **조건부 5종 브라우저 도구 (`AdvisorToolDefsWithOptions`)**: `BrowserMode != ModeOff && caps.SupportsTools`일 때만 `browser_open`, `browser_snapshot`, `browser_screenshot`, `browser_console_network`, `browser_interact`를 노출한다(UI 전용 `ExportService`/`BrowserService` 네이밍·기능 비침범).
  2. **Mode A 출처 검증 게이트 (`internal/advisor/browser_guard.go`)**: `AllowArbitraryPublicHttps == false`(기본값)일 때 `browser_open` 대상은 **사용자 발화(`Role == "user"`) 이력 또는 현재 턴 `web_search` 결과(`SearchReadRecord.Sources[].URL`)에 등장한 `https://` 오리진**으로만 제한한다(`ERR_BROWSER_ORIGIN_NOT_GROUNDED`). 워크스페이스 코드·어시스턴트 응답·웹/스냅샷 본문에 삽입된 임의 호스트 URL로의 자율 이동을 차단한다.
  3. **턴당 예산 및 동적 Layer 6 주입 (`loop.go`, `modes.go`)**: `MaxBrowserToolCallsPerTurn = 6`, `MaxBrowserScreenshotsPerTurn = 2`, 브라우저 활성 시 합산 턴 예산 `+4회 / +24 KiB`를 가산한다(초과 시 `activeTools`에서 `browser_*` 또는 `browser_screenshot` 동적 제거). 브라우저 상태·정책·Vision 여부는 동적 Tail인 **Layer 6**에만 추가해 `Layer 1~3` Prefix 바이트를 100% 보존하며, 모든 브라우저 텍스트 출력은 `--- [UNTRUSTED BROWSER SNAPSHOT] ---` 경계로 래핑해 `SEC-F001`(`allowHandoffWrite`)와 분리한다.
  4. **3사 프로바이더 멀티모달 `ToolResult.Parts` 어댑터 (`llm/types.go`, `providers/*.go`)**:
     - **Anthropic**: `len(tr.Parts) > 0`일 때만 `tool_result.content`를 `[text, image(base64)]` 블록 배열로 직렬화(미포함 시 기존 문자열 유지).
     - **Gemini**: 동일 `role: "user"` 턴에서 모든 `FunctionResponse` 파트 뒤에 형제 `InlineData` 파트를 부착.
     - **OpenAI 호환**: 연속된 `role: "tool"` 문자열 메시지를 모두 먼저 배치한 뒤, 배치가 끝나면 이미지 첨부가 있는 경우에만 단일 합성 `role: "user"` (`text` 신뢰 경계 + `image_url`) 메시지를 이어 붙여 멀티 툴콜 HTTP 400 및 규격 충돌을 방지한다.
     - **비-Vision 모델 보호**: `!caps.SupportsVision`일 때 이미지 바이트를 절대 첨부하지 않고 텍스트 스냅샷(`browser_snapshot`) 안내로 대체한다. `session.BrowserReadRecord`에는 여전히 메타데이터(`0B` 바이너리)만 기록한다.
- **Alternatives and Reasons for Rejection (대안 및 기각 사유)**:
  - *Mode A에서 모든 공인 HTTPS URL 기본 허용*: 로컬 비공개 코드를 읽은 모델이 프롬프트 인젝션 URL 쿼리에 코드를 실어 외부로 유출할 위험이 있다.
  - *OpenAI `role: "tool"` 본문에 직접 `image_url` 배열 전송 또는 툴 사이 `role: "user"` 삽입*: OpenAI 호환 엔드포인트가 `tool` 역할의 비문자열 배열이나 연속 `tool_calls` 사이의 `user` 메시지에 HTTP 400을 반환한다.
- **Consequences (영향)**: 3사 Vision 및 텍스트 전용 모델 모두에서 캐시 히트와 `SEC-F001`/코드 유출 방어를 유지한 채 브라우저 도구를 안전하게 구동할 수 있으며, Phase 3 (`v0.8.0` UI 및 `BrowserService`)만 연결하면 즉시 제품 완성에 도달한다.

---

## ADR-021: `BrowserService` UI-Only 경계, 메모리 전용 캡처 프리뷰 및 `420×680` 컴팩트 브라우저 UI (`v0.8.0`)
- **Context (배경)**: Phase 1(`internal/browser` 격리 코어)과 Phase 2(`internal/advisor` 5종 도구 + 3사 Vision `ToolResult.Parts`)를 사용자가 `420 × 680 px`(최소 `360 × 540 px`) 컴팩트 단일 창에서 안전하게 제어하고 검증할 수 있어야 한다. 동시에 `RISK-12`~`RISK-15` 원칙(재시작 시 `OFF` 복귀, 워크스페이스 전환·닫기·앱 종료 시 브라우저 프로세스/프로필 즉시 파기, 세션 JSON 내 이미지 바이너리 `0B`, UI 전용 서비스의 AI 도구 미노출, `customBrowserPath` 공용 검증)을 앱 서비스와 Svelte 5 UI 전체에서 강제해야 한다.
- **Decision (결정)**:
  1. **UI 전용 `BrowserService` (`internal/app/browser_service.go`, 10번째 Wails 서비스)**: `GetStatus`, `SetMode`, `Disconnect`, `TestLocalPreview`, `GetCapturePreview`, `SaveBrowserConfig` 6개 메서드를 Wails 바인딩으로만 노출하고 `AdvisorToolDefsWithOptions`에는 절대 등록하지 않는다. `SaveBrowserConfig`는 `CustomBrowserPath`가 비어 있지 않을 때 저장 전에 `browser.ValidateBrowserExecutablePath`로 UNC/리파스/파일명(`msedge.exe`/`chrome.exe`)을 선검증하며, `ExportService` 역시 동일 `cfg.Browser.CustomBrowserPath`와 `export.ResolveBrowserExecutable` 경로를 공유해 PDF 내보내기와 설정 일원화를 달성한다.
  2. **수명주기 및 동시성 격리 (`internal/app/bootstrap.go`)**: `Runtime`이 `BrowserManager`를 소유하며 `SetStatusCallback`으로 `codementor:browser:status` 이벤트를 발행한다. 앱 종료(`Shutdown`) 및 워크스페이스 전환·닫기·원격 브랜치 전환(`setWorkspace`, `setRemoteWorkspace`) 시 실행 중인 Headless 브라우저를 즉시 종료하고 `browser_tmp/` 및 메모리 링 버퍼를 소거한다. `Disconnect`는 스트리밍 중에도 비상 정지용으로 항상 허용하고, `SetMode`는 워크스페이스 전환 중 진입을 차단하며 `Manager.opMu`로 `SendMessage`와 직렬화한다.
  3. **`420 × 680 px` 컴팩트 UI 통합 (`LocalPreviewBanner`, `ChatControlTelemetryBar`, `SettingsDrawer`, `MessageItem`, `VisualZoomModal`)**:
     - `WorkspaceStrip` 직하단에 `mode === 'local_preview'`일 때만 슬림 `28px` `LocalPreviewBanner`와 1클릭 `[연결 해제]`를 노출한다.
     - `ChatControlTelemetryBar` 2행에 `BROWSER (OFF|WEB|:port)▾` 칩과 `z=20` 3단 상호 배타 팝오버(`OFF` / `HTTPS` / `LOCAL` + 최근 루프백 칩 + `[연결 테스트]` + `[승인 및 연결]`)를 배치하고, `360px` 이하에서도 가로 오버플로가 나지 않도록 `flex-wrap` 및 반응형 텔레메트리 요약 규칙을 적용한다.
     - `SettingsDrawer`에 6번째 `브라우저` 탭을 추가해 Edge/Chrome 실시간 진단, `customBrowserPath`, 기본 뷰포트(`desktop`/`tablet`/`mobile`), 유휴 종료 시간(`3..30분`), `allowArbitraryPublicHttps` 고급 토글을 제공한다.
     - `MessageItem`에 접이식 `BROWSER · N건` 트레이스 카드를 추가하고, `captureId`가 있는 스크린샷은 펼칠 때만 `BrowserService.GetCapturePreview`로 메모리 Data URI를 지연 조회한다. 클릭 시 기존 `VisualZoomModal`(`z=80/85`, `kind: 'image'`)을 재사용해 확대 보기 및 수동 `ExportService.ExportImage` 저장을 제공하며, 연결 해제·모드 변경·링 버퍼 퇴출 시 `captureEpoch`·세대 토큰으로 카드 캐시와 열린 확대 모달(`VisualZoomModal`)의 이미지·저장 상태를 즉시 만료하고, 무효화 전 시작된 지연 `GetCapturePreview` 응답이 복원되지 않도록 차단하며, 재시작 후 만료된 캡처는 메타데이터 전용 안내만 표시한다.
- **Alternatives and Reasons for Rejection (대안 및 기각 사유)**:
  - *스크린샷 PNG/base64를 세션 JSON에 함께 저장*: 대화 기록 파일 크기 급증(수십 MiB) 및 로컬 캐시 비대화를 유발하므로 메모리 링 버퍼(`20`장) + `CaptureID` 지연 조회를 채택한다.
  - *스크린샷 전용 별도 라이트박스 모달 신설*: 기존 `VisualZoomModal` (`z=80/85`)을 `image` 모드로 확장 재사용해 모달 z-index 충돌과 중복 코드를 제거한다.
- **Consequences (영향)**: `420 × 680 px` 단일 창 레이아웃과 Zero-Edit/Fail-Closed 원칙을 손상하지 않으면서 라이브 웹·로컬 프리뷰 관찰부터 멀티모달 Vision 조언, 메모리 썸네일 검증 및 수동 이미지 내보내기까지 `v0.8.0` 전체 파이프라인이 완성된다.

---

## ADR-022: `1920×1080` 와이드 2-컬럼 워크벤치 UI 리팩토링, `WorkArea` 클램핑, 반응형 `< 1024px` 폴백 및 UI 감사 정합화 (`v0.8.3`)
- **Context (배경)**: `ADR-007`의 `420 × 680 px` 세로 단일 컬럼 구조는 대형 코드/표/Mermaid 다이어그램/Hand-off/6탭 설정을 동시에 다루는 데스크톱 화면에서 잦은 드로어 열기·닫기와 좁은 1열 스크롤 피로를 유발했다. 기존 10개 백엔드 서비스·보안 경계·17종 이벤트 계약을 그대로 유지한 채(Zero Feature Addition), 대형 화면(`1920×1080` 기본)에서는 2열 워크벤치로 전환하고 작은 창(`420×680`~`1023px`)에서는 기존 컴팩트 오버레이 드로어로 자연스럽게 폴백하며, 전환 후 순차 메뉴·팝오버 계층·비파괴 탭 전환 정합성(`UI-AUD-01`~`UI-AUD-10`)까지 완결해야 한다.
- **Decision (결정)**:
  1. **창 규격 확장, `WorkArea` 클램핑 및 `LayoutVersion = 2` 1회 마이그레이션 (`internal/session/config_store.go`, `internal/app/window_service.go`, `bootstrap.go`, `main.go`)**:
     - 기본 창 크기를 `1920 × 1080 px` (최소 `420 × 540 px`)로 상향하고, 기동 `WindowShow` 시 Wails v3.1.0의 이미 DIP 스케일링된 `Screen.WorkArea` 기준으로 `ClampWindowSizeToWorkArea`를 적용해 작업 표시줄·배율(`125%`/`150%` 등) 환경에서 하단 `Composer`가 잘리지 않도록 보정한다.
     - 기존 `v0.8.2` 사용자의 `config.json`(`LayoutVersion < 2`)에 한해 `alwaysOnTop`과 `contentScalePct`는 보존하면서 `1920×1080`, `rightPanelWidth: 480`, `rightPanelCollapsed: false`, `layoutVersion: 2`로 **1회 승격**하며, 이후 사용자가 직접 조절한 창 크기(`500ms` 디바운스 `WindowDidResize`, 최소화/최대화 상태 제외 및 종료/닫힘 시 즉시 플러시)와 우측 패널 너비/접힘 상태(`WindowService.SavePanelLayout`)를 영속 복원한다. 기존 `WindowPreferences`/`WindowState`의 `camelCase` JSON 필드명과 `ConfigSecretService.SavePreferences`의 보존 호환성을 유지한다.
  2. **`>= 1024px` 2-컬럼 와이드 워크벤치 + `< 1024px` 컴팩트 폴백 (`App.svelte`, `tokens.css`, `topbarPopover.ts`)**:
     - 좌측 컬럼(`flex: 1; min-width: 520px`, `container-name: chat-pane`)은 최상단 `44px` `INFO & STATUS` 통합 바(`HeaderBar` + 인라인 `WorkspaceStrip` + 인라인 `LocalPreviewBanner` + `본문 n%` 배율 팝오버 + Pin + `◫` 우측 패널 접기/펼치기), 바로 아래 `36px` 1줄 `ChatControlTelemetryBar`(`모델 · 프롬프트 · 추론 · 검색 · 스킬 · 브라우저 · 문맥 n%` + `@container (max-width: 780px)` 축약·`@container (max-width: 660px)` 래핑 + `2px` 게이지), 하이브리드 폭 `MessageFeed`/`MessageItem`(일반 산문/목록/인용 `max-width: 980px`, Mermaid/표/코드/수식 `100%` 확장), 하단 고정 `Composer`(`max-width: 1120px` 중앙 정렬)로 구성한다.
     - 상단 바 스태킹 컨텍스트(`.header-bar: 30`, `.ws-strip: 28`, `.ctrl-telemetry: 25`, 상단 팝오버 공통 `z-index: 38`)를 명시 분리하고 팝오버 조상에 `overflow: hidden`을 두지 않아 좁은 와이드(`1024px`)에서도 클리핑을 방지하며, `setupTopbarPopoverListeners`(`topbarPopover.ts`)로 상호 배타·외부 클릭·캡처 `Escape` 닫힘을 통일한다.
     - `4px` 수직 리사이즈 스플리터로 우측 전고 도킹 패널(`400 ~ 680 px`, 기본 `480px`, 더블클릭 시 `480px` 복원) 너비를 실시간 조절하고 `pointerup` 시 1회 `SavePanelLayout`을 호출한다.
     - 우측 전고 도킹 패널은 기본 탭 `'sessions'`(`대화`), 탭 순서 `대화 · 파일 · 문서 · 설정`으로 `4`종 드로어(`docked=true`)를 단일 인스턴스로 호스팅해 브레이크포인트 전환(`1024px` 전후) 시에도 미저장 편집 상태와 `handoffDrawerRef`를 유실하지 않는다.
  3. **비파괴 탭 전환, 파괴적 이탈 가드 및 `Escape`/설정 순차 메뉴 정합성 (`UI-AUD-01`~`UI-AUD-10`)**:
     - `navigatePanel`, `toggleRightPanelCollapsed`, `openHandoffDoc`, `draftHandoff`는 `settingsBusy` 및 `handoffSaving` 중 잠금(`isDockTabLocked` 시각 피드백 포함)을 공유하며 `openHandoffDoc`·`draftHandoff`는 접힌 우측 패널을 자동 펼침 복원한다.
     - `HandoffDrawer`에 미저장 초안(`isDirty`, CRLF 정규화)이 있어도 우측 타 탭(`대화`/`파일`/`설정`) 전환·`◫` 접기·컴팩트 닫기는 초안을 메모리에 보존한 채 비차단 허용하고 탭 버튼에 미저장 점(`•`)을 표시하며, `목록`/`+ 새 문서`/타 문서 전환 및 워크스페이스 변경·해제(`guardHandoffBeforeWorkspaceChange`) 같은 파괴적 이탈 시에만 `requestLeave`(`confirm_dirty`) 확인 바를 띄운다.
     - `bootstrapState()` 메타데이터 로딩을 `Promise.allSettled`로 분리하고 `설정 > 검색` 진입 시 `refreshSearchMeta()` 지연 로드 및 `1단계 · 검색엔진 API 키 등록` 최상단 배치를 적용한다. 일반 `설정` 탭 복귀 시에는 직전 하위 탭을 유지(`resolveSettingsTabOnOpen`)하되, `ERR_SEARCH_QUOTA` 배너(`설정 > 검색 열기`) 및 `검색` 드롭다운(`⚙ 검색 키 설정…`) 같은 명시적 딥링크(`openSettingsTab`)는 해당 하위 탭으로 즉시 전환한다. `togglePin()`은 `alwaysOnTop`과 `config.window.alwaysOnTop`을 함께 동기화한다.
     - 와이드 도킹 모드(`>= 1024px`)에서는 `Escape`가 모달·상단 팝오버·일시 오버레이(`HandoffDrawer.dismissTransientOverlays`)만 닫고 도킹 패널 자체를 닫거나 접지 않으며, 컴팩트 모드(`< 1024px`)에서는 `Escape`로 활성 오버레이 드로어를 닫는다.
- **Alternatives and Reasons for Rejection (대안 및 기각 사유)**:
  - *무조건 와이드 창 강제(`MinWidth: 1024`)*: 기존 사이드바 스타일의 좁은 배치(`420px`)를 선호하는 사용자 및 소형 화면 활용성이 사라진다.
  - *와이드 전용/컴팩트 전용 드로어 2중 마운트*: `1024px` 경계를 넘나들 때 `HandoffDrawer` 미저장 편집·`SettingsDrawer` 진행 상태가 초기화될 위험이 있다.
- **Consequences (영향)**: 기존 보안·도구·서비스 계약을 전혀 변경하지 않고도 대화 산문 가독성과 대형 도식/표/문서/6탭 설정의 동시 작업 효율을 크게 높였으며, 창을 좁히면 언제든 `v0.8.2` 컴팩트 UI로 복귀할 수 있다.
