import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { JSDOM } from 'jsdom';

// Install real browser DOM globals BEFORE importing DOMPurify/markdown-it helpers
// so DOMPurify runs identically to WebView2 instead of bypassing the window check (DBG-F008).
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
  HTMLTemplateElement: window.HTMLTemplateElement,
  DocumentFragment: window.DocumentFragment,
  HTMLFormElement: window.HTMLFormElement,
  DOMParser: window.DOMParser,
  NamedNodeMap: window.NamedNodeMap,
  NodeFilter: window.NodeFilter,
  MouseEvent: window.MouseEvent,
  getComputedStyle: window.getComputedStyle.bind(window),
});

const { renderMarkdown } = await import('../src/lib/markdown.ts');
const { enhanceRichMarkdown } = await import('../src/lib/richRender.ts');

// 1. DBG-F004 regression: fence with trailing info tokens / spaces must not hang + highlight.js works.
const t0 = performance.now();
const fenced = renderMarkdown(
  '```go main.go\npackage main\nfunc main() { _ = 1 --> 0 }\n```\n\n```ts\tindex.ts foo\nconst x: number = 1;\n```'
);
const elapsed = performance.now() - t0;
assert.ok(elapsed < 400, `expected <400ms, got ${elapsed}ms`);

const container = document.getElementById('root');
assert.ok(container, 'missing test root container');
container.innerHTML = fenced;
const codeHeadLabels = Array.from(container.querySelectorAll('.md-code-head span')).map((el) => el.textContent);
assert.deepEqual(codeHeadLabels, ['go', 'ts']);
assert.ok(container.querySelectorAll('.hljs-keyword').length > 0, 'expected highlight.js keyword spans');

// Copy button on highlighted code block must read exact source text (without HTML entity corruption).
let copiedText = '';
const mockClipboard = {
  writeText: async (txt) => {
    copiedText = txt;
  },
};
Object.defineProperty(window.navigator, 'clipboard', {
  value: mockClipboard,
  configurable: true,
});
Object.defineProperty(globalThis, 'navigator', {
  value: window.navigator,
  configurable: true,
});
const codeAction = enhanceRichMarkdown(container, { contentKey: fenced, isStreaming: false });
const firstCopyBtn = container.querySelector('.md-code-block button[data-copy-action="code"]');
assert.ok(firstCopyBtn, 'expected code copy button');
firstCopyBtn.dispatchEvent(new window.MouseEvent('click', { bubbles: true }));
assert.equal(copiedText, 'package main\nfunc main() { _ = 1 --> 0 }');
codeAction.destroy();

// 2. Unclosed fence terminates cleanly without hanging.
const unclosed = renderMarkdown('```python script.py\nprint("hello")');
container.innerHTML = unclosed;
assert.equal(container.querySelector('.md-code-head span')?.textContent, 'python');
assert.equal(container.querySelector('.md-code-block code')?.textContent, 'print("hello")');

// 3. XSS payloads & unsafe SVG/URL schemes must be escaped/blocked under active DOMPurify.
const xss = renderMarkdown(
  '<script>alert(1)</script>\n\n<svg onload="alert(1)"><foreignObject><div>evil</div></foreignObject></svg>\n\n[bad](javascript:alert(1))\n\n![x](x" onerror="alert(1))'
);
container.innerHTML = xss;
assert.equal(container.querySelectorAll('script, foreignObject').length, 0);
assert.equal(container.querySelectorAll('[onload], [onerror], [onclick]').length, 0);
assert.ok(!xss.includes('href="javascript:'));
assert.ok(xss.includes('&lt;script&gt;alert(1)&lt;/script&gt;'));

// 4. Tables, headings, and task lists render cleanly.
const rich = renderMarkdown('# Title\n\n| A | B |\n| --- | --- |\n| 1 | 2 |\n\n- [ ] Todo\n- [x] Done');
container.innerHTML = rich;
assert.equal(container.querySelector('h1')?.textContent, 'Title');
assert.equal(container.querySelectorAll('table th').length, 2);
assert.ok(rich.includes('☐ Todo') && rich.includes('☑ Done'));

// 5. DBG-F007: KaTeX radicals (\sqrt{x}, \sqrt[3]{x^2+1}) & accents MUST preserve both geometric <svg><path> and MathML after DOMPurify!
const mathHtml = renderMarkdown(
  'Inline $\\sqrt{x}$ and $\\sqrt[3]{x^2+1}$ and \\(\\widehat{abc}\\).\n\n$$\n\\frac{\\sqrt{y}}{2}\n$$\n\nPrice is \\$100 or $5 and $10.'
);
container.innerHTML = mathHtml;
assert.ok(container.querySelectorAll('.katex').length >= 4, 'expected rendered KaTeX spans');
assert.ok(container.querySelectorAll('.katex-mathml msqrt').length >= 2, 'expected MathML msqrt elements');
assert.ok(container.querySelectorAll('.katex-mathml mroot').length >= 1, 'expected MathML mroot element');
const inlineMathEl = container.querySelector('.md-math-inline');
assert.equal(inlineMathEl?.getAttribute('data-math-tex'), '\\sqrt{x}', 'expected inline data-math-tex attribute preserved');
assert.equal(inlineMathEl?.getAttribute('data-math-display'), 'false');
const displayMathEl = container.querySelector('.md-math-block');
assert.equal(displayMathEl?.getAttribute('data-math-tex'), '\\frac{\\sqrt{y}}{2}', 'expected display data-math-tex attribute preserved');
assert.equal(displayMathEl?.getAttribute('data-math-display'), 'true');
assert.ok(
  container.querySelectorAll('.katex-html svg path').length >= 3,
  'DBG-F007 regression: KaTeX geometric SVG paths inside .katex-html must survive DOMPurify'
);
assert.ok(container.querySelector('.md-math-block'), 'expected display math block wrapper');
assert.ok(container.textContent.includes('$100') && container.textContent.includes('$5 and $10'), 'currency must remain literal text');

// 6. DBG-F006: Mermaid source containing '-->' MUST survive DOMPurify in .md-visual-source and power copy/toggle/zoom.
const mermaidSrc = 'flowchart LR\n  A[Start] --> B[Finish]';
const chartSrc = '{"type":"bar","data":{"labels":["A"],"datasets":[{"label":"V","data":[1]}]}}';
const visuals = renderMarkdown(
  `\`\`\`mermaid\n${mermaidSrc}\n\`\`\`\n\n\`\`\`chart\n${chartSrc}\n\`\`\``
);
container.innerHTML = visuals;
const blocks = container.querySelectorAll('.md-visual-block');
assert.equal(blocks.length, 2);
assert.equal(blocks[0].getAttribute('data-visual-kind'), 'mermaid');
assert.equal(blocks[0].getAttribute('data-visual-code'), null, 'must not depend on DOMPurify-stripped data-visual-code attribute');
assert.equal(blocks[0].querySelector('.md-visual-source code')?.textContent, mermaidSrc);
assert.equal(blocks[1].querySelector('.md-visual-source code')?.textContent, chartSrc);

let zoomed = null;
const visualAction = enhanceRichMarkdown(container, {
  contentKey: visuals,
  isStreaming: true, // keep Mermaid/Chart from invoking browser canvas/SVG layout in jsdom; test UI actions directly
  onZoom: (payload) => {
    zoomed = payload;
  },
});

// Streaming placeholder test
const streamingVisuals = renderMarkdown('```mermaid\nflowchart TD\nA --> B', { streaming: true });
assert.ok(streamingVisuals.includes('is-streaming'));
assert.ok(streamingVisuals.includes('다이어그램 생성 중...'));

// Test copy, toggle, zoom on finished Mermaid block
copiedText = '';
blocks[0].querySelector('button[data-copy-action="code"]')?.dispatchEvent(new window.MouseEvent('click', { bubbles: true }));
assert.equal(copiedText, mermaidSrc, 'copy button on Mermaid block must preserve full flowchart with -->');

const toggleBtn = blocks[0].querySelector('button[data-visual-action="toggle"]');
const stageEl = blocks[0].querySelector('.md-visual-stage');
const srcEl = blocks[0].querySelector('.md-visual-source');
assert.ok(toggleBtn && stageEl && srcEl);
toggleBtn.dispatchEvent(new window.MouseEvent('click', { bubbles: true }));
assert.equal(srcEl.hasAttribute('hidden'), false, 'toggle must reveal source code');
assert.equal(stageEl.hasAttribute('hidden'), true, 'toggle must hide stage');
assert.equal(toggleBtn.textContent, '렌더');
toggleBtn.dispatchEvent(new window.MouseEvent('click', { bubbles: true }));
assert.equal(srcEl.hasAttribute('hidden'), true, 'second toggle must re-hide source code');
assert.equal(stageEl.hasAttribute('hidden'), false, 'second toggle must restore stage');

blocks[0].querySelector('button[data-visual-action="zoom"]')?.dispatchEvent(new window.MouseEvent('click', { bubbles: true }));
assert.deepEqual(zoomed, { kind: 'mermaid', code: mermaidSrc }, 'zoom action must emit exact Mermaid source with -->');
visualAction.destroy();

// 7. SEC-F006: isSafeHref must allow only #anchors and http/https/mailto, rejecting scheme-less '/' and '//'.
const linksHtml = renderMarkdown(
  '[ok-ext](https://example.com/a) [ok-mail](mailto:user@example.com) [ok-anchor](#sec) [bad-rel](/internal) [bad-proto](//evil.example/p) [bad-path](docs/readme.md) [bad-js](javascript:alert(1)) [bad-data](data:text/html,hi)'
);
container.innerHTML = linksHtml;
const hrefs = Array.from(container.querySelectorAll('a')).map((a) => a.getAttribute('href'));
assert.deepEqual(
  hrefs,
  ['https://example.com/a', 'mailto:user@example.com', '#sec'],
  `SEC-F006 regression: unexpected rendered link hrefs: ${JSON.stringify(hrefs)}`
);
const anchorExt = container.querySelector('a[href="https://example.com/a"]');
const anchorLocal = container.querySelector('a[href="#sec"]');
assert.equal(anchorExt?.getAttribute('target'), '_blank');
assert.equal(anchorLocal?.getAttribute('target'), null);

const __dir = path.dirname(fileURLToPath(import.meta.url));
const richRenderSrc = fs.readFileSync(path.resolve(__dir, '../src/lib/richRender.ts'), 'utf8');
assert.ok(!richRenderSrc.includes('bindFunctions'), 'SEC-F006: richRender.ts must not invoke Mermaid bindFunctions post-sanitize');
assert.ok(richRenderSrc.includes('devicePixelRatio'), 'SEC-F006: richRender.ts must clamp Chart.js devicePixelRatio');

console.log(`markdown.ts + DOMPurify(jsdom) verification PASS (${elapsed.toFixed(2)}ms for tricky fences)`);
