# 개별 감사 A04 — 소스·문서·웹 근거의 전달과 보존

## 1. Audit Metadata

- 감사 회차 및 시각은 1회, 2026-12-01 22:31 KST이다.
- 관점은 워크스페이스·첨부·Git·검색·브라우저에서 모델로 전달되는 근거의 완전성, 읽기 제한, 결과 보존이다.
- 사용자 원문은 “/$multi-audit 좀 더 철저하게 모든 구현된 부분의 실동작을 검증하여 ai를 통한 분석 및 내용출력, 아웃풋을 저장하는 기능등을 정상적으로 잘 사용할수 있는지 감사.”이다.
- 기준은 Standard-backed이며 `D:\go\CodeMentor\AI_AUDIT_DOC_STANDARD.md`, 프로젝트 `AGENTS.md`, `spec.md` §§9–10, `DESIGN_DECISIONS.md` ADR-003/005/006/013/015/016/018, 개별 보고서 계약을 적용했다.
- Windows amd64, Go 1.27.1, Git 2.53.0.windows.2. 감사 시 HEAD는 `3dc0b7bc1747e7e3f439478e579320edbdad6f5e`였다. 추적 파일에 기존 수정이 있어 디스크의 현재 소스를 복사했다. 최종 해시 대조에서 `internal/` 및 `go.mod`, `go.sum` 원본 123개가 모두 임시 복사본과 같았다.

## 2. Assigned Scope

로컬 및 원격 미러 열기 → 작업 맵·프로젝트 규칙 → 실제 파일·Office·노트북·PDF·CSV → 모델 전송 → 읽기 도구 결과 → 답변·세션·Markdown 인계 저장을 확인했다. 웹 검색 5종의 어댑터, 브라우저 외부 웹 모드와 로컬 미리보기 모드, 화면 캡처 및 기록의 개인정보 경계도 조사했다.

## 3. Excluded and Uninspected Scope

실제 상용 모델의 분석 품질, 공개 검색 사이트의 현재 응답, 외부 웹 모드에서 공인 서버로 나가는 TLS 연결, 실제 GitHub/GitLab 계정의 OAuth·PAT·SSH 인증, 공급자 원격 미디어 서버는 이 관점에서 미확인이다. 실제 계정·외부 문서를 사용하지 않았다. 원격 실험은 로컬 HTTPS에서 인증서 검증을 켜고 익명 Git으로 수행했다. 앱 소유 저장 경로 및 내용은 검증했으나, 데스크톱 사용자의 파일선택·다른 이름으로 저장 대화상자, 설치 패키지, 장시간 운용은 이 보고서의 직접 관측 범위 밖이다.

## 4. Evidence Examined

모든 실행은 `C:\Users\temp\AppData\Local\Temp\cm-a04-915447f9c9da4374a6f613501dc2c69b`에서 진행했다. 프로젝트 쪽에는 이 보고서만 작성했다. 재검증용 임시 폴더에 독립 프로브, 입력 생성기, 출력과 명령 로그를 남겼다. Go 실행은 `GOFLAGS=-p=1`, `GOPROXY=off`, `-count=1`을 사용했다. 첫 시도는 기본 빌드 캐시의 접근 권한으로 컴파일 전에 중단됐고, 캐시 사용을 허용한 실행의 종료값과 로그를 판정에 사용했다.

| 작업면 | 실행 성격과 근거 | 관측 |
| --- | --- | --- |
| 채팅에 첨부 7개 전달 | 실제 공개 Go 서비스·파일시스템·HTTP 직렬화, 결정적 루프백 모델. `internal/app/a04_wire_test.go`의 `TestA04GroundingWire` | 앱에서 만든 DOCX, 실제 Microsoft Edge가 만든 한국어 PDF, XLSX, PPTX, HWPX, IPYNB, 160행 CSV의 식별 문구를 로컬 모델 HTTP 요청에서 각각 확인했다. CSV는 Smart Preview였다. 프로젝트 규칙이 시스템 메시지에 있었다. |
| AI 도구 및 저장 | 위 시험의 두 번째 HTTP 요청, `internal/advisor/loop.go:1275`, `internal/app/handoff_service.go:167` | 첫 응답이 요청한 `list_dir`, `read_file`, `search_text`의 결과 메시지 3개를 각각 검증한 뒤에만 모의 모델이 최종 문구를 반환했다. 세션 재로드에서 첨부 7개·도구 기록 3개·최종 응답을 확인했다. 응답에서 인계 초안을 만들고 저장 후 Markdown 본문을 디스크에서 대조했다. |
| 서로 다른 작성 도구 | 실제 openpyxl, python-pptx, ReportLab 작성 및 pypdf 독립 판독. `a04_docs.py`, `internal/app/a04_formats_test.go` | 일반 길이 PDF와 PPTX의 근거 문구가 추출됐다. XLSX와 짧은 PDF에 대한 관측은 §5에 기록했다. HWPX는 합성 섹션 fixture로 확인해 실제 한컴 앱에서 만든 전체 문서의 호환성까지 단정할 수 없다. |
| 로컬 및 원격 Git | 시스템 git·인증된 루프백 TLS·git-upload-pack, 공개 `WorkspaceService`·`GitService`·`HandoffService`. `internal/app/a04_git_test.go` | 로컬 분기 `main` 감지. 실측 원격 미러의 HEAD `6cb4716`, 변경 후 `6e6825d` 및 수정 본문 일치. 원격 분기 2개 열거, `docs/guide`로 전환하면서 첫 커밋 확인, `main` 복귀 후 원래 워크스페이스 해시 및 별도 경로의 인계 문서 복원. 해시는 매 fixture 생성 시 달라질 수 있다. |
| 변경 복구 및 예전 Git 이력 | 모의 Git 실행기와 실제 파일·세션 저장소. `internal/app/app_test.go:2015`, `:2796`, `internal/session/session_test.go:484` | 미러 동기화 후 기존 프롬프트 고정, 부분 승계 경고 및 두 재시도 흐름, 복구 실패 후 재시작 분기 통과. |
| 첨부 전환·예산·원격 참조 | `internal/app/app_test.go:156`, `:1060`, `internal/advisor/advisor_test.go:97`, `internal/llm/multimodal/multimodal_test.go:139`, `:593`, `:791`, `:1051` | 선택 모델의 이미지 허용/거부와 재스캔, 파일 참조 처리 중 저장·취소·재시도, 내용 해시 기준 재사용, 스크립트형 모델의 Native Office MIME 실패 후 텍스트 폴백, PDF 및 슬라이드 순서 회귀 통과. 업로드와 모델은 로컬 대역이며 실제 클라우드 미디어 해석은 미확인이다. |
| 웹 검색 및 추출 | TLS 대역 및 실제 앱 어댑터. `internal/search/search_test.go:43`, `:238`, `:271`, `internal/app/app_test.go:1631` | Exa·Tavily·Brave·Serper·Firecrawl 검색, 지원되는 세 엔진의 본문 추출, 미지원 두 엔진의 오류, 요청 마스킹·400룬 상한, 할당량/선택형 폴백 및 Exa→채팅 이벤트·세션 경로 통과. |
| 브라우저 | 실제 Edge/CDP와 승인된 루프백 페이지. `internal/browser/browser_test.go:387`, `internal/app/browser_service_test.go:216`, `:455`. 외부 웹 모드는 `internal/advisor/a04_mode_test.go`에서 브라우저·모델 모두 대역 | 로컬 페이지 식별·AX 내용·탭 클릭·뷰포트·스크롤·스크린샷·콘솔 마스킹·연결 종료 및 캡처 만료 통과. 정상 테스트에서 인접 포트/POST 요청 수는 0이었다. 채팅의 캡처 이벤트·세션 메타데이터 보존과 이미지 본문 비저장 확인. 외부 모드는 사용자가 제시한 URL과 스냅샷의 비신뢰 라벨이 최종 모델 단계로 이어졌다. |
| 읽기 제한 및 비밀 저장 | 실제 임시 파일/Windows DPAPI 및 정적 코드. `internal/workspace/workspace_test.go:20`, `:140`, `:344`, `:738`, `:808`, `internal/secret/secret_test.go:28`, `:165`, `internal/session/session_test.go:687` | 루트 제외 규칙, 필터된 인덱스, 읽기·검색 한도와 문맥, 집계 미리보기, DPAPI로 보호한 더미 키의 복원·평문 비저장, 지원 패턴 및 브라우저 URL 마스킹 회귀가 통과했다. 실제 비밀 데이터는 사용하지 않았다. |

독립 프로브를 다시 실행할 명령은 다음과 같다. `A04-tests.log`의 기존 상위 테스트 23개와 `A04-extended.log`의 추가 8개가 통과했다. 자체 프로브 결과는 `A04-real-git.log`, `A04-final-grounding.log`, `A04-browser-a.log`에 있다. 실패 기대 검사를 양성 대조군과 구별한다.

```powershell
$env:GOFLAGS='-p=1'
$env:GOPROXY='off'
go test -count=1 -v ./internal/app -run '^TestA04RealGitMirror$'
go test -count=1 -v ./internal/app -run '^TestA04GroundingWire$'
go test -count=1 -v ./internal/app -run '^TestA04IndependentFormats$'
go test -count=1 -v ./internal/app -run '^TestA04ReadCount$'
go test -count=1 -v ./internal/advisor -run '^TestA04ExternalModePositive$'
```

## 5. Findings

### [A04-F001] 캐시 없는 XLSX 수식 셀이 빈칸으로 전송됨

- Pass / Pattern / Area — Implementation, 첨부 내용 무결성, XLSX의 기본 CSV 추출.
- Severity / Status — **Major · Needs Fix · Confirmed**. 소유자는 Coder, 신뢰도는 높음.
- Expected Basis — `spec.md:350`, `:359`의 기본 시트 CSV와 사용자 목표인 자료 분석에서는 값이 있는 셀과 평가할 수 없는 수식 셀을 구분할 수 있어야 한다. Excel 계산 엔진 구현까지 요구하는 근거는 없다.
- Evidence / Actual — openpyxl로 저장하고 다시 연 독립 파일의 B2는 19, B3는 `=B2*5`였다. 공개 서비스의 미리보기가 성공했지만 일반 첨부 준비 결과는 `Source,19` 및 `Due,`였다. 다른 XLSX로 실제 HTTP 요청에서도 캐시 있는 식은 `WithCache,57`, 캐시 없는 식은 `NoCache,`가 되었다. `internal/llm/multimodal/office_extract.go:646`, `:663`, `:689`에서 값/인라인 텍스트를 수집하며 수식 요소를 보존하지 않는다.
- Impact — 합계·전망값이 주요 근거인 보고서에서 모델이 계산식의 존재조차 알 수 없다. 이 상태에서도 전송·응답 저장이 성공한다.
- Suggested Fix / Re-audit — 캐시가 없으면 수식 원문이나 미계산 상태를 위치와 함께 보존한다. 일반 값, 진짜 빈칸, 캐시 있는 식, 캐시 없는 식 네 가지를 구별하는지 `projection.xlsx`의 서비스 추출과 모델 수신 본문에서 재확인한다. 모델이 금액을 직접 다시 계산해야만 통과하도록 만들 필요는 없다.

### [A04-F002] 누적 읽기 상한에서 일부만 센 줄 수를 파일 전체로 표시함

- Pass / Pattern / Area — Debug, 잘림 메타데이터 정확성, `read_file`과 텍스트 첨부 안내.
- Severity / Status — **Minor · Needs Fix · Confirmed**. 소유자는 Coder, 신뢰도는 높음.
- Expected Basis — `spec.md:319`는 300행/64 KiB 제한을 둔다. 실제 모델에 표시하는 `total` 또는 `of` 수치는 정확하거나 전체 개수를 확인하지 않았다는 뜻을 가져야 한다.
- Evidence / Actual — 줄당 1,024바이트인 200행 파일에서 `ReadFileLines`가 1–64행을 반환하고 `TotalLines=65`로 표시했다. 200행을 따로 읽으면 실제로 1,024바이트를 받는다. `PrepareAttachments`의 모델용 안내도 `truncated at L64 of 65`였다. `internal/workspace/reader.go:175`, `:195`, `:209`의 조기 종료와 `internal/llm/multimodal/router.go:222`, `internal/advisor/loop.go:1333`의 출력이 이어진다.
- Impact — 모델이 이어 읽을 범위를 결정할 때 실제로 남은 136행을 한 행으로 오인할 수 있다. 사용자가 뒤쪽 줄을 지정하면 조회는 가능하다.
- Suggested Fix / Re-audit — 상한을 유지하면서 전체 수를 확인하거나 정확한 하한/미확인으로 표시한다. 64 KiB 전후, 짧은 파일, 한 줄 장문에서 반환 범위와 첨부·도구의 표시를 함께 확인한다.

### [A04-F003] 하위 폴더의 Git 무시 규칙에 대한 사용자 약속이 불명확함

- Pass / Pattern / Area — Security, SEC-005 격리 범위의 진술, 인덱스와 공통 읽기 필터.
- Severity / Status — **Major · Needs Spec Clarification**. 루트 전용 구현은 정적 확인, 보장할 정책 범위는 미확정이다. 소유자는 Architect / Coder. 코드 관측 신뢰도는 높음.
- Expected Basis — `README.md:16`, `spec.md:271`, `:311`은 `.gitignore`를 사용자 파일에 대한 읽기 제한으로 설명한다. 설치된 공식 Git 설명서 `mingw64/share/doc/git-doc/gitignore.html:482`는 하위 디렉터리 파일과 상위 규칙의 우선순위를 정의한다.
- Evidence / Actual — `internal/workspace/scanner.go:39`에서 루트 규칙 파일 하나를 읽고 같은 매처를 전체 트리에서 사용한다. `internal/workspace/reader.go:521`에서도 해당 매처만 참조한다. 루트 규칙의 정상 효력은 위 채팅 및 패키지 시험에서 확인했다. 하위 규칙으로 보호하려던 실제 자료의 읽기·송신은 관측하지 않았다.
- Impact — Git의 일반적인 제외 동작을 기대하는 사용자가 혼합 프로젝트의 하위 폴더에도 같은 보호가 적용된다고 판단할 수 있다. 별도 영구 금지 목록은 계속 적용된다.
- Suggested Fix / Re-audit — 보장할 하위 범위를 명시하고 인덱스·직접 조회·검색·첨부 공통 기준을 맞춘다. 최종 선택한 정책은 내용 없는 합성 항목의 포함/제외 목록과 Git 기준 목록을 대조해 검토한다. 변경한 사용자 안내를 작업 폴더 선택 시점에서도 확인한다.

### [A04-F004] 선택 가능한 텍스트가 짧은 PDF에 스캔 안내가 나옴

- Pass / Pattern / Area — Implementation, 문서화된 처리 한계와 사용자 메시지, PDF 텍스트 폴백.
- Severity / Status — **Info · Verified**. 제품 설계 한계를 확인했다. 소유자는 Architect / Coder, 신뢰도는 높음.
- Expected Basis / Actual — `DESIGN_DECISIONS.md:225`는 비공백 40자 미만에 `ERR_PDF_SCANNED_NO_TEXT`를 지정한다. `internal/llm/multimodal/pdf_extract.go:28`, `:129`가 이를 적용한다. ReportLab 단문 PDF는 pypdf에서 `PDF_A04 payable 95`를 읽었지만 텍스트 전용 모델의 미리보기에서 차단됐다. 같은 작성기의 더 긴 문서는 성공했다. 코드와 ADR은 일치한다.
- Impact / Suggested Action / Re-audit — 한 줄짜리 금액 확인서는 실제 텍스트 레이어가 있어도 모델을 바꾸라는 안내를 받는다. 메시지에 짧은 텍스트라는 가능성을 포함하면 사용자가 상황을 판별할 수 있다. 변경 시 빈 이미지 PDF와 39·40자의 텍스트 PDF를 구분해 확인한다. 이 관측 자체로 판정을 차단하지 않는다.

## 6. Uncertainties and Clarifications Needed

- 실제 모델의 자율적 도구 선택과 해석 정확도, 실제 검색 서비스·외부 브라우저 인증/네트워크는 계약된 로컬 응답만으로 평가할 수 없다. 근거·증빙·응답이 재현된 시험에서 모델의 최종 문구는 스크립트가 생성했다.
- `A04-F003`은 사용자 안내가 약속하는 범위의 결정이 필요하다. 루트 전용 스캐너의 정적 증거만으로 실제 개인정보 유출을 판정하지 않는다.
- HWPX는 제한된 형식 fixture, 원격 미디어는 로컬 API 대역으로 확인했다. 모든 문서 생성기·바이너리 코덱에 대한 호환성은 미확인이다.

## 7. Perspective Decision

**HOLD.** 모델 요청 본문부터 세션 및 인계 Markdown 저장까지 정상인 경로를 확인했다. XLSX에서 중요한 수식 셀이 빈칸으로 전송되고, Git 제외 규칙의 사용자 보장 범위가 미확정이다. A04-F001의 일반 작성기 파일을 고친 뒤 재검증하고 A04-F003의 처리 계약과 안내가 일치해야 이 관점을 재판정할 수 있다. A04-F002는 후속 조회 안내의 정확성을 별도로 확인한다.
