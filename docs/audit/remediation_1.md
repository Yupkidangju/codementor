# CodeMentor v0.2.0 제1차 독립 감사 시정 및 재감사 보고서 (`remediation_1.md`)

**작성 일시:** 2026-11-28 KST  
**기준 감사:** [audit_report_1.md](audit_report_1.md) (15건 발견: `IMP-F001..F004`, `DBG-F001..F005`, `SEC-F001..F004`, `XPF-F001..F002`)  
**기준 계약:** [spec.md](../../spec.md) (`0.2.0`), [DESIGN_DECISIONS.md](../../DESIGN_DECISIONS.md) (`0.2.0`), [designs.md](../../designs.md), [audit_roadmap.md](../../audit_roadmap.md)  
**재감사 판정:** **헤드리스·단위·통합·`-race` 데이터 경합·패치 프로브 및 Windows 패키징 게이트 100% 통과 (실창 GUI·유료 실서버 API·특권 파일 `os.Symlink` 게이트는 미실행 잔여 게이트로 명시적 보류)**

---

## 1. 시정 요약 및 우선순위 처리 결과

원본 감사 보고서([audit_report_1.md](audit_report_1.md))와 감사 패치([audit_1_functional_probes.patch](evidence/audit_1_functional_probes.patch), SHA-256 `FE17C179DEAE9750E1709216E26CBC4371222283EECEABDD5A48A57585A919D6`)는 전혀 변경하지 않고 보존한 상태에서, 계약 문서 우선 갱신(D3D 원칙) → 보안 경계 → 실패 처리·데이터 무결성 → 명세·버전 정합성 순서로 전 15건의 발견을 시정하고 검증했다.

| ID | 심각도 | 영역 | 계약/코드 대조 결과 및 핵심 시정 내용 | 검증 방식 | 상태 |
| --- | --- | --- | --- | --- | --- |
| `SEC-F002` | Critical | 후속 요청 TLS·오리진 | `ValidateFollowUpTransferURL`, `SameOrigin`, `CheckSafeRedirect`로 `https→http` 다운그레이드 리다이렉트 및 평문 `X-Goog-Upload-URL`을 사전 차단하고, 교차 오리진 시 `Authorization`/`x-api-key`/`x-goog-api-key` 제거(루프백 `http` 예외는 동일 오리진 `openai_compat`에만 한정). | `internal/llm/http_client_test.go`, `internal/llm/multimodal/multimodal_test.go` | Fixed & Verified |
| `SEC-F003` | Major | Hand-off 경계·소유권 | `_codementor_handoff`의 생성·조회·읽기·수정·삭제를 `os.OpenRoot`(`wsRoot`/`hoRoot`) 및 `isReparseOrSymlink`(`FILE_ATTRIBUTE_REPARSE_POINT`) 검증으로 결속. 삭제(`DeleteWithOptions`)도 SHA-256 일치 검증을 강제하며 외부 수정 시 `ErrHandoffConflict`를 반환하고 명시적 `ForceDeleteHandoffDoc` 확인 시에만 삭제. | `internal/handoff/handoff_test.go` (실제 Windows NTFS Junction `mklink /J` 포함), `internal/app/app_test.go` | Fixed & Verified |
| `SEC-F004` | Major | 워크스페이스 비밀 읽기 | `NormalizeRelPath`에서 Windows ADS(`:`), 말단 `.`/공백 우회를 차단하고, `openSafeRegularFile`이 인덱싱과 동일하게 접두사별 Hard Denylist/`.gitignore`, `root.Lstat` 리파스/심볼릭 차단, `filepath.EvalSymlinks` 정식 경로·Denylist 재검증, `os.SameFile` 대조를 모두 적용. | `internal/workspace/workspace_test.go` (외부·내부 `.env`/무시폴더 Windows NTFS Junction `mklink /J` 포함) | Fixed & Verified |
| `SEC-F001` | Major | Hand-off 쓰기 승인 | 프롬프트 지침에만 의존하던 구조를 대체해 사용자 신뢰 입력 기반 `AllowHandoffWrite || PromptRequestsHandoffWrite(req.UserPrompt)`를 도출하고, 미승인 턴에서는 `AdvisorToolDefs(false)`로 쓰기 도구를 아예 생략하며 `executeAdvisorTool`에서 `ERR_HANDOFF_WRITE_NOT_AUTHORIZED`로 이중 차단. | `internal/advisor/advisor_test.go` (`TestHandoffAuthorizationGateAndBudgetNoDoubleCount`) | Fixed & Verified |
| `DBG-F001` | Major | 응답 중단 유실 | `runChatAndToolLoop`가 명명된 반환값 + `defer`로 누적 `AssistantText`/`ThoughtText`를 오류·취소 반환 시에도 항상 보존하고, `streamWithAdaptiveReasoning`도 부분 `chatResp`를 반환하도록 수정. `ChatMessage.Status`(`cancelled`/`error`)·`ErrorMessage` 저장 및 UI 표시 연계. | 감사 패치 `TestAuditInterruptedAfterFirstDelta`, `internal/advisor/advisor_test.go` | Fixed & Verified |
| `DBG-F002` | Major | 제공자 오류 오완료 | Gemini/Anthropic/OpenAI SSE 파서가 스트림 중 `error` 이벤트 및 정상 종료 마커 없는 비정상 EOF(`ErrUnexpectedStreamEOF`)를 오류로 반환하면서 누적 부분 텍스트를 보존. `ChatService.SendMessage`는 오류 시 부분 본문을 `status="error"`로 저장하고 `EventChatDone` 대신 `EventChatError` 발행. | 감사 패치 `TestAuditServiceStreamOutcomes`, `internal/llm/providers/providers_test.go` | Fixed & Verified |
| `DBG-F003` | Major | 업로드 원격 참조 유실 | `PrepareAttachments`가 후속 첨부 실패 시에도 기완료된 `NewRemoteRefs`를 반환하고, `ExecuteTurn`의 `OnRemoteRefsCreated` 콜백 및 `persistRemoteRefs`/`persistTurnMetadata`가 오류·취소 경로에서도 세션 `RemoteFiles`와 첨부 기록을 즉시 영속화. | 감사 패치 `TestAuditRemoteRefOnTurnError`, `multimodal_test.go`, `advisor_test.go` | Fixed & Verified |
| `DBG-F004` | Major | Markdown 파서 정지 | `parseFenceStart`와 `isFenceEnd` 판정을 일치(` ```go main.go ` 등 info 문자열 포함 펜스 인식)하고 문단 소비 루프에 최소 1라인 전진 가드(`pLines.length === 0` 시 강제 소비) 추가. | Node `--experimental-strip-types` `test_markdown.mjs` (`0.27ms`) + `svelte-check`/`vite build` | Fixed & Verified |
| `DBG-F005` | Major | 최종 저장 실패 은폐 | `ChatService.SendMessage`가 취소/완료 경로에서 `appendAssistantAndSave` 또는 `persistTurnMetadata` 실패 시 `EventChatDone`을 발행하지 않고 `EventChatError(Code: "ERR_SESSION_SAVE_FAILED")`를 송출. `App.svelte`는 이 코드 수신 시 `streamingMessage`를 화면에 유지해 사용자가 본문을 복사·보존 가능하게 함. | `internal/app/app_test.go` (`TestSendMessageFinalSaveFailureEmitsSaveFailedWithoutDone`) | Fixed & Verified |
| `IMP-F001` | Major | 컨텍스트 예산 이중 계산 | `loop.go`에서 이미 `sysPrompt`에 포함된 `projectMapToks`를 다시 더하던 중복 합산 제거. `App.svelte` `combinedBudget`도 기본 시스템 프롬프트 상수(`350`)와 맵 토큰을 1회만 합산하도록 정렬. | 감사 패치 `TestAuditProjectMapCount`, `internal/advisor/advisor_test.go` | Fixed & Verified |
| `IMP-F002` | Major | 턴별 모델 첨부 정합 | `Runtime.resolveModelTarget`를 신설해 `WorkspaceService.PreviewFileMetaForModel`과 `ChatService.SendMessage`가 동일한 모델·오버라이드·능력을 해석하도록 단일화하고 `App.svelte`가 현재 턴 모델을 전달. | `internal/app/app_test.go` (`TestPreviewFileMetaForModelParityAndRescanWorkspace`), `svelte-check` | Fixed & Verified |
| `IMP-F003` | Minor | 파일 새로고침 | `WorkspaceService.RescanWorkspace` 신설 및 `GetWorkspaceTree` 내부 `ws.Rescan()` 적용으로 디스크 추가·삭제를 필터링 재색인. `App.svelte` `FilesDrawer.onRescan`도 `RescanWorkspace()`를 호출하며 기존 세션·첨부를 보존. | 감사 패치 `TestAuditRefreshAfterNewFile`, `internal/app/app_test.go` | Fixed & Verified |
| `IMP-F004` | Minor | 버전·문서·바인딩 정합 | `build/config.yml`, `build/windows/info.json`, `frontend/package.json`을 `0.2.0`으로 상향하고 `README.md`, `BUILD_GUIDE.md`, `audit_roadmap.md`, `CHANGELOG.md`, `IMPLEMENTATION_SUMMARY.md`를 `5`서비스/`33`메서드/`10`이벤트 및 현행 게이트에 맞게 동기화. | `wails3 build` 산출물 `CodeMentor.exe` `VersionInfo` (`ProductVersion = 0.2.0`, `FileVersion = 0.2.0`) | Fixed & Verified |
| `XPF-F001` | Major | 키 메모리·WebView 계약 | `spec.md`(§§3.2, 6.2, 17.2)와 `DESIGN_DECISIONS.md`(ADR-002)에서 저장소(`vault.bin`)의 평문 키 재조회 불가를 확정하고, 초기 키 입력 시 WebView 비밀번호 입력창의 임시 문자열(`rawKeyInput=""` 즉시 소거)만 허용함을 명시. Go 측 `ZeroBytes`(`clear`+`runtime.KeepAlive`)와 `dpapi_windows.go` 비관리 Win32 버퍼 `clear(src)`+`LocalFree` 차이를 문서화. | 문서 계약 확정 + `internal/secret` 회귀 테스트(`TestDPAPIVaultRoundTripAndZeroing`) | Contract Clarified & Verified |
| `XPF-F002` | Major | 원격 정리·세션 삭제 정책 | `spec.md`(§§7.4, 11.3, 12.3)·ADR-002에서 `AutoDeleteRemoteOnSessionClose` 체크박스를 단일 정책 진실로 확정. 옵션 OFF 시 로컬 세션만 삭제, ON 시 원격 `DELETE` 실패하면 로컬 세션을 보존하고 `RemoteFileRef.State="failed"` + `deleteError`를 기록해 `CleanupRemoteFiles` 및 Composer `원격정리(N)`로 재시도 가능하게 구현. 앱 종료(`Runtime.Shutdown`)는 실행 취소와 핸들 닫기만 수행. | `internal/app/app_test.go` (`TestDeleteSessionAutoDeletePolicyAndRetry`), `svelte-check` | Contract Clarified & Verified |

---

## 2. 발견 ID별 명세·코드 대조 및 상세 시정 기록

### 2.1 보안 경계 (`SEC-F002`, `SEC-F003`, `SEC-F004`, `SEC-F001`)

#### `SEC-F002` · 후속 요청 TLS 및 오리진 기반 자격증명 경계
- **원인:** `CheckRedirect`가 호스트 변경 시 인증 헤더를 제거했으나 HTTPS → HTTP 다운그레이드 스킴 검사가 없었고, `GeminiFilesClient.uploadFinalize` 역시 `X-Goog-Upload-URL`의 호스트 존재와 host 문자열 일치만 검사해 평문 HTTP URL이나 교차 오리진 헤더 노출을 사전에 차단하지 못했다.
- **계약 및 코드 변경:**
  - `spec.md §17.2`: 모든 원격 전송 및 리다이렉트·후속 업로드 URL에 HTTPS 필수화(단, `openai_compat` 루프백 `http` 예외는 동일 루프백 오리진 유지 시에만 허용), 오리진 불일치 시 인증 헤더 비전달.
  - `internal/llm/http_client.go`: `ErrInsecureTransfer`, `SameOrigin`, `ValidateFollowUpTransferURL`, 공개 `CheckSafeRedirect` 도입. 리다이렉트 시 `targetScheme != "https"`이면 동일 루프백 HTTP 유지 외 전면 차단, `!SameOrigin(req.URL, initial)`이면 `Authorization`/`x-api-key`/`x-goog-api-key` 제거.
  - `internal/llm/multimodal/gemini_files.go`: `uploadFinalize`가 키 복호화 및 바이트 전송 전에 `llm.ValidateFollowUpTransferURL(baseParsed, false, uploadURL)`을 호출하고, `sameOrig == true`일 때만 `x-goog-api-key`를 설정.
- **검증 근거:** `TestCheckSafeRedirectDowngradeAndHeaderStripping`, `TestValidateFollowUpTransferURL`, `TestGeminiUploadRejectsInsecureFollowUpURLAndStripsCrossOriginKey`, `TestCrossHostRedirectStripsAuthHeaders` 통과 (`httpUploadHits == 0` 확인).

#### `SEC-F003` · Hand-off 파일 경계(`os.Root`) 및 삭제 시 정체성·충돌 검증
- **원인:** `internal/handoff/validator.go`의 문자열 검증과 `store.go`의 파일 I/O가 분리된 경로 문자열로 수행되었고, `Delete`는 파일명 존재 외에 내용 SHA-256 일치 여부를 확인하지 않았다.
- **계약 및 코드 변경:**
  - `spec.md §§9.2, 11.2`: `_codementor_handoff/` 열기·읽기·원자적 쓰기·삭제를 `os.OpenRoot` 핸들과 리파스 포인트/심볼릭 차단으로 구속하고, 삭제 역시 `ErrHandoffConflict` + `ForceDeleteHandoffDoc` 흐름으로 일원화.
  - `internal/handoff/reparse_windows.go`, `reparse_other.go`: Windows `syscall.FILE_ATTRIBUTE_REPARSE_POINT` 및 `ModeSymlink | ModeIrregular` 판별.
  - `internal/handoff/store.go`: `openHandoffDirRoot`, `readVerifiedRegularFile`, `atomicWriteInRoot`(`hoRoot.OpenFile` + `hoRoot.Rename`), `DeleteWithOptions`(SHA-256 검증 후 불일치 시 `ConflictError`/`ErrHandoffConflict`, `ForceAfterConflict` 시에만 강제 삭제).
  - `internal/app/handoff_service.go`, `frontend/src/components/HandoffDrawer.svelte`: `DeleteHandoffDoc` / `ForceDeleteHandoffDoc` 분리 및 `deleteConflictModalOpen` 확인 모달 추가.
- **검증 근거:** `TestHandoffDeleteConflictAndWindowsJunctionDefense`에서 외부 수정 후 `Delete` 차단(`ErrHandoffConflict`), `ForceAfterConflict` 삭제, 실제 Windows 비특권 NTFS Junction(`cmd /c mklink /J _codementor_handoff <외부폴더>`) 대상 `Create/List/Read/Update/Delete` 5종 전량 `ErrSymlinkRejected` 차단 확인. `TestAppServicesHeadlessIntegration` 통과.

#### `SEC-F004` · 워크스페이스 내부 링크·비밀 파일 읽기 정책 통합
- **원인:** 인덱서(`scanner.go`)만 심볼릭/리파스 엔트리를 건너뛰고 직접 파일 열기(`reader.go`)는 요청 경로의 prefix 검사 후 `os.Root.Open`을 호출해, 루트 내부 `.env` 등 비밀 디렉터리를 가리키는 내부 정션/심볼릭 링크나 Windows ADS/후행 점·공백 별칭 방어가 일관되지 않았다.
- **계약 및 코드 변경:**
  - `spec.md §10.1`: 인덱싱·직접 `read_file`/`search_text`·첨부 `ReadBoundedMedia` 전 경로에서 Windows ADS(`:`), 말단 `.`/공백, 세그먼트 리파스 포인트, 정식 경로 재해석 기반 비밀 파일 우회를 일괄 차단.
  - `internal/workspace/reparse_windows.go`, `reparse_other.go`, `root_fs.go`, `scanner.go`, `reader.go`: `NormalizeRelPath`가 `:`·말단 `.`·공백을 거부하고, `openSafeRegularFile`이 prefix별 Denylist/`.gitignore` → 세그먼트 `w.root.Lstat` + `isReparseOrSymlink` → `filepath.EvalSymlinks` 루트 경계 및 resolved Denylist 재검사 → `os.SameFile` 핸들 정체성 대조를 수행.
- **검증 근거:** `TestNormalizeRelPathBlocksWindowsADSAndTrailingDots` 및 `TestWindowsJunctionExternalAndInternalSecretDefense`(외부 정션, 내부 `.env` 정션, 내부 `.gitignore` 폴더 정션에 대해 `FindEntry`/`ReadFileLines`/`ReadBoundedMedia`/`SearchText` 전량 차단) 통과.

#### `SEC-F001` · 턴별 Hand-off 쓰기 승인 이중 게이트
- **원인:** 시스템 프롬프트만 Hand-off 도구 사용 조건을 기술하고, `advisor/loop.go`는 `HandoffStore != nil`이면 항상 도구 스키마를 노출하며 모델의 도구 호출을 그대로 실행했다.
- **계약 및 코드 변경:**
  - `spec.md §§10.4, 17.2`, `ADR-009`: 사용자 입력만으로 산정하는 신뢰 게이트 확정.
  - `internal/advisor/modes.go`: `PromptRequestsHandoffWrite(userPrompt)`(한/영 긍정·부정 구문 판별) 추가.
  - `internal/advisor/loop.go`: `allowHandoffWrite := req.HandoffStore != nil && (req.AllowHandoffWrite || PromptRequestsHandoffWrite(req.UserPrompt))`. 미승인 시 `AdvisorToolDefs(false)`로 `create_handoff_doc`/`update_handoff_doc` 스키마를 비노출하며, 모델이 환각 호출하더라도 `executeAdvisorTool`이 `ERR_HANDOFF_WRITE_NOT_AUTHORIZED` 오류를 반환하고 디스크 쓰기를 0건으로 막음.
- **검증 근거:** `TestHandoffAuthorizationGateAndBudgetNoDoubleCount` 및 기존 `TestPrefixPinningAutoHandoffAndAdaptiveReasoning` 통과.

---

### 2.2 실패 처리 및 데이터 무결성 (`DBG-F001` ~ `DBG-F005`)

- **`DBG-F001` (`internal/advisor/loop.go`, `internal/session/session_store.go`, `internal/app/chat_service.go`):** `runChatAndToolLoop`가 `(result TurnResult, _ error)` 명명 반환과 `defer`를 통해 취소·오류 시점까지의 `AssistantText`/`ThoughtText`를 누락 없이 반환하고, `streamWithAdaptiveReasoning`도 부분 `chatResp`를 보존하도록 수정했다. `ChatService`는 첫 델타 이후 취소 시 부분 본문 + `_[중단됨]_`과 `status="cancelled"`를 저장하며 델타 이전 취소 시에는 빈 assistant 메시지를 만들지 않는다.
- **`DBG-F002` (`internal/llm/types.go`, `internal/llm/providers/{anthropic,gemini,openai_compat}.go`, `internal/app/chat_service.go`):** 3개 SSE 파서 모두가 중간 `error` 이벤트 및 정상 완료 마커 부재 EOF(`ErrUnexpectedStreamEOF`) 시 오류와 함께 부분 본문을 반환한다. `ChatService`는 부분 응답이 있으면 `status="error"`와 `errorMessage`로 저장한 뒤 `EventChatDone` 대신 `EventChatError`를 발행한다. (`MessageItem.svelte`가 `error`/`cancelled` 배지 및 오류 노트를 렌더링)
- **`DBG-F003` (`internal/llm/multimodal/router.go`, `internal/advisor/loop.go`, `internal/app/chat_service.go`):** `PrepareAttachments`가 후속 파일 실패 시에도 기완료된 `res.NewRemoteRefs`를 함께 반환하고, `ExecuteTurn`이 `OnRemoteRefsCreated` 콜백 및 모든 반환 경로(`prep` 실패·폴백 실패·스트림 오류·취소)에서 `allRefs`와 `Attachments`를 유지한다. `ChatService`는 `persistRemoteRefs`로 업로드 완료 즉시 세션 JSON에 원격 참조를 저장한다.
- **`DBG-F004` (`frontend/src/lib/markdown.ts`):** `parseFenceStart` / `isFenceEnd` 헬퍼로 코드 펜스 시작(info 문자열·탭·후행 텍스트 포함)과 종료 판정을 통일하고, 문단 루프가 0줄을 소비하는 비정상 토큰을 만나면 최소 1줄을 강제 소비(`if (pLines.length === 0 && i < lines.length)`)해 무한 루프를 원천 제거했다.
- **`DBG-F005` (`internal/app/chat_service.go`, `internal/app/bootstrap.go`, `frontend/src/App.svelte`):** 최종 `appendAssistantAndSave` 또는 `persistTurnMetadata` 실패 시 `EventChatDone`을 발행하지 않고 `EventChatError(Code: "ERR_SESSION_SAVE_FAILED")`를 발행한다. UI(`App.svelte` `onChatError`)는 해당 오류 코드 수신 시 화면의 `streamingMessage`를 지우지 않고 `status="error"`로 유지해 사용자가 응답 본문을 복사·보존할 수 있게 한다.

---

### 2.3 명세·버전 정합성 및 계약 충돌 정리 (`IMP-F001` ~ `IMP-F004`, `XPF-F001` ~ `XPF-F002`)

- **`IMP-F001`:** `internal/advisor/loop.go`에서 `sysPrompt` 계산에 이미 포함된 `projectMapToks`를 다시 더하던 중복 합산 제거, `App.svelte` `combinedBudget`의 시스템 프롬프트 기본 상수(`350 + mapToks`) 정합화.
- **`IMP-F002`:** `Runtime.resolveModelTarget`를 추출해 `WorkspaceService.PreviewFileMetaForModel`과 `ChatService.SendMessage`가 동일한 프로필·캐시·오버라이드·첨부 능력을 판정하도록 단일화하고 `App.svelte` (`refreshPreviewMeta`, `addAttachment`, `onSelectModel`)에 연결.
- **`IMP-F003`:** `WorkspaceService.RescanWorkspace()` 신설, `GetWorkspaceTree()` 내부 `ws.Rescan()` 호출, `App.svelte` `FilesDrawer.onRescan` 연결로 기존 세션·첨부를 유지한 채 디스크 추가·삭제 반영.
- **`IMP-F004`:** `build/config.yml`, `build/windows/info.json`, `frontend/package.json` 버전을 `0.2.0`으로 정렬하고 `README.md`, `BUILD_GUIDE.md`, `audit_roadmap.md`, `CHANGELOG.md`, `IMPLEMENTATION_SUMMARY.md`를 현행 `5`서비스/`33`메서드/`10`이벤트에 맞게 동기화.
- **`XPF-F001`:** `spec.md`(§§3.2, 6.2, 17.2)와 `ADR-002`에 WebView 저장소 키 재조회 불허(단방향 입력 시 DOM/스토리지 즉시 소거) 및 Go 1.27 `clear(b)` + `runtime.KeepAlive(b)` + Win32 `clear(src)`/`LocalFree` 소거 계약을 명문화.
- **`XPF-F002`:** `spec.md`(§§7.4, 11.3, 12.3)·`ADR-002`·`chat_service.go`·`App.svelte`(`activeRemoteCount`에 `RemoteStateFailed` 포함, `deleteSession` 실패 시 세션 목록·상세 재조회)를 `AutoDeleteRemoteOnSessionClose` 정책으로 통일.

---

## 3. 재감사 실행 기록 및 관측 결과

> [!NOTE]
> 아래 결과는 **최종 코드·문서 수정 완료 후** 직접 실행한 명령의 실제 표준 출력과 종료 코드에 근거한다.

### 3.1 격리 복사본 감사 패치(`audit_1_functional_probes.patch`) 실행 결과
- **원본 무결성 확인:** `docs/audit/evidence/audit_1_functional_probes.patch` SHA-256 = `FE17C179DEAE9750E1709216E26CBC4371222283EECEABDD5A48A57585A919D6`, `docs/audit/audit_report_1.md` SHA-256 = `0FA1BF5599C1C3C49CAA09C8D0BE396C38769E9AE525ECCB012E63C380BCDAE8` (원본 무수정).
- **격리 복사본(`D:\go\_codementor_reaudit_tmp`) 패치 적용:** `git apply --check` / `git apply` 오류 없이 성공 후 전체 삭제 완료.
- **실행 명령:** `go test -count=1 -v -run '^TestAudit' ./internal/advisor ./internal/app`
  - `TestAuditInterruptedAfterFirstDelta`: `PASS` (`delta chars=13; returned chars=13; cancelled=true`) — `DBG-F001` 해소 확인.
  - `TestAuditProjectMapCount`: `PASS` (`map=1084 composed=3702 reportedArithmetic=4786 usable=3980 providerCalls=1 err=<nil>`) — `IMP-F001` 해소 확인.
  - `TestAuditRemoteRefOnTurnError`: `PASS` (`upload finalizations=1; stream calls=1; cleanup calls=0; returned refs=1; err=fixture provider temporarily unavailable`) — `DBG-F003` 해소 확인.
  - `TestAuditRefreshAfterNewFile`: `PASS` (`tree entries after refresh=1, search matches=1, files after reopen=1`) — `IMP-F003` 해소 확인.
  - `TestAuditServiceStreamOutcomes` (`overload=false` / `overload=true`): 둘 다 `PASS` (`overload=true` 시 본문에 `_[오류로 중단됨: anthropic stream error (overloaded_error): retry later]_`가 기록됨) — `DBG-F002` 해소 확인.
- **격리 복사본 전체 테스트 (`go test -count=1 ./internal/...`):** 10개 패키지 전체 `PASS`.

### 3.2 본 저장소 최종 검증 결과
1. **프론트엔드 타입/문법/번들 (`frontend`):**
   - `npm run check`: `svelte-check found 0 errors and 0 warnings` (종료 코드 `0`)
   - `npm run build`: `vite v8.4.0`, `180 modules transformed`, `dist/index.html` (`0.41 kB`), `dist/assets/index-Nyx26pSz.css` (`38.30 kB`), `dist/assets/index-CKPTiduw.js` (`165.88 kB`) (종료 코드 `0`)
2. **Markdown 파서 회귀 (`DBG-F004`):**
   - `node --experimental-strip-types test_markdown.mjs`: `markdown.ts verification PASS (0.27ms for tricky fences)` — info 문자열 포함 펜스, 미종료 펜스, `<script>` XSS 이스케이프, 표·체크리스트 검증 통과.
3. **Go 정적 검사 및 전체 단위/통합 테스트(`-race` 포함):**
   - `go vet ./...`: 종료 코드 `0`
   - `go test -count=1 -v ./internal/...`: 10개 패키지 (`advisor`, `app`, `handoff`, `llm`, `llm/catalog`, `llm/multimodal`, `llm/providers`, `secret`, `session`, `workspace`) 전량 `PASS` (종료 코드 `0`). 이 중 `internal/handoff` 및 `internal/workspace`의 Windows NTFS Junction(`cmd /c mklink /J`) 탈출·내부 비밀 우회 차단은 실제 OS 리파스 포인트를 생성해 차단 단언까지 실행·통과함.
   - `.\build.ps1 -Race` (`C:\LocalDev\tools\mingw64\bin\gcc.exe` WinLibs x86_64 UCRT `15.3.0` + `CGO_ENABLED=1 go test -race -count=1 ./internal/...`): 10개 패키지 전량 `PASS`, 데이터 경합 `0`건으로 기존 `-race` 미실행 게이트 해소(종료 코드 `0`).
4. **Windows 단일 EXE 빌드 및 `VersionInfo` (`IMP-F004`):**
   - `wails3 build`: `Processed: 264 Packages, 5 Services, 33 Methods, 7 Enums, 39 Models, 10 Events` (종료 코드 `0`)
   - 산출물 `bin/CodeMentor.exe`: `13,545,984` bytes, `ProductVersion = 0.2.0`, `FileVersion = 0.2.0`, `ProductName = CodeMentor`, `FileDescription = Read-Only Local Workspace AI Advisor`
5. **정적 위생 점검:**
   - `?key=` URL 쿼리 인증 패턴: `internal/secret/secret_test.go:170` Redactor 테스트 입력 1건 외 프로덕션 소스 `0`건.
   - `ModeSegmentedBar` 잔존: `0`건.
   - 비테스트 소스 내 정적 모델 ID 하드코딩: `0`건.

---

## 4. 미실행 잔여 게이트 (Open Verification Gates)

다음 항목은 현재 로컬 비특권 개발자 환경 제약 또는 수동 GUI·유료 API 범위로 인해 이번 재감사에서 직접 실행되지 않았으며 명시적 잔여 게이트로 남긴다. (기존 `go test -race` 게이트는 `C:\LocalDev\tools\mingw64` WinLibs GCC 15.3.0 설치 후 `.\build.ps1 -Race` 10개 패키지 통과로 해소됨)

1. **특권 OS 파일 심볼릭 링크(`os.Symlink`) 테스트:** `TestSymlinkEscapeBlockedByOsRoot`는 Windows 비관리자/Developer Mode 비활성 환경에서 `A required privilege is not held by the client` 오류로 `os.Symlink` 단계가 조기 반환된다(단, 비특권 Windows NTFS 디렉터리 Junction `mklink /J`에 대한 회귀 테스트는 `internal/handoff`와 `internal/workspace` 양쪽에서 실제로 생성·차단까지 통과함).
2. **실제 외부 LLM API 키를 이용한 라이브 통신 E2E:** Gemini, Anthropic, OpenAI/로컬 서버 실 키를 이용한 실네트워크 스트리밍·Gemini Files API 업로드/삭제·프롬프트 캐시 히트는 로컬 `httptest.NewTLSServer` 모의로 검증되었으며, 실제 제공자 엔드포인트와의 종단 간 확인은 사용자 키 환경에서 검증이 필요하다.
3. **Windows WebView2 실창 인터랙션 E2E:** `360×540` 최소 창·`420×680` 기본 창 레이아웃, `Always-on-Top` Pin 재기동 복원, 드로어 키보드 내비게이션, 실제 Windows DPAPI 자격증명 재시작 왕복은 가시적 데스크톱 세션에서 추가 확인이 필요하다.
