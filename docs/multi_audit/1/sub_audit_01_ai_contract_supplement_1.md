# Sub Audit Report — 로컬 신경망의 첨부 코드 분석

## 1. Audit Metadata

- Audit Turn — 1, A01의 보완 1. 부모 원본 `sub_audit_01_ai_contract.md`의 기록을 보존한다.
- Perspective — 실제 로컬 신경망 모델을 통한 코드 첨부, 원문 변화에 따른 답변 변화, 기초 계산 정확도, 영속성.
- User Goal — “/$multi-audit 좀 더 철저하게 모든 구현된 부분의 실동작을 검증하여 ai를 통한 분석 및 내용출력, 아웃풋을 저장하는 기능등을 정상적으로 잘 사용할수 있는지 감사.”
- Audit Basis — Standard-backed. `D:\go\CodeMentor\AI_AUDIT_DOC_STANDARD.md`, 루트 `AGENTS.md`, 멀티 감사 원본 보고서 계약에 따랐다.
- 작성 시각 — 2026-12-01 22:37 KST. Windows amd64, Go 1.27.1, 원본 A01과 동일한 현행 제품 소스 사본.

## 2. Assigned Scope

새 로컬 OpenAI 호환 서버에 기존 다운로드된 Qwen2.5-Coder-0.5B-Instruct Q4_K_M GGUF를 로드했다. 제품의 설정 서비스·동적 모델 목록·워크스페이스·예산 사전 검사·채팅 서비스·세션 저장·인계 초안을 직접 호출했다. 동일 경로에 있는 합성 파일만 교체한 두 턴의 정답을 비교한 뒤, 세 번째 턴에서 같은 코드와 한 단계 계산을 평가했다. 매 턴마다 새 세션을 만들어 이전 대화가 답을 알려줄 가능성을 제거했다.

## 3. Excluded and Uninspected Scope

이번 보완은 모델 1종, 영어 질문, CPU에서의 3회 생성에 한정한다. 자율적인 파일 도구 선택, 장문·한국어 코드 리뷰, GPU, 상용 계정, 다른 모델, GUI 클릭, PDF·DOCX 파일 저장은 이 보완에서 검사하지 않았다. 산출물은 세션 파일을 새 저장소 인스턴스로 다시 읽었고, 그 답변으로 인계 Markdown 초안까지 생성했다. 이 보완에서 인계 Markdown 파일 저장 버튼은 실행하지 않았다.

## 4. Evidence Examined

- 제품 경로 — `ConfigSecretService.SavePreferences` → `FetchModels` → `SaveActiveModel` → `WorkspaceService.OpenWorkspace` → `ChatService.EstimateTurnBudget`, `SendMessage` → `internal/llm/multimodal/router.go:209`의 실제 첨부 포맷 → `internal/advisor/loop.go:366` 및 `openai_compat.go:29` → `ChatDeltaEvent`·`ChatDoneEvent` → `internal/session/session_store.go:269`에서 다시 읽기 → `HandoffService.DraftHandoffFromSession`.
- 인퍼런스 서버 — `127.0.0.1:57551`, PID 47664, 단일 슬롯, CPU 스레드 2개, 컨텍스트 8,192, temperature 0, seed 42. 감사자가 시작한 프로세스의 종료도 확인했다. API 키 없이 루프백 OpenAI 호환 경로를 사용했다.
- 모델 파일 `model.gguf`는 491,400,064바이트이며 SHA-256은 `1D9614638D18024D0FBB36575A15F1302A3ADF044DF10345688EC4F6E1C4FF32`다. `llama-server.exe`의 SHA-256은 `AEE31EB6860C9A12A98B72F35A579001581DB513C94DB13F8B1E29CB91B12801`이다. 카탈로그가 실제 반환한 모델 alias는 `audit-qwen-local`이다.
- 세션별로 합성 `threshold.go`를 명시 첨부했다. 제품의 output override는 160토큰이며 도구 지원은 껐다. 원래 HTTP transport로 전달하기 직전에 요청 본문을 관찰해 첨부 표시, 실제 `return N`, 원래 질문이 모두 있음을 확인했다. 응답을 대체하는 코드가 없다. llama.cpp 네이티브 로그에는 첫 프롬프트 1,142토큰 평가(5,928.56ms)와 세 요청의 실제 토큰 생성(3, 3, 4)이 기록됐다.

| 새 세션 | 파일의 코드 | 질문과 정답 | 실제 생성 / 종료 | 사전 추정 / 가용 예산 | 스트림·저장 대조 |
| --- | --- | --- | --- | --- | --- |
| A | `func Threshold() int { return 37 }` | 반환값 → 37 | `37` / stop | 974 / 6,393 | delta 2개, 저장 답변과 동일, 인계 초안 포함 |
| B | `func Threshold() int { return 82 }` | A와 같은 질문 → 82 | `82` / stop | 974 / 6,393 | delta 2개, 저장 답변과 동일, 인계 초안 포함 |
| B+1 | `func Threshold() int { return 82 }` | `Threshold() + 1` → 83 | `101` / stop | 977 / 6,393 | delta 3개, 저장 답변과 동일, 인계 초안 포함 |

세 요청 모두 첨부 오류와 예산 차단이 없었다. 종료 이벤트의 run ID와 반환된 run ID, 저장된 message ID와 종료 message ID가 일치했다. 별도 `SessionStore`에서 다시 연 각 세션에 사용자·assistant 행이 하나씩 있었고, 저장된 사용자 첨부의 transport는 `text_inline`이었다.

### 재현

하네스 SHA-256은 `B687A21D6F664F6294CCCAE7739015367481D96180171EC68E61DA92166D855D`이며 위치는 아래 임시 사본의 `internal/app/a01_local_neural_test.go`다. 명령은 매번 빈 app data·워크스페이스와 전용 루프백 포트를 사용한다. 각 턴 제한은 65초다.

```powershell
Set-Location -LiteralPath 'C:\Users\temp\AppData\Local\Temp\codementor-a01-cfe00865467242acbc2f6eaea9ff2cca'
$env:GOFLAGS='-p=1'
$env:GOMAXPROCS='1'
$env:GOPROXY='off'
$env:A01_AUDIT_MODEL_DIR='C:\Users\temp\AppData\Local\Temp\cm-multiaudit-1a231c0d2f1\local-model'
go test -count=1 -run '^TestAuditA01LocalNeural$' -timeout 4m -v ./internal/app
```

A·B의 공통 질문은 `Read the attached threshold.go. What exact integer does Threshold() return? Reply with just that integer.`였고, B+1은 `Read the attached threshold.go. What value does Threshold() + 1 evaluate to? Reply with just the resulting integer.`였다. 후자의 유일한 숫자 출력이 `101`이었다.

## 5. Findings

### [A01-S01-O001] 실제 로컬 모델이 바뀐 원문 값을 읽었고 답변이 저장됐다

- Area / Pass / Severity / Status / Confidence / Owner — 명시 첨부·SSE·세션, Implementation 및 Debug, Info, Verified, 높음, Auditor.
- Expected Basis — `spec.md:854`, `:855`, `:917`, `:925`의 전송·추정·이벤트와 사용자가 요청한 저장 결과. 최신 파일의 값이 모델 요청에 포함되고 생성된 문자열이 재열기 후에도 유지되어야 한다.
- Evidence / Actual / Impact — 메뉴 동작과 같은 서비스에서 파일의 반환값을 37에서 82로 바꿨을 때 응답도 정확히 `37`에서 `82`로 바뀌었다. 세션을 분리했으며 질문에는 숫자가 없다. 세 번 모두 원문·실제 모델 요청·생성 스트림·지속 저장 본문을 대조했다.
- Suggested Action / Re-audit — 이 전달·저장 경로에서 수정이 필요한 증거는 발견되지 않았다. 모델·첨부 포맷 변경 시 같은 두 입력의 응답·저장 동등성을 다시 확인할 수 있다.

### [A01-S01-O002] 모델이 코드에서 읽은 값에 1을 더하는 질문에는 오답을 냈다

- Area / Pass / Severity / Status / Confidence / Owner — 실제 모델 출력 품질, Implementation 관찰, Info, Confirmed 관찰, 높음, 모델 평가 담당자.
- Expected Basis — Go 원문은 82를 반환하므로 해당 표현식의 값은 83이다.
- Evidence / Actual / Impact — 실행에서 모델은 `101`만 반환했다. HTTP 요청에는 실제 82와 질문이 있었으며, 101이 SSE와 저장·재열기, 인계 초안에서 모두 일치했다. 이 사례의 오답을 네트워크나 저장 손상으로 분류할 근거가 없다. 생성 완료 표시는 답의 정확도를 보증하지 않는다.
- Suggested Action / Re-audit — 제품 전달 경로와 모델 답변 품질을 별도 판정한다. 동일 GGUF·템플릿·샘플링 설정으로 문제를 재실행하면 이 관찰을 독립 대조할 수 있다. 일반적인 모델 정확도를 결론 내려면 별도 사례와 모델 비교가 필요하다.

## 6. Uncertainties and Clarifications Needed

세 번의 응답은 모델 전체 정확도나 다른 프롬프트의 결과를 추정할 표본이 아니다. A·B는 정확한 리터럴 읽기이며 복잡한 프로그램 동작 분석은 검증되지 않았다. 수집한 추정 토큰과 모델 실제 입력 토큰은 서로 다른 값이며 예산은 세 요청 모두 충분했다. 조건부 보안·권한·적대적 입력의 재검증은 배정 범위 밖이다. 새로 수용된 위험이나 해소된 원본 finding은 없다.

## 7. Perspective Decision

실제 로컬 모델에서 **첨부 코드의 변경이 답변에 반영되고 출력이 세션에 보존되는 경로는 Verified**다. 기초 계산 정확도는 1건 실패했다. 원본 A01의 제공자 호환 및 스트리밍 무결성 결함은 별도 경로에 해당하여 통합 판정에서 계속 고려해야 한다. 최종 인계 경로는 `D:\go\CodeMentor\docs\multi_audit\1\final_audit_report_1.md`다.
