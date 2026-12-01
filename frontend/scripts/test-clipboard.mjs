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
const {
  eastAsianWidth,
  extractTableTSV,
  formatAlignedPlainTable,
  domToPlainTextPreservingTables,
  buildRichHTMLFragment,
} = await import('../src/lib/clipboard.ts');

// 1. East Asian display width measurement.
assert.equal(eastAsianWidth('ABC'), 3);
assert.equal(eastAsianWidth('한글'), 4);
assert.equal(eastAsianWidth('한글AB'), 6);
assert.equal(eastAsianWidth('漢字12'), 6);
assert.equal(eastAsianWidth('─'), 1);

// 2. Mixed Korean/ASCII Markdown rendering + table TSV button + TSV extraction.
const sampleMd = [
  '# 제목 테스트',
  '',
  '본문에 **굵은 글씨**와 `inline_var` 및 [링크](https://example.com)가 있습니다.',
  '',
  '> 인용문 한 줄',
  '',
  '| 항목 | 상태 | 설명 |',
  '| --- | --- | --- |',
  '| 인증 | OK | 한글과 ASCII 혼합 |',
  '| RateLimit | WARN | 초당 10회 |',
  '',
  '```go',
  'package main',
  'func hello() {}',
  '```',
].join('\n');

const container = document.getElementById('root');
assert.ok(container);
container.innerHTML = renderMarkdown(sampleMd);

// Code block header invariant + TSV button presence.
assert.deepEqual(
  Array.from(container.querySelectorAll('.md-code-head span')).map((el) => el.textContent),
  ['go']
);
assert.ok(container.querySelector('.md-table-bar button[data-copy-action="table-tsv"]'));

const table = container.querySelector('.md-table-wrap table');
assert.ok(table instanceof window.HTMLTableElement);
const tsv = extractTableTSV(table);
assert.equal(
  tsv,
  '항목\t상태\t설명\n인증\tOK\t한글과 ASCII 혼합\nRateLimit\tWARN\t초당 10회'
);

// 3. Plain text conversion preserves CJK column alignment and strips Markdown syntax/chrome.
const plain = domToPlainTextPreservingTables(container);
assert.ok(!plain.includes('**'), 'plain text must not contain markdown bold tokens');
assert.ok(!plain.includes('# '), 'plain text must not contain markdown heading markers');
assert.ok(!plain.includes('```'), 'plain text must not contain code fence backticks');
assert.ok(!plain.includes('복사'), 'plain text must strip copy buttons');
assert.ok(!plain.includes('TSV'), 'plain text must strip TSV chrome button');
assert.ok(plain.includes('제목 테스트'));
assert.ok(plain.includes('굵은 글씨'));
assert.ok(plain.includes('package main'));

const tableLines = plain.split('\n').filter((line) => line.startsWith('| '));
assert.equal(tableLines.length, 4, `expected header + sep + 2 rows, got ${tableLines.length}`);
const lineWidths = tableLines.map((l) => eastAsianWidth(l));
assert.ok(
  lineWidths.every((w) => w === lineWidths[0]),
  `expected identical East Asian display width across all table lines, got ${JSON.stringify(lineWidths)}\n${tableLines.join('\n')}`
);
assert.ok(tableLines[1].includes('─'), 'expected horizontal box separator row');

// Also check formatAlignedPlainTable directly.
const directAligned = formatAlignedPlainTable([
  ['Col', '이름'],
  ['a', '홍길동'],
]);
const directWidths = directAligned.split('\n').map((l) => eastAsianWidth(l));
assert.equal(directWidths[0], directWidths[1]);
assert.equal(directWidths[0], directWidths[2]);

// 4. Rich HTML builder: injects inline styles, strips chrome + XSS, keeps valid data:image/png.
const xssClone = container.cloneNode(true);
const evilScript = document.createElement('script');
evilScript.textContent = 'window.__pwned = true;';
xssClone.appendChild(evilScript);
const evilDiv = document.createElement('div');
evilDiv.setAttribute('onclick', 'alert(1)');
evilDiv.innerHTML = '<img src="data:image/png;base64,iVBORw0KGgo=" alt="chart" style="max-width:100%;" /><img src="javascript:alert(2)" onerror="alert(3)" />';
xssClone.appendChild(evilDiv);

const richHtml = buildRichHTMLFragment(xssClone);
assert.ok(!richHtml.includes('<script'), 'script must be stripped');
assert.ok(!richHtml.includes('onclick='), 'inline event handlers must be stripped');
assert.ok(!richHtml.includes('onerror='), 'onerror attribute must be stripped');
assert.ok(!richHtml.includes('javascript:'), 'javascript: URI must be stripped');
assert.ok(!richHtml.includes('data-copy-action="table-tsv"'), 'TSV button chrome must be stripped');
assert.ok(richHtml.includes('style="'), 'inline styles for Word/Notion must be injected and preserved');
assert.ok(richHtml.includes('border-collapse:collapse'), 'table inline style must survive sanitization');
assert.ok(richHtml.includes('data:image/png;base64,iVBORw0KGgo='), 'valid PNG data URI must be preserved');

console.log('test-clipboard.mjs: all assertions passed');
