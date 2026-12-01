# Sub Audit Report

## 1. Audit Metadata

- 감사 순번 1, 원본 ID A03, 관점은 저장 무결성·동시성·실패 복구·입출력 신뢰 경계다.
- 사용자 목표는 AI 분석, 결과 출력, 산출물 저장을 포함한 구현 기능의 실사용 가능성을 검증하는 것이다.
- 기준 모드는 Standard-backed다. 기준 파일은 `D:\go\CodeMentor\AI_AUDIT_DOC_STANDARD.md`, `AGENTS.md`, `spec.md`, `DESIGN_DECISIONS.md`다. 개별 보고서 계약은 `multi-audit/references/report-contract.md`를 적용했다.
- 2026-12-01 22:32 KST 작성. Windows amd64, Go 1.27.1, Microsoft Edge 158.0.4370.45. 조사 기준은 HEAD `3dc0b7b` 위의 현재 작업 트리다. 내보내기 서비스 등 미커밋 변경을 포함했다.
- **판정 HOLD.** 완료 통지까지 받은 대화가 정상적인 다음 조작으로 디스크에서 사라졌다. 핸드오프와 활성 스킬도 오류 반환 후 디스크 변경이 확인됐다.

## 2. Assigned Scope

로컬 작업공간의 인덱스와 첨부 파일에서 실제 서비스 요청, 스트림 결과, 세션 JSON, 재시작 복원, 핸드오프 Markdown, 승인된 SKILL.md, DOCX·PNG·JPG·PDF 저장까지 추적했다. 일반 조작의 중첩과 파일 교체 실패를 별도로 검사했다. Windows 파일·키 저장소, 출처가 있는 도구 호출, 브라우저 캡처 보존, PDF 임시 파일과 시작 시 정리를 관련 경계로 확인했다.

## 3. Excluded and Uninspected Scope

- 상용 모델의 실제 답변 품질, 원격 계정/업로드·검색·Git 인증은 미검증이다. 테스트 서버, 합성 키, 모의 Git runner를 사용했다. 캡처·PDF 출력에는 설치된 실제 Chromium을 사용했다.
- Wails 네이티브 저장 대화상자의 사용자 클릭, 기본 인쇄 창, 전 UI의 시각적 상호작용은 이 관점에서는 미검증이다. 파일 선택만 대체한 내보내기 서비스의 최종 파일을 검사했다. PNG·JPG 입력은 생성한 정상 이미지다. 2배율 DOM 캡처의 시각 품질은 이 두 파일로 판정하지 않는다.
- 일반 파일시스템 동작과 저장 경계의 방어 코드만 조사했다. 악용 시도, 공격 재현, 실계정 접근, 다양한 환경 전체의 입증은 범위에 포함하지 않았다. 일반 빌드·릴리스 자체의 보증이나 UI 전체에 대한 판정도 이 보고서에서 주장하지 않는다.

## 4. Evidence Examined

제품 소스는 `internal/app/{bootstrap,workspace_service,chat_service,handoff_service,skill_service,export_service}.go`, `internal/{export,handoff,skills,session,workspace,secret}`, `internal/llm/multimodal/{router,pdf_extract}.go`, 해당 Go 테스트 및 `frontend/src/App.svelte`, `components/{Composer,HandoffDrawer,SkillAuthorModal}.svelte`를 중심으로 확인했다. 문서 기준은 `spec.md` §9.2, §9.3, §17 및 핸드오프·스킬·첨부·내보내기 계약과 ADR-003, ADR-014, ADR-018이다.

| 경로 | 실행·관찰 결과 |
| --- | --- |
| 실제 첨부 → 모의 AI → 저장 | TLS 수신측에서 `review.txt`의 실제 내용이 들어 있는 요청에만 응답했다. 완료 이벤트 후 디스크에서 사용자 메시지의 첨부 1개, 답변 본문, complete, 16토큰을 확인했다. 작성된 핸드오프는 새 런타임에서 원문 그대로 다시 열렸다. 원격정리와 겹친 세션은 F001이다. |
| 중단과 다음 요청 | 첫 스트림의 `Partial-42` 델타를 수신한 뒤 CancelRun 호출, 종료 사유 cancelled 확인. 동일 세션에서 새 요청이 complete로 끝났다. 새 SessionStore가 부분 답변·중단 상태와 다음 완전한 답변을 포함한 4개 메시지를 복원했다. |
| 동시 파일 저장 및 소유권 | 동일 날짜·slug에 8개 생성 요청을 동시에 보냈다. 1개 생성, 7개 충돌, 레지스트리 1개였다. 서로 다른 저장 위치 8개로 동시에 보낸 DOCX 8개 모두 각 파일의 고유 본문과 일치하고 임시 파일은 없었다. 레지스트리 교체 실패는 F002다. |
| 최종 산출물 재판독 | DOCX 2,242 B의 word/document.xml에서 한글 원문을 확인했다. 48×24 PNG 107 B, JPEG 618 B를 포맷별로 디코딩하고 입력 바이트와 비교했다. Edge PDF 23,573 B를 PDFium으로 렌더링해 제목·한글·영문의 가독성을 확인했고 pypdf 6.21.4에서 같은 본문을 읽었다. 실제 저장 폴더를 새 ConfigStore에서도 확인했다. PDF 재첨부는 F004다. |
| 실제 PDF 생성 중 시작 시 정리 | 400문단을 Edge로 인쇄하는 중 생성된 doc.html을 관측한 후 같은 앱 경로로 두 번째 Runtime을 시작했다. 별도로 둔 종료된 작업 폴더·잠금은 제거됐고 실제 출력 작업은 보존됐다. 최종 파일 100,183 B, pypdf 12쪽·원문 400회, tmp_export 잔여 0개. 같은 프로세스 내 두 Runtime이고, 별도 기존 테스트에서는 Windows 파일 잠금 자체도 검증했다. |
| 회귀 테스트 16개 | 작업공간 복원·프리뷰/전송 일치·live PDF 교체·저장 실패 시 오류 이벤트·Gemini 참조 즉시 보존 및 삭제 재시도·스킬 저장·원격 핸드오프 격리·세션 CRUD·DOCX 서식과 중첩 목록·실행 중 PDF 잠금 보존이 포함된다. 5개 패키지에서 상위 테스트 16개 통과. |
| 추가 경계 회귀 테스트 11개 및 실제 브라우저 1개 | 테스트 salt로 실제 Windows DPAPI 암복호화, 평문·버퍼 소거를 검사했다. 작업공간 읽기 전용 필터·UTF-8·구조화 미리보기, AI 핸드오프 권한·토큰·중단 시 메타데이터, 검색 5개 어댑터·429 대체, 모의 Git 메타 실패 시 작업트리 롤백이 통과했다. 실제 브라우저와 로컬 미리보기·모의 Gemini를 연동해 세션 JSON에는 캡처 바이너리가 없고 조회용 ID 및 기록이 남으며 Disconnect 후 이전 미리보기가 만료됨을 확인했다. |

**재실행 위치와 자료.** 임시 폴더는 `C:\Users\temp\AppData\Local\Temp\cm-a03-c4cc28eb2845`다. 운영 저장소를 읽거나 쓰지 않는 프로젝트 복사본이다. 원본 internal 파일 121개와 사본 121개의 SHA-256 차이는 0개였다. 추가 테스트는 사본의 `internal/app/a03_audit_test.go`에만 있으며 SHA-256은 `2e3f3060dd14c753e8991539e3922c0969f3bbc6c48c9fd412f1a35452755022`다. 실행 자료는 사본의 `baseline-final.log`, `boundary.log`, `browser-session.log`, `a03.log`, `cancel.log`, `pdf-full.log`, `live-sweep.log`, `concurrent.log`, `pdf-to-model.log`와 `evidence/`에 남겨 두었다. 해당 임시 폴더는 장기 보존이 보장되지 않는다.

```powershell
Set-Location 'C:\Users\temp\AppData\Local\Temp\cm-a03-c4cc28eb2845'
$env:GOFLAGS='-p=1'
$env:GOMAXPROCS='2'
$env:GOCACHE=Join-Path (Get-Location) 'gocache'
$env:GOPROXY='off'
$env:A03_EVIDENCE=Join-Path (Get-Location) 'evidence'
$env:A03_PDF=Join-Path (Get-Location) 'evidence/TestA03ConfirmedExports-3995344717/out/a03.pdf'
go test -v -count=1 ./internal/app -run '^TestA03(CleanupInterleaving|HandoffRegistryLock|SkillOverwrite|PDFTextModel)$'
go test -v -count=1 ./internal/app -run '^TestA03(CancelRetry|ConcurrentWrites|ConfirmedExports|LivePDFSweep)$'
go test -v -count=1 ./internal/app -run '^TestBrowserChatIntegrationSessionZeroBinaryAndRaceSafety$'
```

첫 명령의 네 테스트는 보존 기대값에서 각각 실패하는 것이 이번 관측이다. 기존 패키지 회귀는 `go test -count=1 -v`에 각 표의 기능을 검증하는 테스트명 패턴을 지정했다. 초기 cold build 중 Go 도구가 메모리 오류로 종료된 기록이 있다. 재시도는 GOMAXPROCS=2에서 선택 16개·5개 패키지 모두 완료됐다. 기본 샌드박스에서 Edge 프로세스 시작은 권한 오류로 실패해, 실브라우저 검증은 승인된 샌드박스 외부 실행에서 동일한 임시 경로로 수행했다. 두 환경 결과를 구분했다.

## 5. Findings

### [A03-F001] 원격정리가 끝날 때 이미 저장된 대화 한 턴이 조용히 사라짐

- Pass / Pattern / Area — Debug, DBG-002 및 TEST-001, 동시 세션 영속화.
- Severity / Status / Confidence / Owner — **Critical / Needs Fix (Confirmed) / 높음 / Coder**.
- Expected — `spec.md:298`의 정상 종료는 세션 저장 성공을 뜻하고 원격정리 계약(`spec.md:857`)은 해당 임시 파일들의 상태를 변경한다. 완료된 대화 내용과 사용량이 이후에도 보존되어야 한다.
- Actual / Evidence — 원격 파일 1건을 가진 테스트 세션에서 `CleanupRemoteFiles`의 정상 DELETE 응답만 대기시켰다. 그 사이 별도 공개 서비스 호출로 로컬 파일을 첨부한 메시지를 전송하고 완료 이벤트와 저장된 답변까지 확인했다. DELETE를 성공시킨 후 새 Runtime으로 다시 열면 **메시지 2→0, 총 토큰 16→0, remote 상태 deleted**였다. 오류가 없었고 별도로 작성해 둔 Markdown은 유지됐다.
- Cause / Impact — `internal/app/chat_service.go:336` 인근에서 정리 전 전체 세션을 읽고 네트워크 왕복 후 `:375`에서 그 복사본 전체를 저장한다. 동시 답변도 `:1107`에서 전체 세션을 저장한다. 개별 파일의 원자적 교체로는 오래된 복사본을 막지 못한다. `frontend/src/App.svelte:1508`은 정리 중 상태를 설정하지 않으며 `:1416`의 전송은 정리 중에도 가능하다. 사용자가 다시 실행해도 완료된 분석·첨부 이력과 사용량을 찾을 수 없다.
- Suggested Fix / Re-audit — 네트워크 작업 뒤 최신 세션에 해당 원격 참조 상태만 원자적으로 병합한다. 같은 세션을 변경하는 다른 경로에도 공통 필드 단위 갱신 또는 버전 검사를 적용한다. `TestA03CleanupInterleaving`의 DELETE 지연·완료 순서를 유지하고, 재시작 후 2개 메시지·첨부·16토큰·삭제 상태가 동시에 남는지 확인한다. 정리 도중 삭제한 세션도 되살아나지 않는지 별도 확인한다. 후자는 이번 실측과 구분한다.

### [A03-F002] 핸드오프 레지스트리를 교체할 수 없을 때 수정·삭제 실패 결과와 디스크가 어긋남

- Pass / Pattern / Area — Debug, TEST-001, 핸드오프 Markdown 및 소유권 레지스트리의 일관성.
- Severity / Status / Confidence / Owner — **Major / Needs Fix (Confirmed) / 높음 / Coder**.
- Expected — `spec.md:274–287`의 레지스트리·파일 SHA-256 기반 수정/삭제 정책과 오류 후 안전한 재시도. 작업 전체를 완료할 수 없으면 사전 상태 보존 또는 명시적인 복구 상태가 필요하다.
- Actual / Evidence — 공개 서비스로 정상 생성한 두 문서에 대해 테스트용 Windows 읽기 핸들로 registry의 교체만 잠시 막았다. 수정은 오류를 돌려줬지만 파일 본문은 revised, 등록 제목은 v1, `ExternalDrift=true`였다. 잠금 해제 뒤 동일 요청으로 재시도해도 충돌했다. 별도 파일 삭제는 오류였지만 문서가 디스크에서 사라졌고 registry에는 그 ID가 유지됐다.
- Cause / Impact — `internal/handoff/store.go:509,520` 및 `:601,606`에서 문서 변경 후 레지스트리를 저장하고, 두 번째 단계 실패 시 원래 파일을 되살리는 경로가 없다. 사용자 수정이 없어도 충돌로 분류되고, 삭제 오류가 문서 존재를 보장하지 않는다.
- Suggested Fix / Re-audit — 두 파일을 묶는 복구 가능한 작업 기록 또는 역연산을 두고 성공 이벤트·결과는 양쪽 확정 뒤에 내보낸다. `TestA03HandoffRegistryLock`과 같은 공유 읽기 핸들로 registry 교체만 실패시켜 원래 본문·기록·제목·해시 및 재시도를 확인한다. 보존된 외부 편집과 강제 승인 동작도 회귀 검사한다.

### [A03-F003] 기존 활성 스킬의 덮어쓰기가 실패해도 새 지침이 적용됨

- Pass / Pattern / Area — Implementation, IMP-003 및 TEST-001, 다중 파일 스킬 저장.
- Severity / Status / Confidence / Owner — **Major / Needs Fix (Confirmed) / 높음 / Coder**.
- Expected — `spec.md:881` 및 스킬 승인 저장 계약은 유효한 초안과 리소스의 원자 저장을 명시한다.
- Actual / Evidence — 공개 서비스로 `local-audit`를 저장·활성화하며 `references/notes.md` 파일을 만들었다. 다음 유효 초안은 개정 지침과 `references/notes.md/overview.md`를 포함했다. 기존 파일과 새 하위 폴더가 충돌해 덮어쓰기 오류를 반환했다. 다시 읽은 활성 스킬은 새 본문 `Revised instructions`와 기존 리소스 `original notes`의 혼합 상태였다. 두 이름은 모두 사용자가 정할 수 있는 프로젝트 내부 상대 리소스다.
- Cause / Impact — `internal/skills/store.go:522–560`은 SKILL.md를 먼저 쓰고 리소스를 처리하며 실패 복구는 새로 만든 디렉터리에만 적용한다. `frontend/src/components/SkillAuthorModal.svelte:329–350`은 저장 실패를 표시하지만, 다음 조언자가 사용할 스킬은 이미 일부 교체됐다.
- Suggested Fix / Re-audit — 미래 폴더 전체를 준비·검증한 후 단위로 교체하거나 교체된 모든 기존 파일과 설정을 복구한다. `TestA03SkillOverwrite`에서 실패 뒤 기존 본문·리소스·활성 상태를 재시작 후까지 대조하고, 충돌을 해소한 후 정상 재저장을 확인한다.

### [A03-F004] 정상 Edge PDF를 텍스트 전용 모델에 첨부하면 영문 단어 안에 공백이 들어감

- Pass / Pattern / Area — Implementation, IMP-003, PDF 로컬 텍스트 추출 및 공급자 입력 정확성.
- Severity / Status / Confidence / Owner — **Minor / Needs Fix (Confirmed) / 높음 / Coder**. 이 표본은 부분적인 단어 분절을 입증하며 전체 문서군의 오류율과 모델의 최종 추론 저하율은 측정하지 않았다.
- Expected — 로컬 PDF 추출 대체 경로(`spec.md` ADR-018 및 `DESIGN_DECISIONS.md:225`)는 텍스트를 AI의 분석 자료로 전달한다. 인쇄된 단어 내부에 없는 공백을 추가하면 본문·검색 비교가 달라진다.
- Actual / Evidence — 정상 저장된 같은 단일 페이지 PDF를 PDFium으로 렌더링하고 pypdf로 다시 읽으면 `Results`, `Exported report number forty two.`가 원문과 일치한다. 앱 추출은 `R esults`, `Expor t ed r epor t number for ty tw o.`였다. PDF 미지원 모델을 선택해 공개 SendMessage로 재첨부했을 때 로컬 TLS 공급자가 받은 요청은 `original English=false, split English=true`, 저장한 턴의 transport는 `office_extracted_text`였다. 본문의 한글 마커는 보존됐다. 해당 PDF SHA-256은 `1a50370580443bfb77eccadb83e11ca919c38e61c563c7eff1c115dcd7a4e84d`다.
- Cause / Impact — `internal/llm/multimodal/router.go:253–263`은 추출한 본문을 그대로 전달한다. 간격 해석 위치는 `internal/llm/multimodal/pdf_extract.go:784–796,830–840`이다. 이 사례에서 PDF 저장 파일은 정상이며 앱의 텍스트 추출 이후에만 차이가 발생한다.
- Suggested Fix / Re-audit — 글꼴 폭·실제 문자 위치를 고려해 문자 배치와 단어 간격을 구분하고, 실제 Edge PDF에서 공백을 포함한 단어 단위 일치와 `TestA03PDFTextModel`의 최종 공급자 payload를 검증한다.

## 6. Uncertainties and Clarifications Needed

- 별도 짧은 PDF(16,808 B)의 `한글 확인 A03 42`도 독립 파서에서는 추출됐으나 앱에서는 `ERR_PDF_SCANNED_NO_TEXT`였다. 이는 비공백 40자 미만을 거절하는 ADR-018의 명시적 정책이다. 스캔 이미지 여부와 텍스트 길이를 사용자 메시지에서 구분할지는 제품 결정 사항이다. F004의 긴 PDF에는 이 제한이 적용되지 않았다.
- 외부 모델·검색 인덱스·실제 원격 저장소의 지속적인 가용성 및 공급자 모델 변경은 판정할 수 없다. 실 사용자 데이터·키는 사용하지 않았다. UI에서의 버튼 시퀀스는 관련 소스와 공개 서비스의 실제 작동을 결합해 확인했으며 전체 네이티브 앱 클릭 재현은 이 원본의 증거가 아니다.
- F001은 정상 사용 순서가 실제로 겹칠 수 있음을 재현했다. 발생 빈도, 다른 세션 필드의 추가 동시성 문제, F002의 운영 파일 잠금 빈도는 미측정이다. F004의 전체 PDF 형식별 정확도는 미측정이다.
- 미확정 요구를 새 제약으로 채택한 사항 및 소유자가 명시적으로 수용한 잔여 위험은 없다. 네 finding 모두 현재 작업 트리에서 독립 확인했다.

## 7. Perspective Decision

**HOLD.** 일반적인 단일 작업은 모의 분석·저장·재시작·실제 출력까지 통과했지만, 원격정리와 전송을 함께 사용하면 앱이 성공 처리한 분석 기록이 사라진다. F001의 재시작 보존 검증이 우선이다. F002와 F003은 실패 뒤 문서와 스킬이 부분 변경되는 조건을 제거하거나 원래 내용을 보존하는 복구 동작을 검증해야 한다. F004는 출력 파일과 모델에 실제 전송되는 문구를 각각 대조해야 한다. 이 원본에서 검증한 경로만으로 외부 서비스나 앱 전체의 실사용 PASS를 부여할 수 없다.
