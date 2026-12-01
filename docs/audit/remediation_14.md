# 14차 감사(`audit_report_14.md`) 시정 조치 및 재검증 기록

- **작성 일시**: 2026-12-01 (KST)
- **대상 감사 보고서**: [`docs/audit/audit_report_14.md`](file:///d:/go/CodeMentor/docs/audit/audit_report_14.md)
- **검증 빌드 기준**: `CodeMentor v0.8.0` 이후 작업 트리 ([`bin/CodeMentor.exe`](file:///d:/go/CodeMentor/bin/CodeMentor.exe), `24,208,384 bytes`, SHA-256 `63992B16BA891EB54439B8D4644A4E93B1076329E4BAA6662E90961FD290E154`)
- **시정 대상 항목**: `IMP-F022` (Major), `DBG-F024` (Major), `DBG-F025` (Major), `IMP-F023` (Minor)
- **유지된 선행 항목**: Gemini HTTP 400 스키마 정화, Mermaid 자동 보정 폴백, Agent Browser/SEARCH 안내 배너, `lastExportDir` 기억, 13차 감사 `DBG-F023` 최상위 문서 HTTP 상태 보존(`internal/browser`)

---

## 1. 지적 항목별 근본 원인 및 시정 내역

| ID | 심각도 | 근본 원인 | 시정 내용 | 수정 파일 |
| --- | --- | --- | --- | --- |
| **`IMP-F022`** | Major | `HandoffDrawer.svelte`의 `renderHandoffSourceContainer()`가 편집 탭에서 분리된 `<div>`에 `renderMarkdown(content)` HTML만 채운 채 즉시 반환해 `.md-visual-stage`의 `Chart.js`/`Mermaid`가 전혀 렌더링되지 않고 원문 JSON/코드만 출력됨 | `richRender.ts`에 `pendingVisualRenders` `WeakMap` 추적과 `renderVisualsInContainer`·`destroyVisualsInContainer`를 추가하고, `HandoffDrawer.svelte`에 비동기 `withRenderedHandoffSource`를 도입해 편집 탭에서도 `document.body`에 부착된 `760px` 오프스크린 호스트(`opacity:0`)로 `Chart.js`/`Mermaid` 렌더링 및 2-프레임 안정화를 대기한 뒤 내보내기·서식 복사를 수행하고 `finally`에서 정리. `clipboard.ts` `inlineVisualsAsPNG`는 `.md-visual-error`의 오류 제목·원문을 보존하도록 보완 | [`frontend/src/lib/richRender.ts`](file:///d:/go/CodeMentor/frontend/src/lib/richRender.ts)<br>[`frontend/src/lib/clipboard.ts`](file:///d:/go/CodeMentor/frontend/src/lib/clipboard.ts)<br>[`frontend/src/components/HandoffDrawer.svelte`](file:///d:/go/CodeMentor/frontend/src/components/HandoffDrawer.svelte)<br>[`frontend/src/App.svelte`](file:///d:/go/CodeMentor/frontend/src/App.svelte) |
| **`DBG-F024`** | Major | `renderBlocksCanvasFallback`이 `image_png` 블록을 누락하고, `probeCtx.font`를 설정하지 않은 채 기본 `10px` 폰트로 폭을 측정한 뒤 `13px`로 그려 장문 오른쪽이 캔버스 밖(`~2254 > 1840 px`)으로 잘리며, `y > height`에서 조용히 중단 | `renderBlocksCanvasFallback`을 `async`로 전환해 `captureElementToDataURL`에서 이미 인라인화된 `sandbox`의 `ExportBlock[]`(`collectBlocksFromPreparedRoot`)를 전달받고 `image_png` 비트맵을 `decodeRasterDataUrl` + `ctx.drawImage`로 렌더링. 측정(`probeCtx`)과 그리기(`ctx`)에 동일 폰트 상수를 동기화하고 단어 경계 보존 줄바꿈(`wrapCanvasFallbackLines`)을 적용해 `right <= pixelWidth`를 보장하며, 텍스트+이미지 합산 높이가 `16,384 px` 초과 시 명시적 오류로 거부 | [`frontend/src/lib/exportCapture.ts`](file:///d:/go/CodeMentor/frontend/src/lib/exportCapture.ts) |
| **`DBG-F025`** | Major | `CleanupStaleExportTemp`가 앱 기동 시(`NewRuntime`) 활성 작업 여부를 확인하지 않고 `tmp_export/pdf-*` 전체를 일괄 `RemoveAll`해 동시 기동 시 진행 중인 PDF의 `doc.html`까지 삭제(`ERR_FILE_NOT_FOUND`) | `RenderPDFWithBrowser`가 `workDir` 생성 전 형제 잠금 파일(`pdf-*.lock`)에 OS 비차단 배타 잠금(`LockFileEx` / `Flock`)을 선행 획득하고 `activePDFDirs` 맵에 등록하며, `defer`에서 `workDir` → `lockFile` 해제·삭제 → `activePDFDirs` 해제 순으로 정리. `CleanupStaleExportTemp`는 `activePDFDirs` 또는 배타 잠금이 살아 있는 활성 디렉터리는 건너뛰고 비정상 종료 잔여물과 고아 `.lock`만 회수 | [`internal/export/lock_windows.go`](file:///d:/go/CodeMentor/internal/export/lock_windows.go)<br>[`internal/export/lock_other.go`](file:///d:/go/CodeMentor/internal/export/lock_other.go)<br>[`internal/export/pdf_export.go`](file:///d:/go/CodeMentor/internal/export/pdf_export.go) |
| **`IMP-F023`** | Minor | `tokens.css` `@media print`가 `@page { size: A4; }`와 `#codementor-print-stage table, pre { break-inside: avoid; }`를 고정 적용해 `5`열 이상 광폭 표도 세로 출력되고 1페이지에 제목만 남은 채 2페이지부터 표가 시작됨 | `detectMaxTableColumnsInDOM` 및 `triggerIsolatedPrint`가 `5`열 이상 표에 `<style id="codementor-print-page-style">`로 `@media print { @page { size: A4 landscape; margin: 14mm; } }`를 동적 주입·복원(`afterprint`)하고, `tokens.css`에서 `table`/`pre` `break-inside: avoid`를 해제하고 `break-inside: auto`·`thead { display: table-header-group; }`·`tr { break-inside: avoid; }`·제목 `break-after: avoid`·`print-color-adjust: exact` 적용 | [`frontend/src/lib/exportCapture.ts`](file:///d:/go/CodeMentor/frontend/src/lib/exportCapture.ts)<br>[`frontend/src/styles/tokens.css`](file:///d:/go/CodeMentor/frontend/src/styles/tokens.css) |

### 명세 및 변경 이력 동기화
- [`spec.md`](file:///d:/go/CodeMentor/spec.md) §17.7: `IMP-F022`, `DBG-F024`, `DBG-F025`, `IMP-F023` 계약 반영
- [`CHANGELOG.md`](file:///d:/go/CodeMentor/CHANGELOG.md) `## [Unreleased]`: 14차 감사 시정 내역 추가

---

## 2. 상시 회귀 테스트·정적 검사·프로덕션 빌드

1. **프론트엔드 단위 테스트 (`cd frontend && npm test`) — `6/6` 스크립트 통과**:
   - `test-markdown.mjs` (`29.92ms`), `test-skill-markdown.mjs`, `test-clipboard.mjs`, `test-export.mjs` (기존 8종 + 신규 `IMP-F022` 오류 제어군·`DBG-F024` 2D 폴백 이미지/폰트/높이 가드·`IMP-F023` 인쇄 포트레이트/랜드스케이프 동적 `@page` 및 `afterprint` 정리 3종 추가), `test-browser-ui.mjs`, `test-mermaid-repair.mjs`
2. **프론트엔드 타입·Svelte 검사 (`npm run check`)**: `svelte-check found 0 errors and 0 warnings`
3. **프론트엔드 프로덕션 번들 (`npm run build`, `vite v8.4.0`)**: `1888 modules transformed`, `✓ built in 5m 44s`
4. **백엔드 정적 분석 (`go vet ./...`)**: 경고 `0`건 통과
5. **백엔드 레이스 테스트 (`go test -p=1 -race -count=1`) — `15/15` 패키지 `0` 레이스 통과**:
   - 동반 실행(메모리 부하 중 `internal/app` 1회 TSan `mmap` 한도 `error code: 1455` 외 `14/14` 통과): `advisor` `2.517s`, `browser` `19.547s`, `export` `4.458s`(`TestCleanupStaleExportTempPreservesLockedActiveWorkDir` 포함), `gitremote` `3.304s`, `handoff` `2.211s`, `llm` `2.786s`, `llm/catalog` `3.003s`, `llm/multimodal` `9.522s`, `llm/providers` `3.140s`, `search` `3.095s`, `secret` `2.099s`, `session` `2.574s`, `skills` `3.252s`, `workspace` `2.695s`
   - 단독 재실행(`go test -p=1 -parallel=1 -race -count=1 ./internal/app ./internal/export ./internal/browser`): `internal/app` `11.234s`, `internal/export` `4.321s`, `internal/browser` `18.315s` **PASS**
6. **프로덕션 실행 파일 재빌드 ([`bin/CodeMentor.exe`](file:///d:/go/CodeMentor/bin/CodeMentor.exe))**:
   - 크기: `24,208,384 bytes` (`2026-12-01 오후 10:01:11`)
   - SHA-256: `63992B16BA891EB54439B8D4644A4E93B1076329E4BAA6662E90961FD290E154`

---

## 3. 실파일 종단 비교 재검증 (격리 사본 + Audit #14 프로브 `replay.ps1 -Backend`)

[`docs/audit/evidence/audit_10_probes.patch`](file:///d:/go/CodeMentor/docs/audit/evidence/audit_10_probes.patch) 및 [`docs/audit/evidence/audit_14_probes.patch`](file:///d:/go/CodeMentor/docs/audit/evidence/audit_14_probes.patch)를 임시 격리 사본에 적용하고(`verify-findings.py` `16/16 PASS`, `TestAudit14PDFService` `6/6 PASS`, Windows OCR 및 `pypdf`/`Pillow` 실측 완료 후 임시 디렉터리 파기), 모든 비교군에서 실물 산출물을 확인했다.

### 3.1 Hand-off 편집 vs 미리보기 (`IMP-F022`)
같은 5열 표 + 빨간 `Chart.js` 막대 차트 + `HANDOFF-FINAL` 마커 입력 기준:

| 포맷 | 편집 탭 결과 | 미리보기 탭 결과 | 비고 |
| --- | --- | --- | --- |
| `DOCX` | `11,405B`, `word/media/` `1`건, 빨간 픽셀 `68,641`, `five`·`HANDOFF-FINAL` 포함 | `9,524B`, `word/media/` `1`건, 빨간 픽셀 `24,965`, `five`·`HANDOFF-FINAL` 포함 | 양쪽 모두 차트·5열 표·종료 마커 포함(편집 오프스크린 폭 `760px` > 미리보기 드로어 폭 차이) |
| `PDF` | `36,058B`, `1`p 가로(`841.92×594.96 pt`), 이미지 `1`건, 빨간 픽셀 `68,641`, `five`·`HANDOFF-FINAL` | `34,412B`, `1`p 가로(`841.92×594.96 pt`), 이미지 `1`건, 빨간 픽셀 `24,965`, `five`·`HANDOFF-FINAL` | 5열 표 자동 가로 및 차트 보존 일치 |
| `PNG` | `96,738B`, `1840×1156 px`, 빨간 픽셀 `274,747`, 하단 OCR `HANDOFF-FINAL` | `94,349B`, `1840×1156 px`, 빨간 픽셀 `100,336`, 하단 OCR `HANDOFF-FINAL` | 양쪽 모두 차트 색상 및 끝 표지 확인 |
| `JPG` | `73,773B`, `1840×1156 px`, 빨간 픽셀 `274,587`, 하단 OCR `HANDOFF-FINAL` | `66,620B`, `1840×1156 px`, 빨간 픽셀 `100,330`, 하단 OCR `HANDOFF-FINAL` | 양쪽 모두 차트 색상 및 끝 표지 확인 |

- **구문 오류 제어군(`flowchart LR\n A --> ]` + `BAD-CTRL-END`)**:
  - 편집 탭 vs 미리보기 탭 모두 `DOCX`(`media=0`, `Mermaid 구문 오류` 제목 및 `flowchart LR`·`BAD-CTRL-END` 원문 보존), `PDF`(`imgs=0`, 오류 제목·원문·종료 마커 보존), `PNG`(`1840×638`, `59,508B` 동일), `JPG`(`1840×638`, `58,213B` 동일) 확인.

### 3.2 기본 vs 2D 캔버스 폴백 PNG/JPG (`DBG-F024`)
- **차트 색상 보존**: 기본 `chartNormal.png` (`64,053B`, `1840×804`, 빨간 픽셀 `127,697`) 대비 `<foreignObject>` `3`회 실패 유발 후 2D 폴백 `chartFallback-png.png` (`62,524B`, `1840×772`, 빨간 픽셀 `127,697`) 및 `chartFallback-jpg.jpg` (`38,477B`, `1840×772`, 빨간 픽셀 `127,695`) 모두 빨간 차트 픽셀이 동일하게 유지됨.
- **오른쪽 줄 끝 경계 및 OCR**: `fallback.lines` `8`줄 전부 `right <= pixelWidth` 통과(오버플로 `0`건, 최대 `1757.99 / 1840 = 0.9554`), `'W'×200 + ' WRAP-END'`는 `68+68+64`자 줄바꿈 후 마지막 줄에 `WRAP-END` 온전 배치(`right=207.26 <= 1840`), `wrapFallback-bottom.png` Windows OCR 판독 결과 `"Wrapping Wrapping WRAP-END"`. `wide-png-bottom.png`/`wideAlt-png-bottom.png`에서도 `R072`, `EDGE072`, `FINAL-WIDE`, `WWWWWWWWWWWW` 확인.
- **높이 한도 가드**: `oversize` (`1150`행) 저장 시 오류 배너 `"이미지 높이가 WebView2 최대 한도(16,384 px)를 초과합니다. 장문 전체는 PDF 또는 DOCX로 저장하세요."` 출력, `saved=false`로 불완전 저장 차단.

### 3.3 단일 vs 동시 PDF 실행 및 비정상 종료 잔여물 정리 (`DBG-F025`)
`TestAudit14PDFService` `6/6` 케이스 전부 `Audit document`, `BEGIN_CONTENT`, `END_CONTENT` 텍스트 추출 및 `tmp_export` 잔여 엔트리 `0`건 확인:

| 케이스 | 호출 추적 로그 (`input=true` 여부) | PDF 크기 / 본문 마커 |
| --- | --- | --- |
| `control` (단일 기본) | `msedge.exe 1 input=true` | `19,355B`, `1p`, `BEGIN_CONTENT` & `END_CONTENT` |
| `retry` (1회 실패 재시도) | `msedge.exe 1 input=true`, `msedge.exe 2 input=true` | `19,355B`, `1p`, `BEGIN_CONTENT` & `END_CONTENT` |
| `alternate` (보조 브라우저 폴백) | `msedge.exe 1/2 input=true`, `chrome.exe 1 input=true` | `19,341B`, `1p`, `BEGIN_CONTENT` & `END_CONTENT` |
| `concurrent` (동시 `NewRuntime` 기동) | `msedge.exe 1 input=true` | `19,355B`, `1p`, `BEGIN_CONTENT` & `END_CONTENT` |
| `control-custom` (단일 사용자 경로) | `msedge.exe 1 input=true` | `19,355B`, `1p`, `BEGIN_CONTENT` & `END_CONTENT` |
| `concurrent-custom` (동시 + 사용자 경로) | `msedge.exe 1 input=true` | `19,355B`, `1p`, `BEGIN_CONTENT` & `END_CONTENT` |

### 3.4 직접 PDF vs 인쇄 폴백 (`IMP-F023`)

| 항목 | 직접 PDF (`narrow-pdf.pdf` / `wide-pdf.pdf`) | 인쇄 폴백 (`print/output/narrow.pdf` / `wide.pdf`) |
| --- | --- | --- |
| `4`열 표 (`narrow`) | `1p`, 세로 `594.96×841.92 pt`, 1페이지 `Portrait proof`·`R001`·`FINAL-NARROW` | `1p`, 세로 `594.96×841.92 pt`, 1페이지 `Portrait proof`·`R001`·`FINAL-NARROW` |
| `5`열 72행 표 (`wide`) | `4p`, 전 페이지 가로 `841.92×594.96 pt`, 1페이지 `Layout proof` + `R001`, 2~4페이지 헤더(`ROWID`..`RIGHTEDGE`) 반복, 4페이지 마지막 셀 `EDGE072` & `FINAL-WIDE` | `4p`, 전 페이지 가로 `841.92×594.96 pt`, 1페이지 `Layout proof` + `R001`, 2~4페이지 헤더(`ROWID`..`RIGHTEDGE`) 반복, 4페이지 마지막 셀 `EDGE072` & `FINAL-WIDE` |

### 3.5 선행 회귀(Mermaid 자동 보정 · Browser 안내 배너) 유지 확인
- `diagrams` (`run/ui.json`): `repaired=true`(23개 라벨 유지), `clean=true`, `sequence=true`, `edges=true`, `bad=false` (`Mermaid 구문 오류` + 원문 유지), `strayDiagrams=0`.
- `browserNotice` (`run/ui.json`): 툴팁·안내 문구(`브라우저는 웹페이지 열람 전용입니다`) 및 `[검색 설정]`(`searchProof=1`)·`[자율 탐색 설정]`(`browserProof=1`) 버튼 동작 확인.

---

## 4. 기존 `docs/audit/` 파일 무결성 확인

기존 [`docs/audit/`](file:///d:/go/CodeMentor/docs/audit) 내 59개 보고서·증빙 파일(14차 보고서 [`audit_report_14.md`](file:///d:/go/CodeMentor/docs/audit/audit_report_14.md) SHA-256 `21013B274F9C54EF5F3AF1270ED63384790DBFE42012B4AB969BD9E02910AC23` 및 `evidence/audit_14_*` 5개 파일 포함)은 일절 수정·삭제하지 않았으며, 본 시정 기록([`remediation_14.md`](file:///d:/go/CodeMentor/docs/audit/remediation_14.md))만 신규 추가하였다.

| 신규·검증된 14차 산출물 | 크기 (Bytes) | SHA-256 |
| --- | ---: | --- |
| `docs/audit/audit_report_14.md` (원본 유지) | 13,895 | `21013B274F9C54EF5F3AF1270ED63384790DBFE42012B4AB969BD9E02910AC23` |
| `docs/audit/evidence/audit_14_comparison.png` (원본 유지) | 50,291 | `A7A50D9769FA447B0F452281E13C5B05B1D8E8D5609EAEC274D97E0A35095688` |
| `docs/audit/evidence/audit_14_pages.png` (원본 유지) | 108,641 | `13D4DE4176489D67A55AD1DD2F0AE8EEAAFEB58E9A5FBBCFD26BDA7EFAF9725E` |
| `docs/audit/evidence/audit_14_probes.patch` (원본 유지) | 39,806 | `93CAA15D16717C2485CD7A3D585CF2D465686FBC7D1DFD05568AE5DADFB2F934` |
| `docs/audit/evidence/audit_14_results.json` (원본 유지) | 33,595 | `8B00AC4E9E19F50C7C3D9CBEE32DCBCF56BA59E1A726FE2D7957871DBB93E3F0` |
| `docs/audit/evidence/audit_14_samples.zip` (원본 유지) | 6,191,682 | `F4ACF0D02F4C9ADFD550A41AB87A19B0AF13649F17FA822F4E169A2357A09066` |
| [`bin/CodeMentor.exe`](file:///d:/go/CodeMentor/bin/CodeMentor.exe) (시정 후 재빌드) | 24,208,384 | `63992B16BA891EB54439B8D4644A4E93B1076329E4BAA6662E90961FD290E154` |
