# CodeMentor 0.8.1 제15차 전체 감사

**최종 판정: HOLD — 데이터 보존과 핵심 동작 결함을 수정한 뒤 재감사가 필요하다.** 기존 정적 검사·회귀 테스트·프런트엔드 빌드는 통과했지만, 별도 합성 입력으로 기존 스킬 자료의 실제 삭제, 수식 의미 기호 손실, `.gitignore` 보호 누락, CDP 이벤트 처리 정체를 재현했다. 프런트엔드 원본 함수 실행에서는 사용자 선택과 새 초안이 늦은 응답에 덮이는 문제 및 IME 조합 Enter의 전송 처리를 확인했다.

- 감사일: **2026-12-02 KST**.
- 대상: **`D:\go\codementor`**, PC `DESKTOP-2A7G28I`, 버전 `0.8.1`.
- 기준 커밋: **`56723aef59dc092cdb9e6977015c2f3ea28f910a`**. 시작 시 Git 작업 트리는 clean이었다.
- 감사 체계: 문서 정합성 / 실행·개발 품질 / 보안의 3개 Pass. 백엔드, 프런트엔드, AI·출력·스킬을 병렬 독립 검토하고 루트 감사자가 증거를 통합했다.
- 원본 소스·테스트·설정·구현 문서 변경: **없음**. 재현은 별도 작업 사본·합성 임시 자료에서 수행했다. UI 패치는 **제안 상태이며 원본에 적용하지 않았다**.
- 집계: **Critical 1, Major 7, Minor 2 — 총 10개 원인군**. 비동기 선택 사례 3개와 스킬의 UI/저장소 증거를 각각 중복 집계하지 않았다.

## 1. 한눈에 보는 결론

| ID | 심각도 | 상태 | 확인한 문제 | 증거 수준 |
| --- | --- | --- | --- | --- |
| A15-DBG-001 | Critical | Needs Fix | 기존 스킬의 일반 편집·저장이 참조·자산 파일을 삭제 | 실제 Windows Go 저장소 함수 + UI 요청 논리 교차 재현 |
| A15-SEC-001 | Major | Needs Fix | `.gitignore`의 중간 `/**/`를 잘못 해석하여 제외 파일을 읽음 | Git 대조 및 제품 읽기·첨부·검색·인덱스 실행 |
| A15-SEC-002 | Major | Needs Fix | 제외 규칙 수 제한·긴 줄 파싱 실패 후 파일 접근을 허용 | 256/257 경계 및 긴 주석 실제 실행 |
| A15-DBG-002 | Major | Needs Fix | 늦은 응답이 첨부·세션·제공자 선택을 되돌림 | 원본 함수 + 완료 순서를 제어한 합성 IPC |
| A15-DBG-003 | Major | Needs Fix | Hand-off A 저장 완료가 새 문서 B의 미저장 초안을 덮음 | 원본 함수 + 합성 저장 응답 |
| FIN-F012 — Re-audit #1 | Major | Needs Fix | 평균·추정치·벡터 기호가 DOCX·평문에서 사라짐 | 실제 BuildDOCX XML 및 원본 TS 변환기 실행 |
| A15-DBG-004 | Major | Needs Fix | 조합 중 Enter도 메시지 전송으로 처리 | 원본 키 이벤트 함수 실행; 실제 Windows IME 미관측 |
| A15-DBG-005 | Major | Needs Fix | 동시 CDP Fetch 이벤트 17개에서 수신 루프가 막힘 | 제품 CDP client + 로컬 합성 WebSocket 서버 |
| A15-IMP-001 | Minor | Needs Fix / Proposal Ready | 상단 정보 과밀, 모델·검색 이름 잘림 | 사용자 제공 실제 화면 + CSS·컴포넌트 대조 |
| A15-IMP-002 | Minor | Needs Fix | 환경 안내·서비스 요약·이벤트 필드의 문서 갱신 누락 | 문서·lockfile·CI·Taskfile·바인딩 정적 대조 |

**의미:** 기존 검사와 서버 변형 실행은 통과했고 네이티브 생산 컴파일도 성공했다. 다만 “저장 성공”이 자료 보존을 보장하지 않고, 화면의 선택과 실제 다음 동작이 달라질 수 있으므로 전체 정상 판정을 내릴 수 없다. 위 결함들의 실제 발생 빈도나 사용자 데이터 피해 규모를 측정한 것은 아니다.

## 2. 감사 범위와 기준선

### 2.1 확인한 입력과 아키텍처

문서 기준은 `AGENTS.md`, `AI_AUDIT_DOC_STANDARD.md`, `spec.md`, `designs.md`, `IMPLEMENTATION_SUMMARY.md`, `DESIGN_DECISIONS.md`, `BUILD_GUIDE.md`, `README.md`, `CHANGELOG.md`, `audit_roadmap.md` 및 관련 과거 감사/시정 기록이다. 전체 문서의 문장 하나하나를 독립적으로 증명했다는 뜻은 아니며, 아래 기능별 계약을 실제 호출 경로와 대조했다.

| 영역 | 검토한 주요 구현 | 대조 내용 / 이번 판단 |
| --- | --- | --- |
| 실행·빌드 | `main.go`, `go.mod`, `frontend/package*.json`, `build.ps1`, Taskfile·CI·release | Wails 3.1.0 / Go / Svelte 5 연결, 빌드·검사 명령, 버전·환경 요구. A15-IMP-002 |
| 공개 계약·바인딩 | `internal/app`, `main.go`, 생성 TS, `bridge.ts` | 10개 서비스/85개 메서드/17개 이벤트의 명칭·등록·연결 일치. 일부 요약/필드 문서 drift는 A15-IMP-002 |
| 작업공간 읽기 | `internal/workspace`, `workspace_service.go` | 경로 정규화, Hard Denylist, reparse/symlink 방어, 중첩 제외 정책. A15-SEC-001/002 |
| 대화·모델·추론 | `internal/advisor`, `internal/llm/providers`, `catalog`, `chat_service.go`, `App.svelte` | SSE·종료 사유·thinking 블록·예산·세션 상태, 모델 변경. A15-DBG-002/004 |
| 파일 입력 | `internal/llm/multimodal`, 파일 API, `FilesDrawer` | 파일 상태·크기·해시 및 UI 첨부 집합. 첨부 경합은 A15-DBG-002 |
| 스킬 | `internal/skills`, `SettingsDrawer`, `SkillAuthorModal` | 조회·원문/폼 편집·리소스·staging 저장·읽기 제한. A15-DBG-001 |
| Hand-off | `internal/handoff`, 서비스, `HandoffDrawer` | 소유권·SHA 충돌·실패 롤백·새 초안 보존. A15-DBG-003 |
| 출력·복사 | `internal/export`, `mathFormat.ts`, `clipboard.ts`, `exportCapture.ts` | DOCX 수식·평문·2D 폴백 연결, 기존 표/시각물/인쇄 개선 존재. FIN-F012 재개방 |
| 검색·브라우저 | `internal/search`, `internal/browser`, 브라우저 서비스 | URL·IP·오리진·메서드·CDP·capture 수명주기. A15-DBG-005 |
| 비밀·원격 Git | `internal/secret`, `internal/gitremote` | DPAPI·버퍼 소거·마스킹·ASKPASS·host/port·미러 rollback 구조 확인 |
| 화면·접근성 | 상단 3개 컴포넌트, 각 Drawer, `Composer`, 메시지·시각물·tokens | 기능 연결, 비동기 상태, IME, 반응형 폭, 사용자 제공 화면. A15-IMP-001 |

주요 텍스트 파일 **263개, 3,824,405바이트**를 원격 파일별 SHA-256와 대조한 검토 사본으로 보존했다. 소스 manifest SHA-256은 `7fafd4137e647656d0c9cef59971b7707349e1d12bd5e76dff3ac401dc54ce47`이다. 이 수치는 사본 무결성 범위이며 263개 모두를 같은 깊이로 정독했다는 뜻은 아니다.

`node_modules`, 바이너리 자산, 생성 dist 전체, 오래된 감사의 대용량 증거, `.git` 전체는 정독 대상에서 제외했다. 설치된 의존성·생성 dist는 필요한 빌드와 검증에만 사용했다. 원본 비밀 파일, 실제 사용자 세션/스킬, 외부 계정 자료를 감사 fixture로 사용하지 않았다.

### 2.2 환경과 아티팩트 식별

| 항목 | 확인값 |
| --- | --- |
| Windows | Microsoft Windows NT 10.0.26300.0, amd64 |
| Go | go1.27.1 windows/amd64 |
| Node / npm | v24.22.1 / 11.19.1 |
| race용 gcc | `C:\LocalDev\tools\mingw64\bin\gcc.exe` |
| 원본 EXE | `D:\go\codementor\bin\CodeMentor.exe`, ProductVersion 0.8.1, 24,331,264 bytes |
| 원본 EXE SHA-256 | `EED373207A401429E18C889F5DC0FFE93CFB2F93B933D3B924B2BADBEB1352F6` |
| 서버 변형 SHA-256 | `562EE57F57BC08D93163EE5FAFE67B4FACF3711CAF08E790F58CF339910AFA07` |
| 재현 사본 | `D:\go\codementor\.task\audit15-20261202\candidate` |
| 독립 Node 논리 재현 | Linux scratch Node v24.22.3, 원본 함수/변환기 사용 |

기존 시정 보고서의 EXE 해시와 이번 원본 EXE 해시는 다르다. 파일 크기와 버전이 같다는 이유로 과거 GUI 검증을 이번 바이너리의 검증으로 재사용하지 않았다.

## 3. 실제 실행한 검증

| 검사 | 결과 | 해석 / 한계 |
| --- | --- | --- |
| `go vet ./...` | PASS, exit 0 | 현재 코드의 해당 정적 검사 |
| `CGO_ENABLED=1 go test -p=1 -parallel=1 -race -count=1 -json ./internal/...` | PASS, 15개 패키지, 최상위 158개 / 하위 포함 229개, skip 0, fail 0 | 기존 테스트의 성공. 아래 새 재현 조건까지 보장하지 않음 |
| `npm run check` | PASS, Svelte 오류 0 / 경고 0 | 원본 전체 프런트엔드 |
| `npm test` | PASS, 기존 6개 스크립트, exit 0 | Markdown·스킬 YAML·복사·출력·browserUi·Mermaid repair |
| `npm run build -- --outDir ../.task/audit15-20261202/dist` | PASS, exit 0 | 원본을 새 출력 폴더로 빌드. 큰 청크 경고가 남음 |
| `CGO_ENABLED=0 go build -tags server ... .` | PASS | Wails 서버 변형. 네이티브 창 검증과 구별 |
| 새 frontend dist + Windows `.syso` + production native compile | PASS, exit 0, 원본 EXE와 SHA-256 일치 | 현재 소스로 제출 바이너리 재현. package manager/tidy 재설치·전체 packaging은 미실행 |
| 스킬 보존·DOCX 의미 보존 추가 Go 검사 | FAIL, 기대한 보존 조건 위반 | 실제 제품 함수가 합성 파일/문서를 처리하여 두 결함 검출 |
| 작업공간 공개 API 대조 프로브 | 6개 경로 결과 기록 | Git 제외 결과와 제품 읽기·첨부·검색·인덱스 비교 |
| CDP 16/17 이벤트 대조 | 16: 정상 16/실패 0; 17: 정상 3/실패 14 | 관찰형 probe의 자체 PASS는 제품 정상 판정이 아님 |
| 프런트엔드 함수 재현 6개 | 6개 모두 지적 동작 재현 | 실제 함수, 합성 IPC/이벤트. 네이티브 클릭·키보드 E2E 아님 |
| 사용자 제공 화면 판독 | 모델명·검색명 잘림 확인 | 첨부 이미지 320×531 px. 실제 CSS viewport/DPI는 이 이미지로 확정하지 않음 |

네이티브 생산 컴파일의 상세 명령과 최종 UI 후보 상태는 아래 최종 검증 부록에 별도로 기록한다.

`npm test`의 jsdom canvas 미구현 메시지는 기존 테스트의 관측된 한계다. 출력 픽셀 품질까지 통과했다는 근거로 사용하지 않는다. `.npmrc`의 `minimum-release-age`는 npm이 무시한다는 주석이 이미 있으며, 이번 경고를 새로운 미공개 보안 결함으로 집계하지 않았다. 번들 청크 경고도 이번에 측정한 성능 장애로 확대하지 않았다.

### 실사용 검증의 경계

별도 합성 프로필로 Wails 서버 변형을 시작했고 `127.0.0.1:19315` 수신과 시작 로그를 확인했다. 연결된 브라우저에서는 이 주소에 접근할 수 없었다. 독립 미리보기 주소도 연결되지 않았고 브라우저 오류 페이지 관측은 환경 정책에 의해 거부되어 더 진행하지 않았다. 이 실패는 제품 서버가 시작하지 못했다는 뜻이 아니다.

따라서 **현재 원본 EXE의 창 클릭, 저장 대화상자, Windows IME 실제 입력 순서, DPI 125/150/200%, 네이티브 select 팝업은 미검증**이다. 이후 받은 사용자 스크린샷은 현재 상단의 시각 문제에 대한 직접 자료이지만, 수정 후보의 실사용 검증을 대신하지 않는다. 유료 API·실계정 검색·실제 원격 Git 인증·업로드도 수행하지 않았다.

## 4. Pass 1 — 문서·구현 정합성

### FIN-F012 — Re-audit #1: 평균·추정치·벡터 기호의 의미 소실

- **Severity / Status:** Major / Needs Fix. 담당 Coder, 재감사 Auditor.
- **연관:** 멀티 감사 1회의 FIN-F012. 분수·근호 수정은 남아 있으나 의미 보존 일반 주장은 새 반례로 유지할 수 없다.
- **계약:** `spec.md:1337`은 native OMML 및 Unicode 수식 변환에서 연산자 손실 방지를 명시한다.
- **근거:** `frontend/src/lib/mathFormat.ts:305`, `internal/export/docx_math.go:309`는 `hat/widehat/bar/overline/vec`를 만난 뒤 기호 없이 피연산자만 반환한다. `docx_writer.go:388`, `clipboard.ts:728`, `exportCapture.ts:174`로 이어진다.

| 입력 | 평문 관측 | BuildDOCX의 수식 XML |
| --- | --- | --- |
| `x` | `x` | 기준 x |
| `\hat{x}` | `x` | 기준 x와 동일 |
| `\bar{x}` | `x` | 기준 x와 동일 |
| `\overline{x}` | `x` | 기준 x와 동일 |
| `\vec{x}` | `x` | 기준 x와 동일 |
| `\frac{r}{s}` | `r/s` | 분수 `<m:f>` 보존 |
| `\sqrt{n^2+z^2}` | `√(n²+z²)` | 근호 `<m:rad>` 보존 |

**기대/실제:** 각 식의 의미를 구별해야 하지만 네 종류가 모두 plain x와 같은 출력이 된다. 실제 `BuildDOCX`가 만든 `word/document.xml`과 변경하지 않은 TS 변환기로 확인했다. 정상 PDF/MathML 렌더 경로 전부가 같은 결함이라는 주장은 아니다.

**수정:** 지원 기호는 대응 OMML 구조로 보존한다. 평문은 결합 기호 또는 `hat(x)`, `bar(x)`, `vec(x)` 같은 의미가 명확한 표기를 사용한다. 지원 불가 명령은 원문/그림으로 남기며 조용히 지우지 않는다.

**종료 조건:** 위 수식과 분수·근호 대조군에서 DOCX·평문 복사·강제 2D 폴백의 구별이 유지된다. 수식 전체 엔진을 새로 만드는 범위로 확대할 필요는 없다.

### A15-IMP-001: 좁은 상단의 과밀과 모델·검색 이름 잘림

- **Severity / Status:** Minor / Needs Fix, 사용자 검토용 제안 준비.
- **계약:** 기본 420×680, 최소 360×540의 컴팩트 창. 핵심 조작은 읽고 사용할 수 있어야 한다.
- **사용자 화면:** 제공 이미지에서 모델이 `Gemini 4 Hy…`, 검색이 `Bra…`로 축약되어 보이고, Pin/Files/Doc/Sessions와 작업공간 배지·여러 설정이 상단에 조밀하게 배치되어 있다. 첨부 해상도를 앱의 실제 논리 폭으로 간주하지 않는다.
- **정적 원인:** `ChatControlTelemetryBar.svelte:798`의 30px 단일 행에서 MODEL만 남은 폭을 받는다. PROMPT 78px, THINK 66px, SEARCH 56px 고정 폭이 있다. `HeaderBar`의 브랜드·고정 너비 액션, `WorkspaceStrip`의 경로·브랜치·RULES·비수정·파일 수가 폭을 경쟁한다. `SettingsDrawer:2296`의 좁은 폭 및 6등분 탭도 가독성 위험을 만든다.

**제안:** 단순 폭 조정안 A보다 사용자의 추가 요청을 반영한 **상단 리디자인안 B**를 우선한다. 주요 작업, 작업공간 요약, 전체 폭 모델을 우선 노출하고, 작업공간 부가정보와 대화 옵션은 펼침으로 정리한다. 전체 모델 ID 확인·복사와 현재 옵션 요약을 유지한다. 설정 탭은 좁은 폭에서 다행 배치한다.

정확한 컴포넌트 변경·트레이드오프·적용 후보·미검증 사항은 동봉 `ui_improvement_proposal_15.md`를 따른다. 원본에는 적용하지 않았다. 사용자 스크린샷에 본문 표의 좁은 열과 세로 분절도 보이지만, 표 원문·자연 너비가 없어 별도 확정 렌더링 결함으로 집계하지 않았다.

**종료 조건:** 360×540, 420×680, 600×800에서 메뉴·전체 모델 식별·키보드 조작·가로 넘침·본문 가용 높이를 확인한다. 실제 Windows DPI 및 native select의 검사는 별도로 남긴다.

### A15-IMP-002: 개발 환경·공개 계약 요약의 문서 갱신 누락

- **Severity / Status:** Minor / Needs Fix. 담당 Coder/문서 소유자.
- **근거:** `BUILD_GUIDE.md:15`, `README.md:69`, `build.ps1:70`은 Node 20+를 안내한다. 현재 lockfile의 jsdom 31.0.1은 `^22.22.2 || ^24.15.0 || >=26.0.0`, 일부 Mermaid 의존성은 `>=22.12.0`을 요구하며 테스트에 `--experimental-strip-types`를 사용한다.
- **실제:** Node 24.22.1에서는 이번 검사가 통과했다. Node 20 실행 실패를 직접 관측한 것은 아니지만 문서 최소 지원 범위와 의존성 선언은 서로 맞지 않는다.
- **추가 차이:** BUILD_GUIDE/build.ps1의 Wails `3.0.0+`·`@latest` 안내와 라이브러리/CI의 3.1.0 고정, 가이드의 0.8.0 예시와 현재 0.8.1 메타데이터가 다르다. 과거 버전 검사 기록을 현재 결과로 사용해서는 안 된다.

**수정/종료 조건:** 실제 검증한 Node 24 계열의 호환 최소 버전을 README·가이드·스크립트·`engines.node`에 일관되게 정하고, Wails 설치 버전을 현재 고정 의존성과 맞춘다. 과거 기록은 날짜/버전이 드러나게 보존하고 현재 예시는 갱신한다. 새 환경 전체 매트릭스 테스트를 요구하는 finding은 아니다.

**서비스·이벤트 교차 대조:** `main.go` 등록 10개 서비스, Go exported 85개 메서드, 명세 §11.3과 생성 TS 함수는 서비스별 명칭이 일치했다. 이벤트 17개도 등록·명세 §11.4·생성 바인딩·bridge 구독·실제 emit 지점이 모두 연결되어 있다. 이는 이름과 연결의 정적 검증이며 모든 메서드의 동작을 새로 실행한 것은 아니다.

다만 `spec.md:106/132`의 옛 요약 9서비스/79메서드/15이벤트, `IMPLEMENTATION_SUMMARY.md:63`의 Git legacy history 메서드 2개 누락, `spec.md:929/936`의 optional `status`/`captureEpoch` 누락이 남아 있다. 실제 구조체·생성 TS와 화면의 소비 경로는 존재한다. 이 부분도 구현에 맞춰 문서를 갱신한다. 특히 `captureEpoch`는 캡처 무효화에 사용하므로 계약 표에 남겨야 한다.

## 5. Pass 2 — 실행·개발 품질

### A15-DBG-001: 기존 스킬의 정상 저장이 리소스 파일을 삭제

- **Severity / Status:** **Critical / Needs Fix**. 정상 동작이 앱 관리 자료를 조용히 소실시키므로 감사 기준 §8의 데이터 보존 차단에 해당한다.
- **계약:** `spec.md:434`의 원문/폼 편집 및 staging 저장. 부분 수정과 전체 패키지 교체의 의미가 보존되어야 한다.
- **관련 과거 항목:** FIN-F003은 저장 도중 실패의 원자성을 보강했다. 이번 발견은 실패하지 않은 일반 편집에서 리소스가 빠지는 새 변형이다.

**재현과 관측:** `SKILL.md`, `references/rules.md`, `assets/template.txt`가 있는 합성 스킬을 만들었다. 현재 UI가 보내는 것과 동일하게 기존 본문과 `resources:null`로 덮어쓰기 저장했다. 제품 `Store.SaveDraft`는 성공했고, 리소스 수는 **2 → 0**, 실제 두 파일은 존재하지 않았다. backup도 제거됐다. 사용자 기존 스킬에는 이 절차를 수행하지 않았다.

**원인 경로:**

1. `SettingsDrawer.svelte:703`의 기존 편집은 `GetSkillDetail` 뒤 `resources:null` 초안을 만든다.
2. `SkillAuthorModal.svelte:225`는 빈 리소스 map으로 초기화하고, `237`의 저장 payload는 null을 보낸다. `325`에서 같은 이름이면 overwrite=true다.
3. `internal/skills/store.go:587`은 전달받은 파일만 stage에 쓰고 기존 폴더 전체를 교체한 뒤 backup을 지운다.

프런트엔드 FE-PROBE-05도 실제 함수에서 `resources:null, overwrite:true`를 확인했다. 따라서 저장소만 억지로 호출한 비현실적 입력에 한정되지 않는다. 화면 클릭 자체는 이번에 수행하지 않았다.

**영향:** 본문에는 리소스 참조가 남아도 실제 파일이 없어 이후 읽기가 실패한다. 앱 보관본이 유일한 자료라면 일반 UI에서 복구할 수 없다. 원본 프로젝트 파일 삭제를 관측한 것은 아니다.

**수정:** `미지정=보존`, 명시적 추가·교체, 명시적 삭제의 계약을 구분한다. 서버가 검증된 기존 리소스를 stage에 보존하고 지정한 변경만 반영하도록 한다. AI 다듬기 `RefineDraft`의 리소스 보존도 같은 계약에 맞춘다. 단순히 UI에서 보이는 파일만 다시 보내는 해결은 누락 파일·동시 변경 문제를 남길 수 있다.

**재감사:** 합성 스킬의 무변경 저장, 설명 변경, 원문 편집 후 리소스 수와 SHA-256 동일; 한 리소스 교체 시 나머지 보존; 명시적 삭제만 제거; 기존 FIN-F003 실패 원자성 유지. 이 단위가 가장 먼저 닫혀야 한다.

### A15-DBG-002: 오래된 비동기 응답이 최신 사용자 선택을 덮음

- **Severity / Status:** Major / Needs Fix. 첨부·대화 대상의 일관성 문제를 하나의 요청 소유권 원인군으로 집계한다.
- **증거:** 원본 함수 추출·타입 제거만 수행하고 완료 순서를 제어한 FE-PROBE-01/02/06. IPC 결과는 합성이다.

| 사용자 동작 | 실제 결과 | 구현 근거 |
| --- | --- | --- |
| 첫 파일 체크 직후 둘째 파일 체크 | 최종 `[second.txt]`만 남음. 기대는 두 파일 | `FilesDrawer.svelte:151`, `App.svelte:1138`: stale next 계산 후 await, 나중에 전체 대입 |
| 이전 채팅 완료 직후 다른 세션 열기 | 새 세션 new가 이전 refresh 완료 후 old로 돌아감 | `App.svelte:554`, `807`, `1289`: idle 전환·refresh·선택 응답의 소유권 검사가 없음 |
| Gemini 모델 조회 중 Anthropic 탭 이동 | provider는 Anthropic인데 selectedModelID/override가 gemini-new | `SettingsDrawer.svelte:338`, `413`, `1221`: 조회 시 provider/순번 보존 없이 현재 폼 갱신 |

**영향:** 선택한 파일 하나가 질문의 근거에서 빠지거나, 다음 질문이 사용자가 고른 대화와 다른 이력에 붙을 수 있다. API 키 교차 전송이나 세션 디스크 삭제를 이 재현으로 주장하지 않는다.

**수정:** workspace/session/provider identity 및 request generation을 반환 시 검사한다. 활성 화면 변경과 목록/캐시 갱신을 분리한다. 첨부는 입력 시점의 원하는 선택 집합도 먼저 일관되게 갱신해야 하므로 순번 검사만으로는 충분하지 않다.

**재감사:** A/B 응답의 두 완료 순서에서 마지막 선택 의도 유지, 미리보기 대기 중 제거한 첨부 재등장 없음, 작업공간 전환 후 이전 응답 무효화. 작은 합성 응답으로 해당 경합만 검사하면 된다.

### A15-DBG-003: Hand-off 저장 응답이 새로운 미저장 초안을 덮음

- **Severity / Status:** Major / Needs Fix.
- **근거:** `HandoffDrawer.svelte:262`의 createDoc 성공 처리는 제목·본문·대상을 무조건 대입한다. `startNewDoc:227` 및 `389`의 새 문서/목록/닫기 버튼은 saving과 연결되지 않는다.
- **재현:** 문서 A 생성 대기 → `+ 새 문서` → B 제목과 메모 작성 → A 성공 응답. `B unsaved title / B unsaved notes`가 `A title / A content`로 바뀌고 대상도 A가 됐다(FE-PROBE-04).

**수정:** 편집 대상 generation을 적용하거나 저장 중 대상 이동을 명확하게 제한한다. 저장 성공 통지는 유지하되 다른 초안에 응답을 대입하지 않는다. 미저장 변경의 이동/보존 정책을 `isDirty`와 연결한다.

**재감사:** A 저장 중 새 문서·목록·닫기·작업공간 변경의 정책이 일관되고 B의 입력이 사라지지 않아야 한다. 정상 저장과 외부 SHA 충돌 방어는 유지한다. A의 디스크 저장 실패가 관측된 finding은 아니다.

### A15-DBG-004: IME 조합 Enter의 메시지 전송

- **Severity / Status:** Major / Needs Fix. 핵심 한국어 입력의 의도하지 않은 전송 경로다.
- **근거:** `Composer.svelte:261`의 keydown은 `isComposing`을 보지 않고 자동완성 및 전송 분기로 들어간다. 실제 textarea의 `487`에 연결된다.
- **관측:** `key=Enter, isComposing=true, keyCode=229` 합성 이벤트에서 **전송 1회, preventDefault 1회**. 일반 Enter 대조군도 전송 1회였다(FE-PROBE-03).

**수정:** 자동완성/전송 분기 앞에서 조합 중임을 확인한다. 실제 WebView 입력 순서에 필요한 경우 229 보조 처리도 검토한다. 일반 Enter 및 Shift+Enter 계약은 유지한다.

**재감사:** 합성 이벤트 조건을 수정 후 확인하고, 실제 Windows 한국어 IME로 조합 확정 Enter 전송 0회 / 조합 후 일반 Enter 1회 / Shift+Enter 줄바꿈을 한 번 확인한다. 실제 Windows에서 이번 증상이 발생하는 빈도나 특정 IME 제품의 실패를 관측한 것은 아니다.

### A15-DBG-005: CDP 수신 루프의 동시 이벤트 정체

- **Severity / Status:** Major / Needs Fix.
- **근거:** `internal/browser/cdp.go:209`, `237`에서 socket readLoop가 동시 handler semaphore 16개를 기다린다. handler는 같은 readLoop가 전달해야 하는 Call 응답을 기다린다. `fetch_guard.go:100`의 제품 handler timeout은 5초다.
- **재현:** 제품 cdpClient에 로컬 WebSocket fixture가 이벤트를 먼저 전송하고 Call 응답을 이어 전송했다. fixture timeout만 700ms로 설정했다.

| 동시 이벤트 | 정상 | timeout 등 실패 | 경과 |
| --- | ---: | ---: | ---: |
| 16 | 16 | 0 | 1ms |
| 17 | 3 | 14 | 700ms |

**영향:** 응답 처리와 슬롯 해제가 서로 기다려 timeout으로만 풀리는 조건이 있다. 페이지 리소스가 몰리는 순서에서 정체·불완전 관찰로 이어질 수 있다. 실제 인터넷 페이지 전체에서 빈도를 측정하지 않았다.

**수정/재감사:** socket 응답 수신을 작업 대기에서 분리하고 과부하 정책을 명시한다. 무제한 goroutine 증가 또는 이벤트 조용한 유기는 피한다. 같은 16/17 대조에서 모두 정상 응답을 처리하고 불필요한 timeout이 없어야 한다.

## 6. Pass 3 — 보안 경계

### A15-SEC-001: `.gitignore` 재귀 wildcard 해석 누락

- **Severity / Status:** Major / Needs Fix.
- **계약:** `spec.md:318`의 인덱스·목록·읽기·검색·첨부 공통 `.gitignore` 경계.
- **근거:** `internal/workspace/filter.go:279`는 제한적인 선두 `**/` 처리 후 일반 `path.Match`를 사용한다. 중간 `/**/`의 0개 이상 디렉터리 의미를 구현하지 않는다. `root_fs.go:301`의 직접 읽기도 같은 matcher를 쓴다.

루트 규칙 `private/**/hidden.txt`와 비밀이 아닌 같은 합성 marker를 사용했다. `git check-ignore --no-index --quiet`는 아래 세 경로를 모두 제외했다.

| 경로 | 제품 읽기·첨부·검색·인덱스 |
| --- | --- |
| `private/hidden.txt` | 모두 허용, marker 본문 반환 — FAIL |
| `private/a/hidden.txt` | 모두 차단 — 정상 대조 |
| `private/a/b/hidden.txt` | 모두 허용, marker 본문 반환 — FAIL |

모두 `truncated=false`였다. [Git 공식 gitignore 문서](https://git-scm.com/docs/gitignore)의 중간 `/**/` 의미와 Git 자체 대조가 일치한다.

**영향:** 사용자가 제외한 일반 파일이 AI 도구가 읽을 수 있는 후보가 된다. `.env`·개인키 등 Hard Denylist 별도 방어까지 해제됐다는 뜻은 아니며, 실제 비밀의 외부 전송은 하지 않았다.

**수정/재감사:** Git 의미의 재귀 규칙을 적용하고 중첩 scope·부정 규칙을 유지한다. 0/1/2 깊이에서 Git과 제품의 네 경로가 모두 일치해야 한다. FIN-F016의 단순 중첩 수정과 관련된 새 변형이다.

### A15-SEC-002: 제외 정책을 다 읽지 못해도 접근을 허용

- **Severity / Status:** Major / Needs Fix.
- **근거 A:** `scanner.go:25`, `45`의 `.gitignore` 256개/누적 2MiB 예산 이후 로드를 생략하면서 탐색은 계속한다.
- **근거 B:** `filter.go:132`의 `bufio.Scanner`는 긴 token 오류를 호출자에게 반환하지 않는다.

| 합성 조건 | Git | 제품의 읽기·첨부·검색·인덱스 | 상태 |
| --- | --- | --- | --- |
| 256번째 scope의 hidden.txt | 제외 | 모두 차단 | 정상 대조 |
| 257번째 scope의 hidden.txt | 제외 | 모두 허용, marker 반환 | FAIL |
| 70,000자 주석 다음 정상 hidden.txt 규칙 | 제외 | 모두 허용, marker 반환 | FAIL |

세 경우 모두 `truncated=false`였다. 파일 수는 인덱스 10,000개 제한보다 훨씬 적었으며 긴 주석 파일은 단일 파일 512KiB 제한 이내였다. 누적 2MiB 및 단일 512KiB 절단 변형은 정적 원인 확인까지만 했으며 실행 재현으로 주장하지 않는다.

**수정:** 정책 완전성/파싱 오류를 반환하고 확인하지 못한 scope는 명시적 실패 또는 접근 차단으로 처리한다. 직접 읽기 때 필요한 조상 규칙을 확인하는 방식도 검토한다. 단순히 예산을 무한대로 높이는 해결을 요구하지 않는다.

**재감사:** 같은 경계·긴 주석에서 제외 내용이 반환되지 않고 제한/오류가 사용자에게 설명되어야 한다.

## 7. 확인한 기존 개선과 교차 Pass 판단

기존 테스트 성공과 현 소스에서 확인한 방어 장치는 의미가 있다. 세션 저장은 `SessionStore.Update` 안에서 최신 파일을 읽고 변경 필드를 병합하며 삭제된 세션을 되살리지 않는다. 원격 파일 정리의 외부 대기는 잠금 밖에서 수행한다. SSE의 여러 data 행·오류 처리, 종료 사유 영속화, Anthropic thinking 블록과 예산, OpenAI 출력 한도 fallback, XLSX 미계산 수식 보존, 중첩 시각물 수집, Hand-off 실패 롤백·슬러그 중복 방지의 코드와 대응 회귀가 존재한다.

읽기 경계의 Hard Denylist, symlink/reparse 차단, 열기 전후 파일 identity 검사, DPAPI·마스킹·mutable buffer 소거, Git loopback ASKPASS의 nonce/host/port 검증, 원격 미러 교체 rollback, 브라우저 모드 전환 시 정리와 공인 IP 고정 연결도 확인했다. 이 정적 확인을 모든 공격 변형의 보안 PASS로 확대하지 않는다.

| 교차 이슈 | 통합 판단 |
| --- | --- |
| 스킬 atomic overwrite vs 일반 편집 | 저장 실패 원자성이 좋아져도 부분 편집의 자료 보존은 별도 계약이다. A15-DBG-001 하나로 집계 |
| `.gitignore` 성능 제한 vs 읽기 경계 | 자원 제한 자체는 합리적일 수 있으나 불완전한 보호 정책을 정상 허용 상태로 취급해서는 안 됨 |
| 컴팩트 UI vs 완전한 식별 | 기능을 한 행에 넣는 설계보다 읽을 수 있는 현재 상태와 펼침 접근을 우선하는 사용자 요청을 제안 B에 반영 |
| 기존 회귀 전부 성공 vs 추가 재현 실패 | 상충하지 않음. 기존 회귀가 해당 사용자 동작·입력 변형을 검사하지 않은 것 |
| 과거 FIN의 Closed vs 이번 새 반례 | 전체 과거 시정을 무효화하지 않음. FIN-F012만 동일 의미 보존 항목으로 재개방하고 다른 원인군은 새 ID로 추적 |

## 8. 제외·미확정·수용 위험

**이번 감사에서 새로 승인·수용한 위험은 없다.** Critical/Major를 묵시적으로 Known Issue 처리하지 않는다.

| 항목 | 처리 |
| --- | --- |
| 실제 원본 EXE의 GUI·DPI·IME·네이티브 파일 대화상자 | 환경상 미관측. 후보 컴파일이나 사용자 이미지로 PASS 대체하지 않음 |
| 상용 제공자 현재 모델 전체·실계정 API·검색·Git | 미실행. 실제 자격증명·과금·계정 변경을 수반하는 전수 검증은 하지 않음 |
| Windows arm64·새 PC 설치·NSIS/MSIX·코드 서명 | 이번 amd64 개발 환경의 컴파일/검사와 구별하여 미검증 |
| 현재 CVE 데이터베이스 전수 대조·새 clean install | 미수행. 설치된 잠금 의존성을 사용한 빌드 검증이며 공급망 무취약 인증이 아님 |
| Web Worker/Service Worker/WebSocket 쓰기 우회 가설 | reachability·지원 계약 확인 부족으로 확정 finding에서 제외. HMR WebSocket 허용 계약도 고려 |
| 여러 앱 인스턴스의 config/session/registry 경합 | 실제 두 앱 조건을 재현하지 않았으므로 신규 확정 데이터 유실로 집계하지 않음 |
| 과거 SEC-F003 동시 파일 교체 위험 | 이번 감사로 종료하지 않음. 기존 별도 상태 유지 |
| 사용자 이미지 본문 표 | 잘린 상단은 확인. 표 렌더 문제는 원문·폭 조건이 없어 원인/수정 범위 미확정 |

별도 명세 결정이 필요한 것은 리디자인의 기본 펼침 상태와 미저장 초안 이동 정책이다. 스킬 무변경 저장에서 자료를 삭제해도 되는지와 같은 정상 데이터 보존은 임의의 사양 선택으로 돌리지 않는다.

## 9. 수정 순서와 종료 기준

| 순서 | 작업 단위 | 필요한 최소 재검증 |
| --- | --- | --- |
| 1 | 스킬 리소스 보존 | 무변경·설명·원문 저장의 해시 보존, 명시적 교체/삭제, 기존 실패 원자성 |
| 2 | `.gitignore` 정책 완전성 | 0/1/2 깊이, 256/257 scope, 긴 주석의 Git 대조 및 네 읽기 경로 |
| 3 | 비동기 선택·Hand-off 초안 | 응답 순서 역전, 제거/이동 후 늦은 응답, 새 초안 보존 |
| 4 | 수식 의미 보존 | hat/bar/overline/vec + 분수·근호, DOCX·텍스트·2D 폴백 |
| 5 | CDP 수신·IME | 16/17 이벤트, 실제 한국어 조합 Enter와 일반 Enter 대조 |
| 6 | 상단 리디자인·환경 문서 | 제안 검토 후 문서 동기화, 3개 창 규격·긴 이름·접근 조작, 지원 환경 안내 일치 |

기능군별로 실패 조건과 정상 대조군을 확인하면 닫는다. CSS 한 번 바꿀 때마다 전역 race/전체 회귀를 반복하거나 동일 원인을 여러 테스트 이름으로 증식할 필요는 없다. 통합 완료 시 필요한 기존 품질 게이트를 한 번 실행하고, 실제 Windows 실사용 미검증 항목을 보완해야 전체 PASS를 검토할 수 있다.

## 10. 증거와 재실행

프로젝트 내 증거 기본 경로는 **`docs/audit/evidence/audit_15/`**다. 전달용 ZIP `CodeMentor_audit_15_bundle.zip`의 `evidence/audit_15/`도 같은 내용이다.

- `evidence/environment.json`, `go-check-status.json`, `go-test-summary.json`, `frontend-check-status.json`, 각 로그: 기준 환경과 기존 검사.
- `evidence/targeted-probes.log`, `workspace-probes.json`: Windows 제품 함수 재현.
- `evidence/frontend_probe_results.json`, `audit_math_plaintext_results.json`: 실제 함수 논리 재현과 소스 해시.
- `evidence/SOURCE_MANIFEST.json`: 검토 사본 기준.
- `probes/`: 이번에 사용한 합성 입력 코드. 원본 제품 테스트 디렉터리에 바로 넣지 말고 격리 사본에서 실행한다.
- `reviews/`: 독립 영역별 상세 검토. 최종 ID·집계·증거 범위는 본 통합 보고서가 우선한다.
- `ui/`: 사용자 원본 이미지, 제안 패치, 컴포넌트 미리보기와 해시.
- `README.md`: 결과 해석·재현 경로 및 GUI 미검증 설명.

명령을 실행한 원격 작업 디렉터리에는 전체 `go-tests.jsonl`, 빌드 로그와 격리 EXE가 남아 있다. 결과 파일의 경로·SHA-256는 동봉 manifest에서 확인한다. 과거 보고서의 실행 결과나 제안의 합성 UI 표시를 이번 원본 EXE 실사용 결과로 혼동하지 않는다.

## 11. 최종 판정과 코더 인계

**HOLD.** Critical 1건 및 Major 7건의 수정 또는 명시적 판단이 필요하다. 특히 스킬 자료 소실과 제외 파일 접근은 사용자가 정상 기능·보호 정책을 신뢰하는 경로이므로 우선한다. Minor 2건은 UI 개선과 환경 문서 정합성 작업으로 추적한다.

프로젝트 `AI_AUDIT_DOC_STANDARD.md §3.1`과 현재 요청의 ‘제안 후 적용’ 순서에 따라 원본을 변경하지 않고 검토 가능한 패치를 제공한다. 감사 보고서는 무조건적인 변경 명령이 아니며 코더가 최신 소스·요구와 다시 대조해야 한다.

```text
D:\go\codementor\docs\audit\audit_report_15.md와 ui_improvement_proposal_15.md를 읽고, 각 지적을 최신 명세·실제 소스·동봉 재현 증거와 대조하세요.
먼저 스킬 리소스 보존, .gitignore 정책, 비동기 선택과 Hand-off 초안, 수식 기호, CDP·IME를 원인군별로 수정하세요. 계약이 달라지면 관련 문서를 먼저 맞추세요.
상단 리디자인안 B는 사용자가 제안 검토 후 적용하도록 요청한 별도 후보입니다. 선택된 안을 확인한 뒤 디자인 문서를 갱신하고 UI 패치를 적용하세요. 패치에 기능 결함 수정이 포함됐다고 가정하지 마세요.
각 원인군의 실패 조건과 정상 대조군만 먼저 재검증하고, 통합 시 기존 품질 게이트 및 Windows 실제 창·IME·긴 모델명 표시를 확인하세요. 결과와 남은 한계를 새 시정 기록에 남기세요.
```

## 부록 A. 최종 검증·후보·원본 보존 기록

### A.1 네이티브 생산 컴파일 — PASS, 원본과 바이트 동일

원본의 새 Vite 출력물을 격리 candidate의 `frontend/dist`에 복사하고, 해당 사본에서 Windows 리소스와 생산 빌드를 실행했다. 테스트용 `_test.go`는 생산 빌드에 포함되지 않으며 원본 제품 로직은 수정하지 않았다.

```powershell
# 격리 candidate/build
wails3 generate syso -arch amd64 -icon windows/icon.ico -manifest windows/wails.exe.manifest -info windows/info.json -out ../wails_windows_amd64.syso
# 격리 candidate 루트, GOOS=windows GOARCH=amd64 CGO_ENABLED=0
go build -tags production -trimpath -buildvcs=false '-ldflags=-w -s -H windowsgui' -o ..\CodeMentorAuditNative.exe .
```

리소스 생성과 compile 모두 exit 0. `CodeMentorAuditNative.exe`는 **24,331,264 bytes**, ProductVersion **0.8.1**, SHA-256 **`EED373207A401429E18C889F5DC0FFE93CFB2F93B933D3B924B2BADBEB1352F6`**로 원본 EXE와 동일했다. 이번 새 프런트엔드 빌드 및 현재 제품 소스로 원본 바이너리를 재현했다는 증거다.

Taskfile의 생산 리소스·compile 플래그와 같은 경로를 사용하되, 설치된 의존성과 바인딩을 활용하고 `npm install`/`go mod tidy`를 다시 수행하지 않았다. 새 PC의 설치·NSIS/MSIX·서명 및 GUI 조작을 검증했다는 뜻은 아니다. 증거: `evidence/native-build-status.json`, `native-syso.log`, `native-build.log`.

### A.2 UI 제안 및 마감 무결성

상단 리디자인 B는 4개 컴포넌트의 제안 패치다. `git apply --check` 통과, 실제 원본/후보 4컴포넌트의 Vite/Svelte 번들 exit 0, 후보 전체 frontend `svelte-check` **0 errors / 0 warnings, exit 0**을 확인했다. 기준 src/bindings 사본에 후보 4파일만 교체하고 원본 tsconfig/package와 기존 의존성을 참조했다.

before/after HTML은 같은 합성 상태·대역 bridge를 사용하며 소스·CSS 해시와 inline JS 문법을 대조했다. `CodeMentor_header_redesign_preview.html`은 이 두 HTML을 나란히 묶고 세 가지 창 크기를 선택하게 한 검토 파일이다. 실제 제품에 적용되거나 native UI 검사에 합격한 상태는 아니다. 최종 후보 소스 해시는 `ui/ui_redesign_candidate_manifest.json`과 `ui/manifest.json`, 검사 결과는 `ui/validation.json`, `ui/typecheck-status.json`, `ui/typecheck.log`에 있다.

**2026-12-02 11:18:02 KST, 산출물 저장 직전** Git 상태는 clean, HEAD는 감사 기준과 동일했고 원본 EXE 해시도 동일했다. 15차 보고서 경로가 비어 있음을 확인했다. 이번 감사에서 시작한 원격 합성 프로필 서버(PID 39740)와 scratch 비교 서버를 종료했다. 사용자의 실제 앱 프로세스는 조작하지 않았다. 최종 저장 후 새 감사 문서·증거만 추가되었는지는 `evidence/post-delivery-integrity.json`으로 별도 기록한다.
