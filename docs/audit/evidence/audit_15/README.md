# CodeMentor 제15차 감사 증거

기준: `56723aef59dc092cdb9e6977015c2f3ea28f910a`, 2026-12-02 KST, v0.8.1.

최종 판단·심각도·증거 범위는 상위 `audit_report_15.md`를 따른다. `reviews/`의 하위 감사 로컬 ID는 최종 ID와 다를 수 있다.

## 구성

- `evidence/`: 이번 실행 결과, 환경, 파일 해시. 기존 검사 성공과 새 결함 재현을 구분한다.
- `probes/`: 원본 실행에 사용한 코드와 이식용 wrapper. 테스트들은 합성 임시 자료만 만든다.
- `reviews/`: 영역별 독립 검토 기록.
- `ui/`: 사용자 제공 원본 화면, 제안 B의 패치·미리보기·manifest. 원본 제품에 적용하지 않았다.
- `manifest.json`: 전달 파일별 SHA-256. manifest 자신의 해시는 포함하지 않는다.

## 결과를 읽는 방법

1. 기존 Go race·Svelte·프런트엔드 회귀는 PASS다. 이는 전체 앱 무결성을 증명하지 않는다.
2. 스킬·DOCX 보존 프로브는 **올바른 보존 조건을 assertion**하여 현재 코드에서 FAIL한다.
3. CDP 프로브는 타이밍 관찰용이다. 자체 PASS 여부보다 `AUDIT_CDP_BURST`의 failed 값을 본다.
4. 작업공간 프로브는 JSON 관찰용이며 exit 0이 제품 보호 정책 PASS라는 뜻은 아니다.
5. 프런트엔드 논리 프로브의 `reproduced:true`는 지적 동작이 재현됐다는 뜻이다. IPC와 키 이벤트는 합성이며 실제 창 클릭이나 IME 입력이 아니다.
6. UI HTML은 실제 컴포넌트 소스를 컴파일하고 서비스 bridge만 합성 처리했다. 기능 저장·계정 연결·외부 API는 실행하지 않는다. native WebView2 실사용 및 픽셀 합격을 주장하지 않는다.

## 재현 — 별도 작업 사본에서만 실행

현재 사용 중인 원본 프로젝트나 사용자 스킬 자료에 재현 입력을 넣지 않는다. 코드 사본과 개발 도구가 준비된 Windows 환경을 사용한다. 이 작업은 적용 패치가 아니며, 프로브를 제품 소스로 커밋하라는 뜻도 아니다.

### Go 제품 함수

격리 사본 루트 기준으로 다음처럼 파일을 놓는다.

| 동봉 파일 | 사본 내 목적지 |
| --- | --- |
| `backend_workspace_probe.go` | `cmd/audit15_workspace_probe/main.go` |
| `backend_cdp_probe_test.go` | `internal/browser/audit15_cdp_test.go` |
| `audit_math_docx_test.go` | `internal/export/audit15_math_test.go` |
| `audit_skill_resources_test.go` | `internal/skills/audit15_resource_test.go` |

```powershell
go test -p=1 -parallel=1 -count=1 -run '^(TestAudit15|TestAuditCDPFetchBurst)' -v ./internal/export ./internal/skills ./internal/browser
go run ./cmd/audit15_workspace_probe
```

Git가 PATH에 있어야 비교 프로브가 동작한다. 실제 서비스 키는 필요하지 않다. `_test.go` 프로브는 `t.TempDir()`를 쓰고 작업공간 프로브는 자신이 만든 임시 저장소만 제거한다. CDP fixture는 loopback WebSocket을 쓴다.

### 프런트엔드 함수

원래 실행한 `frontend_probes.mjs`와 `audit_math_probe.mjs`는 감사 당시 scratch 경로를 보존한다. 재실행에는 인수로 사본 경로와 결과 디렉터리를 받는 다음 wrapper를 사용한다. wrapper는 경로·결과 출력 위치만 이식했으며 추출되는 제품 함수는 동일하다.

```powershell
node --experimental-strip-types .\probes\replay_frontend.mjs 'D:\path\to\isolated-codementor' 'D:\path\to\results'
node --experimental-strip-types .\probes\replay_math.mjs 'D:\path\to\isolated-codementor' 'D:\path\to\results'
```

Node 24 계열이 필요하다. 함수 추출은 현재 기준 소스의 구조에 맞췄으므로 향후 함수가 이동/이름 변경되면 harness도 그에 맞춰야 한다. 수정 후 `reproduced:false`만 보고 전체 기능 정상으로 판정하지 말고 보고서의 정상 대조 조건을 확인한다.

## UI 제안 적용 전

`ui_improvement_proposal_15.md`에서 변경 범위와 대가를 먼저 검토한다. 제안 B가 선택되면 최신 소스와 패치를 다시 대조하고 디자인 문서에 새 상단 규칙을 기록한다. UI 패치에는 스킬·수식·비동기·보안 finding의 수정이 들어 있지 않다.

```powershell
git apply --check docs/audit/evidence/audit_15/ui/codementor_ui_redesign_proposal.patch
```

위 명령은 적용 가능성만 확인하며 실제 적용하지 않는다. 실행·구현 단계에서 별도 사본에 적용하고 Svelte 검사/빌드 및 Windows 화면을 확인한다.

## 최종 ID와 하위 감사 ID

| 최종 ID | 하위 ID |
| --- | --- |
| A15-DBG-001 | AIE-F001 + FE-XP-001 / FE-PROBE-05 |
| FIN-F012 Re-audit #1 | AIE-F002 |
| A15-SEC-001 | B01 |
| A15-SEC-002 | B02 |
| A15-DBG-005 | B03 |
| A15-DBG-002 | FE-DBG-001 / FE-PROBE-01,02,06 |
| A15-DBG-003 | FE-DBG-002 / FE-PROBE-04 |
| A15-DBG-004 | FE-DBG-003 / FE-PROBE-03 |
| A15-IMP-001 | FE-IMP-001 + 사용자 화면/리디자인 요청 |
| A15-IMP-002 | 빌드 환경·서비스/이벤트 문서 추가 대조 |
