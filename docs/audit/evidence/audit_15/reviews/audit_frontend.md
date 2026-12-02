# CodeMentor 전체 감사 · 프론트엔드 독립 검토

## 1. 판정과 범위

**이 하위 감사의 판정은 HOLD다.** UI의 주요 기능 연결은 존재하고, 이전 감사에서 보강한 불완전 답변 표시·브라우저 캡처 무효화·선택 영역 내보내기 연결도 현재 소스에서 확인했다. 그러나 느린 비동기 응답이 최신 사용자 선택을 덮어쓰는 경로, Hand-off 저장 중 새 초안이 사라지는 경로, IME 조합 Enter를 전송으로 처리하는 경로를 원본 함수 실행으로 재현했다. 기존 스킬 편집이 리소스 없는 전체 덮어쓰기 요청을 보내는 경로도 AI/내보내기 감사자와 교차 확인했다.

- 요청 대상: `D:\go\codementor`.
- 기준 HEAD: `56723aef59dc092cdb9e6977015c2f3ea28f910a`.
- 원격 읽기 장치: `DESKTOP-2A7G28I`.
- 독립 검토자: `/root/audit_frontend`.
- 소스 사본: `/workspace/scratch/a00d512de5e1/codementor_snapshot`; 메인 감사자가 원격 SHA-256과 대조한 263개 파일 스냅샷.
- 기준 문서: `AGENTS.md`, `AI_AUDIT_DOC_STANDARD.md` 관련 감사·심각도·보고 절, `spec.md`, `designs.md`, 이전 14차 보고·시정 기록 및 멀티 감사 1회 보고·시정 기록.
- 읽은 주요 구현: `App.svelte`, `HeaderBar`, `WorkspaceStrip`, `ChatControlTelemetryBar`, `SettingsDrawer`, `Composer`, `FilesDrawer`, `SessionsDrawer`, `HandoffDrawer`, `SkillAuthorModal`, `MessageFeed`, `MessageItem`, `SelectionToolbar`, `VisualZoomModal`, `tokens.css`, 브리지·렌더러·토큰 유틸리티.
- 변경: 원본 소스·테스트·설정·명세는 변경하지 않았다. 별도 scratch에 검증 스크립트, 보고서, UI 제안 패치를 만들었고, 원격 `.task/audit15-20261202/ui_harness`에 격리된 UI 미리보기 빌드 파일을 만들었다.
- 제외: 이 감사자는 실제 Windows 창·키보드·화면을 조작하지 않았다. OS DPI, 보조기기 접근성, 실제 IME 이벤트 순서, 네이티브 select 팝업 폭, 패키지 EXE와 수정 후보의 시각 검증은 메인 감사자의 별도 결과로 합쳐야 한다.

### 증거의 의미

`frontend_probes.mjs`는 보존된 소스에서 해당 함수 본문을 그대로 추출하고 TypeScript 타입만 제거해 실행한다. IPC의 완료 순서와 이벤트를 합성해 경합 조건을 결정적으로 만든다. 따라서 다음 결과는 **실제 제품 함수의 논리 재현**이며, 실제 창을 클릭한 관측이나 실제 외부 API 호출은 아니다. 사용자가 이 경로에 진입할 수 있는지는 해당 Svelte 버튼·핸들러·busy 상태 연결을 별도로 대조했다. 파일별 SHA-256과 결과는 `frontend_probe_results.json`에 있다.

## 2. 문서와 구현의 대응

| 항목 | 문서 기준 | 현재 소스의 확인 결과 | 한계 |
|---|---|---|---|
| 컴팩트 창 | `spec.md:45`의 기본 420×680, 최소 360×540에서 기능 동작 | 모델 제어·설정·파일·세션·인계 화면 모두 존재 | 폭 고정/축소 문제는 아래 UI 제안 및 메인 화면 검사 대상 |
| 턴별 모델·추론 | `designs.md:197` | `App.svelte:410–435,1712–1718`에서 모델 ID의 첫 콜론만 분리하고 다음 전송에 반영 | 제공자 목록 조회의 오래된 응답 문제는 F001-C |
| 열린 대화의 프롬프트·검색 전환 | `spec.md:386`, `designs.md:197` | `App.svelte:1386–1413`의 설정 호출과 다음 턴 선택 상태 연결 확인 | 실계정 검색 결과 품질/가용성은 별도 범위 |
| 불완전 답변 구분 | `spec.md:299–303`와 멀티 감사 FIN-F004 시정 | `MessageItem.svelte:233–238,258–265,675–703`에서 truncated/blocked/cancelled/error 배지·문구·미완료 인계 표시 | 제공자 종료 사유 보존은 백엔드 감사 결과와 결합 |
| 브라우저 캡처 무효화 | `spec.md:1327` | `App.svelte:178–202`의 epoch/sequence와 상태 변경 무효화, 상태 이벤트 연결 확인 | 실제 링 버퍼/프로세스 종료는 메인·백엔드 범위 |
| 선택 영역과 인계 내보내기 | `designs.md:205`, `spec.md:1335–1337` | 선택 영역 실체화, 인계 렌더 대기, UI export 콜백 연결 존재 | 산출 파일의 완전성은 내보내기 감사자가 담당 |
| Markdown/SVG 렌더 보안 | `markdown.ts:114–151,426–465`, `richRender.ts:124–144` | raw HTML 비활성화, href scheme 제한, DOMPurify 및 능동 SVG 태그 차단 존재 | 이 표는 모든 XSS 변형의 무결성 증명이 아님 |
| 기존 스킬 수정 | 기존 리소스 조회 및 표준 스킬 편집 기능 | Settings→모달→저장의 경로는 연결됨 | 리소스가 보존되지 않는 payload를 F004에서 교차 확인 |

이전 감사의 완료 건을 현재 실행 없이 다시 PASS 처리하지 않았다. 현재 소스에서 시정 장치가 남아 있는지 확인했고, 새로 재현한 경합·입력·리소스 보존 문제를 분리했다.

## 3. Pass 2 · 기능 및 상태 일관성

### FE-DBG-001 · 오래된 비동기 응답이 최신 모델·첨부·세션 선택을 덮어씀

- Severity: **Major**. 첨부와 세션은 핵심 입력·대화 대상의 일관성 문제다. 제공자 목록 하위 사례만 놓고 보면 Minor다.
- Status: Needs Fix.
- Pattern: DBG-002 / ARCH-001.
- Owner: Coder.
- 공통 원인: 요청 시작 때의 소유자(워크스페이스·세션·제공자)와 요청 순번을 반환 시점에 다시 검사하지 않는다. 관련 기능별로 임의 지연이나 재시도를 덧붙이는 대신 **선택 의도와 요청 소유권을 한 번 정리하는 수정 단위**로 처리하는 것이 적절하다.

#### A. 두 파일을 연속 선택하면 하나만 남음 — FE-PROBE-06

- 근거: `FilesDrawer.svelte:151–155`의 체크박스는 비동기 완료를 기다리지 않고 `onToggleAttachment`를 호출한다. `App.svelte:1138–1153`의 `addAttachment`는 현재 `attachedPaths`로 `next`를 만든 뒤 `PreviewFileMetaForModel`을 기다리고, 반환 시 `attachedPaths = next`로 교체한다.
- 진입: Files에서 첫 파일을 체크한 후 미리보기가 끝나기 전에 두 번째 파일을 체크한다. 문서 추출/파일 I/O가 느릴 때 대기 창이 커진다. 이 UI에는 해당 작업 중 체크박스를 잠그는 연결이 없다.
- 기대: 최종 첨부 집합에 두 선택이 모두 유지된다.
- 관측: 두 IPC 요청은 각각 `[first.txt]`, `[second.txt]`였다. 첫 반환 후 `[first.txt]`, 두 번째 반환 후 `[second.txt]`만 남았다.
- 영향: 사용자가 두 근거 파일을 골랐다고 생각한 상태에서 한 파일만 모델에 전달될 수 있다. 디스크 파일 삭제는 발생하지 않는다.
- 수정: 선택 목록을 사용자 입력 시점에 일관되게 갱신하고, 미리보기 응답은 해당 선택 revision과 워크스페이스/모델에 맞는 경우에만 적용한다. 순번 검사만 추가하고 두 번째 요청을 여전히 오래된 목록에서 만들면 첫 선택 소실은 해결되지 않는다.
- 완료조건: A/B 선택을 빠르게 수행한 뒤 A→B·B→A 두 완료 순서 모두 최종 선택 A+B; 반환 대기 중 A 제거 시 재등장 없음; 워크스페이스 전환 후 이전 첨부 응답 무시. 각 조건은 소형 합성 파일/응답 지연으로 충분하다.

#### B. 완료한 이전 대화가 새로 고른 대화를 되돌림 — FE-PROBE-02

- 근거: `App.svelte:554–561`은 chat:done 수신 시 먼저 idle로 변경하고 `refreshSessionAndList`를 기다린다. `807–815`는 반환된 세션을 현재 선택과 무관하게 `activeSession`에 대입한다. `1289–1301`의 `loadSession`도 늦은 응답 무효화가 없다. `SessionsDrawer.svelte:235–242`는 전역 runState가 idle이면 세션 선택을 허용한다.
- 진입: 이전 대화 완료 직후 Sessions에서 다른 세션을 고른다. 이전 완료 콜백의 LoadSession/ListSessions가 새 선택의 LoadSession보다 늦게 끝나는 조건이다.
- 기대: 사용자가 마지막에 고른 새 대화가 유지된다.
- 관측: 새 선택이 `sessionId=new`로 반영된 뒤 이전 refresh가 반환되자 `sessionId=old`로 되돌아갔다.
- 영향: 다음 질문이 사용자가 고른 대화와 다른 이력에 연결될 수 있다. 저장된 세션 파일 자체가 삭제되는 것은 이 재현으로 주장하지 않는다.
- 수정: 세션 선택 generation과 workspace identity를 공유하고 완료 refresh는 시작한 세션이 여전히 활성인 경우에만 활성 화면을 갱신한다. 세션 목록 갱신과 활성 세션 전환의 책임을 분리한다.
- 완료조건: 완료 refresh/다른 세션 열기, A/B 연속 열기, 워크스페이스 변경의 각 실제 경로에서 오래된 응답이 현재 선택을 되돌리지 않는다. 정상 완료 시 메시지와 사용량 갱신은 유지한다.

#### C. Gemini 목록이 Anthropic 선택란에 들어감 — FE-PROBE-01

- 근거: `SettingsDrawer.svelte:1221–1232` 제공자 탭은 busy 상태로 비활성화되지 않으며 `switchProvider:338–344`도 busy를 검사하지 않는다. `fetchModelsInternal:413–422`는 조회 당시 provider를 보관하지 않은 채 응답 모델을 현재 selectedModelID/override에 적용한다.
- 진입: Gemini에서 모델 불러오기를 누르고 응답 대기 중 Anthropic 탭을 누른다.
- 기대: Gemini 결과는 Gemini 캐시만 갱신하고 Anthropic의 현재 모델·override를 유지한다.
- 관측: `anthropic/claude-current`가 `anthropic/gemini-new`로 바뀌고 `appliedOverride`도 `gemini-new`가 됐다.
- 영향: 선택란이 비거나 잘못된 모델/사양 상태가 표시된다. 서로 다른 제공자의 실제 API 키가 전달된다고 주장하지 않는다.
- 수정: 최소 수정은 busy 동안 제공자/모델 이동을 잠그는 것. 계속 이동 가능하게 유지하려면 provider와 request generation을 보관해 현재 폼에 적용 가능한 결과만 반영한다.
- 완료조건: 늦은 A 제공자 응답 도착 후 B 제공자의 선택/override가 그대로이며, A 제공자로 돌아가면 갱신된 A 목록을 볼 수 있다.

### FE-DBG-002 · Hand-off 생성 응답이 새 문서의 미저장 메모를 지움

- Severity: **Major**.
- Status: Needs Fix.
- Pattern: DBG-002 / data preservation.
- Owner: Coder.
- 근거: `HandoffDrawer.svelte:262–293`의 `createDoc` 성공 처리는 문서·제목·본문을 무조건 대입한다. `227–239`의 `startNewDoc`에는 saving 검사나 편집 generation이 없다. `389–392`의 목록/새 문서/닫기 버튼도 저장 중 활성이다.
- 진입: 문서 A를 생성 저장 → 저장 완료 전에 `+ 새 문서` → 문서 B의 제목/메모 입력 → A의 저장 성공 응답 도착.
- 기대: 저장 중 새 문서 이동이 제한되거나, 이동했으면 B 초안을 유지하고 A의 저장 결과만 별도로 통지해야 한다.
- 관측: `B unsaved title / B unsaved notes`가 `A title / A content`로 덮였다. `selectedDocId=A`, `mode=edit`으로 돌아갔다.
- 영향: 디스크에 쓰지 않은 사용자의 새 메모가 화면 상태에서 소실된다. A의 디스크 저장은 정상일 수 있으므로 저장 성공만 검사하는 테스트로는 발견되지 않는다.
- 수정: 생성/읽기/수정/삭제에 편집 대상 generation을 적용하거나 저장 중 대상 전환을 막는다. 미저장 문서 이동에 대한 보존/폐기 정책도 기존 isDirty 상태와 연결한다. 서버 저장 성공 자체를 취소한 것처럼 처리하지 않도록 한다.
- 완료조건: A 저장 중 새 문서/목록/닫기/워크스페이스 변경에 대한 명시 동작을 정하고, 어떤 순서에서도 B의 작성 내용이 A 응답으로 바뀌지 않는다. 정상 저장 및 외부 SHA 충돌 확인은 유지한다.
- 증거: FE-PROBE-04.

### FE-DBG-003 · IME 조합 확정 Enter를 메시지 전송으로 처리함

- Severity 제안: **Major**(한국어 입력의 의도하지 않은 전송 경로). 메인 감사자는 실제 Windows IME 관측 유무를 최종 보고서에서 명확히 구분해야 한다.
- Status: Needs Fix.
- Pattern: DBG-001 / interaction correctness.
- Owner: Coder.
- 근거: `Composer.svelte:261–311`의 `handleKeyDown`은 `isComposing`을 검사하지 않는다. @파일·/스킬 목록에서도 Enter를 먼저 소비하며, 일반 Enter는 `preventDefault(); submitCurrent()`로 처리한다. 실제 textarea는 `487`에서 이 핸들러에 연결된다.
- 재현: 원본 핸들러에 `key='Enter', isComposing=true, keyCode=229, shiftKey=false` 이벤트를 전달했다.
- 기대: 조합 확정은 IME에 맡기고 전송을 호출하지 않는다. 조합이 끝난 일반 Enter는 기존처럼 전송한다.
- 관측: 조합 Enter와 정상 Enter 모두 `submissions=1`, `prevented=1`이었다.
- 영향: 한글·일본어·중국어 조합 중 Enter가 예상보다 일찍 메시지/첨부 전송으로 이어질 수 있다. 이 하위 감사에서는 실계정 호출·과금은 발생하지 않았다.
- 수정: 모든 자동완성/전송 분기보다 앞에서 `ev.isComposing`을 확인한다. 필요한 WebView 호환성에 따라 기존 IME 이벤트의 keyCode 229도 보조 방어로 처리한다. 전역 Enter 동작을 모두 막지 않는다.
- 완료조건: 한국어 IME 조합 확정 Enter는 전송 0회, 조합 완료 후 일반 Enter는 1회, Shift+Enter는 줄바꿈, 조합 중 @자동완성도 예기치 않게 확정되지 않는다. 소스 이벤트 대조와 실제 Windows 입력 확인 한 묶음으로 충분하다.
- 증거: FE-PROBE-03. 실제 Windows 키보드 관측은 미수행.

## 4. 교차 확인 · 기존 스킬 리소스 보존

### FE-XP-001 · 기존 스킬 본문 편집이 resources:null + overwrite:true로 저장됨

이 항목은 AI/내보내기 감사자의 스킬 파일 소실 발견과 **같은 finding**이다. 통합 보고서에서 별개 결함으로 중복 집계하지 않는다.

- `SettingsDrawer.svelte:703–725`: GetSkillDetail을 읽은 후 `resources:null`, `editingExisting=true`로 편집 모달을 연다.
- `SkillAuthorModal.svelte:193–234`: resourcesMap을 빈 객체로 만든다.
- `237–259`: form/raw 양쪽 저장 payload가 빈 resourcesMap을 null로 보낸다.
- `314–339`: 원래 이름을 그대로 편집하면 forceOverwrite=true로 자동 저장한다.
- 재현 FE-PROBE-05: `references/rules.md`가 있는 합성 detail을 열어 설명 한 단어만 바꿨을 때 실제 저장 인수 `resources:null`, `overwrite:true`를 확인했다.
- 백엔드 연결: `internal/skills/store.go:574–620`은 새 staging 폴더를 만들고 전달된 리소스만 작성한 뒤 기존 디렉터리와 통째로 교환하고 backup을 삭제한다.
- 정확한 영향은 메인/AI 담당의 Go temp Store 파일 재현 결과와 결합해야 한다. 이 하위 감사는 UI 요청이 해당 백엔드 경로에 도달함을 확인했다.
- 수정 핵심: 기존 스킬의 SKILL.md 편집과 전체 패키지 교체를 계약에서 구분한다. resources=null이 기존 리소스 삭제를 뜻하지 않게 하며, references/assets뿐 아니라 비실행 상태로 보관한 scripts 등 허용 보존 파일도 손상 없이 유지해야 한다. 삭제가 필요하면 명시적인 목록/작업으로 표현한다.

## 5. Pass 1 · 메뉴와 모델명 잘림, 개선안

### FE-IMP-001 · 모델 식별 영역에 폭 하한과 전체 이름 확인 경로가 부족함

- Severity: **Minor**. 실제 사용자는 이미 잘림을 보고했다. 이 하위 감사는 원인 CSS를 확인했으며 네이티브 화면별 clipping pixel은 메인 감사에서 보완한다.
- Status: Needs Fix / UI 개선 제안.
- 문서: `spec.md:45`의 기본 420×680·최소 360×540, `designs.md:13,170`의 컴팩트 단일 컬럼 모델 선택.
- 근거: `ChatControlTelemetryBar.svelte:798–820`은 높이 30px의 한 행 flex에서 MODEL만 남은 폭을 받는다. PROMPT와 THINK는 shrink 불가이며 각각 `852–859`에서 78px·66px로 고정된다. 모델 select `318–338`에는 전체 표시명/ID title이나 별도 전체 이름 표시가 없다. SEARCH도 `889–892`에서 56px로 고정돼 긴 엔진명이 잘리기 쉽다.
- 설정 화면: `SettingsDrawer.svelte:2296`의 폭 `min(370px,88vw)`, `2332–2351`의 6등분 탭·nowrap·overflow hidden·ellipsis, `1300–1307`의 `displayName (id)` 중복 표시가 긴 이름의 사용성을 악화한다. 6탭이 기본 글꼴에서 반드시 잘린다고 단정하지 않는다. 네이티브 글꼴/실측 결과로 실패한 메뉴를 특정해야 한다.

### 권장안 A · 기존 제어를 유지한 최소 변경

`codementor_ui_layout_proposal.patch`에 2개 컴포넌트만 변경한 후보를 준비했다. 적용하지 않았다.

| 영역 | 제안 | 이유/대가 |
|---|---|---|
| 모델 제어 | 560px 이하에서 MODEL 한 행 전체, PROMPT/THINK 다음 행 | 모델 선택의 실제 가용 폭을 확보. 상단 높이는 약 한 행 증가 |
| 현재 모델 식별 | 제공자·표시명·전체 model ID를 줄바꿈 가능한 읽기 전용 텍스트로 표시 | 긴 ID도 확인·선택·복사 가능. 매우 긴 이름이면 추가 높이 필요 |
| 선택 컨트롤 | native select 유지, title·aria-describedby 연결 | 키보드 기본 동작과 OS 선택창 유지. 커스텀 combobox 도입을 피함 |
| 검색/추론 폭 | SEARCH 56→88px, THINK 66→76px | Firecrawl/Default/Minimal 등 고정 문구의 가시 공간 확보 |
| 설정 드로어 | 최대 480px, 뷰포트 좌측 여백 16px | 좁은 창에서 88vw에 따른 불필요한 손실 감소; 큰 창에서 폼 여유 확보 |
| 설정 메뉴 | 400px 이하 3열×2행, 라벨 줄바꿈 허용 | 브라우저 같은 긴 메뉴를 점 세 개로 숨기지 않음 |
| 설정 모델 | 같은 displayName/id 중복 제거, 전체 ID 별도 표시 | 목록 길이 절감과 정확한 모델 식별 |
| 설정 카드 제목 | 버튼과 제목 wrap 허용 | 좁은 폭에서 버튼과 제목이 서로 밀어내지 않도록 함 |

이는 기능·데이터 계약을 바꾸지 않는 레이아웃 제안이다. 적용 전에 `designs.md`의 고정 1행/6탭 균등바 표현을 새 반응형 규칙과 일치시켜야 한다. 소스 패치에는 감사에서 확인한 비동기/IME 버그 수정을 섞지 않았다.

### 후보의 검증 상태와 적용 절차

- `git apply --check codementor_ui_layout_proposal.patch`: PASS, 기준 스냅샷에 무수정 적용 가능.
- 새 의존성: 없음.
- 기존 source/hash: 유지.
- 원본 기준선: 메인 감사자의 원격 `npm run check`, `npm test`, `npm run build`가 모두 exit 0. 로컬 증거 `evidence/frontend-check-status.json` 및 관련 로그를 대조했다. 이 결과는 수정 후보를 적용한 전체 제품 검사 결과가 아니다.
- 후보 컴포넌트 컴파일: 실제 `HeaderBar`, `ChatControlTelemetryBar`, `SettingsDrawer`와 `tokens.css`를 가져온 격리 Vite/Svelte harness에서 before/after 번들 모두 exit 0. 후보 전용 전체 `svelte-check`는 실행하지 않았다. wrapper의 합성 상태 초기화 관련 Svelte 경고가 있으며 제품 결함으로 분류하지 않는다.
- 자체 완결 미리보기: `ui_preview/before.html`, `ui_preview/after.html`. HTML에 JS/CSS가 포함돼 외부 리소스 파일이 필요 없다. 모델·계정·검색·브라우저 상태는 합성 값이고 브리지는 실제 서비스 대신 오류를 반환하는 stub이다. 실제 App 전체/네이티브 Wails E2E가 아니다.
- 기준/후보/공통 CSS 해시를 `ui_preview/manifest.json`과 로컬 스냅샷·후보 원문에 대조해 일치 확인. HTML의 외부 script/link/img/iframe 의존 없음 및 각 inline JS의 `node --check`도 통과했다.
- Windows 실제 픽셀, 메뉴 클릭 결과, 네이티브 select 팝업, IME 및 DPI는 미관측. 연결된 브라우저와 cloud browser가 대상 개발 서버에 접근하지 못해 메인 감사자가 화면 검사를 중단했다. 별도 우회는 시도하지 않는다. 사용자 스크린샷 또는 지원 환경의 실제 화면 검사가 여전히 필요하다.
- 승인/적용 단계: 현재 기능과 문서에 맞는 제안을 검토 → 관련 디자인 기준 갱신 → 후보 적용 → 아래 제한된 화면 검사 후 종료.
- 완료조건: 360×540, 420×680, 600×800에서 설정 6개 메뉴가 읽히고 클릭 가능; 실제 사용 모델 및 60~100자 합성 model ID의 전체 값 확인·복사 가능; 키보드 모델 선택/검색/추론 변경 정상; 가로 화면 넘침 없음; 본문 배율 50/100/200%에서 상단 UI가 영향을 받지 않는 기존 규칙 유지. OS DPI 125/150/200%는 실제 지원 환경이 있을 때 별도 관측하고 CSS viewport 시험으로 대체했다고 주장하지 않는다.

### 후순위 개선

헤더의 LOCAL 태그, 워크스페이스의 원격 branch·RULES·경로 배지, Hand-off 헤더의 폴더 칩도 고정 폭 내에서 경쟁한다. 이들은 현재 런타임 화면에서 실제로 읽기/클릭 불능이 확인된 것만 같은 작업 단위에 추가하는 것이 적절하다. 폰트를 더 줄이거나 모든 텍스트에 ellipsis를 일괄 추가하는 방법은 권장하지 않는다. 설정 탭 키보드 이동/포커스 복귀와 모달 focus trap은 개선 후보이며, 이번 논리 재현과 별도다.

## 5-B. 사용자 화면을 반영한 상단 재설계 · 주 권장안

사용자가 추가로 제공한 `image(6).webp`를 직접 열어 확인했다. 실제 화면에서는 헤더 작업 버튼, 워크스페이스 상태 배지, 모델·프롬프트·추론, 검색·스킬·브라우저·토큰·배율이 좁은 상단에 연달아 놓인다. 모델과 검색의 표시 영역이 짧아 전체 이름을 식별하기 어렵다. 이는 사용자 제공 화면의 관측이며, 감사자가 실제 애플리케이션을 조작한 결과는 아니다. 이 이미지의 물리 픽셀 폭을 CSS viewport 또는 Windows DPI라고 간주하지 않는다.

사용자가 “상단을 좀 리디자인해야할 듯합니다”라고 범위를 넓혔으므로 **제안 B를 주 권장안으로**, 앞의 제안 A를 기존 구조를 유지하는 비교안으로 둔다. 두 패치는 서로 다른 대안이며 순서대로 중첩 적용하는 패치가 아니다.

| 기본 상단에서 보이는 정보 | 펼쳤을 때 보이는 정보 | 보존하는 동작 |
|---|---|---|
| CodeMentor · 파일 · 문서 · 대화 · 설정 · 작은 고정 아이콘 | 문서/대화 수는 버튼 title, 고정 상태는 강조와 aria-pressed | 기존 드로어 콜백, 워크스페이스 미연결 시 disabled, 항상 위 고정 |
| 경로 · 정보 · 열기 | 연결 종류, branch/commit, 동기화, 규칙, 파일 수, 전체 경로 | 경로 복사, 브랜치 요청 소유권, 동기화/전환 disabled, 열기/해제 콜백 |
| 독립된 모델 선택 행 · ID 버튼 | 제공자·표시명·전체 ID를 줄바꿈하고 선택·복사 가능한 텍스트로 표시 | native select, 기존 모델 선택 콜백과 disabled |
| 대화 옵션 · 문맥 점유율 · 본문 배율 | 프롬프트, 추론, 검색, 스킬, 브라우저 제어 | 기존 선택/승인/연결/해제 콜백, 제공자/모델 지원 상태 제한 |
| 프롬프트·추론·검색·스킬·브라우저의 현재 값 요약 | 기존 사용량/스킬/브라우저/배율 팝오버 | 토큰 상세, 에러 표시, 웹 탐색 고지, 로컬 승인 절차 |
| 설정 6개 메뉴 | 좁은 폭에서 3×2 탭, 모델 ID 별도 전체 표시 | 기존 설정 데이터 및 저장 흐름 |

### 변경 파일과 절충점

`codementor_ui_redesign_proposal.patch`는 `HeaderBar.svelte`, `WorkspaceStrip.svelte`, `ChatControlTelemetryBar.svelte`, `SettingsDrawer.svelte` **4파일**만 수정한다. 원본에는 적용하지 않았다. 새 의존성·백엔드 변경·비동기 버그 수정·권한 변경은 없다. 새 상태는 프로젝트 정보, 모델 ID, 대화 옵션의 표시/숨김 토글이며 모델 이름/옵션 요약은 기존 상태에서 파생한다.

대화 옵션은 아래로 펼쳐지는 오버레이 패널이므로 기본 대화 영역의 높이를 계속 차지하지 않는다. 검색/추론/프롬프트 변경에는 옵션 버튼을 한 번 더 눌러야 한다. 스킬·브라우저 팝오버를 열면 옵션 패널을 접어 두 패널이 겹치지 않게 한다. 옵션 요약은 접힌 상태에서도 줄바꿈해 유지한다. 기본 상단이 이전보다 반드시 낮아진다고 주장하지 않는다. 큰 글자와 더 읽기 쉬운 제어를 위해 모델 행·상태 요약의 높이가 늘 수 있으며 실제 목표는 정보 위계와 식별 가능성이다.

모델 전체 ID는 필요할 때 펼치며 native select의 선택 텍스트를 강제로 여러 줄로 만들지 않는다. 아주 긴 프롬프트/모델/경로가 펼쳐진 경우에는 상단 높이가 증가하므로 작은 창에서 패널·팝오버가 화면 안에 남는지 마지막 화면 검사에서 확인해야 한다. 380px 이하에서 헤더 LOCAL 배지는 접히지만 brand title과 모델 정보에서 로컬 제공자 식별이 가능하다.

### 제안 B 완료조건

1. 360×540, 420×680, 600×800 CSS 뷰포트에서 파일·문서·대화·설정·고정·프로젝트 열기 제어가 모두 읽히고 클릭 가능해야 한다. 사용자 실제 화면 배율에서도 별도 확인한다.
2. 긴 모델 표시명과 60~100자 ID가 선택 후에도 정확히 유지되며, ID 펼침에서 끝까지 읽고 복사할 수 있어야 한다.
3. 대화 옵션을 펼쳐 프롬프트/추론/검색을 바꾸면 기존 App 콜백과 다음 턴 반영이 그대로 유지되어야 한다. 비지원 추론 및 생성 중 disabled가 보존되어야 한다.
4. 옵션 패널→스킬/브라우저 상세, 프로젝트 정보→규칙/원격 브랜치, 사용량/배율 팝오버가 겹치거나 화면 밖으로 벗어나지 않아야 한다. 키보드 포커스 이동과 닫기 후 위치도 확인한다.
5. 재설계 승인 시 디자인 문서의 고정 1행·6탭 표현을 반응형 규칙과 동기화하고, 별도 코드 수정 턴에서 해당 대안만 적용한다.

제안 B의 `git apply --check`와 실제 4개 컴포넌트의 before/after Vite/Svelte 번들이 모두 통과했다(exit 0). 공통 CSS/기준/후보 해시가 일치했고, 각 standalone HTML의 외부 리소스 의존 없음과 inline JS 구문 검사도 통과했다. 빌드 경고는 harness의 `inlineDynamicImports` 옵션이 `codeSplitting:false`에 의해 무시된다는 안내 두 건이며 제품 컴포넌트 진단은 없었다. 결과는 `ui_redesign_preview/validation.json`에 기록했다. 후보 전체 frontend의 원본 src/bindings 사본에 4개 후보 파일을 덮고 기존 tsconfig/package.json 및 node_modules 참조로 실행한 `svelte-check`도 exit 0, 0 errors / 0 warnings로 완료됐다(`ui_redesign_preview/typecheck.log`, `typecheck-status.json`). native 실행, 실제 DOM 상호작용과 시각 합격은 미확인이다. 사용자 원본 화면 관측과 후보 화면 검증을 구분한다.

## 6. 필요한 수정과 재감사 순서

1. 스킬 리소스 소실을 통합 데이터 보존 finding으로 우선 처리한다. 설명 수정 후 재시작·리소스 읽기까지 확인한다.
2. 사용자 의도 revision/owner 원칙을 모델·첨부·세션의 비동기 호출에 적용한다. 첨부는 선택 집합 갱신 시점도 함께 고친다.
3. Hand-off 저장 중 대상 변경과 새 초안 보존을 한 기능 단위로 처리한다.
4. IME 조합 Enter와 일반 전송 Enter를 분리한다.
5. 사용자 화면을 반영한 UI 제안 B를 우선 검토한다. 승인된 대안 하나만 적용하고 세 가지 뷰포트와 긴 모델명으로 확인한다.

각 기능군을 검증한 뒤 종료한다. 기존 모든 테스트를 매 작은 CSS 변경마다 반복하거나 같은 경합 표본을 여러 변형 이름으로 증식할 필요는 없다. UI 단위의 핵심 경로가 현재 프론트엔드 테스트 6개 스크립트(주로 library 함수)에 포함되어 있지 않다는 점을 고려해 실제로 발견한 경로에만 최소 회귀를 추가하는 것이 적절하다.

## 7. 산출물 및 재현 명령

- `audit_frontend.md`: 본 독립 검토 보고서.
- `frontend_probes.mjs`: 원본 함수 추출 기반 6개 논리 재현.
- `frontend_probe_results.json`: 함수 파일 SHA-256·재현 결과.
- `codementor_ui_layout_proposal.patch`: UI 제안 A, 원본 미적용.
- `ui_candidate_manifest.json`: 후보/기준 해시와 PROPOSAL_ONLY_NOT_APPLIED 상태.
- `ui_candidate/frontend/src/components/`: 제안 A 후보 Svelte 파일 2개.
- `codementor_ui_redesign_proposal.patch`, `ui_redesign_candidate_manifest.json`, `ui_redesign_candidate/`: 사용자 화면 기반 주 권장안 B, 4파일 원본 미적용 후보.
- `ui_preview/before.html`, `ui_preview/after.html`: 실제 핵심 컴포넌트의 컴파일된 자체 완결 UI 예시; 합성 데이터, 네이티브 E2E 아님.
- `ui_preview/manifest.json`, `ui_preview/validation.json`, `ui_preview/README.md`: 소스 대응 해시, 검사 결과와 이용/제약 설명.
- `ui_harness_build.mjs`, `ui_harness_preview.svelte`, `ui_harness_candidate.json`: 제안 A의 재생성 가능한 harness 입력.
- `ui_redesign_preview/before.html`, `ui_redesign_preview/after.html`, `ui_redesign_preview/manifest.json`, `ui_redesign_preview/validation.json`: 제안 B의 4컴포넌트 비교 미리보기와 검증 근거.
- `ui_harness_redesign_build.mjs`, `ui_harness_redesign_preview.svelte`, `ui_harness_redesign_candidate.json`, `prepare_ui_redesign.py`: 제안 B 재생성 입력.

재현 환경은 Node `v24.22.3`이며 외부 계정·API·키를 사용하지 않는다.

```text
node /workspace/scratch/a00d512de5e1/frontend_probes.mjs
git -C /workspace/scratch/a00d512de5e1/codementor_snapshot apply --check /workspace/scratch/a00d512de5e1/codementor_ui_layout_proposal.patch
```

초기 재현 harness에서 함수 밖 return을 TypeScript stripper에 입력한 구성 오류가 한 번 발생했으며 async 함수 안으로 감싼 후 6개 모두 정상 실행했다. 이는 제품의 빌드 오류가 아니다.

## 8. 통합 보고서로 인계

메인은 FE-DBG-001의 세 하위 표본을 동일 요청 소유권 원인군으로 설명하고, 스킬 리소스 항목을 AI/백엔드 재현과 하나로 합쳐야 한다. 메뉴 잘림은 사용자 보고·정적 원인·실제 화면 관측을 구분한다. 본 후보는 컴파일까지 확인한 검토용 수정안이다. 원본의 check/test/build 성공, 후보 컴포넌트의 격리 번들 성공, 실제 화면 미관측을 각각 구분한다. 제안 B의 후보 전체 타입 검사 통과도 따로 기록하되, 제품 원본 적용/네이티브 시각 합격을 이미 완료했다고 표현하지 않는다.
