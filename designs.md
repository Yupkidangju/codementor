# CodeMentor UI/UX Design Specification (`designs.md`)

**문서 버전:** `0.8.3` (`1920×1080` 와이드 2-컬럼 워크벤치 + `< 1024px` 컴팩트 폴백 UI 리팩토링)
**디자인 철학:** Calm Enterprise Swiss (국제 타이포그래피 양식 기반의 실무 중심 2-컬럼 워크벤치/컴팩트 하이브리드 UI · 원본 코드·로컬 데이터 비수정 원칙)

---

## 1. 핵심 경험 (Core Experience)

CodeMentor는 기본 **`1920 × 1080 px`**(모니터 `WorkArea` 자동 클램핑, 최소 **`420 × 540 px`**) 해상도의 2-컬럼 와이드 워크벤치로 동작하며, 사용자가 창을 `1024 px` 미만으로 줄이면 기존 카카오톡형 컴팩트 세로 창(`420 × 680 px` 호환)으로 자동 폴백하는 제3자 조언자다.
- **시각적 원칙**: 네온 글로우, 그라데이션 배경, 부풀어 오른 3D 말풍선, 장식적 아바타를 배제한다. 여백, `1px` 헤어라인 경계선, 명확한 위계, 단정한 모노스페이스 메타데이터로 정보를 전달한다.
- **즉각적 신뢰**: 창 상단에 **`비수정`** (원본 코드·로컬 데이터 비수정, 승인된 산출물만 격리 저장) 상태 배지가 상시 고정되고, AI가 Read-Only 도구(`list_dir`, `read_file`, `search_text`)로 파일을 조회할 때마다 메시지 내부에 `READ · 경로 · 라인` 기록이 접힘 바 형태로 남아 사용자가 AI의 근거를 즉시 검증할 수 있다.
- **반응형 2-컬럼 도킹 & 단일 컬럼 폴백**:
  - **와이드 모드 (`>= 1024px`)**: 좌측 대화 캔버스(`flex: 1; min-width: 520px`) 상단에 `44px` `INFO & STATUS` 통합 바 + `36px` 1줄 대화 제어 바를 두고, 우측 전고 도킹 패널(`480px` 기본, `400~680px` 스플리터 조절, `◫` 접기/펼치기)에 `대화 · 파일 · 문서 · 설정` 4탭을 도킹한다(기본 활성 탭: `'sessions'`/`대화`).
  - **컴팩트 모드 (`< 1024px`)**: `v0.8.2` 단일 컬럼 + 우측 슬라이드 오버 드로어 4종으로 자동 폴백하고 `Esc`로 열린 오버레이 드로어를 닫는다.

---

## 2. 전체 화면 및 드로어 전환 흐름 (Screen Flow)

```mermaid
flowchart TD
    Launch["앱 실행 (기본 1920x1080 · WorkArea 클램핑)"] --> BP{"창 너비 >= 1024px?"}
    BP -- "Yes (와이드 워크벤치)" --> Wide["좌측 대화 캔버스 + 4px 스플리터 + 우측 전고 도킹 패널 (기본 480px · 대화 탭)"]
    BP -- "No (< 1024px)" --> Compact["단일 컬럼 캔버스 + 슬라이드 오버 드로어 (v0.8.2 컴팩트)"]

    Wide -->|"대화/파일/문서/설정 탭 · ◫ 접기 · openHandoffDoc"| WideSwitch{"settingsBusy / Handoff saving 가드"}
    WideSwitch -- "통과" --> WidePanel["도킹 탭 전환 / 접기·펼치기 (미저장 문서 • 유지 · SavePanelLayout 영속화)"]

    Compact -->|"헤더 버튼 / Hand-off 초안"| Overlay["우측 슬라이드 오버 드로어 (Esc/닫기 복귀)"]
```

---

## 3. 창 규격 및 레이어 구조 (Window Geometry & Layer Stack)

### 3.1 창 규격 및 레이아웃 영속화
- **기본 크기**: `1920 × 1080 px` (기동 `WindowShow` 시 Wails DIP `Screen.WorkArea` 기준으로 클램핑 + 필요 시 중앙 정렬; 기존 `v0.8.2` `config.json`의 `LayoutVersion < 2`는 `alwaysOnTop`/`contentScalePct`를 유지한 채 1회 승격)
- **최소 크기**: `420 × 540 px` (하단 입력창 및 헤더 레이아웃 붕괴 방지)
- **리사이즈 및 우측 패널 영속화**: 자유 리사이즈 지원 (`500ms` 디바운스 `WindowDidResize` 영속화, 최소화/최대화 상태 제외 및 종료/닫힘 시 플러시). 우측 도킹 패널 너비(`400 ~ 680 px`, 기본 `480px`, 스플리터 더블클릭 시 `480px` 복원)와 접힘 상태(`◫`)는 `WindowService.SavePanelLayout`으로 저장한다.
- **Always-on-Top**: 헤더 우측 `Pin` 토글로 즉시 활성/비활성 (`WindowService.SetAlwaysOnTop`)

### 3.2 Z-Index 레이어 구조
| Layer | Z-Index | 구성 요소 | 동작 |
| --- | --- | --- | --- |
| Base Shell | `1` | **와이드 (`>= 1024px`)**: 좌측(`HeaderBar` 44px `INFO & STATUS` 통합 바 + `ChatControlTelemetryBar` 36px 1줄 제어 바 + `MessageFeed` + `Composer`) + `4px` 스플리터 + 우측 전고 도킹 패널(`44px` 4탭 바 + 활성 도킹 드로어)<br>**컴팩트 (`< 1024px`)**: Header(`44px`) + Workspace Strip(`>= 36px`) + `LocalPreviewBanner`(`28px`) + Control & Telemetry Bar + Message Feed + Composer | 창 폭 `1024px` 기준 자동 전환 |
| Inline Menus, Bars & Popovers | `20`–`38` | `MessageItem`/`HandoffDrawer` 메뉴(`z=20`), `Composer` `@파일`/`/스킬`(`z=22`), 상단 바 루트(`.ctrl-telemetry` `z=25` / `.ws-strip` `z=28` / `.header-bar` `z=30`), `SelectionToolbar` 저장 메뉴(`z=32`), 상단 드롭다운·팝오버(`대화 옵션`/`ID`/`RULES`/`BRANCH`/`OPEN_MENU`/`정보`/`SKILLS`/`BROWSER`/`세션 사용량`/`본문 n%` 일괄 `z=38`) | 필요 시 부유 표시 (상호 배타·바깥 클릭·`Escape` 닫힘) |
| Floating Block / Selection Bar | `30` / `56` / `60` / `64`–`66` | `SelectionToolbar`(컴팩트 기본 `30`, 오버레이 열림 `56`, 와이드 도킹 모드 `60`), `pendingBlockExport` 블록 저장 메뉴(`64`–`65`) 및 토스트(`66`) | 뷰포트 경계 클램핑 |
| Drawer Backdrop (컴팩트 전용) | `40` | 반투명 스크림 (`rgba(17, 19, 21, 0.24)`) | `< 1024px` 컴팩트 모드에서만 표시 |
| Slide-Over Drawer (컴팩트 전용) | `50` | `FilesDrawer` / `HandoffDrawer` / `SessionsDrawer` / `SettingsDrawer` (`docked=false`) | 컴팩트 모드 우측 오버레이 (`docked=true` 시 `position: relative`, `z-index: auto`) |
| Modal Confirm / Author | `68` / `70` | `SkillAuthorModal` / `RemoteRepoModal` 백드롭(`68`) 및 본체(`70`), Hand-off 충돌·삭제 확인 / 세션 삭제 확인(`70`) | `min(392px, 94vw)`, 전체 창 기준 중앙 다이얼로그 |
| Visual Zoom Modal | `80 / 85` | `VisualZoomModal` 백드롭(`80`) 및 Mermaid/Chart/브라우저 캡처 확대 모달(`85`) | 도킹 패널 및 모달 최상위에서 확대 및 저장 |

### 3.3 메인 창 영역 배치
#### A. 와이드 워크벤치 (`>= 1024px` · 기본 `1920 × 1080`)
```text
+-----------------------------------------------------------------------+---+---------------------------+
| ■ CodeMentor · ● D:\go\CodeMentor [⎇branch][RULES][비수정][정보▾][열기▾]|   | [대화*] [파일] [문서] [설정] | 44px
|                                         ... [PREVIEW] [본문 100%][📌][◫]|   +---------------------------+
+-----------------------------------------------------------------------+   |                           |
| [모델 ▾][ID▾] [프롬프트 ▾] [추론 ▾] [검색 ▾] [스킬 ▾] [브라우저 ▾] [문맥%]| 4 |   우측 전고 도킹 패널       | 36px+2px
+-----------------------------------------------------------------------+ p |   (기본 480px, 400~680px, |
|                                                                       | x |    ◫ 접기/펼치기,         |
|                         MessageFeed (flex: 1)                         |   |    기본 탭: 대화(sessions))|
|   ┌───────────────────────────────────────────────────────────────┐   | 스 |   - 대화: 세션 검색/관리   |
|   │ 일반 산문/목록/인용 (.is-wide-canvas prose): max-width 980px   │   | 플 |   - 파일: Read-Only 트리   |
|   └───────────────────────────────────────────────────────────────┘   | 리 |   - 문서: Handoff 편집/저장|
|   ┌───────────────────────────────────────────────────────────────┐   | 터 |   - 설정: 6탭 480px 일괄   |
|   │ Mermaid 도식 / Markdown 표 / 코드블록 / 수식: width 100%       │   |   |                           |
|   └───────────────────────────────────────────────────────────────┘   |   |                           |
+-----------------------------------------------------------------------+   |                           |
| Composer (하단 고정, max-width 1120px 중앙): 첨부 칩 · 입력창 · 전송    |   |                           |
+-----------------------------------------------------------------------+---+---------------------------+
```

#### B. 컴팩트 폴백 (`< 1024px` · `420 × 680` 호환 · UI 제안 B 유지)
```text
┌───────────────────────────────────────────────────┐
│ ■ CodeMentor   [파일] [문서] [대화] [설정] [📌]   │ 44px · HeaderBar (compact)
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
│ MessageFeed (flex: 1, width: 100%)                │
├───────────────────────────────────────────────────┤
│ Composer (full width)                             │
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
  --topbar-h: 44px;
  --controlbar-h: 36px;
  --splitter-w: 4px;
  --prose-max-width: 980px;
  --composer-max-width: 1120px;
  --shadow-elevated: 0 4px 12px rgba(17, 19, 21, 0.10);
  --motion-press: 80ms linear;
  --motion-drawer: 120ms ease-out;
}
```

### 타이포그래피 규격
- **하이브리드 와이드 타이포그래피 (`< 1024px` vs `>= 1024px`)**:
  - 컴팩트 모드(`< 1024px`): `13px`, `line-height: 1.55`, 컨테이너 폭 `100%` 활용.
  - 와이드 모드(`.is-wide-canvas`): 과도한 문장 행 길이를 막기 위해 일반 산문·제목·목록·인용구(`.md-body > p/ul/ol/blockquote/h1~h4/hr`), `.user-text`, `.thought-box`, `.reads-box`, `.handoff-cards`는 `max-width: var(--prose-max-width)` (`980px`)로 제한하고, `.md-visual-block`(Mermaid/Chart.js), `.md-table-wrap`, `.md-code-block`/`pre`, `.md-math-block`은 좌측 가용 캔버스 너비 `100%`로 확장한다.
- **메타데이터(시간, 파일경로, 토큰, 모델명)**: `11.5px` `--font-mono`, `font-variant-numeric: tabular-nums`.
- **인라인 코드 및 코드 블록**: `12px` `--font-mono`, 배경 `--bg-code`, 테두리 `1px solid --border-hairline`, 가로 넘침 시 블록 내부에만 `overflow-x: auto` 적용(전체 창 가로 스크롤 금지).
- **Markdown 표 가독성(화면 전용)**: `.md-table-wrap`(`overflow-x: auto`)이 표 가로 스크롤을 단독 담당하며 `.md-table-bar`를 좌측 고정(`position: sticky; left: 0`)한다. 화면 표는 `width: max-content; min-width: 100%`로 열 폭을 확보하고, 셀(`th`/`td`)은 `min-width: 84px; max-width: 280px`(와이드 캔버스 `420px`)·`word-break: keep-all; overflow-wrap: break-word`를 적용해 일반 설명 문장은 자연 줄바꿈하되 과도한 세로 분절을 막는다. 표 셀 내부 인라인 코드(`code.md-inline-code`)는 `white-space: nowrap; word-break: normal`로 식별자·수치 분절을 방지한다(일반 `.md-body` 본문 및 `#codementor-print-stage` 인쇄/PDF CSS 비변경).

### Z-Index 레이어 스택 (Stacking Context Hierarchy)

| `z-index` | 계층 / 컴포넌트 | 역할 및 비클리핑 규칙 |
| --- | --- | --- |
| `20` | `MessageItem` `.copy-menu` / `HandoffDrawer` 메뉴 | 메시지·편집기 내부 인라인 메뉴 |
| `22` | `Composer` `.mention-popover` (`@파일`·`/스킬`) | 피드 메뉴 위, 제어 바 아래 |
| `25` | `ChatControlTelemetryBar` (`.ctrl-telemetry`) | 대화 제어 바 루트 스태킹 컨텍스트(내부 팝오버 `z: 38`) |
| `28` | `WorkspaceStrip` (`.ws-strip`) | 컴팩트 워크스페이스 스트립 루트(와이드 시 `HeaderBar` 내 통합, 팝오버 `z: 38`) |
| `30` | `HeaderBar` (`.header-bar`) / `SelectionToolbar`(컴팩트 `30`, 와이드 `60`) | 최상단 바 루트(`본문 %` 팝오버 `z: 38`). 팝오버 조상(`.header-inline-slot`, `.ws-strip`, `.ctrl-telemetry`)에는 `overflow: hidden` 미사용 |
| `38` | 상단 바 드롭다운·팝오버 (`.header-scale-popover`, `.ws-details.is-wide-pop`, `.rules-popover`, `.branch-popover`, `.action-popover`, `.options-panel`, `.telemetry-popover`) | 각 상단 바 루트 내부에서 동일 계층 유지, 상호 배타 열기(`codementor:close-topbar-popovers`)·바깥 클릭·캡처 `Escape` 닫힘 |
| `40` / `50` | 컴팩트 드로어 백드롭(`40`) 및 드로어 본체(`50`) | `< 1024px` 오버레이 드로어 |
| `64`~`66` | 블록 내보내기 메뉴 (`.block-export-backdrop` `64` / `.block-export-menu` `65` / 알림 `66`) | 뷰포트 고정 메뉴 |
| `68` / `70` | 모달 백드롭(`68`) 및 본체(`70`) (`RemoteRepoModal`, `SkillAuthorModal`, `HandoffDrawer`/`SessionsDrawer` 확인 모달) | 모달 대화상자 |
| `80` / `85` | `VisualZoomModal` 백드롭(`80`) 및 뷰포트(`85`) | 최상위 시각물 확대 모달 |

---

## 5. 화면별 요소 목록 및 데이터 연결 (Inventory & Data Binding)

| 컴포넌트 | 표시 요소 | 구독/연결 데이터 및 이벤트 |
| --- | --- | --- |
| `HeaderBar` | **와이드(`layoutMode="wide"`)**: `44px` `INFO & STATUS` 통합 바 — 앱 타이틀/LOCAL 태그 + 인라인 슬롯(`WorkspaceStrip` · `LocalPreviewBanner`) + `본문 n%` 배율 팝오버 + **`Pin`** + **`◫`** 우측 도킹 패널 접기/펼치기 (`4`개 중복 드로어 버튼 미노출)<br>**컴팩트(`layoutMode="compact"`)**: 앱 타이틀 + 주 메뉴 **`파일` · `문서` · `대화` · `설정`** + **`Pin`** | `WindowService.GetWindowState`, `WindowService.SavePanelLayout`, `SetContentScale`, `SetAlwaysOnTop` |
| `WorkspaceStrip` | **와이드**: `44px` 바 내부 인라인 경로 복사 + `⎇branch` + `[↻]` + `RULES N` + `비수정` + `정보 ▾`(드롭다운 팝오버 `#workspace-details`) + `열기 ▾`<br>**컴팩트**: `>= 36px` 스트립(정보 기본 접힘) | `codementor:workspace:updated`, `GitService.ListRemoteBranches`, `SwitchRemoteBranch`, `SyncCurrentRemoteRepo`, `CloseWorkspace` |
| `LocalPreviewBanner` | Mode B(`local_preview`) 활성 시 와이드에서는 `INFO & STATUS` 내부 인라인 알약(`PREVIEW` · 오리진 · `LIVE` · `[해제]`), 컴팩트에서는 `28px` 독립 배너로 표시 | `browserStatus`, `codementor:browser:status`, `BrowserService.Disconnect` |
| `RemoteRepoModal` | `z-index: 70` 모달(`min(392px, 94vw)`): 원격 Git URL 입력(GitHub/GitLab HTTPS/SSH), 선택적 브랜치, 최근 원격 레포 빠른 선택, `codementor:git:progress` 클론 진행률 바, 미등록 SSH 호스트 접속 시 **SSH TOFU 공개키 확인(SHA-256 핑거프린트·`[신뢰하고 계속]`)** 뷰 (일부 승계 미완료 시에도 마운트 요약 반영 후 메인 경고 배너로 인계) | `GitService.OpenRemoteRepo`, `ConfirmSSHHostKey`, `WorkspaceService.GetCurrentWorkspace`, `codementor:git:progress` |
| `ChatControlTelemetryBar` | **와이드(`layoutMode="wide"`)**: `36px` 1줄 제어 바(`모델 ▾`+`ID ▾` · `프롬프트 ▾` · `추론 ▾` · `검색 ▾`(`⚙ 검색 키 설정…` 포함) · `스킬 N ▾` · `브라우저 ... ▾` · `문맥 n%` + `2px` 게이지, `container-type: inline-size` `<= 780px` prefix 축약·`<= 660px` 자동 래핑)<br>**컴팩트(`layoutMode="compact"`)**: 독립 모델 행 + `대화 옵션 ▾` 오버레이(`z=38`, `.ctrl-telemetry` `z=25` 내) + 요약 + `본문 n%` + `문맥 n%` | `modelCache`, `activeModelKey`, `activeReasoningLevel`, `promptProfiles`, `searchCaps`, `searchStatuses`, `config.search`, `skills`, `browserStatus`, `config.recentLocalPreviews`, `BrowserService.*`, `SessionUsage`, `WindowService.SetContentScale` |
| `MessageFeed` | `isWide` 지원(`empty-card` `max-width: 720px` 중앙 정렬): `ERR_VAULT_UNREADABLE` 복구 배너, `ERR_LEGACY_MIGRATION_PARTIAL` 승계 배너, 최근 폴더 리스트, 사용자/조언자 블록(와이드 시 산문 `max-width: 980px`, Mermaid/Chart/표/코드 `100%`), 접힘식 `THINKING`·`READ`·`SEARCH`·`SKILL`·`BROWSER` 트레이스, Skill/Hand-off 카드, `VisualZoomModal`, `[복사 ▾]`·`[저장 ▾]` | `vaultCorruptError`, `legacyMigrationWarning`, `codementor:chat:*`, `codementor:chat:browser_read`, `BrowserService.GetCapturePreview`, `codementor:media:status`, `ExportService.*` |
| `SelectionToolbar` | 와이드 `z=60` / 컴팩트 `z=30` (`56`) 플로팅 미니 바: `.md-body` 및 `HandoffDrawer` 미리보기 텍스트 선택 시 선택 영역 상/하단에 `서식 복사` · `텍스트 복사` · **`저장 ▾` (`DOCX`/`PDF`/`PNG`/`JPG`)** 표시(선택 범위 내 라이브 `<canvas>`/`<svg>` 비트맵 실체화 및 감싸는 인라인 조상 서식 보존) | `clipboard.ts` (`materializeRangeFragment`), `exportCapture.ts`, `ExportService.*` |
| `Composer` | `isWide` 시 `.composer-inner` (`max-width: 1120px`) 중앙 정렬, 첨부 칩 & 명시 선택 스킬 칩(`/{name} ×`), `/` 인라인 스킬 팝오버, `@파일`/`/스킬`/`📎미디어`/`Hand-off 쓰기`, 예상 토큰, `새 대화`, 입력창(`--content-scale`, 한국어 IME 조합 보호), `전송`/`중지` | `WorkspaceService.PreviewFileMetaForModel`, `BudgetCheckResult`, `ChatRunState`, `AllowHandoffWrite`, `enabledSkills` |
| `FilesDrawer` | `docked` 지원(`true`일 때 백드롭·닫기 생략, `!workspace` 안내 표시): 검색 입력, `.gitignore` 경고 배너, Read-Only 트리(첨부 선택 및 순번 역전 방어), `보안 제외 목록` | `WorkspaceService.GetWorkspaceTree`, `RescanWorkspace` |
| `HandoffDrawer` | `docked` 지원 + `dismissTransientOverlays()`(와이드 `Escape` 시 일시 모달/확인 바만 닫고 패널 유지), **비파괴 탭 전환**(`대화`/`파일`/`설정`·`◫` 접기 시 초안 메모리 보존, `목록`/`+ 새 문서`/타 문서/워크스페이스 변경·해제 등 파괴적 이탈 시만 `confirm_dirty` 가드): `_codementor_handoff/` 또는 `remote_handoffs/<wsHash>/`, `saving`/`isDirty`(CRLF 정규화)/`editorGen` 가드, 리치 편집/미리보기, `[복사 ▾]`/`[저장 ▾]` | `HandoffService.*`, `codementor:handoff:updated`, `ExportService.*` |
| `SessionsDrawer` | `docked` 지원(와이드 기본 탭 `'sessions'`/`대화`, `+ 새 대화`/세션 선택 시 도킹 패널 유지): 검색, 이름변경, 삭제, 토큰·캐시 히트율 요약, Markdown 복사 | `ChatService.ListSessions`, `LoadSession`, `RenameSession`, `DeleteSession` |
| `SettingsDrawer` | `docked` 지원 + `initialTabSeq` 반응형 탭 전환(일반 탭 재오픈 시 직전 하위 탭 유지, `openSettingsTab` 딥링크 시에만 전환; 와이드 기본 `480px`에서 6탭 한 줄 짤림 없이 수용, `400px` 이하 `3×2` 래핑), `검색` 탭 **1단계 API 키 등록**(최상단) → **2단계 정책/폴백** 순서 및 지연 로드(`refreshSearchMeta`): **`모델`** · **`검색`** · **`스킬`** · **`Git`** · **`브라우저`** · **`일반`** | `ConfigSecretService.*`, `SearchService.*`, `SkillService.*`, `GitService.*`, `BrowserService.*`, `WindowService.SetContentScale` |
| `SkillAuthorModal` | `z-index: 70` 모달(`min(392px, 94vw)`): 자연어 요청 입력 + 선택적 ProjectMap 체크박스, `[AI 초안 생성]`, `[✓ 표준 규격 통과]`/오류 배지 & `SKILL.md` 편집기(`64 KiB` 카운터), 기존 스킬 편집 시 기존 리소스 목록 및 명시적 삭제 토글(미지정 리소스는 서버 보존), `[AI로 다듬기]`, `[저장]` / `[저장 후 바로 켜기]` | `SkillService.GenerateSkillDraft`, `RefineSkillDraft`, `SaveSkillDraft` |

---

## 6. 버튼 및 CTA 정책 (Button & CTA Policies)

모든 버튼은 활성화 조건, 호출 계약, 결과 상태를 명확히 가진다.

| 화면/영역 | 버튼명 | 활성화 조건 | 실행 액션 / Bridge 호출 | 결과 상태 업데이트 |
| --- | --- | --- | --- | --- |
| `HeaderBar` | `Pin` (항상 위) | 항상 활성 | `WindowService.SetAlwaysOnTop(!alwaysOnTop)` | `alwaysOnTop` 및 `config.window.alwaysOnTop` 동시 토글, 핀 버튼 `--accent-tint` 활성 표시 |
| `HeaderBar` (`wide`) | `◫` 우측 패널 접기/펼치기 | `viewportWidth >= 1024` (설정/문서 저장 중 잠금 표시) | `toggleRightPanelCollapsed()` → `navigatePanel('none')` 또는 펼침 + `WindowService.SavePanelLayout` | 도킹 패널·스플리터 숨김/복원 (`settingsBusy`/`handoffSaving` 중 차단, 미저장 `Handoff` 초안은 메모리 유지) |
| `HeaderBar` (`compact`) | `파일` / `문서` / `대화` / `설정` | `파일`·`문서`·`대화`: `workspace !== null`, `설정`: 항상 | `navigatePanel(drawer)` (`설정`은 직전 하위 탭 유지) | 컴팩트 오버레이 드로어 열기/닫기 (`Handoff` 미저장 시 `•` 표시 및 초안 유지) |
| 우측 패널 4탭 / 스플리터 (`wide`) | `대화` · `파일` · `문서` · `설정` / `4px` 리사이저 | `viewportWidth >= 1024` | `navigatePanel(tab)`, 포인터 드래그(`400~680px`)/더블클릭(`480px`)/키보드(`←`/`→`/`Home`) → `WindowService.SavePanelLayout` | 단일 인스턴스 도킹 드로어 전환(`settingsBusy`/`handoffSaving` 시 잠금 피드백, `설정` 탭은 직전 하위 탭 유지, `문서` 미저장 시 `•` 표시) 및 패널 폭 영속화 |
| `WorkspaceStrip` | `[정보 ▾]` / `[열기 ▾]` (`로컬 폴더` / `원격 레포` / `해제`) | `정보`: 항상, `열기`: `chatRunState === "idle" \|\| "error"` | `#workspace-details` 토글 / `SelectWorkspace` / `RemoteRepoModal` 열기 / `CloseWorkspace` | 작업공간 메타·전체 경로 토글 또는 `WorkspaceSummary` 반영 및 상태 초기화 |
| `WorkspaceStrip` | `[↻]` 동기화 / `⎇ 브랜치 ▾` | `workspace !== null && isRemote && !disabled` (`정보` 펼침 내) | `GitService.SyncCurrentRemoteRepo()` / `ListRemoteBranches`→`SwitchRemoteBranch` | Shallow fetch + reset + 재스캔 (열린 세션 Prefix 불변, 활성 브라우저 자동 `OFF`) |
| `LocalPreviewBanner` | `[연결 해제]` | `browserStatus.mode === "local_preview"` (항상 활성) | `BrowserService.Disconnect()` | Headless 브라우저 즉시 종료, `browser_tmp/` 삭제, 메모리 캡처 소거 후 `mode = "off"` |
| `ChatControlTelemetryBar` | `ID ▾` / `대화 옵션 ▾` | `ID`: `selectedModelId !== ""`, `대화 옵션`: 항상 (내부 제어 `disabled` 유지) | `#active-model-identity` 또는 `#chat-options-panel` 토글(타 팝오버와 상호 배타) | 전체 모델 ID·표시명 확인/복사, `프롬프트`·`추론`·`검색`·`스킬`·`브라우저` 패널 열기/닫기 |
| `ChatControlTelemetryBar` | `브라우저 ... ▾` 팝오버 (`꺼짐`/`외부 웹 페이지 열람 (HTTPS)` · `웹페이지 열람 전용(검색 아님)` 부제 및 `SEARCH OFF` 안내 배너(`[검색 설정]`/`[자율 탐색 설정]` 바로가기)/`로컬 프리뷰` · `[연결 테스트]` · `[승인 및 연결]`) | `꺼짐`: 항상 활성(비상 정지), 모드 전환: `!isWorkspaceTransitioning`, 테스트: 유효 루프백 URL 시 | `BrowserService.Disconnect` / `SetMode` / `TestLocalPreview` | 3단 상호 배타 모드 즉시 전환(기존 세션 파기), 최근 루프백 오리진 최대 5개 기록, 다음 턴 5종 브라우저 도구 자동 반영 |
| `ChatControlTelemetryBar` | `모델 / 프롬프트 / 추론 / 검색 드롭다운` | `chatRunState === "idle" \|\| "error"` | 현재 세션/턴 오버라이드 상태 변경 (`프롬프트` 변경 시 활성 기본값 동기화, **`검색` 변경 시 `SearchService.SaveSearchConfig` 즉시 저장**, `⚙ 검색 키 설정…` 선택 시 `openSettingsTab('search')`) | 다음 `SendMessage`부터 새 세션을 열지 않고도 선택 모델·추론·마스터 프롬프트·**웹 검색엔진 스키마 및 Layer 5 하네스** 즉시 반영 또는 `설정 > 검색` 직행 |
| `ChatControlTelemetryBar` | `본문 n%` 텍스트 배율 | 항상 활성 | `WindowService.SetContentScale(pct)` (팝오버/슬라이더/±/`100%` 초기화, 단축키 `Ctrl + =/- /0`) | `contentScalePct` 즉시 갱신·`config.json` 영속화, 상단 크롬 고정 채 본문만 `50%~200%` 스케일 |
| `MessageItem` | `BROWSER · N건` 썸네일 클릭 / `[이미지 저장]` | `captureId !== ""` (`GetCapturePreview` 라이브 시) | `VisualZoomModal`(`kind: "image"`) 또는 `ExportService.ExportImage` | 메모리 링 버퍼 이미지 확대 보기 및 `SaveFileDialog` 수동 저장 (만료 시 메타데이터 안내) |
| `MessageItem` | `타 엔진으로 전환` / `설정 > 검색 열기` (`ERR_SEARCH_QUOTA` 인라인 바) | `searchRead.errorCode === "ERR_SEARCH_QUOTA"` 및 `!isStreaming` | 타 등록 엔진 존재 시 `SearchService.SaveSearchConfig({ ...config.search, activeEngine: target })`, 부재 시 `openSettingsTab('search')` | 한도 초과 엔진에서 다른 등록 엔진으로 1클릭 즉시 전환 또는 `설정 > 검색` 탭 직행 |
| `MessageItem` | `편집 후 저장` / `저장 후 켜기` (Skill 초안 승인 카드) | `propose_skill_draft` 카드 수신 시 (`valid` 검증 상태) | `편집`: `SkillAuthorModal` 프리필 / `저장 후 켜기`: `SkillService.SaveSkillDraft(draft, false, true)` | 명시 클릭 전 디스크 0바이트; 클릭 후 `O_EXCL` 저장·활성화 |
| `MessageItem` | `Hand-off 초안 ↗` / `HAND-OFF SAVED [열기]` | `workspace !== null && !isStreaming` | `DraftHandoffFromSession` 또는 `openHandoffDoc(docId)` → `navigatePanel('handoff', ...)` | `HandoffDrawer` 전환(와이드 모드에서 패널이 접혀 있으면 자동 펼침 + `settingsBusy`/`handoffSaving` 잠금 경유, 다른 문서 전환 시 `HandoffDrawer` 내부 `isDirty` 확인) |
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
3. **드로어 단일 활성 규칙, 비파괴 전환 및 와이드 `Escape` 경계**: 한 시점에 활성 보조 패널(`activeDrawer` 또는 `rightPanelTab`)은 `"files"`, `"handoff"`, `"sessions"`, `"settings"` 중 오직 하나만 활성화된다. `navigatePanel`은 `SettingsDrawer` `busy` 차단과 `HandoffDrawer` `saving` 중 차단을 강제하되, `HandoffDrawer` `isDirty` 상태의 우측 탭 전환·`◫` 접기·컴팩트 닫기는 비차단(초안 메모리 유지 + `•` 미저장 표시)으로 허용하고, `목록`/`+ 새 문서`/타 문서 열기 및 워크스페이스 전환·연결 해제(`guardHandoffBeforeWorkspaceChange`) 같은 파괴적 이탈 시에만 `requestLeave` 확인 바를 표시한다. 와이드 도킹 모드(`>= 1024px`)에서는 `Escape`가 모달·상단 팝오버·일시 오버레이(`HandoffDrawer.dismissTransientOverlays`)만 닫고 도킹 패널 자체를 닫거나 접지 않으며, 컴팩트 모드(`< 1024px`)에서는 `Escape`로 활성 오버레이 드로어를 닫는다.
