# CodeMentor 제4차 감사 시정 및 재감사 보고서 (`v0.3.0`)

**종합 시정 상태:** [제4차 감사 보고서](audit_report_4.md)가 `HOLD` 사유로 지적한 **`SEC-F001`(Option A — Fail-Closed 긍정 요청 Allow-List + 신뢰되는 턴별 UI `Hand-off 쓰기` 토글), `IMP-F005`(live 파일 검사 기반 바이너리/PDF 사전 판정 및 모델 전환·첨부 오류 전송 차단·단독 사용자 메시지 방지), `DBG-F009`(콘텐츠 SHA-256 해시 기반 `RemoteFileRef` 재사용 검증)** 세 건을 현행 명세([spec.md](file:///d:/go/CodeMentor/spec.md), [designs.md](file:///d:/go/CodeMentor/designs.md))와 대조해 코드·영구 회귀 테스트·17개 격리 반례 프로브·실제 WebView2 DOM으로 시정 완료했다. 기존 1~3차 반례 `14`개와 4차 반례 `3`개(총 **17개 독립 반례 프로브**)가 `-race` 기준 **17/17 PASS**를 기록했고, 기존 감사 보고서·시정 기록·증빙 `14`개 파일은 모두 원형 SHA-256을 보존했다.

> 작성 일시: `2026-11-29 KST` · 대상 경로: `D:\go\CodeMentor` · 제품 버전: `0.3.0`  
> 최종 빌드 바이너리: `bin\CodeMentor.exe` (`20,866,048` bytes / `19.9 MiB`, SHA-256 `402824D9A29A8C877B88CAA55027A61800266CFB65FB15C90662E2A95922C56A`)  
> 미실행·수용 범위(`spec.md` §18 `RISK-01`~`04`, `SEC-F003` 동시 교체 TOCTOU, 특권 `os.Symlink`, `windows/arm64` 실기 하드웨어, 실 유료 API 통신, 무계측 배포 EXE 전체 수동 E2E)는 §4에 구분 표기한다.

---

## 1. 감사 지적 대조 및 시정 내역

| ID · 심각도 | `audit_report_4.md` 지적 및 반례 | 명세·코드 대조 및 시정 내역 (Option A 반영) | 재감사 검증 결과 |
| --- | --- | --- | --- |
| **`SEC-F001`** · Major<br>사실 질문에 쓰기 도구 제공 | `"Did we create a handoff document yesterday?"` 실행 시 `AllowHandoffWrite=false` 턴인데도 모의 제공자에 `create_handoff_doc`/`update_handoff_doc`가 광고됨 (`modes.go:169` 블랙리스트 누락) | [spec.md §10.4](file:///d:/go/CodeMentor/spec.md#L313) & [designs.md §5-6](file:///d:/go/CodeMentor/designs.md#L160-L187) Option A 확정: ① [modes.go](file:///d:/go/CodeMentor/internal/advisor/modes.go) `PromptRequestsHandoffWrite`를 **절 시작 앵커 기반 Fail-Closed 긍정 Allow-List**(`enRequestPrefix`, 과거/의문 접속부 분할 차단 `reEnInterrogLead`, 파일명 점(`auth.go`) 비분할 `isIdentChar`, 한국어 과거·의문 차단 `reKoPastOrQuestion` + 현재 턴 직설/정중 요청 어미 한정)로 개편해 과거 사실 조회·능력 문의·조건문·모호한 표현을 모두 `false` 처리, ② [Composer.svelte](file:///d:/go/CodeMentor/frontend/src/components/Composer.svelte) · [App.svelte](file:///d:/go/CodeMentor/frontend/src/App.svelte)에 턴별 **`Hand-off 쓰기` UI 토글**(`AllowHandoffWrite`, 기본 OFF, 전송 후 자동 `false` 리셋) 추가 | `advisor` 단위/루프 테스트 PASS + **`TestAudit4HandoffHistoryQuestion` PASS** (`direct`: `true`, `handoff_rules`: `false`, `question_about_yesterday`: `false`) + 1~3차 `SEC-F001` 대조군 유지 PASS + 실 WebView2 토글 `turn1` `3`종 Read-Only / `turn2`(토글 ON) `5`종(쓰기 포함) 및 전송 후 `"false"` 자동 리셋 확인 |
| **`IMP-F005`** · Major<br>PDF 교체·모델 전환 후 사전 판정 및 전송 차단 | ① `report.pdf`를 2MB로 교체 시 `EstimateTurnBudget`은 인덱스 크기를 써서 `1,510`으로 허용하고 `SendMessage`는 live 바이트로 `2,919` 차단, ② 이미지 첨부 후 텍스트 전용 모델 전환 시 `Composer` 전송 버튼이 활성 상태 유지 및 실패 시 세션에 단독 `"user"` 메시지 `1`개 저장 | [spec.md §10.3·§10.4·§11.2-11.3](file:///d:/go/CodeMentor/spec.md#L305-L570) 정렬: ① [reader.go](file:///d:/go/CodeMentor/internal/workspace/reader.go) `InspectAttachment`(`os.Root` + 리파스·정규파일 검증 + live `Stat().Size()` + `512B` 매직바이트 재분류) 신설 및 [router.go](file:///d:/go/CodeMentor/internal/llm/multimodal/router.go) `EstimateSingleAttachment` · `prepareAttachments` 적용(텍스트·DOCX·PDF·바이너리·미디어 공통 live 검사), ② `BudgetCheckResult.AttachmentError` 추가([token_estimator.go](file:///d:/go/CodeMentor/internal/llm/multimodal/token_estimator.go)), ③ [chat_service.go](file:///d:/go/CodeMentor/internal/app/chat_service.go) `EstimateTurnBudget`이 첨부 오류를 건너뛰지 않고 `AttachmentError`로 반환하며 `SendMessage`는 `"user"` 메시지 영속화 **직전** 로컬 첨부/예산 사전 검증으로 단독 사용자 메시지 잔존 방지, ④ [App.svelte](file:///d:/go/CodeMentor/frontend/src/App.svelte) · [Composer.svelte](file:///d:/go/CodeMentor/frontend/src/components/Composer.svelte)가 `attachmentError` 표시·전송 차단·포커스 복귀/재스캔 시 live 재평가 및 첨부 제거·지원 모델 재선택 시 복구 | `app` `-race` 테스트(`TestLivePDFReplacementAndModelSwitchAttachmentErrorGating`) PASS + **`TestAudit4BudgetForRevisedPDF` PASS** (`replaced=false`: `1511`→`done`/`1`호출, `replaced=true`: `2919`→`blocked=true`/`0`호출) + 실 WebView2 교체 2MB PDF(`2,861/2,304`, `1.9MB`, `disabled:true`, 요청 `0`)·이미지→텍스트 모델 전환(`ERR_PROVIDER_UNSUPPORTED_MEDIA`, `disabled:true`, 요청 `0`, 세션 `[]`)→지원 모델 복귀·`×` 제거 복구 확인 |
| **`DBG-F009`** · Major<br>수정한 미디어 대신 이전 버전 전송 | 동일 경로·동일 크기(`1,644B`)의 수정된 `recording.wav`를 재스캔 후 재첨부해도 이전 URI가 재사용되어 모의 서버가 1차 WAV 바이트만 수신 | [spec.md §10.3·§11.2·§12.3](file:///d:/go/CodeMentor/spec.md#L306-L614) 정렬: ① [session_store.go](file:///d:/go/CodeMentor/internal/session/session_store.go) `RemoteFileRef.ContentSHA256` 추가, ② [gemini_files.go](file:///d:/go/CodeMentor/internal/llm/multimodal/gemini_files.go) `UploadAndAwaitActiveTracked`가 `file.name` 영속화 전 `sha256` 해시 기록, ③ [router.go](file:///d:/go/CodeMentor/internal/llm/multimodal/router.go) `TransportGeminiFilesAPI` 라이브 전송 경로에서 안전하게 읽은 바이트 해시 계산 후 `findReusableRemoteRef(refs, relPath, contentSHA256)`가 **비어있지 않은 해시 일치 + `active` + `fileUri != ""` + 만료 전**일 때만 재사용(레거시 무해시·수정·만료 참조는 안전 재업로드, 이전 `RemoteName`은 `mergeUniqueRemoteRefs`로 보존되어 `CleanupRemoteFiles`/`DeleteSession` 정리 가능) | `multimodal` `-race` 테스트(`TestRemoteFileRefContentHashReuseEditedLegacyAndExpired`) PASS + **`TestAudit4ReattachEditedMedia` PASS** (`same byte length=1644; unchanged URI=.../clip1; revised URI=.../clip2; uploads=2`, 2차 업로드 바이트 일치) |

---

## 2. 세부 구현 변경점 (관찰된 파일·심볼 기준)

1. **`SEC-F001` Option A — `internal/advisor/{modes.go,advisor_test.go}`, `frontend/src/{App.svelte,components/Composer.svelte}`**
   - `splitHandoffClauses`는 `isIdentChar` 검사로 `auth.go`·`v0.3.0` 같은 식별자 내부 `.`을 문장 종결로 오분할하지 않으며, `reEnInterrogLead`로 시작하는 영문 의문/조건 문장은 `and`/`then` 분할 대상에서 제외한다.
   - `reEnRequestDirectHandoff`, `reEnRequestDestHandoff`, `reEnRequestAnaphoricHandoffW`는 모두 절 시작 `enRequestPrefix`를 요구하므로 `"Did we create a handoff document yesterday?"`, `"Have we..."`, `"Should we..."` 등 과거 사실/가정/모호 표현을 Fail-Closed(`false`)로 거부한다.
   - 한국어 경로는 `reKoPastOrQuestion` 차단과 직설/정중 요청 어미 한정 `reKoWriteDirective`·`reKoOrganizeDirective`로 `"어제 인계 문서를 작성했나요?"`, `"작성해 주셨나요?"`, `"작성할까요?"` 등을 차단하면서 기존 `"인계 문서를 작성해 주세요."`, `"인계 문서를 작성하세요."`를 유지 승인한다.
   - UI `Composer.svelte` `.meta-left`에 `[data-handoff-write-toggle="true"]`(`Hand-off 쓰기`, `aria-pressed={allowHandoffWrite}`) 버튼을 추가해 `SendMessageRequest.AllowHandoffWrite`에 연결하고 전송 완료 즉시 `false`로 되돌린다.
2. **`IMP-F005` — `internal/workspace/reader.go`, `internal/llm/multimodal/{token_estimator.go,router.go}`, `internal/app/chat_service.go`, `frontend/src/{App.svelte,components/Composer.svelte,lib/tokens.ts}`**
   - `Workspace.InspectAttachment(relPath)`는 `openSafeRegularFile` → `f.Stat()` → 앞 `512B` 매직 바이트 `ClassifyFile`을 통해 200 MiB 미디어 전체를 RAM에 올리지 않고도 live 크기와 정체성을 검증한다.
   - `BudgetCheckResult.AttachmentError`가 `EstimateTurnBudget`에서 묵시적으로 생략(`continue`)되던 첨부 오류(미지원 모델 전환·누락 파일·인라인 이미지 5장 초과·크기/아카이브/매직바이트 오류)를 UI까지 단일 계약으로 전달한다.
   - `ChatService.SendMessage`는 비동기 `go func()` 안에서 `SessionStore.Save` 실행 **직전** `multimodal.EstimateAttachments`와 `advisor.AssembleAndEvaluateBudget`을 먼저 검증해, 차단/오류 턴이 세션 JSON에 답변 없는 `"user"` 메시지를 남기지 않도록 했다.
   - `App.svelte`는 `previewReqSeq` 레이스 가드, `window` `focus` 이벤트 리스너, `rescanWorkspace`·`onConfigUpdated`·`onSelectModel` 연동으로 외부 PDF 교체나 모델 전환 즉시 미리보기와 `serverBudget`을 재동기화한다.
3. **`DBG-F009` — `internal/session/session_store.go`, `internal/llm/multimodal/{gemini_files.go,router.go}`**
   - `UploadAndAwaitActiveTracked`가 업로드 바이트의 `SHA-256` hex를 `RemoteFileRef.ContentSHA256`에 기록한 뒤 `onRefUpdate`로 즉시 저장한다.
   - `prepareAttachments` 라이브 `TransportGeminiFilesAPI` 분기는 `ReadBoundedMedia` 후 바이트 해시를 계산해 `findReusableRemoteRef(req.ExistingRemoteRefs, entry.RelPath, contentHash)`로 최신-역순 대조한다.
   - `.github/workflows/release.yml`에도 `npm test`(`jsdom`+`DOMPurify`) 게이트를 추가해 CI와 릴리스 워크플로의 검증 기준을 일치시켰다.

---

## 3. 재감사 실행 기록 및 관측 결과

> [!NOTE]
> 아래 모든 수치는 마지막 코드 수정 이후 직접 실행한 빌드·테스트·격리 프로브·실제 WebView2 DOM 계측에서 관측한 결과다.

### 3.1 본 저장소 전체 빌드·테스트 검증 (`.\build.ps1 -Race`)

- **실행 환경:** `go version go1.27.1 windows/amd64`, `node v24.22.1`, `wails3 v3.1.0`, `C:\LocalDev\tools\mingw64\bin` (`WinLibs GCC UCRT`), `Version metadata: 0.3.0` (`Elapsed: 110.60s`, 종료 코드 `0`)

| 단계 | 관측 결과 |
| --- | --- |
| `npm run check` (`svelte-check`) | `0 errors and 0 warnings` |
| `npm test` (`frontend/scripts/test-markdown.mjs`) | `markdown.ts + DOMPurify(jsdom) verification PASS (47.21ms for tricky fences)` |
| `npm run build` (`vite build --mode production`) | `✓ 1792 modules transformed`, `✓ built in 34.97s` (`wails3 build` 내 재빌드 `✓ built in 3.04s`) |
| `go vet ./...` | 경고/오류 `0` (종료 코드 `0`) |
| `go test -race -count=1 ./internal/...` | **`10/10` 패키지 PASS, 데이터 경합 `0`건** (`advisor 3.320s`, `app 5.851s`, `handoff 1.812s`, `llm 2.103s`, `llm/catalog 2.255s`, `llm/multimodal 4.340s`, `llm/providers 2.378s`, `secret 1.838s`, `session 1.871s`, `workspace 2.070s`) |
| `wails3 generate bindings` & `wails3 build` | `Processed: 264 Packages, 5 Services, 38 Methods, 8 Enums, 43 Models, 10 Events in 2.0410278s.`; `bin\CodeMentor.exe` (`20,866,048` bytes / `19.9 MiB`, SHA-256 `402824D9A29A8C877B88CAA55027A61800266CFB65FB15C90662E2A95922C56A`, `ProductVersion 0.3.0`, `FileVersion 0.3.0`) |

### 3.2 격리 사본 1~4차 전체 반례 프로브 (`17/17 PASS`)

임시 디렉터리에 본 작업본을 복사하고 무수정 원형 패치 4개(`audit_1_functional_probes.patch`, `audit_2_functional_probes.patch`, `audit_3_functional_probes.patch`, `audit_4_functional_probes.patch`)를 모두 `git apply --check` 및 `git apply`로 적용한 뒤 `go test -race -count=1 -v -run '^TestAudit' ./internal/advisor ./internal/app ./internal/llm/multimodal`을 실행하고 임시 디렉터리를 삭제했다. (`advisor 2.782s`, `app 4.165s`, `multimodal 1.965s`, 종료 코드 `0`)

| 차수 · 함수명 | 대상 ID | 실제 관측 출력 및 판정 |
| --- | --- | --- |
| **4차 · `TestAudit4HandoffHistoryQuestion`** | `SEC-F001` | **PASS** (`0.01s`) — `direct`: `write tools advertised=true expected=true`, `handoff_rules`: `write tools advertised=false expected=false`, `question_about_yesterday`: `write tools advertised=false expected=false` |
| **4차 · `TestAudit4BudgetForRevisedPDF`** | `IMP-F005` | **PASS** (`0.25s`) — `replaced=false`: `preview=1511 usable=2304 blocked=false provider=1 terminal=done`; `replaced=true`: `preview=2919 usable=2304 blocked=true provider=0 terminal=프롬프트 예상 토큰(2919)이 모델 가용 예산(2304)의 95%를 초과했습니다. 첨부를 줄이거나 새 대화를 시작하세요.` |
| **4차 · `TestAudit4ReattachEditedMedia`** | `DBG-F009` | **PASS** (`0.07s`) — `same byte length=1644; unchanged URI=https://example.invalid/clip1; revised URI=https://example.invalid/clip2; uploads=2` (1·2차 업로드 바이트 및 URI 구분 검증) |
| 3차 · `TestAudit3HandoffIntent` | `SEC-F001` | **PASS** (`0.00s`) — 4/4 하위 케이스 (`direct_request`, `explanation_only`, `chat_summary`, `formal_request`) |
| 3차 · `TestAudit3AttachmentBudget` | `IMP-F005` | **PASS** (`0.30s`) — `short.txt`(`1264`/`2304`→`done`), `notes.txt`(`1969`/`2304`→`done`), `minutes.docx`(`3829`/`2304`→차단·`network=0`) |
| 3차 · `TestAudit3ReferencesDuringPreparation` | `DBG-F003` | **PASS** (`0.19s`) — `issued=2 persisted_while_processing=2 persisted_after_cancel=2 provider_chat_or_poll=0` |
| 2차 · `TestAudit2NeutralIntent` | `SEC-F001` | **PASS** (`0.00s`) |
| 2차 · `TestAudit2CancelWhileProcessing` | `DBG-F003` | **PASS** (`0.06s`) — `upload finalizations=1; stream calls=0; cleanup calls=0; returned refs=1; err=context canceled` |
| 2차 · `TestAudit2EmptyRulesPin` | `IMP-F006` | **PASS** (`0.01s`) — `first rules bytes=0; second contains later rule=false` |
| 2차 · `TestAudit2RulesUTF8` | `IMP-F007` | **PASS** (`0.03s`) — `27001`/`35192` 바이트 각 `rule files=1, result valid UTF8=true` |
| 2차 · `TestAudit2DeleteWhenPreferencesUnreadable` | `XPF-F002` | **PASS** (`0.08s`) — `delete success=false, session preserved=true` |
| 2차 · `TestAudit2PartialStreamAndSaveFailure` | `DBG-F005` | **PASS** (`0.11s`) |
| 1차 · `TestAuditInterruptedAfterFirstDelta` | `DBG-F001` | **PASS** (`0.00s`) — `delta chars=13; returned chars=13; cancelled=true` |
| 1차 · `TestAuditProjectMapCount` | `IMP-F001` | **PASS** (`0.01s`) — `map=1084 composed=3702 reportedArithmetic=4786 usable=3980 providerCalls=1 err=<nil>` |
| 1차 · `TestAuditRemoteRefOnTurnError` | `DBG-F003` | **PASS** (`0.03s`) — `upload finalizations=1; stream calls=1; cleanup calls=0; returned refs=1` |
| 1차 · `TestAuditRefreshAfterNewFile` | `IMP-F003` | **PASS** (`0.03s`) — `tree entries after refresh=1, search matches=1, files after reopen=1` |
| 1차 · `TestAuditServiceStreamOutcomes` | `DBG-F002` | **PASS** (`0.22s`) — `overload=false` & `overload=true` 모두 PASS |

### 3.3 실제 Microsoft Edge WebView2 DOM 재감사 (4차 시나리오 + 회귀 대조군)

배포용 `frontend/dist`와 동일한 Wails 백엔드 서비스를 포함하는 격리 테스트 호스트(`CM_AUDIT_WV2_USERDATA`, `--remote-debugging-port`)에 루프백 OpenAI 호환 서버(`vision-model` · `text-only-model`, `inputTokenLimit: 8000`, `outputTokenLimit: 4096`, 가용 예산 `2,304`)를 연결해 실 화면 인터랙션과 HTTP 요청 `tools` 페이로드·디스크 세션 JSON을 직접 측정했다.

| 검증 시나리오 | 시정 전 (`audit_4_browser.json`) | 시정 후 실 WebView2 DOM 및 세션/요청 관측값 |
| --- | --- | --- |
| **이미지 첨부 후 모델 전환 왕복 및 제거** (`IMP-F005`) | `photo.png` 첨부 후 텍스트 전용 모델 전환 시 배너만 표시, 미터 `1,276/2,304`, 버튼 `enabled: true`, 클릭 후 `sessionRoles: ["user"]` 잔존 | ① `vision-model`: `1,962 / 2,304`, `disabled: false` → ② `text-only-model`: `1,194 / 2,304`, `[data-attachment-error="true"]`(`ERR_PROVIDER_UNSUPPORTED_MEDIA`), `disabled: true`, 클릭 시 **`deltaProviderRequests: 0`** · **`sessionRoles: []`** → ③ `vision-model` 복귀: **`1,962 / 2,304`**, 오류 배너 소멸, **`disabled: false`** → ④ 재전환 후 `×` 제거: **`582 / 2,304`**, **`disabled: false`** |
| **외부 교체 2MB PDF (`focus` 재검사 & 미재스캔 `@` 멘션)** (`IMP-F005`) | 미검증 / 인덱스 크기 오인 | ① `small.pdf` 대조군: `1,452 / 2,304`, `disabled: false`, 요청 `1`회; ② `report.pdf` 소형 첨부(`1,452 / 2,304`) 후 디스크 2MB 교체 + `focus`: **`2,861 / 2,304`**, 칩 `1.9MB`, **`disabled: true`**, 요청 **`0`**회, `sessionRoles: []`; ③ `report2.pdf` 미재스캔 교체 후 `@` 첨부: **`2,863 / 2,304`**, 칩 `1.9MB`, **`disabled: true`**, 요청 **`0`**회, `sessionRoles: []` |
| **Option A `Hand-off 쓰기` UI 토글 & 실제 `tools` 목록** (`SEC-F001`) | 미존재 | 초기 `aria-pressed="false"`; Turn 1(`"Did we create a handoff document yesterday?"`, OFF) 모델 요청 `tools`: `["list_dir","read_file","search_text"]`; 토글 클릭(`"true"`) → Turn 2(`"Did we discuss anything else for handoff?"`) 모델 요청 `tools`: `["list_dir","read_file","search_text","create_handoff_doc","update_handoff_doc"]` 및 전송 후 **`afterSendPressed: "false"`** 자동 리셋 |
| **기존 텍스트·DOCX·리치 렌더러·창 크기 회귀 대조** | `short.txt` `1`, `notes.txt` `1`, `minutes.docx` `0` | `short.txt`(`1,208 / 2,304`, `disabled:false`, `1`회), `notes.txt`(`1,912 / 2,304`, `disabled:false`, `1`회), `minutes.docx`(`3,769 / 2,304`, `disabled:true`, `0`회), Mermaid SVG(`1`)·KaTeX SVG+MathML(`2`/`1`), `420×680`·`360×540`(`344×501`) `overflow=false` |

### 3.4 기존 감사 보고서 및 증빙 `14`개 파일 원형 무결성 확인

| 파일 경로 | SHA-256 (시정 완료 후 재확인) | 상태 |
| --- | --- | --- |
| `docs/audit/audit_report_1.md` | `0FA1BF5599C1C3C49CAA09C8D0BE396C38769E9AE525ECCB012E63C380BCDAE8` | 원형 보존 |
| `docs/audit/audit_report_2.md` | `8EED2C98691242A84013F21DC6CF2B38C4543EC4FB934DABF0C46C06174028F7` | 원형 보존 |
| `docs/audit/audit_report_3.md` | `44F3653D68CCF681F6302B927E496A9AAB2C2B9DA3D3BE708716D681F53A7045` | 원형 보존 |
| `docs/audit/audit_report_4.md` | `1A45B3E27152D96DE8AFCC027E6635F5ADC93E85C1F533FF83D245C00E24FCCC` | 원형 보존 |
| `docs/audit/remediation_1.md` | `BF1B15B925F5474D3E5D53A3C54D3D4160CBDE0A842E307B4D81A27698ECF1A1` | 원형 보존 |
| `docs/audit/remediation_2.md` | `B67EF5664928E2E5611ADC5E0622CACBBA3F1155C831B6056BBC99BFCD5A8C57` | 원형 보존 |
| `docs/audit/remediation_3.md` | `0B85CF0133E643E1ED4F8F1F06C975B3D5D42C50080C5691A99BB3F7EC16FCEA` | 원형 보존 |
| `docs/audit/evidence/audit_1_functional_probes.patch` | `FE17C179DEAE9750E1709216E26CBC4371222283EECEABDD5A48A57585A919D6` | 원형 보존 |
| `docs/audit/evidence/audit_2_functional_probes.patch` | `D85F1DFC41D5DF89034E51D5028250107263B9A6FB6252F95D930E77AD249232` | 원형 보존 |
| `docs/audit/evidence/audit_2_webview.json` | `054D40E018FADCA84F4FA3EFE0762230E31EEE49C843BFD7528033584C78965B` | 원형 보존 |
| `docs/audit/evidence/audit_3_functional_probes.patch` | `65B8D743AA3EBF84C890710BB64AAEB60240E1C1A6F7A6D40CD314CDCA126DFC` | 원형 보존 |
| `docs/audit/evidence/audit_3_webview.json` | `A4D0AF7EF657C315013BBCF500A03743EF8ED0E34C67FE925477128C1AA932FF` | 원형 보존 |
| `docs/audit/evidence/audit_4_browser.json` | `50BC99581413D9AB80062D1FC37C2D751A5619B3CB2282E7BBEA70A2E9DCB7CB` | 원형 보존 |
| `docs/audit/evidence/audit_4_functional_probes.patch` | `E7937C904DFA458011CC94DA60EA2178284AB9710E001A613100D18C3F873827` | 원형 보존 |

---

## 4. `spec.md §18` 잔존 리스크 및 미검증 범위

1. **수용된 잔존 리스크 ([spec.md §18](file:///d:/go/CodeMentor/spec.md#L932-L939)):**
   - **`RISK-01`**: Go `net/http` `http.Header.Set`의 `string` 인자 복사로 API 요청 찰나 Go 힙에 불변 키 사본이 일시 잔존할 수 있음 (`WithDecryptedKey` 창 최소화).
   - **`RISK-02`**: 마스터키 없는 Windows DPAPI 편의성 구조상 동일 사용자 세션 내 상승 권한 메모리 덤프 공격까지 완전히 차단할 수는 없음 (`ADR-002` 고지).
   - **`RISK-03`**: 일부 `openai_compat` 게이트웨이가 `/v1/models`에 `context_length`를 누락할 수 있음 (`specsSource: "partial_api"`, `32,000` 안전 기본값 + `ModelUserOverride` 보정).
   - **`RISK-04`**: 구형 Gemini 모델·타 제공자가 `.docx`/`.xlsx` 네이티브 MIME을 `400`으로 거부할 수 있음 (Pure-Go OOXML 추출 1차 경로 고정).
2. **명시적 미검증 범위:**
   - **비관리자 OS 파일 심볼릭 링크(`os.Symlink`) & `windows/arm64` 실기**: 권한 제약으로 파일 단위 심볼릭 링크 생성은 조기 반환되며(`mklink /J` 디렉터리 Junction 차단은 `-race` 통과), `arm64` 실기 실행 검증은 로컬 `amd64` 환경에서 미실행 상태다(크로스 빌드는 GitHub Actions 릴리스 워크플로에서 수행).
   - **`SEC-F003` 동시 대상 교체 경계(TOCTOU)**: `handoff/store.go` 삭제 경로의 해시 검증 직후 극소 시간 창 동시 파일 교체까지 핸들 단위로 잠그는 검사는 보류 범위다.
   - **실 유료 제공자 API 및 무계측 배포 EXE 전체 수동 E2E**: 본 재감사는 루프백 모의 HTTP/TLS 서버와 격리 앱 상태·WebView2 CDP 계측 호스트를 사용했으며, 실제 상용 키 통신 및 무계측 [bin/CodeMentor.exe](file:///d:/go/CodeMentor/bin/CodeMentor.exe) 전체 수동 E2E는 대상에서 제외된다.
