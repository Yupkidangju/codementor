# CodeMentor Build & Scaffolding Guide (`BUILD_GUIDE.md`)

**문서 버전:** `0.8.2`  
**타깃 플랫폼:** Windows 10 / 11 (`windows/amd64`, `windows/arm64`)

---

## 1. 사전 요구사항 (Prerequisites)

2026-12-02 로컬 환경 점검 결과 및 필수 도구 목록:

| 도구 | 최소 요구 버전 | 현재 로컬 상태 | 설치 / 확인 방법 |
| --- | --- | --- | --- |
| **Go** | `1.26+` | `go1.27.1 windows/amd64` (충족) | `go version` |
| **Node.js & npm** | `^22.22.2 \|\| ^24.15.0 \|\| >=26.0.0` (권장 `24.15.0+`) | `v24.22.1` (충족) | `node -v` |
| **Edge WebView2 Runtime** | Evergreen Runtime | Windows 11 기본 내장 | `wails3 doctor`로 확인 |
| **Wails v3 CLI (`wails3`)** | `v3.1.0` | `v3.1.0` 고정 (`go.mod`/CI 일치) | `go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0` |
| **Git for Windows (`git.exe` / `ssh-keyscan.exe`)** | `2.40+` (원격 레포 사용 시) | 시스템 PATH 또는 `C:\Program Files\Git\` | `git --version` (미설치 시에도 로컬 폴더 분석·검색·스킬은 정상 동작) |
| **GitHub/GitLab CLI (`gh`/`glab`, 선택)** | 최신 권장 | 선택 사항 | `gh auth status` / `glab auth status` (미설치 시 Vault PAT·SSH 키 분기) |
| **Edge / Chrome (PDF 저장 & Agent Browser, 선택)** | Chromium 112+ | 시스템 설치 자동 탐지 (공용) | 미설치 시에도 Pure-Go `.docx`/`.png`/`.jpg` 및 `#codementor-print-stage` 인쇄 PDF 폴백 동작; `Settings > 브라우저`에서 커스텀 경로 공유 가능 |
| **MinGW-w64 `gcc` (`-Race`용 선택)** | GCC UCRT x86_64 | WinLibs `15.3.0` (`C:\LocalDev\tools\mingw64\bin`) | 일반 빌드(`CGO_ENABLED=0`)에는 불필요; `-Race` 사용 시 필요 |

### `wails3` 설치 및 PATH 검증 (PowerShell)
```powershell
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
$env:PATH -split ';' | Where-Object { $_ -like '*\go\bin' }
wails3 doctor
```
*참고: `%USERPROFILE%\go\bin`이 시스템 PATH에 없으면 사용자 환경 변수 `PATH`에 추가한다.*

---

## 2. 안전한 Brownfield 스캐폴딩 절차 (Safe Scaffolding Procedure)

현재 `D:\go\CodeMentor` 루트에는 보호 문서(`AGENTS.md`, `AI_*_STANDARD.md`, `spec.md`, `designs.md`, `DESIGN_DECISIONS.md`, `IMPLEMENTATION_SUMMARY.md`, `BUILD_GUIDE.md`, `audit_roadmap.md`, `README.md`, `CHANGELOG.md`)가 이미 존재한다.  
`AGENTS.md` Section 3.3에 따라 **루트에서 직접 `wails3 init`을 덮어쓰기 모드로 실행하지 않고, 임시 디렉터리에서 생성 후 비충돌(No-Clobber) 병합**을 수행한다.

```powershell
# 1. 임시 스캐폴드 디렉터리 생성 (작업 완료 후 검증 삭제용)
$tempRoot = "D:\go\_codementor_scaffold_tmp"
New-Item -ItemType Directory -Path $tempRoot -Force | Out-Null
Set-Location $tempRoot

# 2. Wails v3 + Svelte-TS 템플릿 스캐폴딩 (Svelte 5 사용)
wails3 init -n CodeMentor -t svelte-ts

# 3. 충돌 검사: 대상 루트(D:\go\CodeMentor)의 기존 .md/.gitignore 등과 겹치는 파일 확인
$targetRoot = "D:\go\CodeMentor"
Get-ChildItem -Recurse -File | ForEach-Object {
    $rel = $_.FullName.Substring($tempRoot.Length + 1)
    if (Test-Path (Join-Path $targetRoot $rel)) {
        Write-Warning "CONFLICT: $rel"
    }
}

# 4. 비충돌 파일만 복사 (기존 보호 문서 절대 덮어쓰지 않음)
Get-ChildItem -Force | Where-Object { $_.Name -ne "README.md" -and $_.Name -ne "CHANGELOG.md" } | ForEach-Object {
    Copy-Item $_.FullName -Destination $targetRoot -Recurse -Force:$false -ErrorAction SilentlyContinue
}

# 5. 경로 검증 후 임시 디렉터리 정리
Set-Location $targetRoot
if ($tempRoot -eq "D:\go\_codementor_scaffold_tmp") {
    Remove-Item -Recurse -Force $tempRoot
}
```

---

## 3. 런타임 산출물 및 데이터 경로 (Runtime Output Paths)

| 구분 | 경로 | 설명 |
| --- | --- | --- |
| 개발용/빌드 바이너리 | `D:\go\CodeMentor\bin\CodeMentor.exe` | 프론트엔드가 `go:embed`된 단일 실행 파일 |
| 자동 생성 TS 바인딩 | `D:\go\CodeMentor\frontend\bindings\` | `wails3 generate bindings` 산출물 |
| 프론트엔드 정적 번들 | `D:\go\CodeMentor\frontend\dist\` | `vite build` 산출물 (`main.go`에서 임베드) |
| 앱 로컬 영속 데이터 | `%LOCALAPPDATA%\CodeMentor\` | `vault.bin` (v2), `config.json`, `model_cache.json`, `prompt_profiles.json`, `handoff_registry.json`, `known_hosts`, `sessions/`, `logs/`, `skills/`, `repos/`, `remote_handoffs/`, `tmp_export/`(PDF 일시 변환 후 즉시 삭제), `browser_tmp/`(Headless 브라우저 격리 프로필 · 종료 시 즉시 삭제) |
| Hand-off 출력 경로 (로컬) | `<선택폴더>\_codementor_handoff\YYYY-MM-DD_<slug>.md` | 첫 문서 생성 시 지연 생성 |
| Hand-off 출력 경로 (원격) | `%LOCALAPPDATA%\CodeMentor\remote_handoffs\<wsHash>\` | 원격 레포 클론 캐시와 분리 보관 |

---

## 4. 엔트리 파일 및 핵심 설정 예시 (Entry-File Wiring)

### 4.1 `main.go` (Wails v3 엔트리포인트)
```go
package main

import (
	"embed"
	"log"
	"os"

	"codementor/internal/app"
	"codementor/internal/gitremote"
	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	if os.Getenv("CODEMENTOR_ASKPASS_MODE") == "1" {
		os.Exit(gitremote.RunAskPassClient(os.Args[1:]))
	}

	runtimeDeps, err := app.Bootstrap()
	if err != nil {
		log.Fatalf("bootstrap failed: %v", err)
	}

	wailsApp := application.New(application.Options{
		Name:        "CodeMentor",
		Description: "Zero-Edit Workspace AI Advisor",
		Services: []application.Service{
			application.NewService(runtimeDeps.WorkspaceService),
			application.NewService(runtimeDeps.ConfigSecretService),
			application.NewService(runtimeDeps.SearchService),
			application.NewService(runtimeDeps.SkillService),
			application.NewService(runtimeDeps.GitService),
			application.NewService(runtimeDeps.ChatService),
			application.NewService(runtimeDeps.HandoffService),
			application.NewService(runtimeDeps.WindowService),
			application.NewService(runtimeDeps.ExportService),
			application.NewService(runtimeDeps.BrowserService),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		OnShutdown: func() {
			runtimeDeps.Shutdown()
		},
	})

	mainWin := wailsApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "CodeMentor",
		Width:            420,
		Height:           680,
		MinWidth:         360,
		MinHeight:        540,
		AlwaysOnTop:      runtimeDeps.InitialAlwaysOnTop(),
		EnableFileDrop:   false,
		BackgroundColour: application.NewRGB(246, 247, 248),
		URL:              "/",
	})
	runtimeDeps.AttachApp(wailsApp, mainWin)

	if err := wailsApp.Run(); err != nil {
		log.Fatal(err)
	}
}
```

### 4.2 `build/config.yml` 및 `Taskfile.yml` 핵심 구성
```yaml
# build/config.yml
version: '3'
info:
  companyName: "CodeMentor"
  productName: "CodeMentor"
  productIdentifier: "dev.codementor.app"
  description: "Zero-Edit Workspace AI Advisor"
  copyright: "(c) 2026, CodeMentor"
  comments: "Zero-Edit Workspace AI Advisor"
  version: "0.8.2"
```

```yaml
# Taskfile.yml (핵심 변수 및 태스크)
version: '3'
vars:
  APP_NAME: "CodeMentor"
  BIN_DIR: "bin"
  PACKAGE_MANAGER: '{{.PACKAGE_MANAGER | default "npm"}}'
  VITE_PORT: '{{.WAILS_VITE_PORT | default 9245}}'
tasks:
  build:
    cmds:
      - task: "{{.GOOS}}:build"
  dev:
    cmds:
      - wails3 dev -config ./build/config.yml -port {{.VITE_PORT}}
```

### 4.3 `frontend/package.json` 필수 스크립트 (Vite 기본 포트 `9245`)
```json
{
  "name": "frontend",
  "private": true,
  "version": "0.8.2",
  "engines": {
    "node": "^22.22.2 || ^24.15.0 || >=26.0.0"
  },
  "type": "module",
  "scripts": {
    "dev": "vite",
    "build:dev": "vite build --minify false --mode development",
    "build": "vite build --mode production",
    "preview": "vite preview",
    "check": "svelte-check --tsconfig ./tsconfig.json",
    "test": "node --experimental-strip-types ./scripts/test-markdown.mjs && node --experimental-strip-types ./scripts/test-skill-markdown.mjs && node --experimental-strip-types ./scripts/test-clipboard.mjs && node --experimental-strip-types ./scripts/test-export.mjs && node --experimental-strip-types ./scripts/test-browser-ui.mjs && node --experimental-strip-types ./scripts/test-mermaid-repair.mjs && node --experimental-strip-types ./scripts/test-async-state.mjs"
  }
}
```

### 4.4 프론트엔드 바인딩 및 보안/이벤트 연결 예시 (`frontend/src/lib/bridge.ts`)
```ts
import { Events } from "@wailsio/runtime";
import * as WorkspaceService from "../../bindings/codementor/internal/app/workspaceservice";
import * as ConfigSecretService from "../../bindings/codementor/internal/app/configsecretservice";
import * as SearchService from "../../bindings/codementor/internal/app/searchservice";
import * as SkillService from "../../bindings/codementor/internal/app/skillservice";
import * as GitService from "../../bindings/codementor/internal/app/gitservice";
import * as ChatService from "../../bindings/codementor/internal/app/chatservice";
import * as HandoffService from "../../bindings/codementor/internal/app/handoffservice";
import * as WindowService from "../../bindings/codementor/internal/app/windowservice";
import * as ExportService from "../../bindings/codementor/internal/app/exportservice";
import * as BrowserService from "../../bindings/codementor/internal/app/browserservice";

export const bridge = {
  workspace: WorkspaceService,
  config: ConfigSecretService,
  search: SearchService,
  skill: SkillService,
  git: GitService,
  chat: ChatService,
  handoff: HandoffService,
  window: WindowService,
  export: ExportService,
  browser: BrowserService,
};

// Go 백엔드가 발행하는 스트리밍·상태 이벤트 구독 (총 17개 이벤트 채널)
export function subscribeChatEvents(handlers: {
  onState: (payload: unknown) => void;
  onDelta: (payload: unknown) => void;
  onThoughtDelta: (payload: unknown) => void;
  onToolRead: (payload: unknown) => void;
  onSearchRead: (payload: unknown) => void;
  onSkillRead: (payload: unknown) => void;
  onSkillDraft: (payload: unknown) => void;
  onHandoffAction: (payload: unknown) => void;
  onBrowserRead: (payload: unknown) => void;
  onDone: (payload: unknown) => void;
  onError: (payload: unknown) => void;
  onMediaStatus: (payload: unknown) => void;
}) {
  const unsubs = [
    Events.On("codementor:chat:state", (ev) => handlers.onState(ev.data)),
    Events.On("codementor:chat:delta", (ev) => handlers.onDelta(ev.data)),
    Events.On("codementor:chat:thought_delta", (ev) => handlers.onThoughtDelta(ev.data)),
    Events.On("codementor:chat:tool_read", (ev) => handlers.onToolRead(ev.data)),
    Events.On("codementor:chat:search_read", (ev) => handlers.onSearchRead(ev.data)),
    Events.On("codementor:chat:skill_read", (ev) => handlers.onSkillRead(ev.data)),
    Events.On("codementor:chat:skill_draft", (ev) => handlers.onSkillDraft(ev.data)),
    Events.On("codementor:chat:handoff_action", (ev) => handlers.onHandoffAction(ev.data)),
    Events.On("codementor:chat:browser_read", (ev) => handlers.onBrowserRead(ev.data)),
    Events.On("codementor:chat:done", (ev) => handlers.onDone(ev.data)),
    Events.On("codementor:chat:error", (ev) => handlers.onError(ev.data)),
    Events.On("codementor:media:status", (ev) => handlers.onMediaStatus(ev.data)),
  ];
  return () => unsubs.forEach((off) => off());
}
// 별도 앱 이벤트: codementor:workspace:updated, codementor:handoff:updated, codementor:skills:updated, codementor:git:progress, codementor:browser:status
```

### 4.5 API 키 보안 옵션 코드 예시 (`internal/secret/dpapi_windows.go` & `internal/llm/http_client.go`)
```go
// 1. Windows DPAPI (Current User + CRYPTPROTECT_UI_FORBIDDEN + App Entropy)
//    LOCAL_MACHINE 플래그는 절대 사용하지 않는다.
func protectWithDPAPI(plain []byte, entropy []byte) ([]byte, error) {
    // crypt32.dll CryptProtectData(dataIn, nil, entropyBlob, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &dataOut)
    // 반환 전 windows.LocalFree(uintptr(unsafe.Pointer(dataOut.pbData))) 필수
    ...
}

// 2. Gemini 요청 시 반드시 x-goog-api-key 헤더 사용 (URL ?key= 쿼리 금지)
//    리다이렉트 시 인증 헤더 제거
func newSecureHTTPClient() *http.Client {
    return &http.Client{
        Transport: &http.Transport{
            TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
        },
        CheckRedirect: func(req *http.Request, via []*http.Request) error {
            if len(via) > 0 && req.URL.Host != via[0].URL.Host {
                req.Header.Del("Authorization")
                req.Header.Del("x-api-key")
                req.Header.Del("x-goog-api-key")
            }
            if len(via) >= 5 {
                return errors.New("stopped after 5 redirects")
            }
            return nil
        },
    }
}
```

---

## 5. 최초 실행 및 빌드 검증 명령 (First-Run & Build Commands)

### 5.1 통합 빌드 스크립트 (`build.ps1`)
루트 디렉터리에 제공된 PowerShell 스크립트([build.ps1](build.ps1))로 도구 점검 → 버전 정합성 확인 → 프론트엔드 검사(`npm run check`) → Go 정적 검사(`go vet`) → Go 테스트(`go test`) → `wails3` 단일 EXE 빌드 및 `VersionInfo`/SHA-256 검증을 한 번에 실행할 수 있습니다.

```powershell
# 전체 검사 + 테스트 + 프로덕션 단일 EXE 빌드 (기본값: amd64)
.\build.ps1

# 클린 빌드 및 빠른 패키징(테스트 생략)
.\build.ps1 -Clean -SkipTests

# 빌드 후 바로 실행
.\build.ps1 -Run

# 개발 태그 빌드 또는 ARM64 타깃 지정
.\build.ps1 -Dev -SkipTests
.\build.ps1 -Arch arm64 -SkipTests

# CGO Race Detector 활성화 테스트 포함 (PATH에 gcc 필요)
.\build.ps1 -Race
```

### 5.2 수동 개별 명령
```powershell
# 1. 프론트엔드 의존성 설치 및 타입 검증
Set-Location D:\go\CodeMentor\frontend
npm install
npm run check
npm run build

# 2. 루트 복귀 후 Wails 바인딩 생성 및 Go 테스트
Set-Location D:\go\CodeMentor
wails3 generate bindings -clean=true -ts -i
go vet ./...
go test -race -count=1 ./internal/...
go test -count=1 ./...

# 3. 개발 모드 실행 (핫 리로드 창 기동 확인)
wails3 dev

# 4. 프로덕션 단일 실행 파일 빌드
wails3 build
```

---

## 6. 빌드 산출물 점검 및 배포 전 체크리스트

### 6.1 산출물 점검
- `D:\go\CodeMentor\bin\CodeMentor.exe` 파일이 생성되었는가?
- `CodeMentor.exe`를 프로젝트 루트와 무관한 별도 폴더로 복사해 단독 실행해도 WebView2 UI가 정상 렌더링되는가?

### 6.2 배포 전 체크리스트
- [x] `.\build.ps1 -Clean` (`npm run check`, `npm test`, `npm run build`, `go vet ./...`, `go test -count=1 ./internal/...`, `wails3 build`) 및 `CGO_ENABLED=1 go test -race -count=1 ./internal/...` 전체 통과 (`2026-12-01` · `v0.8.0` / `v0.8.1` 기준 이력)
- [x] `frontend/npm run check`, `npm test` 및 `npm run build` 오류 0건 (`2026-12-01` · `v0.8.0`/`v0.8.1` 기준; `v0.8.1` + 감사 15 시정분 재검증 결과는 `docs/audit/remediation_15.md` 참조)
- [x] 코드베이스 내 정적 모델 목록 배열(Zero-Hardcoding 위반) 0건 확인
- [x] 프로덕션 코드베이스 내 `?key=` 쿼리 스트링 인증 패턴 0건 확인 (`redactor`/테스트 제외)
- [x] 테스트 후 생성된 임시 폴더(`_codementor_reaudit_tmp`, `_mingw_download_tmp`) 정리 완료 확인
- [ ] 가시적 Windows 데스크톱 창에서 WebView2 UI·실제 외부 API 키 라이브 E2E 최종 확인
