# Sub Audit Report — 답변 내보내기와 파일 재열기

## 1. Audit Metadata

- 감사 회차 1 · A02 · 2026-12-01 22:34 KST
- 관점은 사용자가 읽은 본문, 선택한 범위 및 Hand-off 내용을 외부 문서로 보존할 수 있는지다.
- 사용자 목표는 “좀 더 철저하게 모든 구현된 부분의 실동작을 검증하여 ai를 통한 분석 및 내용출력, 아웃풋을 저장하는 기능등을 정상적으로 잘 사용할수 있는지 감사.”
- Audit Basis는 Standard-backed이며 Standard Path는 `D:\go\CodeMentor\AI_AUDIT_DOC_STANDARD.md`이다. `AGENTS.md`, `spec.md` 902–905, 1328–1332행, 개별 보고서 계약을 적용했다.
- 실행 대상은 HEAD `3dc0b7bc1747e7e3f439478e579320edbdad6f5e` 위에 기존 미커밋 변경이 있는 작업 사본이다. 현재 배포용 `frontend/dist/assets/index-CAHKqGBF.js`의 SHA-256은 `0bbb6211d6518e70644f5a5006a6dca6e092a8e91039fb61bc5bb0fca212db87`이다. 기존 소스나 산출물을 덮어쓰지 않았다.

## 2. Assigned Scope

저장한 합성 세션을 Wails에서 복구한 다음 현재 Svelte 화면의 메시지, 선택, Hand-off 편집, Hand-off 미리보기의 저장 메뉴로 DOCX·PDF·PNG·JPG를 생성했다. 차트와 코드 단독 블록도 별도로 저장했다. 파일 확장자뿐 아니라 표의 마지막 셀, 끝 문장, 포함된 이미지와 색, PDF 인쇄면, Word의 실제 문서 내용과 페이지를 확인했다. 별도 실험으로 2D 캔버스, 인쇄 폴백, 렌더러 재시도, 큰 이미지 거부 후 재저장을 검증했다.

## 3. Excluded and Uninspected Scope

- 이 관점의 입력은 로컬 합성 응답이다. 유료 제공자의 추론 품질, 실제 사용자 세션 및 웹 서비스 호출은 이 결과의 범위 밖이다.
- 화면 클릭부터 Go 변환기·파일 저장까지 실제 코드를 사용했다. 대화상자의 반환 경로만 감사 폴더로 바꾼 Wails `server,production` 실행 파일과 Edge를 사용했다. 설치된 데스크톱 EXE의 네이티브 대화상자, 포커스 및 Microsoft Print to PDF 드라이버로의 사용자 제출은 여기서 검증하지 않았다. 인쇄 폴백에서는 Wails의 브라우저 탐색 실패 신호를 받아 준비된 스테이지를 Chromium 인쇄 엔진으로 PDF화했다.
- Word의 `ExportAsFixedFormat` 시도는 제한 시간에 결과가 없어 중지했다. 새 읽기 전용 Word 인스턴스로 6개 문서와 대조군을 열었고, 두 문서는 프린터를 거치지 않는 Word 페이지 메타파일로 화면도 검증했다. 다른 Office 제품 및 버전의 호환성은 미확인이다.

## 4. Evidence Examined

재검증용 임시 폴더 `C:\Users\temp\AppData\Local\Temp\cm-ma1-exports-c7e4f6c9e6`에 스크립트와 원본 파일을 보존했다. `docs/audit/evidence/audit_10_probes.patch`의 합성 세션·대화상자 대역과 `audit_14_probes.patch`의 렌더러 장애 주입·Word 페이지 리더만 재사용했다. 결과 파일과 모든 수치·판정은 이번에 생성했다.

| 사용 경로 | 실제 확인한 결과 |
| --- | --- |
| 전체 응답·Hand-off 편집·미리보기 | 각 4형식 저장. 본문 DOCX·편집 DOCX·미리보기 DOCX 모두 Word로 열림. 표 1개, 굵은 글씨, `EDGE5`, `FINALCODE`, `FINALMARK.` 보존. 같은 세 차트의 누락은 A02-F001에 기록. |
| 응답의 일부 선택 | 굵은 글씨 시작부터 목록 끝까지 선택해 4형식 저장. 선택 DOCX는 굵은 `SELECTED BOLD`를 보존하고 선택 뒤 표·끝 문장을 포함하지 않았다. 선택 PDF·이미지는 세 차트 모두 보존. |
| 단독 블록 | 인용 안의 차트만 골라 저장한 Word에는 초록 차트 1개가 있으며, 코드 단독 DOCX에는 `return FINALCODE`가 있다. |
| 직접 PDF와 인쇄 폴백 | 5열 표가 있는 본문은 두 경로 모두 A4 가로 약 842×595 pt, 각 3페이지였다. 폴백은 색 있는 차트 세 개, 마지막 셀과 끝 문장까지 보존했다. 수식 차이는 A02-F002에 기록. |
| 오류·복구 | 1,300행 코드 PNG 저장은 16,384 px 초과 안내를 표시하고 파일 생성 없이 종료했다. 같은 창에서 짧은 문서 재저장 성공. `TestExportServiceUIOnlyAndSafety`에서 저장 취소, 최근 폴더 복구, 도구 스키마 비노출 및 브라우저 부재 신호 통과. |
| PDF 엔진 장애 | 정상 Edge 1회, 첫 결과 미생성 후 Edge 2회째, 두 Edge 시도 실패 후 Chrome 1회째, 두 번째 런타임의 청소와 동시 실행, 사용자 지정 경로 대조를 포함한 6개 사례 통과. 모두 1페이지 실제 PDF를 다시 열어 `BEGIN_CONTENT`를 확인했다. |

주요 실행 명령은 아래와 같다. `$D`는 위 임시 폴더, `$Py`는 번들 Python이며 Go는 `GOFLAGS=-p=1`로 실행했다. `init.py`의 최초 준비는 비어 있는 별도 디렉터리가 필요하다. 파일을 보존한 채 재검증할 때는 기존 파일의 해시·구성·페이지를 우선 확인할 수 있다.

```powershell
go build -overlay "$D/run/overlay.json" -tags "server,production" -trimpath -buildvcs=false -o "$D/run/audit-server.exe" .
node "$D/audit.cjs" "$D/run"
node "$D/math-extra.cjs" "$D/run"
node "$D/mutate.cjs" "$D/run"
$env:MA_PRINT='1'
node "$D/audit.cjs" "$D/print"
Remove-Item Env:MA_PRINT
$env:CM_AUDIT14_DIR="$D/engine"
go test -p=1 -count=1 -v -overlay "$D/retry-overlay.json" -run '^(TestAudit14PDFService|TestExportServiceUIOnlyAndSafety)$' ./internal/app
& $Py "$D/verify.py"
& $Py "$D/images.py"
& "$D/word-open.ps1" -AuditRoot $D
```

`CM_AUDIT_PLAYWRIGHT`는 설치된 `playwright-core` 경로다. 한국어 검증 출력은 `PYTHONUTF8=1`로 읽었다. 합성 마크다운은 `body.md`, 원래 메시지·변형 생성기는 `init.py`, `mutate.py`, 클릭 및 오류 주입은 `check.cjs`, 측정은 `run/export-measures.json`, `files.json`, `word-open.log`, `retry-log.txt`에 있다. `run/output`과 `print/output`은 실제 파일을 담는다.

## 5. Findings

### [A02-F001] DOCX와 이미지 복구 경로에서 인용문·목록의 차트가 빠진다

- Area는 구현 정합성·변환 오류 복구다. **Major · Confirmed · Needs Fix · 확신 높음.**
- **기대**. `spec.md` 1331–1332행은 네 형식의 본문 보존과 2D 폴백의 차트 출력을 명시한다. 같은 질문에 대한 세 그래프의 의미는 문서 내 위치와 관계없이 보존되어야 한다.
- **재현**. 같은 응답에 빨간 막대 차트를 최상위, 초록 차트를 Markdown 인용, 파란 차트를 목록 항목에 넣는다. 세 차트 모두 화면에서 색 픽셀이 그려진 상태에서 메시지 전체를 DOCX·PDF·PNG·JPG로 저장한다. 별도 실행에서만 SVG foreignObject 그리기를 실패시켜 2D 경로로 PNG·JPG를 저장한다.
- **실제**. 라이브 캔버스의 목표색 픽셀은 각각 36,663 / 34,333 / 34,750이었다. 정상 PNG는 빨강·초록·파랑 146,119 / 136,966 / 138,607, 강제 폴백 PNG는 146,119 / **0 / 0**이었다. JPG도 정상 146,115 / 136,953 / 138,606에서 폴백 146,116 / **0 / 0**이 됐다. Word·OOXML 모두 전체, 선택, 편집, 미리보기 DOCX에서 그림이 각 **1개**였고 전부 빨간 차트였다. 정상 PDF·래스터의 초록·파랑은 존재했고 같은 초록 차트를 단독 블록으로 저장하면 DOCX에 34,154개 녹색 픽셀이 있었다. 오류 메시지는 없었다.
- **호출 및 원인**. `frontend/src/App.svelte:1542` → `domToExportBlocks` → `collectBlocksFromParent`. `frontend/src/lib/exportCapture.ts:278`, `:316`, `:332`의 목록·인용 분기는 자손을 텍스트/인라인 런으로 평탄화하고 종료한다. 변환한 자손 PNG가 상위 구조의 별도 이미지 블록으로 전달되지 않는다. `:827`의 2D 이미지 폴백이 같은 수집기를 쓴다.
- **영향·수정·재감사**. 사용자가 저장 성공을 확인하고 통계를 공유해도 그래프 일부가 사라진다. 목록·인용 속 자식 블록과 순서를 보존하고, `body.md`로 Word 관계·그림 수, 각 그래프 색, PDF, 강제 2D를 함께 비교한다. 글자 라벨만 남은 상태는 실패다.

### [A02-F002] 수식의 나눗셈·지수·제곱근이 저장 형식에 따라 바뀐다

- Area는 렌더링·문서 의미 보존이다. **Major · Confirmed · Needs Fix · 확신 높음.**
- **기대**. 화면에는 `x²+7`, 분자 r·분모 s인 분수, `√(n²+z²)`가 한 번씩 표시된다. 수식 전용 Word 객체나 특정 글꼴은 요구하지 않는다. 다른 표현을 쓰더라도 연산 순서와 피연산자는 보존돼야 한다.
- **재현·실제**. 인라인 `$x^2+7$`, `$\frac{r}{s}$`, 블록 `$$\sqrt{n^2+z^2}$$`를 저장했다. Word 실문서와 Word 페이지 메타파일에서 `x2+7`, `sr`, `n2+z2`가 보였다. 강제 2D PNG도 이를 그렸다. 직접 PDF와 일반 PNG는 인라인 수학 표현 뒤에 `x2+7`과 `sr`가 덧붙었다. 직접 PDF의 분수 복제와 블록 수식 중복은 페이지를 래스터화해 확인했다. 인쇄 폴백 PDF에서 분수는 정상이나 블록 수식은 근호가 빠져 `n²+z²`로 보였다. `math-comparison.png`, `print-math-detail.png`, `word-pages/mathDoc-1.png`, `word-open.log`가 대조 자료다.
- **호출 및 근거**. `frontend/src/lib/markdown.ts:127`은 KaTeX의 HTML+MathML을 생성하고 `:430`에서 정화한다. 실제 앱 DOM 세 수식 모두 TeX `annotation` 요소가 없었다. `frontend/src/lib/exportCapture.ts:96`와 `frontend/src/lib/clipboard.ts:665`는 이때 HTML 조판용 자손의 `textContent`를 채택한다. 분모와 분자가 DOM에 놓인 순서가 그대로 `sr`가 된다. `internal/export/pdf_export.go:75`의 독립 인쇄 HTML에는 앱의 KaTeX 스타일시트가 없다. 기본 이미지 캡처 역시 독립 XHTML을 작성한다. 인쇄 폴백에서 근호가 사라지는 단일 원인은 확정하지 않았다.
- **영향·수정·재감사**. 계산·알고리즘 설명의 의미가 바뀐다. 내보내기에서 신뢰할 수 있는 원문 또는 수학 구조를 보존하고, 각 형식에 한 가지 완전한 표현을 작성한다. 원문, Word, 직접 PDF, 인쇄 폴백, 기본·강제 PNG/JPG에서 분수선·위첨자·근호 및 중복을 독립 판독한다.

### [A02-F003] 블록 제곱근 뒤의 평문 결론이 기본 PNG·JPG에서 잘린다

- Area는 파일 완전성·회귀 검출이다. **Major · Confirmed · Needs Fix · 확신 높음.**
- **기대**. 이미지 높이가 한도 이내인 문서의 마지막 문장이 바뀌면 저장 이미지에도 바뀐 문장이 보여야 한다. `spec.md` 1331행과 사용자 목적이 근거다.
- **재현**. A02-F002 문서의 수식 다음 단락 `OTHEREND`만 `VVVVVVVV`로 바꾸고 동일한 제목으로 두 번 내보낸다. 두 번째 대조에서는 블록 수식에서 `\sqrt{…}`만 제거한 다음 동일한 문장 변형을 실행한다.
- **실제**. 근호가 있을 때 대조쌍은 각 1840×582 px였다. **PNG 쌍 전체 바이트의 SHA-256**은 둘 다 `acb0721b5e04e7eecd1dfe13962ae6f08e83e305cdbcc209942f21beda75c56f`, **JPG 쌍**은 둘 다 `7e46a731b3c6ef38c73668a2f697f19cd069d121dbb7720414dae177bd854380`이었다. PIL 픽셀 차이는 둘 다 없었다. 근호만 제거하면 1840×578 PNG의 변경 경계가 (71,369)–(205,388), JPG가 (64,368)–(208,392)로 나타났다. 직접 PDF·Word·강제 2D에서는 `OTHEREND`가 남았다. 일반 PNG의 화면 확인에서도 마지막 줄 표시가 없었다.
- **호출 및 근거**. `frontend/src/lib/exportCapture.ts:740`의 앱 문서 호스트 측정 후 `:778`에서 독립 XHTML을 구성하고 `:815`에서 정해진 면적으로 그린다. 라이브 DOM의 근호 SVG 폭은 `400em`, 화면 수식 블록의 높이는 약 39 px였다. 페이지 스타일 적용 환경 차이는 유력한 설명이며, 어느 CSS 선언이 절단을 결정하는지는 격리하지 않았다. 현상과 원인 가설을 구분한다.
- **영향·수정·재감사**. 수식 자체와 독립된 최종 권고·결론도 저장 성공 상태에서 사라진다. 측정과 캡처가 동일한 조판 결과를 사용하도록 수정하고, `math-png.png` 대 `mut-tail-png.png`, `no-root-png.png` 대 `no-root-mut-tail-png.png` 및 동명 JPG 쌍의 결론을 픽셀과 육안으로 재검증한다.

## 6. Uncertainties and Clarifications Needed

수학 표현의 편집 가능 여부 또는 Word 수식 객체 채택은 제품 설계 선택이다. 원문과 저장 결과의 의미 차이, 제목과 무관한 마지막 문단 소실은 그 선택을 기다리지 않고 검증할 수 있다. A02-F002의 인쇄 폴백 근호 소실 세부 원인과 A02-F003의 CSS 최소조건은 미확정이다. 사용자 승인에 의한 위험 수용은 없다.

## 7. Perspective Decision

**HOLD.** 네 경로에서 저장 서비스 호출과 실제 파일 생성·재열기는 확인했다. 수식이 없는 일반 차트·표의 기본 PDF/PNG/JPG와 PDF 장애 복구에 대한 양성 결과도 있다. 동시에 화면에 보이던 그래프, 수학 연산자, 결론이 정상 응답으로 저장된 파일에서 사라지는 세 가지 차단 사유가 있다.

- Pass 1의 문서·구현 정합성 및 Pass 2의 출력 완전성 모두 수정이 필요하다. Pass 3은 이번 범위에서 내보내기 서비스의 AI 도구 비노출·취소 후 파일 쓰기 방지의 기존 테스트를 재실행했다. 외부 침투·전체 보안 범위는 조사하지 않았다.
- 통과 전 A02-F001~003의 대조군과 결함 입력을 같은 화면·메뉴로 재실행하고 Word·PDF·이미지 디코더에서 의미와 끝 문장까지 확인한다. 저장 성공 알림, 정상 ZIP 형식 또는 통과 테스트 수만으로 닫을 수 없다.
- 코더 인계 시 이 원본 보고서 `D:\go\CodeMentor\docs\multi_audit\1\sub_audit_02_exports.md`의 각 재현과 원본 파일을 대조하고, 수정 전후 출력 및 같은 방법으로 다시 연 페이지를 확보한다.
