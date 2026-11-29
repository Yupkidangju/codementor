# CodeMentor 제6차 전체 감사 보고서 (Audit Report #6)

- **대상 프로젝트:** `CodeMentor` (`d:\go\CodeMentor`)
- **대상 버전:** `v0.6.0` (Git 기준 커밋 `94c955e` `v0.3.0` 이후 미커밋 전체 변경분: Audit #5 조치 + Phase 1 `v0.4.0` 웹 검색 5종 + Phase 2 `v0.5.0` `SKILL.md` + Phase 3 `v0.6.0` 원격 Git 패시브 그라운딩)
- **감사 일시:** `2026-11-29`
- **감사 모드:** 3-Pass 협력 감사 (읽기 전용 · 코드 및 기존 문서 무수정)
- **기준 문서:** `AI_AUDIT_DOC_STANDARD.md`, `AGENTS.md`, `spec.md` (`v0.6.0`), `designs.md` (`v0.6.0`), `DESIGN_DECISIONS.md`, `docs/handoff/v0.4-v0.6_roadmap_handoff.md`, `docs/audit/audit_report_5.md`, `docs/audit/remediation_5.md`
- **최종 판정:** **`HOLD`** (`Critical 1`, `Major 9`, `Minor 11`, `Cross-Pass Conflict 3`)

---

## 요약 지표 (Executive Summary)

| Pass | Critical | Major | Minor | 합계 | 핵심 요약 |
| :--- | :---: | :---: | :---: | :---: | :--- |
| **Pass 1 (Implementation Compliance)** | 0 | 1 | 3 | 4 | 운영/기준 문서(`audit_roadmap.md`, `BUILD_GUIDE.md`, `IMPLEMENTATION_SUMMARY.md`, `spec.md` §10.4·§10.7 등) 드리프트, 원격/스킬 메타·프롬프트 누락, SSH TOFU/Git 설정 UX 단절, `allowed-tools` 강제 vs 참고 명확화 필요 |
| **Pass 2 (Debug / Engineering Quality)** | 0 | 4 | 5 | 9 | `BatchMode=yes`로 인한 `SSH_ASKPASS` 런타임 불능, Git 전환·동기화 동시성 및 Windows 열린 핸들 `RemoveAll` 실패, `/skill` 단독 전송 시 백엔드 검증 실패, `SkillAuthorModal` 원문 탭 유실·타 스킬 덮어쓰기 등 |
| **Pass 3 (Security)** | 1 | 4 | 3 | 8 | `GIT_ASKPASS` 호스트 미검증·리다이렉트 PAT 유출(`Critical`), `ssh://` 퍼센트 디코딩 사용자명 주입, `ssh-keyscan` 인자 주입, `SyncRepo`/`SwitchRemoteBranch` 용량 상한 우회, `customGitPath` 미검증 실행 등 |
| **Cross-Pass Conflicts** | — | — | — | 3 | `BatchMode=yes` vs `SSH_ASKPASS`(`XPF-F003`), `SwitchRemoteBranch` 폴백 vs 용량 상한(`XPF-F004`), `OpenHandoffFolder` 원격 편의 vs ADR-003 로컬 지연 생성(`XPF-F005`) |
| **총계** | **1** | **9** | **11** | **21 (+3 XPF)** | **Audit #1~#5 회귀 0건 / 정적·단위·레이스 검증 전 항목 PASS / 단, v0.5~v0.6 신규 경계 결함 조치 후 재감사 필요** |

---

## 1. Audit Scope

### 1.1 감사 포함 범위
- **백엔드 Go 소스 전체 (`main.go`, `internal/...`)**:
  - 신규 패키지: `internal/search/` (5종 검색 어댑터·라우터·SSRF 가드), `internal/skills/` (YAML 파서·저장소·AI 초안 작성·Windows 리파스 차단), `internal/gitremote/` (URL 파서·3단 진단·`GIT_ASKPASS` Loopback IPC·보안 러너·Shallow Mirror·Windows 프로세스/리파스 제어)
  - 확장 패키지: `internal/secret/` (Vault v2 네임스페이스·`SecretRedactor`), `internal/session/` (경로·`SearchConfig`/`SkillsConfig`/`GitConfig`·세션 모델), `internal/workspace/` (`GroundingContext`·`OpenWithGrounding`·`scanner.go`·`filter.go`·`reader.go`), `internal/handoff/` (원격 `remote_handoffs/` 격리·검증기), `internal/advisor/` (6-슬롯 시스템 프롬프트·웹/스킬 도구 루프), `internal/llm/` (`http_client.go`, `catalog/anthropic_catalog.go`, `multimodal/office_extract.go`), `internal/app/` (8개 Wails 서비스·15개 이벤트·`bootstrap.go`)
- **프론트엔드 Svelte 5 / TypeScript 전체 (`frontend/src/...`, `frontend/bindings/...`, `frontend/scripts/test-markdown.mjs`)**:
  - `App.svelte`, `HeaderBar.svelte`, `WorkspaceStrip.svelte`, `ChatControlTelemetryBar.svelte`, `MessageFeed.svelte`, `MessageItem.svelte`, `Composer.svelte`, `FilesDrawer.svelte`, `HandoffDrawer.svelte`, `SessionsDrawer.svelte`, `SettingsDrawer.svelte`, `SkillAuthorModal.svelte`, `RemoteRepoModal.svelte`, `VisualZoomModal.svelte`
  - `lib/bridge.ts`, `lib/markdown.ts`, `lib/richRender.ts`, `lib/tokens.ts`, `styles/tokens.css`, 자동 생성 바인딩 8개 서비스(`72` 메서드)·`15`개 이벤트 일치성
- **문서·빌드·감사 이력 정합성**:
  - `spec.md`, `designs.md`, `DESIGN_DECISIONS.md`, `IMPLEMENTATION_SUMMARY.md`, `README.md`, `CHANGELOG.md`, `BUILD_GUIDE.md`, `audit_roadmap.md`, `docs/handoff/v0.4-v0.6_roadmap_handoff.md`, `docs/audit/audit_report_5.md`, `docs/audit/remediation_5.md`, `build/config.yml`, `build/windows/info.json`, `build.ps1`, `frontend/package.json`, `go.mod`, `.github/workflows/{ci,release}.yml`
- **Audit #1~#5 불변성 및 회귀 검증**:
  - Audit #1~#4 불변 산출물 `14`개 파일의 SHA-256 대조 및 Audit #5 조치 항목(`IMP-F009..F010`, `DBG-F009..F010`, `SEC-F006..F007`, `XPF-F002`) 회귀 여부 점검

### 1.2 읽기 전용 검증 명령 및 실행 결과

| 검증 항목 | 실행 명령 | 결과 | 비고 |
| :--- | :--- | :---: | :--- |
| Go 정적 분석 | `go vet ./...` | **PASS** | `exit 0`, 경고 0건 |
| Go 전체 단위/통합 테스트 | `go test -count=1 ./internal/...` | **PASS** | `13/13` 패키지 통과 (`advisor`, `app`, `gitremote`, `handoff`, `llm`, `llm/catalog`, `llm/multimodal`, `llm/providers`, `search`, `secret`, `session`, `skills`, `workspace`) |
| Go 레이스 디텍터 테스트 | `$env:PATH="C:\LocalDev\tools\mingw64\bin;$env:PATH"; $env:CGO_ENABLED="1"; go test -race -count=1 ./internal/...` | **PASS** | `13/13` 패키지 통과, Data Race 0건 |
| Svelte/TS 타입 검사 | `cd frontend && npm run check` | **PASS** | `svelte-check`: `0 errors and 0 warnings` |
| Markdown/DOMPurify 회귀 테스트 | `cd frontend && npm test` | **PASS** | `jsdom` + `DOMPurify` 활성 회귀 테스트 통과 (`23.42ms` / `39.33ms`) |
| Wails 바인딩·이벤트 정합성 점검 | PowerShell 정적 파싱 (`frontend/bindings/...`, `events.go`, `bridge.ts`) | **PASS** | 8개 서비스 · 72개 메서드 · 15개 이벤트 코드/바인딩 1:1 일치 |
| 보안 패턴 스캔 | PowerShell 정적 검색 (`{@html`, `innerHTML`, `?key=`, `StrictHostKeyChecking`, `exec.Command`, 하드코딩 모델명) | **PASS (기존 경계)** | 비테스트 코드 하드코딩 모델명 0건, `?key=` 0건, `StrictHostKeyChecking=no` 0건 |
| Audit #1~#4 불변 파일 해시 검증 | `Get-FileHash -Algorithm SHA256` (`14`개 파일) | **PASS** | `remediation_5.md §3.4` 기준 해시 `14/14` 일치 |
| 기존 빌드 산출물 확인 | `bin\CodeMentor.exe` 메타데이터·해시 조회 | **확인됨** | `22,853,632 B`, `ProductVersion/FileVersion 0.6.0`, SHA-256 `FC63B1F2...6A` (무수정 유지) |
| 로컬 OpenSSH 동작 확인 | `C:\Program Files\Git\usr\bin\ssh.exe -V` 및 `-o BatchMode=yes -G github.com` | **확인됨** | `OpenSSH_10.2p1`, `batchmode yes` 확인 |

---

## 2. Excluded Scope

다음 영역은 본 읽기 전용 감사 세션에서 의도적으로 제외하거나 제한적으로만 평가했다.
1. **라이브 외부 API 및 실원격 Git/SSH E2E 호출**: 실제 Gemini/Anthropic/OpenAI API 키, Exa/Tavily/Brave/Serper/Firecrawl 크레딧, 실제 GitHub/GitLab Private 레포 및 실 `ssh.exe`/`git.exe` 네트워크 연결 테스트는 자격증명 및 외부 네트워크 의존으로 제외(모의 서버·단위 테스트 및 공식 사양 대조로 검증).
2. **실행 중인 WebView2 GUI 시각 레이아웃 검사**: `420 × 680 px` / `360 × 540 px` 실제 렌더링 픽셀·스크롤바·키보드 포커스 이동은 비대화형 읽기 전용 세션 특성상 미실행(CSS/Svelte 마크업 정적 분석으로 대체).
3. **생성 산출물 및 외부 의존성 내부**: `node_modules/`, `frontend/dist/`, `.git/` 내부, 외부 서드파티 패키지 소스 자체.
4. **재빌드 명령(`.\build.ps1`, `npm run build`, `wails3 generate bindings`)**: 감사 세션의 무수정 원칙에 따라 워크스페이스 파일·바이너리를 덮어쓰는 빌드 명령은 실행하지 않음.
5. **Windows 비관리자 파일 심볼릭 링크 생성 테스트**: Windows 일반 권한 환경에서는 디렉터리 정션(`mklink /J`) 회귀 테스트만 실행되며, 파일 심볼릭 링크 생성 테스트는 권한 제약으로 환경별 스킵될 수 있음.

---

## 3. Pass 1: Implementation Compliance Findings

### `IMP-F011` — `v0.4.0`~`v0.6.0` 확장 대비 핵심 운영·설계·기준 문서 동기화 누락 및 `spec.md` 절 배치 오류
- **Pass:** `Pass 1 (Implementation Compliance)`
- **Pattern:** `IMP-004` (Stale Documentation / Contract Drift)
- **Area:** `audit_roadmap.md`, `BUILD_GUIDE.md`, `IMPLEMENTATION_SUMMARY.md`, `DESIGN_DECISIONS.md`, `spec.md`, `CHANGELOG.md`
- **Severity:** `Major`
- **Status:** `Open`
- **Summary:** 코드베이스가 `v0.6.0` (`8`개 Wails 서비스, `72`개 메서드, `15`개 이벤트)으로 확장되었으나 복수의 거버넌스·운영 문서가 `v0.3.0`/`v0.5.0`에 머물러 있고, `spec.md` §10.4 본문이 §10.7 하단으로 밀려 잘못 배치되었으며 `CHANGELOG.md`에 존재하지 않는 메서드명이 기록되어 있다.
- **Evidence:**
  - `audit_roadmap.md:5,44-50,151`: 버전 `0.3.0`, `5개 Wails 서비스 / 10개 이벤트 / 41개 메서드`로 고정(v0.4~v0.6 페이즈·위험 목록 미반영).
  - `BUILD_GUIDE.md:3,56-85,112-125,180-200`: 버전 `0.3.0`, 5개 서비스·6개 이벤트 구성 예시 유지, `%LOCALAPPDATA%\CodeMentor\{skills,repos,remote_handoffs,known_hosts}` 및 `git`/`gh`/`glab`/`ssh-keyscan` 런타임 의존성 누락.
  - `IMPLEMENTATION_SUMMARY.md:10-16,133-171,210`: `main.go` 5개 서비스·`bridge.ts` 10개 이벤트로 기재, `internal/{search,skills,gitremote}` 및 `RemoteRepoModal`/`SkillAuthorModal` 누락, §8에 폐기된 `wails.yaml` 참조 잔존.
  - `DESIGN_DECISIONS.md:3`: 문서 헤더 버전이 `0.5.0`으로 남아 있음(본문에는 `v0.6.0` `ADR-015` 수록).
  - `spec.md:409-418`: `### 10.4`의 `Prefix Pinning & 단일 예산·유효성 게이트`, Gemini/Anthropic/OpenAI 캐싱, `4. 오프라인 리치 Markdown·수식·Mermaid·차트 렌더링` 항목이 `### 10.7 GitHub / GitLab 원격 레포 패시브 그라운딩` 말미에 잘못 배치됨. 또한 `spec.md:119-125`(§7 서비스 목록에 `GitService` 누락), `spec.md:140-212`(§8 트리에 `internal/gitremote/`, `git_service.go`, `RemoteRepoModal.svelte` 누락), `spec.md:1165-1200`(§15 로드맵 v0.2 기준 잔존).
  - `CHANGELOG.md:31`: `SkillService` 메서드를 `ToggleSkill`, `ImportSkill`, `OpenSkillsFolder`로 오기(실제 코드 및 `spec.md` §11.3: `SetSkillEnabled`, `ImportSkillFromDialog`, `OpenSkillFolder`).
- **Expected:** `AGENTS.md` §6.5 및 `v0.4-v0.6_roadmap_handoff.md` §8.3에 따라 `spec.md`, `DESIGN_DECISIONS.md`, `IMPLEMENTATION_SUMMARY.md`, `BUILD_GUIDE.md`, `audit_roadmap.md`, `CHANGELOG.md`가 현재 `v0.6.0` 구현(`8` 서비스 / `72` 메서드 / `15` 이벤트)과 1:1로 일치해야 한다.
- **Actual:** 기준 문서 간 버전·서비스 수·절 구조·메서드명이 불일치해 후속 코더 및 재감사 기준선이 흔들린다.
- **Impact:** Document-First 워크플로우(`AGENTS.md` §4)의 기준 문서 신뢰도가 저하되며, 잘못된 메서드명/구버전 구성 안내로 유지보수 오류를 유발한다.
- **Suggested Fix:**
  1. `spec.md:409-418`을 `### 10.4` 하단으로 원복하고 §7(`GitService`), §8(신규 디렉터리·컴포넌트), §15(`v0.4.0`~`v0.6.0` 이력)를 동기화한다.
  2. `DESIGN_DECISIONS.md` 헤더를 `0.6.0`으로 맞추고, `CHANGELOG.md:31` 메서드명을 실제 시그니처(`SetSkillEnabled`, `ImportSkillFromDialog`, `OpenSkillFolder`)로 교정한다.
  3. `audit_roadmap.md`, `BUILD_GUIDE.md`, `IMPLEMENTATION_SUMMARY.md`를 `v0.6.0` 아키텍처(`8` 서비스 / `72` 메서드 / `15` 이벤트, 신규 경로 및 Git CLI 런타임 요구사항)로 갱신한다.
- **Re-audit Method:** 각 문서의 버전·서비스/메서드/이벤트 수·경로 트리를 `frontend/bindings/codementor/internal/app/*service.ts` 및 `internal/app/events.go`와 대조하고 `spec.md` §10.4~10.7 섹션 구조를 육안 확인한다.
- **Owner:** Coder / Docs Maintainer
- **Notes:** 감사 세션 원칙상 본 감사에서는 문서를 직접 수정하지 않았다.

---

### `IMP-F012` — Layer 1 시스템 프롬프트 도구 예산·원격 Hand-off 안내 누락 및 원격 워크스페이스 메타데이터 불일치
- **Pass:** `Pass 1 (Implementation Compliance)`
- **Pattern:** `IMP-002` (Partial Feature Implementation)
- **Area:** `internal/advisor/modes.go`, `internal/workspace/scanner.go`, `internal/app/handoff_service.go`
- **Severity:** `Minor`
- **Status:** `Open`
- **Summary:** (1) Layer 1 프롬프트가 스킬 활성(`10/64KiB`) 및 웹+스킬 동시 활성(`12/80KiB`) 예산과 원격 Hand-off 격리 저장소(`remote_handoffs/`)를 설명하지 않으며, (2) 원격 워크스페이스에서 `WorkspaceSummary.HandoffCount`가 항상 `0`으로 반환되고, (3) `DraftHandoffFromSession`이 원격 레포명 대신 16자리 캐시 해시를 문서 제목/메타에 삽입한다.
- **Evidence:**
  - `internal/advisor/modes.go:258,264,271,273`: 도구 한도 안내가 기본(`8회/48KiB`)과 웹(`10회/64KiB`)만 기술하며 스킬·웹+스킬 동시 활성 한도(`loop.go:196-205`의 `10회/64KiB`, `12회/80KiB`)가 누락됨. 또한 모든 워크스페이스를 로컬 `<workspace>/_codementor_handoff/`로만 안내함.
  - `internal/workspace/scanner.go:152`: 원격 워크스페이스 스캔 시 `handoffCount = 0`으로 하드코딩됨(실제 `remote_handoffs/<wsHash>/` 문서 수를 반영하지 않음).
  - `internal/app/handoff_service.go:196`: `wsName := filepath.Base(ws.RootPath())`로 이름을 추출해 원격 미러 마운트 시 `repos/<16자리 해시>`의 해시 문자열(예: `a1b2c3d4e5f60718`)이 `title` 및 Frontmatter `workspace`에 들어감.
- **Expected:** 시스템 프롬프트가 실제 런타임 도구 예산·원격 Hand-off 저장 경로를 정확히 안내하고, 원격 워크스페이스의 `HandoffCount` 및 `DraftHandoffFromSession` 이름이 실제 원격 저장소 슬러그(`org/repo`)와 문서 수를 반영해야 한다.
- **Actual:** 모델이 원격 레포의 Hand-off 경로를 오인할 수 있고, `WorkspaceSummary.HandoffCount`와 세션 Hand-off 초안 제목이 원격 레포 정보를 정확히 표현하지 못한다.
- **Impact:** 원격 레포 리뷰 시 사용자 경험 및 모델 안내 정확도가 저하된다.
- **Suggested Fix:**
  1. `modes.go:271`에 스킬(`10회/64KiB`) 및 웹+스킬(`12회/80KiB`) 상한을 보완하고, 원격 레포 시 앱 전용 `remote_handoffs/` 격리 저장됨을 Layer 1 안내에 중립적으로 명시(Prefix 불변성 유지).
  2. `scanner.go:146-153`에서 `w.remoteHandoffDir`이 설정된 경우 `remote_handoffs/<wsHash>` 내 `.md` 개수를 안전하게 집계하거나 `mountRemoteMirror`에서 `HandoffCount`를 동기화한다.
  3. `handoff_service.go:196`에서 `ws.IsRemote()`이면 `ws.Summary().Grounding.RemoteRepoSlug`(비어 있으면 `TargetPath`)를 `wsName`으로 사용한다.
- **Re-audit Method:** 원격 워크스페이스에서 Hand-off 생성 후 `WorkspaceSummary.HandoffCount == 1` 및 `DraftHandoffFromSession` 결과에 `RemoteRepoSlug`가 포함되는지 단위 테스트로 검증한다.
- **Owner:** Backend Coder
- **Notes:** `HeaderBar.svelte`의 `Doc` 배지는 `handoffDocs.length`를 별도 참조해 화면 표시는 유지되나 `WorkspaceSummary` 계약 자체는 불일치한다.

---

### `IMP-F013` — 최근 원격 SSH 레포 재연결 시 빈 모달 노출 및 `Settings > Git` 탭의 미저장 설정/SSH TOFU 처리 단절
- **Pass:** `Pass 1 (Implementation Compliance)`
- **Pattern:** `IMP-005` (Broken UX Flow)
- **Area:** `frontend/src/App.svelte`, `frontend/src/components/RemoteRepoModal.svelte`, `frontend/src/components/SettingsDrawer.svelte`, `internal/gitremote/mirror.go`
- **Severity:** `Minor`
- **Status:** `Open`
- **Summary:** (1) `MessageFeed` 최근 원격 SSH 저장소 클릭 시 미신뢰 호스트(`ERR_SSH_HOST_KEY_UNKNOWN|...`)가 반환되면 `RemoteRepoModal`이 URL·브랜치·TOFU 프롬프트 없이 빈 상태로 열리며, (2) `SettingsDrawer` `Git` 탭의 `[연결 테스트]`는 미신뢰 SSH 호스트의 원시 JSON 오류 문자열을 그대로 출력하고 TOFU 승인 수단을 제공하지 않으며, (3) 호스트 카드의 `authMode`/`sshKeyPath` 변경 또는 새 호스트 추가 후 `[Git 설정 저장]`을 누르기 전에 `[PAT 저장]`/`[연결 테스트]`를 실행하면 미저장 상태가 반영되지 않는다.
- **Evidence:**
  - `frontend/src/App.svelte:754-756`: `if (msg.includes('ERR_SSH_HOST_KEY_UNKNOWN|')) { remoteModalOpen = true; }` — `url`, `branch`, 파싱된 `SSHHostKeyPrompt`를 `RemoteRepoModal`에 전달하지 않음.
  - `frontend/src/components/RemoteRepoModal.svelte:40-53`: 모달이 열릴 때 `urlInput`, `branchInput`, `sshPrompt`를 모두 빈 값으로 초기화함.
  - `internal/gitremote/mirror.go:97-106`, `frontend/src/components/SettingsDrawer.svelte:859-882,1759-1763`: `TestHostConnection`이 `ERR_SSH_HOST_KEY_UNKNOWN|{...}`를 `TestResult.Message`로 반환하며 UI가 이를 원문 출력.
  - `frontend/src/components/SettingsDrawer.svelte:741-806,1619-1757`: `[Git 설정 저장]` 버튼이 호스트 카드 목록 상단 별도 카드에만 있어 호스트 추가 직후 `[PAT 저장]` 시 `DiagnoseGitEnv()`가 미저장 호스트를 누락해 계속 `"미등록"`으로 표시되고, `authMode`/`sshKeyPath` 수정 후 `[연결 테스트]`는 백엔드의 구 설정으로 실행됨.
- **Expected:** 최근 원격 SSH 레포에서 TOFU가 필요하면 해당 URL·브랜치·핑거프린트 확인 카드가 즉시 표시되어야 하며, `Settings > Git` 탭에서도 미저장 변경 경고/자동 저장 및 SSH TOFU 안내가 자연스럽게 동작해야 한다.
- **Actual:** 사용자가 URL을 다시 수동 입력하거나 원시 JSON 에러를 보고 설정 저장 누락을 인지하지 못한 채 실패를 겪는다.
- **Impact:** SSH 원격 레포 및 사내 Self-hosted GitLab 설정 UX 완성도가 저하된다.
- **Suggested Fix:**
  1. `RemoteRepoModal`에 선택적 `initialUrl`, `initialBranch`, `initialSshPrompt` props를 추가해 `openRecentRemote`의 TOFU 오류를 즉시 확인 화면으로 연결한다.
  2. `SettingsDrawer` `Git` 탭에서 `ERR_SSH_HOST_KEY_UNKNOWN|...`를 파싱해 핑거프린트 확인 + `[신뢰 후 재테스트]` 버튼을 제공하거나 안내 배너를 렌더링한다.
  3. 호스트 설정 변경 시 dirty 표시 및 `[연결 테스트]`/`[PAT 저장]` 전 저장 안내(또는 선행 `SaveGitConfig`)를 적용한다.
- **Re-audit Method:** 미신뢰 SSH 호스트로 `openRecentRemote` 및 `TestGitHostConnection` 흐름을 재현하고 `npm run check` 통과를 확인한다.
- **Owner:** Frontend Coder
- **Notes:** None.

---

### `IMP-F014` — `SKILL.md` `allowed-tools` 교집합 축소의 런타임 강제 여부 명세-구현 모호성
- **Pass:** `Pass 1 (Implementation Compliance)`
- **Pattern:** `IMP-001` (Spec vs Implementation Ambiguity)
- **Area:** `internal/advisor/loop.go`, `spec.md`, `docs/handoff/v0.4-v0.6_roadmap_handoff.md`
- **Severity:** `Minor`
- **Status:** `Needs Spec Clarification`
- **Summary:** `read_skill` 실행 시 `skills.IntersectAllowedTools`로 교집합을 계산해 도구 응답 텍스트(`[Allowed Read-Only Tools (narrowed intersection): ...]`)로만 주입하며, 후속 에이전트 루프의 `activeTools` 스키마나 도구 실행 디스패처에서 미포함 Read-Only 도구(`web_search`, `web_extract` 등) 호출을 실제로 차단하지 않는다.
- **Evidence:**
  - `internal/advisor/loop.go:829-832`: 교집합 결과를 `strings.Builder` 텍스트에 기록할 뿐, `req.Tools`나 도구 실행 허용 집합을 변경하지 않음.
  - `spec.md:363`: "`allowed-tools`는 현재 턴 허용 Read-Only 도구의 교집합(축소)으로만 적용하며 권한 승격(`create_handoff_doc`, 쉘 실행 등)을 원천 차단" (런타임 강제 뉘앙스).
  - `docs/handoff/v0.4-v0.6_roadmap_handoff.md:345`: "현재 턴 허용 도구의 교집합(축소)으로만 **참고 적용**; `create_handoff_doc` 등 보안 게이트(`SEC-F001`)는 절대 승격 불가" (참고 안내 뉘앙스).
- **Expected:** `allowed-tools`가 프롬프트 참고 힌트인지, 아니면 스킬 로드 후 턴 잔여 스텝에서 Read-Only 도구 호출까지 런타임 차단하는 하드 필터인지 `spec.md`와 코드 동작이 명확히 일치해야 한다.
- **Actual:** 보안 승격(`create_handoff_doc`, 쉘 실행)은 정상적으로 원천 차단되어 있으나, Read-Only 도구 축소는 LLM의 자발적 준수에만 의존한다.
- **Impact:** 보안 경계 돌파는 아니나, "특정 스킬 활성화 시 웹 검색 금지" 같은 축소 정책을 하드 보장으로 기대하는 사용자와 기대치가 어긋날 수 있다.
- **Suggested Fix:** 제품 정책을 확정한다. (안 A) 참고 적용이 의도라면 `spec.md:363`에 "권한 승격 원천 차단 + 축소 목록은 모델 참고 가이드로 전달"을 명시한다. (안 B) 런타임 축소 강제가 의도라면 `read_skill` 로드된 스킬이 단일 명시 스킬일 때 `executeTool`에서 교집합 외 도구 호출을 거부하도록 구현하고 테스트를 추가한다.
- **Re-audit Method:** 결정된 정책에 맞춰 `spec.md` 문구 또는 `internal/advisor/advisor_test.go` 회귀 테스트를 대조 검증한다.
- **Owner:** Spec Owner / Backend Coder
- **Notes:** §9 Needs Spec Clarification에 병기함.

---

## 4. Pass 2: Debug / Engineering Quality Findings

### `DBG-F011` — OpenSSH `-o BatchMode=yes`로 인한 `SSH_ASKPASS` 패스프레이즈 기능 런타임 불능 및 프롬프트 오판·미지정 키 전달·`ssh-keyscan` 경로 누락
- **Pass:** `Pass 2 (Debug / Engineering Quality)`
- **Pattern:** `DBG-001` (Runtime Feature Failure) + `TEST-001` (Mock-Only Blind Spot)
- **Area:** `internal/gitremote/runner.go`, `internal/gitremote/askpass.go`, `internal/gitremote/mirror.go`
- **Severity:** `Major`
- **Status:** `Open`
- **Summary:** `buildBaseSecurityArgsAndEnv`가 `GIT_SSH_COMMAND`에 `-o BatchMode=yes`를 무조건 삽입해 OpenSSH가 패스프레이즈 프롬프트 및 `SSH_ASKPASS` 호출을 전면 비활성화하므로, `SetSSHKeyPassphrase`로 암호화된 SSH 개인키를 사용하는 기능이 런타임에서 동작하지 않는다. 더불어 동일 경로에 3건의 연관 결함이 존재한다.
- **Evidence:**
  - `internal/gitremote/runner.go:35`: `sshCmdParts`에 무조건 `"-o BatchMode=yes"` 포함. 반면 `runner.go:198-205`는 `SSH_ASKPASS=<exe>`, `SSH_ASKPASS_REQUIRE=force`를 주입한다. OpenSSH `ssh_config(5)` 사양 및 로컬 `OpenSSH_10.2p1` 기준 `BatchMode=yes`는 모든 패스프레이즈/암호 질의를 비활성화하여 `SSH_ASKPASS`보다 우선해 즉시 인증 실패를 유발한다.
  - `internal/gitremote/askpass.go:93-100`: `if strings.Contains(promptLower, "username")` 조건이 `SSH_ASKPASS` 프롬프트(`Enter passphrase for key 'C:\Users\my_username\.ssh\id_ed25519':`)의 파일 경로에 `"username"` 부분 문자열이 포함될 경우 패스프레이즈 대신 `"oauth2"`를 반환해 복호화에 실패한다.
  - `internal/gitremote/mirror.go:129,214,346,472` 및 `runner.go:39-41`: `buildBaseSecurityArgsAndEnv`가 `prepareHostBoundAuth` 이전에 호출되어 `hostCfg.SSHKeyPath`를 무조건 `-i <key> -o IdentitiesOnly=yes`로 삽입하므로 `authMode == "anonymous"` 또는 `"cli"` 설정 시에도 지정 SSH 키가 사용된다.
  - `internal/gitremote/runner.go:299-302,339-342`: `ScanSSHHostKey`/`ConfirmSSHHostKey`가 `m.lookPath("ssh-keyscan")`만 시도하고 `resolveSSHExe`(`runner.go:234-240`)처럼 Git for Windows의 `<gitDir>/../usr/bin/ssh-keyscan.exe` 폴백 탐색을 하지 않는다.
  - `internal/gitremote/gitremote_test.go`: 모든 테스트가 `mockRunner`만 사용해 실제 `ssh.exe`와의 상호작용 결함을 검출하지 못함.
- **Expected:** (1) 패스프레이즈가 등록된 `ssh_key` 모드에서는 `SSH_ASKPASS`가 실제 OpenSSH에서 정상 호출되어야 하며, (2) SSH 패스프레이즈 모드는 키 경로 문자열에 무관하게 패스프레이즈만 반환해야 하고, (3) `-i <sshKeyPath>`는 실제 `effectiveAuth == "ssh_key"`일 때만 주입되어야 하며, (4) `ssh-keyscan.exe`도 Git for Windows 번들 경로를 폴백 탐색해야 한다.
- **Actual:** 패스프레이즈 보호 SSH 키가 있는 사용자는 `SetSSHKeyPassphrase`를 설정해도 항상 인증에 실패하며, Windows OpenSSH 미설치 + Git for Windows만 설치된 환경에서는 SSH TOFU 스캔이 실패할 수 있다.
- **Impact:** v0.6.0의 3단 Git 인증 중 `ssh_key + passphrase` 핵심 경로가 런타임 불능 상태다.
- **Suggested Fix:**
  1. `prepareHostBoundAuth`를 `buildBaseSecurityArgsAndEnv`보다 먼저 실행하거나 결과를 주입하도록 순서를 재구성하여, `effectiveAuth == "ssh_key"`일 때만 `-i <sshKeyPath> -o IdentitiesOnly=yes`를 추가한다.
  2. `effectiveAuth == "ssh_key"`이면서 `hasPassphrase == true`일 때만 `-o BatchMode=no -o PasswordAuthentication=no -o KbdInteractiveAuthentication=no -o NumberOfPasswordPrompts=0` + `-o StrictHostKeyChecking=yes` + `SSH_ASKPASS_REQUIRE=force`를 설정한다(그 외 모든 경우 `BatchMode=yes` 유지).
  3. `AskPassServer`에 `mode` (`"git_pat"` vs `"ssh_passphrase"`)를 명시해 `ssh_passphrase` 모드에서는 `"username"` 부분 문자열 분기를 절대 타지 않게 한다.
  4. `resolveSSHKeyscanExe(cfg.CustomGitPath)` 헬퍼를 추가해 `<gitDir>/../usr/bin/ssh-keyscan.exe`를 폴백 탐색한다.
- **Re-audit Method:** `runner.go`·`askpass.go` 단위 테스트(패스프레이즈 유/무별 `GIT_SSH_COMMAND` 플래그, `C:\Users\username\.ssh\id_ed25519` 프롬프트, `anonymous` 모드 `-i` 미포함, `ssh-keyscan` 폴백) 및 가능 시 임시 암호화 키 대상 로컬 `ssh.exe` 통합 검증을 수행한다.
- **Owner:** Backend Coder
- **Notes:** `XPF-F003`과 연계됨.

---

### `DBG-F012` — 워크스페이스/Git 변경 작업과 채팅 실행 간 동시성 경합 및 Windows 열린 `os.Root` 핸들 `os.RemoveAll` 실패
- **Pass:** `Pass 2 (Debug / Engineering Quality)`
- **Pattern:** `DBG-004` (Race Condition) + `DBG-005` (Windows Handle Lock)
- **Area:** `internal/app/git_service.go`, `internal/app/chat_service.go`, `internal/app/bootstrap.go`, `internal/gitremote/mirror.go`
- **Severity:** `Major`
- **Status:** `Open`
- **Summary:** (1) `OpenRemoteRepo`/`SyncCurrentRemoteRepo`/`SwitchRemoteBranch`/`DeleteCachedRepo`와 `SendMessage` 사이에 상호 배제 락(또는 transition guard)이 없어, `hasActiveRuns()` 통과 후 최대 120초 소요되는 `git clone`/`git fetch + reset --hard` 실행 도중 새 대화가 시작되면 사용 중인 `os.Root` 작업 트리가 덮어써지거나 닫힌다. (2) 브랜치를 생략한 채 현재 마운트된 원격 레포를 다시 열면(`OpenRemoteRepo(url, "")`), `CloneOrOpen`이 캐시 재사용을 건너뛰고 `os.RemoveAll(finalDir)`를 호출하지만 Windows에서는 `Runtime.ws`가 `finalDir`에 `os.OpenRoot` 핸들을 열고 있어 디렉터리 삭제/교체가 실패한다.
- **Evidence:**
  - `internal/app/git_service.go:96-117,129-155,183-214,224-231`: `hasActiveRuns()` 검사 직후 락 없이 장시간 `CloneOrOpen`/`SyncRepo`를 실행하며, 같은 시점에 `chat_service.go:397-490`의 `SendMessage`는 실행 차단 없이 `rt.currentWorkspace()`로 대화를 시작할 수 있음.
  - `internal/gitremote/mirror.go:194-200`: `if parsed.Branch != ""`일 때만 기존 캐시 재사용.
  - `internal/gitremote/mirror.go:284-294`: 브랜치 생략 시 `.tmp-*` 클론 후 동일 `repoKey`의 `finalDir`에 `os.RemoveAll(finalDir)` → `os.Rename(tmpDir, finalDir)` 수행. 이 시점에 `Runtime.ws`는 `finalDir`에 대한 `os.Root` 핸들을 아직 닫지 않은 상태이며, Windows NTFS에서는 열린 디렉터리 핸들이 존재하는 폴더의 `RemoveAll`/`Rename`이 `ERROR_SHARING_VIOLATION`/`ERROR_ACCESS_DENIED`로 실패한다.
  - `internal/gitremote/mirror.go:375-383`: `SyncRepo`도 마운트된 `cacheDir` 위에서 `git reset --hard`를 인플레이스 실행함.
- **Expected:** 원격 저장소 열기·동기화·브랜치 전환·캐시 삭제 진행 중에는 `SendMessage` 및 중복 Git 변경 호출이 직렬화/차단되어야 하며, 동일 `repoKey` 교체 전 기존 `Workspace`(`os.Root`) 핸들을 안전하게 해제(또는 세대별 버전 캐시 디렉터리 교체 후 구 핸들 닫기)해 Windows에서도 오류 없이 동작해야 한다.
- **Actual:** 사용자가 `↻ 동기화` 도중 질문을 보내면 읽기/쓰기 경합이 발생하고, 열린 원격 레포의 기본 브랜치 URL을 다시 열면 Windows 파일 잠금 오류로 실패한다.
- **Impact:** Windows 실사용 환경에서 원격 레포 재열기 실패 및 동기화 중 대화의 파일 일관성 훼손/오류를 유발한다.
- **Suggested Fix:**
  1. `Runtime`에 `wsTransition atomic.Bool` 또는 전용 작업 게이트 뮤텍스(`beginWorkspaceTransition()`/`endWorkspaceTransition()`)를 도입해 `OpenWorkspace`/`CloseWorkspace`/`OpenRemoteRepo`/`SyncCurrentRemoteRepo`/`SwitchRemoteBranch`/`DeleteCachedRepo` 진행 중 `SendMessage`와 중복 전환 호출을 명확한 오류로 차단한다.
  2. 동일 `repoKey` 캐시 교체 시 `CloneOrOpen` 결과 적용 전에 기존 마운트된 `Workspace`가 동일 `finalDir`을 가리키면 먼저 `Close()` 후 교체하거나(실패 시 재오픈), 세대별 캐시 디렉터리 전략을 사용한다.
- **Re-audit Method:** (1) 실제 Windows 환경(`t.TempDir()` + 실 `os.OpenRoot`)에서 이미 마운트된 원격 레포에 `OpenRemoteRepo(cleanURL, "")` 재호출 회귀 테스트 작성·통과, (2) `SyncCurrentRemoteRepo` 진행 중 `SendMessage` 동시 호출이 안전하게 차단되는지 `-race` 테스트로 검증한다.
- **Owner:** Backend Coder
- **Notes:** None.

---

### `DBG-F013` — `Composer`가 `/skill` 칩만 선택된 빈 프롬프트 전송을 허용해 백엔드 검증 실패 및 오류 상태 유발
- **Pass:** `Pass 2 (Debug / Engineering Quality)`
- **Pattern:** `DBG-003` (Frontend/Backend Validation Mismatch)
- **Area:** `frontend/src/components/Composer.svelte`, `frontend/src/App.svelte`, `internal/app/chat_service.go`
- **Severity:** `Major`
- **Status:** `Open`
- **Summary:** `Composer.svelte`가 `selectedSkills.length > 0`이면 텍스트와 첨부가 비어 있어도 전송 버튼(`canSend`)을 활성화하지만, `App.svelte`는 백엔드에 `prompt: ""`를 전송하고 `ChatService.SendMessage`는 이를 즉시 오류로 거부한다.
- **Evidence:**
  - `frontend/src/components/Composer.svelte:110-117`: `canSend` 조건에 `(prompt.trim() !== '' || attachedPaths.length > 0 || selectedSkills.length > 0)` 포함.
  - `frontend/src/App.svelte:1182-1224`: `displayPrompt = rawPrompt || ... || skillNames.map(s => '/'+s).join(' ')`로 낙관적 메시지를 UI에 추가한 뒤 `SendMessage({ prompt: rawPrompt, explicitSkills: skillNames, ... })` 호출.
  - `internal/app/chat_service.go:404-406`: `if strings.TrimSpace(req.Prompt) == "" && len(req.AttachPaths) == 0 { return SendMessageAck{}, errors.New("질문 또는 첨부 파일을 입력하세요") }`.
- **Expected:** 프론트엔드와 백엔드의 전송 가능 조건이 일치해야 한다(`/skill`만 선택해 전송을 허용할 경우 백엔드도 `len(req.ExplicitSkills) > 0`을 허용하거나, 프론트엔드 `canSend`가 질문/첨부 입력을 요구해야 함).
- **Actual:** 사용자가 `/go-security-review` 칩만 고르고 `Enter`를 누르면 채팅창에 사용자 메시지가 표시됐다가 즉시 `RunStateError` 오류 배너가 뜬다.
- **Impact:** v0.5.0 핵심 단축 UX(`/스킬명`)의 첫 시도에서 실패 경험을 유발한다.
- **Suggested Fix:** (권장) `chat_service.go:404`에서 `len(req.ExplicitSkills) == 0`을 조건에 포함해 스킬만 지정한 전송도 기본 요청(예: `"[선택한 스킬 지침을 적용해 현재 워크스페이스를 분석해 주세요]"`)으로 실행하거나, 반대로 질문 입력을 필수화하려면 `Composer.svelte:116`에서 `|| selectedSkills.length > 0`을 제거한다.
- **Re-audit Method:** `ExplicitSkills`만 채우고 `Prompt == ""`인 `SendMessage` 단위 테스트(또는 `Composer.svelte` 조건 검증) 및 `npm run check`로 확인한다.
- **Owner:** Full-stack Coder
- **Notes:** None.

---

### `DBG-F014` — `SkillAuthorModal` 원문 탭 편집 유실 및 기존 스킬 편집 시 타 스킬 무경고 덮어쓰기
- **Pass:** `Pass 2 (Debug / Engineering Quality)`
- **Pattern:** `DBG-002` (Data Loss & Unintended Overwrite)
- **Area:** `frontend/src/components/SkillAuthorModal.svelte`, `frontend/src/components/SettingsDrawer.svelte`
- **Severity:** `Major`
- **Status:** `Open`
- **Summary:** (1) `SKILL.md 원문(raw)` 탭에서 내용을 수정한 뒤 `구조 편집(form)` 탭으로 돌아오면 원문이 폼 필드에 역파싱되지 않아 수정본이 조용히 유실된다. (2) 기존 스킬 편집 모드(`editingExisting == true`)에서 `handleSave`가 `forceOverwrite = true`를 기본값으로 넘기는데, 사용자가 `raw` 탭에서 YAML frontmatter의 `name:`을 다른 기존 스킬 이름으로 바꾸고 저장하면 충돌 확인 없이 전혀 다른 기존 스킬을 덮어쓴다. (3) 신규 스킬 충돌 프롬프트에서 `[저장]`(비활성)으로 시도했더라도 선택지가 `[기존 스킬 덮어쓰기 후 켜기]`(`enableAfterSave=true`) 하나뿐이다.
- **Evidence:**
  - `frontend/src/components/SkillAuthorModal.svelte:323-345`: `form -> raw` 전환 시에는 `rawMarkdownInput = buildLocalRawMarkdown()`을 실행하나, `raw -> form` 전환 시에는 `viewMode = 'form'`만 설정해 `rawMarkdownInput` 변경 사항을 버림.
  - `frontend/src/components/SkillAuthorModal.svelte:237,244,358`: `form` 탭에서는 `nameInput`을 `disabled={editingExisting}`으로 잠갔으나 `raw` 탭에서는 frontmatter의 `name:`을 자유롭게 수정 가능하며, `handleSave(enableAfterSave, forceOverwrite = editingExisting)`가 `true`를 전달해 `SaveSkillDraft`의 `O_EXCL` 충돌 보호를 우회함.
  - `frontend/src/components/SkillAuthorModal.svelte:312-319`: 충돌 시 `handleSave(true, true)`만 제공.
  - `frontend/src/components/SettingsDrawer.svelte:642,652`: `editSkill` 내부 `const cleanRes: Record<string, string> = {};`가 비어 있는 죽은 변수로 남아 있음(기존 리소스 보존 자체는 `SaveDraft`가 기존 파일을 삭제하지 않아 유지되나 모달에서는 편집/확인 불가).
- **Expected:** `raw <-> form` 전환 시 편집 내용이 보존되거나 원문 변경 유실 경고가 제공되어야 하고, `editingExisting` 모드에서는 원래 편집 대상 스킬명과 일치할 때만 `overwrite=true`를 허용(이름 변경 시 `overwrite=false`로 충돌 검사)해야 한다.
- **Actual:** 탭 전환 한 번으로 사용자가 작성한 `SKILL.md` 원문 수정본이 날아가고, `raw` 탭에서 다른 스킬이 경고 없이 덮어써질 수 있다.
- **Impact:** 사용자 작성 스킬 데이터 손실 및 의도치 않은 타 스킬 덮어쓰기.
- **Suggested Fix:**
  1. `SkillAuthorModal`에 `initialSkillName`을 기록하고, 저장 시 대상 `name`이 `initialSkillName`과 동일할 때만 `forceOverwrite = editingExisting`을 허용한다(백엔드 `SaveSkillDraft` 또는 `SkillAuthorModal`에서 `raw` 탭의 `name:` 불일치 시 `overwrite=false` 강제).
  2. `raw -> form` 전환 시 frontmatter + body를 경량 파싱해 폼 상태에 반영(파싱 실패 시 오류 배너 표시 후 `raw` 탭 유지).
  3. 충돌 프롬프트가 직전에 클릭한 의도(`pendingEnableAfterSave`)를 기억해 `[덮어쓰기]` 또는 `[덮어쓰기 후 켜기]`를 정확히 수행하고, `SettingsDrawer.svelte:642` 죽은 변수를 정리한다.
- **Re-audit Method:** `raw` 편집 → `form` 전환 보존 확인, `editingExisting` 상태에서 `raw` frontmatter `name:` 변경 시 `ERR_SKILL_EXISTS` 충돌 보호 발동 여부를 확인한다.
- **Owner:** Frontend Coder
- **Notes:** None.

---

### `DBG-F015` — `skills.Store.SaveDraft`의 중첩 리소스 경로 실패 및 `ImportFromPath`의 하위 디렉터리/오류 누락
- **Pass:** `Pass 2 (Debug / Engineering Quality)`
- **Pattern:** `DBG-002` (Incomplete Tree Support / Ignored Write Error)
- **Area:** `internal/skills/store.go`
- **Severity:** `Minor`
- **Status:** `Open`
- **Summary:** `NormalizeResourceRelPath`는 `references/sub/guide.md` 같은 다단계 하위 경로를 유효한 리소스로 허용하지만, `SaveDraft`는 최상위 카테고리 폴더(`references`)만 생성해 파일 쓰기에 실패하고 불완전한 스킬 디렉터리를 남긴다. 또한 `listSkillResourcesSafe`와 `ImportFromPath`는 `references/`·`assets/`·`scripts/` 직하위 1단계 파일만 읽어 중첩 리소스를 누락하며, `ImportFromPath`의 `scripts/` 미러링은 쓰기 오류를 무시한다.
- **Evidence:**
  - `internal/skills/store.go:495-509`: `subDir := strings.Split(normPath, "/")[0]`만 `ensureSubdirInRoot`에 전달하고 `path.Dir(normPath)`를 생성하지 않음; 리소스 쓰기 실패 시 앞서 생성한 `name/` 및 `SKILL.md`를 정리하지 않음.
  - `internal/skills/store.go:170-174,739-741`: `eInfo.IsDir()`이면 `continue`로 하위 폴더를 모두 건너뜀.
  - `internal/skills/store.go:795`: `_ = writeSkillFileInRoot(...)` 오류 무시.
- **Expected:** `NormalizeResourceRelPath`가 허용하는 모든 `references/...`, `assets/...` 중첩 경로가 저장·목록 조회·가져오기에서 일관되게 처리되어야 하며, 쓰기 실패 시 오류가 전파되고 신규 생성 실패 디렉터리는 정리되어야 한다.
- **Actual:** AI 초안이나 외부 스킬 패키지에 `references/go/concurrency.md` 같은 파일이 포함되면 저장이 실패하거나 임포트 시 조용히 누락된다.
- **Impact:** 표준 `agentskills.io` 중첩 리소스 구조 호환성 저하 및 부분 생성 잔여 디렉터리 발생.
- **Suggested Fix:** `SaveDraft`에서 `ensureSubdirInRoot(root, name+"/"+path.Dir(normPath))`를 호출하고, 신규 생성(`!overwrite`) 중 실패 시 생성한 디렉터리를 롤백 제거한다. `listSkillResourcesSafe`와 `ImportFromPath`에 제한 깊이 재귀 순회(리파스 차단 유지)를 적용하고 `scripts/` 쓰기 오류를 반환한다.
- **Re-audit Method:** `references/sub/checklist.md`를 포함한 `SaveDraft`, `List`, `ReadSkillResource`, `ImportFromPath` 단위 테스트를 추가해 통과를 확인한다.
- **Owner:** Backend Coder
- **Notes:** None.

---

### `DBG-F016` — `BuildProjectMap` 및 `SearchText` 스니펫의 UTF-8 바이트 인덱스 절단
- **Pass:** `Pass 2 (Debug / Engineering Quality)`
- **Pattern:** `DBG-002` (UTF-8 Rune Splitting)
- **Area:** `internal/workspace/scanner.go`, `internal/workspace/reader.go`
- **Severity:** `Minor`
- **Status:** `Open`
- **Summary:** 엔트리 문서(`README.md`, `spec.md` 등) 요약과 텍스트 검색 스니펫 절단 시 UTF-8 룬 경계를 고려하지 않고 바이트 슬라이싱(`[:remaining]`, `[:200]`)을 수행해 한국어 멀티바이트 문자가 손상될 수 있다.
- **Evidence:**
  - `internal/workspace/scanner.go:372-375`: `if len(snippet) > remaining { snippet = snippet[:remaining] + "\n..." }`
  - `internal/workspace/reader.go:223-225`: `if len(snippet) > 200 { snippet = snippet[:200] + "..." }`
- **Expected:** 바이트 상한 절단 시 `utf8.ValidString`을 유지하도록 룬 경계로 잘라야 한다(이미 `internal/workspace/filter.go:379`에 `TrimTrailingPartialUTF8`가 구현되어 있음).
- **Actual:** 한국어 문장 중간 바이트에서 절단되면 깨진 UTF-8 바이트(`\xef\xbf\xbd`)가 시스템 프롬프트 및 도구 결과 JSON에 포함된다.
- **Impact:** 한국어 문서가 많은 워크스페이스에서 프롬프트 깨짐 및 JSON 인코딩 품질 저하.
- **Suggested Fix:** `scanner.go:374`와 `reader.go:224`에 `string(TrimTrailingPartialUTF8([]byte(snippet[:limit])))` 적용.
- **Re-audit Method:** 한국어 `README.md` 및 200바이트 초과 한국어 검색 라인에 대해 `utf8.ValidString` 회귀 테스트를 추가해 확인한다.
- **Owner:** Backend Coder
- **Notes:** None.

---

### `DBG-F017` — 원격 Git 브랜치명의 대소문자 구분 무시로 인한 `WorkspaceHash` 충돌
- **Pass:** `Pass 2 (Debug / Engineering Quality)`
- **Pattern:** `DBG-003` (Key Normalization Mismatch)
- **Area:** `internal/workspace/root_fs.go`
- **Severity:** `Minor`
- **Status:** `Open`
- **Summary:** Git 브랜치명은 대소문자를 구분하며 `gitremote.ComputeRepoKey`도 브랜치 대소문자를 보존하지만, `workspace.OpenWithGrounding`이 `ComputeWorkspaceHash`를 호출할 때 내부적으로 `strings.ToLower`를 적용해 `org/repo@Release`와 `org/repo@release`가 동일한 `WorkspaceHash`로 충돌한다.
- **Evidence:**
  - `internal/workspace/root_fs.go:100-102,157-161`: `ComputeWorkspaceHash(fmt.Sprintf("%s/%s@%s", ...))` 내부에서 `norm := strings.ToLower(filepath.Clean(absPath))` 실행.
  - `internal/gitremote/urlparse.go`: `ComputeRepoKey`는 호스트만 소문자화하고 `repoSlug`·`branch` 대소문자를 유지해 서로 다른 `repos/<repoKey>` 디렉터리를 생성함.
- **Expected:** 서로 다른 원격 브랜치 캐시는 세션 이력과 원격 Hand-off 보관함(`remote_handoffs/<wsHash>`)도 고유하게 분리되어야 한다.
- **Actual:** 대소문자만 다른 두 브랜치가 동일 세션 목록 및 `remote_handoffs/<wsHash>` 폴더를 공유한다.
- **Impact:** 브랜치별 세션·Hand-off 문맥 혼선.
- **Suggested Fix:** 원격 워크스페이스용 해시 함수 `ComputeRemoteWorkspaceHash(host, slug, branch string)`를 별도 정의해 호스트만 소문자화하고 `slug`/`branch`는 원형을 보존해 SHA-256을 계산한다(로컬 Windows 경로용 `ComputeWorkspaceHash`의 소문자 정규화는 유지).
- **Re-audit Method:** `org/repo@Release`와 `org/repo@release`의 `WorkspaceHash`가 서로 다른지 단위 테스트로 검증한다.
- **Owner:** Backend Coder
- **Notes:** None.

---

### `DBG-F018` — `propose_skill_draft` 승인 카드의 세션 미영속화 및 `handoff.Store.Create` 부분 실패 고아 파일
- **Pass:** `Pass 2 (Debug / Engineering Quality)`
- **Pattern:** `DBG-002` (State Loss / Non-Atomic Rollback)
- **Area:** `internal/session/session_store.go`, `internal/app/chat_service.go`, `internal/handoff/store.go`
- **Severity:** `Minor`
- **Status:** `Open`
- **Summary:** (1) 채팅 중 `propose_skill_draft` 도구가 제안한 스킬 초안 카드가 `ChatMessage`에 영속화되지 않아 세션 전환·재시작 시 사라지며, 스트림 중단 시 `hasPartial`에는 집계되지만 실제 저장은 되지 않는다. (2) `handoff.Store.Create`가 Markdown 파일을 디스크에 생성한 뒤 `saveRegistry`가 실패할 경우 생성한 파일을 롤백 삭제하지 않는다.
- **Evidence:**
  - `internal/session/session_store.go:101-120`: `ChatMessage`에 `ToolReads`, `SearchReads`, `SkillReads`는 있으나 `SkillDrafts` 필드가 없음.
  - `internal/app/chat_service.go:681-689,733,1031-1049`: `collectedSkillDrafts`를 `hasPartial` 조건에 포함하지만 `appendAssistantAndSave`에서 버림.
  - `internal/handoff/store.go:346-353`: `writeNewFileExclusive` 성공 후 `saveRegistry` 실패 시 에러만 반환하고 디스크 파일은 잔존.
- **Expected:** (1) 제안된 `SkillDraft` 카드는 세션 재로드 후에도 확인·저장 가능하거나 `hasPartial` 판정과 일관되어야 하며, (2) `handoff.Store.Create`는 레지스트리 저장 실패 시 방금 생성한 파일을 보상 삭제해야 한다.
- **Actual:** 사용자가 다른 세션을 잠시 보고 돌아오면 승인 대기 중이던 AI 스킬 초안 카드가 사라지며, 레지스트리 I/O 장애 시 미등록 고아 Hand-off 파일이 디스크에 남는다.
- **Impact:** 초안 재사용성 저하 및 레지스트리-파일시스템 불일치.
- **Suggested Fix:** `ChatMessage`에 `SkillDrafts []skills.SkillDraft` (`json:"skillDrafts,omitempty"`)를 추가해 `appendAssistantAndSave`에 저장·UI 복원하고, `handoff.Store.Create`의 `saveRegistry` 실패 분기에서 `root.Remove(relName)` 롤백을 수행한다.
- **Re-audit Method:** `propose_skill_draft` 후 `LoadSession`에서 초안 복원 확인 및 `handoff_registry.json` 쓰기 실패 시 디스크 파일 미잔존 단위 테스트로 검증한다.
- **Owner:** Backend / Frontend Coder
- **Notes:** None.

---

### `DBG-F019` — 모달/드로어 비동기 `busy` 중 닫힘 허용, 브랜치 팝오버 stale 응답 경합 및 드로어 닫힘 시 미저장 시크릿 입력 미소거
- **Pass:** `Pass 2 (Debug / Engineering Quality)`
- **Pattern:** `DBG-004` (UI Async State Race & Memory Hygiene)
- **Area:** `frontend/src/components/RemoteRepoModal.svelte`, `frontend/src/components/SkillAuthorModal.svelte`, `frontend/src/components/SettingsDrawer.svelte`, `frontend/src/components/WorkspaceStrip.svelte`, `frontend/src/App.svelte`
- **Severity:** `Minor`
- **Status:** `Open`
- **Summary:** (1) `RemoteRepoModal`, `SkillAuthorModal`, `SettingsDrawer`의 배경 클릭 및 `App.svelte`의 `Escape` 단축키가 `busy` 진행 중에도 모달/드로어를 닫아 진행 중인 비동기 결과를 유실한다. (2) `WorkspaceStrip.svelte`의 `toggleBranchPopover`가 `ListRemoteBranches()` 응답 도착 전 워크스페이스가 바뀐 경우를 걸러내지 못한다. (3) `SettingsDrawer`가 닫힐 때 사용자가 입력만 하고 저장하지 않은 API 키/PAT/패스프레이즈 상태(`rawKeyInput`, `searchKeyInputs`, `gitPatInputs`, `gitPassInputs`)를 즉시 초기화하지 않는다.
- **Evidence:**
  - `frontend/src/components/RemoteRepoModal.svelte:121-126`, `SkillAuthorModal.svelte:260`, `SettingsDrawer.svelte:903`: 배경 버튼에 `disabled={busy}` 미적용.
  - `frontend/src/App.svelte:507-514`: `Escape` 핸들러가 모달 `busy` 상태를 알지 못한 채 무조건 닫음.
  - `frontend/src/components/WorkspaceStrip.svelte:93-111`: 요청 시점의 `workspaceHash` 비교 없이 `branches = list ?? []` 대입.
  - `frontend/src/components/SettingsDrawer.svelte:176-213`: 닫힘 분기(`!open && wasOpen`)에서 시크릿 입력 state 소거 누락(`rawKeyInput`, `searchKeyInputs`는 재오픈 시에도 잔존).
- **Expected:** 비동기 작업 중에는 배경 클릭/ESC 닫힘을 막고, 팝오버 비동기 응답은 워크스페이스 해시/시퀀스로 검증하며, 설정 드로어 닫힘 시 모든 미저장 비밀번호 입력 상태를 즉시 `''`로 비워야 한다.
- **Actual:** 작업 중 실수로 창이 닫히거나 이전 레포 브랜치 목록이 표시될 수 있고, 저장하지 않은 키 문자열이 WebView 상태에 잔류한다.
- **Impact:** UI 상태 경합 및 클라이언트 메모리 위생 저하.
- **Suggested Fix:** 각 모달/드로어 배경 버튼에 `if (busy) return;` 가드 적용, `WorkspaceStrip`에 `requestSeq`/`targetHash` 검사 추가, `SettingsDrawer` 닫힘 시 `rawKeyInput = ''`, `searchKeyInputs = {}`, `gitPatInputs = {}`, `gitPassInputs = {}` 즉시 소거.
- **Re-audit Method:** `npm run check` 통과 및 각 컴포넌트 코드 검토로 가드 적용 여부를 확인한다.
- **Owner:** Frontend Coder
- **Notes:** None.

---

## 5. Pass 3: Security Findings

### `SEC-F008` — `GIT_ASKPASS` 호스트 바인딩 미검증 및 HTTP 리다이렉트·글로벌 Git 설정 미차단으로 인한 PAT 유출 위험
- **Pass:** `Pass 3 (Security)`
- **Pattern:** `SEC-002` (Credential Exfiltration) + `SEC-004` (Incomplete Boundary Hardening)
- **Area:** `internal/gitremote/askpass.go`, `internal/gitremote/runner.go`
- **Severity:** `Critical`
- **Status:** `Open`
- **Summary:** `AskPassServer`가 Git이 요청한 프롬프트(`Password for 'https://user@<host>':`)의 대상 호스트를 기대 호스트와 검증하지 않고, `buildBaseSecurityArgsAndEnv`가 `-c http.followRedirects=false`와 `GIT_CONFIG_GLOBAL=NUL`을 설정하지 않는다. 결과적으로 원격 서버의 HTTP 301/302 리다이렉트 또는 사용자 `~/.gitconfig`의 `url.<attacker>.insteadOf` 규칙을 통해 제3자 호스트로 연결이 전환될 때 DPAPI 금고의 호스트 바인딩 PAT가 제3자 서버로 그대로 전송된다. 추가로 프로토콜 제한이 허용 목록이 아닌 거부 목록 방식이며, `RunAskPassClient`의 URL 검증과 버퍼 소거에도 보강점이 있다.
- **Evidence:**
  - `internal/gitremote/askpass.go:72-118`: `/ask` 핸들러가 `promptLower`에서 `"username"` 포함 여부만 확인한 뒤 즉시 `vault.WithDecryptedSlot(slot, ...)`으로 PAT를 응답한다. 프롬프트 내 대상 URL/호스트가 기대 `expectedHost`와 일치하는지 검사하는 로직이 전혀 없다.
  - `internal/gitremote/runner.go:43-56`: `GIT_CONFIG_NOSYSTEM=1`만 설정하고 `GIT_CONFIG_GLOBAL=NUL`(또는 빈 임시 파일) 및 `-c http.followRedirects=false`를 누락했다. 또한 `-c protocol.ext.allow=never`, `-c protocol.file.allow=never`만 차단해 `protocol.allow=never` + `protocol.https.allow=always` + `protocol.ssh.allow=always` 허용 목록 대비 `git://`, `http://`, 커스텀 remote helper 등이 열려 있으며 `filter.lfs.required=false`도 누락됨.
  - `internal/gitremote/askpass.go:169,181,196-199`: `strings.HasPrefix(targetURL, "http://127.0.0.1:")`은 `http://127.0.0.1:80@evil.example/ask`를 통과시키고, `http.Client`가 리다이렉트를 허용하며, `append(trimmed, '\n')`이 슬라이스를 재할당하면 새 백킹 배열은 `defer secret.ZeroBytes(raw)` 대상에서 벗어난다.
- **Expected:** `spec.md` §10.7 및 `v0.4-v0.6_roadmap_handoff.md` §1.2("미등록 호스트로의 자격증명 전달 0건")에 따라, 호스트 PAT는 (1) HTTP 리다이렉트·글로벌 Git URL 재작성이 차단된 상태에서, (2) `GIT_ASKPASS` 프롬프트에 명시된 대상 URL이 정확히 `https://<expectedHost>`(포트 포함 시 일치)일 때만 공급되어야 한다.
- **Actual:** 리다이렉트 또는 글로벌 `.gitconfig` 재작성이 발생하면 Git이 제3자 호스트용 `Password for 'https://evil.example':` 프롬프트를 보내도 `AskPassServer`가 정상적으로 PAT 평문을 반환한다.
- **Impact:** 등록된 GitHub/GitLab/사내 서버의 Private 저장소 접근 PAT가 제3자 호스트로 탈취될 수 있는 치명적 자격증명 유출(Credential Exfiltration) 경로가 열린다.
- **Suggested Fix:**
  1. `StartAskPassServer`에 `expectedHost string` 및 `mode` 파라미터를 추가하고, `git_pat` 모드에서는 Git 프롬프트 내 `'https://...'` URL을 파싱해 `strings.EqualFold(u.Hostname(), expectedHost)` 및 `u.Scheme == "https"`를 만족하지 않으면 `403 Forbidden`으로 거부한다.
  2. `buildBaseSecurityArgsAndEnv`에 `-c http.followRedirects=false`, `-c protocol.allow=never`, `-c protocol.https.allow=always`, `-c protocol.ssh.allow=always`, `-c filter.lfs.required=false` 및 `GIT_CONFIG_GLOBAL=<빈 파일 또는 NUL>`(Windows에서 `NUL` 동작 검증 후 필요 시 빈 파일 사용)을 추가한다.
  3. `runAskPassClientWithWriter`에서 `url.Parse(targetURL)`로 `Scheme == "http"`, `Hostname() == "127.0.0.1"`, `User == nil`, `Path == "/ask"`를 검증하고 `CheckRedirect`에서 모든 리다이렉트를 차단하며, `out.Write(trimmed)` + `out.Write([]byte{'\n'})`로 재할당 없이 `ZeroBytes`를 보장한다.
- **Re-audit Method:** (1) `AskPassServer`에 `Password for 'https://evil.example/repo.git':` 프롬프트 전달 시 `403` 거부 단위 테스트, (2) `runner.go` 인자/환경변수에 `http.followRedirects=false`, `protocol.allow=never`, `GIT_CONFIG_GLOBAL` 포함 검증, (3) `http://127.0.0.1:80@evil.com` 거부 테스트로 검증한다.
- **Owner:** Backend Security Coder
- **Notes:** 본 감사 최우선 차단 항목(P0).

---

### `SEC-F009` — `ParseRepoURL`의 `ssh://` 퍼센트 디코딩 사용자명 주입(Option / Control-Character Injection)
- **Pass:** `Pass 3 (Security)`
- **Pattern:** `SEC-001` (Input Validation / Command Option Injection)
- **Area:** `internal/gitremote/urlparse.go`
- **Severity:** `Major`
- **Status:** `Open`
- **Summary:** `ParseRepoURL`이 공백·제어문자 검사를 `url.Parse` 이전의 원시 문자열에만 수행하고, `ssh://` 분기에서는 퍼센트 디코딩된 `u.User.Username()`에 `-` 접두어만 검사할 뿐 문자 허용 목록을 적용하지 않아 공백·개행·SSH 옵션 인자가 `parsed.CleanURL`에 그대로 주입된다.
- **Evidence:**
  - `internal/gitremote/urlparse.go:31`: `strings.ContainsAny(trimmed, " \t\r\n\x00\\")` 검사 시점에는 `%20`, `%0a`, `%09`가 아직 디코딩되지 않음.
  - `internal/gitremote/urlparse.go:118-121,138`:
    ```go
    user := u.User.Username()
    if strings.HasPrefix(user, "-") { ... }
    parsed.CleanURL = fmt.Sprintf("ssh://%s@%s%s/%s.git", user, host, portSuffix, slug)
    ```
  - 공격 입력 예: `ssh://git%20-oProxyCommand=calc@github.com/org/repo.git` 또는 `ssh://git%0aProxyCommand=calc@github.com/org/repo.git` → `u.User.Username()`이 `"git -oProxyCommand=calc"` / `"git\nProxyCommand=calc"`로 디코딩되어 `parsed.CleanURL`에 삽입됨.
- **Expected:** `ssh://` 사용자명도 SCP-like 정규식(`reSCPLike`)과 동일하게 안전한 문자 허용 목록(`^[A-Za-z0-9._-]+$`, 최대 길이 제한, 선행 `-` 금지, 퍼센트 인코딩 불허)으로 엄격히 제한되어야 한다.
- **Actual:** 퍼센트 인코딩된 공백/제어문자/SSH 옵션이 `ParseRepoURL`을 통과해 `git clone`/`ls-remote`→`ssh` 호출로 전달된다.
- **Impact:** 악성 공유 URL 복사·붙여넣기 시 SSH 클라이언트 인자 파싱 교란 또는 명령/옵션 주입 위험을 야기한다.
- **Suggested Fix:** `reSafeSSHUser = regexp.MustCompile("^[A-Za-z0-9._-]{1,64}$")`를 정의해 `ssh://` 및 SCP-like 양쪽 사용자명에 강제하고, `rawURL` 자체에도 `strings.Contains(trimmed, "%")` 또는 디코딩 불일치를 거부한다.
- **Re-audit Method:** `ssh://git%20-oProxyCommand=calc@github.com/org/repo.git`, `ssh://git%0a@github.com/org/repo.git`, `ssh://-oProxyCommand=x@github.com/org/repo.git` 거부 테스트를 `gitremote_test.go`에 추가해 확인한다.
- **Owner:** Backend Security Coder
- **Notes:** None.

---

### `SEC-F010` — `ConfirmSSHHostKey` 및 `ScanSSHHostKey`의 `ssh-keyscan` 인자 주입 및 호스트 토큰 미검증
- **Pass:** `Pass 3 (Security)`
- **Pattern:** `SEC-001` (CLI Argument Injection) + `SEC-004` (TOFU Integrity)
- **Area:** `internal/app/git_service.go`, `internal/gitremote/runner.go`
- **Severity:** `Major`
- **Status:** `Open`
- **Summary:** 공개 Wails RPC `GitService.ConfirmSSHHostKey(host, port, fingerprint)`가 `host`와 `port`의 유효성 검증 없이 `ssh-keyscan -p <port> -T 5 <host>` 인자로 직접 넘기며 `--` 옵션 구분자도 없어 `-f <file>` 등 `ssh-keyscan` 플래그 주입이 가능하다. 또한 `parseKeyscanLines`가 `ssh-keyscan` 출력의 호스트 필드(`fields[0]`)를 검증하지 않고 `known_hosts`에 그대로 기록한다.
- **Evidence:**
  - `internal/app/git_service.go:121-125`: 프론트엔드 IPC로 전달된 `host`, `port`를 검증 없이 `GitManager.ConfirmSSHHostKey`로 전달.
  - `internal/gitremote/runner.go:295-303,328-343`: `port > 65535` 검사 및 `host` 정규식(`reSafeHost`, 선행 `-` 금지, 공백·제어문자 금지) 검사 없이 `[]string{"-p", fmt.Sprintf("%d", port), "-T", "5", host}` 실행.
  - `internal/gitremote/runner.go:390-415`: `parseKeyscanLines`가 `fields[0]`이 요청한 `knownHostToken(host, port)`과 일치하는지 확인하지 않고 `known_hosts` 라인을 구성.
- **Expected:** `ScanSSHHostKey`/`ConfirmSSHHostKey`는 `host`를 `reSafeHost` + 선행 `-` 금지로 검증하고 `port`를 `1..65535` 범위로 제한하며, `ssh-keyscan` 인자에 `"--"`를 포함하고, `known_hosts`에 저장할 라인의 호스트 토큰을 반드시 정규화된 `knownHostToken(host, port)`로 고정해야 한다.
- **Actual:** 악의적/오염된 RPC 입력으로 `ssh-keyscan`에 임의 옵션을 주입하거나(예: `-f` 파일 읽기), 예상치 못한 호스트 토큰이 `known_hosts`에 기록될 수 있다.
- **Impact:** 로컬 CLI 플래그 주입 및 SSH TOFU 신뢰 저장소(`known_hosts`) 무결성 약화.
- **Suggested Fix:** `validateSSHHostPort(host, port)`를 `ScanSSHHostKey` 및 `ConfirmSSHHostKey` 최상단에 추가하고, `ssh-keyscan` 호출을 `[]string{"-p", strconv.Itoa(port), "-T", "5", "--", normHost}`로 변경하며, `parseKeyscanLines`에서 `fields[0]` 일치 검증 및 `knownHostToken(normHost, port)` 정규화를 적용한다.
- **Re-audit Method:** `host="-f/etc/passwd"`, `host="github.com evil.com"`, `port=70000`, `port=-5`에 대해 `ConfirmSSHHostKey`/`ScanSSHHostKey`가 `ssh-keyscan`을 실행하지 않고 즉시 거부하는 단위 테스트를 추가한다.
- **Owner:** Backend Security Coder
- **Notes:** None.

---

### `SEC-F011` — `SyncRepo` 용량 초과 시 캐시 미폐기 및 `SwitchRemoteBranch`의 동기화 실패 은폐·초과 캐시 묵시적 마운트
- **Pass:** `Pass 3 (Security)`
- **Pattern:** `SEC-003` (Resource Cap Bypass) + `SEC-004` (Fail-Open Fallback)
- **Area:** `internal/gitremote/mirror.go`, `internal/app/git_service.go`
- **Severity:** `Major`
- **Status:** `Open`
- **Summary:** (1) `SyncRepo`가 `git reset --hard` 이후 디렉터리 크기가 `MaxRepoSizeMiB`를 초과하면 `ErrCodeGitRepoTooLarge` 에러를 반환하지만, 이미 상한을 초과한 `cacheDir`을 폐기하지 않고 그대로 디스크와 마운트된 `Workspace`에 남긴다. (2) `GitService.SwitchRemoteBranch`는 기존 캐시의 `SyncRepo`가 크기 초과·인증 실패·네트워크 오류로 실패할 때 오류를 반환하지 않고 `OpenRemoteRepo(meta.CleanURL, branch)`로 폴백하며, `CloneOrOpen`이 `parsed.Branch != ""` 조건으로 기존 캐시를 재사용해 **오래되거나 용량 상한을 초과한 캐시를 성공으로 마운트**한다.
- **Evidence:**
  - `internal/gitremote/mirror.go:385-393`: `if sizeBytes > maxBytes { return CachedRepoMeta{}, fmt.Errorf("%s: ...", ErrCodeGitRepoTooLarge, ...) }` — `cacheDir` 삭제/롤백 코드가 없음(`CloneOrOpen`의 `defer os.RemoveAll(tmpDir)`과 대조적).
  - `internal/app/git_service.go:194-214`: `syncedMeta, sErr := s.rt.GitManager.SyncRepo(...)`에서 `sErr != nil`이면 `break` 후 `return s.OpenRemoteRepo(meta.CleanURL, branch)` 실행.
  - `internal/gitremote/mirror.go:194-200`: `OpenRemoteRepo` → `CloneOrOpen`이 `parsed.Branch != ""`이면 `loadValidCachedMeta(existingKey)`로 기존 `cacheDir`을 크기 재검사 없이 즉시 반환.
- **Expected:** `spec.md:404`("초과 시 임시/대상 캐시 폐기 후 오류 반환")에 따라 동기화 중 용량 상한 초과 시 대상 캐시는 반드시 폐기되어야 하며, `SwitchRemoteBranch`는 `SyncRepo` 실패를 은폐하지 않고 호출자에게 오류를 반환해야 한다.
- **Actual:** 악성 또는 비대화된 원격 커밋이 `MaxRepoSizeMiB`를 초과해 `SyncRepo`에 걸려도 파일이 디스크에 남아 기존 `Workspace` 또는 `SwitchRemoteBranch`를 통해 그대로 마운트·열람된다.
- **Impact:** 디스크 용량 상한 보안 정책(`MaxRepoSizeMiB`) 우회 및 동기화 실패 은폐로 인한 오래된 코드 기반 오분석.
- **Suggested Fix:**
  1. `SyncRepo`에서 `sizeBytes > maxBytes` 감지 시 `ErrCodeGitRepoTooLarge`를 반환하기 전(또는 `GitService.SyncCurrentRemoteRepo`에서 워크스페이스 연결을 먼저 해제한 직후) 해당 `repoKey` 캐시를 `DeleteCachedRepo`로 즉시 폐기한다.
  2. `loadValidCachedMeta`에서도 실제 크기 또는 메타 `SizeBytes > maxBytes`를 재검증한다.
  3. `SwitchRemoteBranch`에서 기존 캐시가 존재해 `SyncRepo`를 실행했다가 실패한 경우(`sErr != nil`), `OpenRemoteRepo`로 폴백하지 않고 `sErr`를 그대로 반환한다(캐시가 없을 때만 `OpenRemoteRepo` 호출).
- **Re-audit Method:** `SyncRepo` 중 105 MiB 스파스 파일 생성 시 `ERR_GIT_REPO_TOO_LARGE` 반환 및 캐시 디렉터리 제거 확인, `SwitchRemoteBranch`에서 `SyncRepo` 실패 시 오류 반환(묵시적 성공 금지) 단위 테스트를 추가한다.
- **Owner:** Backend Security Coder
- **Notes:** `XPF-F004`와 연계됨.

---

### `SEC-F012` — `SaveGitConfig`의 `customGitPath` 및 `sshKeyPath` 무검증 허용(임의 로컬/UNC 바이너리 실행 위험)
- **Pass:** `Pass 3 (Security)`
- **Pattern:** `SEC-001` (Unvalidated Executable Path / UNC Execution)
- **Area:** `internal/session/config_store.go`, `internal/app/git_service.go`, `internal/gitremote/diag.go`
- **Severity:** `Major`
- **Status:** `Open`
- **Summary:** `NormalizeGitConfig` 및 `SaveGitConfig`가 `customGitPath`와 `sshKeyPath`에 대해 UNC 경로(`\\server\share\...`), 리파스 포인트, 정규 파일 여부, 실행 파일명(`git.exe`) 검증을 수행하지 않아 임의 바이너리나 원격 SMB 공유의 실행 파일이 `exec.CommandContext`로 즉시 실행될 수 있다.
- **Evidence:**
  - `internal/session/config_store.go:392-395,414-417`: `filepath.Clean`만 수행하고 경로 유형·UNC 여부·확장자/파일명·리파스 포인트 검사 없음.
  - `internal/app/git_service.go:36-46`: `SaveGitConfig`가 추가 검증 없이 저장.
  - `internal/gitremote/diag.go:295-303`: `resolveGitExe`가 `customGitPath`가 존재하고 디렉터리가 아니면 그대로 실행 대상으로 반환(`DiagnoseEnv`에서 즉시 `exec.CommandContext(ctx, customGitPath, "--version")` 호출).
- **Expected:** `customGitPath`는 로컬 절대 경로(`\\` UNC 및 디바이스 경로 `\\?\`/`\\.\` 금지), 비리파스 정규 파일, 파일명 `git.exe`(비-Windows는 `git`)만 허용해야 하며, `sshKeyPath` 역시 로컬 절대 경로(UNC/리파스 금지) 정규 파일로 제한하고 설정 저장 및 실행 시점 모두에서 검증해야 한다.
- **Actual:** `config.json` 변조 또는 UI 입력을 통해 `\\attacker\share\evil.exe`나 임의의 `cmd.exe`/`powershell.exe` 경로를 저장하면 `DiagnoseGitEnv` 호출 시 그대로 실행된다.
- **Impact:** NTLM 해시 유출(원격 UNC 접근) 및 임의 실행 파일 실행 표면 노출.
- **Suggested Fix:** `gitremote.ValidateCustomGitPath(p)` 및 `gitremote.ValidateSSHKeyPath(p)`를 구현해 UNC(`strings.HasPrefix(p, `\\`)`), 상대 경로, 리파스 포인트, `git.exe` 외 파일명을 거부하고 `SaveGitConfig`와 `resolveGitExe`/`prepareHostBoundAuth` 양쪽에서 강제한다.
- **Re-audit Method:** `\\evil\share\git.exe`, `C:\Windows\System32\cmd.exe`, 상대 경로 `..\git.exe`를 `SaveGitConfig` 및 `resolveGitExe`가 거부하는 단위 테스트로 검증한다.
- **Owner:** Backend Security Coder
- **Notes:** None.

---

### `SEC-F013` — `ProbeExtractURLRedirects`의 5회 초과 리다이렉트 시 SSRF 차단 우회
- **Pass:** `Pass 3 (Security)`
- **Pattern:** `SEC-004` (Fail-Open Redirect Guard)
- **Area:** `internal/search/ssrf.go`
- **Severity:** `Minor`
- **Status:** `Open`
- **Summary:** `NewSSRFProtectedClient`가 5회 초과 리다이렉트 시 `SearchError{Code: ErrCodeSearchSSRF}`가 아닌 일반 `errors.New("stopped after 5 redirects")`를 반환하기 때문에, `ProbeExtractURLRedirects`가 이를 네트워크 일시 장애로 오판하고 미검증 원 URL을 외부 `web_extract` API로 그대로 전달한다.
- **Evidence:**
  - `internal/search/ssrf.go:220-223`: `if len(via) >= 5 { return errors.New("stopped after 5 redirects") }`
  - `internal/search/ssrf.go:259-270`: `errors.As(err, &sErr) && sErr.Code == ErrCodeSearchSSRF`일 때만 차단하고 그 외 오류는 `return parsed.String(), nil`로 통과.
- **Expected:** 5회 초과 리다이렉트 체인은 사설 IP/메타데이터 우회 시도로 간주해 `ErrCodeSearchSSRF`로 Fail-Closed 거부되어야 한다.
- **Actual:** 6홉 리다이렉트 끝에 `http://169.254.169.254/...`로 향하는 URL을 주면 로컬 프로브가 5홉에서 일반 오류로 종료된 뒤 원 URL이 외부 추출 API로 정상 전달된다.
- **Impact:** 리다이렉트 체인을 이용한 `web_extract` SSRF 사전 프로브 우회.
- **Suggested Fix:** `ssrf.go:222`에서 `&SearchError{Code: ErrCodeSearchSSRF, Message: "redirect chain exceeds maximum 5 hops"}`를 반환하도록 변경한다.
- **Re-audit Method:** 6회 리다이렉트 모의 TLS 서버를 상대로 `ProbeExtractURLRedirects`가 `ErrCodeSearchSSRF`를 반환하는 단위 테스트를 `search_test.go`에 추가한다.
- **Owner:** Backend Security Coder
- **Notes:** None.

---

### `SEC-F014` — `skills.ImportFromPath`의 무제한 `os.ReadFile` 메모리 적재 및 `OpenHandoffFolder`의 로컬 폴더 선제 생성
- **Pass:** `Pass 3 (Security)`
- **Pattern:** `SEC-003` (Unbounded File Read) + `SEC-001` (ADR-003 Boundary)
- **Area:** `internal/skills/store.go`, `internal/app/handoff_service.go`
- **Severity:** `Minor`
- **Status:** `Open`
- **Summary:** (1) `ImportFromPath`가 `SKILL.md` 파일 크기를 `MaxSkillFileBytes`(64 KiB)와 비교하지 않고 `os.ReadFile(skillMDPath)`로 전체를 RAM에 적재한 뒤에야 파서에서 크기 초과를 거부하며, `Lstat`과 `ReadFile` 사이 `os.OpenRoot`/`io.LimitReader`/`os.SameFile` 보호가 없다. (2) 공개 Wails RPC `HandoffService.OpenHandoffFolder`가 로컬 워크스페이스에 대해서도 `createIfMissing=true`를 전달해 Hand-off 문서가 0건인 사용자 프로젝트에 `_codementor_handoff/`를 생성할 수 있다.
- **Evidence:**
  - `internal/skills/store.go:692-702`: `mdInfo`로 리파스/정규 파일만 검사하고 `mdInfo.Size() > MaxSkillFileBytes` 검사 없이 `os.ReadFile(skillMDPath)` 호출(반면 리소스 파일은 `742`행에서 크기를 먼저 검사하나 여전히 `os.ReadFile` 사용).
  - `internal/app/handoff_service.go:151`: `s.rt.HandoffStore.ResolveSafeFolderPath(ws.RootPath(), ws.WorkspaceHash(), ws.IsRemote(), true)`.
- **Expected:** `ImportFromPath`는 읽기 전 크기 상한 검증 및 `io.LimitReader(f, MaxSkillFileBytes+1)` + `os.SameFile` 검증으로 메모리 DoS와 TOCTOU를 차단해야 하며, `OpenHandoffFolder`는 로컬 워크스페이스에서 ADR-003(문서 생성 전 `_codementor_handoff/` 무생성)을 준수해야 한다.
- **Actual:** 초대용량 `SKILL.md`를 선택하면 OOM/메모리 급증이 발생할 수 있고, 로컬 워크스페이스에서 `OpenHandoffFolder` RPC 호출 시 빈 `_codementor_handoff/` 폴더가 생성된다.
- **Impact:** 로컬 임포트 시 메모리 DoS 위험 및 ADR-003 로컬 폴더 무오염 원칙 약화.
- **Suggested Fix:** `ImportFromPath`에 `readBoundedRegularFile(path, MaxSkillFileBytes)` 헬퍼(`Lstat` + `Open` + `f.Stat()` + `os.SameFile` + `io.LimitReader`)를 도입하고, `handoff_service.go:151`의 `createIfMissing` 인자를 `ws.IsRemote()`로 변경한다.
- **Re-audit Method:** 100 KiB `SKILL.md` 임포트 조기 거부 테스트 및 로컬 워크스페이스 0건 상태에서 `OpenHandoffFolder`가 `_codementor_handoff/`를 생성하지 않는 단위 테스트를 추가한다.
- **Owner:** Backend Security Coder
- **Notes:** `XPF-F005`와 연계됨.

---

### `SEC-F015` — 원격 `BuildProjectMap`의 로컬 Windows 사용자명·캐시 경로 외부 유출 및 `SecretRedactor` 단일 토큰 URL 미마스킹
- **Pass:** `Pass 3 (Security)`
- **Pattern:** `SEC-002` (Information Disclosure / Incomplete Redaction)
- **Area:** `internal/workspace/scanner.go`, `internal/secret/redactor.go`
- **Severity:** `Minor`
- **Status:** `Open`
- **Summary:** (1) 원격 Git 레포 마운트 시 `BuildProjectMap`이 `summary.Grounding.TargetPath`(원격 URL) 대신 로컬 `summary.RootPath`(`C:\Users\<Windows사용자명>\AppData\Local\CodeMentor\repos\<hash>`)를 시스템 프롬프트에 출력해 외부 LLM API로 로컬 OS 사용자명과 내부 디렉터리 구조를 전송한다. (2) `SecretRedactor`의 `reURLCreds`가 `https?://user:pass@` 형식만 매칭해 콜론이 없는 단일 토큰 URL(`https://customtoken@gitlab.corp/a/b.git`)이나 `ssh://user:pass@host`를 마스킹하지 못한다.
- **Evidence:**
  - `internal/workspace/scanner.go:336-337`: `fmt.Fprintf(&b, "Workspace: %s ...", summary.RootPath, ...)` — 원격 여부 분기 없음.
  - `internal/secret/redactor.go:7`: `reURLCreds = regexp.MustCompile("(?i)(https?://)([^/\\s:@]+):([^/\\s@]+)@")`.
- **Expected:** 원격 레포의 `ProjectMap` 헤더는 로컬 캐시 경로가 아닌 `summary.Grounding.TargetPath` (+ `GitBranch`/`CommitSHA`)를 표시해야 하며, `SecretRedactor`는 `https?://`·`ssh://` URL의 단일 토큰(`token@`) 및 `user:pass@`를 모두 마스킹해야 한다(단, `ssh://git@host`의 표준 `git@`은 구분 가능).
- **Actual:** 원격 레포 분석 시 매 턴 외부 LLM 서버에 로컬 Windows 계정 경로가 노출되며, 사내 커스텀 토큰이 `https://token@host/...` 형태로 에러 메시지에 포함되면 원문이 그대로 남는다.
- **Impact:** 로컬 환경 정보 유출 및 비표준 PAT 형식의 레닥션 누락.
- **Suggested Fix:** `scanner.go:336`에서 `w.IsRemote()`이면 `fmt.Sprintf("%s (%s@%s)", summary.Grounding.TargetPath, summary.Grounding.GitBranch, summary.Grounding.CommitSHA)`를 출력하고, `redactor.go`에 `https?://([^/\s@]+)@` 단일 userinfo 패턴과 `ssh://([^/\s:@]+):([^/\s@]+)@` 패턴을 추가한다.
- **Re-audit Method:** 원격 워크스페이스 `BuildProjectMap` 출력에 `repos/`·`AppData`가 포함되지 않음을 확인하고, `https://mytoken12345@gitlab.corp/a/b.git` 및 `ssh://user:pass@host/r.git` 마스킹 단위 테스트를 추가한다.
- **Owner:** Backend Security Coder
- **Notes:** None.

---

## 6. Cross-Pass Conflicts

| ID | 관련 패스 / 항목 | 충돌 내용 | 권고 절충안 |
| :--- | :--- | :--- | :--- |
| **`XPF-F003`** | Pass 2 (`DBG-F011`) ↔ Pass 3 (`spec.md` §10.7) | 보안·비대화형 행 방지를 위해 `spec.md` §10.7과 `runner.go:35`가 `-o BatchMode=yes`를 일괄 강제하나, OpenSSH에서는 `BatchMode=yes`가 `SSH_ASKPASS` 호출을 전면 차단해 `SetSSHKeyPassphrase` 기능이 런타임 불능이 됨. | `effectiveAuth == "ssh_key"`이면서 Vault 패스프레이즈가 등록된 경우에만 `-o BatchMode=no -o PasswordAuthentication=no -o KbdInteractiveAuthentication=no -o NumberOfPasswordPrompts=0` + `-o StrictHostKeyChecking=yes` + `SSH_ASKPASS_REQUIRE=force`를 조합하고, 그 외 모든 SSH 연결에서는 `-o BatchMode=yes`를 유지한다. `spec.md` §10.7도 동일 조건으로 동기화한다. |
| **`XPF-F004`** | Pass 1/2 (`SwitchRemoteBranch` 가용성) ↔ Pass 3 (`SEC-F011` `MaxRepoSizeMiB` 상한) | `SwitchRemoteBranch`가 캐시 `SyncRepo` 실패 시 `OpenRemoteRepo`로 폴백해 사용자 중단을 피하려 했으나, `CloneOrOpen`의 브랜치 캐시 재사용과 결합해 `ERR_GIT_REPO_TOO_LARGE`·인증 실패·오래된 캐시를 조용히 성공 마운트하는 보안/무결성 우회가 발생함. | `SyncRepo` 용량 초과 시 대상 캐시를 즉시 폐기하고, `SwitchRemoteBranch`는 기존 캐시 `SyncRepo` 실패 시 절대 `OpenRemoteRepo`로 폴백하지 않고 실패 사유를 그대로 반환한다. |
| **`XPF-F005`** | Pass 1 (`OpenHandoffFolder` 편의성) ↔ Pass 3 (`SEC-F014` ADR-003 로컬 지연 생성) | 원격 Hand-off 보관함(`remote_handoffs/<wsHash>/`) 탐색기 열기를 위해 `createIfMissing=true`를 일괄 적용했으나, 동일 RPC가 로컬 워크스페이스에서 호출되면 문서 0건 상태에서도 사용자 폴더 내에 `_codementor_handoff/`를 생성함. | `HandoffService.OpenHandoffFolder`에서 `createIfMissing := ws.IsRemote()`로 분기해 원격 앱 보관함만 자동 생성하고, 로컬 워크스페이스는 이미 `_codementor_handoff/`가 존재할 때만 열도록 제한한다. |

---

## 7. Required Fixes Before PASS

다음 **10개 항목(Critical 1 + Major 9)** 및 연계된 Cross-Pass Conflict 3건은 릴리스 `PASS` 전 반드시 해소되어야 한다.

### P0 — 즉시 조치 필수 (Critical 보안 경계)
1. **`SEC-F008`**: `AskPassServer` 프롬프트 호스트 검증(`https://<expectedHost>` 일치 강제), `buildBaseSecurityArgsAndEnv`의 `-c http.followRedirects=false`, `protocol.allow=never`(+`https`/`ssh` 허용), `filter.lfs.required=false`, `GIT_CONFIG_GLOBAL` 격리, `RunAskPassClient` URL/리다이렉트/버퍼 소거 강화.

### P1 — Major 보안·런타임·데이터 무결성 결함
2. **`SEC-F009`**: `ParseRepoURL` `ssh://` 사용자명 허용 문자 정규식 강제 및 퍼센트 인코딩 우회 차단.
3. **`SEC-F010`**: `ConfirmSSHHostKey`/`ScanSSHHostKey`의 `host`/`port` 검증, `ssh-keyscan` `--` 구분자, `known_hosts` 호스트 토큰 검증.
4. **`SEC-F011` (`XPF-F004`)**: `SyncRepo` 용량 초과 시 캐시 즉시 폐기, `loadValidCachedMeta` 용량 재검증, `SwitchRemoteBranch`의 `SyncRepo` 오류 은폐 폴백 제거.
5. **`SEC-F012`**: `SaveGitConfig` 및 실행 시점의 `customGitPath`(`git.exe` 로컬 비리파스 정규 파일만 허용, UNC 금지)·`sshKeyPath` 검증.
6. **`DBG-F011` (`XPF-F003`)**: `BatchMode=yes` vs `SSH_ASKPASS` 충돌 해소, `AskPassServer` 모드 분리(`"username"` 경로 오판 제거), `effectiveAuth=="ssh_key"` 전용 `-i` 주입, `ssh-keyscan.exe` Git for Windows 경로 폴백.
7. **`DBG-F012`**: 워크스페이스/Git 전환·동기화 작업 직렬화 락 도입 및 Windows 열린 `os.Root` 핸들 교체/해제 처리.
8. **`DBG-F013`**: `/skill` 단독 전송 시 `Composer.svelte`와 `ChatService.SendMessage` 검증 계약 일치화.
9. **`DBG-F014`**: `SkillAuthorModal` `raw <-> form` 편집 보존 및 `editingExisting` 타 스킬 덮어쓰기 방지.
10. **`IMP-F011`**: `spec.md`(§10.4·10.7 구조 원복, §7/§8/§15), `audit_roadmap.md`, `BUILD_GUIDE.md`, `IMPLEMENTATION_SUMMARY.md`, `DESIGN_DECISIONS.md`, `CHANGELOG.md`를 `v0.6.0`과 1:1 동기화.

### P2 — Minor 권장 보강 (함께 조치 권장)
- 보안 보강: `SEC-F013`(5회 초과 리다이렉트 `ErrCodeSearchSSRF`), `SEC-F014` (`XPF-F005`, `ImportFromPath` bounded read + `OpenHandoffFolder` 로컬 `createIfMissing=false`), `SEC-F015`(원격 `BuildProjectMap` 경로 마스킹 + `SecretRedactor` 단일 토큰 URL).
- 품질/UX 보강: `IMP-F012`, `IMP-F013`, `DBG-F015`, `DBG-F016`, `DBG-F017`, `DBG-F018`, `DBG-F019`, 및 `IMP-F014` 정책 확정.

---

## 8. Accepted Risks

기존 감사(Audit #1~#5) 및 `v0.4-v0.6_roadmap_handoff.md §8.4`에 기록된 아래 리스크는 의도적 트레이드오프·외부 제약으로 수용 유지한다.
- **`RISK-01`~`RISK-04`**: 기존 `audit_roadmap.md` 및 Audit #1~#5 수용 리스크(로컬 OpenAI 호환 서버 HTTP 허용, 외부 LLM 제공자 API 스펙 변경, Windows 비관리자 파일 심볼릭 링크 생성 제약, 대용량 멀티모달 처리 시간).
- **`RISK-05`**: 웹 검색엔진 5종(`Exa`, `Tavily`, `Brave`, `Serper`, `Firecrawl`)의 무료 티어 정책·응답 스키마 변경 가능성(어댑터 격리 + `ERR_SEARCH_QUOTA` 원클릭 전환/폴백으로 완화).
- **`RISK-06`**: `web_extract`의 페이월·로그인 월·봇 차단 사이트 본문 추출 한계(명확한 오류 반환 및 타 검색 결과 우회 안내로 완화).
- **`RISK-07`**: 구형 `git`/`gh`/`glab` CLI 버전의 출력 포맷 차이 가능성(타임아웃 `5s`/`120s` 제한 및 자체 PAT/SSH 분기로 완화).
- **`RISK-08`**: 초대형 모노레포의 `--depth 1` 체크아웃 용량 상한(`500 MiB`, 사용자 `100~2048 MiB` 조정 가능) 초과 가능성(캐시 폐기 및 사용자 상한 조정 UI로 완화).

---

## 9. Needs Spec Clarification

- **`IMP-F014` (`SKILL.md` `allowed-tools` 축소 강제 범위)**:
  - 현재 `docs/handoff/v0.4-v0.6_roadmap_handoff.md:345`는 "교집합(축소)으로만 **참고 적용**"으로, `spec.md:363`은 "교집합(축소)으로만 적용"으로 기술되어 있다.
  - **결정 필요 사항**: `allowed-tools`에 따른 Read-Only 도구 축소(예: `web_search` 제외)를 (A) 현재처럼 프롬프트 참고 가이드로 유지하고 `spec.md` 문구를 명확화할지, 아니면 (B) `advisor/loop.go`에서 런타임 도구 실행 필터로 강제할지 확정 필요.

---

## 10. Re-audit Checklist

재감사(Audit #7) 착수 전 아래 체크리스트와 증빙(`docs/audit/remediation_6.md`)이 모두 충족되어야 한다.
- [ ] **`SEC-F008` 회귀 테스트**: `AskPassServer` 타 호스트 프롬프트(`evil.example`) `403` 차단, `http.followRedirects=false`·`protocol.allow=never`·`GIT_CONFIG_GLOBAL` 검증, `RunAskPassClient` `http://127.0.0.1:80@evil.com` 차단.
- [ ] **`SEC-F009` 회귀 테스트**: `ParseRepoURL`에서 `ssh://git%20-oProxyCommand=x@github.com/o/r.git` 및 개행/제어문자 주입 거부.
- [ ] **`SEC-F010` 회귀 테스트**: `ConfirmSSHHostKey`/`ScanSSHHostKey`에서 `-f` 플래그 주입·잘못된 포트(`0`/`70000`) 거부 및 `known_hosts` 호스트 토큰 일치 검증.
- [ ] **`SEC-F011` (`XPF-F004`) 회귀 테스트**: `SyncRepo` 용량 초과 시 캐시 삭제 및 `SwitchRemoteBranch`의 `SyncRepo` 오류 전파(묵시적 재마운트 금지).
- [ ] **`SEC-F012` 회귀 테스트**: `SaveGitConfig`·`resolveGitExe`에서 UNC 경로 및 비-`git.exe` 거부.
- [ ] **`DBG-F011` (`XPF-F003`) 회귀 테스트**: 패스프레이즈 등록 시 `BatchMode=no` + `PasswordAuthentication=no` + `SSH_ASKPASS_REQUIRE=force`, `"username"` 포함 키 경로 패스프레이즈 정상 전달, `anonymous` 모드 `-i` 미포함, `ssh-keyscan.exe` 폴백 탐색.
- [ ] **`DBG-F012` 회귀 테스트**: 마운트된 원격 레포에 `OpenRemoteRepo(cleanURL, "")` 재호출 시 Windows 핸들 충돌 없이 성공, 전환/동기화 중 `SendMessage` 직렬화 차단(`-race` 검증).
- [ ] **`DBG-F013` / `DBG-F014` 회귀 테스트**: `/skill` 단독 전송 일관성, `SkillAuthorModal` `raw <-> form` 보존 및 `editingExisting` 타 스킬 덮어쓰기 차단.
- [ ] **`IMP-F011` 문서 동기화**: `spec.md`, `audit_roadmap.md`, `BUILD_GUIDE.md`, `IMPLEMENTATION_SUMMARY.md`, `DESIGN_DECISIONS.md`, `CHANGELOG.md` 1:1 정합.
- [ ] **P2 Minor 항목 조치 여부 기록** (`SEC-F013..F015`, `DBG-F015..F019`, `IMP-F012..F014`).
- [ ] **전체 검증 게이트 재실행 PASS**:
  - `go vet ./...`
  - `go test -count=1 ./internal/...`
  - `go test -race -count=1 ./internal/...` (MinGW-w64 `CGO_ENABLED=1`)
  - `cd frontend && npm run check && npm test && npm run build`
  - `.\build.ps1` (버전 메타데이터 일치 + `bin\CodeMentor.exe` 재빌드 해시 기록)
- [ ] **Audit #1~#6 불변성 유지**: `docs/audit/audit_report_1..6.md`, `remediation_1..5.md` 무수정 SHA-256 유지.

---

## 11. Final Decision

- **판정:** **`HOLD`**
- **근거:**
  - 기존 `v0.1.0`~`v0.3.0` 핵심 기능과 Audit #5 조치 항목(`IMP-F009..F010`, `DBG-F009..F010`, `SEC-F006..F007`, `XPF-F002`)은 회귀 없이 안정적으로 유지되고 있으며, Vault v2·5종 웹 검색 어댑터·`SKILL.md` 기본 격리·원격 Hand-off `remote_handoffs/` 분리 등 `v0.4.0`~`v0.6.0` 골격도 전반적으로 잘 구축되어 있다.
  - 그러나 **`v0.6.0` 원격 Git 경계의 치명적 PAT 유출 결함(`SEC-F008` Critical)**, SSH URL/`ssh-keyscan`/실행 경로/용량 상한 보안 결함(`SEC-F009`~`SEC-F012` Major), `BatchMode=yes`로 인한 `SSH_ASKPASS` 런타임 불능(`DBG-F011` Major), Windows 열린 핸들·동시성 경합(`DBG-F012` Major), UI 검증 불일치·데이터 유실(`DBG-F013`~`DBG-F014` Major), 기준 문서 드리프트(`IMP-F011` Major)가 확인되어 릴리스 승인 전 수정 및 제7차 재감사가 필수적이다.

---

## 12. Coder Handoff

아래 프롬프트를 코더 세션에 그대로 전달해 조치 및 재감사 준비를 진행한다.

```text
[CodeMentor Audit #6 조치 요청 — HOLD 해소]

감사 보고서 경로: d:\go\CodeMentor\docs\audit\audit_report_6.md

위 보고서(Audit Report #6)의 모든 Required Fixes Before PASS 항목(Critical 1건, Major 9건, Cross-Pass Conflicts 3건)을 우선순위대로 조치하고, 가능 범위 내 Minor 항목(SEC-F013~F015, DBG-F015~DBG-F019, IMP-F012~IMP-F013)까지 함께 보강해 주세요.

필수 작업 지침:
1. 보고서의 기존 파일(docs/audit/audit_report_1..6.md, remediation_1..5.md, docs/audit/evidence/*)은 절대 수정하지 마세요.
2. 최우선(P0/P1) 조치 항목:
   - SEC-F008: AskPassServer 프롬프트 호스트 검증(https://<expectedHost>), git 보안 플래그(-c http.followRedirects=false, protocol.allow=never + https/ssh 허용, filter.lfs.required=false, GIT_CONFIG_GLOBAL 격리), RunAskPassClient URL/리다이렉트/버퍼 소거 강화
   - SEC-F009: ParseRepoURL ssh:// 사용자명 허용 정규식 및 퍼센트 인코딩 주입 차단
   - SEC-F010: ConfirmSSHHostKey/ScanSSHHostKey host·port 검증, ssh-keyscan -- 구분자, known_hosts 호스트 토큰 검증
   - SEC-F011 (XPF-F004): SyncRepo 용량 초과 시 캐시 즉시 폐기, loadValidCachedMeta 크기 재검증, SwitchRemoteBranch의 SyncRepo 실패 은폐 폴백 제거
   - SEC-F012: SaveGitConfig 및 실행 시점 customGitPath(UNC/리파스/비-git.exe 차단)·sshKeyPath 검증
   - DBG-F011 (XPF-F003): ssh_key+패스프레이즈 시 BatchMode=no + PasswordAuthentication=no + KbdInteractiveAuthentication=no + NumberOfPasswordPrompts=0 + SSH_ASKPASS_REQUIRE=force(그 외 BatchMode=yes 유지), AskPassServer 모드 분리("username" 경로 오판 방지), ssh_key 전용 -i 주입, ssh-keyscan.exe Git for Windows 폴백 탐색
   - DBG-F012: 워크스페이스/Git 변경 작업과 SendMessage 직렬화 가드 도입 및 Windows 열린 os.Root 핸들 교체 안전화
   - DBG-F013: Composer /skill 단독 전송과 ChatService.SendMessage 검증 계약 일치화
   - DBG-F014: SkillAuthorModal raw <-> form 편집 보존 및 editingExisting 타 스킬 덮어쓰기 차단
   - IMP-F011: spec.md(§10.4·10.7 구조 원복, §7/§8/§15), audit_roadmap.md, BUILD_GUIDE.md, IMPLEMENTATION_SUMMARY.md, DESIGN_DECISIONS.md, CHANGELOG.md를 v0.6.0 코드와 1:1 동기화
3. P2 Minor 보강(SEC-F013~F015, XPF-F005, DBG-F015~DBG-F019, IMP-F012~IMP-F013)을 반영하고, IMP-F014(allowed-tools 참고 vs 런타임 강제)는 spec.md와 코드 동작을 일치시키세요.
4. 보고서 §10 Re-audit Checklist의 모든 회귀 테스트를 추가한 뒤 아래 검증 게이트를 전부 실행해 통과 증빙을 확보하세요:
   - go vet ./...
   - go test -count=1 ./internal/...
   - C:\LocalDev\tools\mingw64\bin 포함 + CGO_ENABLED=1 환경에서 go test -race -count=1 ./internal/...
   - cd frontend && npm run check && npm test && npm run build
   - .\build.ps1 (wails3 generate bindings 포함 변경 시 갱신)
5. 모든 수정 내역, 파일:라인, 추가한 회귀 테스트, 검증 실행 결과, bin\CodeMentor.exe 및 불변 감사 문서 SHA-256 해시를 d:\go\CodeMentor\docs\audit\remediation_6.md에 기록해 주세요.
```
