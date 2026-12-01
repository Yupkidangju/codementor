# Audit #10 시정 보고서 (`remediation_10.md`)

- **작성 시각**: 2026-12-01T01:47:00+09:00
- **대상 보고서**: [`docs/audit/audit_report_10.md`](audit_report_10.md) (원본 불변 유지 · 9차 `DBG-F012`/`IMP-F016`은 10차 감사에서 **Verified** 종료됨)
- **대상 버전**: `0.7.0` (`bin/CodeMentor.exe` `23,558,656` bytes / `22.47 MiB`, SHA-256 `C8A07EEFA3749B2BF5EF2D5A9C090282743F0A45D0C9FF7A8C1FD6867A1B6C8F`)

---

## 1. Audit #10 발견 항목별 대조·원인 및 시정 내역

| 항목 | 심각도 | 핵심 원인 | 명세/문서 및 코드 시정 내용 |
| --- | --- | --- | --- |
| `IMP-F017` | Major | `extractPptxRaw`가 ZIP 엔트리의 `ppt/slides/slideN.xml` 파일명 숫자만으로 슬라이드를 정렬해 프레젠테이션의 실제 슬라이드 배치(`p:sldIdLst` + `presentation.xml.rels`) 변경 시 옛 순서(`BUILD → RELEASE`)로 추출되었으며, 현행 명세(`spec.md`)에도 ‘숫자순’으로 기술되어 있었음 | **명세/설계 동기화**: [`spec.md`](../../spec.md#L359), [`DESIGN_DECISIONS.md`](../../DESIGN_DECISIONS.md#L193)(`ADR-016`), [`CHANGELOG.md`](../../CHANGELOG.md)의 PPTX 계약을 발표 순서(`p:sldIdLst` + `presentation.xml.rels` 기준 표시 순번, 미존재 시 `slideN.xml` 숫자순 폴백)로 갱신.<br>**구현 시정**: [`office_extract.go`](../../internal/llm/multimodal/office_extract.go#L950-L1270)에 `resolvePptxPresentationSlides`·`parsePresentationSlideRelIDs`·`parseOOXMLRels`·`resolveOOXMLRelTarget` 추가(`_rels/.rels` `officeDocument` 해석, `<p:sldIdLst>` 내 `<p:sldId r:id="...">` 네임스페이스/관계 ID 해석, `External` 및 `..` 경로 탈출 차단, 중복 제거, 기존 `totalRead`/`MaxOfficeDecompressedBytes`·`MaxPptxSlides` 한도 보존). 출력 헤딩/아웃라인은 발표 순번(`## Slide 1`, `## Slide 2`)으로 부여하고 `resolvePptxNotesPath`는 실제 슬라이드 경로의 `.rels` 관계를 우선해 재정렬 후에도 각 슬라이드의 표·발표자 노트가 원 슬라이드에 정확히 귀속되도록 수정(`sldIdLst`/`.rels`가 없는 최소 ZIP은 `slideN.xml` 숫자순 폴백 유지) |
| `IMP-F018` | Minor | `exportCapture.ts`가 `<p>`/`<blockquote>`/`<li>`를 평문 `text` 단일 문자열로 직렬화하고 `docx_writer.go`가 문단 전체를 단일 `<w:r>`로 기록해 문단 내 `<strong>`/`<em>`/`<code>`/`<del>` 구분이 `word/document.xml`에서 소실됨 | [`internal/export/types.go`](../../internal/export/types.go#L17-L38)에 `TextRun` (`text`, `bold`, `italic`, `code`, `strike`) 및 `ExportBlock.Runs`·`ExportBlock.ItemRuns` 추가(기존 `Text`/`Items`와 100% 하위 호환). [`docx_writer.go`](../../internal/export/docx_writer.go#L63-L137) 및 [`docx_writer.go`](../../internal/export/docx_writer.go#L273-L343) (`splitRunsByNewline`, `writeFormattedRun`, `writeStyledParagraphRuns`)에서 OOXML `<w:rPr>`(`<w:b/><w:bCs/>`, `<w:i/><w:iCs/>`, `<w:strike/>`, inline `<w:rFonts>`+음영)를 구간별로 기록. [`exportCapture.ts`](../../frontend/src/lib/exportCapture.ts#L68-L171)에 `extractInlineRuns` 추가해 `P`/`BLOCKQUOTE`/`LI`/고아 인라인 노드의 공백 정규화 + 혼합 서식 구간 생성(`bindings/.../models.ts` `81` 모델 재생성) |
| `DBG-F020` | Major | 차트 블록 자체(`button[data-export-block="visual"]` → `.md-visual-block`)를 내보내기로 전달할 때 `cloneSourceIntoSandbox` / `cloneCleanSandbox`가 루트 요소의 `childNodes`만 복사해 최상위 `.md-visual-block`(및 `.md-code-block`) 래퍼가 탈락하고, `inlineVisualsAsPNG`도 하위 `querySelectorAll('.md-visual-block')`만 탐색해 DOCX/PDF/PNG/JPG 모두 차트 캔버스가 누락됨 | [`frontend/src/lib/clipboard.ts`](../../frontend/src/lib/clipboard.ts#L21-L39), [`clipboard.ts`](../../frontend/src/lib/clipboard.ts#L203-L234), [`clipboard.ts`](../../frontend/src/lib/clipboard.ts#L305-L311)에서 `SELF_PRESERVING_SELECTOR`(`.md-visual-block`, `.md-code-block`, `table`, `pre`, `img`, `p`, `blockquote`, `ul`, `ol`, `h1..h6`)에 해당하는 단일 요소가 루트로 전달되면 루트 자체를 복제·보존하고 `collectVisualBlocks`가 루트와 하위를 모두 수집해 `<canvas>`/`<svg>`를 `2x` PNG `<img>`로 치환. [`exportCapture.ts`](../../frontend/src/lib/exportCapture.ts#L1-L10), [`exportCapture.ts`](../../frontend/src/lib/exportCapture.ts#L416-L475)는 중복 클론 함수를 제거해 `cloneSourceIntoSandbox`를 재사용하고 `waitForHostImagesDecoded`로 인라인 이미지 디코딩 완료 후 크기를 측정해 캡처하도록 수정 |
| `DBG-F021` | Major | `pdf_extract.go`가 페이지 전체에서 공유하는 `visitedForms` 집합을 해제 없이 영구 마킹해 동일 페이지에서 같은 Form XObject(`/Stamp Do`)를 세 번 호출해도 첫 호출 이후 두 번째·세 번째 호출이 무시됨 | [`internal/llm/multimodal/pdf_extract.go`](../../internal/llm/multimodal/pdf_extract.go#L24-L28), [`pdf_extract.go`](../../internal/llm/multimodal/pdf_extract.go#L711-L756), [`pdf_extract.go`](../../internal/llm/multimodal/pdf_extract.go#L841-L860)에서 공유 `visitedForms`를 현재 재귀 경로 활성 집합 `activeForms`로 전환해 재귀 복귀 시 `delete(activeForms, ref.num)`로 즉시 해제(직접·간접 순환 참조는 여전히 차단)하고 `maxPDFFormDepth = 8`, `maxPDFFormCallsPerPage = 256`, `maxPDFPageOutputBytes = 128 KiB` 및 `maxPDFStreamDecompressed`/`maxPDFTotalDecompressed` 가드 아래 반복 호출을 모두 추출 |

---

## 2. 상시 회귀 테스트 추가 내역

- [`internal/llm/multimodal/multimodal_test.go`](../../internal/llm/multimodal/multimodal_test.go#L748-L839):
  - `TestExtractPptxSlideOrderNotesTablesAndZipBomb` (표시 순번 `## Slide 1` → `## Slide 2` 계약 반영) 및 `TestExtractPptxPresentationOrderAndNotesBinding` (정상·재정렬 `p:sldIdLst` 순서, `BUILD` 노트/표 귀속 분리, 외부 링크 및 `..` 경로 탈출 차단)
- [`internal/llm/multimodal/multimodal_test.go`](../../internal/llm/multimodal/multimodal_test.go#L1201-L1281):
  - `TestExtractPDFTextRepeatedFormXObjectAndCycleGuard` (직접 3회 vs Form XObject 3회 동일 추출, `FormA ↔ FormB` 순환 참조 안전 종료, 300회 반복 호출 `maxPDFFormCallsPerPage = 256` 상한 검증)
- [`internal/export/export_test.go`](../../internal/export/export_test.go#L213-L337):
  - `TestBuildDOCXInlineFormattingRunsAndCompat` (`Normal` / `BOLDMARK` / `and` / `ITALICMARK` / `normal.` 5개 구간 `<w:rPr>` 정확성 + 중첩 `bold+italic+code+strike` + 목록 `ItemRuns` + 평문 하위 호환 + `ExtractDocx` 왕복 검증)
- [`frontend/scripts/test-export.mjs`](../../frontend/scripts/test-export.mjs#L50-L150):
  - `extractInlineRuns` 혼합 서식·목록·인용 직렬화 검증 및 단독 `.md-visual-block`(모의 차트 캔버스) / `.md-code-block` 루트 전달 시 `domToExportBlocks`·`buildPrintableHTML` 정합성 검증

---

## 3. 종합 검증 결과 (최종 수정 후 재실행 기준)

### 3.1 바인딩 · 정적 검사 · 단위/레이스 테스트 · 프론트엔드 · 릴리즈 빌드

| 검증 항목 | 명령 / 환경 | 결과 | 비고 |
| --- | --- | --- | --- |
| Wails 바인딩 | `wails3 generate bindings -clean=true -ts -i` | PASS | `277 Packages, 9 Services, 79 Methods, 11 Enums, 81 Models, 15 Events` (`12.1228761s`) |
| 프론트엔드 검사 | `npm run check` (`svelte-check --tsconfig ./tsconfig.json`) | PASS | `0 errors and 0 warnings` |
| 프론트엔드 단위 테스트 | `npm test` (4개 스위트) | PASS | `test-markdown.mjs` (`24.41ms for tricky fences`), `test-skill-markdown.mjs` (`YAML 1.2 round-trip PASS`), `test-clipboard.mjs`, `test-export.mjs` |
| 프론트엔드 프로덕션 빌드 | `npm run build` (`vite v8.4.0 --mode production`) | PASS | `1,882 modules transformed` (`9m 18s` / `.\build.ps1 -SkipTests` 내 `1m 26s`) |
| Go 정적 검사 | `go vet ./...` | PASS | 경고 `0`건 |
| Go 단위 테스트 | `go test -count=1 ./internal/...` | PASS | `14/14` 패키지 전량 통과 (`advisor 0.788s`, `app 6.041s`, `export 3.724s`, `gitremote 3.340s`, `handoff 0.748s`, `llm 2.637s`, `llm/catalog 2.760s`, `llm/multimodal 3.762s`, `llm/providers 2.750s`, `search 2.833s`, `secret 1.206s`, `session 1.765s`, `skills 3.275s`, `workspace 2.697s`) |
| Go 데이터 레이스 | `CGO_ENABLED=1` (MinGW-w64 `C:\LocalDev\tools\mingw64\bin`) `go test -race -count=1 ./internal/...` | PASS | `14/14` 패키지 전량 통과 (`advisor 3.928s`, `app 8.974s`, `export 5.176s`, `gitremote 2.968s`, `handoff 1.959s`, `llm 2.215s`, `llm/catalog 2.523s`, `llm/multimodal 10.052s`, `llm/providers 2.614s`, `search 2.663s`, `secret 2.005s`, `session 2.312s`, `skills 3.101s`, `workspace 2.922s` — 데이터 경합 `0`건) |
| Windows 실행 파일 빌드 | `.\build.ps1 -SkipTests` (`383.32s`, 직전 전체 게이트 통과 후 실행) | PASS | `bin/CodeMentor.exe` `23,558,656` bytes (`22.47 MiB`), `ProductVersion = 0.7.0`, `FileVersion = 0.7.0`, SHA-256 `C8A07EEFA3749B2BF5EF2D5A9C090282743F0A45D0C9FF7A8C1FD6867A1B6C8F` |

### 3.2 Audit #10 원본 프로브 및 정상 대조군 재실행 (`audit_10_probes.patch`)

격리 임시 복사본에서 `D:/go/CodeMentor/docs/audit/evidence/audit_10_probes.patch`를 무수정 적용(`git apply --check --whitespace=error` 통과) 후 실행했습니다.

1. **문서 입력 추출 (`TestAudit10PresentationOrder` · `TestAudit10ReusablePDFText`)**:
   - `gen-input.py` 생성물 (`python-pptx`·`reportlab`·`pypdf`·`Pillow` via `uv run`):
     - `TestAudit10PresentationOrder/normal.pptx`: `BUILD first=true` (**PASS**)
     - `TestAudit10PresentationOrder/reordered.pptx`: `BUILD first=false` (**PASS**)
     - `TestAudit10ReusablePDFText/plain.pdf`: `expected=3 extracted=3` (**PASS**)
     - `TestAudit10ReusablePDFText/forms.pdf`: `expected=3 extracted=3` (**PASS**) (`1.955s`)
   - 동결된 10차 감사 원본 입력 [`audit_10_samples.zip`](evidence/audit_10_samples.zip) (`input/`):
     - 동일 `TestAudit10PresentationOrder` / `TestAudit10ReusablePDFText` 4개 하위 케이스 모두 동일 출력(`BUILD first=true`/`false`, `extracted=3`/`3`)으로 **PASS** (`1.645s`)

2. **브라우저 저장·복사 및 독립 판독 (`audit-server.exe` + 헤드리스 Microsoft Edge + `capture.cjs` + `verify-export.py`)**:
   - 호스트에 Poppler `pdftoppm.exe`가 없어 격리 임시 디렉터리의 `CM_AUDIT_PDFTOPPM` 래퍼(`pypdfium2` + `Pillow`, `-f 1 -l 1 -r 75 -singlefile -png` 동일 75 DPI PNG 렌더링 규격)로 무수정 `verify-export.py`를 실행했으며, Playwright Core(`rea-agents\node_modules\playwright-core`) + 헤드리스 Edge와 `pypdf`/`Pillow` 판독으로 **17/17 checks PASS**를 확인했습니다.

| 검증 항목 (`verify-export.py`) | 시정 전 (`audit_10_results.json`) | 시정 후 (`decoded.json` / `ui.json`) | 판정 |
| --- | --- | --- | --- |
| 정상 대조군 13개 (`sourceChart`, `sourceInline`, `scale=1.1`, `richCopy`, `selectionPlain`, `whole{Doc,PDF,PNG,JPG}Chart`, `wholePDFEnd`, `{long,short}TextPNG`) | PASS (`31,836` src px, `wholeDoc` `32,015`, `wholePDF` `19,630`, `wholePNG` `127,697`, `wholeJPG` `127,696`) | PASS (`31,836` src px, `wholeDoc` `32,015`, `wholePDF` `19,507`, `wholePNG` `127,697`, `wholeJPG` `127,696`, `longA≠longB`, `shortA≠shortB`, `FINALMARK` 포함) | **PASS** |
| `blockDocChart` (`chartDoc.docx` `10,100` bytes) | `drawings=0`, `media=[]`, `embeddedRed=[]` (**FAIL**) | `drawings=1`, `media=["word/media/image1.png"]`, `embeddedRed=[32015]` | **PASS** |
| `blockPNGChart` (`chartImage.png` `45,567` bytes) | `size=[1360, 624]`, `redPixels=0` (**FAIL**) | `size=[1360, 676]`, `redPixels=127,697` | **PASS** |
| `blockPDFChart` (`chartPDF.pdf` `13,095` bytes) | `images=0`, `render=[620, 877]`, `redPixels=0` (**FAIL**) | `images=1`, `render=[620, 877]`, `redPixels=19,691` | **PASS** |
| `blockJPGChart` (`chartJPG.jpg` `28,636` bytes) | `size=[1360, 624]`, `redPixels=0` (**FAIL**) | `size=[1360, 676]`, `redPixels=127,695` | **PASS** |
| `inlineWord` (`wholeDoc.docx` `word/document.xml`) | `markerRuns=[{text:"Normal BOLDMARK and ITALICMARK normal.", bold:false, italic:false}]` (**FAIL**) | `text`에 `"Normal "`, `"BOLDMARK"`, `" and "`, `"ITALICMARK"`, `" normal."` 분리; `markerRuns=[{text:"BOLDMARK", bold:true, italic:false}, {text:"ITALICMARK", bold:false, italic:true}]` | **PASS** |

3. **인접 회귀 — 단독 Mermaid·코드 블록 4형식 직접 저장 (`audit-server.exe` + 헤드리스 Edge)**:
   - **Mermaid 단독 저장**: DOCX `19,825` bytes(`drawings=1`, `word/media/image1.png` `336×328`), PDF `19,330` bytes(`images=1`), PNG `73,733` bytes(`1360×852`), JPG `37,533` bytes(`1360×852`) — 모두 그림 실체 보존 확인.
   - **Go 코드 단독 저장**: DOCX `2,358` bytes(`ADJ_CODE_OK` 포함), PDF `30,256` bytes(`ADJ_CODE_OK` 포함), PNG `25,664` bytes(`1360×318`), JPG `22,604` bytes(`1360×318`) — 모두 코드 본문 보존 확인.

### 3.3 9차 복구 회귀 재실행 (`audit_9_recovery_probes.patch`, MinGW `-race`)

격리 임시 복사본에서 `D:/go/CodeMentor/docs/audit/evidence/audit_9_recovery_probes.patch`를 적용해 `CGO_ENABLED=1 go test -race -count=1 -v -run '^TestAudit9' ./internal/app` 실행(`ok codementor/internal/app 3.896s`):
- `TestAudit9StyleRollbackFailureReopenAndPartialLegacyMigration` (4 하위 케이스): **PASS** (`0.47s`)
- `TestAudit9ReopenAfterFailedRollback`:
  - `rollbackFailure=false`: `disconnectedAfterSync=false reopened=true displayed=1111111 mounted=1111111` (**PASS**)
  - `rollbackFailure=true`: `disconnectedAfterSync=true reopened=true displayed=1111111 mounted=1111111` (**PASS**)
- `TestAudit9MigrationRegistryFailure`:
  - `registryLocked=false`: `openSuccess=true mounted=true currentSession/Doc=1/1 oldSession/Doc=0/0` → `retry currentSession/Doc=1/1 oldSession/Doc=0/0` (**PASS**)
  - `registryLocked=true`: `openSuccess=false mounted=true currentSession/Doc=1/0 oldSession/Doc=0/1` → `retry currentSession/Doc=1/1 oldSession/Doc=0/0` (**PASS**)

---

## 4. 기존 감사 불변 파일 무결성 검증 (`docs/audit/`)

`git status --short docs/audit/` 기준 기존 파일 수정·삭제 `0`건이며, 기존 `35`개 파일(`audit_report_1..10.md`, `remediation_1..9.md`, `docs/audit/evidence/*`)의 SHA-256 해시는 아래와 같이 원본 그대로 보존되었습니다:

| 파일 경로 | 크기(bytes) | SHA-256 |
| --- | ---: | --- |
| `docs/audit/audit_report_1.md` | 19,496 | `0FA1BF5599C1C3C49CAA09C8D0BE396C38769E9AE525ECCB012E63C380BCDAE8` |
| `docs/audit/audit_report_2.md` | 16,784 | `8EED2C98691242A84013F21DC6CF2B38C4543EC4FB934DABF0C46C06174028F7` |
| `docs/audit/audit_report_3.md` | 11,143 | `44F3653D68CCF681F6302B927E496A9AAB2C2B9DA3D3BE708716D681F53A7045` |
| `docs/audit/audit_report_4.md` | 10,808 | `1A45B3E27152D96DE8AFCC027E6635F5ADC93E85C1F533FF83D245C00E24FCCC` |
| `docs/audit/audit_report_5.md` | 14,150 | `945D42A1982A3A0B98B5FEEF953BE546C359C35BD88E90FF63F83170A235E642` |
| `docs/audit/audit_report_6.md` | 83,700 | `5CE9D4C83586863A9B98745ED5D72800D05AD3C14C5F7CEB3C7B38CE4785664D` |
| `docs/audit/audit_report_7.md` | 14,335 | `3A69B4097C251857D6985B9CC951543728AD4B673868623A92FC78ABD5681640` |
| `docs/audit/audit_report_8.md` | 10,228 | `E2C6E0F45B4BB00050B9E50B9068C3665C3D5163E63F5DFC9131D2EB3EB23E16` |
| `docs/audit/audit_report_9.md` | 8,231 | `8DA1C250757047D4DF73B5084AA6F763BEA91875741A788071A5C622F032E291` |
| `docs/audit/audit_report_10.md` | 13,301 | `E18FD75D356FC987A6BB60EF1F617F8BC4FEB24F8688624BDD15316447FE3AB1` |
| `docs/audit/evidence/audit_1_functional_probes.patch` | 10,293 | `FE17C179DEAE9750E1709216E26CBC4371222283EECEABDD5A48A57585A919D6` |
| `docs/audit/evidence/audit_2_functional_probes.patch` | 11,278 | `D85F1DFC41D5DF89034E51D5028250107263B9A6FB6252F95D930E77AD249232` |
| `docs/audit/evidence/audit_2_webview.json` | 3,348 | `054D40E018FADCA84F4FA3EFE0762230E31EEE49C843BFD7528033584C78965B` |
| `docs/audit/evidence/audit_3_functional_probes.patch` | 8,742 | `65B8D743AA3EBF84C890710BB64AAEB60240E1C1A6F7A6D40CD314CDCA126DFC` |
| `docs/audit/evidence/audit_3_webview.json` | 1,639 | `A4D0AF7EF657C315013BBCF500A03743EF8ED0E34C67FE925477128C1AA932FF` |
| `docs/audit/evidence/audit_4_browser.json` | 1,322 | `50BC99581413D9AB80062D1FC37C2D751A5619B3CB2282E7BBEA70A2E9DCB7CB` |
| `docs/audit/evidence/audit_4_functional_probes.patch` | 9,620 | `E7937C904DFA458011CC94DA60EA2178284AB9710E001A613100D18C3F873827` |
| `docs/audit/evidence/audit_7_browser.json` | 1,144 | `191784DA12E99CC27290F7EF72F0E611B36933782C3F65C5993A633037C84CF9` |
| `docs/audit/evidence/audit_7_probes.patch` | 16,911 | `FF24601C56A609F833338E7C2ADF521A4D88D8F5C57A7D6BB1B018FE92FAA5F0` |
| `docs/audit/evidence/audit_8_browser.json` | 1,641 | `57397898DB4130E7AA4FA99E7DCABFEA00312AA72CFA34411314E780AE7E2BE7` |
| `docs/audit/evidence/audit_8_probes.patch` | 9,354 | `F5406B196FAB3BCDA8A695EB2167023C0C239E44B6B671182A14405901F771C9` |
| `docs/audit/evidence/audit_9_recovery_probes.patch` | 6,791 | `C6547571869AF2B6F8E9462AE19067B6A93B77D1C7614014E505901E1333C082` |
| `docs/audit/evidence/audit_9_results.json` | 2,418 | `FA99789F5D2085CED792E931F893F7AB1F553D27C2BFD05616CB029873D72022` |
| `docs/audit/evidence/audit_10_probes.patch` | 17,930 | `223BC1B19C6CDFECDE52A8525365C272D1032E6F2D954E3085DB422DF08CC06D` |
| `docs/audit/evidence/audit_10_results.json` | 11,096 | `8F6F53B6A77C26C23EFE0D87AA8B3437A4DDCAE7359D4EABEED6FBD098ED0D66` |
| `docs/audit/evidence/audit_10_samples.zip` | 243,940 | `F65E9A31397B004626BFDCB560BD9ED0CDE6F7C61B8D6A80A7902E3CAA2F766D` |
| `docs/audit/evidence/audit_10_visual.png` | 37,474 | `DF5B3BF9DDE624844AA54F8CBCE4AE3EF914BFB7A1BDF8D99623A3058DFDDBFF` |
| `docs/audit/remediation_1.md` | 24,482 | `BF1B15B925F5474D3E5D53A3C54D3D4160CBDE0A842E307B4D81A27698ECF1A1` |
| `docs/audit/remediation_2.md` | 23,291 | `B67EF5664928E2E5611ADC5E0622CACBBA3F1155C831B6056BBC99BFCD5A8C57` |
| `docs/audit/remediation_3.md` | 18,917 | `0B85CF0133E643E1ED4F8F1F06C975B3D5D42C50080C5691A99BB3F7EC16FCEA` |
| `docs/audit/remediation_4.md` | 22,131 | `622A0375268A657933079902741B2962750FB97C93FCD34CBC3A7E69391655A6` |
| `docs/audit/remediation_5.md` | 17,554 | `E45FC702FF0B04FD4DBB088F8DCC9BFEC737AE5F1839DF3F7F2046D348C87AF6` |
| `docs/audit/remediation_6.md` | 23,095 | `7399140D0D66515CFCACAB496C6760C3CA1E253D0FA0ED249DF73BD61140942F` |
| `docs/audit/remediation_7.md` | 15,263 | `6936872FA50C120C2533DC1689AC9FB7EB40F7D0D7078182EB19488742F4BDEE` |
| `docs/audit/remediation_8.md` | 13,295 | `C0AD637946A11FE69F4B278EFE43C938EF5894F5E59535AFDB395A2D7DA28196` |
| `docs/audit/remediation_9.md` | 17,050 | `152D9A250A604268F4E2E137A96D8D9755A13CE38102C2F05CFA3A1379279456` |
