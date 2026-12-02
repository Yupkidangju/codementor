# CodeMentor UI/UX Design Specification (`designs.md`)

**문서 버전:** `0.8.2` (상단 리디자인 제안 B 및 감사 15·16 시정 반영)
**디자인 철학:** Calm Enterprise Swiss (국제 타이포그래피 양식 기반의 실무 중심 컴팩트 채팅 UI · 원본 코드·로컬 데이터 비수정 원칙)

---

## 1. 핵심 경험 (Core Experience)

CodeMentor는 개발자가 IDE, 문서 편집기, 브라우저 옆에 **카카오톡 PC버전처럼 작은 세로형 창(`420 × 680 px`)으로 상시 띄워 두고** 사용하는 제3자 조언자다.
- **시각적 원칙**: 네온 글로우, 그라데이션 배경, 부풀어 오른 3D 말풍선, 장식적 아바타를 배제한다. 여백, `1px` 헤어라인 경계선, 명확한 위계, 단정한 모노스페이스 메타데이터로 정보를 전달한다.
- **즉각적 신뢰**: 창 상단에 **`비수정`** (원본 코드·로컬 데이터 비수정, 승인된 산출물만 격리 저장) 상태 배지가 상시 고정되고, AI가 Read-Only 도구(`list_dir`, `read_file`, `search_text`)로 파일을 조회할 때마다 메시지 내부에 `READ · 경로 · 라인` 기록이 접힘 바 형태로 남아 사용자가 AI의 근거를 즉시 검증할 수 있다.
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
| Layer | Z-Index | 구성 요소 | 동작 |
| --- | --- | --- | --- |
| Base Shell | `1` | Header(`44px`) + Workspace Strip(`min-height: 36px`) + **`LocalPreviewBanner`(`28px`, Mode B 시)** + Control & Telemetry Bar + Message Feed(`flex: 1`) + Composer | 기본 채팅 공간 |
| Inline Autocomplete & Popovers | `20`–`25` | `@파일` / `/스킬` / `대화 옵션 패널(z=25)` / `RULES` / `SKILLS` / `BROWSER` / `BRANCH` / `OPEN_MENU` / `본문 n%` / `세션 사용량` 팝오버 | 필요 시 부유 표시 |
| Selection Toolbar | `30` | **`SelectionToolbar`** (`서식 복사` · `텍스트 복사` · **`저장 ▾`** 컴팩트 플로팅 바) | `.md-body` / 미리보기 텍스트 선택 시 |
| Drawer Backdrop | `40` | 반투명 스크림 (`rgba(17, 19, 21, 0.24)`) | 클릭 시 열린 드로어 닫기 |
| Slide-Over Drawer | `50` | `FilesDrawer` / `HandoffDrawer` / `SessionsDrawer` / `SettingsDrawer` | 우측 고정, 폭 `min(370px, 88vw)` (`SettingsDrawer`: `min(480px, calc(100vw - 16px))`), 높이 `100vh` |
| Modal Confirm / Author | `70` | `SkillAuthorModal` / **`RemoteRepoModal`**(원격 열기 · SSH TOFU 호스트 키 확인) / Hand-off 충돌·삭제 확인 / 세션 삭제 확인 | `min(392px, 94vw)`, `1px` 테두리 다이얼로그 |
| Visual Zoom Modal | `80 / 85` | `VisualZoomModal` 백드롭(`80`) 및 Mermaid/Chart/**브라우저 캡처 이미지** 확대 모달(`85`) | 드로어(`50`) 위에서 다이어그램·차트·캡처 이미지 확대 및 저장 |

### 3.3 메인 창 영역 배치 (420px 기준 · UI 제안 B 적용)
```text
┌───────────────────────────────────────────────────┐
│ ■ CodeMentor   [파일] [문서] [대화] [설정] [📌]   │ 44px · HeaderBar
├───────────────────────────────────────────────────┤
│ ● D:\go\CodeMentor              [정보 ▾] [열기 ▾] │ ≥36px · WorkspaceStrip
│   (정보 펼침: [LOCAL][main][규칙][비수정][파일N]+경로)│   (기본 접힘)
├───────────────────────────────────────────────────┤
│ ◉ LOCAL PREVIEW · http://localhost:5173 [연결 해제] │ 28px · LocalPreviewBanner (Mode B일 때만)
├───────────────────────────────────────────────────┤
│ [모델: gemini-4-hyd...                      ▾][ID▾]│ · 독립 전체 폭 모델 행 (+ 전체 ID 펼침, 기본 접힘)
│ [대화 옵션 ▾]            [문맥 18%] [본문 100%]   │ · 옵션 패널 오버레이(프롬프트·추론·검색·스킬·브라우저)
│ 기본 조언자 · 추론 Default · 검색 꺼짐 · 스킬0... │   (줄바꿈 가능한 현재 선택 요약 + 2px 게이지)
├───────────────────────────────────────────────────┤
│                                                   │
│ YOU                                         21:14 │
│ /go-reviewer @auth_middleware.go 검토             │
│                                                   │
│ ───────────────────────────────────────────────── │
│ MENTOR · gemini-2.5 · high · 보안리뷰어     21:14 │
│ ▸ THINKING (320 tok)                              │ ← 접힘식 추론 요약
│ ▸ READ · 1 tool call                              │ ← 접힘식 읽기 근거
│ ▸ SEARCH · Exa · "wails v3 dpapi" (5건)           │ ← 접힘식 웹 검색 텔레메트리
│ ▸ SKILL · go-reviewer (Read-Only)                 │ ← 접힘식 스킬 사용 텔레메트리
│ ▸ BROWSER · 3건 (local_preview · err 1)           │ ← 접힘식 브라우저 트레이스 (+ 메모리 썸네일/확대)
│ ▸ SKILL DRAFT · custom-audit [편집 후 저장][저장후켜기]│ ← 명시 승인 후에만 디스크 기록
│ ▸ HAND-OFF SAVED · 2026-11-28_auth-review.md [열기]│ ← 즉시 생성/수정 카드
│                                                   │
│ 1. 관찰된 사실 (auth_middleware.go:42)            │
│    [Mermaid / Chart / KaTeX / Code Block][저장 ▾]│
│ [Hand-off 초안 ↗][스킬 초안 ↗][복사 ▾][저장 ▾]     │
│                                                   │
├───────────────────────────────────────────────────┤
│ [@ 파일][/ 스킬][📎 미디어]     1,840 / 32k [새대화]│ 28px · Composer Meta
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
  --content-scale: 1; /* .shell 인라인 변수(0.5 ~ 2.0)로 본문·수식·코드·입력창만 스케일링 */

  /* Geometry & Motion */
  --radius-xs: 2px;
  --radius-sm: 4px;
  --space-1: 4px;
  --space-2: 8px;
  --space-3: 12px;
  --space-4: 16px;
  --shadow-elevated: 0 4px 12px rgba(17, 19, 21, 0.10);
  --motion-press: 80ms linear;
  --motion-drawer: 120ms ease-out;
}
```

### 타이포그래피 규격
- **대화 본문**: `13px`, `line-height: 1.55`, `--ink-primary`, 최대 줄 길이 제약 없이 컨테이너 폭 `100%` 활용.
- **메타데이터(시간, 파일경로, 토큰, 모델명)**: `11.5px` `--font-mono`, `font-variant-numeric: tabular-nums`.
- **인라인 코드 및 코드 블록**: `12px` `--font-mono`, 배경 `--bg-code`, 테두리 `1px solid --border-hairline`, 가로 넘침 시 블록 내부에만 `overflow-x: auto` 적용(전체 창 가로 스크롤 금지).
- **Markdown 표 가독성(화면 전용)**: `.md-table-wrap`(`overflow-x: auto`)이 표 가로 스크롤을 단독 담당하며 `.md-table-bar`를 좌측 고정(`position: sticky; left: 0`)한다. 화면 표는 `width: max-content; min-width: 100%`로 열 폭을 확보하고, 셀(`th`/`td`)은 `min-width: 84px; max-width: 280px; word-break: keep-all; overflow-wrap: break-word`를 적용해 일반 설명 문장은 자연 줄바꿈하되 과도한 세로 분절을 막는다. 표 셀 내부 인라인 코드(`code.md-inline-code`)는 `white-space: nowrap; word-break: normal`로 식별자·수치 분절을 방지한다(일반 `.md-body` 본문 및 `#codementor-print-stage` 인쇄/PDF CSS 비변경).

---

## 5. 화면별 요소 목록 및 데이터 연결 (Inventory & Data Binding)

| 컴포넌트 | 표시 요소 | 구독/연결 데이터 및 이벤트 |
| --- | --- | --- |
| `HeaderBar` | 앱 타이틀(`CodeMentor`), 한국어 주 메뉴 **`파일` · `문서` · `대화` · `설정`**(`aria-pressed`, 소유 문서·세션 수는 버튼 `title`에 노출), 우측 컴팩트 핀 아이콘 **`Pin`** 토글(`aria-pressed`·`aria-label`) | `WindowService.GetWindowState`, `handoffDocs.length`, `sessions.length`, `activeDrawer` |
| `WorkspaceStrip` | 기본 행: 연결 상태 점 + 경로 복사 버튼 + **`정보 ▾`** + **`열기 ▾`**(`로컬 폴더` / `원격 레포` / `해제`). `정보` 펼침(기본 접힘, `#workspace-details`): `[LOCAL]`/`[GITHUB]`/`[GITLAB]`/`[GIT]` 배지, 원격 **`⎇ branch@sha ▾`** 및 **`[↻]`** 동기화 버튼, **`규칙 N`**/`꺼짐` 팝오버, **`비수정`** 배지, **`파일 N개`**, 선택/복사 가능한 전체 경로(`.ws-full-path`), `.gitignore` 불완전/초과 경고 배너(`gitIgnoreWarning`) | `codementor:workspace:updated`, `GitService.ListRemoteBranches`, `SwitchRemoteBranch`, `SyncCurrentRemoteRepo`, `CloseWorkspace` |
| `LocalPreviewBanner` | Mode B(`local_preview`) 활성 시 `WorkspaceStrip` 바로 아래에 표시되는 `28px` 고대비 상태 바: `LOCAL PREVIEW` 배지 + 승인 오리진/현재 상대 경로 + 원클릭 `[연결 해제]` 비상 정지 버튼 | `browserStatus`, `codementor:browser:status`, `BrowserService.Disconnect` |
| `RemoteRepoModal` | `z-index: 70` 모달(`min(392px, 94vw)`): 원격 Git URL 입력(GitHub/GitLab HTTPS/SSH), 선택적 브랜치, 최근 원격 레포 빠른 선택, `codementor:git:progress` 클론 진행률 바, 미등록 SSH 호스트 접속 시 **SSH TOFU 공개키 확인(SHA-256 핑거프린트·`[신뢰하고 계속]`)** 뷰 (일부 승계 미완료 시에도 마운트 요약 반영 후 메인 경고 배너로 인계) | `GitService.OpenRemoteRepo`, `ConfirmSSHHostKey`, `WorkspaceService.GetCurrentWorkspace`, `codementor:git:progress` |
| `ChatControlTelemetryBar` | 1행(독립 전체 폭 모델 행): `모델` 네이티브 `<select>` + **`ID ▾`** 토글(펼침 시 `#active-model-identity`에서 제공자·표시명·정확한 모델 ID 전체 확인/복사, 기본 접힘)<br>2행: **`대화 옵션 ▾`** 버튼(기본 접힘, `z=25` `#chat-options-panel` 오버레이에 `프롬프트`·`추론`·`검색`·`스킬 N ▾`·`브라우저 ... ▾` 격리 수용) + **`문맥 n%`** 상세 팝오버(`세션 사용량`) + **`본문 n%`** 배율 칩(`50%~200%`) + 줄바꿈 가능한 현재 선택 요약(`.option-summary`) + `2px` 컨텍스트 게이지 | `modelCache`, `activeModelKey`, `activeReasoningLevel`, `promptProfiles`, `searchCaps`, `searchStatuses`, `config.search`, `skills`, `browserStatus`, `config.recentLocalPreviews`, `BrowserService.*`, `SessionUsage`, `WindowService.SetContentScale` |
| `MessageFeed` | `ERR_VAULT_UNREADABLE` 메인 복구 배너, **`ERR_LEGACY_MIGRATION_PARTIAL` 부분 승계 경고 배너**(남은 대화·인계 문서 수, `[승계 재시도]`·`[Git 설정]`·재열기 안내), 미연결 시(`!hasWorkspace`) 검증된 `"최근 사용한 폴더 (클릭하여 연결)"` 리스트, 사용자/조언자 블록 리스트, 접힘식 `THINKING`·`READ`·`SEARCH`·`SKILL`·**`BROWSER` 트레이스 카드(지연 `GetCapturePreview` 메모리 썸네일·`VisualZoom` 확대·`[이미지 저장]` 및 재시작 만료 안내)**, **`Skill 초안 승인 카드`**(`[편집 후 저장]`/`[저장 후 켜기]`), `HAND-OFF SAVED` 카드, 오프라인 Markdown/KaTeX/Mermaid/Chart.js 렌더·표 `TSV` 복사·블록 `[저장 ▾]`·확대 모달(`VisualZoomModal`), 진행 중 상태 배지, `[스킬 초안 ↗]`·`[복사 ▾]`·`[저장 ▾]` | `vaultCorruptError`, `legacyMigrationWarning`, `codementor:chat:*`, `codementor:chat:browser_read`, `BrowserService.GetCapturePreview`, `codementor:media:status`, `ExportService.*` |
| `SelectionToolbar` | `z-index: 30` 플로팅 미니 바: `.md-body` 및 `HandoffDrawer` 미리보기 텍스트 선택 시 선택 영역 상/하단에 `서식 복사` · `텍스트 복사` · **`저장 ▾` (`DOCX`/`PDF`/`PNG`/`JPG`)** 표시(선택 범위 내 라이브 `<canvas>`/`<svg>` 비트맵 실체화 및 감싸는 인라인 조상 서식 보존) | `clipboard.ts` (`materializeRangeFragment`), `exportCapture.ts`, `ExportService.*` |
| `Composer` | 첨부 칩 & **명시 선택 스킬 칩(`/{name} ×`)** 목록, `/` 입력 시 **인라인 스킬 자동완성 팝오버**, `[@ 파일]` / **`[/ 스킬]`** / `[📎 미디어]` 버튼, 턴별 `Hand-off 쓰기` 토글, 예상 토큰/예산 비율, `새 대화`, 입력창(`--content-scale` 연동, **한국어 IME 조합(`isComposing`/`compositionstart`~`end`/`Process`/`keyCode 229`) 중 Enter 전송 차단**), `전송`/`중지` 버튼 | `WorkspaceService.PreviewFileMetaForModel`, `BudgetCheckResult`, `ChatRunState`, `AllowHandoffWrite`, `enabledSkills` |
| `FilesDrawer` | 검색 입력, `.gitignore` 불완전/초과 경고 배너(`gitIgnoreWarning`, 차단 사유 설명), Read-Only 트리(체크박스로 다음 메시지 첨부 추가 · 낙관적 추가 및 순번 역전 방어), `보안 제외 목록` 접힘 정보 | `WorkspaceService.GetWorkspaceTree`, `RescanWorkspace` |
| `HandoffDrawer` | `_codementor_handoff/`(로컬) 또는 `remote_handoffs/<wsHash>/`(원격) 소유 문서 목록, **원격 시 상단 `"로컬 앱 보관함 저장 (레포 무오염)"` 배너 + `[폴더 열기]`**, `새 문서` 폼(저장 중 `+ 새 문서`/`목록`/`닫기` 및 slug 비활성, **생성/저장 비동기 응답 중 추가 입력과 `isDirty` 보존**, `isDirty` 전환 확인 바 및 `editorGen` 지연 응답 보호, **전역 `Escape` 및 상위 드로어 전환도 동일 `saving`/`isDirty` 가드 경유**), 리치 Markdown 편집기/미리보기 토글(+확대 모달 · `[복사 ▾]` · **`[저장 ▾]`**), `저장`, 소유 문서 `삭제`(충돌 시 강제 삭제 확인 모달 포함), 외부 변조 경고 배너 | `HandoffService.ListHandoffDocs`, `ReadHandoffDoc`, `DeleteHandoffDoc`, `ForceDeleteHandoffDoc`, `OpenHandoffFolder`, `codementor:handoff:updated`, `ExportService.*` |
| `SessionsDrawer` | 현재 워크스페이스 대화 세션 검색, 새 대화, 제목 변경(`RenameSession`), 삭제(`DeleteSession`), 세션별 누적 토큰·캐시 히트율 요약, 전체 Markdown 복사 | `ChatService.ListSessions`, `LoadSession`, `RenameSession`, `DeleteSession` |
| `SettingsDrawer` | 드로어 폭 **`min(480px, calc(100vw - 16px))`**, 상단 6탭(`모델` · `검색` · `스킬` · `Git` · **`브라우저`** · `일반` — `400px` 이하에서 3×2 2행 래핑):<br>- **`모델` 탭**: 제공자 탭(전환 시 순번 가드 `modelFetchSeq`), Base URL, 쓰기 전용 API 키, `FetchModels`, 동적 모델/추론 기본값 + 선택 모델 전체 ID 표시(`#settings-model-identity`)/`ModelUserOverride`, 마스터 프롬프트 프로파일 CRUD<br>- **`검색` 탭**: 5종 검색엔진 카드(무료 티어 요약·키 저장/삭제·`[연결 테스트]` + `"테스트 시 1쿼리/크레딧 소모"` 고지) + 기본 활성 엔진·`MaxResults(1~8)`·`AutoFallback` & 폴백 우선순위 정렬<br>- **`스킬` 탭**: `[+ AI로 스킬 만들기]`, `[불러오기]`, `[폴더 열기]`, 카탈로그 예산(`8 KiB` / 권장 `20`개), 스킬별 ON/OFF 스위치·`Read-Only · 스크립트 실행 비활성` 배지·오류 배지·`[편집]`/`[폴더]`/`[삭제]`<br>- **`Git` 탭**: 1층(`git.exe`)·2층(`gh`/`glab`)·3층(SSH Agent/키) 신호등 진단 + `[↻ 새로고침]`, `customGitPath`·`maxRepoSizeMiB`(`100~2048`), 호스트별(`github.com`/`gitlab.com`/사내 호스트) `authMode`·쓰기 전용 PAT/SSH 패스프레이즈·`[연결 테스트]`, 클론 캐시 디스크 용량 조회·개별 삭제<br>- **`브라우저` 탭**: 시스템 Edge/Chrome 진단 카드(`[다시 확인]`), `customBrowserPath`(PDF 내보내기 공용), 기본 뷰포트(`desktop`/`tablet`/`mobile`), 유휴 종료(`3~30`분), `allowArbitraryPublicHttps` 고급 토글 + 위험 경고, 개인 프로필 미접근·재시작 `OFF` 경계 안내<br>- **`일반` 탭**: `AGENTS.md`/`CLAUDE.md` 자동 인식 토글, **본문 텍스트 배율(`50%~200%`) 슬라이더**, 미디어 상한 설정, 손상 Vault 복구 | `ConfigSecretService.*`, `SearchService.*`, `SkillService.*`, `GitService.*`, `BrowserService.*`, `WindowService.SetContentScale`, `ListPromptProfiles`, `SavePromptProfile`, `DeletePromptProfile`, `SetActivePromptProfile` |
| `SkillAuthorModal` | `z-index: 70` 모달(`min(392px, 94vw)`): 자연어 요청 입력 + 선택적 ProjectMap 체크박스, `[AI 초안 생성]`, `[✓ 표준 규격 통과]`/오류 배지 & `SKILL.md` 편집기(`64 KiB` 카운터), 기존 스킬 편집 시 기존 리소스 목록 및 명시적 삭제 토글(미지정 리소스는 서버 보존), `[AI로 다듬기]`, `[저장]` / `[저장 후 바로 켜기]` | `SkillService.GenerateSkillDraft`, `RefineSkillDraft`, `SaveSkillDraft` |

---

## 6. 버튼 및 CTA 정책 (Button & CTA Policies)

모든 버튼은 활성화 조건, 호출 계약, 결과 상태를 명확히 가진다.

| 화면/영역 | 버튼명 | 활성화 조건 | 실행 액션 / Bridge 호출 | 결과 상태 업데이트 |
| --- | --- | --- | --- | --- |
| `HeaderBar` | `Pin` (항상 위) | 항상 활성 | `WindowService.SetAlwaysOnTop(!alwaysOnTop)` | `windowState.alwaysOnTop` 토글, 핀 버튼 `--accent-tint` 활성 표시 |
| `HeaderBar` | `파일` | `workspace !== null` | `activeDrawer = (activeDrawer === "files" ? "none" : "files")` | `FilesDrawer` 열기/닫기 |
| `HeaderBar` | `문서` | `workspace !== null` | `activeDrawer = "handoff"` + `HandoffService.ListHandoffDocs` | `HandoffDrawer` 열기 및 목록 최신화 (개수는 버튼 `title`에 노출) |
| `HeaderBar` | `대화` | `workspace !== null` | `activeDrawer = "sessions"` + `ChatService.ListSessions` | `SessionsDrawer` 열기 및 세션 목록 최신화 (개수는 버튼 `title`에 노출) |
| `HeaderBar` | `설정` | 항상 활성 | `activeDrawer = "settings"` + `GetSecretStatuses()` | `SettingsDrawer` 열기 (키 평문 없음) |
| `WorkspaceStrip` | `[정보 ▾]` / `[열기 ▾]` (`로컬 폴더` / `원격 레포` / `해제`) | `정보`: 항상, `열기`: `chatRunState === "idle" \|\| "error"` | `#workspace-details` 토글 / `SelectWorkspace` / `RemoteRepoModal` 열기 / `CloseWorkspace` | 작업공간 메타·전체 경로 토글 또는 `WorkspaceSummary` 반영 및 상태 초기화 |
| `WorkspaceStrip` | `[↻]` 동기화 / `⎇ 브랜치 ▾` | `workspace !== null && isRemote && !disabled` (`정보` 펼침 내) | `GitService.SyncCurrentRemoteRepo()` / `ListRemoteBranches`→`SwitchRemoteBranch` | Shallow fetch + reset + 재스캔 (열린 세션 Prefix 불변, 활성 브라우저 자동 `OFF`) |
| `LocalPreviewBanner` | `[연결 해제]` | `browserStatus.mode === "local_preview"` (항상 활성) | `BrowserService.Disconnect()` | Headless 브라우저 즉시 종료, `browser_tmp/` 삭제, 메모리 캡처 소거 후 `mode = "off"` |
| `ChatControlTelemetryBar` | `ID ▾` / `대화 옵션 ▾` | `ID`: `selectedModelId !== ""`, `대화 옵션`: 항상 (내부 제어 `disabled` 유지) | `#active-model-identity` 또는 `#chat-options-panel` 토글(타 팝오버와 상호 배타) | 전체 모델 ID·표시명 확인/복사, `프롬프트`·`추론`·`검색`·`스킬`·`브라우저` 패널 열기/닫기 |
| `ChatControlTelemetryBar` | `브라우저 ... ▾` 팝오버 (`꺼짐`/`외부 웹 페이지 열람 (HTTPS)` · `웹페이지 열람 전용(검색 아님)` 부제 및 `SEARCH OFF` 안내 배너(`[검색 설정]`/`[자율 탐색 설정]` 바로가기)/`로컬 프리뷰` · `[연결 테스트]` · `[승인 및 연결]`) | `꺼짐`: 항상 활성(비상 정지), 모드 전환: `!isWorkspaceTransitioning`, 테스트: 유효 루프백 URL 시 | `BrowserService.Disconnect` / `SetMode` / `TestLocalPreview` | 3단 상호 배타 모드 즉시 전환(기존 세션 파기), 최근 루프백 오리진 최대 5개 기록, 다음 턴 5종 브라우저 도구 자동 반영 |
| `ChatControlTelemetryBar` | `모델 / 프롬프트 / 추론 / 검색 드롭다운` | `chatRunState === "idle" \|\| "error"` | 현재 세션/턴 오버라이드 상태 변경 (`프롬프트` 변경 시 활성 기본값 동기화, **`검색` 변경 시 `SearchService.SaveSearchConfig` 즉시 저장**) | 다음 `SendMessage`부터 새 세션을 열지 않고도 선택 모델·추론·마스터 프롬프트·**웹 검색엔진 스키마 및 Layer 5 하네스** 즉시 반영 |
| `ChatControlTelemetryBar` | `본문 n%` 텍스트 배율 | 항상 활성 | `WindowService.SetContentScale(pct)` (팝오버/슬라이더/±/`100%` 초기화, 단축키 `Ctrl + =/- /0`) | `contentScalePct` 즉시 갱신·`config.json` 영속화, 상단 크롬 고정 채 본문만 `50%~200%` 스케일 |
| `MessageItem` | `BROWSER · N건` 썸네일 클릭 / `[이미지 저장]` | `captureId !== ""` (`GetCapturePreview` 라이브 시) | `VisualZoomModal`(`kind: "image"`) 또는 `ExportService.ExportImage` | 메모리 링 버퍼 이미지 확대 보기 및 `SaveFileDialog` 수동 저장 (만료 시 메타데이터 안내) |
| `MessageItem` | `타 엔진으로 전환` (`ERR_SEARCH_QUOTA` 인라인 바) | `searchRead.errorCode === "ERR_SEARCH_QUOTA"` 및 타 등록 엔진 존재 & `!isStreaming` | `SearchService.SaveSearchConfig({ ...config.search, activeEngine: target })` | 한도 초과 엔진에서 다른 등록 엔진으로 1클릭 즉시 전환 |
| `MessageItem` | `편집 후 저장` / `저장 후 켜기` (Skill 초안 승인 카드) | `propose_skill_draft` 카드 수신 시 (`valid` 검증 상태) | `편집`: `SkillAuthorModal` 프리필 / `저장 후 켜기`: `SkillService.SaveSkillDraft(draft, false, true)` | 명시 클릭 전 디스크 0바이트; 클릭 후 `O_EXCL` 저장·활성화 |
| `MessageItem` | `Hand-off 초안 ↗` | `workspace !== null && !isStreaming` | `HandoffService.DraftHandoffFromSession(sessionId, messageId)` | `HandoffDrawer`를 `"new"` 모드로 열고 초안 프리필 |
| `MessageItem` | `스킬 초안 ↗` | `!isStreaming && message.content !== ""` | `SkillService.DraftSkillFromMessage(sessionId, messageId)` | `SkillAuthorModal`을 열고 대화 기반 `SKILL.md` 초안 프리필 |
| `MessageItem` | `복사 ▾` (`서식 복사` / `텍스트 복사` / `Markdown 원문`) | 메시지 텍스트 비어있지 않음 | `clipboard.ts` (`copyRichHTML` · `copyPlainTextPreservingTables` · `copyMarkdownRaw`) | `800ms` 동안 라벨 `"복사됨"` 표시 (단일 표 `TSV` 미니 버튼 별도 제공) |
| `MessageItem` / `HandoffDrawer` / 블록 | `저장 ▾` (`DOCX` / `PDF` / `PNG` / `JPG`) | `!isStreaming && content !== ""` | `exportCapture.ts` → `ExportService.ExportDOCX` / `ExportImage` / `ExportPDF` (`SaveFileDialog`, 폴백 시 `#codementor-print-stage` + `window.print()`) | 사용자가 직접 지정한 경로에 파일 저장 완료 또는 취소(원본 워크스페이스 무변경) |
| `SelectionToolbar` | `서식 복사` / `텍스트 복사` / `저장 ▾` | `.md-body` 또는 `HandoffDrawer` 미리보기 선택 비어있지 않음 | `clipboard.ts` (`materializeRangeFragment`로 라이브 시각 요소·인라인 조상 서식 보존) 또는 `exportCapture.ts` → `ExportService.*` | 즉시 복사/저장 후 `"복사됨"` 피드백 또는 선택 해제 시 닫힘 |
| `Composer` | `@ 파일` / `/ 스킬` / `📎 미디어` | `workspace !== null && chatRunState === "idle"` | `@`: 파일 팝오버 / `/`: 활성 스킬 팝오버 / `📎`: `FilesDrawer` | 첨부 칩 또는 명시적 `explicitSkills` 칩 추가 |
| `Composer` | `Hand-off 쓰기` | `workspace !== null && chatRunState === "idle" \|\| "error"` | 턴별 `allowHandoffWrite` 토글(기본 `false`) | ON(`aria-pressed="true"`, `--accent-tint`) 시 다음 `SendMessage` 1회에 한해 쓰기 도구 명시 승인 후 자동 `false` 복귀 |
| `Composer` | `새 대화` | `hasWorkspace && (chatRunState === "idle" \|\| "error")` | `ChatService.CreateSession(workspaceHash, activeMode)` | 메시지 피드 및 첨부 칩 초기화 |
| `Composer` | `전송` | `(chatRunState === "idle" \|\| "error") && hasWorkspace && hasActiveModel && !attachmentError && !isBudgetBlocked && (input.trim() !== "" \|\| attachments.length > 0)` | `ChatService.SendMessage(...)` | 입력창·토글 리셋 후 `preparing_attachments`/`streaming` 전환 |
| `Composer` | `중지` | `chatRunState !== "idle" && chatRunState !== "error" && chatRunState !== "cancelling"` | `ChatService.CancelRun(sessionId)` | `chatRunState = "cancelling"` 표시 후 `done` 수신 시 `idle` 복귀 |
| `HandoffDrawer` | `새 문서 생성` | `slugRegexPass && content.trim() !== ""` | `HandoffService.CreateHandoffDoc(...)` | `_codementor_handoff/YYYY-MM-DD_slug.md` 생성, 편집 모드 전환 |
| `HandoffDrawer` | `저장` | `selectedDoc !== null && isDirty` | `HandoffService.UpdateHandoffDoc(...)` | 성공 시 `sha256` 갱신; `ERR_HANDOFF_CONFLICT` 시 확인 모달 표시 |
| `HandoffDrawer` | `삭제` | `selectedDoc !== null` | 확인 모달 후 `HandoffService.DeleteHandoffDoc(docId)` (외부 변경 충돌 시 `ForceDeleteHandoffDoc`) | 소유 문서 삭제, 목록으로 복귀 |
| `HandoffDrawer` | `폴더 열기` | `workspace !== null` | `HandoffService.OpenHandoffFolder()` | 로컬 `_codementor_handoff/` 또는 원격 `remote_handoffs/<wsHash>/` 탐색기 열기 |
| `SessionsDrawer` | `이름변경 / 삭제` | `chatRunState === "idle" \|\| "error"` | `ChatService.RenameSession` / `DeleteSession` | 세션 제목/목록 갱신 (삭제 시 원격 파일 함께 정리) |
| `SettingsDrawer` | `키 저장` | `rawKeyInput.trim().length > 0` | `ConfigSecretService.SetProviderAPIKey(...)` | 즉시 `rawKeyInput = ""` 소거, `SecretStatus` 갱신 후 자동 `FetchModels` 트리거 |
| `SettingsDrawer` | `키 삭제` | `secretStatus.configured === true` | `ConfigSecretService.DeleteProviderAPIKey(provider)` | `SecretStatus.configured = false` 갱신 |
| `SettingsDrawer` | `모델 불러오기` | `secretStatus.configured === true \|\| isLocalOpenAICompat` | `ConfigSecretService.FetchModels(provider)` | `model_cache.json` 갱신 결과를 드롭다운에 즉시 반영 |
| `SettingsDrawer` | `프로필 저장` | `selectedModelID !== ""` | `ConfigSecretService.SaveActiveModel(...)` | `activeModel`, `activeReasoningLevel`, `ModelUserOverride` 확정 저장 |
| `SettingsDrawer` | `프롬프트 저장 / 삭제 / 활성 적용` | 이름·본문(`<= 32 KiB`) 유효 시 | `SavePromptProfile` / `DeletePromptProfile` / `SetActivePromptProfile` | `prompt_profiles.json` 갱신 및 열려 있는 대화창 턴 프로파일과 동기화 |
| `SettingsDrawer` (`검색` 탭) | `검색 키 저장 / 삭제` | `rawSearchKey.trim().length > 0` / 등록 상태 | `SearchService.SetSearchAPIKey` / `DeleteSearchAPIKey` | 즉시 입력창 비움, `SlotStatus` 갱신 (활성 엔진 삭제 시 `activeEngine = ""` 자동 해제) |
| `SettingsDrawer` (`검색` 탭) | `연결 테스트` | 해당 검색엔진 키 등록됨 | `SearchService.TestSearchEngine(engine)` | `"테스트 시 1쿼리/크레딧 소모"` 고지 아래 최소 쿼리(`"golang"` 1건) 결과·지연시간 표시 |
| `SettingsDrawer` (`검색` 탭) | `검색 설정 저장` | 항상 활성 | `SearchService.SaveSearchConfig(cfg)` | 기본 엔진·`MaxResults(1~8)`·`AutoFallback`·폴백 순위 저장 및 상단 `SEARCH` 칩 동기화 |
| `SettingsDrawer` (`스킬` 탭) | `+ AI로 스킬 만들기` / `불러오기` / `ON·OFF` / `편집` / `폴더` / `삭제` | 각 조건 충족 시 | `SkillAuthorModal` / `ImportSkillFromDialog` / `SetSkillEnabled` / `GetSkillDetail` / `OpenSkillFolder` / `DeleteSkill` | 앱 전용 `skills/` 갱신 및 Layer 6 카탈로그·`SKILLS` 팝오버 즉시 반영 |
| `SettingsDrawer` (`Git` 탭) | `↻ 새로고침` / `Git 설정 저장` / `PAT·SSH 패스프레이즈 저장·삭제` / `연결 테스트` / `캐시 삭제` | 각 호스트·입력 조건 충족 시 | `DiagnoseGitEnv` / `SaveGitConfig` / `SetGitHostPAT` / `SetSSHKeyPassphrase` / `TestGitHostConnection` / `DeleteCachedRepo` | 3단 신호등 갱신, PAT/패스프레이즈 즉시 입력란 소거, 호스트 인증 테스트·디스크 캐시 정리 |
| `SettingsDrawer` (`브라우저` 탭) | `다시 확인` / `브라우저 설정 저장` | 항상 활성 | `BrowserService.GetStatus` / `BrowserService.SaveBrowserConfig(cfg)` | Edge/Chrome 탐색 진단 갱신, `customBrowserPath`(`ValidateBrowserExecutablePath` + PDF 공용)·기본 뷰포트·유휴 타임아웃(`3~30분`)·Mode A 임의 HTTPS 토글 저장 |
| `RemoteRepoModal` | `원격 레포 열기` / `신뢰하고 계속` (SSH TOFU) | 유효 URL 입력 / 미등록 SSH 호스트 키 프롬프트 시 | `GitService.OpenRemoteRepo` / `ConfirmSSHHostKey` | Shallow Clone 진행 바(`codementor:git:progress`) 표시 후 `Workspace` 마운트 또는 `known_hosts` 승인 |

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
3. **드로어 단일 열림 규칙**: 한 시점에 `DrawerID`는 `"none"`, `"files"`, `"handoff"`, `"sessions"`, `"settings"` 중 오직 하나만 열 수 있다. 다른 드로어를 열면 기존 드로어는 즉시 교체된다(단, `SettingsDrawer` `busy` 상태 및 `HandoffDrawer` 저장 중/미저장 변경 가드가 활성인 경우 해당 확인/해제 절차를 먼저 통과해야 전환·닫기가 실행된다).
