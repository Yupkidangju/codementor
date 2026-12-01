# Sub Audit Report

## 1. Audit Metadata

| 항목 | 값 |
| --- | --- |
| Audit Turn | 1 · A05 |
| Perspective | Windows 데스크톱 사용자가 화면에서 수행하는 분석·저장·다시 열기 |
| User Goal | 구현된 기능을 실제로 사용해 AI 분석, 내용 출력과 산출물 저장이 정상인지 검증 |
| Audit Basis | Standard-backed |
| Standard Path | `D:\go\CodeMentor\AI_AUDIT_DOC_STANDARD.md` |
| 생성 | 2026-12-01 22:41 KST, Windows amd64, 프로젝트 현재 작업 트리 |
| 제품 | `bin/CodeMentor.exe`, FileVersion/ProductVersion 0.8.0, Go 1.27.1, Wails v3.1.0, production 태그, SHA-256 `63992b16ba891eb54439b8d4644a4e93b1076329e4baa6662e90961fd290e154` |
| 소스 기준 | HEAD `3dc0b7bc1747e7e3f439478e579320edbdad6f5e`에 작업 트리 수정 사항이 존재했다. 현재 `frontend/dist`의 진입 HTML·JS·CSS가 모두 실행 파일에 바이트 단위로 들어 있음을 확인했다. |

## 2. Assigned Scope

로컬 폴더 선택 → 제공자·모델 설정 → 파일 첨부 → 질문·응답 → 표와 리치 콘텐츠 표시 → 답변/Hand-off 저장 → 세션 복원 경로를 점검했다. 파일 선택·저장 대화상자, 최근 저장 폴더, 확인·취소, Hand-off 생성·조회·수정·삭제·충돌, 스킬 초안·승인 저장, Windows 빌드·배포 구성도 포함했다. 판정 기준은 사용자가 선택한 출력에 실제 본문·수식·도표·끝부분이 보존되고 다시 열 수 있는지였다.

## 3. Excluded and Uninspected Scope

- 모델은 키가 필요 없는 루프백 OpenAI 호환 HTTP fixture다. 설치된 EXE가 실제로 HTTP 요청과 SSE 응답을 처리했다. 상용 모델의 분석 정확도, 과금·인증·네트워크 장애, 라이브 검색·원격 Git과 Gemini 원격 미디어는 이 관점에서 미검증이다.
- 기본 워크스페이스·모델·저장 폴더를 포함한 Windows amd64 재시작을 검사했다. ARM64/Windows 10 기기, 설치 프로그램, 온라인 CI 결과, 외부 배포 EXE와 로컬 EXE의 동일성, 브라우저 없는 PDF 인쇄 폴백은 미검증이다.
- 일반 텍스트 첨부 및 표·코드·수식·Mermaid·Chart가 포함된 저장을 검사했다. 모든 미디어 형식, 선택 범위/블록별 개별 저장, 클립보드 대상 앱, 화면 읽기 프로그램·키보드만 사용하는 전체 여정은 미검증이다.

## 4. Evidence Examined

독립 재검사용 임시 증거 루트는 `C:\Users\temp\AppData\Local\Temp\CodeMentor-A05-fd74083b82`다. 아래 상대 경로는 이 루트 기준이다. 제품 소스·테스트·설정 편집 없이 Windows UI Automation으로 소유 창의 컨트롤을 조작했다. Windows 네이티브 대화상자에서는 해당 프로세스의 파일명 입력·저장·취소 버튼을 사용했다. 응답과 Hand-off의 저장은 실제 화면 메뉴에서 시작했다.

| 실동작 | 입력·관찰·산출물 | 결과 |
| --- | --- | --- |
| 최초 실행·격리 | 실제 제품 AppData는 첫 기동부터 임시 폴더였다. 첫 기동의 WebView2는 Wails가 환경 옵션을 비워 기본 Roaming 경로를 열었다. 사용자 화면 조작 전 해당 프로세스를 종료하고 `APPDATA`까지 임시 경로로 재지정해 재실행했다. 이후 `profile/CodeMentor`와 `wv/CodeMentor.exe`를 확인했다. | 이후 UI 검사는 격리된 앱·WebView 프로필에서 진행 |
| 작업 폴더 | 빈 홈에서 `로컬 폴더` → Windows 폴더 선택기로 `workspace` 지정 → Files에서 파일 트리·검색·체크박스 → Composer의 `sample.py` 칩. `start.json`, `connected.json`, `files.json`, `filtered.json` | 통과 |
| 제공자·첨부·내용 출력 | Settings의 OpenAI 호환 탭에서 루프백 주소 입력 → 키 없이 모델 1개 조회·프로필 저장 → Files의 `sample.py` 첨부 후 질문 → 화면에 한국어 문단과 `sample.py / 4139` 표 표시. 두 번째 첨부 요청에서 서버가 실제 파일 원문 `ANSWER = 4139`를 받았다. `modelafter.json`, `reply.json`, `provider.jsonl`의 `hasLiteral=true` | 로컬 호환 API 전송·응답·렌더링 통과 |
| 세션·재실행 | 새 대화 0개 메시지 → 기존 2개 메시지 대화 다시 열기 → 두 번째 질문 → 이름 변경·검색 → 제품 종료 후 같은 프로필로 재실행. 작업 폴더·활성 스킬 1개·모델·4개 메시지·변경한 세션명 복원. `sessions.json`, `reopened.json`, `renamed.json`, `restarted.json`, `restartSessions.json` | 통과 |
| Hand-off 수명주기 | 새 문서 직접 작성·디스크 확인, 답변의 초안 생성·명시적 생성 전 파일 수 유지, 제목 수정, 삭제 취소·재요청 확인·실제 목록 제외. 외부 편집이 생긴 소유 문서 저장 시 충돌 모달을 확인했다. 취소 후 디스크의 외부 표식이 남았고 명시적 덮어쓰기 후 편집 내용이 저장됐다. `created.json`, `drafted.json`, `edited.json`, `confirmation.json`, `deleted.json`, `drift.json`, `overwrite.json` | 정상 생성·충돌·수정·삭제 경로 통과. 반복 초안은 F004 |
| 스킬 | 답변에서 `스킬 초안 ↗` 선택. 일반 답변을 반환하는 fixture에서 유효 JSON 오류와 미저장을 확인했다. 유효한 스킬 JSON으로 전환하고 재시도하자 표준 규격 통과 및 편집 모달이 열렸다. 승인 전 파일 0개, `저장 후 바로 켜기` 후 전용 저장소에 `audit-skill/SKILL.md` 134바이트와 `references/notes.md` 8바이트 생성, 슬래시 스킬 버튼 활성, 재실행 후 활성 1개. `skilldraft.json`, `skillvalid.json`, `skillSaved.json` | 실패 처리·승인 저장 통과 |
| 기본 내용 저장 | Hand-off에서 DOCX 2,478바이트, PDF 27,457바이트, PNG 38,941바이트, JPG 30,493바이트를 네이티브 대화상자로 저장했다. DOCX에 표 1개와 한글·숫자, PDF에 한글·숫자가 있었고 PNG/JPG는 1840×542로 디코딩됐다. PNG 이미지에서 표의 열과 본문을 직접 읽었다. 별도로 답변에서도 DOCX와 재실행 후 PDF를 저장했다. `out/`, `artifacts.json` | 단순 문서 통과. 답변 제목은 F003 |
| 취소·최근 폴더 | 첫 DOCX 대화상자는 Documents에서 시작했다. 임시 `out`에 저장한 뒤 PNG 대화상자를 취소했고 출력은 기존 DOCX만 남았다. 다음 JPG 대화상자는 `out`에서 열려 파일명만 입력해 저장했다. 제품을 정상 종료·재기동한 뒤의 답변 PDF도 같은 디렉터리에서 시작했다. `dialog-history.jsonl`, 출력 파일, 격리 프로필의 `lastExportDir` | 통과 |
| 리치 출력 | `rich.md`의 근호, 한글 Mermaid 흐름도, 단일 막대 Chart, 마지막 Python 코드를 사용했다. DOCX 내부에 그림 2개, PNG/PDF의 도표, UI 미리보기 끝의 `ANSWER = 4139`를 확인했다. `richPreview.json`, `out/audit-rich.*`, `audit-rich.pdf.render.jpg` | F001·F002 |
| 패키징 | `go version -m bin/CodeMentor.exe`, `Get-FileHash bin/CodeMentor.exe`, `bundle.json`. `README.md:57`, `.github/workflows/ci.yml` 및 `release.yml`의 Windows 빌드·업로드·태그별 릴리스 구성 정적 대조 | 로컬 amd64 앱 실기동, 나머지 배포 경로는 구성 확인 |

진입점은 `main.go`, `internal/app/{workspace_service,chat_service,export_service,handoff_service,skill_service}.go`, `frontend/src/App.svelte`, `components/{Composer,HandoffDrawer,MessageItem,SessionsDrawer,SettingsDrawer,SkillAuthorModal}.svelte`, `frontend/src/lib/{markdown,clipboard,exportCapture}.ts`에서 대조했다. OS 대화상자 기록은 `dialog-history.jsonl`, 제품 UI 트리는 이름별 JSON, 출력 검증은 `python verify_outputs.py`에 남겼다. PDF의 독립 시각 확인은 Windows.Data.Pdf를 사용한 `pdf_render.ps1 audit-rich.pdf` 결과다. 감사 앱과 루프백 서버는 종료했다.

## 5. Findings

### [A05-F001] 근호가 포함된 이미지에서 마지막 코드가 잘리고 PDF에서 피연산자가 중복된다

- **Pass / Pattern / Area** — Implementation Compliance 및 Debug · 최종 출력 충실도 · KaTeX와 PNG/JPG/PDF.
- **Severity / Status / Confidence** — Major · Confirmed / Needs Fix · 높음.
- **Expected Basis** — 사용자가 요청한 분석 내용 전체 저장, `spec.md:388`의 수식 표현, `designs.md:175`의 Hand-off 리치 콘텐츠 저장.
- **Actual / Evidence** — `rich.md`의 `$\sqrt{x}$` 아래에 Mermaid, Chart, 마지막 Python 코드 `ANSWER = 4139`가 있다. 미리보기에는 끝줄까지 있다. 정상 저장된 `out/audit-rich.png`는 수식이 ‘√x x’로 보이고 큰 공백 뒤에서 본문이 밀려 차트 하단에서 이미지가 끝난다. 같은 입력의 `out/audit-rich-repeat.jpg`도 동일하다. 수식을 일반 `x`로 바꾼 `rich-control.md`는 동일한 1840×1424 크기의 `out/audit-rich-control.png`에 마지막 코드가 온전히 나온다. Windows.Data.Pdf로 렌더한 `audit-rich.pdf.render.jpg`에서는 공백과 중복 피연산자를 확인했다. PDF의 끝 코드는 보존됐다.
- **Impact** — 사용자는 성공 메시지를 받고도 분석 결과 마지막의 코드나 결론을 빠뜨리거나 다른 수식 표현을 전달할 수 있다.
- **Suggested Action** — KaTeX를 외부 CSS에 의존하지 않는 단일 표현으로 변환하고, 실제 이미지에 사용할 스타일·DOM과 같은 조건에서 높이를 측정한다. `frontend/src/lib/clipboard.ts:590`, `frontend/src/lib/exportCapture.ts:718`의 측정과 SVG 문서 조립 경로를 확인한다.
- **Re-audit Method** — 동일 fixture와 단일 변수 대조군을 Windows EXE에서 PNG·JPG·PDF로 내보낸다. 세 형식 모두 피연산자가 한번만 나오고, 이미지 마지막 줄이 원문과 일치해야 한다. 파일 생성·헤더·픽셀 수만으로 판정할 수 없다.

### [A05-F002] DOCX 내보내기가 제곱근의 연산자를 없앤다

- **Pass / Pattern / Area** — Implementation Compliance · 산출물 의미 보존 · DOCX 인라인 수식.
- **Severity / Status / Confidence** — Major · Confirmed / Needs Fix · 높음.
- **Expected Basis** — 수식을 지원하는 리치 콘텐츠를 Word 문서로 저장하는 사용 경로에서 수학적 의미가 보존돼야 한다. 편집 가능한 Word 수식 형식은 별도 요구로 가정하지 않았다.
- **Actual / Evidence** — 실제 `out/audit-rich.docx`의 `word/document.xml`에서 해당 문단이 `수식 x`와 폭 없는 문자로만 남았다. 근호, 원문 LaTeX, 수식 개체가 없다. ZIP의 두 그림은 흐름도와 차트이며 마지막 코드는 Word 본문에 있다. `rich.md`, `artifacts.json`, `frontend/src/lib/exportCapture.ts:96`의 TeX annotation / HTML 텍스트 처리와 대조했다.
- **Impact** — 파일을 정상적으로 열어도 `√x`의 의미가 `x`로 바뀐다. 분석·설계 문서의 계산식이 달라진다.
- **Suggested Action** — 수식 원문 또는 표현을 DOCX 직렬화까지 보존한다. 지원하지 않는 수식의 경우에도 원문 LaTeX를 포함시키는 방법이 있다.
- **Re-audit Method** — 수식 입력 전후의 내보내기 블록과 실제 OOXML을 검사하고, Word 호환 뷰어에서 근호·분수·지수가 각각 보존되는지 확인한다. Mermaid·Chart 그림 개수로 수식의 정상 여부를 판단하지 않는다.

### [A05-F003] 답변의 첫 제목이 Word·PDF 본문에 두 번 나타난다

- **Pass / Pattern / Area** — Debug · 내용 중복 · 답변 전체 내보내기.
- **Severity / Status / Confidence** — Minor · Confirmed / Needs Fix · 높음.
- **Expected Basis** — 대화 화면에 한 번 나타난 제목을 포함한 답변 전체 저장.
- **Actual / Evidence** — 답변은 `# A05 결과`로 시작한다. `out/audit-answer.docx`의 첫 두 텍스트가 모두 `A05 결과`이고 `out/audit-answer-restarted.pdf`에도 연속 두 번 나타난다. `MessageItem.svelte:735`는 답변 전체를 제목 힌트로 전달하고 `App.svelte:1537`은 첫 줄 기반 제목과 본문을 별도로 내보낸다.
- **Impact / Suggested Action** — 공유 문서에 불필요한 중복 제목이 생긴다. 파일명 제안은 유지하고 본문 첫 제목과 같은 표시 제목은 한 번만 쓴다.
- **Re-audit Method** — 첫 줄이 Markdown 제목인 답변, 일반 문단으로 시작하는 답변, 본문 제목과 별도의 제목을 지정한 Hand-off를 각각 내보내 표시 제목을 비교한다.

### [A05-F004] 같은 날 두 번째 답변을 Hand-off로 저장하면 기본 파일명이 충돌한다

- **Pass / Pattern / Area** — Debug · 반복 저장의 복구 안내 · 답변→Hand-off 초안.
- **Severity / Status / Confidence** — Minor · Confirmed / Needs Fix · 높음.
- **Expected Basis** — 원본 덮어쓰기를 방지하면서 별개의 답변도 화면에서 새 문서로 저장하는 일반적 사용 흐름. 기존 파일 보호 동작은 통과했다.
- **Actual / Evidence** — 같은 워크스페이스의 두 답변에서 `Hand-off 초안 ↗`을 선택할 때 `internal/app/handoff_service.go:215`의 고정 `session-handoff`를 제안한다. 첫 생성 후 두 번째 기본값 저장에서 `handoff file already exists (O_EXCL protected)`가 그대로 나왔다. 슬러그를 `audit-second`로 바꾸면 저장됐다. `collisionSecond.json`, `collisionRecovered.json` 및 서로 다른 두 파일을 확인했다.
- **Impact / Suggested Action** — 사용자가 직접 파일명 충돌을 해석하고 고쳐야 한다. 기존 원자적 O_EXCL 보호를 유지하고 새 슬러그를 제안하거나 한국어로 변경 방법을 알려준다.
- **Re-audit Method** — 같은 날짜·워크스페이스에서 서로 다른 두 답변을 차례로 저장하고 이름 안내, 첫 파일 보존, 둘째 파일의 정상 생성을 확인한다.

## 6. Uncertainties and Clarifications Needed

1. `spec.md:1202`의 Hand-off 예시에는 `doc_id`와 `source_files`가 있다. 첨부 파일로 답한 뒤 생성한 실제 `2026-12-01_session-handoff.md`에는 두 필드가 없었다. 서비스는 응답 메시지의 `ToolReads`에서만 출처를 모으며 초안 단계에는 문서 ID가 없다. 첨부 파일까지 provenance에 포함할지, 최종 저장 시 예시 필드를 필수화할지는 계약 확인 대상으로 남겼다.
2. 네이티브 EXE가 일반 응답 및 스킬 JSON을 처리한 증거는 fixture에 대한 결과다. 실제 상용 모델의 품질·실계정 장애에는 별도 증거가 필요하다.
3. 제품 소스와 현재 빌드 결과의 완전한 재현 빌드 비교는 이 관점에 포함하지 않았다. Windows 빌드 정의와 현재 EXE의 증거를 분리했다. 기존 사용자 프로필의 전후 바이트 비교는 수행하지 않았다.

## 7. Perspective Decision

**HOLD.** Windows amd64에서 루프백 모델을 사용해 파일 원문 전달, 답변 표시, 세션 재열기, 네이티브 저장과 취소, 최근 폴더 복원, Hand-off·스킬 승인 저장이 실제로 동작했다. 수식이 포함된 경우 PNG/JPG에서 끝부분이 누락되고 DOCX에서는 수식의 의미가 달라져, 사용자가 작성된 분석 결과를 온전히 저장할 수 있다는 판정을 보류한다. 보안 관점에서는 정상적인 승인·취소·충돌 처리와 fixture 원본 분리를 확인했다. 권한 경계 전체에 대한 보안 판정은 이 보고서 범위 밖이다.
