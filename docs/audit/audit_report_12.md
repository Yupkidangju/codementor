# CodeMentor 0.8.0 제12차 독립 감사

**릴리스 판정은 HOLD다.** 11차 지적 3건은 모두 Verified로 종료한다. 새 Agent Browser에서는 최상위 문서의 HTTP 상태를 잘못 보고하는 문제와 연결 해제 뒤에도 기존 카드에 캡처가 남는 문제를 재현했다. 보안 검토에서는 캡처 URL이 마스킹 없이 세션 저장으로 이어지는 경로를 확인했다. 세 건을 Major로 판정한다. 세로 화면 캡처의 치수 기준은 Minor 명세 정합성 항목이다.

2026-12-01 KST, 커밋 `bf34fd440c49ff3541e2d785094f85f69891bc6c` 이후의 미커밋 0.8.0 작업본과 배포 EXE가 대상이다. 기준 문서는 [0.8 로드맵](../handoff/v0.8_roadmap_handoff.md), [제품 명세](../../spec.md#L1319), [11차 보고서](audit_report_11.md), [11차 시정 기록](remediation_11.md)이다. [실측 결과](evidence/audit_12_results.json) · [실제 출력 10개](evidence/audit_12_samples.zip) · [재실행 패치](evidence/audit_12_probes.patch)

## 릴리스 전 수정 항목

### DBG-F023 · Major · 안쪽 프레임의 응답이 본문 HTTP 상태를 덮어씀

**실행 품질 · Needs Fix.** 동일한 승인 로컬 오리진에서 최상위 HTML과 내부 도움말 프레임의 HTTP 상태만 바꿨다. 제품이 실행한 Edge에서 `Manager.Open`의 제목은 항상 최상위 문서의 `Design review`였다. 상태 코드는 아래처럼 달라졌다.

| 본문 응답 | 도움말 프레임 응답 | 제품이 보고한 본문 상태 |
| --- | --- | --- |
| 200 | 프레임 없음 | 200 |
| 200 | 404 | **404** |
| 404 | 프레임 없음 | 404 |
| 404 | 200 | **200** |

프레임이 포함된 두 경우 모두 네트워크 오류는 1건으로 집계됐다. 어느 문서가 실패했는지를 잘못 전달해 에이전트가 정상 페이지를 실패로 진단하거나 실패한 본문을 정상으로 설명할 수 있다. `Network.responseReceived` 처리기는 유형이 `Document`인 모든 응답으로 `lastDocStatus`를 갱신한다. 열기 결과와 채팅 기록은 그 값을 사용한다. [네트워크 이벤트](../../internal/browser/console.go#L212) · [열기 결과](../../internal/browser/manager.go#L327) · [대화 기록](../../internal/advisor/loop.go#L1403)

**수정·재감사 조건.** 이번 탐색의 최상위 프레임과 로더에 대응하는 응답으로 본문 상태를 확정하고, 서브프레임 오류는 개별 네트워크 기록에 남긴다. 위 네 조합에서 본문 상태와 실패한 요청 URL을 각각 단언한다. [Chrome DevTools Protocol의 네트워크 이벤트 정의](https://github.com/ChromeDevTools/devtools-protocol/blob/master/pdl/domains/Network.pdl)

### IMP-F021 · Major · 연결 해제 전에 본 캡처가 트레이스 카드에 남음

**구현 정합성 · Needs Fix.** 420 × 680 화면에서 로컬 연결 테스트와 승인을 수행하고, 제품이 만든 캡처 하나를 두 합성 메시지가 참조하게 했다. 첫 번째 카드만 펼쳐 정상 썸네일을 확인하고 배너에서 **연결 해제**를 눌렀다. 백엔드는 같은 캡처 ID에 `expired=true`, 빈 이미지 데이터를 반환했다.

| 연결 해제 후의 조회 | 실제 화면 |
| --- | --- |
| 전에 열었던 카드를 접었다 다시 펼침 | **썸네일과 이미지 저장 버튼이 계속 보임** |
| 같은 캡처를 참조하는 두 번째 카드를 처음 펼침 | 메타데이터만 보관한다는 만료 안내가 보임 |

새 프로필에서 두 번 같은 결과를 확인했다. 앱이 직접 관리하는 썸네일·확대·저장 상태가 현재 승인 수명과 일치해야 한다. 카드의 `capturePreviews`에 값이 있으면 후속 조회를 건너뛰며, 모드가 바뀌어도 그 사본이 남는다. [종료 시 소거 계약](../handoff/v0.8_roadmap_handoff.md#L67) · [카드 캐시](../../frontend/src/components/MessageItem.svelte#L144) · [두 카드 화면 비교](evidence/audit_12_capture.png)

**수정·재감사 조건.** 연결 해제·모드 변경으로 무효화된 캡처의 카드 및 확대 상태를 폐기한다. 무효화 전에 시작한 비동기 조회가 뒤늦게 이미지를 복원하지 않게 한다. 이미 펼친 카드, 처음 여는 카드, 열려 있던 확대 화면에서 이미지와 저장 동작이 함께 만료되는지 확인한다. 이번 실측에서 확대 창을 열어둔 상태와 20장 초과 퇴출은 별도로 재현하지 않았다.

### SEC-F016 · Major · 스크린샷 URL이 세션 기록에 마스킹 없이 전달됨

**보안 · Needs Fix · 정적 데이터 흐름 확인.** 같은 브라우저에서 `Open`과 `Snapshot`은 반환 URL을 `secret.Sanitize`로 정화한다. 스크린샷은 탐색 이력에서 얻은 현재 URL을 그대로 캡처 메타데이터와 결과에 넣는다. 조언자는 그 값을 `BrowserReadRecord.URL`에 복사하고, 채팅 서비스와 `SessionStore.Save`는 해당 레코드를 JSON에 기록한다. URL에 프로젝트 마스킹 대상 값이 포함된 경우 로컬 대화 기록에 원문이 남을 수 있다. 실계정 비밀값, 기존 사용자 기록의 노출, 외부 유출은 관측하지 않았다. [브라우저 정화 계약](../../spec.md#L1320) · [URL 읽기](../../internal/browser/manager.go#L674) · [캡처 반환](../../internal/browser/capture.go#L77) · [조언자 기록](../../internal/advisor/loop.go#L1458) · [메시지 조립](../../internal/app/chat_service.go#L1091) · [JSON 저장](../../internal/session/session_store.go#L291)

**수정·재감사 조건.** 캡처 URL이 표시·기록용 경계를 통과할 때 다른 도구와 같은 정화 정책을 적용한다. 실제 자격 증명 없이 고정된 합성 값으로 정화 단위 검사와 세션 직렬화 검사를 추가하고, 안전한 오리진과 경로는 계속 표시되는지 확인한다.

### XPF-F006 · Minor · 세로 프리셋과 공통 치수 상한이 충돌함

**교차 검토 · Needs Spec Clarification.** 실제 PNG를 디코딩한 치수는 데스크톱 1280 × 800, 태블릿 768 × 1024, 모바일 390 × 844였다. 모두 개별 프리셋 정의와 일치하고 2 MiB 이하였다. 한편 명세는 뷰포트를 `<= 1280×800`으로 표현한다. 너비·높이 각각의 상한을 뜻하면 세로 프리셋 두 개가 넘고, 총 픽셀 수를 뜻하면 세 프리셋 모두 이내다. [프리셋과 한도가 함께 적힌 로드맵](../handoff/v0.8_roadmap_handoff.md#L147) · [제품 위험 기준](../../spec.md#L1339) · [프리셋 구현](../../internal/browser/types.go)

**종료 조건.** 반응형 레이아웃 측정용 뷰포트와 모델에 전달하는 이미지의 한도를 각각 정의하고, 단위를 축별 치수 또는 총 픽셀 수로 명시한다. 세 프리셋의 실제 이미지 헤더와 바이트 크기를 그 기준으로 검사한다.

## 11차 발견 재판정

| 항목 | 0.8.0에서 독립 확인한 결과 | 판정 |
| --- | --- | --- |
| DBG-F022 · 선택 영역의 차트 | 실제 드래그 DOCX와 범위 지정 DOCX·PDF·PNG·JPG, 서식 복사에 막대가 남았다. 빨강·파랑 차트 중 둘째만 선택한 추가 DOCX에는 그림 1개, 파란 픽셀 32,015개, 빨간 픽셀 0개였다. | **Verified** |
| IMP-F019 · 선택한 단어의 강조 | 굵은 단어 전체와 문단 전체 대조군이 통과했다. 단어 일부만 선택한 DOCX 본문에는 굵은 `OLDM` 네 글자만 남았다. | **Verified** |
| IMP-F020 · Word 중첩 목록 | 부모·자식·자식·부모가 각각 별도 항목이었고 Word 들여쓰기는 차례로 360·720·720·360 twip이었다. | **Verified** |

10차 브라우저 판독 17개와 11차 판독 16개가 모두 통과했다. 재정렬한 PPTX의 표·노트와 반복 PDF 양식 회귀도 통과했다. 과거 별도 보류인 `SEC-F003`의 동시 파일 교체 조건은 이번 기능 감사 범위 밖이다.

## 정상 동작과 검증 범위

- **Agent Browser.** 승인한 로컬 페이지의 연결 테스트, 열기, 접근성 스냅샷, 네이티브 `details/summary` 펼치기, 동일 오리진 WebSocket으로 수신한 텍스트의 DOM 반영, 세 프리셋 캡처가 작동했다. 연결 해제 직후 제품 관리자는 OFF였고, 조회한 캡처는 만료됐으며 해당 시험 프로필은 0개였다.
- **조언자와 제공자.** 도구 노출과 프롬프트 고정 부분, 출처 제한 및 비전 미지원 처리에 대한 기존 회귀가 통과했다. 모의 제공자를 사용한 채팅 서비스 통합 검사, Anthropic·Gemini·OpenAI 호환 스크린샷 메시지 직렬화도 통과했다. 실제 API 계정의 모델 응답 품질, 인터넷 사이트의 종단 간 탐색, 네이티브 WebView2에서의 조작은 이번 판정에 포함하지 않았다.
- **시험 경계.** 제품의 Go 관리자가 시스템 Edge로 로컬 문서를 읽었다. 프론트엔드는 Wails 서버 모드의 제품 번들을 별도 Edge에서 조작했다. 카드 시험은 실제 캡처의 ID를 두 합성 메시지에 연결하도록 준비했다. 캡처 생성, 만료 판정, 카드 렌더링 및 연결 해제는 제품 코드를 사용했다. 10·11차 내보내기 회귀에서는 저장 대화상자가 반환할 경로만 시험 폴더로 지정했다.
- **빌드와 보존.** 격리 사본의 `build.ps1 -Race`에서 Go vet, race 15개 패키지, Svelte 오류·경고 0건, 프론트엔드 검사 및 Windows 빌드가 통과했다. 배포본과 재빌드 EXE는 모두 24,117,248바이트, SHA-256 `F5C03F56D19D2F9366EFCAA376525E8B85CA1F721276D0F30466C4B085007EE4`였다. 11차 시정 기록에 열거한 과거 증빙 42개의 해시가 모두 일치했다. 이번 감사에서 새로 수용한 위험은 없다.

## 재실행

현재 작업본을 복사한 디렉터리의 루트에서 실행한다. 시스템 Edge, Go, Node, 생산 프론트엔드 번들, Playwright Core를 사용한다. 기존 회귀까지 실행할 때는 [11차 재실행 절차](audit_report_11.md)의 Python·Poppler 환경을 사용한다. `CM_AUDIT_PLAYWRIGHT`에는 기본 탐색 경로 밖에 설치된 Playwright Core의 디렉터리를 지정할 수 있다.

```powershell
git apply docs/audit/evidence/audit_10_probes.patch
git apply docs/audit/evidence/audit_11_probes.patch
git apply docs/audit/evidence/audit_12_probes.patch
$run = Join-Path $env:TEMP ('cm-audit12-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $run | Out-Null
$env:CM_AUDIT12_OUTPUT = $run
go test -count=1 -v -run '^TestAudit12ApprovedPreview$' ./internal/browser

$view = Join-Path $run 'screen'
python audit10-fixture/setup-ui.py $view
python audit12-fixture/setup-browser.py $view
go build -overlay (Join-Path $view 'capture-overlay.json') -tags 'server,production' -trimpath -buildvcs=false -ldflags '-w -s' -o (Join-Path $view 'audit-server.exe') .
node audit12-fixture/screen.cjs $view
```

현재 네이티브 검사는 프레임 있는 두 사례에서 기대값과 달라 실패한다. 화면 검사는 `screen.json`과 비교 이미지를 남긴 뒤 기존 카드에 그림이 남으면 종료 코드 1을 반환한다. 새 프로필을 만들면 같은 입력으로 독립 반복할 수 있다.

## 코더 인계

```text
D:\go\CodeMentor\docs\audit\audit_report_12.md의 DBG-F023, IMP-F021, SEC-F016을 명세 및 실제 코드와 대조해 수정하세요.
본문과 프레임의 HTTP 상태, 연결 해제 후 기존·신규 카드의 캡처 만료, 저장되는 캡처 URL의 마스킹을 각각 검증하세요.
XPF-F006의 치수 기준을 명확히 하고, 11차에서 종료한 세 회귀를 유지해 새 시정 기록에 결과를 남기세요.
```
