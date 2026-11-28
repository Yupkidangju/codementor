# CodeMentor UI/UX Design Specification (`designs.md`)

**문서 버전:** `0.3.0`  
**디자인 철학:** Calm Enterprise Swiss (국제 타이포그래피 양식 기반의 실무 중심 컴팩트 채팅 UI)

---

## 1. 핵심 경험 (Core Experience)

CodeMentor는 개발자가 IDE, 문서 편집기, 브라우저 옆에 **카카오톡 PC버전처럼 작은 세로형 창(`420 × 680 px`)으로 상시 띄워 두고** 사용하는 제3자 조언자다.
- **시각적 원칙**: 네온 글로우, 그라데이션 배경, 부풀어 오른 3D 말풍선, 장식적 아바타를 배제한다. 여백, `1px` 헤어라인 경계선, 명확한 위계, 단정한 모노스페이스 메타데이터로 정보를 전달한다.
- **즉각적 신뢰**: 창 상단에 `READ-ONLY` 상태 배지가 상시 고정되고, AI가 파일을 조회할 때마다 메시지 내부에 `READ · 경로 · 라인` 기록이 접힘 바 형태로 남아 사용자가 AI의 근거를 즉시 검증할 수 있다.
- **단일 컬럼 집중**: `420px` 폭에서 다단 분할(Split Pane)을 금지한다. 모든 부가 기능(파일 트리, Hand-off 문서, 대화 세션, 설정)은 우측 슬라이드 오버 드로어(`Files`, `Hand-off`, `Sessions`, `Settings`)로 열고 `Esc` 한 번으로 채팅으로 복귀한다.

---

## 2. 전체 화면 및 드로어 전환 흐름 (Screen Flow)

```mermaid
flowchart TD
    Launch["앱 실행 (420x680)"] --> CheckReady{"API 키 & 활성 모델 설정 여부"}
    CheckReady -- "미설정" --> ChatEmpty["메인 채팅 화면 (상단 설정 안내 바 + 비활성 입력창)"]
    CheckReady -- "설정 완료" --> ChatMain["메인 채팅 화면 (단일 컬럼)"]

    ChatEmpty -->|"배너 또는 ⚙ 클릭"| SettingsDrawer
    ChatMain -->|"📁 폴더 클릭 / Files 버튼"| FilesDrawer["Files 드로어 (Read-Only 트리 & 첨부 선택)"]
    ChatMain -->|"📄 Doc 버튼 / 초안 정리 ↗"| HandoffDrawer["Hand-off 드로어 (_codementor_handoff 목록/편집)"]
    ChatMain -->|"⚙ 버튼"| SettingsDrawer["Settings 드로어 (DPAPI 키, 동적 모델 조회/사양, 보안 필터)"]

    FilesDrawer -->|"첨부 적용 / Esc / 닫기"| ChatMain
    HandoffDrawer -->|"저장/생성 완료 / Esc / 닫기"| ChatMain
    SettingsDrawer -->|"모델 저장 완료 / Esc / 닫기"| ChatMain
```

---

## 3. 창 규격 및 레이어 구조 (Window Geometry & Layer Stack)

### 3.1 창 규격
- **기본 크기**: `420 × 680 px`
- **최소 크기**: `360 × 540 px` (하단 입력창 및 헤더 레이아웃 붕괴 방지)
- **리사이즈**: 상하좌우 자유 리사이즈 지원 (메시지 영역만 유동 확장)
- **Always-on-Top**: 헤더 우측 `Pin` 토글로 즉시 활성/비활성 (`WindowService.SetAlwaysOnTop`)

### 3.2 Z-Index 레이어 구조
| 레이어 | Z-Index | 구성 요소 | 동작 |
| --- | --- | --- | --- |
| Base Shell | `1` | Header(`44px`) + Workspace Strip(`32px`) + Control & Telemetry Bar + Message Feed(`flex: 1`) + Composer | 기본 채팅 공간 |
| Inline Autocomplete | `20` | `@파일` / `RULES` / 텔레메트리 팝오버 | 필요 시 부유 표시 |
| Drawer Backdrop | `40` | 반투명 스크림 (`rgba(17, 19, 21, 0.24)`) | 클릭 시 열린 드로어 닫기 |
| Slide-Over Drawer | `50` | `FilesDrawer` / `HandoffDrawer` / `SessionsDrawer` / `SettingsDrawer` | 우측 고정, 폭 `min(370px, 88vw)`, 높이 `100vh` |
| Modal Confirm | `70` | `VisualZoomModal` (Mermaid/Chart 확대) / Hand-off 충돌·삭제 확인 / 세션 삭제 확인 | 최소 침습적 `1px` 테두리 다이얼로그 |

### 3.3 메인 창 영역 배치 (420px 기준)
```text
┌───────────────────────────────────────────────────┐
│ ■ CodeMentor   [Pin] [Files] [Doc] [Sessions] [⚙] │ 44px · HeaderBar
├───────────────────────────────────────────────────┤
│ [LOCAL] D:\go\CodeMentor (main) [RULES(2)][RO] 142│ 32px · WorkspaceStrip
├───────────────────────────────────────────────────┤
│ [MODEL: gemini ▾][THINK: Default ▾][PROMPT: 기본▾]│ · ChatControlTelemetryBar
│ CTX 18.4k/1.0M (1.8%) │ IN 42k OUT 3.2k │ CACHE82%│   (+2px 컨텍스트 게이지)
├───────────────────────────────────────────────────┤
│                                                   │
│ YOU                                         21:14 │
│ @auth_middleware.go 에러 처리 검토 후 handoff 저장 │
│                                                   │
│ ───────────────────────────────────────────────── │
│ MENTOR · gemini-2.5 · high · 보안리뷰어     21:14 │
│ ▸ THINKING (320 tok)                              │ ← 접힘식 추론 요약
│ ▸ READ · 1 tool call                              │ ← 접힘식 읽기 근거
│ ▸ HAND-OFF SAVED · 2026-11-28_auth-review.md [열기]│ ← 즉시 생성/수정 카드
│                                                   │
│ 1. 관찰된 사실 (auth_middleware.go:42)            │
│    [Mermaid / Chart / KaTeX / Code Block]         │
│ [Hand-off 초안 ↗] [복사]  IN 12k(82%)·OUT 640(320)│
│                                                   │
├───────────────────────────────────────────────────┤
│ [@ 파일] [📎 미디어]           1,840 / 32k [새대화]│ 28px · Composer Meta
│ ┌─────────────────────────────────────────┐ ┌────┐│
│ │ 질문을 입력하세요 (Enter 전송)          │ │전송││ 40~120px · Auto-grow
│ └─────────────────────────────────────────┘ └────┘│
└───────────────────────────────────────────────────┘
```

---

## 4. 디자인 토큰 (Design Tokens — `frontend/src/styles/tokens.css`)

```css
:root {
  /* Surfaces (Calm Enterprise Swiss) */
  --bg-canvas: #F6F7F8;
  --bg-surface: #FFFFFF;
  --bg-subtle: #ECEFF2;
  --bg-code: #F1F3F5;
  --bg-scrim: rgba(17, 19, 21, 0.24);

  /* Borders (Crisp Hairlines) */
  --border-hairline: #D8DDE3;
  --border-strong: #B8C0CC;

  /* Typography Ink */
  --ink-primary: #111315;
  --ink-secondary: #57606A;
  --ink-muted: #8B949E;
  --ink-on-accent: #FFFFFF;

  /* Corporate Accent (Deep Cobalt) */
  --accent-primary: #0F4C81;
  --accent-hover: #0B3A63;
  --accent-tint: #EAF1F8;

  /* Semantic Status (Muted Functional Tones) */
  --status-ro-bg: #E8F3EC;
  --status-ro-ink: #165B33;
  --status-warn-bg: #FEF4E6;
  --status-warn-ink: #9A5504;
  --status-err-bg: #FDECEB;
  --status-err-ink: #B42318;

  /* Typography */
  --font-sans: "Pretendard", "Segoe UI", "Inter", -apple-system, sans-serif;
  --font-mono: "JetBrains Mono", "Cascadia Mono", "Consolas", monospace;

  --text-xs: 11px;
  --text-sm: 12px;
  --text-base: 13px;
  --text-md: 14px;
  --lh-tight: 1.35;
  --lh-body: 1.55;

  /* Geometry & Motion */
  --radius-xs: 2px;
  --radius-sm: 4px;
  --space-1: 4px;
  --space-2: 8px;
  --space-3: 12px;
  --space-4: 16px;
  --motion-press: 80ms linear;
  --motion-drawer: 120ms ease-out;
}
```

### 타이포그래피 규격
- **대화 본문**: `13px`, `line-height: 1.55`, `--ink-primary`, 최대 줄 길이 제약 없이 컨테이너 폭 `100%` 활용.
- **메타데이터(시간, 파일경로, 토큰, 모델명)**: `11.5px` `--font-mono`, `font-variant-numeric: tabular-nums`.
- **인라인 코드 및 코드 블록**: `12px` `--font-mono`, 배경 `--bg-code`, 테두리 `1px solid --border-hairline`, 가로 넘침 시 블록 내부에만 `overflow-x: auto` 적용(전체 창 가로 스크롤 금지).

---

## 5. 화면별 요소 목록 및 데이터 연결 (Inventory & Data Binding)

| 컴포넌트 | 표시 요소 | 구독/연결 데이터 및 이벤트 |
| --- | --- | --- |
| `HeaderBar` | 앱 타이틀(`CodeMentor`), `Pin` 토글, `Files` 버튼, `Doc` 버튼(소유 문서 수 배지), `Sessions` 버튼, `Settings` 아이콘 | `WindowService.GetWindowState`, `handoffDocs.length`, `activeDrawer` |
| `WorkspaceStrip` | `[LOCAL]` 그라운딩 배지, 전체 경로(중간 말줄임 + 클릭 시 복사), `.git/HEAD` 브랜치 칩, `RULES(N)` 팝오버(`AGENTS.md`/`CLAUDE.md` 미리보기), `RO` 배지, 파일 수, 변경 버튼 | `codementor:workspace:updated` → `WorkspaceSummary.Grounding` |
| `ChatControlTelemetryBar` | 활성 제공자의 캐시된 모델 드롭다운, 추론 수준(`default~xhigh`) 드롭다운, 마스터 프롬프트 프로파일(`PROMPT`) 드롭다운, 실시간 컨텍스트·입출력·추론·캐시히트율 바 + 상세 팝오버(고정 규칙 토큰 포함) | `modelCache`, `activeModelKey`, `activeReasoningLevel`, `promptProfiles`, `SessionUsage` |
| `MessageFeed` | 사용자/조언자 블록 리스트, 접힘식 `THINKING`·`READ`·`HAND-OFF SAVED` 카드, 오프라인 Markdown/KaTeX/Mermaid/Chart.js 렌더 및 확대 모달(`VisualZoomModal`), 진행 중 상태 배지, 원클릭 액션 | `codementor:chat:*`, `codementor:media:status` |
| `Composer` | 첨부 칩 목록(삭제 X 버튼, 크기/전송타입 아이콘), 첨부 유효성/예산 차단 알림(`role="alert"`), `@ 파일` 버튼, `📎 미디어` 버튼, 턴별 `Hand-off 쓰기` 토글(기본 OFF, 전송 후 자동 리셋), 예상 토큰/예산 비율(`tabular-nums`), `새 대화`, 입력창, `전송`/`중지` 버튼 | `WorkspaceService.PreviewFileMetaForModel`, `BudgetCheckResult`, `ChatRunState`, `AllowHandoffWrite` |
| `FilesDrawer` | 검색 입력, Read-Only 트리(체크박스로 다음 메시지 첨부 추가), `보안 제외 목록` 접힘 정보 | `WorkspaceService.GetWorkspaceTree`, `RescanWorkspace` |
| `HandoffDrawer` | `_codementor_handoff/` 소유 문서 목록, `새 문서` 폼, 리치 Markdown 편집기/미리보기 토글(+확대 모달), `저장`, 소유 문서 `삭제`(충돌 시 강제 삭제 확인 모달 포함), 외부 변조 경고 배너 | `HandoffService.ListHandoffDocs`, `ReadHandoffDoc`, `DeleteHandoffDoc`, `ForceDeleteHandoffDoc`, `codementor:handoff:updated` |
| `SessionsDrawer` | 현재 워크스페이스 대화 세션 검색, 새 대화, 제목 변경(`RenameSession`), 삭제(`DeleteSession`), 세션별 누적 토큰·캐시 히트율 요약, 전체 Markdown 복사 | `ChatService.ListSessions`, `LoadSession`, `RenameSession`, `DeleteSession` |
| `SettingsDrawer` | 제공자 탭, Base URL 입력(`LOCAL` 배지), 쓰기 전용 API 키 입력, `모델 불러오기`, 동적 모델 선택 + 기본 추론 수준 저장 + `ModelUserOverride`, **마스터 프롬프트 프로파일 CRUD**, `AGENTS.md`/`CLAUDE.md` 자동 인식 토글, 미디어 상한 설정 | `ConfigSecretService.*`, `ListPromptProfiles`, `SavePromptProfile`, `DeletePromptProfile`, `SetActivePromptProfile` |

---

## 6. 버튼 및 CTA 정책 (Button & CTA Policies)

모든 버튼은 활성화 조건, 호출 계약, 결과 상태를 명확히 가진다.

| 화면/영역 | 버튼명 | 활성화 조건 | 실행 액션 / Bridge 호출 | 결과 상태 업데이트 |
| --- | --- | --- | --- | --- |
| `HeaderBar` | `Pin` (항상 위) | 항상 활성 | `WindowService.SetAlwaysOnTop(!alwaysOnTop)` | `windowState.alwaysOnTop` 토글, 버튼 `--accent-tint` 활성 표시 |
| `HeaderBar` | `Files` | `workspace !== null` | `activeDrawer = (activeDrawer === "files" ? "none" : "files")` | `FilesDrawer` 열기/닫기 |
| `HeaderBar` | `Doc` | `workspace !== null` | `activeDrawer = "handoff"` + `HandoffService.ListHandoffDocs` | `HandoffDrawer` 열기 및 목록 최신화 |
| `HeaderBar` | `Sessions` | `workspace !== null` | `activeDrawer = "sessions"` + `ChatService.ListSessions` | `SessionsDrawer` 열기 및 세션 목록 최신화 |
| `HeaderBar` | `⚙` (Settings) | 항상 활성 | `activeDrawer = "settings"` + `GetSecretStatuses()` | `SettingsDrawer` 열기 (키 평문 없음) |
| `WorkspaceStrip` | `폴더 선택 / 변경` | `chatRunState === "idle" \|\| "error"` | `WorkspaceService.SelectWorkspace()` | 새 `WorkspaceSummary` 반영, 기존 첨부 칩 초기화 |
| `ChatControlTelemetryBar` | `모델 / 추론 수준 / 프롬프트 프로파일 드롭다운` | `chatRunState === "idle" \|\| "error"` | 현재 세션/턴 오버라이드 상태 변경 (`PROMPT` 변경 시 활성 기본값도 옵션 동기화) | 다음 `SendMessage`부터 새 세션을 열지 않고도 선택 모델·추론·마스터 프롬프트 즉시 반영 |
| `MessageItem` | `Hand-off 초안 ↗` | `workspace !== null && !isStreaming` | `HandoffService.DraftHandoffFromSession(sessionId, messageId)` | `HandoffDrawer`를 `"new"` 모드로 열고 초안 프리필 |
| `MessageItem` | `복사` | 메시지 텍스트 비어있지 않음 | `navigator.clipboard.writeText(content)` | `800ms` 동안 라벨 `"복사됨"` 표시 |
| `Composer` | `@ 파일` / `📎 미디어` | `workspace !== null && chatRunState === "idle"` | `@`: 인라인 파일 검색 팝오버 / `📎`: `FilesDrawer` 열기 | 선택 파일 `PreviewFileMeta` 검증 후 첨부 칩 추가 |
| `Composer` | `Hand-off 쓰기` | `workspace !== null && chatRunState === "idle" \|\| "error"` | 턴별 `allowHandoffWrite` 토글(기본 `false`) | ON(`aria-pressed="true"`, `--accent-tint`) 시 다음 `SendMessage` 1회에 한해 쓰기 도구 명시 승인 후 자동 `false` 복귀 |
| `Composer` | `새 대화` | `chatRunState === "idle" \|\| "error"` | `ChatService.CreateSession(workspaceHash, activeMode)` | 메시지 피드 및 첨부 칩 초기화 |
| `Composer` | `전송` | `(chatRunState === "idle" \|\| "error") && hasWorkspace && hasActiveModel && !attachmentError && !isBudgetBlocked && (input.trim() !== "" \|\| attachments.length > 0)` | `ChatService.SendMessage(...)` | 입력창·토글 리셋 후 `preparing_attachments`/`streaming` 전환 |
| `Composer` | `중지` | `chatRunState !== "idle" && chatRunState !== "error" && chatRunState !== "cancelling"` | `ChatService.CancelRun(sessionId)` | `chatRunState = "cancelling"` 표시 후 `done` 수신 시 `idle` 복귀 |
| `HandoffDrawer` | `새 문서 생성` | `slugRegexPass && content.trim() !== ""` | `HandoffService.CreateHandoffDoc(...)` | `_codementor_handoff/YYYY-MM-DD_slug.md` 생성, 편집 모드 전환 |
| `HandoffDrawer` | `저장` | `selectedDoc !== null && isDirty` | `HandoffService.UpdateHandoffDoc(...)` | 성공 시 `sha256` 갱신; `ERR_HANDOFF_CONFLICT` 시 확인 모달 표시 |
| `HandoffDrawer` | `삭제` | `selectedDoc !== null` | 확인 모달 후 `HandoffService.DeleteHandoffDoc(docId)` (외부 변경 충돌 시 `ForceDeleteHandoffDoc`) | 소유 문서 삭제, 목록으로 복귀 |
| `SessionsDrawer` | `이름변경 / 삭제` | `chatRunState === "idle" \|\| "error"` | `ChatService.RenameSession` / `DeleteSession` | 세션 제목/목록 갱신 (삭제 시 원격 파일 함께 정리) |
| `SettingsDrawer` | `키 저장` | `rawKeyInput.trim().length > 0` | `ConfigSecretService.SetProviderAPIKey(...)` | 즉시 `rawKeyInput = ""` 소거, `SecretStatus` 갱신 후 자동 `FetchModels` 트리거 |
| `SettingsDrawer` | `키 삭제` | `secretStatus.configured === true` | `ConfigSecretService.DeleteProviderAPIKey(provider)` | `SecretStatus.configured = false` 갱신 |
| `SettingsDrawer` | `모델 불러오기` | `secretStatus.configured === true \|\| isLocalOpenAICompat` | `ConfigSecretService.FetchModels(provider)` | `model_cache.json` 갱신 결과를 드롭다운에 즉시 반영 |
| `SettingsDrawer` | `프로필 저장` | `selectedModelID !== ""` | `ConfigSecretService.SaveActiveModel(...)` | `activeModel`, `activeReasoningLevel`, `ModelUserOverride` 확정 저장 |
| `SettingsDrawer` | `프롬프트 저장 / 삭제 / 활성 적용` | 이름·본문(`<= 32 KiB`) 유효 시 | `SavePromptProfile` / `DeletePromptProfile` / `SetActivePromptProfile` | `prompt_profiles.json` 갱신 및 열려 있는 대화창 턴 프로파일과 동기화 |

---

## 7. 피드백 및 모션 규칙 (Feedback & Motion Rules)

1. **절제된 모션**: 드로어 열림/닫힘은 `transform: translateX(...)` `120ms ease-out`, 버튼 hover/press는 `80ms linear`만 사용한다. 스켈레톤 깜빡임, 바운스, 펄스 네온 애니메이션을 금지한다.
2. **스트리밍 및 도구 읽기 피드백**:
   - `tool_reading` 상태일 때 조언자 블록 상단에 `12px` 모노스페이스 상태 줄 `READ · <relPath> ...`가 누적 표시되며 기본 상태는 1줄 요약(클릭 시 전체 읽기 목록 아코디언 전개)이다.
   - `streaming` 중에는 문단 말미에 `2px × 12px` 정적 코발트 커서 블록만 표시하고, 사용자가 스크롤을 위로 올리면 자동 하단 스크롤을 즉시 일시 정지(`"아래로 이동 ↓"` 칩 노출)한다.
3. **멀티모달 업로드 피드백 (Tier 3–4)**:
   - `uploading_media`: 첨부 칩 하단에 `2px` 높이 `--accent-primary` 진행 막대와 `업로드 중 (45%)` 텍스트 표시.
   - `waiting_media_active`: `Gemini 서버 인덱싱 중 (PROCESSING)...` 상태 표시 및 `중지` 버튼 유지.
4. **예산 초과 및 오류 피드백**:
   - `isBudgetWarn` (`>= 75%`): Composer 메타 바의 토큰 숫자를 `--status-warn-ink`로 변경.
   - `isBudgetBlocked` (`> 95%`): `--status-err-bg` 인라인 안내를 띄우고 `전송` 버튼을 비활성화(첨부 축소 또는 새 대화 유도).

---

## 8. Go 백엔드 / 프론트엔드 책임 분리 (Responsibility Split)

| 책임 영역 | 프론트엔드 (Svelte 5 / TypeScript) | Go 백엔드 (`internal/*`) |
| --- | --- | --- |
| 비밀 정보 | 신규 키 입력 시 쓰기 전용 입력창 사용 후 전송 직전 즉시 빈 문자열로 소거; 저장 후 재조회 불가, 마스킹 문자열만 렌더링 | DPAPI 암호화, `vault.bin` 저장, JIT 복호화, `ZeroBytes` 메모리 소거, Redactor |
| 파일 경계 | 파일 경로 표시 및 첨부 체크 상태 관리 | `os.OpenRoot`, Denylist, 매직 바이트 검사, `O_EXCL` 생성 및 SHA-256 검증 |
| 모델 목록/사양 | API 응답 리스트 렌더링 및 사용자 Override 수치 입력 | 제공자별 `/models` API 동적 호출, 정규화, 캐싱 |
| 토큰/예산 계산 | 즉각적 UI 표시용 동일 수식 미리보기 | 전송 직전 최종 authoritative 토큰 예산 및 파일 크기 검증 |
| Markdown 렌더 | XSS 정화(HTML 이스케이프/Sanitizer) 후 코드 하이라이트 렌더 | 원본 텍스트 및 Hand-off 템플릿 조립 |

---

## 9. 확정 디자인 결정 (Settled Design Decisions)

1. **말풍선 제거**: 카카오톡의 창 크기·대화 중심 접근성은 계승하되, 꼬리가 달린 원색 말풍선 대신 스위스 그리드형 수평 구분선(`1px solid --border-hairline`)과 좌측 정렬 타이포그래피를 채택해 코드 블록·표·인용 가독성을 극대화한다.
2. **포인트 컬러 고정**: 기업형 실무 톤을 위해 `--accent-primary: #0F4C81` (Deep Cobalt)를 단일 주 강조색으로 사용하고, `READ-ONLY` 배지만 차분한 녹색(`#165B33` on `#E8F3EC`)으로 구분한다.
3. **드로어 단일 열림 규칙**: 한 시점에 `DrawerID`는 `"none"`, `"files"`, `"handoff"`, `"sessions"`, `"settings"` 중 오직 하나만 열 수 있다. 다른 드로어를 열면 기존 드로어는 즉시 교체된다.
