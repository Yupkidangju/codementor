# Audit #11 시정 보고서 (`remediation_11.md`)

- **작성 시각**: 2026-12-01T02:32:00+09:00
- **대상 보고서**: [`docs/audit/audit_report_11.md`](audit_report_11.md) (원본 불변 유지 · 10차 4건 `DBG-F020`/`IMP-F017`/`DBG-F021`/`IMP-F018`은 11차 감사에서 **Verified** 종료됨)
- **대상 버전**: `0.7.0` (`CGO_ENABLED=0` 클린 빌드 [`bin/CodeMentor.exe`](../../bin/CodeMentor.exe) `23,563,264` bytes / `22.47 MiB`, SHA-256 `EDAA60EC463908F88FA3009772CC4E5A8A00BF1AC3E728DDFE1F5ED9DA484366`)

---

## 1. Audit #11 발견 항목별 대조·원인 및 시정 내역

| 항목 | 심각도 | 핵심 원인 | 명세/문서 및 코드 시정 내용 |
| --- | --- | --- | --- |
| `DBG-F022` | Major | `SelectionToolbar.svelte`의 `서식 복사`·`저장 ▾`가 `activeRange.cloneContents()`를 먼저 호출해 `<canvas>` 비트맵이 백지 상태로 복제된 뒤, 후속 `inlineVisualsAsPNG`가 라이브 DOM이 아닌 빈 복제 `<canvas>`를 PNG로 변환해 선택 영역 내 차트(마우스 드래그 포함)가 4형식 저장과 서식 복사에서 모두 순백색 그림으로 출력됨 | **문서 동기화**: [`spec.md`](../../spec.md#L876), [`designs.md`](../../designs.md#L168), [`designs.md`](../../designs.md#L199), [`DESIGN_DECISIONS.md`](../../DESIGN_DECISIONS.md#L223)(`ADR-018`), [`CHANGELOG.md`](../../CHANGELOG.md)에 선택 영역 라이브 차트/SVG 실체화 계약을 반영.<br>**구현 시정**: [`clipboard.ts`](../../frontend/src/lib/clipboard.ts#L421-L553)에 `materializeRangeFragment(range, hostBoundary)` 추가. `range.cloneContents()` 직전 선택 범위에 실제 교차(`range.intersectsNode`)하는 라이브 `.md-visual-block`과 `.md-visual-stage canvas/svg`에 임시 식별자(`data-cm-live-blk`/`data-cm-live-vis`)를 부여하고 `finally` 블록에서 라이브 DOM 속성을 즉시 원복. 복제 조각 내 실제 캔버스/SVG가 포함된 블록만 대응 라이브 요소의 실제 픽셀(`canvasToOpaquePngDataUrl` / `svgTo2xPngDataUrl`)을 `div.md-visual-inlined > img` (`2x PNG`)로 치환하며, 크롬만 걸친 미선택 차트 블록은 제거. [`inlineVisualsAsPNG`](../../frontend/src/lib/clipboard.ts#L305-L318)는 이미 인라인된 PNG를 보존하도록 멱등화했고, [`SelectionToolbar.svelte`](../../frontend/src/components/SelectionToolbar.svelte#L131-L157)의 `handleCopyRich`·`handleExportFormat`은 `materializeRangeFragment` 경유 조각을 전달 |
| `IMP-F019` | Minor | 단일 굵은 단어(`BOLDMARK`)나 그 일부를 선택할 때 `Range` 시작·끝이 텍스트 노드 내부에 머물러 `Range.cloneContents()` 결과 조각에 바깥 `<strong>`/`<em>`/`<code>`/`<del>` 태그가 포함되지 않고, `extractInlineRuns`가 조각 내부만 판독해 `w:b` 등 서식이 누락됨 | [`clipboard.ts`](../../frontend/src/lib/clipboard.ts#L378-L396) `collectEnclosingInlineTags` 및 [`clipboard.ts`](../../frontend/src/lib/clipboard.ts#L531-L550) 추가. 조각에 블록 태그가 없고 비공백 텍스트가 존재할 때 `[data-selectable-content="true"]` 경계 직전까지 상위로 탐색해 감싸는 `STRONG`/`B`/`EM`/`I`/`DEL`/`S`/`STRIKE` 및 비-`<pre>` `CODE` 조상 태그를 안쪽부터 바깥쪽으로 재포장(선택 밖 인접 글자는 미포함) |
| `IMP-F020` | Minor | `exportCapture.ts` 목록 직렬화가 직계 `li` 전체 텍스트를 단일 문자열로 수집하고 `export.ExportBlock`에 항목 깊이 필드가 없어, 하위 `<ul>`/`<ol>` 두 항목(`CHILD_ONE`, `CHILD_TWO`)이 상위 항목(`PARENT_A`) 한 문단에 합쳐지고 들여쓰기 깊이가 소실됨 | [`internal/export/types.go`](../../internal/export/types.go#L26-L52)에 `ListItem` (`Text`, `Runs`, `Depth`, `Ordered`, `Index`) 및 `ExportBlock.ListItems` 추가(`Ordered`/`Items`/`ItemRuns` 하위 호환 유지). [`docx_writer.go`](../../internal/export/docx_writer.go#L78-L115) 및 [`docx_writer.go`](../../internal/export/docx_writer.go#L262-L300)(`listItemPrefix`, `writeDocxListItem`)에서 깊이별 OOXML 들여쓰기(`w:left = 360 * (depth + 1)`), 불릿(`•`/`◦`/`▪`)·번호, 항목별 인라인 서식을 개별 `<w:p>`로 기록. [`exportCapture.ts`](../../frontend/src/lib/exportCapture.ts#L265-L327)의 `collectListItems`·`collectChildLists`가 `LI` 자체 본문만 분리 추출한 뒤 하위 `UL`/`OL`을 `depth + 1`로 재귀 수집하고 `renderBlocksCanvasFallback`도 깊이를 반영 |

---

## 2. 상시 회귀 테스트 추가 내역

- [`internal/export/export_test.go`](../../internal/export/export_test.go#L342-L469):
  - `TestBuildDOCXNestedListDepthAndInlineRuns` (2단 중첩 비순서 목록 `w:left="360"`/`"720"`·`CHILD_ONE` `<w:b/>`·`CHILD_TWO` `<w:i/>` 분리 및 순서 목록 내 하위 불릿 포함 시 부모 `2.` 번호 유지 + `ExtractDocx` 왕복 검증)
- [`frontend/scripts/test-export.mjs`](../../frontend/scripts/test-export.mjs#L153-L250):
  - `IMP-F020`: `- PARENT_A\n  - **CHILD_ONE**\n  - *CHILD_TWO*\n- PARENT_B` 4개 `ListItem` 깊이(`0, 1, 1, 0`) 및 인라인 서식 검증
  - `IMP-F019`: 단일 강조 단어 `"BOLDMARK"`, 부분 문자열 `"OLDM"`, 혼합 경계 `"mal BOLD"` 각각에 대해 `materializeRangeFragment` → `domToExportBlocks` 서식 구간 및 선택 경계 격리 검증
  - `DBG-F022`: 2개 차트 중 2번째 차트만 선택한 `Range`에서 라이브 캔버스 PNG 실체화 및 1번째 미선택 차트·바깥 텍스트 제외 검증

---

## 3. 종합 검증 결과 (최종 수정 후 재실행 기준)

### 3.1 바인딩 · 정적 검사 · 단위/레이스 테스트 · 프론트엔드 · 릴리즈 빌드

| 검증 항목 | 명령 / 환경 | 결과 | 비고 |
| --- | --- | --- | --- |
| Wails 바인딩 | `wails3 generate bindings -clean=true -ts -i` | PASS | `277 Packages, 9 Services, 79 Methods, 11 Enums, 82 Models, 15 Events` (`11.5978772s`) |
| 프론트엔드 검사 | `npm run check` (`svelte-check --tsconfig ./tsconfig.json`) | PASS | `0 errors and 0 warnings` |
| 프론트엔드 단위 테스트 | `npm test` (4개 스위트) | PASS | `test-markdown.mjs` (`32.15ms for tricky fences`), `test-skill-markdown.mjs` (`YAML 1.2 round-trip PASS`), `test-clipboard.mjs`, `test-export.mjs` |
| 프론트엔드 프로덕션 빌드 | `npm run build` (`vite v8.4.0 --mode production`) | PASS | `1,882 modules transformed` (`3m 34s` / `.\build.ps1 -SkipTests` 내 `2m 27s`) |
| Go 정적 검사 | `go vet ./...` | PASS | 경고 `0`건 |
| Go 단위 테스트 | `go test -count=1 ./internal/...` | PASS | `14/14` 패키지 전량 통과 (`advisor 1.022s`, `app 6.152s`, `export 3.770s`, `gitremote 3.420s`, `handoff 1.409s`, `llm 2.630s`, `llm/catalog 2.868s`, `llm/multimodal 3.877s`, `llm/providers 2.952s`, `search 2.979s`, `secret 1.430s`, `session 2.048s`, `skills 3.292s`, `workspace 2.728s`) |
| Go 데이터 레이스 | `CGO_ENABLED=1` (MinGW-w64 `C:\LocalDev\tools\mingw64\bin`) `go test -race -count=1 ./internal/...` | PASS | `14/14` 패키지 전량 통과 (`advisor 4.254s`, `app 8.891s`, `export 5.284s`, `gitremote 2.982s`, `handoff 1.949s`, `llm 2.280s`, `llm/catalog 2.514s`, `llm/multimodal 10.934s`, `llm/providers 2.671s`, `search 2.607s`, `secret 2.038s`, `session 2.421s`, `skills 3.349s`, `workspace 2.993s` — 데이터 경합 `0`건) |
| Windows 실행 파일 빌드 | `$env:CGO_ENABLED='0'; .\build.ps1 -SkipTests` (`359.68s`, 직전 전체 게이트 통과 후 클린 `CGO_ENABLED=0` 실행) | PASS | `bin/CodeMentor.exe` `23,563,264` bytes (`22.47 MiB`), `ProductVersion = 0.7.0`, `FileVersion = 0.7.0`, SHA-256 `EDAA60EC463908F88FA3009772CC4E5A8A00BF1AC3E728DDFE1F5ED9DA484366`, 바인딩 `270 Packages, 9 Services, 79 Methods, 11 Enums, 82 Models, 15 Events` |

### 3.2 Audit #11 프로브 및 추가 대조군 재실행 (`audit_11_probes.patch`)

격리 임시 복사본에서 `audit_9_recovery_probes.patch`, `audit_10_probes.patch`, `audit_11_probes.patch`를 모두 무수정 적용(`git apply --check --whitespace=error` 통과)하고, `audit11-fixture/make-inputs.py` · `prep-adjacent.py` · `run-adjacent.cjs` · `decode-adjacent.py`를 헤드리스 Edge + `audit-server.exe`로 실행했습니다. (호스트에 Poppler `pdftoppm.exe`가 없어 격리 임시 디렉터리의 `CM_AUDIT_PDFTOPPM` 래퍼 [`pypdfium2` + `Pillow`, `-f 1 -l 1 -r 75 -singlefile -png` 동일 75 DPI PNG 규격]로 무수정 `verify-export.py`·`decode-adjacent.py`를 구동했습니다.)

1. **`audit11-fixture/decode-adjacent.py` (`16/16 checks PASS`, 시정 전 대비)**:

| 검증 항목 | 시정 전 (`audit_11_results.json`) | 시정 후 (`adj-decoded.json` / `ui.json`) | 판정 |
| --- | --- | --- | --- |
| `mouseDragIncludesChart` / `mouseDragChartDOCX` (`drag.docx`) | `554×240` `red=0` (**FAIL**) | `10,505` B, `554×240` `word/media/image1.png`, **`red=50,953`** | **PASS** |
| `selectedChartDOCX` (`range-docx.docx`) | `358×240` `red=0` (**FAIL**) | `10,138` B, `358×240` `word/media/image1.png`, **`red=32,015`**, `RANGE_START`/`RANGE_END` 포함 | **PASS** |
| `selectedChartPDF` (`range-pdf.pdf`) | `red=0` (**FAIL**) | `20,182` B, `images=1`, text `"RANGE START\nRANGE_START\nRANGE_END"`, 75 DPI **`red=19,507`** | **PASS** |
| `selectedChartPNG` (`range-png.png`) | `1360×776` `red=0` (**FAIL**) | `55,867` B, `1360×776`, **`red=127,697`** | **PASS** |
| `selectedChartJPG` (`range-jpg.jpg`) | `1360×776` `red=0` (**FAIL**) | `35,857` B, `1360×776`, **`red=127,696`** | **PASS** |
| `selectedRichClipboardChart` (`서식 복사`) | `hasImage=true`, **`red=0`** (**FAIL**) | `hasImage=true`, **`red=32,015`**, `text="RANGE_START\n\nRANGE_END"` | **PASS** |
| `singleWordSelectionWord` (`word.docx`) | `[{'text':'BOLDMARK','bold':false}]` (**FAIL**) | `2,110` B, 본문 `[{'text':'BOLDMARK','bold':true,'italic':false}]` | **PASS** |
| `nestedListItemsSeparate` (`whole.docx` 목록) | `['• PARENT_A CHILD_ONE CHILD_TWO', '• PARENT_B']` (**FAIL**) | `10,656` B, **`['• PARENT_A', '◦ CHILD_ONE', '◦ CHILD_TWO', '• PARENT_B']`** (`w:left=['360','720','720','360']`, `CHILD_ONE` `bold=true`, `CHILD_TWO` `italic=true`) | **PASS** |
| 기존 8개 회귀 (`controls`, `selectedChartActuallyInsideRange`, `selectedTextBounds`, `wholeWord`, `paragraphSelectionWord`, `mermaidDirect`, `codeDirect`) | PASS | `whole` `red=32,015`, `direct` `red=32,015`, `FINALMARK` 제외, `mermaid` `716×122`, `code` `ADJ_CODE_OK` 모두 PASS | **PASS** |

2. **추가 대조군 (실 헤드리스 Edge 브라우저 기반 직접 판독)**:
   - **다중 차트 중 선택 차트만 분리**: 빨간 Chart 1 + 파란 Chart 2가 한 응답에 있을 때 `CHART2_START .. Chart 2 .. CHART2_END` 범위만 선택해 저장·복사한 결과:
     - `chart2.docx`: `word/media/` `1`개 (`red=0`, **`blue=69,037`**), `CHART1_OUTSIDE` 미포함
     - `chart2.png`: `red=0`, **`blue=276,497`**
     - 선택 `서식 복사`: `imgCount=1`, `red=0`, **`blue=69,037`**, `hasOutside=false`
   - **부분 강조 단어·혼합 경계 선택**:
     - `<strong>BOLDMARK</strong>` 내부 `"OLDM"`만 선택해 저장한 `partial.docx` 본문 run: `[{'text': 'OLDM', 'bold': true, 'italic': false}]` (선택 밖 `"B"`/`"ARK"` 미포함)
     - 일반 텍스트 끝과 굵은 텍스트 앞을 걸친 `"mal BOLD"` 선택 `mixed.docx` 본문 runs: `[{'text': 'mal ', 'bold': false, 'italic': false}, {'text': 'BOLD', 'bold': true, 'italic': false}]`

### 3.3 Audit #10 원본 4대 회귀 · 인접 문서 및 Audit #9 복구 회귀 유지

- **Go Audit #9 + #10 + #11 회귀 (`CGO_ENABLED=1 go test -race -count=1 -v -run '^TestAudit(9|10|11)' ./internal/app ./internal/llm/multimodal`)**:
  - `internal/app` (`4.072s`): `TestAudit9StyleRollbackFailureReopenAndPartialLegacyMigration` (4 하위 케이스), `TestAudit9ReopenAfterFailedRollback` (`1111111`/`1111111`), `TestAudit9MigrationRegistryFailure` (잠금 `1/0·0/1` → 재시도 `1/1·0/0`) 모두 **PASS**
  - `internal/llm/multimodal` (`2.021s`): `TestAudit10PresentationOrder` (`normal.pptx` `BUILD first=true`, `reordered.pptx` `BUILD first=false`), `TestAudit10ReusablePDFText` (`plain.pdf` `3`, `forms.pdf` `3`), `TestAudit11AdjacentDocuments` (`ordered-notes.pptx` `RELEASE/PLAN/BUILD` 표·노트 분리 + `nested.pdf` `8/8`) 모두 **PASS**
- **브라우저 Audit #10 회귀 (`audit10-fixture/verify-export.py`)**: **17/17 checks PASS** (`sourceChart`, `sourceInline`, `scale=1.1`, `richCopy`, `selectionPlain`, `whole{Doc,PDF,PNG,JPG}Chart`, `wholePDFEnd`, `{long,short}TextPNG`, `block{Doc,PNG,PDF,JPG}Chart`, `inlineWord`)

---

## 4. 기존 감사 불변 파일 무결성 검증 (`docs/audit/`)

`git status --short docs/audit/` 기준 기존 파일 수정·삭제 `0`건이며, 기존 `42`개 파일(`audit_report_1..11.md` 11개 · `remediation_1..10.md` 10개 · `docs/audit/evidence/*` 21개)의 SHA-256 해시는 아래와 같이 원본 그대로 보존되었습니다:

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
| `docs/audit/audit_report_11.md` | 11,906 | `458CBB04718D4E3BA2A68A9DB0B6B9B277C9522E59AA45A99C8ACCB99C91741C` |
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
| `docs/audit/evidence/audit_11_probes.patch` | 15,736 | `958C88FDE2F1DAC371730D98745E7C0AA35E829F338B2A796F8C051B7828EC0E` |
| `docs/audit/evidence/audit_11_results.json` | 27,400 | `8A8E8F39C398320B13FA46411CB0AC44DC1924464FC20899C14C05974876980D` |
| `docs/audit/evidence/audit_11_samples.zip` | 166,709 | `6298416F492054DB0D7BC729CE5F15C7400B793476488442A480E1CDE6D59A5A` |
| `docs/audit/evidence/audit_11_visual.png` | 21,318 | `8A11D5AEC7E839D437D177503594328D2862F418257D60E62D6437266F9CB6DB` |
| `docs/audit/remediation_1.md` | 24,482 | `BF1B15B925F5474D3E5D53A3C54D3D4160CBDE0A842E307B4D81A27698ECF1A1` |
| `docs/audit/remediation_2.md` | 23,291 | `B67EF5664928E2E5611ADC5E0622CACBBA3F1155C831B6056BBC99BFCD5A8C57` |
| `docs/audit/remediation_3.md` | 18,917 | `0B85CF0133E643E1ED4F8F1F06C975B3D5D42C50080C5691A99BB3F7EC16FCEA` |
| `docs/audit/remediation_4.md` | 22,131 | `622A0375268A657933079902741B2962750FB97C93FCD34CBC3A7E69391655A6` |
| `docs/audit/remediation_5.md` | 17,554 | `E45FC702FF0B04FD4DBB088F8DCC9BFEC737AE5F1839DF3F7F2046D348C87AF6` |
| `docs/audit/remediation_6.md` | 23,095 | `7399140D0D66515CFCACAB496C6760C3CA1E253D0FA0ED249DF73BD61140942F` |
| `docs/audit/remediation_7.md` | 15,263 | `6936872FA50C120C2533DC1689AC9FB7EB40F7D0D7078182EB19488742F4BDEE` |
| `docs/audit/remediation_8.md` | 13,295 | `C0AD637946A11FE69F4B278EFE43C938EF5894F5E59535AFDB395A2D7DA28196` |
| `docs/audit/remediation_9.md` | 17,050 | `152D9A250A604268F4E2E137A96D8D9755A13CE38102C2F05CFA3A1379279456` |
| `docs/audit/remediation_10.md` | 18,755 | `2CF8DFCF0F73A4914B2835D8D9F31B85CDBE77792CC725DAEFF21E87FAE1A358` |
