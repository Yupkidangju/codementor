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
  NamedNodeMap: window.NamedNodeMap,
  NodeFilter: window.NodeFilter,
  getComputedStyle: window.getComputedStyle.bind(window),
});

const { renderMarkdown } = await import('../src/lib/markdown.ts');
const { domToExportBlocks, buildPrintableHTML, suggestExportTitle, MAX_CAPTURE_HEIGHT_PX } = await import(
  '../src/lib/exportCapture.ts'
);
const { materializeRangeFragment } = await import('../src/lib/clipboard.ts');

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

console.log('test-export.mjs: all assertions passed');
