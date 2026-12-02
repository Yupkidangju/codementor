# CodeMentor AI 계약·내보내기·Hand-off·스킬 독립 감사

## 판정 및 대상

**HOLD.** 원본 코드·설정을 수정하지 않은 독립 감사다. 기존 스킬의 일반 편집·저장에서 참조 파일이 소실되는 정상 UI 경로를 확인했고, 수식 변환에서는 서로 다른 수학 표현이 동일한 `x`로 축약되는 실행 결과를 확인했다. 통합 감사에서 아래 로컬 식별자를 최종 추적 번호에 매핑하면 된다.

- 요청 대상: `D:\go\codementor`, Windows PC `DESKTOP-2A7G28I`.
- 소스 기준: `56723aef59dc092cdb9e6977015c2f3ea28f910a`, 루트 감사자가 시작 시 clean 상태 확인.
- 검토 사본: `/workspace/scratch/a00d512de5e1/codementor_snapshot`. 루트 감사자가 원격 SHA-256와 개별 파일 일치를 확인한 스냅샷이다.
- 검토일: 2026-12-02 KST.
- 역할: `/root/audit_ai_exports`, 구현 작업에 참여하지 않은 읽기 감사.
- 런타임 증거 경계: 이 하위 감사자가 수정되지 않은 `mathFormat.ts`를 Node 24.22.3에서 직접 호출했다. 루트 감사자는 Windows 격리 candidate에서 전달받은 Go 프로브를 실제 제품 함수로 실행했고, 이 하위 감사자가 `/workspace/scratch/a00d512de5e1/evidence/targeted-probes.log`를 직접 읽어 두 결함의 관측값을 확인했다. 이전 감사·시정 보고서의 실행 결과는 과거 기록이며 이번 실행으로 기재하지 않았다.

## AIE-F001 — 기존 스킬을 편집해 저장하면 참조·자산 파일이 삭제됨

- **Pass:** Debug / Engineering Quality.
- **Severity:** **Critical — 정상 UI 동작으로 앱 관리 자료가 조용히 소실됨.**
- **Status:** Needs Fix. UI 호출 경로와 실제 Windows 제품 저장소 함수의 디스크 소실을 각각 재현하여 확인했다.
- **연관:** 이전 `FIN-F003`의 스테이징 교체 시정이 상위 UI의 부분 갱신 요청과 결합되며 생긴 회귀다. 기존 실패 시 원자성 재현을 부정하는 것이 아니라 정상 편집 요청에 대한 새 반례다.

### 재현

1. 앱에 `SKILL.md`, `references/rules.md`, `assets/template.txt`가 있는 합성 스킬을 등록한다.
2. `Settings > 스킬`에서 해당 기존 스킬을 **편집**한다.
3. 설명만 한 글자 바꾸거나 아무 것도 바꾸지 않고 **저장**한다. AI 호출은 필요하지 않다.
4. 스킬 본문은 남지만 `references/`와 `assets/` 아래 파일이 사라진다. 저장은 성공 경로로 끝난다.

원래 사용자의 자료로 이 절차를 실행해서는 안 된다. 감사 프로브는 `t.TempDir()`에 생성한 합성 스킬만 사용한다.

### 원인과 코드 근거

| 단계 | 파일:라인 | 확인한 동작 |
| --- | --- | --- |
| 기존 스킬 편집 입력 | `frontend/src/components/SettingsDrawer.svelte:703-725` | `GetSkillDetail` 결과를 모달 초안으로 만들면서 `resources: null`을 하드코딩한다(`719`). 리소스 메타데이터나 바이트를 전달하지 않는다. |
| 모달 상태 | `frontend/src/components/SkillAuthorModal.svelte:225-233` | 없는 리소스를 `resourcesMap = {}`로 초기화한다. |
| 저장 요청 | `frontend/src/components/SkillAuthorModal.svelte:237-258` | 폼·원문 모드 모두 비어 있는 map을 `resources: null`로 보낸다(`243`, `256`). |
| 덮어쓰기 선택 | `frontend/src/components/SkillAuthorModal.svelte:325-339` | 같은 원래 스킬명이면 `overwrite=true`로 `SaveSkillDraft`를 호출한다. 리소스 삭제 확인이나 리소스 보존 처리는 없다. |
| 전체 교체 | `internal/skills/store.go:587-620` | 스테이징에 새 `SKILL.md`와 **전달된** 리소스만 쓴다. 기존 폴더를 backup으로 옮기고 stage를 live로 교체한 후 backup을 삭제한다. 전달 리소스가 nil이면 리소스 없는 스킬로 완전히 교체된다. |

`spec.md:434-437`은 원문/폼 무손실 편집과 스테이징 저장을 설명한다. 그러나 현재 호출 계약은 **리소스 미변경**과 **모든 리소스 삭제**를 구별하지 않는다. 기존 테스트 `TestSkillStoreOExclTraversalReparseScriptsAndBudgets`는 동일한 `draft.Resources`를 유지한 채 덮어써서 이 UI 경로를 통과하지 않는다. `TestSaveDraftAtomicOverwritePreservesPriorLiveSkillOnResourceCollision`도 충돌 실패에 대한 테스트이며 일반 편집 시 누락을 다루지 않는다.

### 독립 교차 증거

- 프론트엔드 감사자 `/root/audit_frontend`가 실제 소스에서 추출한 함수 `editSkill → applyDraftToState → handleSave`를 합성 bridge로 실행했다. 리소스가 있는 상세 조회 결과에서 설명만 바꿔 저장해도 최종 서비스 인수는 `resources:null`, `overwrite:true`였다.
- 증거: `/workspace/scratch/a00d512de5e1/frontend_probe_results.json`, `FE-PROBE-05`.
- Go 제품 경로 프로브: `/workspace/scratch/a00d512de5e1/audit_skill_resources_test.go`, `TestAudit15ExistingSkillEditPreservesResources`.
- 이 프로브는 실제 `Store.SaveDraft`, `Store.GetDetail`을 호출하고, 임시 합성 파일 2개의 바이트 보존을 검사한다. 현재 코드에서 삭제를 검출하면 실패하는 테스트다. 녹색 결과를 만들기 위해 관찰된 잘못된 동작을 정답으로 지정하지 않았다.
- **이번 Windows 실제 실행:** `unchanged edit/save returned success: resourceCount before=2 after=0`. 두 리소스 모두 `exists=false`, `content_preserved=false`이며 Windows가 `The system cannot find the path specified`를 반환했다. 저장 함수는 성공했고 프로브만 기대한 데이터 보존 조건 위반으로 실패했다. 루트 디렉터리에는 live 스킬 폴더만 남아 backup도 보존되지 않았다.
- 실행 로그: `/workspace/scratch/a00d512de5e1/evidence/targeted-probes.log`. 이는 합성 bridge를 통한 UI 인수 검증과 별도로, 실제 제품 Go 함수가 실제 임시 디스크 파일을 삭제한 관측이다. 사용자의 기존 스킬 파일은 사용하지 않았다.

### 영향

참고 자료를 읽으라는 `SKILL.md` 본문은 남고 실제 파일은 없어지므로 이후 `read_skill_resource`가 실패한다. 앱에서 생성한 유일한 리소스라면 backup도 제거되어 일반 UI만으로 되돌릴 수 없다. 사용자 원본 프로젝트 파일은 이 경로에서 건드리지 않지만, 앱이 보관하는 사용자 스킬 자료는 소실된다.

### 수정 제안

1. 스킬 수정 요청에서 **기존 리소스 유지**, **리소스 추가·교체**, **명시적 삭제**를 구별한다. `nil`을 전체 삭제로 해석하지 않는다.
2. 기존 편집은 서버가 검증된 기존 리소스를 stage에 보존한 뒤 지정한 변경만 적용하는 방식이 적절하다. 단순히 프론트엔드에 모든 리소스를 읽어 보내게 하면 요청 크기·변경 충돌·리소스 읽기 권한도 함께 다뤄야 한다.
3. 전체 교체가 제품 기능으로 필요하다면 저장 전 제거될 리소스 목록을 명시하고, 명시적 전체 교체 요청에만 적용한다.
4. `RefineDraft`도 점검한다. `internal/skills/author.go:93-99`는 현재 `RawMarkdown`만 모델에 전달하고 `current.Resources` 내용은 누락한다. `SkillAuthorModal.svelte:299-300`은 결과를 전면 대입하므로 AI 다듬기에서도 리소스 유지·삭제 의미를 일관되게 해야 한다. 이 추가 경로는 본 지적의 수정 범위에 포함하되 별도 확정 개수로 집계하지 않았다.

### 종료 조건

일반 폼 편집, 원문 편집, 설명만 변경, 무변경 저장에서 참조·자산 파일의 개수와 SHA-256가 그대로여야 한다. 리소스 하나의 명시적 교체는 다른 리소스를 보존해야 하며, 명시적 삭제만 해당 파일을 제거해야 한다. 실패 시 기존 live 버전을 보존하는 `FIN-F003`의 원자성 테스트도 유지한다. 실제 사용자 자료의 복사본이 아니라 합성 자료로 검사하면 충분하다.

## AIE-F002 — 평균·벡터·추정치 수식을 DOCX·텍스트로 내보내면 구별 기호가 사라짐

- **Pass:** Implementation Compliance.
- **Severity:** **Major**.
- **Status:** Needs Fix.
- **연관:** 이전 `FIN-F012` 시정의 새 수식 반례. 분수·지수·근호 대조군이 정상이라는 사실과 동시에 성립한다.

### 확인 결과

수정되지 않은 스냅샷의 `formatTexForPlainText`를 Node 24.22.3에서 직접 호출했다.

| 입력 TeX | 실제 평문 변환 |
| --- | --- |
| `x` | `x` |
| `\hat{x}` | `x` |
| `\bar{x}` | `x` |
| `\overline{x}` | `x` |
| `\vec{x}` | `x` |
| 대조 `\frac{r}{s}` | `r/s` |
| 대조 `\sqrt{n^2+z^2}` | `√(n²+z²)` |

평균 `\bar{x}`, 추정치 `\hat{x}`, 벡터 `\vec{x}`는 서로 다른 의미인데 결과가 같아진다. 스타일 취향이 아니라 의미 보존 결함이다.

### 코드 및 계약 근거

- `frontend/src/lib/mathFormat.ts:305-309`: `hat`, `widehat`, `bar`, `overline`, `vec` 명령을 인식한 뒤 피연산자만 재귀 변환한다.
- `internal/export/docx_math.go:309-313`: 동일 다섯 명령을 인식한 뒤 `<m:acc>` 등의 기호 구조 없이 피연산자만 반환한다.
- `internal/export/docx_writer.go:388-394`: `MathTex`가 있으면 `latexToOMML` 결과를 쓰고 반환한다. 원문이나 의미를 복구할 fallback이 없다.
- `frontend/src/lib/clipboard.ts:728,811`: 평문 복사 경로가 위 평문 변환기를 소비한다.
- `frontend/src/lib/exportCapture.ts:174,614`: DOCX 블록과 2D 폴백용 readable text를 같은 변환기로 생성한다.
- `spec.md:1337`: KaTeX 수식을 DOCX native OMML 및 2D·텍스트 복사 Unicode 수식으로 **연산자 손실 없이** 변환한다고 명시한다.

실행 증거:

- `/workspace/scratch/a00d512de5e1/audit_math_plaintext_results.json`
- `/workspace/scratch/a00d512de5e1/audit_math_probe.mjs`
- Windows Go 확인용 `/workspace/scratch/a00d512de5e1/audit_math_docx_test.go`, `TestAudit15MathAccentPreservation`. 실제 `BuildDOCX`로 생성한 `word/document.xml`이 plain `x`와 동일한지 비교한다. 분수와 근호는 정상 대조군이다.
- **이번 Windows 실제 실행:** `\hat{x}`, `\bar{x}`, `\overline{x}`, `\vec{x}` 네 입력 모두 `equal_to_plain_x=true`였다. 생성된 수식은 모두 `<m:oMath><m:r><m:t xml:space="preserve">x</m:t></m:r></m:oMath>`였다. 분수의 `<m:f>`와 근호의 `<m:rad>` 대조군은 통과했다. `/workspace/scratch/a00d512de5e1/evidence/targeted-probes.log`를 이 하위 감사자가 직접 확인했다.

### 수정 제안과 종료 조건

지원하는 수식은 OMML의 해당 구조로 보존하고, 지원하지 않는 명령은 원문 TeX 또는 렌더된 수식 이미지로 남긴다. Unicode 평문은 결합 기호 또는 `hat(x)`, `bar(x)`, `vec(x)`처럼 의미가 명확한 표기를 사용할 수 있다. 어떤 형식에서도 알 수 없는 의미 기호를 조용히 지우지 않는다.

재검증은 위 다섯 수식과 분수·근호 정상 대조군이면 충분하다. DOCX에서 각 수식이 plain `x`와 다른 구조·가시 표현을 가져야 하며, 텍스트 복사와 강제 2D 폴백에서도 구별돼야 한다. PDF·정상 MathML 이미지 경로를 이미 정상이라고 단정하지 않았으며, 본 발견은 명시한 변환기와 소비 경로에 한정한다.

## 기존 시정 내용 대조

아래는 **현 소스에 시정 로직과 대응 테스트가 존재함을 확인한 결과**다. 이번 루트 감사자는 원본의 Go vet 및 race 테스트가 15개 패키지, 최상위 158개(서브테스트 포함 229개), skip 0·fail 0으로 통과했다고 보고했다. 이 통과는 아래 기존 테스트 범위의 증거다. 별도로 추가한 두 프로브는 실제 결함을 검출해 실패했으며, 기존 테스트 전체 통과를 모든 FIN의 실사용 종료 또는 전체 앱 PASS로 해석하지 않았다.

| 기존 항목 | 이번 소스 검토 결과 |
| --- | --- |
| `FIN-F004` 종료 사유 | `classifyFinishOutcome`가 한도·차단을 `truncated`/`blocked`로 나누고, `FinishReason` 영속화 및 불완전 Hand-off 안내를 연결한다. |
| `FIN-F005` SSE | 세 제공자 파서가 공통 `readSSEEvents`를 사용한다. 여러 `data:` 행 조립, BOM 제거, malformed JSON 오류 전파가 구현되어 있다. |
| `FIN-F006` Anthropic 목록 | 객체·bool·null을 받는 `capabilityFlag`, 항목별 `RawMessage` 격리 디코딩이 구현되어 있다. |
| `FIN-F007` thinking 서명 | `AssistantBlocks`의 thinking/redacted/text/tool 순서를 advisor가 다음 요청으로 넘기고 Anthropic payload가 서명을 보존한다. |
| `FIN-F008` 출력 상한 | `ResolveAnthropicThinkingBudget`가 사용자/모델 유효 상한 내에서 예산을 계산하고 작은 한도를 사전 거부한다. |
| `FIN-F009` OpenAI 한도 필드 | 모델/엔드포인트별 필드 선택과 400 시 반대 한도 필드로 1회 전환이 구현되어 있다. |
| `FIN-F010` XLSX | 미계산 수식을 좌표·수식 텍스트와 함께 남기고 캐시가 있으면 캐시 값을 사용한다. |
| `FIN-F011` 중첩 시각물 | 목록·인용 블록에서 복합 자식을 분리 수집하는 경로가 추가되어 있다. |
| `FIN-F012` 수식 | 분수·근호·첨자의 구현은 있으나 AIE-F002 때문에 일반적인 의미 보존 종료 주장은 유지할 수 없다. |
| `FIN-F002` Hand-off 실패 롤백 | 레지스트리 저장 실패 시 Update 원복, Delete 임시 이동 후 원복 경로가 구현되어 있다. |
| `FIN-F003` 스킬 교체 | 중간 저장 실패에 대한 stage/backup 구현은 있으나 AIE-F001 때문에 일반 편집 완료성을 보장하지 못한다. |
| `FIN-F014` PDF 텍스트 | 폭 배열·텍스트 행렬 기반 경계 추적과 관련 회귀가 추가되어 있다. |
| `FIN-F017` 제목 중복 | 첫 본문 헤딩과 파생 제목을 비교해 헤더를 생략하는 경로가 구현되어 있다. |
| `FIN-F018` 인계 슬러그 | 날짜별 `SuggestUniqueSlug`가 실제 파일·등록 상태와 비교해 차순위 이름을 제안한다. |
| 14차 PDF 활성 작업 | 활성 map과 OS 파일 잠금으로 실행 중인 PDF 작업을 정리에서 제외한다. |

## 확인한 보안 경계와 제한

`ExportService`의 저장 API는 advisor 도구로 등록되지 않는다. Hand-off 도구 쓰기는 현재 신뢰된 사용자 턴의 승인에 의해 등록·실행되고, 기존 프로젝트 소스 수정용 도구는 없다. 검색 URL의 HTTPS·공인 IP·리다이렉트 검사, 크로스 오리진 인증 헤더 제거, 파일 API 업로드 참조의 상태·해시 확인, 스킬의 `references/`·`assets/` 한정 읽기와 스크립트 미실행 경로를 읽었다. 이 읽기 검토에서 새로운 원격 코드 실행·인증 우회·비밀 노출은 확정하지 않았다. 광범위한 보안 PASS를 뜻하지 않는다.

상용 제공자의 실제 API, 외부 검색 계정, 실제 파일 업로드, 사용자의 키·설정·개인 스킬 내용은 사용하지 않았다. 외부 API의 현시점 지원 모델 전부를 테스트하지 않았고, 사용자 요청 범위 밖인 코딩·배포·메시지 전송도 수행하지 않았다. 단일 인스턴스 가정과 여러 앱의 레지스트리 동시 접근은 메인/백엔드 감사자에게 미확정 후보로 전달했으며 본 지적 수에는 포함하지 않았다.

## 추가 정적 대조 — 서비스·이벤트 문서 계약

루트 감사자의 추가 요청으로 `spec.md` §11.3/§11.4와 `IMPLEMENTATION_SUMMARY.md` §3.1/§3.2를 서비스 등록·Go exported 메서드·생성 TypeScript 바인딩·프론트엔드 bridge와 좁게 대조했다. 새 원격 실행이나 실계정 호출은 하지 않았다.

| 확인 범위 | 관측 |
| --- | --- |
| 서비스 등록 | `main.go:29-39`에 10개 서비스가 등록되어 있다. |
| 서비스별 메서드 명칭 | Go exported 85개와 spec §11.3의 85개, 생성 TS 서비스 함수 85개가 서비스별로 일치했다. 누락·초과 0개다. 구성은 Workspace 10, ConfigSecret 13, Chat 9, Handoff 8, Window 3, Search 6, Skill 10, Git 16, Export 4, Browser 6이다. |
| 이벤트 명칭 | `events.go`의 17개 `RegisterEvent`, spec §11.4, 구현 요약 §3.2, 생성 `bindings/events/index.ts`의 이름 집합이 일치했다. 각 이벤트의 실제 `emit` 지점도 존재한다. |
| 프론트엔드 연결 | `frontend/src/lib/bridge.ts:89-147`에서 17개 이벤트 모두 구독 가능하고 10개 서비스가 bridge에 노출된다. |

다음은 **문서 유지보수 사항**이며 이번 검사에서 별도의 기능 고장으로 집계하지 않았다.

1. `spec.md:106`은 여전히 9서비스·79메서드·15이벤트를 기술하고 `:132`의 디렉터리 설명도 9서비스라고 한다. §11.3/§11.4와 실제 구현의 현재 값은 10/85/17이다.
2. `IMPLEMENTATION_SUMMARY.md:63`의 Git 메서드 목록에 `ListLegacyRemoteHistories`와 `AdoptLegacyRemoteHistory`가 없다. 실제 구현은 `internal/app/git_service.go:505,591`, UI 호출은 `SettingsDrawer.svelte:798,1025` 및 `App.svelte:1023`에 존재한다. 같은 요약 문서 §2의 Git 16개 집계와 상세 구현 설명에는 반영되어 있어 기능 부재가 아니라 목록 누락이다.
3. `spec.md:929`의 `ChatDoneEvent` 표에 선택 필드 `status`, `:936`의 `BrowserStatusEvent` 표에 선택 필드 `captureEpoch`가 누락되어 있다. `internal/app/events.go:99,152`와 생성 TS 모델에는 두 필드가 있다. `captureEpoch`는 `browser_service.go:29`에서 전달하고 `browserUi.ts:126-128`에서 캡처 무효화 판단에 소비한다. 현재 UI의 `onChatDone`은 저장된 세션을 다시 읽으므로 `status` 표 누락을 UI 완료 상태 고장으로 해석하지 않았다.

이 결과는 등록·명칭·생성 바인딩·이벤트 연결의 정적 대응 확인이다. 85개 메서드의 모든 실행 의미·모든 인수 타입·모든 실패 조건을 추가로 완전 검증했다는 뜻은 아니다. 이미 확정한 스킬·수식 원인군 외에 이 좁은 대조에서 새로운 동작 미구현 또는 연결 단절은 확인하지 않았다.

## 검사 및 파일 무결성

읽은 주 범위는 `internal/llm/{providers,catalog,multimodal}`, `internal/advisor`, `internal/search`, `internal/export`, `internal/handoff`, `internal/skills`, 연결 `app` 서비스 및 관련 프론트엔드 변환·스킬 편집 코드다. 기준 문서는 `AGENTS.md`, `AI_AUDIT_DOC_STANDARD.md` 관련 절, `spec.md`, `README.md`, 14차 보고서/시정 및 멀티 감사 1회 보고서/시정을 사용했다.

새로 작성한 것은 scratch의 이 보고서·합성 프로브·결과 JSON뿐이다. Windows 원본 소스·테스트·설정·앱 자료는 수정하지 않았다. 스냅샷 복사본에도 구현 수정은 없다. 이 보고서와 전달할 증거 파일의 존재를 확인했다.
