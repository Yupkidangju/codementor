# CodeMentor

[![Windows CI](https://github.com/Yupkidangju/codementor/actions/workflows/ci.yml/badge.svg)](https://github.com/Yupkidangju/codementor/actions/workflows/ci.yml)
[![License: Apache-2.0](https://img.shields.io/badge/License-Apache--2.0-blue.svg)](LICENSE)
![Platform: Windows 10/11](https://img.shields.io/badge/Platform-Windows%2010%2F11-0F4C81)

작업창(IDE·문서 편집기) 옆이나 넓은 보조 화면에 띄워두고(`1920 × 1080 px` 와이드 워크벤치 기본 + 활성 모니터 `WorkArea` 자동 클램핑, `< 1024px` 컴팩트 오버레이 드로어 자동 폴백, 항상 위 고정 지원), 로컬 프로젝트 폴더와 원격 저장소의 **원본 코드·로컬 데이터를 절대 수정하지 않는(Zero-Edit / Non-Destructive)** 상태에서 Read-Only 도메인 도구로 코드 리뷰·설계 검토·산출물 평가·Hand-off 문서 정리를 받는 **Windows용 Go + Wails v3 단일 실행 파일 AI 조언자 앱**입니다.

> 현재 버전: **v0.8.3** (Windows 10 / 11 `amd64` · `arm64` 타깃)

---

## 주요 기능

1. **원본 코드·로컬 데이터 비수정 (Zero-Edit) 및 Read-Only 격리**
   - Go `os.OpenRoot`, Windows 리파스 포인트/NTFS 정션 차단, `.gitignore`(루트 및 하위 디렉터리 규칙 포함) + Hard Denylist(`.env*`, `*.pem`, `*.key`, `.git/`, `node_modules/` 등)로 비밀 파일과 폴더 밖 접근을 막습니다.
   - 폴더를 열어도 기존 프로젝트 파일이나 로컬 데이터를 절대 수정·삭제하지 않으며, AI 탐색 도구(`list_dir`, `read_file`, `search_text`)는 엄격한 Read-Only 경계 안에서만 동작합니다(승인된 Hand-off 등 산출물만 격리 경로에 생성).
2. **안전 격리된 Hand-off 문서 생성·관리 (`_codementor_handoff/`)**
   - 대화 중 사용자가 Hand-off 문서 작성을 요청하거나 메시지에서 `Hand-off 초안 ↗` 버튼을 누르면 `<선택폴더>/_codementor_handoff/YYYY-MM-DD_<slug>.md`에 `O_CREATE | O_EXCL`로 새 문서를 생성합니다.
   - `handoff_registry.json` 소유권과 SHA-256 충돌 검사를 통과한 자체 생성 문서만 `HandoffDrawer`에서 편집·삭제할 수 있습니다.
3. **마스터 비밀번호 없는 Windows DPAPI 키 보호**
   - API 키는 별도 잠금 해제 비밀번호 없이 Windows DPAPI(Current User + `HKCU\Software\CodeMentor\InstallSalt` 결합 Entropy)로 로컬 `vault.bin`에 암호화 저장됩니다.
   - 저장된 키 평문은 WebView로 다시 전달되지 않으며, API 호출 직전 메모리에 복호화한 뒤 즉시 `ZeroBytes`로 소거합니다.
4. **Zero-Hardcoding 동적 모델 조회 & 턴별 추론 전환**
   - 모델 목록이나 스펙을 코드에 고정하지 않습니다. Gemini(`/v1beta/models`), Anthropic(`/v1/models`), OpenAI 호환 엔드포인트(로컬 Ollama/vLLM 포함 `/v1/models`)에서 실시간으로 모델과 사양을 불러와 저장합니다.
   - 상단 바에서 대화 도중에도 모델과 추론 수준(`default`, `off`, `minimal`, `low`, `medium`, `high`, `xhigh`)을 즉시 바꿀 수 있으며, 접힘식 `▸ THINKING` 및 `▸ READ` 기록, 입력·출력·컨텍스트 점유율·캐시 히트율(`%`)을 실시간 표시합니다.
5. **4-Tier 멀티모달·로컬 문서 첨부 & 대화 세션 관리 (`v0.6.1`·`v0.7.0` 확장)**
   - 코드/텍스트, 대용량 `CSV`/`TSV`/`JSON`/`LOG` 스마트 프리뷰(`> 16 KiB` 또는 `> 150줄` 자동 요약), 이미지(`<= 15 MiB`), PDF(네이티브 인라인·Gemini Files API 및 비-PDF 지원/로컬 모델용 Pure-Go 한국어 `ToUnicode`/CIDFont 텍스트 레이어 추출 폴백·스캔 PDF 안내), Office(`.docx`/`.xlsx`/`.pptx`/`.hwpx` Pure-Go 추출 및 zip-bomb 방어), Jupyter 노트북(`.ipynb`, base64/HTML 출력 제거), 오디오/비디오(Gemini Files API Resumable Upload + TTL 정리)를 `@파일` 검색이나 `파일` 패널(드로어)에서 첨부할 수 있습니다.
   - `대화` 패널(드로어)에서 대화 목록 검색, 제목 변경, 삭제(원격 Gemini 파일 자동 정리 옵션 선택 가능), 전체 대화 Markdown 복사를 지원합니다.
6. **오프라인 리치 Markdown·콘텐츠 배율(`50%~200%`)·2-모드 복사·파일 내보내기 (`v0.6.2`·`v0.7.0`)**
   - 인터넷 연결 없이도 코드 구문 강조(`highlight.js` + Swiss Light 테마), 수학 수식(`KaTeX` `$...$`/`$$...$$`), `Mermaid` 다이어그램(`securityLevel: 'strict'`), `Chart.js` JSON 차트(```` ```chart ````)를 즉시 렌더링하며, 각 블록의 코드 보기·복사·개별 저장·전체 확대 모달(`VisualZoomModal`)을 지원합니다.
   - 상단 **`본문 100%`** 팝오버(와이드 헤더 / 컴팩트 제어 바)·`설정 > 일반`·단축키(`Ctrl + =`/`-`/`0`)로 상단 크롬은 고정한 채 대화·미리보기·입력창 텍스트 배율(`50%~200%`)만 조절할 수 있습니다.
   - 모든 메시지·Hand-off 미리보기·텍스트 드래그 선택 바(`SelectionToolbar`)에서 **`서식 복사`**(Word/Notion/메일 호환 HTML + Mermaid/차트 이미지 인라인), **`텍스트 복사`**(Markdown 기호 제거 + 동아시아 문자폭 `|` 정렬 표), **`Markdown 원문`**, 표 단위 **`TSV`** 1클릭 복사 및 **`[저장 ▾]`**(`DOCX` Pure-Go 생성 / `PNG`·`JPG` 2x 캡처 / `PDF` 격리 Edge·Chrome 변환 및 인쇄 폴백, OS `SaveFileDialog` 전용·AI 자율 저장 금지)을 제공합니다.
   - Layer 1 내장 시스템 하네스에 사용 가능한 Read-Only/Hand-off 도구와 오프라인 렌더러 규격이 명시되어 있어 별도 지시 없이도 모델이 정확히 활용합니다.
7. **그라운딩 경로 스트립, 로컬 규칙(`AGENTS.md`/`CLAUDE.md`) 자동 인식 & 마스터 프롬프트 프로파일 (`v0.3.0`)**
   - 상단 바에서 현재 그라운딩 중인 로컬 경로(`LOCAL`, 클릭 복사), `.git/HEAD` 읽기 전용 브랜치 힌트(`.git/` AI 접근 차단은 유지), 감지된 프로젝트 규칙(`AGENTS.md`, `CLAUDE.md`, `.claude/CLAUDE.md`, 최대 `24 KiB`)을 바로 확인할 수 있습니다.
   - `Settings`에서 사용자 마스터 프롬프트·페르소나 프로파일을 생성·저장·삭제하고, 상단 `PROMPT` 드롭다운에서 **새 세션을 열지 않고도 현재 열린 대화의 다음 턴부터 즉시 전환**할 수 있습니다. (우선순위: **Core 보안 > 마스터 프롬프트 > 활성 전역 스킬 > 로컬 `AGENTS.md`/`CLAUDE.md` > `[UNTRUSTED WEB RESULT]`**)
8. **무료 티어 웹 검색엔진 5종 & 열린 대화 즉시 전환 (`v0.4.0`)**
   - `Exa`, `Tavily`, `Brave`, `Serper`, `Firecrawl` 5종의 무료 티어 웹 검색 API를 외부 SDK 없이 공식 REST HTTP(`15s` 타임아웃, 크레딧 절약 기본값)로 지원하며, 키는 DPAPI Vault v2(`search:<engine>`)에 암호화 보관합니다.
   - 상단 `SEARCH` 드롭다운에서 검색엔진을 전환하면 **새 세션을 열지 않고도 다음 턴부터 앞단 KV 캐시 Prefix를 유지한 채 Layer 5 하네스와 동적 `web_search`/조건부 `web_extract` 도구가 즉시 반영**됩니다.
   - 검색 쿼리는 `SecretRedactor` 정화 + `400`자 상한이 적용되며, `web_extract`는 비-HTTPS·사설/루프백/링크로컬(`169.254.169.254`)·리다이렉트 우회를 차단(SSRF 방어)하고 결과는 `[UNTRUSTED WEB RESULT]`로 격리합니다. 한도 초과(`429`/`402`) 시에는 인라인 **원클릭 타 엔진 전환 바**(및 설정 Opt-in 자동 폴백)를 제공합니다.
9. **`agentskills.io` 표준 `SKILL.md` Read-Only 스킬 & AI 바이브 제작 (`v0.5.0`)**
   - 외부 리포지토리의 미검증 스크립트 실행을 막기 위해 `%LOCALAPPDATA%\CodeMentor\skills\<slug>\SKILL.md` 앱 전용 보관함만 `os.OpenRoot`·리파스 포인트 차단으로 로드하며 `scripts/` 실행은 영구 비활성(`Read-Only · 스크립트 실행 비활성`)입니다.
   - **3단계 점진적 로딩(Progressive Disclosure)**: 활성화된 전역 스킬 메타데이터만 Layer 6 카탈로그(`8 KiB` 권장)로 노출하고, 필요 시 `read_skill`/`read_skill_resource`(`references/`·`assets/` 전용 `32 KiB` 상한)로 본문·참조 문서를 온디맨드 조회하며 상단 `SKILLS` 팝오버 ON/OFF 또는 `/<slug>` 칩이 다음 턴부터 즉시 반영됩니다.
   - **2종 AI 바이브 생성·승인 저장 플로우**: `Settings > 스킬`의 `[+ AI로 스킬 만들기]` 또는 채팅 중 모델의 `propose_skill_draft` 카드(`[편집 후 저장]`/`[저장+켜기]`)로 표준 규격 초안을 생성하되, 사용자가 명시적으로 **`[저장]`**을 클릭하기 전에는 디스크에 어떤 파일도 쓰지 않습니다.
10. **GitHub / GitLab 원격 레포 패시브 그라운딩 (`v0.6.0`)**
    - 로컬에 미리 클론해 두지 않은 GitHub, GitLab(다단계 서브그룹 포함), 사내 Self-hosted Git 저장소 URL(`https://` 또는 `git@`·`ssh://`)을 **`원격 레포 열기`** 모달에 입력하면 `%LOCALAPPDATA%\CodeMentor\repos\`에 `--depth 1 --single-branch --no-recurse-submodules` 얕은 미러(`500 MiB` 기본 상한, `100~2048` 조정)로 가져와 기존 `os.OpenRoot`·Hard Denylist·`AGENTS.md`/`CLAUDE.md` 규칙 인식 위에서 **Read-Only**로 분석합니다(원격 commit/push 기능 없음).
    - **3단 환경 진단 & 안전 인증 분기 (`Settings > Git`)**: 시스템 `git.exe`, `gh`/`glab` CLI(토큰 평문 조회 없이 인증 상태만 진단), Vault v2 DPAPI 자체 PAT(`git:pat:<host>`) 및 지정 SSH 개인키를 3단 신호등으로 진단하며, 자체 PAT는 URL/명령줄/임시 파일에 남기지 않고 일회성 `GIT_ASKPASS` Loopback IPC로만 전달합니다.
    - **SSH TOFU & 원격 Hand-off 분리**: `StrictHostKeyChecking=yes` + `known_hosts` TOFU 공개키 지문 확인 모달을 제공하며, 원격 저장소에서 생성한 Hand-off 문서는 클론 레포를 오염시키지 않고 `%LOCALAPPDATA%\CodeMentor\remote_handoffs\<workspaceHash>\`에 분리 보관됩니다(`HandoffDrawer` `[폴더 열기]` 지원). 상단 스트립에서 `[↻]` 수동 동기화(열린 세션 Prefix 캐시 유지) 및 원격 브랜치 팝오버 전환이 가능합니다.
11. **Agent Browser 라이브 웹 · 로컬 프리뷰 멀티모달 그라운딩 (`v0.8.0`)**
    - 무거운 Chromium 번들링 없이 시스템에 설치된 Edge/Chrome을 `--headless=new` 격리 프로필(`%LOCALAPPDATA%\CodeMentor\browser_tmp\`)로 구동하고 Go 루프백 강제 프록시(IP-pinned `DialContext`로 DNS Rebinding 차단) + CDP `Fetch.enable` **2중 `RISK-12` 게이트**로 보호합니다.
    - **재시작 시 항상 `OFF`(Fail-Closed)**로 시작하며 **외부 웹 (`external_web`: `https://` 공인 IP 및 기본 사용자·웹검색 출처 제한)** 과 **로컬 프리뷰 (`local_preview`: 사용자가 명시 테스트·승인한 단일 `http://localhost|127.0.0.1:<port>` 전용, 타 로컬 포트·사설 IP·메타데이터 차단)** 를 상호 배타적으로 전환합니다.
    - `POST`/`PUT`/`PATCH`/`DELETE`·다운로드·다이얼로그를 전면 차단하고, AI는 `browser_open`, `browser_snapshot`(`<= 24 KiB`), `browser_screenshot`(Vision 모델 전용 `<= 2 MiB`), `browser_console_network`(`<= 16 KiB` + `SecretRedactor`), `browser_interact`(`scroll`/`viewport`/`click_safe`)만 실행합니다. 스크린샷은 메모리 링 버퍼(`20`장)에서만 지연 프리뷰·확대·저장되며 세션 JSON에는 `0B` 메타데이터만 보관됩니다.

---

## 설치 및 실행 (Windows 10 / 11)

### 방법 1: 빌드된 실행 파일 다운로드 (권장)
1. [GitHub Releases](https://github.com/Yupkidangju/codementor/releases)에서 아키텍처에 맞는 단일 실행 파일을 내려받습니다.
   - 일반 Windows PC: `CodeMentor-windows-amd64.exe`
   - Snapdragon 등 Windows on ARM: `CodeMentor-windows-arm64.exe`
2. 별도 설치 프로그램 없이 원하는 폴더에 두고 바로 실행합니다.
   - *요구 사항*: **Microsoft Edge WebView2 Runtime** (Windows 11 기본 내장, Windows 10에서 미설치 시 Microsoft 공식 런타임 설치 필요)

### 방법 2: 소스에서 직접 빌드 및 실행
#### 사전 준비
- **Go `1.26+`** (`go version`)
- **Node.js `^22.22.2 || ^24.15.0 || >=26.0.0` (권장 `24.15.0+`) & npm** (`node -v`) — `jsdom@31`·`mermaid@12`·`--experimental-strip-types` 실행 기준
- **Wails v3 CLI `v3.1.0`**:
  ```powershell
  go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
  ```
  (`%USERPROFILE%\go\bin`을 사용자 `PATH`에 포함하세요.)
- *(선택)* **MinGW-w64 `gcc` (UCRT, x86_64)**: 일반 빌드(`CGO_ENABLED=0`)에는 필요하지 않으며, `.\build.ps1 -Race` 데이터 경합 테스트를 실행할 때만 필요합니다.

#### 빌드 및 실행 명령 (PowerShell)
```powershell
git clone https://github.com/Yupkidangju/codementor.git
cd codementor

# 전체 검증(svelte-check, npm test, vite build, go vet, go test) 후 bin\CodeMentor.exe 생성
.\build.ps1

# 빌드 완료 후 바로 앱 실행
.\build.ps1 -Run

# 이전 빌드 산출물 정리 후 빠른 재빌드 (테스트 생략)
.\build.ps1 -Clean -SkipTests

# Windows ARM64 크로스 빌드
.\build.ps1 -Arch arm64 -SkipTests

# 데이터 경합 검사 포함 전체 빌드 (gcc 설치 시)
.\build.ps1 -Race

# 개발 모드(핫 리로드 창) 실행
wails3 dev
```

빌드가 끝나면 `bin\CodeMentor.exe` 단일 실행 파일이 생성됩니다.

---

## 빠른 시작 가이드

1. **API 키 등록 및 모델·검색·스킬·브라우저 선택**: 우측 도킹 패널(컴팩트 창에서는 상단)의 **`설정`** 탭(`모델` / `검색` / `스킬` / `Git` / `브라우저` / `일반`)을 열어 Gemini, Anthropic 또는 OpenAI 호환(로컬 서버 포함) API 키를 입력·저장한 뒤 **모델 불러오기**를 눌러 사용할 모델과 기본 추론 수준을 저장합니다. 최신 공식 문서·라이브러리 검색이 필요할 때는 `검색` 탭 최상단의 **1단계 · 검색엔진 API 키 등록**에서 `Exa`·`Tavily`·`Brave`·`Serper`·`Firecrawl` 중 원하는 무료 티어 엔진 키를 등록(`연결 테스트` 지원)하고 상단 **`검색`** 드롭다운(`⚙ 검색 키 설정…` 바로가기 포함)으로 언제든 켜고 전환할 수 있습니다. 라이브 웹(`external_web`)이나 로컬 개발 서버(`local_preview`) 화면·DOM/콘솔·네트워크 점검이 필요할 때는 상단 **`브라우저`** 팝오버에서 모드를 선택해 연결하세요(재시작 및 워크스페이스 전환 시 항상 `OFF`로 복귀). 반복 코드 리뷰/감사 절차는 `스킬` 탭에서 `[+ AI로 스킬 만들기]` 또는 기존 `SKILL.md` 불러오기로 등록한 뒤 **`스킬`** 팝오버나 `/스킬` 자동완성으로 턴에 즉시 반영할 수 있으며, 원격 GitHub/GitLab 저장소를 열려면 `Git` 탭에서 환경 진단·호스트별 CLI/자체 PAT·SSH 설정을 확인하세요.
2. **로컬 폴더 또는 원격 레포 열기**: 상단 `로컬 폴더` / `원격 레포` (또는 연결 후 `[열기 ▾]`) 메뉴에서 로컬 디렉터리나 원격 Git 저장소 URL을 열 수 있습니다(기존 파일과 원격 저장소는 절대 수정되지 않음). 로컬 폴더를 열면 이후 재실행 시 유효할 때 자동 재연결되며, 폴더가 소실되거나 연결 `해제`를 누르면 `"연결된 폴더 없음"` 빈 상태로 깔끔하게 시작합니다. 원격 레포는 상단 `⎇ branch@sha ▾` 팝오버와 `[↻]` 버튼으로 브랜치 전환 및 수동 동기화를 할 수 있습니다.
3. **대화 및 Hand-off 정리**:
   - 일반 질문·설계 검토를 진행하고, 특정 파일을 집중 점검하려면 입력창에 `@`를 입력하거나 **`파일`** 패널(드로어)에서 파일(코드·문서·이미지·미디어)을 첨부하세요.
   - 대화 내용을 정리해 남기고 싶을 때는 *"이 내용을 handoff 문서로 저장해줘"*라고 요청하거나, 입력창의 `Hand-off 쓰기` 토글(해당 1턴 전용 명시 승인, 전송 후 자동 해제) 또는 답변 하단 `Hand-off 초안 ↗` 버튼을 이용해 `<폴더>\_codementor_handoff\`에 저장하세요. (`문서` 탭의 미저장 초안은 다른 우측 탭 이동·`◫` 패널 접기 중에도 메모리에 유지되며 탭에 `•` 점으로 표시됩니다.)

---

## 로컬 데이터 저장 경로

- **앱 설정·암호화 키·프롬프트·스킬·원격 캐시·세션·로그**: `%LOCALAPPDATA%\CodeMentor\` (`vault.bin`, `config.json`, `prompt_profiles.json`, `model_cache.json`, `handoff_registry.json`, `known_hosts`, `skills/`, `repos/`, `remote_handoffs/`, `sessions/`, `logs/`, `browser_tmp/` — 브라우저 종료/해제 시 즉시 삭제)
- **Hand-off 문서 출력**: 로컬 폴더는 `<선택한 폴더>\_codementor_handoff\YYYY-MM-DD_<slug>.md`, 원격 레포는 `%LOCALAPPDATA%\CodeMentor\remote_handoffs\<workspaceHash>\YYYY-MM-DD_<slug>.md` (원격 클론 캐시 무오염)

---

## 설계 및 감사 문서

| 문서 | 설명 |
| --- | --- |
| [BUILD_GUIDE.md](BUILD_GUIDE.md) | Windows 개발 환경 구성, `build.ps1` 옵션, 패키징 절차 상세 |
| [spec.md](spec.md) | 마스터 시스템 명세 (보안 경계, Wails 바인딩 계약, 토큰/예산 수식) |
| [designs.md](designs.md) | 와이드 워크벤치(`>= 1024px`)·컴팩트 폴백(`< 1024px`) 스위스 UI 디자인 토큰 및 드로어 UX 규격 |
| [DESIGN_DECISIONS.md](DESIGN_DECISIONS.md) | 아키텍처 및 보안 결정 기록 (`ADR-001` ~ `ADR-022`) |
| [IMPLEMENTATION_SUMMARY.md](IMPLEMENTATION_SUMMARY.md) | 모듈 구조, 알고리즘 요약, 검증 증빙 |
| [docs/audit/remediation_1.md](docs/audit/remediation_1.md) | 제1차 독립 감사 시정 및 재감사 보고서 |
| [docs/audit/remediation_2.md](docs/audit/remediation_2.md) | 제2차 독립 감사(`0.3.0`) 시정 및 WebView2 재감사 보고서 |
| [docs/audit/remediation_3.md](docs/audit/remediation_3.md) | 제3차 독립 감사(`0.3.0`) 시정 및 14개 반례·WebView2 재감사 보고서 |
| [docs/audit/remediation_4.md](docs/audit/remediation_4.md) | 제4차 독립 감사(`0.3.0`) 시정(Option A 포함) 및 17개 반례·WebView2 재감사 보고서 |
| [docs/audit/remediation_5.md](docs/audit/remediation_5.md) | 제5차 전체 감사·작업 폴더 자동 복원/명료화 시정 및 17개 반례·`-race` 재검증 보고서 |
| [docs/audit/remediation_16.md](docs/audit/remediation_16.md) · [docs/multi_audit/1/remediation_1.md](docs/multi_audit/1/remediation_1.md) | 제6차~제16차 감사 시정 기록(`docs/audit/remediation_6.md`~`16.md`) 및 제1차 멀티 감사 시정 보고서 |
| [CHANGELOG.md](CHANGELOG.md) | 버전별 변경 이력 |
| [LICENSE](LICENSE) | Apache License 2.0 전문 |

---

## 라이선스

Copyright 2026 yupkidangju@gmail.com  
Licensed under the **Apache License, Version 2.0**. 자세한 내용은 [LICENSE](LICENSE) 파일을 참고하세요.
