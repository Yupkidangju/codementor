# CodeMentor 제16차 백엔드·보안 재감사

**부분 감사 판정: HOLD.** 기존 A15 백엔드 3건의 동일 재현 조건은 모두 수정되어 Closed/Verified다. 수정된 matcher에서 하위 경로의 일반 `**` 파일명 패턴을 놓치는 새 회귀 1건을 확인해 A16-SEC-001, Major, Needs Fix로 기록한다. 신규 Critical은 확인하지 않았다.

실행 증거는 2026-12-02 13:56:43 KST의 Windows 격리 사본 결과다. 메인이 원격 SHA-256을 확인해 회수한 `workspace-probes.json`, `basename-probes.json`, `targeted-probes.log`를 본 담당자가 직접 열어 이전 전달 수치와 재대조했다. 기존 6경로·신규 4경로·CDP 16/17 이벤트의 관찰값이 모두 일치했다.

- 작성일: 2026-12-02 KST
- 담당: `/root/reaudit16_backend`
- 제품 원본: `D:\go\codementor`
- 검토 사본: `/workspace/scratch/a00d512de5e1/codementor_snapshot16`
- 소스 식별: HEAD `56723aef59dc092cdb9e6977015c2f3ea28f910a` + 미커밋 시정. 최신 41개 파일의 delta manifest 시각은 `2026-12-02T13:41:38.7767001+09:00`이다.
- manifest: `/workspace/scratch/a00d512de5e1/reaudit16/DELTA_MANIFEST.json`. 메인이 Windows 원본과 SHA-256을 대조해 사본을 구성했다. 본 담당자도 로컬 사본의 delta 41개 파일을 manifest의 SHA-256·바이트 크기와 직접 비교해 불일치 0건을 확인했다.
- 실행 파일 식별(메인 확인): `CodeMentor.exe`, 24,394,240 bytes, SHA-256 `987A8A45DED909BC0DA65EBD47B75EE87658058A36BC6A6BC40D9999E4B19750`.
- 변경: 제품 소스·테스트·설정·사용자 데이터 수정 없음. 감사용 scratch 재현 파일과 본 기록만 작성했다.

## 1. 범위와 검증 방법

제15차 `A15-SEC-001`, `A15-SEC-002`, `A15-DBG-005`의 동일 실패 조건과 대조군을 다시 확인하고, 수정된 matcher·로더·CDP 처리 주변에서 새 회귀를 찾았다. `AGENTS.md`, `AI_AUDIT_DOC_STANDARD.md`의 재감사·Finding·Severity·Gate 기준, 현재 `spec.md:318–320,1345–1346`, `docs/audit/remediation_15.md`의 시정 주장을 소스와 대조했다. 이전 감사 기록은 `audit_backend.md`와 통합 `audit_report_15.md`를 사용했다.

핵심 검토 파일은 `internal/workspace/filter.go`, `scanner.go`, `reader.go`, `root_fs.go`, `workspace_test.go`, `internal/browser/cdp.go`, `browser_test.go`, `manager.go`다. 세션·원격 Git·비밀 저장소의 Go 파일은 각각 5·13·5개를 이전 사본과 바이트 해시 비교했으며 변경이 없었다. 이번에 동일한 별도 검증을 반복해 전체 영역을 재인증한 것으로 보지 않는다.

Windows 실행은 메인이 독립 격리 사본에서 수행한다. 본 담당자는 원격 데스크톱·브라우저 도구를 사용하지 않았다. 기존 6개 워크스페이스 경로와 CDP 16/17 이벤트 대조군에, 새 matcher 분기 회귀의 4개 경로만 추가했다. 실제 API 키·비밀·외부 모델 호출·유료 서비스·실제 계정은 사용하지 않는다.

## 2. 이전 ID별 판정

| 기존 ID | 현재 판정 | 코드 확인 | 실행 확인 |
| --- | --- | --- | --- |
| A15-SEC-001 | **Closed / Verified** | `private/**/hidden.txt`를 0·1·2단계에서 처리하는 segment DP 반영 | 동일 3경로 모두 Git 제외와 read/attach/search/index 차단이 일치 |
| A15-SEC-002 | **Closed / Verified** | 긴 주석 뒤 규칙 보존, cap/파싱 실패 scope 차단, 직접 읽기 조상 검증, WarningSummary 연결 | p255/p256 및 70KB 주석 뒤 파일 모두 네 경로 차단. p256은 상한 초과 이유를 오류에 명시 |
| A15-DBG-005 | **Closed / Verified** | readLoop와 16개 worker 분리, 256개 큐 비차단 전달, 포화 시 오류 반환·연결 취소 | 16/17-event 모두 failed=0, 각각 1ms |

### 2.1 A15-SEC-001 — 중간 globstar 깊이 처리

`filter.go:530–569`의 `matchGitIgnoreSegmentsDP`는 선두·중간 독립 `**` 세그먼트를 0개 이상 경로 요소로 처리한다. 후행 `/**`는 `filter.go:546–550`에서 1개 이상 요소를 요구하므로 부모 디렉터리 자체를 제외하는 후보는 반증했다. 기존 실패 규칙 `private/**/hidden.txt`는 0·1·2단계 모두 이 분기로 처리된다.

현재 `workspace_test.go:960`의 시정 테스트는 기존 세 깊이와 정상 파일·부정 규칙 대조를 포함한다. 테스트 존재와 시정 기록의 PASS 주장은 독립 실행 결과와 구별한다. 실제 동일 재현에서 세 깊이 모두 Git에 의해 제외됐고 네 제품 경로도 차단됐다. 아래 신규 basename 회귀는 이 기존 중간 globstar 재현의 수정과 별도 항목으로 기록한다.

### 2.2 A15-SEC-002 — 불완전한 제외 정책의 차단

`filter.go:189–277`의 파서는 `bufio.Reader`로 주석 행을 건너뛰고 계속 읽는다. 비주석 행 상한과 스트림 오류는 반환되며, `AddScopeChecked`는 실패 scope를 미검증 상태로 기록한다. `scanner.go:98–154`는 파일 수·단일 크기·누적 크기·열기/identity/읽기 오류를 `MarkUnverified`로 연결하고, 실제 읽기는 `limit+1`로 초과를 감지한다. 기존 조용한 규칙 누락과 부분 읽기 채택 경로가 제거됐다.

`scanner.go:159–223`은 직접 경로 접근의 조상 scope를 확인한다. `root_fs.go:307–313,355–362`가 최초 경로와 canonical 경로에서 이 검증 및 matcher를 적용하고, `reader.go:329–339,365–369`는 검색 prefix와 미검증 파일을 차단한다. `scanner.go:364`에서 `WorkspaceSummary.GitIgnoreWarning`이 반환된다. `workspace_test.go:1029` 이후의 시정 테스트는 긴 비주석 행, 257번째 scope, 정상 허용 파일 및 늦게 확인하는 조상 경로를 다룬다.

기존 워크스페이스 공개 API 재현의 실제 결과는 다음과 같다. 모든 행에서 `operationsExecuted=true`, `truncated=false`였고, Git은 해당 파일을 제외했다.

| 기존 재현 | 경로 | 읽기·첨부 | 검색·인덱스 |
| --- | --- | --- | --- |
| globstar, 깊이 0 | `private/hidden.txt` | 모두 차단 | 모두 제외 |
| globstar, 깊이 1 | `private/a/hidden.txt` | 모두 차단 | 모두 제외 |
| globstar, 깊이 2 | `private/a/b/hidden.txt` | 모두 차단 | 모두 제외 |
| scope 256개 대조 | `p255/hidden.txt` | 모두 차단 | 모두 제외 |
| scope 257번째 | `p256/hidden.txt` | 모두 차단 | 모두 제외 |
| 70KB 주석 다음 규칙 | `hidden.txt` | 모두 차단 | 모두 제외 |

p256 오류에는 `.gitignore scope limit (256) exceeded`가 포함됐다. 명시적인 범위 차단을 이전의 조용한 허용과 구별할 수 있다. 512KiB·누적 2MiB의 모든 경계 변형을 새로 실행했다고 확대하지 않는다. 이번 독립 재현은 이전 실제 실패였던 256/257 경계와 긴 주석 대조를 중심으로 한다.

### 2.3 A15-DBG-005 — 응답 루프와 이벤트 worker 분리

`cdp.go:80–94,248–254,282–313`은 고정 worker 16개 및 유한 큐 256개를 사용한다. readLoop는 이벤트 처리용 슬롯을 기다리지 않고 큐에 전달하며, 응답 ID 처리는 계속 같은 소켓 루프에서 수행한다. 포화 상태는 `ErrCDPEventQueueOverflow`로 pending call을 실패시키고 연결을 취소한다(`cdp.go:193–214,310–312`).

기존 감사15 fixture는 실패가 재현되면 PASS하는 증거 수집용 assertion이었다. 이번 `TestAudit16CDPFetchBurst`는 동일 16/17 입력과 700ms handler timeout을 유지하되, 17에서도 실패 응답이 0이어야 PASS하도록 바꿨다. 따라서 이번 PASS는 원래 결함의 재현 여부가 반대로 해석되는 오류가 없다. 제품에 새 테스트를 넣지는 않는다. 실제 결과:

| 이벤트 수 | 정상 완료 | 실패 | 처리 경과 |
| --- | ---: | ---: | ---: |
| 16 | 16 | 0 | 1ms |
| 17 | 17 | 0 | 1ms |

`TestAudit16CDPFetchBurst`는 PASS였다. 이 관측은 loopback CDP fixture의 원래 결함 종료를 지지하며 실제 외부 페이지 전체의 처리 시간 측정은 아니다.

## 3. 신규 확인 — A16-SEC-001

### slash 없는 일반 `**` wildcard가 하위 파일에 적용되지 않는 회귀

- Pass: Security / 구현 정합성
- Area: Workspace `.gitignore` matcher → 직접 읽기·첨부·검색·인덱스
- Severity: **Major**
- Status: **Needs Fix — Windows 실행 재현 확인**
- Owner: Coder, 검증 Auditor
- 원인: `filter.go:572–591`의 `strings.Contains(pat, "**")` 분기가 `!r.hasSlash && !r.anchored` basename 분기보다 먼저 실행된다. `report**.txt`는 경로 구분자가 없는 일반 파일명 패턴인데도 전체 경로를 segment DP에 전달한다. 한 세그먼트의 패턴이 `deep/report-child.txt`의 두 세그먼트와 맞지 않아 false가 반환되고 basename 검사가 생략된다. 단일 `*` 패턴은 뒤의 basename 분기로 가므로 정상 동작한다.
- 이전 소스와 차이: 감사15 `filter.go:279–299`는 선두 `**/`만 특수 분기했고 `report**.txt`는 `path.Match(pattern, base)`를 사용했다. 수정된 분기에서 새로 생긴 회귀다.
- 계약: 현재 `spec.md:318–319`의 공통 `.gitignore` 경계 및 Git 규칙. Git 공식 `gitignore`의 PATTERN FORMAT은 시작·중간 `/`가 없는 패턴을 하위 레벨에도 적용하고, 독립 globstar 형태 외 연속 별표는 일반 `*`로 처리한다. 참고: https://git-scm.com/docs/gitignore (2026-12-02 조회).

최소 fixture의 `.gitignore`:

```gitignore
report**.txt
single*.txt
```

네 파일에는 같은 비밀이 아닌 `AUDIT_SYNTHETIC_MARKER`만 쓴다. `git check-ignore --no-index --quiet`와 실제 공개 API `ReadFileLines`, `InspectAttachment`, `SearchText`, `FindEntry`를 비교한다.

| 경로 | Git 제외 | 읽기·첨부 | 검색·인덱스 | 판단 |
| --- | --- | --- | --- | --- |
| `report-root.txt` | 예 | 모두 차단 | 모두 제외 | 정상 차단 대조 |
| `deep/report-child.txt` | 예 | **모두 허용** | **모두 포함** | **FAIL** |
| `deep/single-child.txt` | 예 | 모두 차단 | 모두 제외 | 단일 `*` 정상 대조 |
| `deep/public.txt` | 아니오 | 모두 허용 | 모두 포함 | 정상 허용 대조 |

`deep/report-child.txt`의 읽기 결과에는 `AUDIT_SYNTHETIC_MARKER` 본문이 반환됐다. 이 결과는 matcher 단독의 예측이 아니라 실제 Workspace 공개 API 네 경로에서 확인한 것이다. probe의 종료 코드 0은 관찰값 JSON 기록이 성공했다는 뜻이며 이 FAIL 조건을 제품 PASS로 바꾸지 않는다.

수정 방향은 slash 없는 비고정 패턴에 basename 의미를 먼저 적용하고, 경로 세그먼트로 쓰이는 globstar의 DP 의미와 구별하는 것이다. 기존 중간 globstar·후행 globstar·상위 디렉터리 제외·부정 규칙 동작을 유지해야 한다. 종료 조건은 위 네 경로가 Git과 네 제품 경로에서 일치하고 기존 0·1·2단계 재현이 계속 차단되는 것이다. 검사를 더 큰 임의 패턴 행렬로 늘릴 필요는 없다.

영향 판단은 실제 결과가 확인된 범위로 한정한다. 사용자가 제외한 일반 확장자 파일이 모델 읽기·첨부 후보에 포함되는 Major 경계 불일치가 확인됐다. Hard Denylist의 `.env`·개인키 보호나 실제 비밀 전송 관측을 뜻하지 않는다.

## 4. 증거 파일과 제외 항목

감사 전용 probe:

- `/workspace/scratch/a00d512de5e1/reaudit16_workspace_probe.go`: 기존 6경로. 명시적 fail-closed Open/Search 오류를 JSON에 기록할 수 있도록 결과 수집만 조정했다.
- `/workspace/scratch/a00d512de5e1/reaudit16_cdp_probe_test.go`: 기존 16/17-event 대조, 양쪽 모두 정상 완료를 기대한다.
- `/workspace/scratch/a00d512de5e1/reaudit16_basename_probe.go`: 신규 회귀와 정상 대조 4경로.

회수 완료한 실행 증거(본 담당자가 세 파일 모두 직접 재판독):

- `/workspace/scratch/a00d512de5e1/reaudit16/results/workspace-probes.json`: 기존 6행의 Git 제외·read/attach/search/index 차단, p256 상한 오류, operationsExecuted 및 truncated 상태.
- `/workspace/scratch/a00d512de5e1/reaudit16/results/basename-probes.json`: 신규 4행의 Git/제품 차이와 합성 본문 반환. 네 행 모두 `operationsExecuted=true`, `truncated=false`다.
- `/workspace/scratch/a00d512de5e1/reaudit16/results/targeted-probes.log`: `AUDIT_CDP_BURST count=16 good=16 failed=0 elapsed_ms=1`, `count=17 good=17 failed=0 elapsed_ms=1` 및 `TestAudit16CDPFetchBurst` PASS.

메인이 원격 SHA-256과 원본 바이트를 확인한 뒤 이 로그를 전달했다. 수치·판정은 최초 실행 결과 전달과 원시 로그 재판독 사이에서 달라지지 않았다. 추가 실행이나 검사 확대는 하지 않았다.

비집계·범위 제한:

- 기존 감사15 증거의 느슨한 `.go` 파일이 `docs/audit` 아래에 놓여 `go vet ./...`에 혼합 package를 유발한 문제는 감사 증거 배치 문제다. 제품 결함으로 집계하지 않으며 메인이 자체 증거를 정리한다.
- CDP 전체 Chromium E2E·웹 페이지 발생 빈도·외부 네트워크 쓰기 우회를 이번 loopback fixture로 입증하지 않는다.
- Windows 대소문자 경로 우회, 극단적인 동시 파일 교체, 여러 앱 인스턴스 저장소 동시 갱신은 이번 새 확정 항목에 포함하지 않는다.
- 실제 GUI 메뉴·모델명·DPI·내보내기 품질·프론트엔드 비동기 상태는 다른 담당자의 독립 증거에 따른다.
- trailing `/**`가 부모 자신까지 제외할 수 있다는 초기 후보는 코드의 최소 한 세그먼트 분기와 모순되므로 제외했다.

## 5. 통합 담당자 인계

기존 3개 ID는 동일 재현에서 Closed/Verified로 판정한다. basename 4경로 실행에서 새 회귀를 확인했으므로 A16-SEC-001, Major, Needs Fix를 수정해야 이 담당 범위의 HOLD를 해제할 수 있다. 시정 기록의 일괄 PASS와 이번 독립 관측을 구별하고, 기존 조건의 Closed를 전체 `.gitignore` 구현에 대한 보편적 보증으로 표현하지 않는다.
