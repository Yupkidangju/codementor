# CodeMentor 0.7.0 제10차 독립 재감사

**릴리스 판정은 HOLD다.** 9차에서 보류한 Git 복구와 기록 승계는 **Verified**로 종료한다. 현재 버전에서는 차트 단독 저장, 재정렬한 PPTX, 반복 문구가 있는 PDF에서 사용자에게 전달되는 내용이 달라지는 **Major 3건**을 확인했다. Word 본문의 인라인 서식 손실은 **Minor 1건**이다.

감사 시점은 2026-12-01 KST다. 대상은 `0fb07c1ac89c75a0a780604696c325f8eb6387d1` 이후의 미커밋 작업본과 `bin/CodeMentor.exe` 0.7.0이다. 실행 결과와 정상 대조군, 재실행 코드를 함께 남겼다. [측정값](evidence/audit_10_results.json) · [입력·출력 원본 12개](evidence/audit_10_samples.zip) · [PDF 화면 비교](evidence/audit_10_visual.png) · [재실행 패치](evidence/audit_10_probes.patch)

## 9차 시정 재판정

| 항목 | 재실행에서 관측한 결과 | 판정 |
| --- | --- | --- |
| DBG-F012 · 롤백 실패 후 캐시 재열기 | 새 HEAD 조회가 실패하고 롤백에 성공한 경우 연결이 유지됐다. 롤백까지 실패한 경우 연결이 해제됐다. 같은 브랜치를 다시 열면 두 경우 모두 표시와 실제 마운트 파일의 버전 표지가 `1111111`로 일치했다. 재시작을 포함한 제품 회귀도 통과했다. | **Verified** |
| IMP-F016 · 대화와 인계 문서 중 일부만 승계 | 잠금 없는 대조군은 현재 위치에 대화·문서가 각각 1개였다. 인계 레지스트리 잠금 중에는 마운트가 유지되고 열기 호출은 부분 실패를 반환했다. 현재 위치는 1/0, 옛 위치는 0/1이었다. 잠금을 풀고 재시도하자 현재 1/1, 옛 위치 0/0으로 끝났다. 부분 경고와 재열기·명시적 승계 두 재시도 경로를 제품 회귀에서도 확인했다. | **Verified** |

워크스페이스 서비스·실제 Windows 파일과 레지스트리 파일 잠금을 사용했다. 롤백 실패와 커밋 표지는 테스트 대역으로 제어했다. 7차 HTTPS·SSH 회귀는 현재 배포 EXE의 자격 증명 헬퍼, 로컬 Git·OpenSSH 및 루프백 시험 서버로 실행했다. 화면의 부분 승계 배너는 이번에 소스와 서비스 계약까지 대조했다. [9차 보고서](audit_report_9.md) · [시정 기록](remediation_9.md)

## 1차 검토 · 구현과 명세

### IMP-F017 · Major · 슬라이드를 재정렬한 PPTX가 예전 순서로 추출됨

**Needs Fix · 발표 자료 입력.** 두 장짜리 정상 PPTX의 슬라이드 본문을 그대로 두고 프레젠테이션의 슬라이드 목록 순서만 뒤집었다. 독립 판독기 `python-pptx`는 원본에서 **BUILD → RELEASE**, 재정렬본에서 **RELEASE → BUILD**를 반환했다. 제품의 `ExtractPptx`는 두 파일 모두 **BUILD → RELEASE**를 반환했다. 사용자가 발표 순서대로 번호나 절차를 물으면 모델이 뒤바뀐 자료를 읽는다.

`extractPptxRaw`는 ZIP의 `slideN.xml`을 수집해 파일명 숫자로 정렬한다. 현행 명세의 ‘숫자순’ 예시와 제품 테스트는 이 구현을 뒷받침해도 실제 발표 순서를 보장하지 못한다. Microsoft의 슬라이드 이동 예제도 프레젠테이션의 `SlideIdList`에서 순서를 변경한다. [제품 명세](../../spec.md#L359) · [추출기](../../internal/llm/multimodal/office_extract.go#L950) · [Microsoft Open XML의 슬라이드 이동 예제](https://learn.microsoft.com/en-us/office/open-xml/presentation/how-to-move-a-slide-to-a-new-position-in-a-presentation)

**수정과 재감사 조건.** 명세의 기준을 화면에서 보는 발표 순서로 정리한다. `p:sldIdLst`와 프레젠테이션 관계 파일에서 슬라이드를 찾아 표시 순번을 부여하고, 각 슬라이드의 표·노트 연결과 기존 입력 한도를 보존한다. 원본과 재정렬본의 결과 순서가 서로 뒤집히고 노트가 해당 장에 남는지 확인한다.

### IMP-F018 · Minor · Word에서 본문의 굵게와 기울임이 사라짐

**Needs Fix · DOCX 본문.** 같은 문단에 일반 글자, 굵게 표시한 `BOLDMARK`, 기울인 `ITALICMARK`를 넣었다. 화면에는 각각 `<strong>`과 `<em>`이 있었지만, 저장한 `word/document.xml`에는 문단 전체가 일반 글자 한 구간(`w:r`)으로 기록됐다. 텍스트는 온전하지만 강조의 구분은 사라진다. 로드맵은 인라인 서식을 지원 범위에 명시한다. [로드맵](../handoff/v0.7_roadmap_handoff.md#L146) · [문단 직렬화](../../frontend/src/lib/exportCapture.ts#L185) · [블록 형식](../../internal/export/types.go#L17) · [DOCX 작성기](../../internal/export/docx_writer.go#L63)

**수정과 재감사 조건.** 일반 텍스트 입력과 호환되는 서식 구간을 전달해 Word가 각 단어의 굵게·기울임을 읽을 수 있게 한다. 한 문단에서 일반→굵게→일반→기울임→일반이 정확한 구간에 적용되는지 XML 또는 Word 판독기로 확인한다.

## 2차 검토 · 실행 결과와 회귀 검출력

### DBG-F020 · Major · 차트 블록에서 직접 저장하면 네 형식 모두 차트가 빠짐

**Needs Fix · 차트의 저장 메뉴.** 화면에 빨간 막대 두 개가 그려진 응답을 열었다. 원본 캔버스에서 빨간 픽셀 31,836개를 읽은 뒤 메시지 하단과 차트 자체의 저장 메뉴로 각각 파일을 생성했다. 같은 차트를 다음과 같이 판독했다.

| 저장 형식 | 전체 메시지에서 저장 | 차트 블록에서 직접 저장 |
| --- | --- | --- |
| DOCX | 그림 1개, 내장 PNG의 빨간 픽셀 32,015개 | 그림 0개, 미디어 파일 0개. 제목만 존재 |
| PDF | 페이지 그림 1개, 75 DPI 렌더의 빨간 픽셀 19,630개 | 제목만 존재. 페이지 그림과 빨간 픽셀 모두 0개 |
| PNG | 빨간 픽셀 127,697개 | 1,360 × 624 픽셀 파일에서 빨간 픽셀 0개 |
| JPG | 빨간 픽셀 127,696개 | 1,360 × 624 픽셀 파일에서 빨간 픽셀 0개 |

화면은 선택한 차트 요소 자체를 내보내기로 전달한다. 복제 함수는 그 요소의 자식만 복제하고, 이미지 치환 함수는 복제본과 원본의 **하위** `.md-visual-block`만 조회한다. 이 조합에서 최상위 차트가 누락된다. 메시지 전체를 넘기면 차트가 하위 요소로 존재해 같은 함수가 성공한다. 생성된 DOCX·PDF를 열어 확인했고 PNG·JPG는 디코딩해 비교했다. [화면 계약](../../designs.md#L198) · [차트 버튼](../../frontend/src/lib/richRender.ts#L304) · [복제 함수](../../frontend/src/lib/exportCapture.ts#L53) · [이미지 치환](../../frontend/src/lib/clipboard.ts#L271) · [PDF 비교 이미지](evidence/audit_10_visual.png)

**수정과 재감사 조건.** 단독으로 전달한 차트 루트와 메시지 내부의 차트를 모두 원본 캔버스와 대응시킨다. 네 형식의 전체·블록 저장을 실제 메뉴로 실행하고, 단독 결과에도 같은 막대가 보이는지 독립 판독한다. Mermaid·코드 블록은 공통 진입점의 인접 회귀 대상으로 확인한다.

### DBG-F021 · Major · PDF에서 같은 양식을 세 번 그리면 두 번의 문구가 소실됨

**Needs Fix · PDF 텍스트 폴백.** 한 페이지의 세 위치에 같은 문구를 표시한 PDF 두 개를 생성했다. 하나는 문구를 세 번 직접 그렸고, 하나는 같은 Form XObject를 세 번 배치했다. 독립 판독기 `pypdf`는 양쪽에서 세 번을 읽었고 렌더 화면에도 세 줄이 보였다. 제품의 `ExtractPDFText`는 각각 **3회와 1회**를 반환했다. 별도 머리말이 있는 문서여서 추출은 성공으로 끝난다. 반복 라벨이나 확인 도장의 개수가 중요한 문서에서는 모델에 불완전한 본문이 전달될 수 있다. [PDF 추출기](../../internal/llm/multimodal/pdf_extract.go#L710) · [Form 호출 처리](../../internal/llm/multimodal/pdf_extract.go#L838) · [PDF 원문 화면](evidence/audit_10_visual.png)

**수정과 재감사 조건.** 현재 페이지 전체가 공유하는 방문 집합이 두 번째 정상 호출까지 막는다. 재귀 호출 경로에서 빠져나올 때 방문 표시를 해제하고, 깊이·처리량·출력 한도는 유지한다. 같은 양식을 세 번 순차 호출한 문서와 직접 세 번 쓴 문서가 모두 세 줄을 반환해야 한다.

## 3차 검토 · 보안 경계와 검증 한계

내보내기 서비스가 조언자의 도구 목록에 등록되지 않는지 소스와 `TestExportServiceUIOnlyAndSafety`로 확인했다. 이번 네 발견은 로컬 기능의 출력과 입력 해석에 관한 것이다. 새로 수용한 위험은 없다. 이전 감사에서 보류한 `SEC-F003`의 동시 파일 교체 조건은 이번 변경 검증의 범위 밖이며 종전 보류 상태를 유지한다.

브라우저 검증은 Windows 헤드리스 Edge에서 Wails 서버 모드의 제품 번들과 Go 서비스를 연결했다. 파일 선택기의 반환 경로만 가상 작업 폴더로 지정했다. PDF 생성에는 제품이 찾은 시스템 브라우저를 사용했고, 출력은 실제 파일로 읽었다. 복사 검증은 브라우저 메모리에서 클립보드에 전달된 MIME 데이터를 읽었다. 네이티브 WebView2 안의 파일 선택·취소, Word·한글·Notion에 직접 붙여넣기, 외부 LLM 계정과의 통신, arm64 하드웨어는 이번에 검증하지 않았다.

## 검증 기록과 판정 근거

- **재현 빌드.** 작업본의 격리 사본에서 `build.ps1 -Race`를 실행했다. Go vet 및 race 14개 패키지, Svelte 오류·경고 0건, Markdown·YAML·클립보드·내보내기 스크립트, Windows 빌드가 통과했다. 배포 EXE와 재빌드 EXE는 모두 23,536,640바이트, 제품 버전 0.7.0, SHA-256 `ACDAB0E9A83F9F0F9B2AA71FECEC4F1C6A64E782354A635502FD8C9FAF7765D8`였다.
- **기존 회귀.** 1~4·7~9차 보존 패치의 검사 25개와 제품에 들어온 감사 회귀 3개가 통과했다. 과거 SSH 시험용 의존성은 격리 사본의 대체 모듈 파일을 사용했다. 9차 시정 기록에 열거된 과거 증빙 30개의 SHA-256이 모두 일치했다.
- **정상 경로.** HWPX·IPYNB, 추출 예산·구조화 미리보기, 정규식 검색·문맥, 내보내기 서비스 등 지정한 기존 회귀 7개가 통과했다. 브라우저에서 전체 응답의 DOCX·PDF에 한글·표·끝 문구가 남았고 네 형식 모두 차트가 남았다. 서식 복사는 표와 그림을 담은 HTML과 끝 문구가 있는 일반 텍스트를 제공했고 선택 복사는 선택한 단어 하나를 전달했다. `Ctrl+=`의 콘텐츠 배율은 110%였다.
- **교차 판정.** 배포 EXE 재현과 기존 회귀 성공은 확인했다. 기존 검사가 관측하지 않던 입력 순서, 반복 횟수, 파일의 그림·서식 구간에서 반례가 발생했다. PPTX 명세의 숫자순 예시는 실제 발표 순서를 반영하도록 문서와 구현을 함께 고쳐야 한다. Minor 항목은 독립적으로 추적하되, Major 세 건의 재검증이 끝날 때까지 0.7.0은 HOLD다.

## 재실행

현재 작업본을 별도 폴더에 복사한 뒤 **그 복사본 루트에서** 실행한다. Windows Go 빌드 도구, 프로젝트 프론트엔드 의존성과 생산 번들, Edge, Playwright Core, Poppler가 필요하다. 아래 Python은 `python-pptx`, `reportlab`, `pypdf`, `Pillow`를 갖춘 인터프리터다. 이번 판독에 사용한 버전은 순서대로 1.0.2, 4.4.9, 6.21.4, 13.0.0이다. Playwright가 기본 모듈 탐색 경로 밖이면 `CM_AUDIT_PLAYWRIGHT`에 모듈 디렉터리를, Poppler가 PATH 밖이면 `CM_AUDIT_PDFTOPPM`에 실행 파일을 지정한다.

```powershell
$patch = 'D:/go/CodeMentor/docs/audit/evidence/audit_10_probes.patch'
git apply --check --whitespace=error $patch
git apply $patch
$runDir = Join-Path $env:TEMP ('codementor-audit10-' + [guid]::NewGuid().ToString('N'))
python audit10-fixture/setup-ui.py $runDir
$env:CM_AUDIT_INPUT = Join-Path $runDir 'input'
python audit10-fixture/gen-input.py $env:CM_AUDIT_INPUT
go test -count=1 -v -run '^TestAudit10' ./internal/llm/multimodal

go build -overlay (Join-Path $runDir 'overlay.json') -tags 'server,production' -trimpath -buildvcs=false -ldflags '-w -s' -o (Join-Path $runDir 'audit-server.exe') .
node audit10-fixture/capture.cjs $runDir
python audit10-fixture/verify-export.py $runDir
```

현 버전에서 새 Go 검사 두 개는 각각 정상 대조군이 통과하고 반례가 실패한다. 브라우저 저장·복사 검사는 결과를 `ui.json`에 기록하고, 독립 판독기는 `decoded.json`을 쓴 뒤 블록 차트 네 형식과 Word 인라인 서식에서 실패한다. 다음 감사에서 같은 판독 기준으로 수정 전후를 비교할 수 있다.

## 코더 인계

```text
D:\go\CodeMentor\docs\audit\audit_report_10.md의 네 발견을 명세 및 실제 코드와 대조해 수정하세요.
차트 단독 저장 4형식, PPTX 발표 순서, PDF 반복 문구, DOCX 서식 구간을 제공된 정상 대조군과 함께 재실행하세요.
PPTX 순서 계약은 문서와 구현을 함께 갱신하고, 9차 복구 회귀와 기존 증빙을 보존해 결과를 새 시정 기록에 남기세요.
```
