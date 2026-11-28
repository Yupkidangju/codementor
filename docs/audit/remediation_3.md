# CodeMentor 제3차 감사 시정 및 재감사 보고서 (`v0.3.0`)

**종합 시정 상태:** [제3차 감사 보고서](audit_report_3.md)가 `HOLD` 사유로 지적한 **`SEC-F001`(쓰기 의도·답변 형식 혼동), `IMP-F005`(첨부 준비 전후 토큰 추정 불일치), `DBG-F003`(원격 파일 이름 발급과 세션 저장 공백)** 세 건을 현행 명세(`spec.md`)와 대조해 코드·영구 회귀 테스트·격리 프로브·실제 WebView2 DOM으로 시정 완료했다. 기존 1·2차 11개 반례와 3차 3개 반례(총 **14개 독립 반례 프로브**)가 `-race` 기준 **14/14 PASS**로 통과했고, 기존 감사 보고서·시정 기록·증빙 10개 파일은 모두 원형 SHA-256을 보존했다.

> 작성 일시: `2026-11-29 KST` · 대상 경로: `D:\go\CodeMentor` · 제품 버전: `0.3.0`  
> 최종 빌드 바이너리: `bin\CodeMentor.exe` (`20,848,128` bytes, SHA-256 `3A0A97DC39C1EBF9039D767B6A01EC1740C530C5A93EB29559A1661228DBE363`)  
> 미실행·수용 범위(`spec.md` §18 `RISK-01`~`04`, `SEC-F003` 동시 교체 TOCTOU, 특권 `os.Symlink`, `windows/arm64` 실기, 실 유료 API 통신, 무계측 배포 EXE 전체 수동 E2E)는 §4에 명확히 구분 표기한다. Git 커밋·푸시는 수행하지 않았다.

---

## 1. 감사 지적 대조 및 시정 내역

| ID · 심각도 | `audit_report_3.md` 지적 및 반례 | 명세·코드 대조 및 시정 내역 | 재감사 검증 결과 |
| --- | --- | --- | --- |
| **`SEC-F001`** · Major<br>쓰기 의도·답변 형식 혼동 | `PromptRequestsHandoffWrite`가 문서 주제와 요청 동사를 전체 문장에서 개별 탐색해 `"기존 인계 문서를 읽고, 그 내용을 채팅에 세 줄로 정리해 주세요"`를 쓰기 승인(`true`), `"인계 문서를 작성하세요"`를 거부(`false`)로 오판 | `spec.md` §10.4 정렬 + [modes.go](file:///d:/go/CodeMentor/internal/advisor/modes.go) 전면 개편: ① 코드펜스·인용 제거 후 구두점·한국어 읽기/대조 연결어미(`읽고`, `보고`, `말고`, `대신` 등)·영문 절 경계로 **절(clause) 단위 분할**, ② 절 내 채택 대상(`채팅에`/`대화에`/`화면에`/`here in chat` 등 채팅 전용 출력 vs 명시적 Hand-off 파일 목적지) 분리, ③ `작성하세요`/`하십시오`/`하라` 등 격식 명령 어미 지원 및 모호 동사(`정리`)는 명시적 Hand-off 파일 목적지와 결합 시만 허용, ④ 인계 문서 참조 후 코드 작성/선행 명사 대용(`그 문서`/`update it`) 분리 | 단위 테스트 `TestHandoffAuthorizationClassifierMatrixAndToolGate`(채팅 요약 거부·격식 작성 승인 + `ExecuteTurn` 실제 모델 `Tools` 목록 검증) PASS + **`TestAudit3HandoffIntent` 4/4 PASS** + 1·2차 `SEC-F001` 대조군 유지 PASS |
| **`IMP-F005`** · Major<br>첨부 준비 전후 토큰 불일치 | `EstimateTurnBudget`/`PreviewFileMetaForModel`이 인덱스 원시 크기(`entry.EstimatedToks`)를 써서 `notes.txt`(1,700줄→300줄 절단)를 과대 차단하고 `minutes.docx`(345B ZIP→추출 3,829tok)를 과소 통과시켜 UI·`SendMessage` 판정 불일치 | `spec.md` §10.4·§11.3 정렬 + [router.go](file:///d:/go/CodeMentor/internal/llm/multimodal/router.go) 공용 헬퍼(`buildTextInlinePart`, `buildOfficeExtractedPart`, `EstimateAttachments`, `EstimateSingleAttachment`) 도입: [chat_service.go](file:///d:/go/CodeMentor/internal/app/chat_service.go) `EstimateTurnBudget` 및 [workspace_service.go](file:///d:/go/CodeMentor/internal/app/workspace_service.go) `PreviewFileMetaForModel`이 **원격 업로드 없이** `SendMessage`와 동일한 300줄 텍스트 절단·Pure-Go OOXML 추출·바이너리/원격 미디어 추정치를 계산; [App.svelte](file:///d:/go/CodeMentor/frontend/src/App.svelte)는 첨부/세션 변경 시 구 `serverBudget` 잔존 차단 | `multimodal`·`app` `-race` 테스트(텍스트 절단·압축 DOCX·Gemini `.mp4` 네트워크 `0`회·95% 임계 전후) PASS + **`TestAudit3AttachmentBudget` 3/3 PASS** + 실 WebView2 (`short.txt` `1,153`/`notes.txt` `1,857` 전송 `1`회·`minutes.docx` `3,714` 차단 `0`회) PASS |
| **`DBG-F003`** · Major<br>원격 파일 이름 발급과 영속화 공백 | 배치 업로드 중 첫 파일 `ACTIVE`·둘째 파일 `PROCESSING` 직후 `LoadSession` 조회 시 디스크 `remoteFiles` `0`개였고 `OnRemoteRefsCreated` 영속화 실패도 무시함 | `spec.md` §10.3·§12.3 정렬: [gemini_files.go](file:///d:/go/CodeMentor/internal/llm/multimodal/gemini_files.go) `UploadAndAwaitActiveTracked`(`RemoteRefUpdateFunc`, `ErrRemoteRefPersist`), [router.go](file:///d:/go/CodeMentor/internal/llm/multimodal/router.go) `OnRemoteRefUpdate`, [loop.go](file:///d:/go/CodeMentor/internal/advisor/loop.go) `TurnCallbacks.OnRemoteRefUpdate`, [chat_service.go](file:///d:/go/CodeMentor/internal/app/chat_service.go) 연동 — 서버가 `file.name`을 발급(`PROCESSING` 포함)하자마자 **상태 이벤트 송출 전** 파일 단위로 세션 JSON에 영속화하고 `PROCESSING -> ACTIVE/FAILED` 전이마다 갱신하며, 영속화 실패 시 `ErrRemoteRefPersist`를 중단·전파해 `ERR_SESSION_SAVE_FAILED`(`Retryable: false`)를 발행(단 `PartFileURI`는 `ACTIVE`만 전달) | `multimodal`·`app` `-race` 테스트(`PROCESSING` 중 디스크 2건 조회, `ACTIVE` 전이 반영, 저장 실패 시 `ERR_SESSION_SAVE_FAILED`/`Retryable=false`/채팅 `0`회) PASS + **`TestAudit3ReferencesDuringPreparation` PASS** + 1·2차 `DBG-F003` 프로브 유지 PASS |

---

## 2. 세부 구현 변경점 (관찰된 파일·심볼 기준)

1. **`SEC-F001` — `internal/advisor/modes.go` & `advisor_test.go`**
   - `splitHandoffClauses`, `containsHandoffTopic`, `containsWriteNegation`, `evaluateHandoffClause`로 절 분리·부정·대상-행위 결합 로직을 구조화했다.
   - `reKoWriteDirective`는 격식 명령 어미(`하세요`, `하십시오`, `하시오`, `하라`, `해라`, `해요`)를 포함해 `"인계 문서를 작성하세요."`를 승인하고, `reKoOrganizeDirective`는 `reKoHandoffDest`/`_codementor_handoff`와 함께 쓰인 경우만 파일 쓰기로 인정하며 `reKoChatTarget`/`reEnChatTarget`(`채팅에`, `대화창에`, `in the chat` 등)은 차단한다.
   - `ExecuteTurn` 테스트에서 `"기존 인계 문서를 읽고, 그 내용을 채팅에 세 줄로 정리해 주세요."`는 제공자 `req.Tools`에서 `create_handoff_doc`/`update_handoff_doc`를 제외하고, `"인계 문서를 작성하세요."`는 포함하는 것을 검증했다.

2. **`IMP-F005` — `internal/llm/multimodal/router.go`, `internal/app/{chat_service.go,workspace_service.go}`, `frontend/src/App.svelte`**
   - `prepareAttachments(ctx, req, localOnly)`가 라이브 전송(`localOnly=false`)과 로컬 예산 추정(`localOnly=true`) 모두에서 동일한 `buildTextInlinePart`(최대 300줄·잘림 안내 포함)와 `buildOfficeExtractedPart`(Pure-Go `.docx`/`.xlsx` 추출)를 실행한다. Gemini Files API 대상(`localOnly=true`)은 `FilesClient` 호출 없이 크기 기반 토큰(`EstimateTokens(entry.Kind, entry.SizeBytes, 0)`)만 산출한다.
   - `ChatService.EstimateTurnBudget`은 `EstimateSingleAttachment`를 사용하고, `WorkspaceService.PreviewFileMetaForModel`은 `EstimateAttachments`를 사용해 모델 능력·인라인 바이너리 개수·압축 문서 추출 토큰·300줄 텍스트 절단 토큰이 `SendMessage`와 1:1 일치한다.

3. **`DBG-F003` — `internal/llm/multimodal/gemini_files.go`, `router.go`, `internal/advisor/loop.go`, `internal/app/chat_service.go`**
   - `UploadAndAwaitActiveTracked`가 `uploadFinalize` 응답에서 `file.name`을 받는 즉시(폴링 대기 루프 진입 전 및 `emit(RemoteStateProcessing, ...)` 송출 **직전**) `onRefUpdate(tracked)`를 호출한다. 폴링 타임아웃·HTTP 오류·`PROCESSING -> ACTIVE` 전이·비정상 상태 전이에서도 상태 이벤트 송출 전에 영속화 콜백을 호출하고, 오류 시 `ErrRemoteRefPersist`를 래핑해 반환한다.
   - `context.Canceled`는 폴링 중 HTTP 호출에서 발생해도 사용자 취소가 서버 실패로 왜곡되지 않도록 `tracked` 상태를 유지한 채 반환한다.
   - `ChatService.SendMessage`는 `OnRemoteRefUpdate`에서 `s.persistRemoteRefs(ws.WorkspaceHash(), sessID, []session.RemoteFileRef{ref})`의 반환 오류를 직접 반환하며, `errors.Is(turnErr, multimodal.ErrRemoteRefPersist)`일 때 `ERR_SESSION_SAVE_FAILED`(`Retryable: false`)를 송출한다.

---

## 3. 재감사 실행 기록 및 관측 결과

> [!NOTE]
> 아래 모든 수치는 마지막 코드 수정 이후 직접 실행한 명령·프로브·격리 WebView2 계측에서 관측한 결과다.

### 3.1 본 저장소 전체 빌드·테스트 검증 (`.\build.ps1 -Race`)

- **실행 환경:** `go version go1.27.1 windows/amd64`, `node v24.22.1`, `wails3 v3.1.0`, `C:\LocalDev\tools\mingw64\bin`, `Version metadata: 0.3.0` (`Elapsed: 217.87s`, 종료 코드 `0`)

| 단계 | 관측 결과 |
| --- | --- |
| `npm run check` (`svelte-check`) | `0 errors and 0 warnings` |
| `npm test` (`frontend/scripts/test-markdown.mjs`) | `markdown.ts + DOMPurify(jsdom) verification PASS (43.70ms for tricky fences)` |
| `npm run build` (`vite build --mode production`) | `✓ 1792 modules transformed`, `✓ built in 54.87s` (`wails3` 내 재빌드 `✓ built in 8.59s`) |
| `go vet ./...` | 경고/오류 `0` (종료 코드 `0`) |
| `go test -race -count=1 ./internal/...` | **`10/10` 패키지 PASS, 데이터 경합 `0`건** (`advisor 3.523s`, `app 5.673s`, `handoff 1.849s`, `llm 2.128s`, `llm/catalog 2.288s`, `llm/multimodal 4.827s`, `llm/providers 2.411s`, `secret 1.882s`, `session 1.926s`, `workspace 2.188s`) |
| `wails3 generate bindings` & `wails3 build` | `Processed: 264 Packages, 5 Services, 38 Methods, 8 Enums, 43 Models, 10 Events`; `bin\CodeMentor.exe` (`20,848,128` bytes, SHA-256 `3A0A97DC39C1EBF9039D767B6A01EC1740C530C5A93EB29559A1661228DBE363`, `ProductVersion 0.3.0`, `FileVersion 0.3.0`) |

### 3.2 격리 사본 1·2·3차 전체 반례 프로브 (`14/14 PASS`)

임시 디렉터리에 본 작업본을 복사하고 무수정 원형 패치 3개(`audit_1_functional_probes.patch`, `audit_2_functional_probes.patch`, `audit_3_functional_probes.patch`)를 순차 적용해 `go test -race -count=1 -v -run '^TestAudit' ./internal/advisor ./internal/app`를 실행한 뒤 임시 디렉터리를 삭제했다. (`advisor 2.939s`, `app 3.932s`, 종료 코드 `0`)

| 차수 · 함수명 | 대상 ID | 실제 관측 출력 및 판정 |
| --- | --- | --- |
| **3차 · `TestAudit3HandoffIntent`** | `SEC-F001` | **PASS** (`0.00s`) — `direct_request`: `got=true expected=true`, `explanation_only`: `got=false expected=false`, `chat_summary`: `got=false expected=false`, `formal_request`: `got=true expected=true` |
| **3차 · `TestAudit3AttachmentBudget`** | `IMP-F005` | **PASS** (`0.30s`) — `short.txt`(`bytes=6 preview=1264 usable=2304 blocked=false network=1 terminal=done`), `notes.txt`(`bytes=13600 preview=1969 usable=2304 blocked=false network=1 terminal=done`), `minutes.docx`(`bytes=345 preview=3829 usable=2304 blocked=true network=0 terminal=프롬프트 예상 토큰(3829)이 모델 가용 예산(2304)의 95%를 초과했습니다...`) |
| **3차 · `TestAudit3ReferencesDuringPreparation`** | `DBG-F003` | **PASS** (`0.17s`) — `issued=2 persisted_while_processing=2 persisted_after_cancel=2 provider_chat_or_poll=0` |
| 2차 · `TestAudit2NeutralIntent` | `SEC-F001` | **PASS** (`0.00s`) |
| 2차 · `TestAudit2CancelWhileProcessing` | `DBG-F003` | **PASS** (`0.06s`) — `upload finalizations=1; stream calls=0; cleanup calls=0; returned refs=1; err=context canceled` |
| 2차 · `TestAudit2EmptyRulesPin` | `IMP-F006` | **PASS** (`0.02s`) — `first rules bytes=0; second contains later rule=false` |
| 2차 · `TestAudit2RulesUTF8` | `IMP-F007` | **PASS** (`0.03s`) — `27001`/`35192` 바이트 각 `rule files=1, result valid UTF8=true` |
| 2차 · `TestAudit2DeleteWhenPreferencesUnreadable` | `XPF-F002` | **PASS** (`0.08s`) — `delete success=false, session preserved=true` |
| 2차 · `TestAudit2PartialStreamAndSaveFailure` | `DBG-F005` | **PASS** (`0.09s`) |
| 1차 · `TestAuditInterruptedAfterFirstDelta` | `DBG-F001` | **PASS** (`0.00s`) — `delta chars=13; returned chars=13; cancelled=true` |
| 1차 · `TestAuditProjectMapCount` | `IMP-F001` | **PASS** (`0.02s`) — `map=1084 composed=3702 reportedArithmetic=4786 usable=3980 providerCalls=1 err=<nil>` |
| 1차 · `TestAuditRemoteRefOnTurnError` | `DBG-F003` | **PASS** (`0.02s`) — `upload finalizations=1; stream calls=1; cleanup calls=0; returned refs=1` |
| 1차 · `TestAuditRefreshAfterNewFile` | `IMP-F003` | **PASS** (`0.03s`) — `tree entries after refresh=1, search matches=1, files after reopen=1` |
| 1차 · `TestAuditServiceStreamOutcomes` | `DBG-F002` | **PASS** (`0.22s`) — `overload=false` & `overload=true` 모두 PASS |

### 3.3 실제 Microsoft Edge WebView2 DOM 재감사 (첨부 예산 + 회귀 대조군)

배포용 `frontend/dist`와 동일한 Wails 백엔드 서비스를 포함하는 격리 테스트 호스트(`CM_AUDIT_WV2_USERDATA`, `--remote-debugging-port`)에 `short.txt`(6B), `notes.txt`(1,700줄·13,600B), `minutes.docx`(압축 ZIP `324B`), `long_profile`(12KB), `AGENTS.md` 및 루프백 OpenAI 호환 서버를 연결해 실 화면 인터랙션을 검증했다(`inputTokenLimit: 8000`, `outputTokenLimit: 4096`, 가용 예산 `2,304`).

| 검증 항목 | `audit_3_webview.json` (시정 전) | 시정 후 실 WebView2 DOM 관측값 |
| --- | --- | --- |
| **`notes.txt` (`1,700`줄, `13,600B`) 첨부** (`IMP-F005`) | 미터 `5,078 / 2,304` · 전송 버튼 `disabled: true` (서버는 `300`줄 절단 허용) | 미터 **`1,857 / 2,304`** · 전송 버튼 **`disabled: false`** · 클릭 시 루프백 제공자 요청 `1`회 정상 완료 |
| **`minutes.docx` (압축 `.docx`) 첨부** (`IMP-F005`) | 미터 `1,286 / 2,304` · 전송 버튼 `disabled: false` (클릭 후 서버 `3,767` 거절) | 미터 **`3,714 / 2,304`** · `.budget-block-msg` 경고 표시 · 전송 버튼 **`disabled: true`** · 클릭 시 제공자 요청 **`0`**회 |
| **`short.txt` (`6B`) 첨부** (`IMP-F005` 대조군) | 미기록(서비스 기준 허용) | 미터 **`1,153 / 2,304`** · **`disabled: false`** · 루프백 제공자 요청 `1`회 완료 |
| **무첨부 프로파일 95% 전환** | `longProfile`: `4,614 / 2,304` (`disabled: true`), `shortProfile`: `1,188 / 2,304` (`disabled: false`) | `longProfile`: **`4,556 / 2,304`** (`disabled: true`, 클릭 시 요청 `0`회), `builtin_default`: **`1,139 / 2,304`** (`disabled: false`) |
| **Mermaid·KaTeX·창 크기 회귀 대조** | `labels: ["Start","Finish"]`, `residualScratch: 0`, `katex: 1`, `msqrt: 1` | `mermaidSvgCount: 1` (`"Start"`/`"Finish"`), `orphanSvgs: 0`, `katexHtmlSvgPaths: 2`, `katexMathmlMsqrt: 1`, `420×680`·`360×540`(`344×501`) 가로 넘침 `0` |

### 3.4 기존 감사 보고서 및 증빙 파일 무결성 확인

| 파일 경로 | SHA-256 (시정 완료 후 재확인) | 상태 |
| --- | --- | --- |
| `docs/audit/audit_report_1.md` | `0FA1BF5599C1C3C49CAA09C8D0BE396C38769E9AE525ECCB012E63C380BCDAE8` | 원형 보존 |
| `docs/audit/audit_report_2.md` | `8EED2C98691242A84013F21DC6CF2B38C4543EC4FB934DABF0C46C06174028F7` | 원형 보존 |
| `docs/audit/audit_report_3.md` | `44F3653D68CCF681F6302B927E496A9AAB2C2B9DA3D3BE708716D681F53A7045` | 원형 보존 |
| `docs/audit/remediation_1.md` | `BF1B15B925F5474D3E5D53A3C54D3D4160CBDE0A842E307B4D81A27698ECF1A1` | 원형 보존 |
| `docs/audit/remediation_2.md` | `B67EF5664928E2E5611ADC5E0622CACBBA3F1155C831B6056BBC99BFCD5A8C57` | 원형 보존 |
| `docs/audit/evidence/audit_1_functional_probes.patch` | `FE17C179DEAE9750E1709216E26CBC4371222283EECEABDD5A48A57585A919D6` | 원형 보존 |
| `docs/audit/evidence/audit_2_functional_probes.patch` | `D85F1DFC41D5DF89034E51D5028250107263B9A6FB6252F95D930E77AD249232` | 원형 보존 |
| `docs/audit/evidence/audit_2_webview.json` | `054D40E018FADCA84F4FA3EFE0762230E31EEE49C843BFD7528033584C78965B` | 원형 보존 |
| `docs/audit/evidence/audit_3_functional_probes.patch` | `65B8D743AA3EBF84C890710BB64AAEB60240E1C1A6F7A6D40CD314CDCA126DFC` | 원형 보존 |
| `docs/audit/evidence/audit_3_webview.json` | `A4D0AF7EF657C315013BBCF500A03743EF8ED0E34C67FE925477128C1AA932FF` | 원형 보존 |

---

## 4. `spec.md §18 RISK-01~04` 참조 바로잡기 및 잔여 검증 범위

1. **`spec.md` §18 `RISK-01`~`RISK-04` 원래 정의 정정 (`audit_report_3.md` 문서 정합성 지적 해소)**
   - 앞선 [remediation_2.md](remediation_2.md) §4는 `RISK-01`~`RISK-04` 내용을 48시간 TTL·`.git/HEAD`·클립보드 등으로 잘못 요약했으나, 원형 보존 원칙에 따라 `remediation_2.md`는 수정하지 않고 본 기록에서 [spec.md §18](file:///d:/go/CodeMentor/spec.md#L918-L925) 원문 정의대로 바로잡는다:
     - **`RISK-01`**: Go `net/http` `http.Header.Set`의 `string` 인자 복사로 API 호출 찰나 Go 힙에 불변 키 사본이 일시 잔존할 수 있음 (`WithDecryptedKey` 창 최소화로 완화).
     - **`RISK-02`**: 마스터키 없는 편의성 구조상 동일 Windows 사용자 세션 내 상승 권한 디버거/악성코드의 메모리 덤프 공격까지 완전히 차단하지는 못함 (`ADR-002` 고지).
     - **`RISK-03`**: 일부 `openai_compat` 게이트웨이가 `/v1/models` 응답에 `context_length`를 누락할 수 있음 (`specsSource: "partial_api"`, `32,000` 안전 기본값 + `ModelUserOverride` 보정).
     - **`RISK-04`**: 구형 Gemini 모델·타 제공자가 `.docx`/`.xlsx` 네이티브 MIME을 `400`으로 거부할 수 있음 (Pure-Go OOXML 추출 1차 경로 고정으로 완화).
   - 이번 3차 감사의 세 결함(`SEC-F001`, `IMP-F005`, `DBG-F003`)은 모두 코드·명세·회귀 테스트로 시정 완료했으며 기존 수용 리스크로 보류하지 않았다.
2. **남은 미검증·수동 게이트:**
   - **비관리자 OS 파일 심볼릭 링크(`os.Symlink`) & `windows/arm64` 실기**: 권한 제약으로 파일 단위 심볼릭 링크 생성은 조기 반환되며(`mklink /J` 디렉터리 Junction 차단은 `-race` 통과), `arm64` 실기 검증은 미실행 상태다.
   - **`SEC-F003` 동시 대상 교체 경계(TOCTOU)**: `handoff/store.go` 삭제 경로의 해시 확인 직후 극소 시간 창 동시 파일 교체까지 핸들 단위로 잠그는 검사는 보류 범위다.
   - **실 유료 제공자 API 및 무계측 배포 EXE 직접 수동 E2E**: 본 검증은 루프백 모의 HTTP/TLS 서버와 격리 앱 상태·WebView2 CDP 계측 호스트를 사용했으며, 실제 상용 키 통신과 디버그 플래그 없는 [bin/CodeMentor.exe](file:///d:/go/CodeMentor/bin/CodeMentor.exe) 전체 수동 시각/키보드 검증은 사용자 환경에 남는다.
