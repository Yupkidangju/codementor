# CodeMentor 제16차 재감사 — 스킬·AI 다듬기·수식 출력·계약 문서

## 범위와 증거 기준

- 요청: 제15차 수정 완료 후 기존 지적의 시정 여부와 주변의 추가 문제를 재감사한다.
- 대상: `D:\go\codementor`, `0.8.1`, Git HEAD `56723aef59dc092cdb9e6977015c2f3ea28f910a`에 적용된 미커밋 수정분.
- 최신 검토 사본: `/workspace/scratch/a00d512de5e1/codementor_snapshot16`.
- 기준 캡처: **2026-12-02 13:41:38 KST**, 41개 변경 파일의 SHA-256는 루트 감사자가 원격 manifest와 대조했다. 기준 파일은 `/workspace/scratch/a00d512de5e1/reaudit16/DELTA_MANIFEST.json`이다.
- 담당: `/root/reaudit16_ai_exports`. 제품 원본 코드·테스트·설정은 수정하지 않았다. 신규 작성은 scratch의 합성 프로브와 이 보고서뿐이다.
- 기존 보고서: `deliverables/audit_report_15.md`, `audit_ai_exports.md`. 시정 주장: `reaudit16/remediation_15.md`.
- 이번 직접 실행: 최신 원본 TS 수식 함수, 최신 Svelte 원본 함수와 App의 실제 콜백을 Node `v24.22.3`에서 합성 입력으로 실행했다. Windows 제품 함수는 루트가 격리 candidate에서 일괄 실행했고, **13:56:43 KST 종료, `go test exit 0`**인 targeted 원시 로그를 회수한 뒤 이 하위 감사자가 직접 읽었다. 시정 문서의 Word COM/Edge 검사는 코더가 보고한 증거이며 이번 감사의 독립 GUI 관측과 구분한다.
- 회수 증거: `/workspace/scratch/a00d512de5e1/reaudit16/results/targeted-probes.log`, `go-tests.jsonl`, `go-test-summary.json`. 원격 원본 바이트는 `reaudit16/windows_raw/`, SHA-256 검증 기록은 `reaudit16/windows_partial_manifest.json`에 보관한다. 루트가 원본 바이트와 manifest를 대조해 회수했다.
- 공통 baseline: 루트 실행의 Go vet와 race는 각각 exit 0이다. 회수 summary에는 **15개 패키지, 최상위 테스트 163개 / 하위 포함 239개 통과, fail 0, skip 0**이 기록되어 있다. 단, OS 심볼릭 링크를 실제 생성하는 한 분기는 Windows 권한 부족으로 실행하지 못했다는 로그가 있어 skip 집계 0을 모든 OS 분기 실행으로 해석하지 않는다.

## 판정 요약

| ID | 기존/신규 | 현재 판정 | 핵심 근거 |
| --- | --- | --- | --- |
| `A15-DBG-001` | 기존 Critical | **Verified / Closed** | 원래 Windows 반례에서 리소스 2 → 2, 두 파일 바이트 유지. 부분 수정·선택 삭제·실패 보존·명시 전체 교체도 통과했다. |
| `FIN-F012 — Re-audit #1` | 기존 Major | **Verified / Closed** | 평문 네 표현이 구별되고, Windows DOCX 네 입력 모두 plain x와 다른 XML을 생성한다. 분수·근호 대조군도 통과했다. |
| `A15-IMP-002` | 기존 Minor | **Needs Fix — 부분 시정** | 서비스·메서드·이벤트 필드는 시정됐지만 `spec.md`의 Node 20+와 실제 의존성보다 넓은 엔진 범위가 남는다. |
| `A16-IMP-001` | 신규 Major | **Needs Fix — 재현 확정** | App의 콜백이 3번째 인수를 버려 새 기존 리소스 목록과 삭제 토글이 실제 설정 편집 경로에서 항상 숨겨진다. |

원래의 조용한 파일 소실과 새 리소스 삭제 UI 연결 누락은 구분한다. 전자는 서버 저장 동작의 데이터 무결성 문제이고, 후자는 수정 과정에서 추가한 UI 기능의 연결 누락이다. 서버 프로브가 통과해 원래 Critical 반례를 종료하며, UI 연결 누락을 별도 Major 항목으로 시정한다.

## A16-IMP-001 — 기존 스킬 리소스 목록·삭제 UI가 App 연결에서 누락됨

- **Pass:** Debug / Implementation Compliance.
- **Severity:** Major. 완료된 것으로 문서화한 리소스 선택 삭제 동작 전체가 일반 사용자 진입 경로에서 접근되지 않는다. 파일이 다시 삭제되는 Critical 회귀로 분류하지 않는다.
- **Status:** Needs Fix.
- **문서 계약:** `designs.md:180`은 기존 스킬 편집의 리소스 목록·명시 삭제 토글을 설명하고, `CHANGELOG.md:9–10`도 이를 수정 완료 기능으로 기록한다. 서버 보존·삭제 계약은 `spec.md:439`, draft 필드는 `spec.md:770–771`에 있다.

### 실제 호출 경로

| 단계 | 최신 파일:라인 | 관측 |
| --- | --- | --- |
| 기존 스킬 편집 | `frontend/src/components/SettingsDrawer.svelte:776–799` | `GetSkillDetail`을 읽고 `onOpenSkillAuthor(draft, true, det.resources ?? [])`로 메타 목록을 세 번째 인수로 보낸다. |
| App에서 SettingsDrawer에 전달한 콜백 | `frontend/src/App.svelte:2148` | `(draft, editingExisting) => openSkillAuthor(draft, editingExisting)`라서 세 번째 인수가 폐기된다. |
| App 상태 저장 | `frontend/src/App.svelte:1357–1365` | `existingResources = []` 기본값이 사용되고 `skillAuthorExistingResources`에 빈 배열을 저장한다. |
| 모달 전달 | `frontend/src/App.svelte:2177–2181` | 이 빈 배열을 모달의 `existingResources` prop으로 전달한다. |
| 리소스 UI 조건 | `frontend/src/components/SkillAuthorModal.svelte:530–550` | `editingExisting && existingResources.length > 0`이어야 목록과 `[삭제 예정]` / `[유지 복구]`가 렌더된다. 실제 경로에서는 false다. |

### 독립 재현

`reaudit16_skill_ui_probe.mjs`는 제품 사본을 수정하지 않고 다음을 추출해 실행한다.

1. 실제 `SettingsDrawer.editSkill` 함수.
2. 실제 `App.openSkillAuthor` 함수.
3. 실제 `onOpenSkillAuthor` prop의 람다.
4. 모달에 있는 실제 목록 렌더 조건.

합성 bridge는 참조 파일 1개와 자산 파일 1개가 있는 상세 정보를 반환한다. 결과는 다음과 같다.

| 관측값 | 현재 실제 콜백 | 직접 전달 대조군 |
| --- | ---: | ---: |
| 상세 조회 리소스 | 2 | 2 |
| SettingsDrawer가 전달한 리소스 | 2 | 2 |
| App 상태에 도착한 리소스 | **0** | **2** |
| 편집 모달 열림 | true | true |
| 기존 리소스 섹션 표시 조건 | **false** | **true** |
| 사용자 오류 메시지 | 빈 문자열 | 빈 문자열 |

직접 전달 대조군은 harness에서 콜백만 `openSkillAuthor`로 바꾼 것이다. 제품 파일 패치를 적용한 실행이라고 주장하지 않는다. 검증은 예상 계약을 기준으로 실패하며(`exit 1`, `contractPass:false`), 잘못된 결과를 테스트의 기대 정답으로 삼지 않았다.

- 재현 코드: `/workspace/scratch/a00d512de5e1/reaudit16_skill_ui_probe.mjs`
- 결과: `/workspace/scratch/a00d512de5e1/reaudit16/skill_ui_resource_results.json`

### 영향과 수정 제안

기존 파일은 서버의 새 보존 동작 덕분에 유지되지만, 사용자는 목록을 볼 수 없고 선택 파일을 삭제 예정으로 표시할 수 없다. 모달을 열 때 오류도 나타나지 않는다. Go 저장소의 `DeleteResources` 테스트가 통과해도 이 UI 단절은 검출되지 않는다.

`App.svelte:2148`에서 세 번째 인수를 그대로 전달하거나 `onOpenSkillAuthor={openSkillAuthor}`로 연결한다. 종료 확인은 설정에서 리소스가 있는 기존 스킬을 편집하는 경로 하나면 충분하다. 두 항목이 표시되고, 하나만 삭제 예정으로 지정해 저장했을 때 해당 경로만 `deleteResources`로 전달되며 다른 파일이 유지되어야 한다. 창 크기 전체·다른 설정 기능까지 테스트 범위를 확대할 필요는 없다.

## A15-DBG-001 — 기존 스킬 자료 소실 시정 대조

### 확인한 수정

- `internal/skills/types.go:62–63`: `DeleteResources`와 `ReplaceAllResources`가 추가됐고 생성 TS 바인딩도 같은 필드를 노출한다.
- `internal/skills/parser.go:130–176`: 삭제 대상을 `references/`, `assets/`, `scripts/` 내부로 정규화하며 같은 경로의 수정·삭제 충돌을 거부한다.
- `internal/skills/store.go:517–600`: 기존 리소스를 `os.Root` 경계, 파일/디렉터리 정체성 검사, 리파스·심볼릭 링크 거부, 파일 수·깊이·바이트 상한 안에서 수집한다.
- `internal/skills/store.go:668–697`: 일반 덮어쓰기에서 지정되지 않은 파일을 보존하고, 기존 파일과 새 경로의 대소문자 무시 파일/디렉터리 충돌을 stage 전 거부한다.
- `internal/skills/store.go:700–751`: 새 전체 내용을 stage에 쓴 뒤 교체하므로 보존 수집/쓰기 실패를 성공 저장으로 처리하지 않는다.
- `internal/skills/store.go:1072`: 폴더 재가져오기는 의도한 전체 교체 계약을 사용한다.
- `internal/skills/author.go:102–118`: AI 다듬기가 반환하지 않은 메모리 리소스를 합치고, 명시 삭제 목록과 전체 교체 플래그를 유지한다.
- UI는 기존 편집에서 계속 `resources:null`을 보내지만, 이제 서버에서 이를 미지정 리소스 유지로 해석한다. 새 목록의 App 전달 누락은 위 신규 항목으로 분리했다.

### 원래 반례와 이번 Windows 실행

기존 `/workspace/scratch/a00d512de5e1/audit_skill_resources_test.go`의 `TestAudit15ExistingSkillEditPreservesResources`를 그대로 재사용했다. 일반 저장 결과가 `resourceCount before=2 after=2`였고, 두 파일 모두 `exists=true`, `content_preserved=true`였다. 제15차의 성공 반환 뒤 2 → 0 삭제 반례가 이번에는 재현되지 않았다.

새 `/workspace/scratch/a00d512de5e1/reaudit16_skill_contract_test.go`의 `TestAudit16SkillResourceMutationContract`는 바뀐 계약에 필요한 범위만 한 합성 fixture에서 확인했고 다음 단계가 모두 통과했다.

- 참조 1개 부분 교체가 빠진 자산·읽기 전용 script를 유지한다.
- 동일 경로 수정·삭제를 함께 보내면 실패하고 기존 파일이 유지된다.
- 명시적 script 삭제와 참조 삭제는 선택한 파일만 제거한다.
- `ReplaceAllResources:true`일 때만 빠진 기존 파일이 제거되고 새 리소스만 남는다.

**판정: Verified / Closed.** 최신 Windows 제품 함수를 통해 원래 반례와 새 변경 계약을 통과했다. 종료 시각은 13:56:43 KST이며 targeted `go test`는 exit 0이다. 회수한 `targeted-probes.log`의 실제 2 → 2, 두 파일 바이트 보존 및 다섯 계약 단계 PASS를 이 하위 감사자가 직접 확인했다.

코더가 추가한 `TestSaveDraftPreservesExistingResourcesAndSupportsExplicitDelete`는 AI 다듬기 보존, 기존 파일과 새 디렉터리 충돌, 폴더 재가져오기도 검증한다. 회수한 `go-tests.jsonl`에 **13:58:09 KST, PASS, 0.18s**가 기록되어 있으며 전체 race baseline도 완료됐다.

## FIN-F012 — Re-audit #1 수식 의미 보존

### 최신 평문 직접 실행

수정되지 않은 `frontend/src/lib/mathFormat.ts`를 Node `v24.22.3`에서 import해 실행했다.

| 입력 | 최신 결과 |
| --- | --- |
| `x` | `x` |
| `\hat{x}` | `hat(x)` |
| `\bar{x}` | `bar(x)` |
| `\overline{x}` | `overline(x)` |
| `\vec{x}` | `vec(x)` |
| `\frac{r}{s}` | `r/s` |
| `\sqrt{n^2+z^2}` | `√(n²+z²)` |
| `\underline{x+y}` | `underline(x+y)` |
| `\hat{\bar{x}}` | `hat(bar(x))` |
| `\vec{x}_i` | `vec(x)ᵢ` |
| `\unknown{x}` | `\unknown(x)` |

원래 네 가지 의미 소실 반례와 분수·근호 대조군을 재사용했고, 이번에 추가된 인접 표기와 알 수 없는 명령 fallback만 작게 확인했다.

- 코드: `/workspace/scratch/a00d512de5e1/reaudit16_math_probe.mjs`
- 결과: `/workspace/scratch/a00d512de5e1/reaudit16/math_plaintext_results.json`

### DOCX·재입력 정적 근거와 실행 경계

- `internal/export/docx_math.go:309–330`: hat/bar/vec 및 지원 accent를 `m:acc`와 해당 `m:chr`로 생성한다.
- `internal/export/docx_math.go:332–345`: overline/underline은 위/아래 위치가 구별되는 `m:bar`를 만든다.
- `internal/export/docx_math.go:381–385`: 미지원 명령도 역슬래시·명령명을 fallback에 유지한다.
- `internal/llm/multimodal/office_extract.go:638–754`: DOCX 재입력이 accent/bar를 `hat(...)`, `bar(...)`, `vec(...)`, `overline(...)` 등으로 구별한다. 분수·근호·아래/위첨자·구분자 안에서도 이 노드들의 재귀 파싱이 연결되어 있다.
- 현재 제품 테스트 `TestBuildDOCXMathPreservesAccentsBarsAndUnknownCommands`는 실제 BuildDOCX XML과 `ExtractDocx` 왕복을 검사하며, `TestExtractDocxPreservesOMMLAccentsAndBars`는 별도 XML 입력으로 검증한다.

원래 `/workspace/scratch/a00d512de5e1/audit_math_docx_test.go`를 수정 없이 Windows candidate에서 재사용했다. `\hat{x}`, `\bar{x}`, `\overline{x}`, `\vec{x}` 네 입력 모두 `equal_to_plain_x=false`였고, hat/bar/vec는 `m:acc`, overline은 `m:bar`를 생성했다. 분수의 `m:f`와 근호의 `m:rad` 대조군도 통과했다. targeted 종료는 13:56:43 KST, exit 0이며 이 하위 감사자가 회수 로그의 네 XML 결과와 PASS를 직접 확인했다.

제품의 두 회귀 테스트도 이번 race 로그에서 통과했다. `TestBuildDOCXMathPreservesAccentsBarsAndUnknownCommands`의 실제 생성·재입력 왕복은 **13:57:02 KST PASS**, `TestExtractDocxPreservesOMMLAccentsAndBars`의 별도 XML 입력 검증은 **13:57:41 KST PASS**로 확인했다.

**판정: Verified / Closed.** 원래 평문·DOCX 의미 소실 반례가 해소됐고 정상 대조군도 유지된다. 이 판정은 해당 반례의 종료이며 모든 TeX 문법을 완전히 지원한다는 뜻은 아니다. 이번 XML·함수 실행을 Microsoft Word 실제 화면 검증이라고 보고하지 않는다. 코더의 Word COM 성공 기록은 보조 증거로 구분한다.

## A15-IMP-002 — 문서·개발 환경 계약

### 시정 확인

| 항목 | 최신 근거 | 판정 |
| --- | --- | --- |
| 서비스/메서드/이벤트 요약 | `spec.md:106`, `:832` — 10/85/17 | 기존 실제 등록·상세 계약과 일치하도록 갱신 |
| Git 메서드 두 개 누락 | `IMPLEMENTATION_SUMMARY.md:63` — `ListLegacyRemoteHistories`, `AdoptLegacyRemoteHistory` | 시정 |
| ChatDoneEvent 선택 status | `spec.md:935` | 시정 |
| BrowserStatusEvent 선택 captureEpoch | `spec.md:942` | 시정 |

### 남은 Node 조건 불일치

| 파일:라인 | 현재 안내/요구 |
| --- | --- |
| `spec.md:87` | **Node.js 20+** |
| `README.md:69` | 22.22.2+, 빌드·CI 권장 24+ |
| `BUILD_GUIDE.md:15,192` | 22.22.2+, 권장 24+ / `>=22.22.2` |
| `build.ps1:70` | 22.22.2+, 24+ 권장 |
| `frontend/package.json:6` | `>=22.22.2` |
| `frontend/package-lock.json:1829` — jsdom 31.0.1 | **`^22.22.2 || ^24.15.0 || >=26.0.0`** |
| `frontend/package-lock.json:2882` — w3c-xmlserializer | 같은 범위 |

`>=22.22.2`와 `24+`는 23.x, 24.0–24.14.x, 25.x도 포함하는 반면 잠긴 jsdom 호환 범위는 이들을 포함하지 않는다. 모든 제외 버전에서 반드시 빌드가 실패한다는 실제 실행 주장은 아니다. 문서·프로젝트 엔진이 의존성의 선언된 지원 범위보다 넓고, spec에는 더 오래된 하한이 남았다는 계약 불일치다.

권장 수정은 검증한 Node 24.x의 정확한 하한(24.15.0 이상)을 문서와 CI 기준으로 삼거나 의존성과 동일한 호환 범위를 명시하는 것이다. `spec.md`, README, BUILD_GUIDE, build.ps1 안내, package 엔진과 lock 루트 메타데이터를 함께 맞춘다. 이 잔여는 **기존 Minor `A15-IMP-002` 안에서** 관리하며 새 결함 수로 중복 발행하지 않는다.

## 추가 검토 및 한계

이번 수정에 가까운 범위에서 AI 다듬기의 리소스 합치기, 명시 삭제 정규화/충돌, 안전한 stage 보존, ImportFromPath의 전체 교체, 생성 바인딩 필드, DOCX accent 입력·출력의 연결을 읽었다. 그 범위에서 위 App 인수 누락 외의 새로운 데이터 소실·무단 쓰기·원격 코드 실행을 확정하지 않았다. 전체 AI 제공자·내보내기 기능에 무결함 판정을 한 것은 아니다.

실사용 API 키, 실제 외부 제공자 호출, 사용자 개인 스킬/세션, 실계정 업로드는 사용하지 않았다. 이 하위 검토는 별도 브라우저/RDC 세션을 열지 않았으며 루트의 실행 증거와 구분해 집계한다.

### 감사 증거 패키징 주의

시정 기록이 지적한 `docs/audit/evidence/audit_15/probes/`의 서로 다른 package `.go` 파일 혼재는 이전 감사 산출물의 포장 문제다. 제품 코더의 기능 회귀로 집계하지 않는다. 제16차 Go 프로브는 원본 패키지에 그대로 넣지 않고 overlay 또는 격리 candidate에서만 실행하며, 보관할 때는 `.go.txt`나 ZIP 안에 두어 `go vet ./...`의 패키지 검색 대상이 되지 않도록 한다.
