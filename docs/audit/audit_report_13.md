# CodeMentor 0.8.0 제13차 독립 재감사

**릴리스 판정은 HOLD다.** 12차의 원래 반례는 모두 통과했다. 캡처 만료(IMP-F021), URL 마스킹(SEC-F016), 치수 기준(XPF-F006)은 종료한다. 본문 HTTP 상태(DBG-F023)는 **부분 해결 · Major 1건 잔존**이다. 승인한 로컬 페이지에서 64개의 미리보기 문서를 하나씩 불러오면, 정상 본문(200)과 오류 본문(404)이 모두 `status=0`으로 전달된다.

2026-12-01 KST, `bf34fd440c49ff3541e2d785094f85f69891bc6c` 이후의 작업본과 제출된 0.8.0 Windows 실행 파일이 대상이다. [12차 감사](audit_report_12.md) · [코더 시정 기록](remediation_12.md) · [이번 측정값](evidence/audit_13_results.json) · [재실행 패치](evidence/audit_13_probes.patch) · [실제 출력 8개](evidence/audit_13_samples.zip)

## 12차 항목별 재판정

| 항목 | 이번에 직접 확인한 결과 | 재판정 |
| --- | --- | --- |
| DBG-F023 · 본문 HTTP 상태 | 본문 200 + 프레임 404는 200, 본문 404 + 프레임 200은 404였다. 단독 본문과 리디렉션 대조군도 정확했다. 미리보기 64개를 포함한 문서에서는 본문 상태가 유실됐다. | **Needs Fix · 부분 해결** |
| IMP-F021 · 연결 해제 후 캡처 | 해제 전에 펼친 카드와 해제 후 처음 펼친 카드 모두 만료 안내로 바뀌었다. 별도 프로필에서는 확대 창을 열어둔 채 제품 서비스로 연결을 해제했다. 확대 이미지·저장 버튼이 사라지고 카드와 확대 창에 만료 안내가 표시됐다. 두 시험 모두 백엔드의 이미지 데이터가 비어 있었다. | **Verified** |
| SEC-F016 · 캡처 URL 마스킹 | 합성 URL로 실제 스크린샷이 생성된 채팅 이벤트와 디스크 세션 JSON에서 **같은 캡처 ID**를 확인했다. 보존할 쿼리와 경로는 남았고, 마스킹 대상은 `[REDACTED]`로 기록됐다. 원문과 이미지 데이터가 JSON에 들어가지 않는 제품 검사도 통과했다. | **Verified · 신규 기록 경로** |
| XPF-F006 · 캡처 치수 | 문서는 총 픽셀 상한 1,024,000과 축별 가드를 구분한다. 실제 PNG는 데스크톱 1280 × 800(1,024,000픽셀), 태블릿 768 × 1024(786,432픽셀), 모바일 390 × 844(329,160픽셀)였다. 셋 모두 2 MiB 이하였다. | **Verified** |

## 엔지니어링 · DBG-F023의 남은 조건

제품 브라우저로 로컬 컴포넌트 갤러리를 열었다. 본문 서버가 지정한 상태를 반환하고, 각 예제는 같은 오리진에서 별도 HTML 문서로 로드된다. 미리보기 하나의 로드가 끝날 때마다 다음 항목을 추가했다. 각 실행에서 서버가 제공한 자식 문서 수, 제품이 읽은 본문 제목과 `OpenResult.StatusCode`를 대조했다.

| 입력 | 최종 본문 응답 | 제품 상태 · 1차 | 제품 상태 · 독립 재실행 |
| --- | ---: | ---: | ---: |
| 리디렉션 후 본문, 미리보기 1개 | 404 | 404 | 404 |
| 미리보기 63개 | 200 | 200 | 200 |
| 미리보기 64개 | 200 | **0** | **0** |
| 미리보기 64개 | 404 | **0** | **0** |

두 실행 모두 제목은 `Gallery`였고 서버가 처리한 미리보기 요청 수도 기대값과 일치했다. 64개인 두 경우 모두 `Open` 호출은 성공했다. HTTP 0은 서버가 반환한 값이 아니다. 먼저 모든 썸네일을 한꺼번에 로드한 시도는 15초 제한에 도달해 판정에서 제외했다. 위 표는 본문과 자식 문서가 끝까지 로드된 순차 시험 결과다.

**원인과 영향.** `Network.responseReceived` 처리기는 최상위 문서와 하위 문서 응답을 같은 64개 기록에 보관한다. 본문 응답 뒤에 자식 응답 64개가 들어오면 본문 기록이 밀려난다. 재계산 함수가 현재 최상위 프레임·로더의 기록을 찾지 못하면 이미 확정했던 상태도 0으로 바꾼다. 이 값이 열기 결과와 조언자의 브라우저 읽기 기록에 들어가 정상 페이지와 오류 페이지를 구분할 근거가 사라진다. [응답 기록 상한](../../internal/browser/console.go#L340) · [본문 상태 재계산](../../internal/browser/console.go#L92) · [열기 결과](../../internal/browser/manager.go#L348) · [조언자 기록](../../internal/advisor/loop.go#L1403)

**수정과 종료 조건.** 현재 최상위 프레임·로더에 대응하는 확정 상태를 하위 문서의 최근 기록과 독립적으로 보존한다. 새 최상위 탐색이 시작되면 그 탐색의 상태로 전환한다. 같은 입력에서 63개·64개 모두 본문이 200이면 200, 404이면 404를 반환해야 한다. 단일 프레임의 반대 상태와 리디렉션 대조군 및 서브프레임 오류 기록도 유지한다. 단순히 최근 기록 용량을 늘리면 같은 문제가 생기는 경계만 이동한다.

같은 문서 안에서 `#index`로 이동할 때도 0이 관측됐다. 이 경우 서버의 추가 본문 요청은 0회였다. 새 HTTP 응답이 없었던 이동은 표의 두 실패에 포함하지 않았다.

## 구현 정합성·보안·선행 회귀

- **캡처 수명.** 12차 보존 스크립트로 기존 카드와 신규 카드를 다시 조회했다. 확대 창 검사는 같은 시험에 신호 하나를 추가해 확대 상태에서 실제 `BrowserService.Disconnect`를 호출했다. 해제 전에는 이미지와 저장 버튼이 모두 보였고 해제 뒤에는 둘 다 사라졌다. 지연 응답·링 버퍼 갱신에 대한 프런트엔드 회귀도 통과했다. 이번 독립 화면 시험은 연결 해제에 집중했다. [카드의 캐시 갱신](../../frontend/src/components/MessageItem.svelte#L162) · [확대 창 무효화](../../frontend/src/App.svelte#L177)
- **URL 경계.** 모의 제공자가 실제 로컬 캡처를 요청하도록 한 제품 통합 검사를 재실행했다. 별도 실행에서는 시험 관찰 지점만 추가해 성공한 `browser_screenshot` 이벤트의 ID가 실제 파일에 있는지 단언했다. 이번 판정은 수정본이 새로 생성·저장하는 기록에 적용된다. 기존 사용자 파일의 소급 검사나 일괄 변환은 수행하지 않았다. [조언자 레코드](../../internal/advisor/loop.go#L1459) · [세션 저장 단계의 정화](../../internal/session/session_store.go#L295)
- **출력 한도와 회귀.** PNG 헤더를 직접 읽고 픽셀 수와 파일 크기를 확인했다. 10차 내보내기 검사 17개, 11차 검사 16개, 9차의 롤백 실패 후 재열기와 부분 승계 재시도가 통과했다. [이미지 검증](../../internal/browser/capture.go#L53) · [캡처 한도](../../internal/browser/types.go#L53)
- **재현 빌드.** 첫 병렬 race 실행은 Windows 메모리 할당 오류로 일부 패키지가 중단됐다. 격리 사본에서 `GOFLAGS=-p=1`로 다시 실행한 `build.ps1 -Race`는 Go vet, race 15개 패키지, Svelte 오류·경고 0건, 프런트엔드 회귀, Windows 빌드를 모두 통과했다. 배포본과 재빌드 EXE는 모두 24,133,120바이트이며 SHA-256은 `92B90BE2F17D81D16FC0EB27ADD7F1EC61282C2691C49BAB1EAFAABE410D9305`였다. 12차 시정 기록에 열거된 과거 자료 48개의 해시도 모두 일치했다.
- **범위.** 시스템 Edge와 로컬 Wails 서버 모드의 제품 번들을 사용했다. 외부 계정·유료 LLM·실제 사용자 데이터·네이티브 WebView2의 OS 저장 대화상자는 시험 범위 밖이다. 이전 별도 보류 사항인 `SEC-F003`의 동시 파일 교체 조건은 종전 상태를 유지한다. 이번에 새로 수용한 위험은 없다.

## 재실행

현재 작업본의 **별도 사본**에서 실행한다. 새 HTTP 검사는 이전 패치나 외부 서비스 없이 실행할 수 있다. 시스템 Edge 및 Windows Go 환경이 필요하다.

```powershell
git apply --check --whitespace=error docs/audit/evidence/audit_13_probes.patch
git apply docs/audit/evidence/audit_13_probes.patch
go test -p=1 -count=2 -v -run '^TestAudit13TopLevelNavigation$' ./internal/browser
```

현재 빌드에서는 64개 사례 두 개가 각 실행에서 실패한다. 확대 창 및 마스킹 대조군은 10차와 12차 패치도 위 사본에 적용한 뒤 실행한다. Playwright Core가 기본 탐색 경로 밖에 있으면 `CM_AUDIT_PLAYWRIGHT`에 모듈 디렉터리를 지정한다.

```powershell
git apply docs/audit/evidence/audit_10_probes.patch
git apply docs/audit/evidence/audit_12_probes.patch
$run = Join-Path $env:TEMP ('cm-audit13-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $run | Out-Null
$zoom = Join-Path $run 'zoom'
python audit10-fixture/setup-ui.py $zoom
python audit12-fixture/setup-browser.py $zoom
python audit13-fixture/setup-zoom.py $run
go build -overlay (Join-Path $zoom 'capture-overlay.json') -tags 'server,production' -trimpath -buildvcs=false -ldflags '-w -s' -o (Join-Path $zoom 'audit-server.exe') .
node (Join-Path $run 'zoom.cjs') $zoom
python audit13-fixture/observe-url.py $run
go test -overlay (Join-Path $run 'url-overlay.json') -p=1 -count=1 -v -run '^TestBrowserScreenshotURLSanitizedInEventsAndSessionJSON$' ./internal/app
```

## 코더 인계

```text
D:\go\CodeMentor\docs\audit\audit_report_13.md의 DBG-F023 잔여 조건을 명세·코드와 대조해 수정하세요.
최상위 응답이 하위 문서 기록에서 밀려난 뒤에도 본문 200·404를 보존하고, 63개·64개 대조군과 기존 프레임·리디렉션 회귀를 재실행하세요.
종료한 세 항목의 회귀를 유지하고 실제 결과를 새 시정 기록에 남기세요.
```
