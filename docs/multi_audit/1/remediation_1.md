# CodeMentor 멀티 감사 1회 시정 조치 및 재검증 보고서 (`remediation_1.md`)

- **작성 일시**: 2026-12-02 (KST)
- **대상 보고서**: [`docs/multi_audit/1/final_audit_report_1.md`](file:///d:/go/CodeMentor/docs/multi_audit/1/final_audit_report_1.md) (`FIN-F001`~`FIN-F018`, `A04-F004`)
- **기존 감사 문서 무결성**: 기존 [`docs/audit/`](file:///d:/go/CodeMentor/docs/audit) 및 [`docs/multi_audit/1/`](file:///d:/go/CodeMentor/docs/multi_audit/1) 기존 파일 수정·삭제 `0`건 (`git status --short` 기준 변경 없음)
- **최종 빌드 산출물**: [`bin/CodeMentor.exe`](file:///d:/go/CodeMentor/bin/CodeMentor.exe) (`24,331,264 bytes`, `2026-12-02 00:07:58`)
  - **시정 전 SHA-256**: `63992B16BA891EB54439B8D4644A4E93B1076329E4BAA6662E90961FD290E154`
  - **시정 후 SHA-256**: `13A5BEBAF31407E0041227D0F71DB3149C471513C53A2EBC70052E320BD99B0A`

---

## 1. 계약 및 프로젝트 문서 선행 갱신

| 문서 | 갱신 내용 | 근거 항목 |
| --- | --- | --- |
| [`spec.md`](file:///d:/go/CodeMentor/spec.md) | `SessionStore.Update` 필드 병합, Hand-off 수정/삭제 원자성 및 동날 차순위 슬러그 제안, 스킬 스테이징 교체, `ChatMessage.FinishReason` 및 `truncated`/`blocked` 상태·배지·Hand-off 불완전 경고, WHATWG 다중 `data:` SSE, Anthropic 객체형 `capabilities` 및 Extended Thinking 한도 사전 검사(`ErrThinkingExceedsOutputLimit`), OpenAI `max_completion_tokens`, XLSX 미계산 수식 표기, 중첩 `.gitignore` 전수 적용, `read_file` 정확한 전체 줄 수/하한(`TotalLinesKnown`), 내보내기 중첩 차트·수식 OMML/Unicode·Shadow DOM 측정·제목 중복 억제, PDF 폭/행렬 단어 경계 및 40자 미만 안내 반영 | `FIN-F001`~`FIN-F018`, `A04-F004` |
| [`README.md`](file:///d:/go/CodeMentor/README.md) | `.gitignore` 중첩 하위 디렉터리 규칙 지원 및 주요 기능·안전성 요약 동기화 | `FIN-F016` |
| [`CHANGELOG.md`](file:///d:/go/CodeMentor/CHANGELOG.md) | `[Unreleased]` 절에 멀티 감사 1회(`FIN-F001`~`FIN-F018`, `A04-F004`) 시정 내역 기록 | 전체 |
| [`frontend/bindings/`](file:///d:/go/CodeMentor/frontend/bindings) | `wails3 generate bindings -clean=true -ts -i` 재생성(`Processed: 282 Packages, 10 Services, 85 Methods, 13 Enums, 90 Models, 17 Events in 6.8880243s`, 경고 `0`건)으로 `finishReason`, `mathTex`, `mathDisplay`, `totalLinesKnown` 계약 동기화 | `FIN-F004`, `FIN-F012`, `FIN-F015` |

---

## 2. 지적 항목별 검증·원인·수정 및 회귀 테스트

### 데이터·완료 상태 (Critical 1, Major 4)

| ID / 심각도 | 검증 결과 및 근본 원인 | 수정 내용 | 상시 회귀 테스트 | 상태 |
| --- | --- | --- | --- | --- |
| **`FIN-F001`**<br>Critical | `CleanupRemoteFiles`·`RenameSession`·`DeleteSession`·`SendMessage` 완료 경로가 세션 전체를 덮어쓰고 삭제 중 레이스 시 삭제된 세션을 부활시킬 수 있었음 | [`SessionStore.Update`](file:///d:/go/CodeMentor/internal/session/session_store.go#L334) 잠금 내 최신 상태 읽기·삭제(`os.ErrNotExist`) 방어 병합 도입; HTTP 원격 파일 삭제는 잠금 밖에서 수행 후 해당 `RemoteFiles` 상태만 병합 ([`chat_service.go`](file:///d:/go/CodeMentor/internal/app/chat_service.go)) | [`TestCleanupRemoteFilesConcurrentSendAndDeleteRaceSafety`](file:///d:/go/CodeMentor/internal/app/multi_audit_regression_test.go#L23) | Closed |
| **`FIN-F002`**<br>Major | `handoff.Store.Update` 및 삭제가 디스크 변경 후 `handoff_registry.json` 저장 실패 시 파일과 레지스트리를 불일치 상태로 방치 | `Update` 실패 시 이전 디스크 바이트 역복구(생성 실패 시 삭제), `DeleteWithOptions` 시 `.delete-*` 임시 이동 후 레지스트리 성공 시 최종 삭제·실패 시 원복 ([`handoff/store.go`](file:///d:/go/CodeMentor/internal/handoff/store.go#L452)) | [`TestUpdateAndDeleteRollbackOnRegistrySaveFailure`](file:///d:/go/CodeMentor/internal/handoff/handoff_test.go#L403) | Closed |
| **`FIN-F003`**<br>Major | `skills.Store.SaveDraft`가 기존 활성 스킬 덮어쓰기 중 리소스 디렉터리 충돌 시 본문 일부만 교체된 반쪽 활성 상태를 남김 | 대소문자 무구분 초안 내 경로 충돌 사전 거부 및 `os.Root` 내부 `.stage-*` / `.backup-*` 원자 교체 구현 ([`skills/store.go`](file:///d:/go/CodeMentor/internal/skills/store.go#L512)) | [`TestSaveDraftAtomicOverwritePreservesPriorLiveSkillOnResourceCollision`](file:///d:/go/CodeMentor/internal/skills/skills_test.go#L471) | Closed |
| **`FIN-F004`**<br>Major | `MAX_TOKENS`/`length`/차단 종료 시 `complete`와 `HandoffEligible=true`로 저장되어 빈/잘린 답변이 정상 완료로 오인됨 | `ChatMessage.FinishReason` 영속화, `classifyFinishOutcome`으로 `truncated`/`blocked` 분리 및 `HandoffEligible=false`, [`MessageItem.svelte`](file:///d:/go/CodeMentor/frontend/src/components/MessageItem.svelte#L233) 상태 배지·안내 박스 추가, [`DraftHandoffFromSession`](file:///d:/go/CodeMentor/internal/app/handoff_service.go#L169) 불완전 소스 경고 배너·첨부 컨텍스트 수집 ([`chat_service.go`](file:///d:/go/CodeMentor/internal/app/chat_service.go#L1212), [`events.go`](file:///d:/go/CodeMentor/internal/app/events.go#L100)) | [`TestFinishReasonPersistenceIncompleteHandoffAnthropicPreflightAndSlugUniqueness`](file:///d:/go/CodeMentor/internal/app/multi_audit_regression_test.go#L171) | Closed |
| **`FIN-F005`**<br>Major | SSE 파서가 단일 행 `data:`만 가정해 복수 `data:` 행 이벤트가 누락되고 손상 JSON 이벤트를 경고 없이 무시함 | WHATWG 표준 기반 다중 행 `data:` 조립 및 선택적 UTF-8 BOM 제거 [`readSSEEvents`](file:///d:/go/CodeMentor/internal/llm/providers/sse.go#L11) 도입, Gemini·Anthropic·OpenAI 호환 3사 어댑터 통합 및 손상 JSON 시 부분 응답과 함께 명시 오류 반환 | [`TestMultiLineSSEParityAndMalformedJSONErrorPreservesPartial`](file:///d:/go/CodeMentor/internal/llm/providers/providers_test.go#L547) | Closed |

### AI 통신 및 입력 근거 (Major 6)

| ID / 심각도 | 검증 결과 및 근본 원인 | 수정 내용 | 상시 회귀 테스트 | 상태 |
| --- | --- | --- | --- | --- |
| **`FIN-F006`**<br>Major | Anthropic `/v1/models` 공식 객체형 `capabilities.thinking`(`{"supported": true}`)을 Go `bool` 역직렬화하다 목록 전체가 실패 | `bool`과 객체/미지/null 형태를 모두 수용하는 [`capabilityFlag`](file:///d:/go/CodeMentor/internal/llm/catalog/anthropic_catalog.go#L25) 및 항목별 `json.RawMessage` 격리 디코딩 도입 | [`TestAnthropicOfficialObjectCapabilitiesAndMalformedItemIsolation`](file:///d:/go/CodeMentor/internal/llm/catalog/catalog_test.go#L152) | Closed |
| **`FIN-F007`**<br>Major | Claude Extended Thinking + 도구 턴에서 후속 요청에 `thinking` 블록과 `signature`·순서가 보존되지 않음 | `llm.Message`·`ChatResponse`에 [`AssistantBlock`](file:///d:/go/CodeMentor/internal/llm/types.go#L38)(`thinking`/`redacted_thinking`/`text`/`tool_call`) 도입, Anthropic 어댑터 및 [`advisor/loop.go`](file:///d:/go/CodeMentor/internal/advisor/loop.go)에서 `cache_control` 없이 원본 순서·서명 그대로 왕복 | [`TestAnthropicThinkingBlockOrderSignatureRoundTripAndBudgetCap`](file:///d:/go/CodeMentor/internal/llm/providers/providers_test.go#L629) | Closed |
| **`FIN-F008`**<br>Major | Anthropic Extended Thinking 활성 시 `max_tokens`가 사용자/모델 유효 한도를 초과해 전송 직전 사전 검사 없이 400 실패 | [`ResolveAnthropicThinkingBudget`](file:///d:/go/CodeMentor/internal/llm/providers/anthropic.go#L308)으로 `max_tokens <= effectiveOutputLimit` 강제(`1280` 미만 시 [`ErrThinkingExceedsOutputLimit`](file:///d:/go/CodeMentor/internal/llm/types.go#L23) 사전 거부, `1280..2047`은 가시 응답 `256`·`>=2048`은 `1024` 유보) 및 [`chat_service.go`](file:///d:/go/CodeMentor/internal/app/chat_service.go) 동기 사전 검증 | [`TestAnthropicThinkingBlockOrderSignatureRoundTripAndBudgetCap`](file:///d:/go/CodeMentor/internal/llm/providers/providers_test.go#L629), [`TestFinishReasonPersistenceIncompleteHandoffAnthropicPreflightAndSlugUniqueness`](file:///d:/go/CodeMentor/internal/app/multi_audit_regression_test.go#L171) | Closed |
| **`FIN-F009`**<br>Major | OpenAI 호환 `o1`/`o3`/`o4`/`gpt-5` 계열에 `max_tokens`를 전송해 400 거부 발생 | [`prefersMaxCompletionTokens`](file:///d:/go/CodeMentor/internal/llm/providers/openai_compat.go#L31) 휴리스틱·엔드포인트+모델 캐시 및 400 응답 시 1회 필드 전환(`max_tokens`↔`max_completion_tokens`) 자동 재시도 구현 | [`TestOpenAICompatOutputLimitFieldAndAdaptiveRetry`](file:///d:/go/CodeMentor/internal/llm/providers/providers_test.go#L746) | Closed |
| **`FIN-F010`**<br>Major | XLSX 미계산 `<f>` 수식 셀(`=B2*5`)이 `<v>` 캐시 부재 시 텍스트 추출에서 누락됨 | [`office_extract.go`](file:///d:/go/CodeMentor/internal/llm/multimodal/office_extract.go)에서 미계산 수식 셀을 `[formula <ref>: =<expr> (uncached)]` 형태로 좌표와 함께 보존, 캐시 값 존재 시 캐시 값 우선 유지 | [`TestExtractXlsxPreservesUncachedFormulaAndPrefersCachedValue`](file:///d:/go/CodeMentor/internal/llm/multimodal/multimodal_test.go#L1282) | Closed |
| **`FIN-F016`**<br>Major<br>(명세 명확화 완료) | `.gitignore`를 루트 파일 1개만 읽어 하위 디렉터리 `.gitignore` 우선 재정의가 스캔·읽기·검색·첨부에서 누락됨 | [`spec.md`](file:///d:/go/CodeMentor/spec.md)·[`README.md`](file:///d:/go/CodeMentor/README.md)에 중첩 `.gitignore` 계약을 명문화하고 [`GitIgnoreMatcher.AddScope`](file:///d:/go/CodeMentor/internal/workspace/filter.go#L177)(상위 제외 폴더 컷오프·최대 `256`파일/`2 MiB` 상한), 스캐너 하강 전 적재, 직접 읽기·검색·첨부 경로 공통 매처 적용 | [`TestNestedGitIgnoreAndAccurateTotalLinesAcrossEarlyByteCap`](file:///d:/go/CodeMentor/internal/workspace/workspace_test.go#L870) | Closed |

### 외부 파일·내보내기 의미와 완전성 (Major 3, Minor 4, Info 1)

| ID / 심각도 | 검증 결과 및 근본 원인 | 수정 내용 | 상시 회귀 테스트·재감사 | 상태 |
| --- | --- | --- | --- | --- |
| **`FIN-F011`**<br>Major | `blockquote`/`list` 내부에 중첩된 `.md-visual-stage` 차트·이미지가 DOCX 블록 수집·2D 폴백에서 누락됨 | [`exportCapture.ts`](file:///d:/go/CodeMentor/frontend/src/lib/exportCapture.ts)에서 `BLOCKQUOTE`/`UL`/`OL` 중첩 자식 차트·이미지를 분할·순서 보존해 수집 | [`test-export.mjs`](file:///d:/go/CodeMentor/frontend/scripts/test-export.mjs) + 3색 중첩 차트 헤드리스 재감사 | Closed |
| **`FIN-F012`**<br>Major | KaTeX 렌더링이 DOCX에서 분수/지수/근호를 평문(`sr`, `x2`)으로 잃고, 인쇄/직접 PDF·복사에서 `.katex-html` SVG와 `<annotation>` 중복 출력 | `data-math-tex`/`data-math-display` 보존([`markdown.ts`](file:///d:/go/CodeMentor/frontend/src/lib/markdown.ts)), [`normalizeMathForExport`](file:///d:/go/CodeMentor/frontend/src/lib/clipboard.ts#L606)(단일 `<math>` 유지, `.katex-html`·`<annotation>` 제거), [`latexToOMML`](file:///d:/go/CodeMentor/internal/export/docx_math.go#L114)(Word `<m:oMath>`/`<m:oMathPara>`), [`decodeDocxOMMLElement`](file:///d:/go/CodeMentor/internal/llm/multimodal/office_extract.go#L406), [`formatTexForPlainText`](file:///d:/go/CodeMentor/frontend/src/lib/mathFormat.ts#L360) 적용 | [`test-markdown.mjs`](file:///d:/go/CodeMentor/frontend/scripts/test-markdown.mjs), [`test-clipboard.mjs`](file:///d:/go/CodeMentor/frontend/scripts/test-clipboard.mjs), [`test-export.mjs`](file:///d:/go/CodeMentor/frontend/scripts/test-export.mjs), [`TestBuildDOCXMathOMMLAndBlankTitleHeader`](file:///d:/go/CodeMentor/internal/export/export_test.go#L624) + Word 16.0/`pypdf` 실검증 | Closed |
| **`FIN-F013`**<br>Major | `<foreignObject>` PNG/JPG 높이 측정 시 호스트 CSS 누수 및 여유 부족으로 블록 수식 이후 꼬리 텍스트가 잘림 | [`exportCapture.ts`](file:///d:/go/CodeMentor/frontend/src/lib/exportCapture.ts#L1034) `attachShadow({ mode: 'open' })` CSS 격리(`all:initial;display:block;`) 측정 + `16px` 여유 가산 및 `.md-math-block` 수집 보정 | [`test-export.mjs`](file:///d:/go/CodeMentor/frontend/scripts/test-export.mjs) + 헤드리스 Edge `420px` flex 스트레스 `TAIL_MARKER_A`/`B` 픽셀 차이 검증 | Closed |
| **`FIN-F014`**<br>Minor | PDF 추출기가 Edge/Skia 폰트 `/Widths`·`/W`와 텍스트 변환 행렬을 정밀 추적하지 못해 `Expor t ed` 허위 공백 삽입 | [`pdf_extract.go`](file:///d:/go/CodeMentor/internal/llm/multimodal/pdf_extract.go) `/Widths`·`/MissingWidth`·`/DW`·`/W` 파싱 및 `pdfMat` `Td`/`TD`/`Tm`/`Tj`/`TJ` 글리프 전진량 추적 | [`TestExtractPDFTextFontWidthsSpacingAndShortTextMessage`](file:///d:/go/CodeMentor/internal/llm/multimodal/multimodal_test.go#L1319) + 실제 Edge 인쇄 PDF 재추출 검증 | Closed |
| **`FIN-F015`**<br>Minor | `read_file`이 `64 KiB` 상한으로 조기 종료 시 읽은 줄 다음 번호(`65`)를 전체 줄 수(`TotalLines`)로 잘못 보고 | [`countRemainingLines`](file:///d:/go/CodeMentor/internal/workspace/reader.go#L110)로 최대 `4 MiB`까지 잔여 줄 계수 + [`TotalLinesKnown`](file:///d:/go/CodeMentor/internal/workspace/reader.go#L43) 도입; [`advisor/loop.go`](file:///d:/go/CodeMentor/internal/advisor/loop.go#L1335) 및 [`multimodal/router.go`](file:///d:/go/CodeMentor/internal/llm/multimodal/router.go#L223)에서 하한 `total>=N` 구분 표기 | [`TestNestedGitIgnoreAndAccurateTotalLinesAcrossEarlyByteCap`](file:///d:/go/CodeMentor/internal/workspace/workspace_test.go#L870) | Closed |
| **`FIN-F017`**<br>Minor | 본문 첫 줄 H1 제목을 내보내기 문서 상단 헤더와 본문 첫 행에 중복 출력 | [`resolveDisplayExportTitle`](file:///d:/go/CodeMentor/frontend/src/lib/exportCapture.ts#L66)로 파생 H1 일치 시 `displayTitle=''` 처리(별도 Hand-off 사용자 제목 대조군은 유지), DOCX/PDF/PNG/JPG 전 형식 적용 | [`test-export.mjs`](file:///d:/go/CodeMentor/frontend/scripts/test-export.mjs), [`TestBuildDOCXMathOMMLAndBlankTitleHeader`](file:///d:/go/CodeMentor/internal/export/export_test.go#L624) + Word/`pypdf` count=1 검증 | Closed |
| **`FIN-F018`**<br>Minor | 같은 날 두 번째 Hand-off 초안 저장 시 동일 기본 슬러그 충돌 | [`SuggestUniqueSlug`](file:///d:/go/CodeMentor/internal/handoff/store.go#L629)가 [`BuildFileName`](file:///d:/go/CodeMentor/internal/handoff/validator.go#L44) 기준으로 비중복 차순위 슬러그 제안, 수동 충돌 시 [`HandoffDrawer.svelte`](file:///d:/go/CodeMentor/frontend/src/components/HandoffDrawer.svelte#L286) 한국어 안내 + `O_EXCL` 보호 유지 | [`TestFinishReasonPersistenceIncompleteHandoffAnthropicPreflightAndSlugUniqueness`](file:///d:/go/CodeMentor/internal/app/multi_audit_regression_test.go#L171) | Closed |
| **`A04-F004`**<br>Info | 비공백 40자 미만 짧은 텍스트 PDF도 스캔 전용 안내와 동일하게 보여 혼동 유발 | [`ErrPDFScannedNoText`](file:///d:/go/CodeMentor/internal/llm/multimodal/pdf_extract.go#L34) 센티넬 코드(`ERR_PDF_SCANNED_NO_TEXT`)·40자 임계치는 유지하되 짧은 문서 가능성을 명시하도록 메시지 보강 | [`TestExtractPDFTextFontWidthsSpacingAndShortTextMessage`](file:///d:/go/CodeMentor/internal/llm/multimodal/multimodal_test.go#L1319) | Closed |

---

## 3. 순차 검증 및 빌드 결과

1. **프론트엔드 테스트 (`cd frontend && npm test`) — `6/6` 스크립트 통과**:
   - `test-markdown.mjs`: `markdown.ts + DOMPurify(jsdom) verification PASS (31.57ms for tricky fences)`
   - `test-skill-markdown.mjs`: `skillMarkdown.ts YAML 1.2 round-trip verification PASS`
   - `test-clipboard.mjs`: `test-clipboard.mjs: all assertions passed`
   - `test-export.mjs`: `test-export.mjs: all assertions passed`
   - `test-browser-ui.mjs`: `browserUi assertions passed.`
   - `test-mermaid-repair.mjs`: `test-mermaid-repair: ok`
2. **프론트엔드 타입·Svelte 진단 (`npm run check`)**:
   - `svelte-check found 0 errors and 0 warnings`
3. **프론트엔드 프로덕션 번들 (`npm run build`, `vite v8.4.0`)**:
   - `1889 modules transformed`, `✓ built in 4m 32s`
4. **백엔드 정적 검사 및 `-race` 테스트 (`go vet ./...` + `go test -p=1 -parallel=1 -race -count=1 ./internal/...`) — `15/15` 패키지 통과**:
   - `codementor/internal/advisor` (`3.029s`)
   - `codementor/internal/app` (`12.036s`)
   - `codementor/internal/browser` (`16.624s`)
   - `codementor/internal/export` (`3.840s`)
   - `codementor/internal/gitremote` (`2.887s`)
   - `codementor/internal/handoff` (`2.022s`)
   - `codementor/internal/llm` (`2.489s`)
   - `codementor/internal/llm/catalog` (`2.694s`)
   - `codementor/internal/llm/multimodal` (`8.924s`)
   - `codementor/internal/llm/providers` (`2.730s`)
   - `codementor/internal/search` (`2.713s`)
   - `codementor/internal/secret` (`2.097s`)
   - `codementor/internal/session` (`2.159s`)
   - `codementor/internal/skills` (`2.806s`)
   - `codementor/internal/workspace` (`2.811s`)
5. **Go 테스트 스킵 감사 (`go test -p=1 -parallel=1 -count=1 -v ./internal/...`)**:
   - `EXIT=0`, `PASS_COUNT=158`, `SKIP_COUNT=0`, `FAIL_COUNT=0` (스킵 `0`건)
6. **프로덕션 바이너리 빌드 (`wails3 generate syso` + `CGO_ENABLED=0 go build -tags production`)**:
   - 파일: [`bin/CodeMentor.exe`](file:///d:/go/CodeMentor/bin/CodeMentor.exe) (`24,331,264 bytes`, `2026-12-02 00:07:58`, 임시 `.syso` 제거 완료)
   - SHA-256: `13A5BEBAF31407E0041227D0F71DB3149C471513C53A2EBC70052E320BD99B0A`

---

## 4. 실물 파일 및 헤드리스 Edge 재감사 증거

일회성 임시 디렉터리(`$env:TEMP\cm-reaudit-*`)에서 Vite로 실제 `frontend/src/lib/{markdown,richRender,exportCapture,clipboard}.ts`를 번들해 헤드리스 Microsoft Edge(`420px` flex 스트레스 호스트)와 Go 실제 함수(`export.BuildDOCX`, `export.RenderPDFWithBrowser`, `multimodal.ExtractDocx`, `multimodal.ExtractPDFText`), Microsoft Word 16.0 COM, Python `pypdf` + `Pillow 12.2.0`으로 교차 실측했다. 검사 직후 임시 Go 실행 폴더 및 `$env:TEMP` 산출물은 전량 삭제(`TMP_CLEANED=True`, `REMAINING TEMP` 없음)했다.

1. **중첩 3색 차트 동등성 (`FIN-F011`)**:
   - 입력: 최상위 빨간 차트(`#DC2626`), 인용문(`>`) 초록 차트(`#16A34A`), 순서 목록(`1.`/`2.`) 파란 차트(`#2563EB`)
   - `docA_blocks.json`: 3개 모두 `kind: "image_png"`로 수집 (`docACanvasCount=3`)
   - **DOCX (`docA.docx`) embedded media**: `image1.png` (`398x240`, `red=45069`), `image2.png` (`318x240`, `green=36207`), `image3.png` (`358x240`, `blue=41955`)
   - **Direct PDF (`docA_direct.pdf`, `2`p) / Print PDF (`docA_print.pdf`, `2`p)** (`pypdf` 이미지 추출): 두 PDF 모두 3개 PNG(`X7.png` red `45069`, `X9.png` green `36207`, `X12.png` blue `41955`) 동일 포함
   - **`<foreignObject>` PNG (`docA_capture.png`, `1840x2206`) & 강제 2D 폴백 PNG (`docA_fallback.png`, `1840x2004`)**: 양쪽 모두 `red=179203`, `green=144514`, `blue=167510` 픽셀 보존
2. **수식·끝부분 보존·중복 제목 억제 (`FIN-F012`, `FIN-F013`, `FIN-F017`)**:
   - 입력: `# Architecture Overview`, 인라인 `$\frac{r}{s}$`·`$x^2+7$`, 블록 `$$\sqrt{n^2+z^2}$$`, 버퍼 문단, 말단 `TAIL_MARKER_A` vs `TAIL_MARKER_B`
   - **DOCX (`docB.docx`) & Microsoft Word 16.0 COM**: `word/document.xml`에 `<m:oMath>`·`<m:oMathPara>` 포함, `docBHeadingCountInXML=1`. Word COM 개방 결과 `Word.OMaths.Count=3`, `Word.Paragraphs.Count=5`, `Word.ArchOverviewCount=1`, `.BuildUp()` 수식 `𝑟/𝑠`, `𝑥2+7`, `√(𝑛2+𝑧2)` 정상 인식; `multimodal.ExtractDocx`도 `r/s`, `x^2+7`, `sqrt(n^2+z^2)` 복원
   - **Direct PDF (`docB_direct.pdf`) / Print PDF (`docB_print.pdf`)** (`pypdf` 텍스트): `Architecture Overview` 1회, 중복·깨진 `<annotation>`(`srx2+7`) 없이 `𝑟`/`𝑠`, `𝑥2 + 7`, `√𝑛2 + 𝑧2`, `TAIL_MARKER_A` 추출
   - **PNG/JPG 꼬리 잘림 검사**: `docB_A.png` (`sha256: 1b92cda4...`, `1840x500`) vs `docB_B.png` (`sha256: 04c630c7...`, `1840x500`) 사이 `sha256_differs=true`, `diff_total_px=218`; `docB_A.jpg` 정상 `JPEG` (`1840x500`, `RGB`) 디코딩; `domToPlainTextPreservingTables`에 `r/s`·`√(n²+z²)` 포함; `titleSelf.displayTitle=""` vs `titleHandoff.displayTitle="Handoff Architecture Note"`
3. **실제 Edge 인쇄 PDF 영단어 추출 (`FIN-F014`)**:
   - Edge `page.pdf`로 생성한 `docC_edge.pdf`를 Go `multimodal.ExtractPDFText`로 재추출해 `"Exported report number forty two."`가 허위 단어 분리(`Expor t ed`) 없이 정확히 추출됨을 확인
4. **14차 감사 증거 보관소([`audit_14_samples.zip`](file:///d:/go/CodeMentor/docs/audit/evidence/audit_14_samples.zip)) 점검**:
   - 아카이브 내부는 43개 샘플 산출물(`run/output/*`, `print/output/*`, `handoff/output/*`, `word-pages/*`, `engine/*`, `native/output/*`)로 구성(별도 `replay.ps1` 스크립트 미포함)하며, 14차 회귀는 [`test-export.mjs`](file:///d:/go/CodeMentor/frontend/scripts/test-export.mjs) 및 [`export_test.go`](file:///d:/go/CodeMentor/internal/export/export_test.go) 상시 테스트와 본 헤드리스 재검증으로 확인

---

## 5. 기존 감사 원문 불변 해시 검증 및 검증 경계

- **불변성 확인 (`docs/multi_audit/1/` 기준선 및 주요 파일)**:
  - [`audit_run.json`](file:///d:/go/CodeMentor/docs/multi_audit/1/audit_run.json): `0B6E5ACC852B5AD6CFA5035D5B8831489ABA6473EBAAB75FAB9954BE9C47674D`
  - [`final_audit_report_1.md`](file:///d:/go/CodeMentor/docs/multi_audit/1/final_audit_report_1.md): `C63D14999C85821CE45422B8DDDD97BE937D973272DD471AAE45885201153E61`
  - [`source_report_manifest.json`](file:///d:/go/CodeMentor/docs/multi_audit/1/source_report_manifest.json): `A8DF521517E078CA63B3C3640DEFEC0146905F43B23321AFD2389B3C98ED6D40`
  - [`source_report_manifest.sha256.json`](file:///d:/go/CodeMentor/docs/multi_audit/1/source_report_manifest.sha256.json): `EF81CCF2F78C50924D71448E1F4DF04E4BD12545200EF8314EF271D8928BE620`
  - [`docs/audit/`](file:///d:/go/CodeMentor/docs/audit) `audit_report_1..14.md` 및 `remediation_1..14.md` 전수 SHA-256 일치(수정·삭제 `0`건)
- **검증 경계**:
  - Anthropic 및 OpenAI 상용 실계정 외부 HTTP 호출은 별도 유료 계정 호출 승인 없이 모의 서버·프로토콜 계약 테스트로 검증함.
  - 저장소 정책에 따라 `git commit`, `git push`, `git tag`는 수행하지 않고 작업 트리에 반영된 상태로 인계함.
