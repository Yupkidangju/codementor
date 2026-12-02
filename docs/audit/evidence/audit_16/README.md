# CodeMentor 감사16 증거와 재현 방법

대상은 `D:\go\codementor`, HEAD `56723aef59dc092cdb9e6977015c2f3ea28f910a`에 적용된 미커밋 시정이다. `results/DELTA_MANIFEST.json`은 2026-12-02 13:41:38 KST의 최신 변경/신규 41개 파일을 식별한다. HEAD만으로 소스 동일성을 가정하지 않는다.

통합 판단은 `../../audit_report_16.md`에 있다. 이 폴더는 원본 소스 패치가 아니라 감사 자료다. 제품 파일, 실제 스킬/세션, API 키를 변경하거나 실제 외부 모델 요청을 보내지 않는다.

## 1. 자료 구분

- `results/`: 원격 Windows 로그의 읽기용 UTF-8 정규화본, 로컬 Node 관측 JSON, 입력·바이너리·무결성 기록.
- `windows_raw.zip`: 원격에서 읽은 로그의 정확한 원본 바이트. PowerShell UTF-16 및 BOM/CRLF를 보존한다. 원격 SHA-256는 `results/windows_*_manifest.json`에 있다.
- `ui/current-ui-user-screenshot.webp`: 사용자가 재감사 중 제공한 587×623 화면의 원본 바이트. CSS viewport 또는 OS DPI를 의미하지 않는다.
- `analysis/`: 백엔드·프런트엔드·스킬/출력별 독립 검토 기록. 최종 ID와 판정은 통합 보고서를 따른다.
- `probes/`: 실행 당시 원본 프로브와 휴대 가능한 Node 재현본. Go 파일은 `.go.txt`로 보관한다.
- `manifest.json`: 이 증거 묶음의 파일별 SHA-256. 자기 자신과 최종 배포 영수증은 자기참조를 피하기 위해 포함하지 않는다.

## 2. Node 원본 함수 재현

감사 당시 원본 스크립트는 특정 scratch 사본 경로를 사용했다. `replay_*.mjs`는 그 스크립트의 소스 위치와 출력 위치만 명령행 인수로 바꾼 것이다. 함수 본문, 가드, 입력, 완료 순서, assertion은 바꾸지 않았다. `results/portable-replay-verification.json`은 원래 결과와 일치함을 기록한다.

지원되는 Node 환경에서 아래처럼 실행한다. 결과는 별도 감사 임시 폴더에 쓴다. 최신 코드에서 함수 이름·구조가 달라졌다면 추출기를 조정해야 하며, 함수 추출 실패를 제품 계약 위반과 혼동하지 않는다.

```powershell
$auditRepo = 'D:\go\codementor'
$auditEvidence = Join-Path $auditRepo 'docs\audit\evidence\audit_16'
$auditReplay = Join-Path $auditRepo '.task\audit16-replay'
New-Item -ItemType Directory -Path $auditReplay -Force | Out-Null

node --experimental-strip-types "$auditEvidence\probes\replay_frontend.mjs" $auditRepo "$auditReplay\frontend.json"
node --experimental-strip-types "$auditEvidence\probes\replay_skill_ui.mjs" $auditRepo "$auditReplay\skill-ui.json"
node --experimental-strip-types "$auditEvidence\probes\replay_math.mjs" $auditRepo "$auditReplay\math.json"
```

### 결과의 의미

| 재현본 | 해석 |
| --- | --- |
| `replay_frontend.mjs` | 관측 수집 명령이다. exit 0만으로 정상이라고 하지 않는다. `outcomes[].pass`를 본다. 감사16에는 연속 첨부 2순서·Hand-off 추가 입력·전역 Escape가 false였고 다른 대조는 true였다. |
| `replay_skill_ui.mjs` | 기존 목록 2개가 실제 App까지 전달되고 표시 조건이 true인지 검증한다. 감사16 현재 코드에서는 `contractPass:false`, exit 1이며 직접 전달 대조는 true였다. |
| `replay_math.mjs` | 원본 평문 함수의 11개 출력을 기록한다. 원래 네 accent가 plain x로 축소되지 않는지와 분수/근호 대조를 본다. |

이 검사들은 실제 Svelte 함수 본문과 helper를 사용하되 IPC 응답과 키 이벤트를 합성했다. 네이티브 GUI 클릭, 실제 OS IME, WebView layout/초점의 대체가 아니다.

## 3. Go 제품 함수 재현

**서로 다른 package의 `.go` 파일을 `docs/audit` 아래에 그대로 풀어 두지 않는다.** 감사15에서 그 배치가 `go vet ./...`를 방해했으므로 이번 증거는 `.go.txt`다.

실제 감사는 현재 작업 트리의 별도 사본 `D:\go\codementor\.task\audit16-20261202\candidate`에서 수행했다. 새 재감사에서는 수정된 현재 작업 트리를 새 격리 폴더에 복사한 뒤 아래 대응으로 `.go.txt`를 `.go`로 복사한다. 원본 제품 package에 직접 넣지 않는다. 사본 생성 시 기존 `.task`, `node_modules`, 과거 감사 증거를 재귀적으로 다시 복사하지 않도록 범위를 확인한다.

| 증거 파일 | 격리 사본 안의 위치 |
| --- | --- |
| `audit_skill_resources_test.go.txt` | `internal/skills/audit16_preserve_probe_test.go` |
| `reaudit16_skill_contract_test.go.txt` | `internal/skills/audit16_contract_probe_test.go` |
| `audit_math_docx_test.go.txt` | `internal/export/audit16_math_probe_test.go` |
| `reaudit16_cdp_probe_test.go.txt` | `internal/browser/audit16_cdp_probe_test.go` |
| `reaudit16_workspace_probe.go.txt` | `auditprobes/workspace/main.go` |
| `reaudit16_basename_probe.go.txt` | `auditprobes/basename/main.go` |

격리 사본의 root에서 실행한다.

```powershell
go test -p=1 -parallel=1 -count=1 -run 'TestAudit(15ExistingSkillEditPreservesResources|15MathAccentPreservation|16SkillResourceMutationContract|16CDPFetchBurst)$' -v ./internal/skills ./internal/export ./internal/browser
go run ./auditprobes/workspace
go run ./auditprobes/basename
```

합성 자료는 Go의 `t.TempDir` 또는 프로브가 만든 OS 임시 폴더에 생성하고 정리한다. 실제 사용자 비밀이나 외부 서버는 사용하지 않는다. CDP는 로컬 `httptest` WebSocket 서버에서 제품 client를 실행한다.

- 첫 test 명령은 보존/정상 완료 기대를 assertion으로 검사한다. 감사16에서는 통과했다.
- workspace/base-name 명령은 **관측 JSON 수집**이다. exit 0은 정상 판정이 아니다. `gitIgnored:true`인데 `readAllowed`, `attachmentAllowed`, `searchListed`, `indexed` 중 true가 있으면 계약 불일치다.
- 감사16의 원래 6개 workspace 경로는 모두 차단됐다. basename 네 경로 중 `deep/report-child.txt` 하나는 Git 제외인데 제품 네 경로가 모두 허용했다.
- CDP의 감사15 원본 프로브는 버그 재현을 PASS로 수집했다. 제공된 감사16 프로브는 16과 17 모두 실패 0을 요구하므로 해석이 다르다.

## 4. 기본 gate 및 빌드

Windows 원본에서 `go vet ./...`, `CGO_ENABLED=1 go test -p=1 -parallel=1 -race -count=1 -json ./internal/...`를 실행했다. 프런트엔드는 원본에서 `npm run check`, `npm test` 및 새 outDir로의 build를 실행했다. native build는 candidate의 새 frontend dist와 Windows `.syso`를 사용하고 원본 EXE를 덮어쓰지 않았다.

```powershell
# candidate/build 에서
wails3 generate syso -arch amd64 -icon windows/icon.ico -manifest windows/wails.exe.manifest -info windows/info.json -out ../wails_windows_amd64.syso

# candidate root 에서
$env:CGO_ENABLED = '0'
$env:GOOS = 'windows'
$env:GOARCH = 'amd64'
go build -tags production -trimpath -buildvcs=false '-ldflags=-w -s -H windowsgui' -o 'D:\go\codementor\.task\audit16-20261202\CodeMentorAuditNative.exe' .
```

현재 사용자 EXE의 SHA-256, 비교용 native EXE의 SHA-256와 일치 여부는 `results/native-build-status.json`을 따른다. 설치 프로그램, 서명, 전체 재설치, 실제 앱 기동·클릭 검사를 했다는 뜻은 아니다.

## 5. 범위와 시정 기준

재현된 원인군, 실제 호출 조건, suggested fix, 좁은 종료 조건은 통합 보고서에 있다. 코드 수정은 코더가 현재 문서와 코드에 다시 대조해 수행한다. 이미 종료한 스킬 보존·수식·CDP·fail-closed 계약을 유지하고, helper 테스트의 성공을 실제 UI 연결 검사와 혼동하지 않는다.
