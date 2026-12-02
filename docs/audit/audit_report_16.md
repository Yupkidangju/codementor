# CodeMentor 제16차 재감사 보고서

- **대상:** `D:\go\codementor`, CodeMentor 0.8.1.
- **감사일:** 2026-12-02, KST.
- **요청:** 제15차 수정 완료 후 동일 실패 조건을 다시 확인하고, 수정 주변의 추가 문제도 검토한다.
- **기준:** `AGENTS.md`, `AI_AUDIT_DOC_STANDARD.md`의 3-Pass 감사·재감사·증거 기준. 제15차 보고서와 `remediation_15.md`의 시정 주장 대조.
- **소스 식별:** HEAD `56723aef59dc092cdb9e6977015c2f3ea28f910a`에 적용된 미커밋 변경. HEAD만으로 이번 소스를 식별할 수 없다. 2026-12-02 13:41:38 KST의 변경/신규 파일 41개를 원격 SHA-256·바이트 크기와 대조했다.
- **감사자의 제품 변경:** 소스·제품 테스트·설정·구현 문서·배포 EXE 변경 없음. 새 감사 보고·증거, `.task` 격리 사본/산출물만 작성했다. 예외적으로 감사15에서 제가 배치했던 `.go` 증거의 확장자/보관 방식을 원문 해시 확인 후 바로잡았다(§11).
- **최종 판정:** **HOLD — 기존 시정의 효과는 확인됐으나 Major 4건이 남아 전체 정상 판정을 보류한다.**

## 1. 결론과 집계

**수정 필요가 확정된 항목은 6건: Major 4, Minor 2다.** 기존 3건이 부분 시정 상태로 남았고, 이번에 3건을 새로 확인했다. 활성 Critical은 없다. 별도로 상단 UI의 일부 수용 조건은 아직 직접 관측하지 못해 보류했다. 이 미관측을 새 결함으로 합산하지 않았다.

| ID | 구분 | 심각도 | 상태 | 현재 남은 문제 |
| --- | --- | --- | --- | --- |
| **A16-SEC-001** | 신규 회귀 | **Major** | Needs Fix | `report**.txt` 같은 일반 파일명 패턴이 하위 폴더에서 빠져 Git 제외 파일을 앱이 읽기·첨부·검색·인덱스에 허용 |
| **A15-DBG-003** | 기존 잔여 | **Major** | Needs Fix | 새 Hand-off 생성 중 추가 타이핑이 성공 응답에 덮이고 dirty=false. 전역 Escape는 저장/미저장 닫기 가드 우회 |
| **A15-DBG-002** | 기존 잔여 | **Major** | Needs Fix | 파일 A/B를 연속 체크하면 두 완료 순서 모두 B만 첨부로 남음 |
| **A16-IMP-001** | 신규 연결 누락 | **Major** | Needs Fix | 스킬 편집 콜백이 기존 리소스 목록 인수를 버려 새 목록·삭제 토글에 도달하지 못함 |
| **A15-IMP-002** | 기존 잔여 | **Minor** | Needs Fix | spec의 Node 20+ 및 다른 안내/엔진의 지나치게 넓은 버전 범위 |
| **A16-IMP-002** | 신규 화면 관측 | **Minor** | Needs Fix / 개선안 | 본문 표의 코드·모델명·식별자가 짧은 조각으로 분절되어 읽기 어려움 |

### 제15차 10개 항목의 재감사 상태

| 제15차 ID | 제16차 상태 | 독립 확인한 내용 |
| --- | --- | --- |
| A15-DBG-001, Critical | **Verified / Closed** | 기존 스킬 일반 저장 후 자료 2→2, 두 파일 바이트 보존. 부분 갱신·명시 삭제·전체 교체 대조도 통과 |
| A15-SEC-001, Major | **Verified / Closed — 원래 조건** | `private/**/hidden.txt` 깊이 0·1·2 모두 네 접근 경로 차단. 별도 회귀는 A16-SEC-001 |
| A15-SEC-002, Major | **Verified / Closed** | p255/p256 및 70KB 주석 뒤 규칙 모두 차단. 상한 초과 사유도 반환 |
| A15-DBG-002, Major | **부분 시정 / Needs Fix** | 이전 세션·제공자 응답은 방어됨. 연속 첨부 선택 소실은 남음 |
| A15-DBG-003, Major | **부분 시정 / Needs Fix** | 로컬 이동 가드·늦은 읽기는 시정. 생성 중 추가 입력·전역 닫기 경로는 남음 |
| FIN-F012, Major | **Verified / Closed — Re-audit #2** | hat/bar/overline/vec의 DOCX·평문 의미 보존. 제15차 표기는 Re-audit #1 |
| A15-DBG-004, Major | **Verified / Closed — 이벤트 처리 계약** | 현재 실제 handler가 조합 이벤트를 전송/확정 전에 방어. 실제 Windows IME 입력 순서는 별도 미관측 |
| A15-DBG-005, Major | **Verified / Closed** | CDP 16/17 이벤트 모두 실패 0, 각각 1ms |
| A15-IMP-001, Minor | **B안·현재 화면 개선 확인 / 수용 잔여 Hold** | 제공된 587×623 화면의 메뉴·현재 모델명은 온전. 최소 폭·ID/옵션 펼침·DPI·키보드 수용은 미관측 |
| A15-IMP-002, Minor | **부분 시정 / Needs Fix** | 서비스·메서드·이벤트·Wails 안내는 시정. Node 조건 잔여 |

기존 10건 중 **6건의 동일 실패 조건이 해소됐고, 3건은 수정이 더 필요하며, 1건은 B안과 현재 화면의 개선을 확인했으나 수용 범위가 남았다.** 같은 원인의 여러 입력을 새 결함으로 중복 집계하지 않았다.

## 2. 범위·기준선·제외 범위

### 2.1 확인한 문서와 구현

이 재감사는 제15차 전체 검토를 기준으로 수정된 기능군과 실제 연결 경로를 다시 확인했다. 전체 저장소의 모든 줄을 동일한 깊이로 새로 정독했다는 의미는 아니다. 기본 Go 검사와 프런트엔드 검사는 전체 해당 대상에 적용했고, 추가 프로브는 원래 실패 조건과 수정 주변의 최소 대조군으로 한정했다.

| 기능군 | 주요 문서/소스 | 이번 대조 범위 |
| --- | --- | --- |
| 시정 주장·빌드 | `remediation_15.md`, `spec.md`, `designs.md`, `README.md`, `CHANGELOG.md`, `BUILD_GUIDE.md`, `IMPLEMENTATION_SUMMARY.md`, `build.ps1`, Taskfile, package/lock | 시정 완료 주장, 환경·서비스·이벤트 계약, 빌드 재현 |
| workspace 보안 | `filter.go`, `scanner.go`, `reader.go`, `root_fs.go`, `workspace_test.go`, 생성 models.ts | globstar, 제외 정책 상한/파싱 실패, 직접 접근·검색·인덱스 일관성 |
| CDP | `internal/browser/cdp.go`, `browser_test.go`, manager 연결 | 응답 루프와 이벤트 worker 분리, 유한 큐, 기존 16/17 이벤트 |
| 프런트엔드 상태 | `App.svelte`, `FilesDrawer`, `SettingsDrawer`, `HandoffDrawer`, `Composer`, `asyncGuard.ts`, `composerKeyGuard.ts`, `test-async-state.mjs` | 선택 소유권·응답 순서·dirty·전역 닫기·IME 실제 handler |
| 스킬 | `store.go`, `parser.go`, `author.go`, `types.go`, `skills_test.go`, 스킬 바인딩, `SkillAuthorModal` | 기존 자료 보존, 부분 upsert, 명시 삭제, 전체 교체, AI 다듬기, UI 연결 |
| 수식·출력 | `docx_math.go`, `export_test.go`, `mathFormat.ts`, `office_extract.go`, multimodal/export 테스트 | 기존 네 accent 의미·분수/근호 대조·평문·DOCX 재입력 계약 |
| UI | HeaderBar·WorkspaceStrip·ChatControlTelemetryBar·SettingsDrawer, `tokens.css`, 사용자 새 이미지 | B안 반영, 현재 상단 표시, 표 가독성, 미관측 수용 조건 |

기존 검토 사본에 최신 **41개 파일·1,168,070바이트**를 SHA-256 확인 후 반영했다. 원본 상태는 추적 파일 37개 수정, 새 프런트엔드 파일 3개와 새 시정 문서를 포함한다. 이 수치는 사본 무결성 범위이며 문서의 모든 주장을 입증했다는 뜻은 아니다. 격리 Windows candidate에서도 docs를 제외한 변경 파일 40개의 hash를 검사했다.

세션·원격 Git·비밀 저장소의 Go 파일 5·13·5개는 이전 사본과 바이트가 같았다. 이번 변경 회귀가 없다는 비교 결과로 사용했으며, 실계정 원격 인증을 새로 검증했다고 확대하지 않았다.

### 2.2 실행·아티팩트 기준선

| 항목 | 확인값 |
| --- | --- |
| 대상 장치 | DESKTOP-2A7G28I, Microsoft Windows NT 10.0.26300.0, amd64 |
| 현재 도구 | Go 1.27.1, Node v24.22.1, npm 11.19.1, `C:\LocalDev\tools\mingw64\bin\gcc.exe` — 14:06 KST 재확인 |
| 제출 EXE | `D:\go\codementor\bin\CodeMentor.exe`, 0.8.1, 24,394,240바이트 |
| 제출 EXE SHA-256 | `987A8A45DED909BC0DA65EBD47B75EE87658058A36BC6A6BC40D9999E4B19750` |
| EXE 수정 시각 | 2026-12-02 12:41:47 KST |
| 감사 작업 폴더 | `D:\go\codementor\.task\audit16-20261202` |
| 실제 Go 프로브 사본 | 위 폴더의 `candidate`, 현재 미커밋 파일을 복사한 격리 사본 |
| 프런트엔드 함수 재현 | 원격 SHA 확인 사본, Linux Node v24.22.3, 실제 함수와 helper 사용 |
| 새 화면 | 사용자 제공 587×623px WebP. Windows DPI·CSS viewport는 미확정 |

### 2.3 제외·미관측 범위

- 실제 외부 모델 호출·유료 API·실계정 검색·원격 Git 인증·업로드는 수행하지 않았다. 실제 API 키나 사용자의 개인 스킬/세션을 합성 fixture로 사용하지 않았다.
- 현재 EXE의 창 클릭, 파일 저장 대화상자, Windows 한국어 IME 실제 이벤트 순서, ID/옵션 popup·설정 탭·키보드 초점은 이번 도구로 직접 조작하지 못했다. 사용자 새 화면은 보이는 상태에 대한 직접 자료다.
- 코더의 Word COM·Edge fixture·창 응답성 기록은 제출 증거로 구분한다. 이번 독립 DOCX XML/왕복 검사와 실제 Word 화면 관측을 혼동하지 않는다.
- 125%/150% Windows DPI 및 모든 창 크기, 모든 모델/문서/수식/패턴 조합은 검사하지 않았다.
- `node_modules`, `.git` 전체, 큰 과거 감사 증거 및 바이너리 자산 전체는 정독에서 제외했다. 설치된 의존성·생성 파일은 빌드에 필요한 범위로 사용했다.
- 새 의존성 설치, `go mod tidy`, binding 재생성, installer·서명·릴리스·배포는 수행하지 않았다. 현재 소스의 빌드·계약 재현이 대상이다.

## 3. 실제 검증 결과

| 검사 | 결과 | 해석 / 한계 |
| --- | --- | --- |
| `go vet ./...` | **PASS, exit 0** | 감사15 증거 포장 오류를 바로잡은 뒤 전체 경로 검사 |
| `CGO_ENABLED=1 go test -p=1 -parallel=1 -race -count=1 -json ./internal/...` | **PASS, 15패키지, 최상위 163 / 하위 포함 239, fail 0, skip 0** | 기존 제품 테스트. 명시적 skip 0과 모든 OS 분기 실행은 다름 |
| `npm run check` | **PASS, 오류 0 / 경고 0** | 전체 원본 프런트엔드 Svelte 검사 |
| `npm test` | **PASS, exit 0, 7개 스크립트** | Markdown·스킬 YAML·복사·출력·browser UI·Mermaid repair·async state 7개 스크립트 |
| `npm run build -- --outDir ../.task/audit16-20261202/dist` | **PASS, exit 0** | 원본 dist를 바꾸지 않은 새 출력 |
| 새 frontend dist + Windows syso + production native compile | **PASS, syso/build exit 0, 원본 EXE와 SHA-256 일치** | 원본 EXE를 교체하지 않는 격리 빌드 |
| 스킬 보존·계약 및 DOCX·CDP targeted Go 검사 | **PASS, exit 0** | 원래 반례와 제한된 추가 계약/정상 대조 |
| workspace 기존 6경로 | **모두 차단** | Git 제외와 제품 네 경로의 일치 |
| basename 신규 4경로 | **실패 1개 + 정상 대조 3개** | 관찰 명령 exit 0과 제품 계약 실패를 구별 |
| 실제 프런트엔드 함수 10개 관측군 | **잔여 2개 원인군 확인, 다른 대조 통과** | 첨부 2순서·Hand-off 추가 입력/Escape가 false; 합성 IPC/키 이벤트 |
| 기존 리소스 UI 실제 연결 | **FAIL, 2→0, 표시 false** | 직접 인수 전달 대조는 2→2, 표시 true |
| 원본 평문 수식 함수 11개 입력 | **의미 보존 관측** | 기본 x, 기존 4 accent, 분수·근호, underline·중첩·첨자·unknown fallback |
| 사용자 새 화면 | **현재 상단 정상 표시·표 가독성 문제 관측** | 펼친 상태·최소 폭·DPI 검증은 아님 |

Go 테스트의 `TestSymlinkEscapeBlockedByOsRoot`는 OS 심볼릭 링크 생성 권한이 없어 그 분기를 로그로 건너뛰고 PASS한다. Windows junction 차단 테스트는 실제 실행·통과했다. 이 차이를 `skip 0`에 숨기지 않는다.

프런트엔드 로그의 기존 `.npmrc minimum-release-age` 경고와 jsdom canvas 미구현 메시지는 별도 한계다. 검사 종료 코드와 함께 기록하며, canvas 픽셀 품질이나 모든 의존성 설치 환경의 정상 근거로 사용하지 않는다. Vite는 500kB 초과 청크 경고를 남겼다. 이번에는 실제 성능 장애로 측정하지 않았으므로 새로운 결함으로 집계하지 않는다.

원격 Windows 로그 원본 바이트는 SHA-256 확인 후 보존하고, 읽기용 UTF-8 정규화본을 별도로 제공한다. `windows_raw.zip`, `windows_partial_manifest.json` 및 최종 manifest가 이 구분을 기록한다. 재현 스크립트의 소스/출력 경로만 바꾼 CLI adapter는 원래 관측과 동일한 결과가 나오는지 비교했다.

## 4. 종료한 기존 실패 조건의 근거

### 4.1 A15-DBG-001 — 기존 스킬 자료 보존

제15차 동일 `resources:nil` 일반 편집·저장 프로브를 재사용했다. 자료는 **2→2**, `references/rules.md`, `assets/template.txt` 모두 존재·바이트가 보존됐다. 추가 소형 프로브에서 부분 참조 upsert가 빠진 asset/script를 유지하고, 같은 경로 수정·삭제 충돌은 원본 변경 전에 거부되며, 명시 삭제는 선택 파일만 제거하고 `ReplaceAllResources:true`에서만 전체 교체가 작동했다.

새 `SaveDraft`/`RefineDraft` 계약과 실제 제품 회귀 테스트도 확인했다. **원래 Critical 데이터 소실 반례는 종료**한다. 새 리소스 UI의 인수 누락은 저장소 보존 실패와 달라 A16-IMP-001로 분리했다. 근거: `targeted-probes.log`, `go-tests.jsonl`.

### 4.2 A15-SEC-001/002 — 기존 제외 패턴·불완전 정책

`private/**/hidden.txt`의 깊이 0·1·2와 p255/p256, 70KB 주석 뒤의 `hidden.txt` 총 6개 경로에서 읽기·첨부는 차단됐고 검색·인덱스에서 제외됐다. p256은 `scope limit (256) exceeded`를 명시했다. 실제 네 API를 호출한 결과이며 `operationsExecuted=true`다.

긴 주석 처리, 상한/파싱 실패 scope의 차단, 직접 경로의 조상 규칙 검증이 연결돼 있다. 기존 두 ID의 해당 실패 조건은 종료한다. 새 일반 파일명 wildcard 회귀는 §7에서 별도로 기록한다. 근거: `workspace-probes.json`.

### 4.3 FIN-F012 — Re-audit #2: 수식 의미 보존

`\hat{x}`, `\bar{x}`, `\overline{x}`, `\vec{x}`는 DOCX에서 각각 accent/bar 구조를 가지며 plain `x`와 더 이상 동일하지 않다. 평문도 `hat(x)`, `bar(x)`, `overline(x)`, `vec(x)`로 구별된다. 분수·근호 대조가 유지되고, 현재 제품의 DOCX 생성·재입력 및 별도 OMML 입력 테스트도 통과했다.

기존 네 반례는 종료한다. 모든 LaTeX 명령 지원이나 실제 Word 화면의 완전성을 선언하지 않는다. 근거: `targeted-probes.log`, `math_plaintext_results.json`, `go-tests.jsonl`.

### 4.4 A15-DBG-004 — 조합 중 키 이벤트

현재 `handleKeyDown`은 전송·mention/slash 확정 전에 실제 `isIMEComposingKeyEvent`를 사용한다. local composition, `isComposing`, keyCode 229, key `Process`의 네 조합 조건에서 전송·확정·preventDefault가 모두 0회였다. 일반 Enter는 전송 1회, Shift+Enter는 전송 0회, 일반 mention Enter의 선택은 유지됐다.

제15차 원본 함수의 조합 방어 누락은 종료한다. Windows 한국어 IME의 실제 조합 확정 및 다음 Enter 순서는 짧은 실사용 확인이 남는다. 근거: `frontend_reaudit_probe_results.json`.

### 4.5 A15-DBG-005 — CDP 17개 이벤트 정체

동일 loopback WebSocket 순서에서 16이벤트는 정상16/실패0, 17이벤트는 정상17/실패0이며 각각 1ms로 완료됐다. 제15차 프로브가 ‘버그 재현’을 PASS로 수집하던 assertion은 이번에 **양쪽 모두 실패 0이어야 PASS**하도록 조정했다. 원래 정체 조건은 종료한다. 이 값은 작은 합성 사례의 관측이지 실제 Chromium 처리량 벤치마크가 아니다. 근거: `targeted-probes.log`와 `reaudit16_cdp_probe_test.go.txt`.


## 5. Pass 1 — 문서·구현 정합성

### A16-IMP-001 — 기존 스킬의 리소스 목록·선택 삭제 UI에 도달할 수 없음

- **Severity / Status:** Major / Needs Fix. 신규 항목.
- **Pattern / Area:** 공개 UI 계약과 실제 콜백 연결 불일치 / 설정 → 스킬 편집 → 리소스 관리.
- **Owner:** Coder. 재감사 Auditor.
- **계약:** `designs.md:180`은 기존 스킬의 리소스 목록과 명시적 삭제 토글을 설명하며, `CHANGELOG.md:9–10`은 이를 완료 기능으로 기록한다. `spec.md:439,770–771`의 저장소 계약은 미지정 리소스 보존과 명시 삭제를 구별한다.

`SettingsDrawer.svelte:776–799`는 상세 조회에서 받은 리소스 목록을 `onOpenSkillAuthor(draft, true, det.resources ?? [])`로 보낸다. 그러나 `App.svelte:2148`의 실제 prop 연결은 `(draft, editingExisting) => openSkillAuthor(draft, editingExisting)`이다. 세 번째 인수가 이 단계에서 빠지고, `openSkillAuthor:1357–1365`의 `existingResources=[]` 기본값이 적용된다. `SkillAuthorModal.svelte:530–550`은 `editingExisting && existingResources.length > 0`일 때만 기존 리소스 목록과 삭제/복구 토글을 보여 준다.

최신 원본의 `editSkill`, `openSkillAuthor`, 실제 App 람다, 실제 모달 표시 조건을 추출하여 합성 상세 조회 응답으로 실행했다. 제품 파일은 변경하지 않았다.

| 관측 | 실제 콜백 | 인수를 직접 전달한 harness 대조군 |
| --- | ---: | ---: |
| 상세 조회의 리소스 | 2 | 2 |
| Settings가 보낸 리소스 | 2 | 2 |
| App에 도착한 리소스 | **0** | **2** |
| 모달 열림 | true | true |
| 기존 리소스 영역 표시 조건 | **false** | **true** |
| 사용자 오류 | 없음 | 없음 |

**기대/실제:** 기존 항목 2개를 보고 한 개만 삭제 예정으로 선택할 수 있어야 한다. 실제 설정의 편집 진입 경로에서는 목록 자체가 숨겨진다. 서버의 파일 보존 시정과 별개이며, 다시 파일이 삭제된다는 증거로 해석하지 않는다.

**영향:** 새로 문서화한 기존 리소스 선택 삭제 기능을 사용자가 실행할 수 없다. Go 저장소 계약 테스트와 TypeScript 검사만으로는 이 연결 단절을 검출하지 못한다.

**시정 방향:** 세 번째 인수를 전달하거나 `onOpenSkillAuthor={openSkillAuthor}`로 연결한다. 실제 설정 → 기존 스킬 편집에서 목록이 표시되고, 선택한 한 경로만 `deleteResources`로 전달되며 나머지 파일은 유지되는지 확인한다. 별도 기능 확장은 필요 없다.

**증거:** `evidence/audit_16/results/skill_ui_resource_results.json`, `evidence/audit_16/probes/reaudit16_skill_ui_probe.mjs`. `contractPass:false`는 실패 관측이다. 직접 전달 대조군은 harness의 반증 대조이며 원본 패치 적용 결과가 아니다.

### A15-IMP-002 — Re-audit #1: 문서 정합성은 일부 시정됐으나 Node 조건이 남음

- **Severity / Status:** Minor / Needs Fix, 부분 시정.
- **Pattern / Area:** 빌드 지원 범위와 잠긴 의존성의 호환성 선언 불일치.
- **Owner:** Coder. 재감사 Auditor.

10개 서비스·85개 메서드·17개 이벤트의 요약, Git 메서드 두 개, `ChatDoneEvent.status?`, `BrowserStatusEvent.captureEpoch?`, Wails 3.1.0 설치 안내는 이번 문서에서 시정됐다. 남은 부분은 Node 버전 안내다.

| 근거 | 현재 내용 |
| --- | --- |
| `spec.md:87` | **Node.js 20+** |
| `README.md:69` | 22.22.2+, 빌드·CI 권장 24+ |
| `BUILD_GUIDE.md:15,192`, `build.ps1:70` | 22.22.2+, 권장 24+ |
| `frontend/package.json:6` | `>=22.22.2` |
| `frontend/package-lock.json:1829`, jsdom 31.0.1 | `^22.22.2 || ^24.15.0 || >=26.0.0` |
| 같은 lock의 w3c-xmlserializer, 2882행 | 같은 지원 범위 |

`>=22.22.2`는 23.x, 24.0–24.14.x, 25.x도 허용하지만 잠긴 의존성의 선언 범위는 이들을 포함하지 않는다. `spec.md`의 Node 20+도 여전히 이전 안내다. 모든 제외 버전에서 실제 빌드가 실패한다고 주장하는 것은 아니다. 문서·프로젝트 엔진이 의존성이 선언한 지원 범위와 다르다는 점이 확인됐다.

**시정 방향/재감사:** 실제 검증한 Node 24 계열과 정확한 하한(24.15.0 이상)을 기준으로 문서·CI 안내·엔진·lock 루트 메타데이터를 맞추거나, 의존성과 같은 범위를 명시한다. 버전 행렬을 대규모로 재실행할 필요는 없다. 같은 지원 범위가 일관되게 안내되고 채택한 환경에서 기존 검사가 통과하면 된다.

## 6. Pass 2 — 실행·개발 품질

### A15-DBG-002 — Re-audit #1: 연속 첨부 선택 소실이 남음

- **Severity / Status:** Major / Needs Fix, 부분 시정.
- **Pattern / Area:** 비동기 응답과 사용자 선택 상태의 수명 불일치 / 파일 첨부.
- **Owner:** Coder. 재감사 Auditor.
- **계약:** `spec.md:1347`의 최신 선택 보존. 제15차 동일 항목의 연속 A/B 선택 조건.

이전 세션의 늦은 refresh와 이전 제공자의 늦은 모델 목록 조회는 현재 함수 실행에서 방어됐다. 그러나 첨부 경로는 여전히 선택 집합을 응답 이후에 갱신한다. `App.svelte:1213–1244`에서 `next=[...attachedPaths,relPath]`를 만들고 `PreviewFileMetaForModel`을 기다린 뒤에만 `attachedPaths=next`가 적용된다. 실제 `FilesDrawer.svelte:153–159`의 checkbox는 대기 중 비활성화되지 않는다.

최신 실제 `toggleAttachment`와 `addAttachment`를 원래 가드 그대로 실행하여 두 완료 순서를 비교했다.

| 완료 순서 | 미리보기 요청 | 최종 첨부 | 기대 |
| --- | --- | --- | --- |
| A 응답 → B 응답 | `[first.txt]`, `[second.txt]` | **`[second.txt]`** | A+B |
| B 응답 → A 응답 | `[first.txt]`, `[second.txt]` | **`[second.txt]`** | A+B |

새 `attachmentOpSeq`는 오래된 A 응답을 버리지만, 최신 B 요청에도 A가 들어 있지 않다. 따라서 사용자가 두 파일을 차례로 체크한 선택 의도가 보존되지 않는다. 실제 디스크 파일 삭제가 아니라 모델에 전달하려던 근거 파일이 첨부 집합에서 빠지는 문제다.

**시정 방향:** 사용자 입력 시점의 선택 집합을 먼저 유지하고, 미리보기 결과를 해당 선택 revision에 종속시킨다. 제거·세션/작업공간 전환·모델 재계산과 같은 상태 기준을 공유한다. 명시적으로 입력을 잠가 직렬 처리하는 정책도 가능하지만 현재 구현은 그 정책을 사용하지 않는다.

**재감사:** A/B 연속 선택을 두 완료 순서로 확인하고, 최종 선택·미리보기·예산이 A+B에 일치하는지 본다. 이번에 정상인 제거 후 지연 응답과 작업공간/세션 전환 대조군도 유지한다. 현재 `test-async-state.mjs`의 helper 검사에는 이 연속 추가 조건이 빠져 있다.

**증거:** `evidence/audit_16/results/frontend_reaudit_probe_results.json`의 `attachment-concurrent-add-0-1`, `attachment-concurrent-add-1-0`. 같은 파일의 세션·제공자·제거/전환 대조는 통과했다. 합성 IPC로 응답 순서만 통제했으며 네이티브 클릭 E2E라고 주장하지 않는다.

### A15-DBG-003 — Re-audit #1: Hand-off 생성 중 추가 입력 소실과 닫기 가드 우회

- **Severity / Status:** Major / Needs Fix, 부분 시정.
- **Pattern / Area:** 저장 요청 snapshot과 현재 편집 상태의 혼동 / Hand-off.
- **Owner:** Coder. 재감사 Auditor.
- **계약:** `spec.md:1347`의 미저장 초안 보존, 저장 중 이동 차단 및 dirty 전환 확인.

저장 중 `+ 새 문서` 이동 차단, 미저장 전환 확인, 늦은 문서 읽기 응답의 무효화는 반영됐다. 기존 문서의 `saveEdit`은 응답 대기 중 입력을 보존하고 dirty=true로 남기는 정상 대조를 확인했다.

**남은 경로 A — 새 문서 생성 중 같은 초안에 계속 입력:** 제목 input(`HandoffDrawer.svelte:591`)과 본문 textarea(736)는 saving 중에도 편집 가능하다. `createDoc:342–345`는 성공 응답 뒤 제목·본문과 saved 기준값을 모두 응답 내용으로 덮는다.

| 시점 | 제목 / 본문 |
| --- | --- |
| 생성 요청 | `A title` / `A content` |
| 응답 전에 추가 입력 | `A title with more typing` / `A content plus unsaved sentence` |
| 응답 후 관측 | **`A title` / `A content`, dirty=false** |

추가 문장이 사라지고 미저장 표시도 없어지므로 데이터 보존 계약 위반이다. 새 문서로 이동하는 버튼을 막은 것만으로 같은 문서 안의 입력 소실까지 해결되지는 않았다.

**남은 경로 B — 전역 Escape:** `App.svelte:663–685`는 Hand-off의 saving/dirty 판단을 거치지 않고 `activeDrawer='none'`으로 닫는다. 실제 전역 keydown 함수 실행에서 이를 확인했다. 부모의 직접 drawer 전환도 로컬 가드와 같은 경계가 아니다. Escape 한 번만으로 내용이 즉시 삭제됐다고 판정하지 않는다. 확인된 것은 저장 중 닫기 금지·미저장 전환 확인이 키보드 경로에서 우회된다는 점이다.

**시정 방향:** 생성 중 입력란을 명시적으로 잠그거나, 저장 요청 당시 snapshot만 saved 기준값으로 갱신하고 그 뒤의 타이핑은 보존한다. 새 문서 ID·sha 적용과 저장 안내는 유지하되 dirty 상태를 정확히 계산한다. 버튼·backdrop·Escape·부모 drawer 전환이 같은 닫기 정책을 사용하게 한다. 생성/수정/삭제 완료에도 작업공간과 편집 대상 소유권을 확인한다.

**재감사:** 생성 중 같은 문서에 추가 입력을 해도 보존 또는 명시적 편집 잠금이 성립하고 dirty 상태가 정확해야 한다. 저장 중 Escape, 미저장 상태 Escape가 버튼과 같은 정책을 따라야 한다. 정상 기존 문서 저장 및 늦은 Read 대조군은 유지한다.

**증거:** 같은 프런트엔드 결과 JSON의 `handoff-create-typing-in-flight`, `handoff-root-Escape-bypasses-local-navigation`, 정상 대조 `handoff-existing-save-typing-control`, `handoff-late-read-dirty-navigation-control`. 새로운 ID를 추가하여 같은 초안 보존 원인을 중복 집계하지 않았다.


## 7. Pass 3 — 보안

### A16-SEC-001 — `report**.txt` 같은 일반 파일명 wildcard가 하위 경로에서 누락됨

- **Severity / Status:** Major / Needs Fix. 시정 과정에서 생긴 신규 회귀.
- **Pattern / Area:** 제외 정책과 실제 읽기 경계 불일치 / workspace matcher.
- **Owner:** Coder. 재감사 Auditor.
- **계약:** `spec.md:318–320,1345–1346`의 공통 `.gitignore` 접근 경계. Git 공식 문서의 PATTERN FORMAT은 시작·중간 `/`가 없는 패턴을 하위 레벨에도 적용하며, 독립 globstar 형태 외의 연속 별표를 일반 wildcard로 처리한다. 근거: https://git-scm.com/docs/gitignore (2026-12-02 확인).

최신 Windows 제품 함수에서 아래의 합성 저장소를 만들고 `git check-ignore --no-index --quiet`와 `ReadFileLines`, `InspectAttachment`, `SearchText`, `FindEntry`를 비교했다. 실제 사용자 파일이나 비밀은 사용하지 않았다.

```gitignore
report**.txt
single*.txt
```

| 경로 | Git 제외 | 제품 읽기 | 첨부 | 검색 | 인덱스 | 판단 |
| --- | --- | --- | --- | --- | --- | --- |
| `report-root.txt` | 예 | 차단 | 차단 | 제외 | 제외 | 정상 루트 대조 |
| `deep/report-child.txt` | 예 | **허용** | **허용** | **포함** | **포함** | **정책 누락** |
| `deep/single-child.txt` | 예 | 차단 | 차단 | 제외 | 제외 | 정상 단일 별표 대조 |
| `deep/public.txt` | 아니오 | 허용 | 허용 | 포함 | 포함 | 정상 공개 파일 대조 |

실패 파일에서는 `AUDIT_SYNTHETIC_MARKER` 본문이 실제 반환됐고 `truncated=false`였다. 명령의 exit 0은 JSON 관측 수집이 끝났다는 뜻이며 보안 계약의 PASS가 아니다.

**원인:** `internal/workspace/filter.go:572–591`의 `strings.Contains(pat,"**")`가 basename 분기보다 먼저 실행된다. `report**.txt`도 전체 경로 세그먼트 DP에 전달되므로 한 세그먼트 패턴이 `deep/report-child.txt`의 두 세그먼트에 맞지 않고 false로 끝난다. 이후 `!r.hasSlash && !r.anchored` 분기가 실행되지 않는다. 감사15 소스는 이 일반 파일명 패턴을 `path.Match(pattern,base)`로 처리했다.

**영향:** 사용자가 제외한 파일이 읽기·첨부 후보·검색·프로젝트 인덱스에 포함될 수 있다. 실제 외부 모델 전송, Hard Denylist의 `.env`·개인키 우회, 실제 비밀 유출은 이번에 관측하지 않았다. 중간 `/**/`의 기존 재현이 해결됐다는 결과를 전체 matcher의 정상 보증으로 확대할 수 없는 이유다.

**시정 방향:** slash 없는 비고정 패턴에 basename 의미를 먼저 적용하고, 경로 세그먼트로 쓰이는 독립 `**`의 DP와 구분한다. 기존 중간·후행 globstar 및 부정 규칙을 유지한다.

**재감사:** 위 네 경로에서 Git과 네 제품 경로의 판정이 일치하고, 원래 `private/**/hidden.txt`의 깊이 0·1·2 차단이 유지되면 된다. 더 큰 임의 패턴 행렬을 추가할 필요는 없다.

**증거:** `evidence/audit_16/results/basename-probes.json`, `workspace-probes.json`, `probes/reaudit16_basename_probe.go.txt`. 기존 A15-SEC-001의 중간 globstar 실패와 다른 분기에서 생긴 회귀이므로 별도 ID로 기록한다.

## 8. 상단 디자인 및 현재 화면

### A15-IMP-001 — Re-audit #1: B안 적용과 제출 화면의 상단 개선 확인

**상태:** B안 소스 반영 및 제공된 현재 화면의 개선 확인. 최소 폭·펼친 상태·DPI·실제 키보드 수용 검증은 **Hold**. 새로운 상단 결함이 확인됐다는 뜻은 아니다.

최신 `HeaderBar`, `WorkspaceStrip`, `ChatControlTelemetryBar`, `SettingsDrawer`를 제15차 B안과 대조했다. 메뉴 한글 표기, 작업공간 행 정리, 모델 독립 행, 전체 ID 펼침, 대화 옵션 재배치, 설정의 반응형 탭이 반영됐다. 모델 select의 줄임표와 전체 ID의 `overflow-wrap:anywhere`도 연결돼 있다.

사용자가 이번 재감사 중 제공한 `image(7).webp`는 **587×623px**이다. 이 화면에서 `파일·문서·대화·설정`과 현재 `Gemini 4 Hydrogen` 모델명이 온전히 보이며 모델 행과 옵션 요약이 분리돼 있다. 이전 이미지 320×531px보다 넓으므로 동일 크기의 전후 비교로 간주하지 않는다. 이미지 픽셀 크기만으로 CSS viewport 또는 Windows DPI를 확정하지 않는다.

| 확인 대상 | 근거와 판단 |
| --- | --- |
| 현재 상단 메뉴·현재 모델명 | 사용자 새 화면에서 온전히 표시됨 |
| B안 4개 컴포넌트 | 최신 소스 반영 확인; 재적용할 필요 없음 |
| 전체 ID·정보·대화 옵션 펼침 | 소스 경로는 존재하나 새 이미지에서는 접혀 있음 |
| 좁은 창·설정 탭·popup·초점 | 실제 새 관측 없음 |
| Windows 125%/150% 배율 | 실제 새 관측 없음; CSS 크기와 구분 |

코더의 `remediation_15.md`에 기록된 Edge fixture의 344×501~600×800·긴 모델 ID 검사, Windows 창 응답성 기록은 제출 자료다. 이번 감사자의 직접 화면 조작으로 표현하지 않는다. 추가 수용 확인은 최소 폭에서 메뉴와 긴 모델의 전체 ID 확인 경로, 옵션/설정 열기·닫기, Tab/Escape와 초점 복귀를 짧게 확인하면 된다.

새 이미지의 SHA-256은 `e86cfec12bb144e93f540413ce072b4940123167e22f7342e6a53611e986debb`이다. 보존본은 `evidence/audit_16/ui/current-ui-user-screenshot.webp`, 메타데이터는 `user_screenshot_manifest.json`에 있다.

### A16-IMP-002 — 표 안의 식별자가 잘게 분절되어 읽기 어려움

- **Pass / Severity / Status:** Implementation·UX / Minor / Needs Fix — 개선안 제안.
- **Pattern / Area:** 좁은 셀의 읽기 최소폭과 줄바꿈 정책 / Markdown 표.
- **Owner:** Coder. 실제 화면 수용은 Human·Auditor.

새 화면의 본문 표에서 `merkle-audit-ledger`, `Redact`, `WORM-lock`가 짧은 조각으로 여러 줄에 나뉜다. 상단의 메뉴 잘림과는 별개다. 실제 문자열 삭제, 복사·내보내기 손상, 수식 의미 소실은 이 화면에서 확인하지 않았다.

`frontend/src/styles/tokens.css:119–124`의 `.md-body`는 `word-break:break-word; overflow-wrap:anywhere`를 사용한다. 표는 249–260행의 `width:100%`를 따르며, 표 셀·inline code에 읽기 최소폭과 임의 분절 예외가 없다. 230–235행의 wrapper에는 이미 `overflow-x:auto`가 있다. **가로스크롤 기능의 부재가 아니라, 식별자를 잘게 나눠 열을 먼저 축소할 수 있는 CSS 조합이 현재 관측과 부합한다.** 정확한 layout 측정은 이번 이미지로 대신하지 않았다.

**개선안:** 화면의 표에만 적절한 열 최소폭을 두고 내용이 길면 표 내부에서 가로스크롤하게 한다. 표 안 코드·모델명·해시 같은 식별자는 임의 문자 단위 분절을 막고, 일반 서술 셀과 본문 문단은 정상 줄바꿈을 유지한다. 모든 셀에 일괄 `nowrap`을 주면 설명문 때문에 표가 과도하게 넓어질 수 있으므로 피한다. 기존 PDF·인쇄용 CSS에는 화면 정책을 자동 확장하지 않는다.

**재감사:** 같은 표·같은 창 크기로 식별자가 읽을 수 있는 단위로 유지되고, 가로스크롤이 표 wrapper에만 생기며 메시지 전체·입력창 폭은 넘치지 않는지 확인한다. 일반 설명문, 복사/내보내기의 기존 경로도 유지돼야 한다. 원본 마크다운 전체를 다시 확보하거나 수많은 해상도를 검사할 필요는 없다.

**증거:** 사용자 새 화면, `tokens.css`의 위 규칙, 프런트엔드 독립 보고서 §7. 이번에는 개선 방향만 제안했으며 제품 CSS를 변경하지 않았다.


## 9. Pass 간 불일치·판단·남은 범위

### 9.1 시정 기록과 실제 동작

`remediation_15.md`의 일괄 완료 주장은 이번 반례가 남은 범위까지 유효하지 않다. 특히 첨부·Hand-off의 ‘최신 선택/미저장 내용 보존’과 리소스 삭제 UI는 문서상 완료와 실제 연결 상태가 다르다. 같은 결함을 문서 불일치라는 별도 ID로 중복 계산하지 않고 각 finding에 문서 근거를 연결했다.

추가된 helper 테스트가 통과해도 실제 checkbox → App → 비동기 응답의 선택 생명주기나, Settings → App 람다 → 모달의 세 번째 인수 전달까지 보증하지 않는다. 이번 재감사는 그 실제 연결에서 원본 함수를 실행해 반례를 확인했다. 빌드 성공과 UI 상태 계약 실패는 함께 성립할 수 있다.

### 9.2 Accepted Risk / Needs Spec Clarification

- **Accepted Risk:** 이번 사용자나 소유자가 명시적으로 수용한 새 위험은 없다. 미해결 Major를 묵시적으로 허용하지 않았다.
- **Needs Spec Clarification:** 보존·선택·접근 경계의 기대는 문서와 사용자 동작으로 충분해 주요 항목에 추가 사양 확인이 필요하지 않다. 표의 정확한 열 최소폭은 코더가 실제 콘텐츠로 조정할 구현 선택이며, 수정에 앞서 반드시 사용자 승인을 받아야 하는 불명확한 계약으로 보지 않는다.
- **실사용 관측 잔여:** 최소 폭의 상단, ID/옵션 펼침, 설정 탭, Windows IME, DPI는 이번 확인 범위 밖이다. 관측하지 못한 상태를 PASS나 새 기능 결함으로 만들지 않았다.

### 9.3 검토했으나 새 결함으로 집계하지 않은 것

후행 `/**`가 부모 디렉터리 자체를 제외할 수 있다는 초기 후보는 DP의 최소 한 세그먼트 조건과 모순되어 제외했다. 동일한 오래된 세션/제공자 응답, 늦은 Hand-off 읽기, 제거 후 첨부 응답은 정상 대조로 확인됐다. 감사15 `.go` 증거가 Go 패키지 검색을 방해한 일은 감사자가 만든 산출물 문제로 분리했다. 실제 비밀 유출·실계정 문제·Word 픽셀 손상을 근거 없이 추가하지 않았다.

## 10. 필요한 수정과 좁은 재감사 조건

| 우선순위 | 항목 | 필요한 변경 | 종료 조건 |
| --- | --- | --- | --- |
| 1 | A16-SEC-001 | 일반 파일명 wildcard와 경로 globstar 분기 구분 | 새 4경로 Git 일치 + 기존 중간 globstar 3경로 유지 |
| 1 | A15-DBG-003 | 생성 중 편집 보존/잠금, 정확한 saved 기준값, 공통 닫기 가드 | 추가 타이핑 보존 또는 명시 잠금, 정확한 dirty, Escape 정책 일치 |
| 2 | A15-DBG-002 | 응답과 사용자 선택 집합 분리 | A/B 두 완료 순서 모두 두 파일 유지, 제거/전환 대조 유지 |
| 2 | A16-IMP-001 | 기존 리소스 세 번째 인수 전달 | 실제 설정 편집에서 목록 표시, 선택 한 개만 삭제, 나머지 유지 |
| 3 | A15-IMP-002 | 문서·엔진·lock 루트의 지원 Node 범위 통일 | 채택 환경 안내 일치 및 기존 검사 통과 |
| 3 | A16-IMP-002 | 화면 표의 최소폭·코드 분절·내부 스크롤 조정 | 같은 표/크기에서 식별자 가독성, wrapper 내부 스크롤, 본문/인쇄 경로 유지 |
| 수용 마감 | A15-IMP-001·DBG-004 | 이미 반영된 B안/IME 코드의 짧은 실제 창 확인 | 좁은 창·긴 ID·옵션/설정·키보드, 조합 확정 0회 전송/일반 Enter 1회/Shift+Enter 줄바꿈 |

기존에 종료한 스킬 보존, 수식, CDP, fail-closed 정책을 되돌리지 않아야 한다. 후속 검사는 해당 실패 조건과 정상 대조를 우선하며 새로운 기능 확장이나 임의의 큰 조합 행렬을 요구하지 않는다. 전체 기본 gate가 프로젝트 기준에 필요한 경우에만 한 번 실행하고, 새로운 실패가 없다면 반복 확장하지 않는다.

## 11. 감사 증거의 보관·무결성 및 감사자 측 교정

### 11.1 감사15 Go 증거의 배치 교정

제15차에서 감사자가 `docs/audit/evidence/audit_15/probes/` 아래에 서로 다른 Go package의 `.go` 파일 4개를 그대로 제공했다. 이 때문에 `go vet ./...`의 패키지 검색이 실패했다. **이 항목은 제가 남긴 증거의 배치 오류이며 제품 코더의 회귀로 집계하지 않는다.**

이번에 기존 `manifest.json`의 SHA-256와 네 파일을 각각 대조하고 다음과 같이 보존 방식을 교정했다.

1. 동일 원문을 `audit15_go_probe_sources.zip`에 보관했다.
2. 네 원본의 내용은 그대로 두고 `.go`를 `.go.txt`로 이동했다.
3. `LAYOUT_NOTE_AUDIT16.md`와 경로/해시 대응 JSON을 남겼다.
4. 기존 감사15 보고서와 원래 manifest는 역사 기록으로 유지했다.
5. 교정 후 **`go vet ./...` 전체 명령이 exit 0**으로 완료됐다.

이번 감사16 Go 프로브도 `.go.txt`로 제공하고 실제 실행은 `.task`의 해당 격리 package에서만 했다. 이번 감사16 증거 묶음의 `.go.txt` 프로브를 프로젝트에 풀어도 혼합 Go package가 생기지 않는다.

### 11.2 원본 보호 확인

보고서 저장 전 **2026-12-02T14:06:17.2396399+09:00** 재대조에서 입력 41개 모두 기준 SHA-256와 일치했고, Git HEAD·전체 `git status --short` 출력이 감사 시작과 정확히 같았다. 제출 EXE의 24,394,240바이트 및 SHA-256도 동일했다. 14:07:29 KST에 완료된 독립 native 생산 빌드는 제출 EXE와 같은 SHA-256를 생성했다. 사용자의 기존 미커밋 수정은 보존됐으며 clean worktree라고 주장하지 않는다.

감사 중 원격 응답 지연이 있었으나 장치는 온라인이었고 사용자가 연결 상태를 확인했다. 응답 지연 자체를 제품 기능 결함으로 집계하지 않았다.

감사 작업의 운용상 실패도 제품 실패와 구분한다. 초기 ZIP 생성은 .NET compression enum assembly를 먼저 불러오지 않아 중단됐고, 원본 hash와 대상 부재를 다시 확인한 뒤 완료했다. 상태 조회에서 중첩 PowerShell의 변수 확장 오류가 한 번 있었으며 읽기 명령만 재작성했다. 비동기 파일 쓰기가 완료되기 전에 native build 스크립트를 호출한 시도는 파일 미발견으로 종료됐고, 쓰기 완료 확인 후 정상 호출했다. 이 실패들을 제품 검사 FAIL로 합산하지 않았다.

### 11.3 증거 지도

| 경로 (`docs/audit/` 기준) | 내용 |
| --- | --- |
| `audit_report_16.md` | 이 통합 보고서 |
| `evidence/audit_16/README.md` | 범위, 재현 방법, 성공/실패 해석 |
| `evidence/audit_16/results/DELTA_MANIFEST.json` | 최신 41파일 기준 SHA-256·크기 |
| `evidence/audit_16/results/go-test-summary.json`, `go-tests.jsonl`, `go-vet.log` | 기본 Go 검사와 OS 분기 한계 |
| `evidence/audit_16/results/frontend-*.log`, `frontend-status.json` | Svelte·7개 스크립트·새 bundle |
| `evidence/audit_16/results/targeted-probes.log`, `workspace-probes.json`, `basename-probes.json` | 스킬·DOCX·CDP·기존 제외 사례·신규 회귀 |
| `evidence/audit_16/results/frontend_reaudit_probe_results.json` | 실제 함수의 비동기/IME 관측 |
| `evidence/audit_16/results/skill_ui_resource_results.json`, `math_plaintext_results.json` | UI 인수 전달·평문 변환 |
| `evidence/audit_16/results/native-build-status.json` | 생산 컴파일·원본 EXE 해시 대조 |
| `evidence/audit_16/results/pre-delivery-integrity.json` | 제품 입력/기존 수정 상태 보호 확인 |
| `evidence/audit_16/ui/current-ui-user-screenshot.webp` | 사용자 새 화면 원본 바이트 |
| `evidence/audit_16/probes/` | 실제 감사 프로브 및 경로를 인수로 받는 Node 재현본 |
| `evidence/audit_16/analysis/` | 기능군별 독립 검토 기록 |
| `evidence/audit_16/windows_raw.zip`, `manifest.json` | Windows 로그 원본 및 전체 산출물 해시 |

## 12. 최종 판정 및 코더 인계

**HOLD를 유지한다.** 기존 Critical 자료 삭제를 포함한 여러 실패 조건은 시정됐고 기본 검사도 통과했다. 하지만 제외 정책 회귀와 첨부/Hand-off 상태 소실, 리소스 UI 연결 누락의 Major 4건은 실제 실행 또는 실제 원본 함수 실행으로 확인됐다. 다음 단계는 이미 개선된 기능을 유지하면서 이 네 경계를 수정하고 Minor 2건을 정리하는 것이다.

이 보고서는 무조건 적용할 변경 명령이 아니다. 코더는 최신 사용자 요청·문서·현재 코드·증거를 비교해 필요한 수정만 수행하고 시정 기록을 갱신해야 한다. 이번 감사는 `AI_AUDIT_DOC_STANDARD.md §3.1`에 따라 제품 소스·테스트·설정·구현 문서를 직접 변경하지 않았다.

### Coder Handoff

```text
D:\go\codementor\docs\audit\audit_report_16.md를 읽고 각 지적을 최신 프로젝트 문서와 실제 코드에 대조한 뒤 필요한 부분만 수정하세요.
우선 A16-SEC-001, A15-DBG-003, A15-DBG-002, A16-IMP-001의 네 Major를 해결하고, Node 범위(A15-IMP-002)와 표 가독성(A16-IMP-002)을 정리하세요.
이미 시정된 스킬 자료 보존·수식 의미·CDP·제외 정책 fail-closed 동작과 상단 B안을 유지하세요.
계약 변경이 필요하면 문서를 먼저 맞추고, 보고서의 제한된 재현/정상 대조와 필요한 기본 gate만 실행하세요. 실제 화면·Windows IME 확인과 함수/합성 이벤트 검사를 구분하여 remediation_16.md에 결과·명령·실행 파일 해시·남은 제한을 기록하세요. 커밋/푸시/배포는 요청하지 않습니다.
```
