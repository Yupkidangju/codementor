# CodeMentor 백엔드·보안 독립 감사 — HOLD

- 작성: 2026-12-02 KST
- 감사자: `/root/audit_backend` (코드 수정에 참여하지 않은 독립 감사 역할)
- 대상: `D:\go\codementor`, 기준 커밋 `56723aef59dc092cdb9e6977015c2f3ea28f910a`
- 검토 사본: `/workspace/scratch/a00d512de5e1/codementor_snapshot`
- 사본 manifest SHA-256: `7fafd4137e647656d0c9cef59971b7707349e1d12bd5e76dff3ac401dc54ce47` (메인 에이전트의 원격 파일 대조 결과)
- 변경 범위: 운영 소스·설정·비밀·사용자 데이터 변경 없음. 별도 임시 재현 프로그램 두 개와 본 감사 기록만 작성.

**부분 감사 판정: HOLD.** `.gitignore` 정책 누락 2건과 CDP 이벤트 burst 처리 결함 1건을 Windows 격리 사본에서 재현했다. 신규 Critical은 확인하지 않았다. 실제 비밀의 외부 전송이나 실제 인터넷 페이지 전체 E2E 장애를 관측했다는 뜻은 아니다.

실행 환경은 메인이 확인한 Windows amd64 / Go 1.27.1이다. 본 감사자는 메인이 실행·저장한 `evidence/workspace-probes.json` 및 `evidence/targeted-probes.log`를 직접 열어 관찰값과 대조군을 재판독했다. 합성 fixture를 이용한 코드 경로 실행 증거이며 GUI 실조작 증거가 아니다.

## 1. 범위와 판단 기준

프로젝트의 `AGENTS.md`, `AI_AUDIT_DOC_STANDARD.md`의 Finding/Severity/Gate 규칙, `spec.md` §7·§10.1·§10.7·§11.3·§17의 관련 계약을 읽고 소스와 대조했다. 과거 `audit_report_14.md`, `remediation_14.md`, `docs/multi_audit/1/final_audit_report_1.md`, `remediation_1.md`를 참조해 기존 수정 내용과 새 변형을 구분했다.

주요 추적 경로:

| 기능 | 읽은 구현 경로 | 이번 증거 범위 |
| --- | --- | --- |
| 워크스페이스 읽기 경계 | `internal/workspace/filter.go`, `scanner.go`, `root_fs.go`, `reader.go`, `workspace_test.go` | `.gitignore` → 인덱스 → 검색 → 직접 읽기/첨부의 정책 공유와 제한 처리를 추적. 합성 공개 API 재현 6경로 결과 판독 |
| 브라우저 정책·수명주기 | `internal/browser/policy.go`, `proxy.go`, `fetch_guard.go`, `manager.go`, `cdp.go`, `interact.go`, `console.go`, `browser_test.go`, `internal/advisor/browser_guard.go` | URL·메서드·승인 오리진·IP 고정·CDP 이벤트 처리 및 해제 경로 정독. CDP 16/17 이벤트 대조 결과 판독 |
| 세션 저장·동시 정리 | `internal/session/session_store.go`, `paths.go`, `internal/app/chat_service.go`, `bootstrap.go`, `multi_audit_regression_test.go` | 최신 세션 잠금 내 필드 병합·삭제 후 복원 방지·원격 참조 병합 및 기존 회귀의 범위 확인 |
| 비밀 보관·자격증명 전달 | `internal/secret/store.go`, `dpapi_windows.go`, `redactor.go`, `secret_test.go`, `internal/gitremote/askpass.go`, `runner.go` | DPAPI 사용자 범위·평문 소거·마스킹과 Git ASKPASS의 host/port/nonce 경계 확인 |
| 원격 Git·워크스페이스 전환 | `internal/gitremote/mirror.go`, `urlparse.go`, `diag.go`, `internal/app/workspace_service.go`, `browser_service.go` | 임시 클론·복구·sidecar 정합성·고아 마커 및 전환 중 채팅 차단 추적 |

실제 외부 모델/API 계정, 실제 비밀, 외부 대상 공격, 사용자 브라우저 프로필을 사용하지 않았다. GUI 실조작과 내보내기 품질은 메인 및 다른 담당자의 범위다. 기존 테스트의 읽기와 실제 실행은 구분하며, 전역 검증 결과는 메인 보고서에서 합친다.

## 2. P1 / P3 — `.gitignore` 계약의 새 변형

### B01 — 재귀 `**` 규칙의 깊이에 따라 제외된 파일이 읽기 후보가 됨

- 심각도: **Major** / 상태: **Needs Fix — 실행 재현 확인**
- 관련 기존 항목: `FIN-F016` 중첩 `.gitignore` 개선의 미검증 변형. 기존 단순 중첩·부정 규칙 수정 자체를 부정하는 지적은 아님.
- 요구사항: `spec.md:318`은 `.gitignore`를 인덱스·목록·읽기·검색·첨부에 공통 적용한다고 명시한다.
- 원인: `internal/workspace/filter.go:279–296`은 선두 `**/`만 제한적으로 다룬 뒤 일반 `path.Match`에 패턴을 넘긴다. 중간 `/**/`의 0개 이상 디렉터리 의미가 구현되지 않았다. `root_fs.go:301–319`의 직접 읽기도 같은 불완전한 matcher를 사용한다.

**최소 재현 입력**

```text
.gitignore: private/**/hidden.txt
private/hidden.txt
private/a/hidden.txt
private/a/b/hidden.txt
```

세 파일에는 같은 비밀이 아닌 `AUDIT_SYNTHETIC_MARKER`만 넣는다. 격리 Git 저장소의 `git check-ignore --no-index --quiet`를 기준 대조로 삼고 제품의 `Workspace.Open`, `ReadFileLines`, `InspectAttachment`, `SearchText`, `FindEntry`를 호출한다. 기대는 세 경로 모두 Git에서 제외되고 제품 읽기·검색·첨부에서도 제외되는 것이다. 실행 결과는 아래와 같다. 세 파일 모두 Git에서는 제외됐다.

| 경로 | 직접 읽기 | 첨부 검사 | 검색·인덱스 | 결과 |
| --- | --- | --- | --- | --- |
| `private/hidden.txt` | 합성 본문 반환 | 허용 | 모두 포함 | FAIL |
| `private/a/hidden.txt` | `ErrDeniedPath` | 차단 | 모두 제외 | PASS 대조군 |
| `private/a/b/hidden.txt` | 합성 본문 반환 | 허용 | 모두 포함 | FAIL |

세 경우 모두 `truncated=false`였다. 근거: `evidence/workspace-probes.json`의 `globstar` 3행.

**영향과 제한**

사용자가 `.gitignore`로 제외한 일반 확장자 파일이 모델이 볼 수 있는 검색·직접 읽기 후보에 포함될 수 있다. Hard Denylist에 별도로 등록된 `.env`·개인키 확장자 등의 보호와는 구별된다. 실제 개인정보·비밀의 외부 전송을 관측한 사례는 아니다.

**수정 방향과 종료 조건**

Git 의미의 재귀 wildcard를 구현하고 기존 중첩 scope/부정 규칙/상위 제외 디렉터리 정책을 유지한다. 위 0·1·2단계 대조군에서 `git check-ignore`와 모든 제품 읽기 경로가 일치하면 이 작업 단위를 닫는다. 별도 대규모 검사 프레임워크는 필요하지 않다.

공식 근거: [Git gitignore 규격](https://git-scm.com/docs/gitignore)에서 중간 `/**/`는 0개 이상의 디렉터리를 의미한다. 검색 참조 `turn623891403search0` (메인이 최종 웹 인용하려면 직접 open 필요).

### B02 — `.gitignore` 처리 한계·파싱 실패가 보호 정책 해제로 이어짐

- 심각도: **Major** / 상태: **Needs Fix — 실행 재현 확인**
- 요구사항: `spec.md:318`의 공통 제외 경계. 문서는 인덱스 10,000개 초과 시의 `truncated` 안내는 설명하지만 제외 규칙을 일부만 읽고 계속 허용하는 상태는 설명하지 않는다.
- 원인 A: `scanner.go:25–28,45–79`는 256개/누적 2 MiB 제한 이후의 `.gitignore` 로드를 조용히 생략하고 디렉터리 탐색·인덱싱은 계속한다. 단일 파일 512 KiB 절단도 초과 감지 없이 부분 규칙을 채택한다.
- 원인 B: `filter.go:132–164`의 `bufio.Scanner`는 기본 token 상한을 사용하고 `scanner.Err()`를 반환하지 않는다. 따라서 긴 주석 다음에 있는 정상 deny 규칙까지 사라질 수 있다.

**합성 재현**

1. `p000`부터 `p256`까지 257개 하위 폴더에 각각 `.gitignore`(`hidden.txt`)를 둔다. `p255/hidden.txt`와 `p256/hidden.txt`에 같은 합성 marker를 넣고 Git과 제품을 비교한다. 파일 수는 10,000개 인덱스 상한보다 훨씬 적다.
2. 루트 `.gitignore`에 `#`로 시작하는 70,000자 주석 한 줄과 다음 줄 `hidden.txt`를 둔다. `hidden.txt`를 같은 공개 API들로 읽는다. 이는 loader의 512 KiB 상한 이내인 입력이다.

기대는 제외 규칙을 완전히 읽거나, 읽지 못한 scope를 차단하고 사용자에게 제한/오류를 알리는 것이다. 읽기 정책을 확인하지 못한 파일을 정상 포함시키면 안 된다. 실제 실행에서 `p255/hidden.txt`는 읽기·첨부·검색·인덱스가 모두 차단된 반면, **257번째 scope의 `p256/hidden.txt`는 네 경로 모두 허용**되어 합성 본문이 반환됐다. 긴 주석 뒤의 `hidden.txt`도 네 경로 모두 허용됐다. Git은 세 경로 모두 제외했고, 제품 요약은 세 경우 모두 `truncated=false`였다. 근거: `evidence/workspace-probes.json`의 `scope_limit` 2행 및 `parser_long_comment` 1행.

누적 2 MiB/단일 512 KiB 절단 경로는 같은 구현 원인에 대한 정적 근거로만 남긴다. 이번 관측 수치를 그 변형의 실제 실행 결과로 확장하지 않는다.

**수정 방향과 종료 조건**

정책 로더와 파서가 완전성/오류를 호출자에게 돌려주게 한다. 예산을 넘긴 scope에 대해서는 명시적 실패 또는 해당 경로 차단을 적용하고, 직접 읽기 시 필요한 조상 `.gitignore`를 확인하는 구조도 검토한다. 단순히 cap을 무제한으로 올리는 해결은 요구하지 않는다. 256/257 경계와 긴 주석 대조에서 내용이 읽히지 않고 상태가 설명되면 종료한다.

## 3. P2 — 브라우저 CDP 이벤트 처리

### B03 — 17번째 동시 Fetch 이벤트가 응답 수신 루프를 막음

- 심각도: **Major** / 상태: **Needs Fix — 실행 재현 확인**
- 코드: `internal/browser/cdp.go:209–212,237–257`, `fetch_guard.go:100–101` (제품 handler timeout 5초).
- 원인: 소켓 `readLoop`는 `Fetch.requestPaused`를 만나면 `dispatchConcurrent`를 호출한다. 이 함수는 최대 16개 semaphore를 **소켓 수신 루프 안에서 기다린다**. 활성 handler들은 같은 소켓 루프가 전달해야 하는 `Call` 응답을 기다리고 있다. 서버가 17개 이벤트를 먼저 전송하고 그 뒤 응답을 보내면 17번째 semaphore 대기와 앞선 16개 응답 대기가 서로 막는다. Context timeout이 발생해야 슬롯이 비워진다.

**재현 설계**

`backend_cdp_probe_test.go`는 제품 `cdpClient` 그대로와 로컬 합성 WebSocket CDP 서버를 사용한다. 동일한 서버가 16개와 17개 Fetch 이벤트를 먼저 전송한 뒤 `Fetch.continueRequest` 응답을 즉시 전송한다. fixture handler timeout만 700ms로 줄여 긴 대기를 피한다. 대조군은 timeout 없이 끝나고 17개 조건은 적어도 하나의 응답이 timeout에 걸리는지 기록한다. 실제 관찰값:

| 이벤트 수 | 정상 응답 | 실패 응답 | 경과 |
| --- | ---: | ---: | ---: |
| 16 | 16 | 0 | 1 ms |
| 17 | 3 | 14 | 700 ms |

근거: `evidence/targeted-probes.log`의 `AUDIT_CDP_BURST` 두 줄. 시험은 결함 발생값을 관찰하는 방식이므로 이 테스트의 녹색 종료를 제품 PASS로 읽지 않는다. 별도 컴파일한 Chrome 전체 E2E를 수행한 결과도 아니다.

**영향 범위**

여러 리소스가 동시에 인터셉트되는 순서에서 요청 처리·상태 수신이 멎었다가 timeout 후 다시 진행할 수 있다. 제품은 handler 5초, 페이지 전체 15초 제한이므로 반복 burst가 페이지 실패·불완전 관찰을 유발할 가능성이 있다. 실제 인터넷 페이지에서의 발생 빈도나 실패율을 측정했다고 주장하지 않는다.

**수정 방향과 종료 조건**

소켓 응답 수신 루프를 semaphore/worker 대기에서 분리한다. bounded queue를 사용한다면 포화 시 요청을 조용히 유기하지 않는 정책을 둔다. 위 동일 입력에서 16개·17개 모두 응답을 정상 처리하고 불필요한 timeout이 사라지면 닫는다.

## 4. 기존 시정과 확인된 방어 구조

- `FIN-F001`의 전 세션 stale-copy 덮어쓰기는 현재 `SessionStore.Update`로 바뀌었다. 세션 잠금 안에서 최신 파일을 읽고 해당 필드를 갱신하며, 삭제된 세션의 `os.ErrNotExist`를 보존한다. `CleanupRemoteFiles`의 외부 HTTP 대기는 잠금 밖에서 수행된다. 기존 회귀는 느린 정리·빠른 채팅, 삭제 후 정리의 핵심 조건을 검사한다. 메인의 기존 `-race` 검증은 15개 패키지, top-level 158개(하위 포함 229개), skip 0/fail 0으로 통과했다. 이는 메인 실행보고 수신이며 위 새 변형을 자동으로 통과시킨다는 의미는 아니다.
- 워크스페이스 경로 정규화·Hard Denylist·각 세그먼트 reparse/symlink 차단·일반 파일·열기 전후 파일 identity 대조는 여전히 적용된다. 위 `.gitignore` 문제를 전체 파일 경계가 사라졌다는 주장으로 확대하지 않는다.
- 브라우저는 mode 전환 시 기존 프로세스·임시 프로필·capture를 제거하며, public IP 검증 후 해당 IP로만 dial한다. local plain HTTP는 승인된 포트로 고정된다. 다만 이 정적 확인만으로 모든 Chromium target과 transport에 대한 보편적 부작용 방지를 증명하지 않는다.
- Git 자격증명은 URL/CLI 인자로 전달하지 않고 nonce로 보호된 loopback ASKPASS와 host/port 검사를 사용한다. 원격 미러 교체는 backup·sidecar·rollback 실패 marker를 사용하고 실패한 캐시의 재사용을 거부한다.
- Vault는 Current User DPAPI와 per-install salt를 사용하며 복호화된 mutable buffer를 defer로 소거한다. 사용자 실제 키·vault는 읽지 않았다.

## 5. 미확인·비집계 항목

| 항목 | 처리 |
| --- | --- |
| Web Worker/Service Worker/새 target 및 WebSocket의 쓰기 정책 | Main target Fetch만 설치되는 구조와 WS 양방향 relay는 확인했지만, 명세는 같은 local origin의 HMR WS를 명시 허용한다. 실제 쓰기 우회 reachability를 확인하지 않았으므로 확정 보안 취약점으로 집계하지 않는다. |
| 여러 앱 인스턴스의 session/config/registry 동시 갱신 | 저장소별 mutex가 프로세스 내부에 국한되는 코드 후보는 공유했으나 실제 두 앱의 지원 계약·상호작용 재현을 하지 않았다. 확정 데이터 유실 건으로 집계하지 않는다. |
| 기존 `SEC-F003`의 극단적 동시 파일 교체 | 이번 읽기 경계 점검으로 종료하지 않는다. 기존 별도 위험의 상태를 유지한다. |
| 실제 외부 모델·검색·Git 계정 | 미실행. 자격증명과 과금이 필요한 동작을 새로 승인된 것으로 간주하지 않았다. |
| Windows GUI 가독성·DPI·저장 대화상자 | 본 담당 범위 아님. 메인과 UI 담당의 증거에 따른다. |

## 6. 재현 파일 및 다음 담당자

- `/workspace/scratch/a00d512de5e1/backend_workspace_probe.go`: 합성 저장소 3종 및 6개 경로의 Git/제품 비교. 작성한 임시 저장소만 종료 시 제거한다.
- `/workspace/scratch/a00d512de5e1/backend_cdp_probe_test.go`: 16/17 CDP 이벤트 대조. loopback 서버만 사용한다.
- 실행 증거: `/workspace/scratch/a00d512de5e1/evidence/workspace-probes.json`, `/workspace/scratch/a00d512de5e1/evidence/targeted-probes.log`.
- 다음 담당: 메인은 이 부분 감사와 UI·AI/내보내기 결과를 통합한다. 코더는 문서에 수정 계약을 먼저 기록하고 해당 원인군만 수정·재검증한다.
- 무결성: 감사자는 제품 원본을 수정하지 않았다. source snapshot은 읽기 전용으로 사용했다. 본 최종 보고서와 위 증거 경로를 다시 열어 확인했다.
