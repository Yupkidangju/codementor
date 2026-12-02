import assert from 'node:assert/strict';
import { JSDOM } from 'jsdom';

const dom = new JSDOM('<!doctype html><html><body><div id="root"></div></body></html>', {
  url: 'https://codementor.local/',
});
const { window } = dom;
Object.assign(globalThis, {
  window,
  document: window.document,
  Node: window.Node,
  Element: window.Element,
  HTMLElement: window.HTMLElement,
  HTMLTableElement: window.HTMLTableElement,
  HTMLTemplateElement: window.HTMLTemplateElement,
  DocumentFragment: window.DocumentFragment,
  HTMLFormElement: window.HTMLFormElement,
  DOMParser: window.DOMParser,
  XMLSerializer: window.XMLSerializer,
  Image: window.Image,
  NamedNodeMap: window.NamedNodeMap,
  NodeFilter: window.NodeFilter,
  getComputedStyle: window.getComputedStyle.bind(window),
});

const { renderMarkdown } = await import('../src/lib/markdown.ts');
const {
  domToExportBlocks,
  buildPrintableHTML,
  captureElementToDataURL,
  triggerIsolatedPrint,
  detectMaxTableColumnsInDOM,
  extractInlineRuns,
  resolveDisplayExportTitle,
  suggestExportTitle,
  PRINT_PAGE_STYLE_ID,
  EXPORT_DOC_BASE_WIDTH_PX,
  EXPORT_DOC_MAX_WIDTH_PX,
  MAX_CAPTURE_HEIGHT_PX,
} = await import('../src/lib/exportCapture.ts');
const { buildRichHTMLFragment, domToPlainTextPreservingTables, materializeRangeFragment } = await import(
  '../src/lib/clipboard.ts'
);
const { formatTexForPlainText } = await import('../src/lib/mathFormat.ts');

assert.equal(EXPORT_DOC_BASE_WIDTH_PX, 920);
assert.equal(EXPORT_DOC_MAX_WIDTH_PX, 1280);
assert.equal(MAX_CAPTURE_HEIGHT_PX, 16384);
assert.equal(suggestExportTitle('# 아키텍처 / 보안 점검: 1차'), '아키텍처_보안_점검_1차');

const md = [
  '# 내보내기 검증 제목',
  '',
  '한국어 본문 **강조** 문단입니다.',
  '',
  '> 인용구 테스트',
  '',
  '- 목록 1',
  '- 목록 2',
  '',
  '| 항목 | 결과 |',
  '| --- | --- |',
  '| DOCX | 통과 |',
  '',
  '```go',
  'package main',
  '```',
  '',
  'Normal **BOLDMARK** and *ITALICMARK* and `code` and ~~strike~~ normal.',
  '',
  '- List **itemBold** plain',
  '',
  '> Quote *emph* text',
].join('\n');

const container = document.getElementById('root');
assert.ok(container);
container.innerHTML = renderMarkdown(md);

// 1. Preserve single <span> code head invariant & verify block-level save buttons exist.
assert.deepEqual(
  Array.from(container.querySelectorAll('.md-code-head span')).map((el) => el.textContent),
  ['go']
);
assert.ok(container.querySelector('.md-code-head button[data-export-block="code"]'));

// Simulate rendered visual & PNG img, plus XSS script/onclick noise.
const visualHtml = renderMarkdown('```mermaid\ngraph TD;\nA-->B;\n```');
const visualWrap = document.createElement('div');
visualWrap.innerHTML = visualHtml;
assert.ok(visualWrap.querySelector('.md-visual-head button[data-export-block="visual"]'));

const pngImg = document.createElement('img');
pngImg.setAttribute('src', 'data:image/png;base64,iVBORw0KGgo=');
pngImg.setAttribute('alt', 'architecture');
container.appendChild(pngImg);

const evil = document.createElement('script');
evil.textContent = 'alert(1)';
container.appendChild(evil);

// 2. domToExportBlocks converts structured blocks, preserves inline TextRuns, and strips chrome/scripts.
const blocks = await domToExportBlocks(container);
const kinds = blocks.map((b) => b.kind);
assert.deepEqual(kinds, ['heading', 'paragraph', 'blockquote', 'list', 'table', 'code', 'paragraph', 'list', 'blockquote', 'image_png']);
assert.equal(blocks[0].text, '내보내기 검증 제목');
assert.equal(blocks[3].ordered, false);
assert.deepEqual(blocks[3].items, ['목록 1', '목록 2']);
assert.equal(blocks[4].hasHeader, true);
assert.deepEqual(blocks[4].rows, [
  ['항목', '결과'],
  ['DOCX', '통과'],
]);
assert.equal(blocks[5].language, 'go');
assert.equal(blocks[5].text, 'package main');
assert.equal(blocks[6].text, 'Normal BOLDMARK and ITALICMARK and code and strike normal.');
assert.deepEqual(blocks[6].runs, [
  { text: 'Normal ' },
  { text: 'BOLDMARK', bold: true },
  { text: ' and ' },
  { text: 'ITALICMARK', italic: true },
  { text: ' and ' },
  { text: 'code', code: true },
  { text: ' and ' },
  { text: 'strike', strike: true },
  { text: ' normal.' },
]);
assert.deepEqual(blocks[7].itemRuns, [[{ text: 'List ' }, { text: 'itemBold', bold: true }, { text: ' plain' }]]);
assert.deepEqual(blocks[8].runs, [{ text: 'Quote ' }, { text: 'emph', italic: true }, { text: ' text' }]);
assert.equal(blocks[9].pngDataBase64, 'data:image/png;base64,iVBORw0KGgo=');

// 3. buildPrintableHTML strips <script>/chrome and preserves inline CSS + PNG data URI.
const printable = await buildPrintableHTML(container);
assert.ok(!printable.includes('<script'), 'script must be stripped');
assert.ok(!printable.includes('data-export-block'), 'block export chrome button must be stripped');
assert.ok(!printable.includes('data-copy-action'), 'copy/TSV chrome buttons must be stripped');
assert.ok(printable.includes('data:image/png;base64,iVBORw0KGgo='), 'PNG image must be retained');
assert.ok(printable.includes('border-collapse:collapse'), 'table inline style must be injected');

// 4. Direct standalone .md-visual-block (chart canvas) & .md-code-block export parity (DBG-F020).
const chartWrap = document.createElement('div');
chartWrap.innerHTML = renderMarkdown('```chart\n{"type":"bar","data":{"labels":["A"],"datasets":[{"data":[1]}]}}\n```');
const chartBlock = chartWrap.querySelector('.md-visual-block');
assert.ok(chartBlock);
const stage = chartBlock.querySelector('.md-visual-stage');
assert.ok(stage);
stage.innerHTML = '';
const mockCanvas = document.createElement('canvas');
mockCanvas.width = 400;
mockCanvas.height = 200;
const chartPngDataUrl = 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAE=';
mockCanvas.toDataURL = () => chartPngDataUrl;
stage.appendChild(mockCanvas);

const standaloneChartBlocks = await domToExportBlocks(chartBlock);
assert.deepEqual(standaloneChartBlocks, [
  { kind: 'image_png', pngDataBase64: chartPngDataUrl, alt: 'chart diagram' },
]);
const standaloneChartHTML = await buildPrintableHTML(chartBlock);
assert.ok(standaloneChartHTML.includes('<img') && standaloneChartHTML.includes(chartPngDataUrl), 'standalone chart HTML must inline PNG img');
assert.ok(!standaloneChartHTML.includes('data-export-block'), 'standalone chart HTML must strip chrome buttons');

const codeBlockEl = container.querySelector('.md-code-block');
assert.ok(codeBlockEl);
const standaloneCodeBlocks = await domToExportBlocks(codeBlockEl);
assert.deepEqual(standaloneCodeBlocks, [{ kind: 'code', language: 'go', text: 'package main' }]);
const standaloneCodeHTML = await buildPrintableHTML(codeBlockEl);
assert.ok(standaloneCodeHTML.includes('md-code-block') && !standaloneCodeHTML.includes('data-export-block'));

// 5. Nested list depth & inline formatting preservation (IMP-F020).
const nestedHost = document.createElement('div');
nestedHost.innerHTML = renderMarkdown('- PARENT_A\n  - **CHILD_ONE**\n  - *CHILD_TWO*\n- PARENT_B');
const nestedBlocks = await domToExportBlocks(nestedHost);
assert.equal(nestedBlocks.length, 1);
assert.equal(nestedBlocks[0].kind, 'list');
assert.deepEqual(nestedBlocks[0].listItems, [
  { text: 'PARENT_A', runs: [{ text: 'PARENT_A' }], depth: 0, ordered: false, index: 0 },
  { text: 'CHILD_ONE', runs: [{ text: 'CHILD_ONE', bold: true }], depth: 1, ordered: false, index: 0 },
  { text: 'CHILD_TWO', runs: [{ text: 'CHILD_TWO', italic: true }], depth: 1, ordered: false, index: 0 },
  { text: 'PARENT_B', runs: [{ text: 'PARENT_B' }], depth: 0, ordered: false, index: 0 },
]);

// 6. Enclosing inline ancestor preservation for single-word, partial-word, and mixed selections (IMP-F019).
const selHost = document.createElement('div');
selHost.setAttribute('data-selectable-content', 'true');
selHost.innerHTML = renderMarkdown('Normal **BOLDMARK** and *ITALICMARK* normal.');
document.body.appendChild(selHost);
try {
  const strongEl = selHost.querySelector('strong');
  const plainBefore = strongEl?.previousSibling;
  assert.ok(strongEl?.firstChild && plainBefore);

  // 6a. Exact single bold word.
  const wordRange = document.createRange();
  wordRange.selectNodeContents(strongEl.firstChild);
  const wordFrag = await materializeRangeFragment(wordRange, selHost);
  const wordBlocks = await domToExportBlocks(wordFrag);
  assert.deepEqual(wordBlocks[0].runs, [{ text: 'BOLDMARK', bold: true }]);

  // 6b. Partial substring inside bold word (unselected neighbors excluded).
  const subRange = document.createRange();
  subRange.setStart(strongEl.firstChild, 1);
  subRange.setEnd(strongEl.firstChild, 5);
  const subFrag = await materializeRangeFragment(subRange, selHost);
  const subBlocks = await domToExportBlocks(subFrag);
  assert.deepEqual(subBlocks[0].runs, [{ text: 'OLDM', bold: true }]);

  // 6c. Mixed plain + partial bold boundary.
  const mixedRange = document.createRange();
  mixedRange.setStart(plainBefore, plainBefore.textContent.length - 4);
  mixedRange.setEnd(strongEl.firstChild, 4);
  const mixedFrag = await materializeRangeFragment(mixedRange, selHost);
  const mixedBlocks = await domToExportBlocks(mixedFrag);
  assert.deepEqual(mixedBlocks[0].runs, [{ text: 'mal ' }, { text: 'BOLD', bold: true }]);
} finally {
  selHost.remove();
}

// 7. Range selection spanning ONLY Chart 2 of two charts materializes live canvas without Chart 1 (DBG-F022).
const multiHost = document.createElement('div');
multiHost.setAttribute('data-selectable-content', 'true');
multiHost.innerHTML = renderMarkdown([
  'BEFORE_ONE',
  '',
  '```chart',
  '{"type":"bar","data":{"labels":["R"],"datasets":[{"data":[1]}]}}',
  '```',
  '',
  'RANGE_START',
  '',
  '```chart',
  '{"type":"bar","data":{"labels":["B"],"datasets":[{"data":[2]}]}}',
  '```',
  '',
  'RANGE_END',
].join('\n'));
document.body.appendChild(multiHost);
try {
  const visStages = Array.from(multiHost.querySelectorAll('.md-visual-stage'));
  assert.equal(visStages.length, 2);
  const pngChart1 = 'data:image/png;base64,CHART1_UNSELECTED=';
  const pngChart2 = 'data:image/png;base64,CHART2_SELECTED==';
  [pngChart1, pngChart2].forEach((url, idx) => {
    visStages[idx].innerHTML = '';
    const c = document.createElement('canvas');
    c.width = 300;
    c.height = 180;
    c.toDataURL = () => url;
    visStages[idx].appendChild(c);
  });

  const paras = Array.from(multiHost.querySelectorAll('p'));
  const startP = paras.find((p) => p.textContent === 'RANGE_START');
  const endP = paras.find((p) => p.textContent === 'RANGE_END');
  assert.ok(startP?.firstChild && endP?.firstChild);
  const r = document.createRange();
  r.setStart(startP.firstChild, 0);
  r.setEnd(endP.firstChild, endP.firstChild.length);
  const frag = await materializeRangeFragment(r, multiHost);
  const blocksOut = await domToExportBlocks(frag);
  const imagesOut = blocksOut.filter((b) => b.kind === 'image_png');
  assert.equal(imagesOut.length, 1);
  assert.equal(imagesOut[0].pngDataBase64, pngChart2);
  const htmlOut = await buildPrintableHTML(frag);
  assert.ok(htmlOut.includes(pngChart2) && !htmlOut.includes(pngChart1));
  assert.ok(!htmlOut.includes('BEFORE_ONE'));
} finally {
  multiHost.remove();
}

// 8. Full-content editorial export strips scroll clipping and wraps fallback lines cleanly without 120-char truncation.
{
  const wideHost = document.createElement('div');
  wideHost.innerHTML = renderMarkdown([
    '| C1 | C2 | C3 | C4 | C5 |',
    '| --- | --- | --- | --- | --- |',
    '| A | B | C | D | E |',
    '',
    'LONG_UNTRUNCATED_LINE_' + 'X'.repeat(160) + '_TAIL_MARKER',
  ].join('\n'));
  const htmlNoClip = await buildPrintableHTML(wideHost);
  assert.ok(htmlNoClip.includes('overflow:visible;max-width:none;width:100%;'), 'table wrap must strip overflow clipping');
  assert.ok(htmlNoClip.includes('overflow-wrap:anywhere'), 'table cells must wrap cleanly');

  const drawnLines = [];
  const origCreateElement = document.createElement.bind(document);
  const origImage = globalThis.Image;
  globalThis.Image = class FakeImage {
    onload = null;
    onerror = null;
    set src(_v) {
      queueMicrotask(() => this.onerror?.(new Event('error')));
    }
  };
  document.createElement = ((tagName, ...rest) => {
    const el = origCreateElement(tagName, ...rest);
    if (String(tagName).toLowerCase() === 'canvas') {
      el.getContext = () => ({
        scale() {},
        fillRect() {},
        fillStyle: '',
        font: '',
        measureText: (txt) => ({ width: String(txt).length * 7 }),
        fillText: (txt) => {
          drawnLines.push(String(txt));
        },
        drawImage() {},
      });
      el.toDataURL = () => 'data:image/png;base64,iVBORw0KGgo=';
    }
    return el;
  });
  try {
    const captured = await captureElementToDataURL(wideHost, 'png', 'Wide Editorial Title');
    assert.equal(captured.width, EXPORT_DOC_BASE_WIDTH_PX);
    assert.ok(drawnLines.some((l) => l.includes('Wide Editorial Title')), 'expected title rendered in PNG fallback');
    assert.ok(drawnLines.some((l) => l.includes('_TAIL_MARKER')), 'expected >120 char tail line wrapped rather than truncated');
  } finally {
    document.createElement = origCreateElement;
    globalThis.Image = origImage;
  }
}

// 9. Syntax-error visual block (.md-visual-error) preserves error title and raw source (IMP-F022).
{
  const errHost = document.createElement('div');
  errHost.innerHTML = renderMarkdown('```mermaid\nflowchart LR\n A --> ]\n```');
  const stage = errHost.querySelector('.md-visual-stage');
  assert.ok(stage);
  stage.innerHTML =
    '<div class="md-visual-error"><div class="md-visual-error-title mono">Mermaid 구문 오류: Parse error</div><pre class="md-visual-raw"><code>flowchart LR\n A --> ]</code></pre></div>';
  const errBlocks = await domToExportBlocks(errHost);
  assert.ok(
    errBlocks.some((b) => (b.text || '').includes('Mermaid 구문 오류')),
    'expected syntax-error title preserved in blocks'
  );
  assert.ok(
    errBlocks.some((b) => b.kind === 'code' && (b.text || '').includes('flowchart LR')),
    'expected raw code preserved in blocks'
  );
  const errHTML = await buildPrintableHTML(errHost);
  assert.ok(errHTML.includes('Mermaid 구문 오류') && errHTML.includes('flowchart LR'));
}

async function withFallbackCanvasMock(fn) {
  const drawnLines = [];
  const drawnImages = [];
  const lineBounds = [];
  const origCreateElement = document.createElement.bind(document);
  const origImage = globalThis.Image;
  globalThis.Image = class FallbackMockImage {
    onload = null;
    onerror = null;
    naturalWidth = 0;
    naturalHeight = 0;
    width = 0;
    height = 0;
    #src = '';
    set src(val) {
      this.#src = String(val);
      if (this.#src.startsWith('data:image/svg+xml')) {
        queueMicrotask(() => this.onerror?.(new Event('error')));
      } else if (this.#src.startsWith('data:image/png')) {
        this.naturalWidth = 800;
        this.naturalHeight = 300;
        this.width = 800;
        this.height = 300;
        queueMicrotask(() => this.onload?.(new Event('load')));
      } else {
        queueMicrotask(() => this.onerror?.(new Event('error')));
      }
    }
    get src() {
      return this.#src;
    }
  };
  document.createElement = (tagName, ...rest) => {
    const el = origCreateElement(tagName, ...rest);
    if (String(tagName).toLowerCase() === 'canvas') {
      let scaleX = 1;
      const ctx = {
        font: '',
        fillStyle: '',
        strokeStyle: '',
        lineWidth: 1,
        scale(sx) {
          scaleX = sx;
        },
        fillRect() {},
        strokeRect() {},
        measureText(txt) {
          // Deliberately return smaller width if font was NOT explicitly configured, catching probe mismatches.
          const charW = this.font.includes('18px') || this.font.includes('17px')
            ? 11
            : this.font.includes('13px')
              ? 10
              : this.font.includes('12px')
                ? 8
                : 5;
          return { width: String(txt).length * charW };
        },
        fillText(txt, x) {
          const textStr = String(txt);
          drawnLines.push(textStr);
          const right = (x + ctx.measureText(textStr).width) * scaleX;
          lineBounds.push({ text: textStr, right, pixelWidth: el.width });
        },
        drawImage(img, x, y, w, h) {
          drawnImages.push({ src: img?.src || '', x, y, w, h });
        },
      };
      el.getContext = () => ctx;
      el.toDataURL = () => 'data:image/png;base64,FALLBACK_OK==';
    }
    return el;
  };
  try {
    return await fn({ drawnLines, drawnImages, lineBounds });
  } finally {
    document.createElement = origCreateElement;
    globalThis.Image = origImage;
  }
}

// 10. 2D canvas fallback renders rasterized chart images, sets matching probe font, and enforces height guard (DBG-F024).
{
  const fallbackHost = document.createElement('div');
  fallbackHost.innerHTML = renderMarkdown([
    '# Fallback Parity',
    '',
    '```chart',
    '{"type":"bar","data":{"labels":["Alpha"],"datasets":[{"data":[2]}]}}',
    '```',
    '',
    '| C1 | C2 | C3 | C4 | C5 |',
    '| --- | --- | --- | --- | --- |',
    '| R1 | Desc | kind | ready | MMMMMMMM |',
    '',
    'W'.repeat(200) + ' WRAP-END',
  ].join('\n'));
  const visStage = fallbackHost.querySelector('.md-visual-stage');
  assert.ok(visStage);
  visStage.innerHTML = '';
  const mockChartCanvas = document.createElement('canvas');
  mockChartCanvas.width = 760;
  mockChartCanvas.height = 240;
  const chartPng = 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==';
  mockChartCanvas.toDataURL = () => chartPng;
  visStage.appendChild(mockChartCanvas);

  await withFallbackCanvasMock(async ({ drawnLines, drawnImages, lineBounds }) => {
    const res = await captureElementToDataURL(fallbackHost, 'png', 'Fallback Chart Title');
    assert.equal(res.width, EXPORT_DOC_BASE_WIDTH_PX);
    const chartDraws = drawnImages.filter((d) => d.src.startsWith('data:image/png;base64,'));
    assert.equal(chartDraws.length, 1, 'expected chart image rendered via drawImage in 2D fallback');
    assert.ok(chartDraws[0].w > 0 && chartDraws[0].h > 0, 'drawn fallback image must have positive size');
    assert.ok(drawnLines.some((l) => l.includes('WRAP-END')), 'expected WRAP-END preserved intact');
    assert.ok(
      lineBounds.every((b) => b.right <= b.pixelWidth),
      'all 2D fallback lines must fit inside pixelWidth without right-edge clipping'
    );

    const oversizeHost = document.createElement('div');
    const tallRows = Array.from({ length: 1150 }, (_, i) => `TALLROW${String(i).padStart(4, '0')}`).join('\n');
    oversizeHost.innerHTML = renderMarkdown(`# Oversize\n\n\`\`\`text\n${tallRows}\n\`\`\``);
    await assert.rejects(
      captureElementToDataURL(oversizeHost, 'png', 'Oversize'),
      /16,384 px/,
      '2D fallback must reject >16,384 px documents instead of silently truncating'
    );
  });
}

// 11. Isolated print fallback chooses portrait for 4 cols, landscape for >=5 cols, and cleans up (IMP-F023).
{
  const stage = document.createElement('div');
  stage.id = 'codementor-print-stage';
  document.body.appendChild(stage);
  const fourColHTML = '<table><thead><tr><th>A</th><th>B</th><th>C</th><th>D</th></tr></thead><tbody><tr><td>1</td><td>2</td><td>3</td><td>4</td></tr></tbody></table>';
  const fiveColHTML = '<table><thead><tr><th>A</th><th>B</th><th>C</th><th>D</th><th>E</th></tr></thead><tbody><tr><td>1</td><td>2</td><td>3</td><td>4</td><td>5</td></tr></tbody></table>';

  const probeDiv = document.createElement('div');
  probeDiv.innerHTML = fourColHTML;
  assert.equal(detectMaxTableColumnsInDOM(probeDiv), 4);
  probeDiv.innerHTML = fiveColHTML;
  assert.equal(detectMaxTableColumnsInDOM(probeDiv), 5);

  const origPrint = window.print;
  const origRaf = globalThis.requestAnimationFrame;
  let printCount = 0;
  window.print = () => {
    printCount += 1;
  };
  globalThis.requestAnimationFrame = (cb) => {
    cb(0);
    return 1;
  };
  try {
    triggerIsolatedPrint(fourColHTML, 'Four Col');
    let styleEl = document.getElementById(PRINT_PAGE_STYLE_ID);
    assert.ok(styleEl?.textContent?.includes('A4 portrait'));
    assert.equal(stage.classList.contains('print-landscape'), false);
    window.dispatchEvent(new window.Event('afterprint'));
    assert.equal(document.getElementById(PRINT_PAGE_STYLE_ID), null);

    triggerIsolatedPrint(fiveColHTML, 'Five Col');
    styleEl = document.getElementById(PRINT_PAGE_STYLE_ID);
    assert.ok(styleEl?.textContent?.includes('A4 landscape'));
    assert.ok(styleEl?.textContent?.includes('14mm'));
    assert.equal(stage.classList.contains('print-landscape'), true);
    window.dispatchEvent(new window.Event('afterprint'));
    assert.equal(document.getElementById(PRINT_PAGE_STYLE_ID), null);
    assert.equal(printCount, 2);
  } finally {
    window.print = origPrint;
    globalThis.requestAnimationFrame = origRaf;
    document.getElementById(PRINT_PAGE_STYLE_ID)?.remove();
    stage.remove();
  }
}

// 12. Nested charts inside blockquote & ordered/unordered lists preserve exact order and image blocks (FIN-F011).
{
  const redPng =
    'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAIAAAACCAIAAAD91JpzAAAAEElEQVR42mP8z8AARAwMDAwAAgAB/0i1jU4AAAAASUVORK5CYII=';
  const greenPng =
    'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAIAAAACCAIAAAD91JpzAAAAEElEQVR42mNk+M8ARAwMDAwAAQAB/0i1jU4AAAAASUVORK5CYII=';
  const bluePng =
    'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAIAAAACCAIAAAD91JpzAAAAEElEQVR42mNkYGBgAAgwAAAYAAEA//90jU4AAAAASUVORK5CYII=';

  const nestedHost = document.createElement('div');
  nestedHost.innerHTML = `
    <p>Top chart:</p>
    <div class="md-visual-block" data-visual-kind="chart">
      <div class="md-visual-stage"><img src="${redPng}" alt="Red chart"></div>
    </div>
    <blockquote>
      <p>Quote intro line</p>
      <div class="md-visual-block" data-visual-kind="chart">
        <div class="md-visual-stage"><img src="${greenPng}" alt="Green nested quote chart"></div>
      </div>
      <p>Quote trailing line</p>
    </blockquote>
    <ol>
      <li>First item
        <div class="md-visual-block" data-visual-kind="chart">
          <div class="md-visual-stage"><img src="${bluePng}" alt="Blue nested list chart"></div>
        </div>
      </li>
      <li>Second item</li>
    </ol>
  `;
  const blocks = await domToExportBlocks(nestedHost);
  const imgBlocks = blocks.filter((b) => b.kind === 'image_png');
  assert.equal(imgBlocks.length, 3, `FIN-F011 expected 3 image_png blocks across top/quote/list, got ${blocks.length}`);
  assert.equal(imgBlocks[0].pngDataBase64, redPng);
  assert.equal(imgBlocks[1].pngDataBase64, greenPng);
  assert.equal(imgBlocks[2].pngDataBase64, bluePng);
  assert.ok(blocks.some((b) => b.kind === 'blockquote' && (b.text || '').includes('Quote intro')));
  assert.ok(blocks.some((b) => b.kind === 'blockquote' && (b.text || '').includes('Quote trailing')));
  const lists = blocks.filter((b) => b.kind === 'list');
  assert.equal(lists.length, 2, 'FIN-F011 expected list split around nested image preserving item 2 index');
  assert.equal(lists[1].listItems?.[0]?.index, 2);
}

// 13. KaTeX single-MathML export normalization, plain-text math formatting, Shadow DOM isolation, and title dedup (FIN-F012, FIN-F013, FIN-F017).
{
  assert.equal(formatTexForPlainText('\\frac{r}{s}'), 'r/s');
  assert.equal(formatTexForPlainText('x^2+7'), 'x²+7');
  assert.equal(formatTexForPlainText('\\sqrt{n^2+z^2}'), '√(n²+z²)');

  const mdHost = document.createElement('div');
  mdHost.innerHTML = renderMarkdown(
    '# Architecture Overview\n\nRatio $\\frac{r}{s}$ and $x^2+7$.\n\n$$\n\\sqrt{n^2+z^2}\n$$\n\nTail marker line'
  );

  // FIN-F017: matching leading H1 suppresses duplicate document header while distinct Handoff title is kept.
  const dedupSelf = resolveDisplayExportTitle(mdHost, '# Architecture Overview\n\nBody', 'fallback');
  assert.equal(dedupSelf.fileStem, 'Architecture_Overview');
  assert.equal(dedupSelf.displayTitle, '', 'FIN-F017 expected matching leading H1 to suppress duplicate header');

  const distinctTitle = resolveDisplayExportTitle(mdHost, 'Handoff Custom Title', 'handoff');
  assert.equal(distinctTitle.displayTitle, 'Handoff Custom Title');

  // FIN-F012: buildRichHTMLFragment / buildPrintableHTML must keep single <math>, zero .katex-html, zero <annotation>.
  const richHtml = await buildPrintableHTML(mdHost);
  assert.ok(richHtml.includes('<math'), 'FIN-F012 expected MathML <math> in printable HTML');
  assert.ok(!richHtml.includes('katex-html'), 'FIN-F012 must strip .katex-html SVG bloat from export HTML');
  assert.ok(!richHtml.includes('<annotation'), 'FIN-F012 must strip raw TeX <annotation> from export HTML');

  const plainOut = domToPlainTextPreservingTables(mdHost);
  assert.ok(plainOut.includes('r/s'), `FIN-F012 expected r/s in plain text, got:\n${plainOut}`);
  assert.ok(plainOut.includes('x²+7'), `FIN-F012 expected x²+7 in plain text, got:\n${plainOut}`);
  assert.ok(plainOut.includes('√(n²+z²)'), `FIN-F012 expected √(n²+z²) in plain text, got:\n${plainOut}`);
  assert.ok(!plainOut.includes('srx2+7'), 'FIN-F012 must not concatenate jumbled annotation runes');

  const blocks = await domToExportBlocks(mdHost);
  const allRuns = blocks.flatMap((b) => b.runs ?? []);
  const mathRuns = allRuns.filter((r) => typeof r.mathTex === 'string' && r.mathTex.length > 0);
  assert.ok(mathRuns.length >= 3, `FIN-F012 expected >= 3 MathTex runs for DOCX OMML, got ${mathRuns.length}`);
  assert.equal(blocks[0].kind, 'heading');

  // FIN-F013: Verify Shadow DOM measurement isolation when attachShadow is supported on measuring host.
  const shadowProto = window.HTMLElement.prototype;
  const origAttachShadow = shadowProto.attachShadow;
  let shadowAttachedCount = 0;
  shadowProto.attachShadow = function (opts) {
    shadowAttachedCount += 1;
    if (typeof origAttachShadow === 'function') {
      return origAttachShadow.call(this, opts);
    }
    return this;
  };
  try {
    // Exercise captureElementToDataURL path with math; runs Shadow measurement & 2D fallback cleanly.
    await withFallbackCanvasMock(async ({ drawnLines }) => {
      const capRes = await captureElementToDataURL(mdHost, 'png', dedupSelf.displayTitle);
      assert.ok(capRes.dataUrl.startsWith('data:image/png;base64,') || capRes.height > 0);
      assert.ok(shadowAttachedCount >= 1, 'FIN-F013 expected captureElementToDataURL to measure inside attachShadow host');
      assert.ok(drawnLines.some((l) => l.includes('r/s')), 'FIN-F012 expected 2D fallback to draw formatted inline math r/s');
      assert.ok(drawnLines.some((l) => l.includes('√(n²+z²)')), 'FIN-F012 expected 2D fallback to draw formatted block math √(n²+z²)');
    });
  } finally {
    shadowProto.attachShadow = origAttachShadow;
  }
}

console.log('test-export.mjs: checking math accent & unknown command preservation');
assert.equal(formatTexForPlainText('\\hat{x}'), 'hat(x)');
assert.equal(formatTexForPlainText('\\widehat{xy}'), 'hat(xy)');
assert.equal(formatTexForPlainText('\\bar{y}'), 'bar(y)');
assert.equal(formatTexForPlainText('\\overline{x+y}'), 'overline(x+y)');
assert.equal(formatTexForPlainText('\\underline{z}'), 'underline(z)');
assert.equal(formatTexForPlainText('\\tilde{a}'), 'tilde(a)');
assert.equal(formatTexForPlainText('\\vec{v}'), 'vec(v)');
assert.equal(formatTexForPlainText('\\dot{x} + \\ddot{y}'), 'dot(x) + ddot(y)');
assert.equal(formatTexForPlainText('\\customcmd{q} + \\unknown'), '\\customcmd(q) + \\unknown');
assert.equal(formatTexForPlainText('E = mc^2'), 'E = mc²');

console.log('test-export.mjs: all assertions passed');
