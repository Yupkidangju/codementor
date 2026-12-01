# Sub Audit Report

## 1. Audit Metadata

- Audit Turn — 1, A01
- Perspective — 제공자 계약, 실제 파일을 읽는 분석 루프, 스트림·예산·실패 상태와 저장 결과
- User Goal — “/$multi-audit 좀 더 철저하게 모든 구현된 부분의 실동작을 검증하여 ai를 통한 분석 및 내용출력, 아웃풋을 저장하는 기능등을 정상적으로 잘 사용할수 있는지 감사.”
- Audit Basis — Standard-backed
- Standard Path — `D:\go\CodeMentor\AI_AUDIT_DOC_STANDARD.md`. 루트 `AGENTS.md`와 멀티 감사 원본 보고서 계약을 적용했다.
- 기준 시점 — 2026-12-01 22:28 KST. Windows amd64, Go 1.27.1. HEAD `3dc0b7bc1747e7e3f439478e579320edbdad6f5e`에서 수정 내역이 있는 작업 트리를 복사했다. 원본 `internal/`의 121개 파일과 실행 사본의 대응 파일 SHA-256이 모두 일치했다.

## 2. Assigned Scope

워크스페이스 열기 → 모델 목록 조회·저장 → 예산 사전 검사 → 실제 `ChatService.SendMessage` → 제공자별 HTTPS/SSE 어댑터 → `read_file` 결과를 실은 후속 HTTP 요청 → 스트리밍 이벤트 → 별도의 저장소 인스턴스에서 세션 읽기 → 답변으로 Markdown 인계 문서 생성·디스크 재개방을 검사했다. 정상 종료, 연결 종료, 출력 한도 도달, 응답 차단, 이벤트 중간 데이터 누락을 구분했다. 원본 파일의 비수정과 읽은 줄의 증거가 답변에 이어지는지도 확인했다.

## 3. Excluded and Uninspected Scope

제공자 서버는 루프백 TLS에서 실행한 결정적 응답기로 대체했다. 실제 신경망의 추론 품질, 상용 계정 권한·요금·배포 모델, 실제 API 키, 외부 검색 서비스 운영 상태, 오디오·비디오의 서버 측 해석은 미검증이다. 공급자 계약은 공개 1차 문서를 조회했다. 앱의 빌드·GUI·시스템 저장 대화상자, PDF·DOCX·이미지 출력과 실물 디스플레이도 이 관점에서 직접 실행하지 않았다. 창에 글자가 그려지는 과정은 이벤트 소비 소스만 확인했다. 실제 사용자 데이터, 사용자 설정, 의존성·벤더 소스, 다른 감사보고서는 조사 대상에서 제외했다.

## 4. Evidence Examined

- 제품 계약 — `spec.md:34`, `:95`, `:322`, `:333`, `:370`, `:374`, `:854`, `:917`, `:925`, `:980`. `README.md:24`와 `DESIGN_DECISIONS.md:48`, `:100`에서 동적 카탈로그, 턴별 추론 및 도구 사용 계약을 대조했다.
- 구현 — `internal/app/{bootstrap,config_secret_service,chat_service,events,handoff_service}.go`, `internal/advisor/{loop,modes}.go`, `internal/llm/{providers,catalog}/`의 세 어댑터와 테스트, `internal/llm/multimodal/token_estimator.go`, `internal/session/session_store.go`, `frontend/src/App.svelte`, `frontend/src/components/MessageItem.svelte`. 워크스페이스 조회와 인계 문서 저장은 각각 제품의 실제 서비스와 저장소를 경유했다.
- 실행 사본 — `C:\Users\temp\AppData\Local\Temp\codementor-a01-cfe00865467242acbc2f6eaea9ff2cca`. 독립 관찰용 `internal/app/a01_wire_test.go`의 SHA-256은 `4D3909EE739F723BA89064AFE8B4170497E081741788FC4E9E5A2E90C997D719`이다. 해당 파일은 운영 저장소에 추가하지 않았다. 각 실행은 Go 테스트가 생성한 별도 설정·프로젝트 폴더에만 파일을 저장했다.
- 독립 시나리오 24개가 각 관찰값과 일치했다. 아래 명령의 성공은 현재 현상 재현을 뜻한다. 수정본에서는 결함 재현 사례의 기대값을 교정한 후 다시 검증해야 한다.

```powershell
Set-Location -LiteralPath 'C:\Users\temp\AppData\Local\Temp\codementor-a01-cfe00865467242acbc2f6eaea9ff2cca'
$env:GOMAXPROCS='1'
$env:GOFLAGS='-p=1'
$env:GOPROXY='off'
go test -count=1 -run '^TestAuditA01(Wire|DocumentedProtocols)$' -v ./internal/app
```

| 실행 / 근거 | 관찰 |
| --- | --- |
| `grounded`, Gemini·Anthropic·OpenAI 호환 각각 두 번 | 모델 카탈로그를 조회하고 실제 워크스페이스의 `policy.go`를 열었다. 첫 요청에 원문 상수 내용이 없고 `read_file` 스키마가 있음을 단언했다. 후속 요청에서 실제 도구 응답의 `L2-L2`와 `const AuditValue = N`만 읽어 두 조각으로 결과를 반환했다. |
| 입력 변경 및 원본·산출물 대조 | 같은 열린 폴더에서 입력값을 17에서 43으로 바꾸고 새 세션을 만들었다. 세 제공자 각각에서 `value=17 double=34` → `value=43 double=86`. 실행별 HTTP POST 2회, 단일 도구 기록, 같은 이벤트 run ID, 스트림 결합값, 저장 세션 본문, 다시 연 Markdown 본문, 원본 파일 바이트가 모두 일치했다. Anthropic 정상 예시는 제품이 읽을 수 있는 불리언 카탈로그·기본 추론을 사용했다. |
| `eof`, 3종 | 텍스트 `start` 직후 정상 종료 신호 없이 연결을 닫으면 세 종류 모두 `ERR_CHAT_RUN`과 저장 상태 `error`를 남기고 수신한 본문을 보존했다. |
| 저장·예산 회귀 대조 | 기존 21개 상위 테스트도 패키지 4개에서 재실행해 통과했다. 카탈로그 페이지 처리 및 명시적 false, 제공자 스트림·토큰·멀티모달 도구 결과, 첨부/예산 경계, 폴백, 취소, 부분 답변 저장, 세션 저장 실패, 프롬프트 전환, 검색·스킬 연동을 포함한다. |

기존 회귀의 같은 조건을 재현하려면 위 환경에서 다음 명령을 실행한다.

```powershell
go test -count=1 -run 'Test(GeminiPaginationAndHeaderAuth|AnthropicAndOpenAIDiscovery|AnthropicCapabilitiesExplicitFalseRespected|GeminiStreamToolCallAndMIMEError|AnthropicAndOpenAIStreamingAndToolCalls|SSEStreamErrorEventsAndUnexpectedEOF|MultimodalToolResultSerializationAllProviders|GeminiBuildPayloadSanitizesToolSchemas|EstimateTurnBudgetParityWithSendMessage|EstimateAndPreviewBudgetMatchSendMessageAcrossEdgeCases|PromptProfileCRUDAndLiveMidSessionSwitch|SendMessageFinalSaveFailureEmitsSaveFailedWithoutDone|CompoundStreamAndSaveFailureEmitsSaveFailed|LivePDFReplacementAndModelSwitchAttachmentErrorGating|SearchServiceAndChatIntegration|SkillServiceAndChatIntegration|AdvisorToolLoopAndMediaPrivacy|AdvisorToolCapAndCancelAndNativeOfficeFallback|PrefixPinningAutoHandoffAndAdaptiveReasoning|PartialAssistantAndRemoteRefsPreservedOnCancelOrError|AdvisorSearchTextRegexContextAndListDirNewDocs)$' -v ./internal/llm/catalog ./internal/llm/providers ./internal/advisor ./internal/app
```

기본 캐시 접근 제한과 별도 콜드 캐시의 Windows 메모리 부족으로 초기 실행이 실패했다. 승인된 기본 캐시, `GOMAXPROCS=1`, `GOFLAGS=-p=1`으로 다시 실행해 위 결과를 얻었다. 독립 하네스 초안의 Go 구문 오류는 임시 파일에서 수정했다. 제품 코드 및 테스트에는 변경이 없다.

## 5. Findings

### [A01-F001] Anthropic의 공식 모델 목록 형식에서 조회 전체가 실패한다

- Pass / Area / Pattern — Implementation, API 카탈로그 역직렬화, 외부 계약 호환성.
- Severity / Status / Confidence / Owner — Major / Confirmed · Needs Fix / 높음 / Coder.
- Expected Basis — 모델의 기능 필드를 동적으로 반영하는 `spec.md:336`. Anthropic은 `capabilities.thinking`을 `supported`와 세부 지원 종류를 담은 객체로 문서화한다. [Anthropic List Models](https://platform.claude.com/docs/en/api/models/list)
- Evidence / Actual — `internal/llm/catalog/anthropic_catalog.go:34`의 형식은 `*bool`이고 `:70`에서 전체 응답을 한 번에 해석한다. `TestAuditA01DocumentedProtocols/anthropic-catalog`에서 `{"data":[{"id":"wire-a01","capabilities":{"thinking":{"supported":true}}}]}`와 동일한 핵심 구조를 가진 HTTP 200 응답이 모델 0개 및 `cannot unmarshal object ... capabilities.thinking of type bool`로 종료했다. 불리언 예시를 쓰는 기존 테스트와 정상 대조군은 통과했다.
- Impact — 이 형식을 포함한 모델 목록으로 신규 사용자가 모델을 조회·선택하는 흐름이 중단된다. 기존 캐시가 있는 환경은 이 재현에서 조사하지 않았다.
- Suggested Action / Re-audit — 공식 객체와 기존 호환 게이트웨이의 불리언을 구분해 해석하고 `image_input.supported`, `pdf_input.supported` 등도 실제 필드에서 반영한다. 공식 객체, 필드 누락, 기존 true/false와 혼합된 다중 모델 목록에서 모든 유효 항목의 캐시·선택·답변까지 재검증한다.

### [A01-F002] Anthropic 추론을 사용한 파일 읽기 후 서명된 블록이 다음 요청에서 사라진다

- Pass / Area / Pattern — Implementation, 도구·추론 프로토콜 왕복, 제공자 전용 메타데이터 보존.
- Severity / Status / Confidence / Owner — Major / Confirmed · Needs Fix / 높음 / Coder.
- Expected Basis — `spec.md:377`의 확장 추론과 파일 탐색 계약. 도구 결과를 보낼 때 직전 assistant의 thinking과 서명, 블록 순서를 보존해야 한다. [Anthropic thinking in tool workflows](https://platform.claude.com/docs/en/build-with-claude/thinking-tool-workflows)
- Evidence / Actual — `internal/llm/providers/anthropic.go:275`의 파서는 thinking의 표시 문자열을 읽지만 signature delta를 보존하지 않는다. `internal/advisor/loop.go:547`의 후속 assistant 메시지와 Anthropic payload 작성기 `internal/llm/providers/anthropic.go:125`는 텍스트·도구 호출을 구성한다. `TestAuditA01DocumentedProtocols/anthropic-signed-tool`에서 확장 추론·서명 블록과 `read_file`을 순서대로 제공했다. 두 번째 POST에는 실제 읽기 결과와 tool_use가 있었지만 직전 서명이 없어 준수 검사기가 400을 반환했다. 저장된 것은 tool read 1건과 오류 상태의 부분 메시지였다.
- Impact — 지원 모델에서 파일을 읽은 뒤 그 근거를 분석하여 답하는 경로가 거절될 수 있다. 확인된 바이트 누락과 공식 계약 불일치에 대한 판정이다. 공급자 서버의 실제 오류 문구와 모든 모델·계정별 동작은 미확인이다.
- Suggested Action / Re-audit — 해당 계산 턴의 제공자 원본 블록을 순서와 서명까지 보존하여 도구 결과와 함께 재전송한다. 기본 추론 대조군과 signed 및 redacted 블록, 복수 도구를 포함한 후속 요청이 모두 끝까지 완료되는지 검증한다.

### [A01-F003] OpenAI o-series와 호환되지 않는 출력 한도 필드를 항상 전송한다

- Pass / Area / Pattern — Implementation, OpenAI 호환 요청 직렬화, 모델별 필드 계약.
- Severity / Status / Confidence / Owner — Major / Confirmed · Needs Fix / 높음 / Coder.
- Expected Basis — OpenAI 호환 모델의 동적 선택·분석과 출력 한도 적용. Chat Completions 문서는 o-series에서 `max_tokens`를 지원하지 않으며 `max_completion_tokens`를 제공한다. [OpenAI Create Chat Completion](https://developers.openai.com/api/reference/resources/chat/subresources/completions/methods/create)
- Evidence / Actual — `internal/advisor/loop.go:828`에서 전달한 양의 한도를 `internal/llm/providers/openai_compat.go:242`가 `max_tokens`로만 전송한다. `TestAuditA01DocumentedProtocols/openai-output-field`에서 기본 프로파일이 `max_tokens=4096`만 보내자 호환성 검사기가 HTTP 400을 반환했다. POST 1회, `ERR_CHAT_RUN`, 저장된 assistant 답변 0개. 같은 클라이언트의 기존 필드 허용 서버에서는 실제 답변이 생성됐다.
- Impact — 이 필드를 거부하는 OpenAI 모델 및 게이트웨이에서 단순한 텍스트 요청도 실패한다. 모든 OpenAI 호환 서버의 실패를 뜻하지 않는다.
- Suggested Action / Re-audit — 최신 필드와 구형 게이트웨이의 필드를 모델·엔드포인트 계약에 맞게 선택한다. 명확한 지원 불가 응답에 한정한 적응 처리도 가능하다. 두 종류의 서버에 동일한 출력 상한을 전달하고 첫 텍스트·파일 도구 세션 모두 완료되는지 검증한다.

### [A01-F004] Anthropic의 실제 출력 한도가 사용자가 저장한 상한을 넘어선다

- Pass / Area / Pattern — Implementation, 사용자 모델 사양 및 추론 예산 일치성.
- Severity / Status / Confidence / Owner — Major / Confirmed · Needs Fix / 높음 / Coder.
- Expected Basis — `spec.md:983`은 override를 effectiveOutputLimit 계산의 최우선 값으로 정한다. Anthropic 모델 목록의 `max_tokens`도 요청에 지정할 수 있는 최대값으로 정의된다. [Anthropic List Models](https://platform.claude.com/docs/en/api/models/list)
- Evidence / Actual — `internal/llm/multimodal/token_estimator.go:53` 및 `internal/advisor/loop.go:828`은 한도를 전달하지만, `internal/llm/providers/anthropic.go:232` 및 `:237`이 high 추론에 12,000을 할당하고 출력 한도를 16,096으로 높인다. `TestAuditA01Wire/anthropic/budget`에서 입력 예산은 통과했고 원래 1,024인 요청 상한을 서버가 초과로 거부했다. `budget-default`에서 같은 모델·한도의 요청은 정확히 1,024를 보내고 성공했다.
- Impact — 추론 단계만 바꾸어도 출력 상한을 지키는 모델에서 답변 생성이 실패한다. 더 큰 상한을 허용하는 서버에 전달되는 요청 한도도 사용자가 저장한 값과 달라진다. 청구액이나 실제 소모 토큰은 측정하지 않았다.
- Suggested Action / Re-audit — 모델·사용자 상한 안에서만 추론과 가시 답변 예산을 나누고, 가능한 조합이 없으면 전송 전 설명한다. `default/minimal/high/xhigh`와 작은·큰 override 및 조회된 모델 한도에서 outbound request를 검사한다.

### [A01-F005] 제공자의 출력 한도·차단 종료가 저장 후 정상 완료 상태로 보인다

- Pass / Area / Pattern — Debug, 답변 완료·장기 저장·인계, 종료 사유 보존.
- Severity / Status / Confidence / Owner — Major / Confirmed · Needs Fix / 높음 / Coder.
- Expected Basis — `spec.md:925`는 종료 사유를 노출한다. 사용자에게 인계될 분석의 끝이 잘렸거나 결과가 전혀 없으면 저장 후에도 이를 판별할 수 있어야 한다는 데이터 정합성 기준을 적용했다.
- Evidence / Actual — `internal/advisor/loop.go:540`이 받은 사유를 `internal/app/chat_service.go:875`에서 상태 `complete`로 저장한다. `:899`의 done 이벤트에는 사유가 있지만 `frontend/src/App.svelte:553`은 이를 처리하지 않고 세션을 다시 읽는다. `internal/session/session_store.go:136`의 메시지에 finishReason 필드가 없다. `TestAuditA01Wire/.../capped`에서 Gemini `MAX_TOKENS`, Anthropic `max_tokens`, OpenAI 호환 `length`가 모두 `content="start"`, `status=complete`, `handoffEligible=true`가 됐다. `gemini/empty`의 `SAFETY`는 본문이 빈 `complete` 행이며 `handoffEligible=false`였다. 보통 EOF에서는 세 어댑터 모두 오류·부분 본문을 정상 보존했다.
- Impact — 잘린 분석을 받은 사실을 다시 연 대화나 `DraftHandoffFromSession`에서 확인할 근거가 사라진다. 빈 출력의 차단 사유도 사용자에게 전달되지 않는다.
- Suggested Action / Re-audit — 공급자 종료 사유와 본문의 완결 여부를 세션 모델·UI·내보내기에 일관되게 전달한다. 부분 본문은 보존한다. 세 제공자의 제한 종료·정상 종료, 차단·취소·오류를 각각 발생시켜 다시 연 세션과 내보낸 문서에서 구분되는지 확인한다.

### [A01-F006] 표준 SSE 다중 행 이벤트의 본문 일부가 조용히 빠진 채 저장된다

- Pass / Area / Pattern — Debug, 스트리밍 프레이밍 및 산출물 무결성.
- Severity / Status / Confidence / Owner — Major / Confirmed · Needs Fix / 높음 / Coder.
- Expected Basis — 하나의 SSE 이벤트는 빈 행 전까지 여러 `data:` 값을 개행으로 이어서 해석한다. JSON의 여는 중괄호 뒤 개행은 유효한 공백이다. [WHATWG HTML, Interpreting an event stream](https://html.spec.whatwg.org/multipage/server-sent-events.html#event-stream-interpretation)
- Evidence / Actual — `internal/llm/providers/gemini.go:545`, `anthropic.go:358`, `openai_compat.go:358`은 행마다 JSON 해석을 시도한 뒤 오류를 무시한다. 세 공급자에서 순서대로 `start`, `MIDDLE`, `end`를 보냈다. `singleline`에서는 `startMIDDLEend`를 저장했다. `multiline`에서 중간 이벤트만 `data: {`와 `data: "…":…}`로 분할하자 모두 `startend`로 저장하고 `complete`를 발행했다. 실제 잘못된 JSON을 쓰는 `malformed` 대조군에서도 같은 누락·완료가 발생했다.
- Impact — 중간에 누락된 문구 외에 두 산출물이 동일하므로 사용자는 분석의 조건·수치가 빠졌는지 저장된 답변만으로 알아차리기 어렵다. 생산 호스팅 서버가 보통 이 형태를 사용하는 빈도는 확인하지 않았다.
- Suggested Action / Re-audit — SSE 이벤트 단위로 데이터를 합친 뒤 JSON을 해석한다. 완결된 data 이벤트 자체의 JSON이 잘못되면 수신한 부분과 오류를 보존한다. 세 어댑터에서 같은 JSON의 단일·복수 행 결과가 바이트 단위로 같고 손상된 JSON은 오류를 표시하는지 저장 결과까지 검증한다.

## 6. Uncertainties and Clarifications Needed

- 외부 제공자에서는 신경망이 어떤 도구를 선택할지, 한국어 자연어 답변의 정확도와 품질, 계정별 차이가 남는다. 실제 전송 계약·저장 결과와 별도 검증해야 한다.
- 공급자 한도 도달 시 제품이 표시할 상태 이름과 부분 산출물 인계의 문구는 설계 선택이다. 위 F005는 종료 사유를 영구히 잃는 관찰에 근거한다.
- Pass 3에서 정상 `read_file` 경로의 원본 바이트 보존, 현재 파일·행과 출처의 일치, 맡은 회귀 범위를 확인했다. 전체 보안 경계, 권한 돌파나 공격 상황의 보증은 이 보고서 범위 밖이다. 확인된 Accepted Risk는 없다.
- 세 제공자의 단순 어댑터 정상 대조와 공개 계약 불일치 사례가 동시에 재현됐다. 제공자별 입력 형식 및 종결 조건이 달라 발생한 결과로서 상충하지 않는다.

## 7. Perspective Decision

**HOLD.** 결정적 제공자에서 변경된 파일 값이 분석 결과와 저장된 인계 문서까지 전달되는 경로는 검증했다. 공식 카탈로그 및 추론 도구 계약, 일부 모델의 출력 한도, SSE 파싱과 완료 상태에서 Major 6건이 재현됐다. 배포 판정 전 F001–F006의 원본·사후 자료를 대조하고, 적어도 계산 근거·종료 사유·저장 본문이 실제 사용하는 제공 경로에서 일치하는지 재확인해야 한다.

재현·수정 인계의 통합 경로는 `D:\go\CodeMentor\docs\multi_audit\1\final_audit_report_1.md`이다. 이 관점의 재검증은 위 하네스의 대조군을 보존하고, 결함 사례는 수정된 정상 동작으로 기대값을 바꾸어 진행한다.
