# Changelog

All notable changes to **CodeMentor** will be documented in this file.  
The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [0.2.0] - 2026-11-28

### Added
- **동적 추론 수준(`ReasoningLevel`) 설정 및 대화 중 전환**:
  - `SettingsDrawer`에서 모델별 `supportsReasoning` 스펙 표시/보정 및 기본 추론 수준(`default`, `off`, `minimal`, `low`, `medium`, `high`, `xhigh`) 저장 지원 (`SaveActiveModel` 시그니처 확장)
  - `ChatControlTelemetryBar`에서 현재 활성 키/제공자의 캐시된 모델 및 추론 수준을 대화 중 턴 단위로 즉시 변경 가능
  - HTTP 400 추론 파라미터 거부 시 `thinkingLevel` → `thinkingBudget` → `none` 자동 학습 및 `modelProfiles.reasoningParamMode` 영속화
- **실시간 토큰·컨텍스트·캐시 히트율 텔레메트리**:
  - 세션 첫 턴 `PinnedProjectMap` 고정(Prefix Pinning) 및 Anthropic `cache_control: ephemeral` 3-point 브레이크포인트 적용으로 KV 캐시 재사용성 강화
  - 3종 제공자 응답의 `cachedReadTokens`, `cacheWriteTokens`, `thoughtTokens`, `contextTokens` 집계 및 상단 `ChatControlTelemetryBar` 상세 팝오버·메시지 하단 표시
- **접힘식 추론 요약 (`▸ THINKING`)**:
  - 스트리밍 이벤트 `codementor:chat:thought_delta` 추가 및 메시지 내 본문과 분리된 기본 접힘 아코디언 렌더링
- **대화 중 자동 Hand-off 저장 (`Option A`)**:
  - 통합 조언자 루프 내 샌드박스 도구(`create_handoff_doc`, `update_handoff_doc`)를 통해 `<workspace>/_codementor_handoff/`에 `O_CREATE | O_EXCL` 및 SHA-256 소유권 검증으로 즉시 생성·갱신
  - `codementor:chat:handoff_action` 이벤트, 메시지 내 `HAND-OFF SAVED / UPDATED` 카드(원클릭 열기), `HandoffDrawer` 내 소유 문서 삭제(`DeleteHandoffDoc`) 추가
- **전용 대화 세션 관리 (`SessionsDrawer`)**:
  - `HeaderBar` `Sessions` 버튼 + 드로어 신설: 제목·모델 검색, 새 대화 생성, 인라인 제목 변경(`RenameSession`), 삭제(`DeleteSession` 시 원격 Gemini 업로드 파일 정리 옵션 반영), 세션별 누적 토큰·캐시 히트율 표시, 전체 대화 Markdown 복사
- **감사 시정 추가 기능 (`remediation_1.md`)**:
  - `WorkspaceService.RescanWorkspace` (디스크 추가·삭제 즉시 반영) 및 `WorkspaceService.PreviewFileMetaForModel` (턴별 모델/오버라이드 기준 첨부 미리보기)
  - `HandoffService.ForceDeleteHandoffDoc` (외부 수정 충돌 감지 후 사용자 명시 확인 시 강제 삭제)

### Changed
- 상단 4종 모드 탭(`ModeSegmentedBar`: `Review`/`Design`/`Evaluate`/`Hand-off`) 제거 및 통합 제3자 조언자 프롬프트로 일원화
- `MessageFeed` 상단 `HISTORY` 6개 칩 스트립 제거(세션 관리를 `SessionsDrawer`로 이관)
- Wails v3 바인딩 확장 (`5`개 서비스, `33`개 메서드, `7`개 Enum, `39`개 모델, `10`개 이벤트) 및 Windows `VersionInfo`(`build/config.yml`, `build/windows/info.json`, `frontend/package.json`)를 `0.2.0`으로 정렬
- 세션 삭제 원격 정리 계약을 `SettingsDrawer` `AutoDeleteRemoteOnSessionClose` 체크박스와 일치시키고, 원격 삭제 실패 시 세션을 보존해 `failed` 상태·`deleteError` 재시도 가능화 (`XPF-F002`)
- WebView API 키 입력의 단방향(저장 후 DOM 즉시 소거, 저장 키 재조회 불허) 및 Go 1.27 `ZeroBytes`/`LocalFree` 메모리 소거 계약 명문화 (`XPF-F001`)

### Security
- **HTTPS 후속 전송 및 오리진 기반 자격증명 경계 강화 (`SEC-F002`)**: `ValidateFollowUpTransferURL`, `SameOrigin`, `CheckSafeRedirect`를 통해 `https→http` 리다이렉트 및 평문 `X-Goog-Upload-URL`을 사전 거부하고 교차 오리진 시 `Authorization`/`x-api-key`/`x-goog-api-key` 헤더 제거
- **Hand-off `os.Root` 격리 및 삭제 정체성 검증 (`SEC-F003`)**: `_codementor_handoff/` 파일 생성·읽기·수정·삭제를 `os.OpenRoot` 핸들·Windows 리파스 포인트 차단·SHA-256 일치 검증에 결속
- **워크스페이스 내부 정션·ADS 비밀 우회 차단 (`SEC-F004`)**: `NormalizeRelPath` + `openSafeRegularFile`로 Windows ADS(`:`), 말단 `.`/공백, 세그먼트 리파스 포인트, `EvalSymlinks` 정식 경로 기반 Hard Denylist/`.gitignore` 재검사를 인덱싱·읽기·검색·첨부 전 경로에 통합 적용
- **Hand-off 쓰기 도구 이중 승인 게이트 (`SEC-F001`)**: 신뢰된 사용자 입력 기반 `AllowHandoffWrite || PromptRequestsHandoffWrite` 판정으로 미승인 턴에서 쓰기 도구 정의를 생략하고 실행 단계에서도 `ERR_HANDOFF_WRITE_NOT_AUTHORIZED` 차단

### Fixed
- **`SettingsDrawer` 모델 선택 되돌림 버그 수정**: 모델 드롭다운 변경 시 `$effect`가 `selectedModelID`/`selectedSpec`을 반응형으로 추적해 저장된 활성 모델 또는 첫 번째 모델로 즉시 되돌아가던 결함을 드로어 열림 경계(`open` false→true) + `untrack()` 초기화로 해결
- **컨텍스트 예산 이중 계산·모델별 첨부 불일치·새로고침 정적 인덱스 수정 (`IMP-F001..F003`)**: `loop.go`의 `projectMapToks` 중복 합산 제거, `App.svelte` 예산 식 정렬, `PreviewFileMetaForModel` 턴별 모델 연동, `RescanWorkspace` 연결
- **중단/오류/저장실패 유실 및 Markdown 무한루프 수정 (`DBG-F001..F005`)**: 취소·오류 시 누적 스트림 응답/사고 및 완료된 Gemini 원격 참조(`persistRemoteRefs`) 보존, SSE `error`/비정상 EOF(`ErrUnexpectedStreamEOF`) 처리, 최종 세션 저장 실패 시 `EventChatDone` 억제 및 `ERR_SESSION_SAVE_FAILED` 발행, `markdown.ts` 코드 펜스/문단 소비 가드 추가

## [0.1.0] - 2026-11-28

### Added
- **Phase 1 — 코어 & 보안 백본**:
  - Wails v3.1.0(`wails3`) 기반 Windows 프로젝트 스캐폴딩(`main.go`, `go.mod`, `Taskfile.yml`, `build/`)
  - `internal/session`: `%LOCALAPPDATA%\CodeMentor\` 경로 관리, 원자적 파일 쓰기, `DefaultConfig()`(Zero-Hardcoding), 세션 CRUD
  - `internal/secret`: Windows DPAPI(`CryptProtectData` Current User + `HKCU\Software\CodeMentor\InstallSalt` 결합 Entropy), `WithDecryptedKey` JIT 복호화 + `ZeroBytes`, `SecretRedactor`
  - `internal/workspace`: `os.OpenRoot` Read-Only 탐색, Hard Denylist, `.gitignore` 파서, 매직바이트 분류, 토큰 추정, 300라인/64 KiB 읽기 상한
  - `internal/handoff`: `_codementor_handoff/` 지연 생성, `os.O_CREATE|os.O_EXCL` 신규 생성, `handoff_registry.json` 소유권 및 SHA-256 충돌 검증
- **Phase 2–4 — 동적 모델 카탈로그, 멀티모달, 조언자 엔진 & 스위스 UI**:
  - `internal/llm/catalog`: Gemini(`/v1beta/models`), Anthropic(`/v1/models`), OpenAI 호환(`/v1/models`) 실시간 동적 조회 및 `ModelUserOverride` 병합
  - `internal/llm/multimodal`: 4-Tier 수집 파이프라인, Pure-Go `.docx`/`.xlsx` 추출기(Zip-Bomb `50 MiB`/`500`엔트리 방어), Gemini Files API Resumable Upload & `ACTIVE` 폴링
  - `internal/llm/providers`: Gemini, Anthropic, OpenAI 호환 SSE 스트리밍 및 Tool Calling 어댑터
  - `internal/advisor`: 4종 모드(`review`, `design`, `evaluate`, `handoff`) 및 Read-Only Tool(`list_dir`, `read_file`, `search_text`) 최대 8회 루프, Gemini Native OOXML HTTP 400 자동 폴백
  - `internal/app` & `frontend/src/`: 5개 Wails v3 서비스 + 8개 타입 안전 이벤트, `420 × 680` 기업형 스위스 Svelte 5 UI(`HeaderBar`, `WorkspaceStrip`, `ModeSegmentedBar`, `MessageFeed`, `Composer`, `FilesDrawer`, `HandoffDrawer`, `SettingsDrawer`) 및 단일 실행 파일 `bin/CodeMentor.exe` 빌드 완료

## [0.1.0-spec] - 2026-11-28

### Added
- Document-first 초기 설계 및 구현 명세 기준선 수립:
  - [spec.md](spec.md): 마스터 명세 (Wails v3 + Go 1.27 + Windows DPAPI + `os.OpenRoot` Read-Only + `_codementor_handoff/` `O_EXCL` 정책 + Zero-Hardcoding 동적 모델 카탈로그 + 4-Tier Gemini 멀티모달 파이프라인)
  - [designs.md](designs.md): `420 × 680` 카카오톡형 컴팩트 창 및 차분한 기업형 스위스 디자인 토큰·드로어 UX 명세
  - [DESIGN_DECISIONS.md](DESIGN_DECISIONS.md): 8건의 아키텍처 및 보안 결정 기록(`ADR-001` ~ `ADR-008`)
  - [IMPLEMENTATION_SUMMARY.md](IMPLEMENTATION_SUMMARY.md): 패키지 구조, 알고리즘 노트, 구현 순서
  - [BUILD_GUIDE.md](BUILD_GUIDE.md): Wails v3 Windows 빌드 가이드 및 안전 Brownfield 스캐폴딩 절차
  - [audit_roadmap.md](audit_roadmap.md): 4단계 구현 및 감사 게이트 로드맵
  - [README.md](README.md): 프로젝트 개요 및 문서 내비게이션
