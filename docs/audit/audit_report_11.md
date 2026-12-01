# CodeMentor 0.7.0 제11차 독립 재감사

**릴리스 판정은 HOLD다.** 10차에서 보고한 네 문제는 같은 입력과 저장 버튼으로 재검증해 모두 **Verified**로 종료한다. 이번에 남은 릴리스 차단 사유는 **선택 영역에 들어 있는 차트가 빈 그림으로 저장·복사되는 문제 1건(Major)**이다. Word에서 선택한 단어의 강조와 중첩 목록의 구조가 사라지는 문제도 각각 Minor로 기록한다.

2026-12-01 KST, `0fb07c1ac89c75a0a780604696c325f8eb6387d1` 이후의 미커밋 작업본과 배포 EXE를 대상으로 했다. 기준은 [10차 감사](audit_report_10.md), [코더 시정 기록](remediation_10.md), [선택 영역 설계](../../designs.md#L168) 및 [변경 기록](../../CHANGELOG.md#L14)이다. [실측 결과](evidence/audit_11_results.json) · [입력·출력 원본 15개](evidence/audit_11_samples.zip) · [PDF 화면 비교](evidence/audit_11_visual.png) · [재실행 패치](evidence/audit_11_probes.patch)

## 10차 발견 재판정

| 항목 | 이번에 직접 확인한 결과 | 판정 |
| --- | --- | --- |
| DBG-F020 · 차트 전용 버튼 | 원래 빨간 막대의 픽셀이 블록 전용 DOCX의 내장 그림에 32,015개, PDF 75 DPI 렌더에 19,813개, PNG에 127,697개, JPG에 127,695개 남았다. 전체 메시지의 네 형식도 통과했다. | **Verified** |
| IMP-F017 · PPTX 발표 순서 | 보존한 원본은 BUILD → RELEASE, 재정렬본은 RELEASE → BUILD였다. 독립 생성한 세 장짜리 파일도 RELEASE → PLAN → BUILD로 읽혔다. 표와 노트가 각 장에 남았고, 노트가 없는 BUILD에는 다른 장의 노트가 섞이지 않았다. | **Verified** |
| DBG-F021 · PDF의 반복 양식 | 같은 문구를 직접 그린 원본과 양식을 재사용한 원본 모두 3회 추출했다. 두 페이지에서 양식이 다른 양식을 호출하는 문서도 독립 판독기와 제품이 모두 총 8회를 읽었다. | **Verified** |
| IMP-F018 · Word 본문 인라인 서식 | 전체 응답을 저장한 `word/document.xml`에서 `BOLDMARK`는 굵게, `ITALICMARK`는 기울임, 그 사이 글자는 기본 서식이었다. 같은 문단 전체를 선택해 저장한 대조군도 구간을 보존했다. | **Verified** |

10차 보존 ZIP의 문서 입력 4개는 기록된 SHA-256과 대조한 원본을 사용했다. 기존 브라우저 검사 17개는 수정 없이 모두 통과했다. Mermaid 전용 버튼이 만든 DOCX에는 실제 색 변화가 있는 그림이 있었고, 코드 전용 버튼이 만든 DOCX에는 `ADJ_CODE_OK`가 남았다. 이웃한 경로에서 새로 발견한 문제는 아래의 별도 번호로 추적한다.

## 1차 검토 · Word 출력과 화면 계약

### IMP-F019 · Minor · 굵게 표시한 단어만 선택하면 Word에서 강조가 사라짐

**Needs Fix.** 같은 문장의 같은 단어로 확인했다. 전체 응답이나 해당 문단 전체를 선택해 저장하면 `BOLDMARK` 본문에 `w:b`가 기록됐다. 단어의 첫 글자부터 끝 글자까지만 선택해 저장하면 본문 글자는 같지만 `w:b`가 사라졌다. 자동으로 붙는 문서 제목과 본문은 따로 판독했다. 비교 파일은 `whole.docx`, `paragraph.docx`, `word.docx`다. [실제 파일](evidence/audit_11_samples.zip)

선택 도구는 `Range.cloneContents()` 결과를 전달한다. 두 경계가 같은 텍스트 노드 안에 있으면 그 바깥의 `<strong>` 정보가 전달되지 않는다. Word 직렬화는 받은 조각 내부에서만 서식을 찾는다. [선택 도구](../../frontend/src/components/SelectionToolbar.svelte#L145) · [서식 구간 읽기](../../frontend/src/lib/exportCapture.ts#L68) · [MDN의 선택 영역 복제 동작](https://developer.mozilla.org/en-US/docs/Web/API/Range/cloneContents)

**종료 조건.** 원래 선택 경계에서 적용되던 인라인 서식을 보존한다. 단어 하나, 단어의 일부, 강조와 일반 글자를 함께 선택한 경우를 Word 본문의 구간 단위로 비교한다. 선택 밖의 글자는 포함되지 않아야 한다.

### IMP-F020 · Minor · Word에서 하위 목록 두 항목이 상위 항목 한 줄로 합쳐짐

**Needs Fix.** 첫 상위 항목 아래에 자식 두 개를 둔 목록을 메시지 전체에서 DOCX로 저장했다. 화면에는 목록 항목 네 개가 있었다. Word에는 `• PARENT_A CHILD_ONE CHILD_TWO`와 `• PARENT_B` 두 문단만 생겼다. 단어는 남지만 자식 둘의 항목 경계와 깊이가 사라졌다. 이 현상은 선택 도구를 거치지 않고도 발생했다. [실측 결과](evidence/audit_11_results.json)

목록 직렬화가 직계 `li`마다 자손을 포함한 텍스트를 하나로 수집한다. Word 작성기는 이 배열의 각 원소에 같은 들여쓰기와 목록 접두사를 한 번씩 적용한다. [목록 직렬화](../../frontend/src/lib/exportCapture.ts#L265) · [Word 목록 작성](../../internal/export/docx_writer.go#L78)

**종료 조건.** 부모와 자식의 텍스트를 각 항목으로 한 번씩 내보내고 깊이를 유지한다. 평면 목록과 2단 목록을 각각 저장해 Word에서 항목 수, 순서, 들여쓰기와 기존 인라인 서식을 확인한다.

## 2차 검토 · 릴리스 차단 사유

### DBG-F022 · Major · 차트를 포함한 선택 영역의 저장·서식 복사가 빈 그림을 전달함

**Needs Fix.** 차트 바로 앞뒤에 `RANGE_START`와 `RANGE_END`를 두었다. 실제 마우스로 두 표지 사이를 드래그해 선택 도구의 Word 저장을 눌렀다. 브라우저가 선택한 범위에 캔버스와 두 표지가 모두 있었고 저장도 성공했다. 그러나 Word에 내장된 554 × 240 그림은 모든 픽셀이 순백색이었다. 범위의 양 끝을 고정한 별도 검사에서는 네 가지 파일 형식과 서식 복사를 비교했다.

| 같은 차트에서 사용한 진입점 | 저장하거나 복사한 결과 |
| --- | --- |
| 전체 메시지 / 차트 전용 저장 | 빨간 막대가 남았다. 전용 DOCX 내장 PNG에서 빨간 픽셀 32,015개 |
| 선택 영역 → DOCX | 그림이 1개 있지만 358 × 240 픽셀 전체가 흰색. 마우스 드래그로 저장한 파일에서도 같은 결함 |
| 선택 영역 → PDF | 양 끝 표지와 페이지 그림 1개가 남았지만 렌더한 막대의 빨간 픽셀은 0개 |
| 선택 영역 → PNG / JPG | 두 파일 모두 디코딩 성공. 빨간 픽셀은 각각 0개 |
| 선택 영역 → 서식 복사 | HTML에 이미지가 있고 일반 텍스트에 두 표지가 있지만, 이미지의 빨간 픽셀은 0개 |

선택 도구가 먼저 범위를 복제하면 캔버스에 그려진 픽셀이 빠진다. 후속 코드가 그 복제본의 캔버스를 원본으로 받아 흰 이미지를 정상 결과로 만든다. 따라서 이미지 개수·파일 크기·저장 성공만 확인해서는 이 결함을 검출할 수 없다. [선택 복사](../../frontend/src/components/SelectionToolbar.svelte#L129) · [선택 저장](../../frontend/src/components/SelectionToolbar.svelte#L145) · [캔버스 이미지 변환](../../frontend/src/lib/clipboard.ts#L305) · [MDN의 캔버스 복제 동작](https://developer.mozilla.org/en-US/docs/Web/API/Node/cloneNode) · [렌더 비교](evidence/audit_11_visual.png)

**종료 조건.** 선택한 차트와 화면의 원래 캔버스가 대응하는 동안 그림을 확보한다. 앞뒤 텍스트와 차트가 있는 범위를 네 형식으로 저장하고 서식 복사한 뒤, 각 결과에서 같은 막대가 실제로 보이는지 검증한다. 여러 차트 중 하나만 선택하는 대조군에서는 선택 밖의 차트가 들어가지 않는지도 확인한다.

## 3차 검토 · 보안과 검증 한계

전체 race 검사에는 내보내기 서비스의 UI 전용 도구 경계 회귀가 포함된다. 9차의 롤백 실패 후 다시 열기, 부분 승계 통지·재시도 검사도 다시 통과했다. 실패 후 재열기의 표시와 마운트 표지는 모두 `1111111`이었고, 잠금 해제 후 재시도에서 현재 대화·인계 문서는 1/1, 옛 위치는 0/0이었다. 이번 재감사에서 새로 수용한 위험은 없다. 과거 `SEC-F003`의 동시 파일 교체 조건은 재검증 범위 밖으로 종전 보류를 유지한다.

브라우저 검사는 로컬 Wails 서버 모드의 제품 번들과 Go 서비스를 헤드리스 Edge에서 연결했다. OS 저장 대화상자가 반환할 경로만 시험 폴더로 지정했고, PDF는 제품 경로로 생성한 뒤 Poppler로 렌더했다. DOCX는 내부 XML과 이미지를 열었다. 복사는 페이지 메모리에서 브라우저가 전달한 HTML·텍스트를 읽었다. 네이티브 WebView2의 OS 대화상자와 Word·Notion에 실제 붙여넣기는 이번 판정에 포함하지 않았다.

## 빌드·증빙 검증

- `build.ps1 -Race`에서 Go vet, race 14개 패키지, Svelte 오류·경고 0건, Markdown·YAML·클립보드·내보내기 검사 및 Windows 빌드가 통과했다.
- race 실행 환경의 `CGO_ENABLED=1` 산출물과 배포 EXE의 빌드 메타데이터가 달라, 배포본의 `CGO_ENABLED=0`으로 격리 사본을 다시 빌드했다. 두 번째 산출물과 배포 EXE는 모두 23,558,656바이트, 제품 버전 0.7.0, SHA-256 `C8A07EEFA3749B2BF5EF2D5A9C090282743F0A45D0C9FF7A8C1FD6867A1B6C8F`로 일치했다.
- 시정 기록의 증빙 표는 실제 **36개**이며 모두 SHA-256이 일치했다. 본문의 ‘35개’는 개수 오기다. 기존 기록은 보존했다.
- 원래 네 수정과 빌드는 검증됐다. 선택 경로에서 관찰한 그림 손실은 새 Major이므로 전체 릴리스는 HOLD다. Minor 두 항목은 각각의 종료 조건으로 추적한다.

## 재실행과 코더 인계

제품과 프론트엔드 생산 번들이 들어 있는 **별도 작업본의 루트**에서 실행한다. 10차와 같은 Windows 도구 환경, Edge, Playwright Core, Poppler, `python-pptx`, `reportlab`, `pypdf`, `Pillow`를 사용한다. 설치 위치가 기본 탐색 경로 밖이면 `CM_AUDIT_PLAYWRIGHT`와 `CM_AUDIT_PDFTOPPM`에 각각 Playwright Core 디렉터리와 Poppler 실행 파일을 지정한다.

```powershell
git apply docs/audit/evidence/audit_9_recovery_probes.patch
git apply docs/audit/evidence/audit_10_probes.patch
git apply docs/audit/evidence/audit_11_probes.patch
$run = Join-Path $env:TEMP ('cm-audit11-' + [guid]::NewGuid().ToString('N'))
python audit11-fixture/make-inputs.py $run
$env:CM_AUDIT_INPUT = Join-Path $run 'input'
go test -count=1 -v -run '^TestAudit(9|10|11)' ./internal/app ./internal/llm/multimodal

$ui = Join-Path $run 'ui'
$adj = Join-Path $run 'adj'
python audit10-fixture/setup-ui.py $ui
python audit10-fixture/setup-ui.py $adj
go build -overlay (Join-Path $ui 'overlay.json') -tags 'server,production' -trimpath -buildvcs=false -ldflags '-w -s' -o (Join-Path $ui 'audit-server.exe') .
Copy-Item -LiteralPath (Join-Path $ui 'audit-server.exe') -Destination $adj
node audit10-fixture/capture.cjs $ui
python audit10-fixture/verify-export.py $ui
python audit11-fixture/prep-adjacent.py $run
node (Join-Path $run 'run-adjacent.cjs') $adj
python audit11-fixture/decode-adjacent.py $run
```

현 버전에서는 기존 판독기가 통과하고 마지막 판독기가 누락된 선택 그림·단어 강조·목록 경계를 검출해 종료 코드 1을 반환한다. 합성 입력, 메뉴별 출력, 판독 결과를 함께 대조할 수 있다.

```text
D:\go\CodeMentor\docs\audit\audit_report_11.md의 DBG-F022, IMP-F019, IMP-F020을 명세와 실제 코드에 대조해 수정하세요.
선택 영역의 차트와 강조, Word 목록의 항목 경계·깊이를 보고서의 대조군과 실제 파일로 검증하세요.
10차에서 종료한 네 원본 회귀를 유지하고 수정 전후 결과를 새 시정 기록에 남기세요.
```
