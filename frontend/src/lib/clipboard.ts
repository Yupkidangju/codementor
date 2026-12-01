import DOMPurify from 'dompurify';
import { formatTexForPlainText } from './mathFormat.ts';

export const CHROME_SELECTOR = [
  '.md-table-bar',
  '.md-visual-head',
  '.md-code-head button',
  'button[data-copy-action]',
  'button[data-copy-code]',
  'button[data-export-block]',
  '.copy-menu',
  '.selection-toolbar',
  'script',
  'style',
  'iframe',
  'object',
  'embed',
  'form',
  '[hidden]',
].join(', ');

const SELF_PRESERVING_SELECTOR = [
  '.md-visual-block',
  '.md-code-block',
  'table',
  'pre',
  'img',
  'p',
  'blockquote',
  'ul',
  'ol',
  'h1',
  'h2',
  'h3',
  'h4',
  'h5',
  'h6',
].join(', ');

const INLINE_STYLES: Record<string, string> = {
  h1: 'font-size:18px;font-weight:700;margin:14px 0 6px;padding-bottom:4px;border-bottom:1px solid #D8DDE3;color:#111315;',
  h2: 'font-size:16px;font-weight:700;margin:12px 0 6px;color:#111315;',
  h3: 'font-size:14px;font-weight:700;margin:10px 0 4px;color:#111315;',
  h4: 'font-size:13px;font-weight:600;margin:8px 0 4px;color:#57606A;',
  p: 'margin:0 0 8px;line-height:1.6;color:#111315;',
  ul: 'margin:0 0 8px;padding-left:20px;color:#111315;',
  ol: 'margin:0 0 8px;padding-left:20px;color:#111315;',
  li: 'margin:2px 0;line-height:1.55;color:#111315;',
  blockquote: 'margin:8px 0;padding:6px 12px;border-left:3px solid #0F4C81;background:#ECEFF2;color:#57606A;',
  table: 'border-collapse:collapse;width:100%;margin:10px 0;font-size:12.5px;table-layout:auto;color:#111315;',
  th: 'border:1px solid #D8DDE3;background:#F1F3F5;padding:6px 8px;text-align:left;font-weight:600;color:#111315;overflow-wrap:anywhere;word-break:break-word;vertical-align:top;',
  td: 'border:1px solid #D8DDE3;padding:6px 8px;text-align:left;color:#111315;overflow-wrap:anywhere;word-break:break-word;vertical-align:top;',
  pre: 'background:#F6F7F8;border:1px solid #D8DDE3;padding:8px 10px;font-family:Consolas,"Courier New",monospace;font-size:12px;line-height:1.45;white-space:pre-wrap;overflow-wrap:anywhere;word-break:break-word;color:#111315;margin:6px 0;',
  code: 'background:#F1F3F5;border:1px solid #D8DDE3;padding:1px 4px;font-family:Consolas,"Courier New",monospace;font-size:12px;color:#111315;',
  a: 'color:#0F4C81;text-decoration:underline;',
};

export function eastAsianWidth(str: string): number {
  let width = 0;
  for (const ch of str || '') {
    const cp = ch.codePointAt(0) ?? 0;
    if (
      cp < 0x20 ||
      (cp >= 0x7f && cp <= 0x9f) ||
      (cp >= 0x0300 && cp <= 0x036f) ||
      (cp >= 0x1160 && cp <= 0x11ff) ||
      (cp >= 0x1ab0 && cp <= 0x1aff) ||
      (cp >= 0x1dc0 && cp <= 0x1dff) ||
      (cp >= 0x200b && cp <= 0x200d) ||
      (cp >= 0x20d0 && cp <= 0x20ff) ||
      (cp >= 0xd7b0 && cp <= 0xd7ff) ||
      (cp >= 0xfe00 && cp <= 0xfe0f) ||
      (cp >= 0xfe20 && cp <= 0xfe2f) ||
      cp === 0xfeff
    ) {
      continue;
    }
    if (
      (cp >= 0x1100 && cp <= 0x115f) ||
      cp === 0x2329 ||
      cp === 0x232a ||
      (cp >= 0x2e80 && cp <= 0x303e) ||
      (cp >= 0x3040 && cp <= 0x30ff) ||
      (cp >= 0x3100 && cp <= 0x312f) ||
      (cp >= 0x3130 && cp <= 0x318f) ||
      (cp >= 0x3190 && cp <= 0x4dbf) ||
      (cp >= 0x4e00 && cp <= 0x9fff) ||
      (cp >= 0xa000 && cp <= 0xa4cf) ||
      (cp >= 0xa960 && cp <= 0xa97f) ||
      (cp >= 0xac00 && cp <= 0xd7a3) ||
      (cp >= 0xf900 && cp <= 0xfaff) ||
      (cp >= 0xfe10 && cp <= 0xfe1f) ||
      (cp >= 0xfe30 && cp <= 0xfe6f) ||
      (cp >= 0xff01 && cp <= 0xff60) ||
      (cp >= 0xffe0 && cp <= 0xffe6) ||
      (cp >= 0x1f300 && cp <= 0x1faff) ||
      (cp >= 0x20000 && cp <= 0x323af)
    ) {
      width += 2;
      continue;
    }
    width += 1;
  }
  return width;
}

function padRightEastAsian(str: string, targetWidth: number): string {
  const pad = Math.max(0, targetWidth - eastAsianWidth(str));
  return str + ' '.repeat(pad);
}

function cleanTableCellText(cell: Element): string {
  return (cell.textContent ?? '')
    .replace(/[\r\n\t]+/g, ' ')
    .replace(/\s{2,}/g, ' ')
    .trim();
}

function directTableRows(tableEl: HTMLTableElement): HTMLTableRowElement[] {
  const headRows: HTMLTableRowElement[] = [];
  const bodyRows: HTMLTableRowElement[] = [];
  const footRows: HTMLTableRowElement[] = [];

  for (const child of Array.from(tableEl.children)) {
    const tag = child.tagName.toUpperCase();
    if (tag === 'TR') {
      bodyRows.push(child as HTMLTableRowElement);
    } else if (tag === 'THEAD' || tag === 'TBODY' || tag === 'TFOOT') {
      const target = tag === 'THEAD' ? headRows : tag === 'TFOOT' ? footRows : bodyRows;
      for (const rowChild of Array.from(child.children)) {
        if (rowChild.tagName.toUpperCase() === 'TR') {
          target.push(rowChild as HTMLTableRowElement);
        }
      }
    }
  }
  return [...headRows, ...bodyRows, ...footRows];
}

export function extractTableMatrix(tableEl: HTMLTableElement): { rows: string[][]; hasHeaderRow: boolean } {
  const trs = directTableRows(tableEl);
  const rows: string[][] = [];
  let hasHeaderRow = false;

  trs.forEach((tr, idx) => {
    const cells = Array.from(tr.children).filter((el) => {
      const t = el.tagName.toUpperCase();
      return t === 'TH' || t === 'TD';
    });
    if (cells.length === 0) return;
    if (idx === 0) {
      const inThead = tr.parentElement?.tagName.toUpperCase() === 'THEAD';
      const allTh = cells.every((c) => c.tagName.toUpperCase() === 'TH');
      hasHeaderRow = inThead || allTh;
    }
    rows.push(cells.map(cleanTableCellText));
  });

  return { rows, hasHeaderRow };
}

export function extractTableTSV(tableEl: HTMLTableElement): string {
  const { rows } = extractTableMatrix(tableEl);
  return rows.map((row) => row.map((cell) => cell.replace(/[\r\n\t]+/g, ' ').trim()).join('\t')).join('\n');
}

export function formatAlignedPlainTable(rows: string[][], hasHeaderRow = true): string {
  if (!rows || rows.length === 0) return '';
  const colCount = Math.max(0, ...rows.map((r) => r.length));
  if (colCount === 0) return '';

  const widths: number[] = [];
  for (let c = 0; c < colCount; c += 1) {
    let maxW = 1;
    for (const row of rows) {
      const w = eastAsianWidth(row[c] ?? '');
      if (w > maxW) maxW = w;
    }
    widths.push(maxW);
  }

  const lines: string[] = [];
  rows.forEach((row, idx) => {
    const cells: string[] = [];
    for (let c = 0; c < colCount; c += 1) {
      cells.push(padRightEastAsian(row[c] ?? '', widths[c]));
    }
    lines.push(`| ${cells.join(' | ')} |`);
    if (idx === 0 && hasHeaderRow) {
      const sep = widths.map((w) => '─'.repeat(w));
      lines.push(`| ${sep.join(' | ')} |`);
    }
  });
  return lines.join('\n');
}

function getOwnerDocument(node: ParentNode): Document {
  if ('ownerDocument' in node && node.ownerDocument) {
    return node.ownerDocument;
  }
  return document;
}

export function cloneSourceIntoSandbox(source: ParentNode): HTMLElement {
  const doc = getOwnerDocument(source);
  const sandbox = doc.createElement('div');
  if ('nodeType' in source && source.nodeType === 11) {
    sandbox.appendChild(source.cloneNode(true));
  } else if ('nodeType' in source && source.nodeType === 1 && (source as Element).matches(SELF_PRESERVING_SELECTOR)) {
    sandbox.appendChild(source.cloneNode(true));
  } else {
    for (const child of Array.from(source.childNodes)) {
      sandbox.appendChild(child.cloneNode(true));
    }
  }
  sandbox.querySelectorAll(CHROME_SELECTOR).forEach((el) => el.remove());
  return sandbox;
}

function collectVisualBlocks(root?: ParentNode): Element[] {
  if (!root) return [];
  const blocks: Element[] = [];
  if ('nodeType' in root && root.nodeType === 1 && (root as Element).classList.contains('md-visual-block')) {
    blocks.push(root as Element);
  }
  for (const el of Array.from(root.querySelectorAll('.md-visual-block'))) {
    if (!blocks.includes(el)) {
      blocks.push(el);
    }
  }
  return blocks;
}

function readVisualFallbackText(block: Element): string {
  const rawEl = block.querySelector('.md-visual-raw code, .md-visual-raw, .md-visual-source code, .md-visual-source');
  if (rawEl?.textContent) return rawEl.textContent.trim();
  return '';
}

function canvasToOpaquePngDataUrl(canvas: HTMLCanvasElement): string | null {
  if (!canvas || canvas.width <= 0 || canvas.height <= 0) return null;
  try {
    const doc = canvas.ownerDocument || document;
    const out = doc.createElement('canvas');
    out.width = canvas.width;
    out.height = canvas.height;
    const ctx = out.getContext('2d');
    if (!ctx) {
      return canvas.toDataURL('image/png');
    }
    ctx.fillStyle = '#FFFFFF';
    ctx.fillRect(0, 0, out.width, out.height);
    ctx.drawImage(canvas, 0, 0);
    const dataUrl = out.toDataURL('image/png');
    return dataUrl.startsWith('data:image/png;base64,') ? dataUrl : null;
  } catch {
    return null;
  }
}

function parseNumericSvgAttr(val: string | null): number {
  const trimmed = (val || '').trim();
  if (!trimmed || trimmed.endsWith('%')) return 0;
  const parsed = Number.parseFloat(trimmed);
  return Number.isFinite(parsed) && parsed > 0 ? parsed : 0;
}

async function svgTo2xPngDataUrl(svg: SVGElement): Promise<string | null> {
  try {
    const doc = svg.ownerDocument || document;
    const rect = typeof svg.getBoundingClientRect === 'function' ? svg.getBoundingClientRect() : { width: 0, height: 0 };
    const vbAttr = svg.getAttribute('viewBox') || '';
    const vbParts = vbAttr
      .trim()
      .split(/[\s,]+/)
      .map((n) => Number.parseFloat(n));
    const vbWidth = vbParts.length === 4 && Number.isFinite(vbParts[2]) && vbParts[2] > 0 ? vbParts[2] : 0;
    const vbHeight = vbParts.length === 4 && Number.isFinite(vbParts[3]) && vbParts[3] > 0 ? vbParts[3] : 0;
    const attrWidth = parseNumericSvgAttr(svg.getAttribute('width'));
    const attrHeight = parseNumericSvgAttr(svg.getAttribute('height'));
    // Prefer natural SVG viewBox/numeric dimensions before sidebar-constrained rect width.
    let width = Math.max(1, Math.round(vbWidth || attrWidth || rect.width || 480));
    let height = Math.max(1, Math.round(vbHeight || attrHeight || rect.height || 240));
    const maxDim = Math.max(width, height);
    if (maxDim > 2048) {
      const ratio = 2048 / maxDim;
      width = Math.max(1, Math.round(width * ratio));
      height = Math.max(1, Math.round(height * ratio));
    }

    const clonedSvg = svg.cloneNode(true) as SVGElement;
    clonedSvg.setAttribute('xmlns', 'http://www.w3.org/2000/svg');
    clonedSvg.setAttribute('width', String(width));
    clonedSvg.setAttribute('height', String(height));

    const serialized = new XMLSerializer().serializeToString(clonedSvg);
    const svgDataUrl = `data:image/svg+xml;charset=utf-8,${encodeURIComponent(serialized)}`;

    const img = await new Promise<HTMLImageElement>((resolve, reject) => {
      const el = new Image();
      el.onload = () => resolve(el);
      el.onerror = () => reject(new Error('svg image decode failed'));
      el.src = svgDataUrl;
    });

    const scale = 2;
    const canvas = doc.createElement('canvas');
    canvas.width = Math.min(8192, Math.max(1, Math.round(width * scale)));
    canvas.height = Math.min(8192, Math.max(1, Math.round(height * scale)));
    const ctx = canvas.getContext('2d');
    if (!ctx) return null;
    ctx.fillStyle = '#FFFFFF';
    ctx.fillRect(0, 0, canvas.width, canvas.height);
    ctx.drawImage(img, 0, 0, canvas.width, canvas.height);
    const png = canvas.toDataURL('image/png');
    return png.startsWith('data:image/png;base64,') ? png : null;
  } catch {
    return null;
  }
}

export async function inlineVisualsAsPNG(cloneRoot: ParentNode, liveSource?: ParentNode): Promise<void> {
  const clonedBlocks = collectVisualBlocks(cloneRoot);
  if (clonedBlocks.length === 0) return;

  const liveBlocks = collectVisualBlocks(liveSource);
  const doc = getOwnerDocument(cloneRoot);

  for (let i = 0; i < clonedBlocks.length; i += 1) {
    const cloned = clonedBlocks[i];
    if (cloned.querySelector('img[src^="data:image/png;base64,"]')) {
      continue;
    }
    const live = liveBlocks[i] ?? cloned;
    const rawCode = readVisualFallbackText(live) || readVisualFallbackText(cloned);
    const kind = cloned.getAttribute('data-visual-kind') || 'visual';

    let pngDataUrl: string | null = null;
    const liveCanvas = live.querySelector<HTMLCanvasElement>('.md-visual-stage canvas');
    if (liveCanvas) {
      pngDataUrl = canvasToOpaquePngDataUrl(liveCanvas);
    } else {
      const liveSvg = live.querySelector<SVGElement>('.md-visual-stage svg');
      if (liveSvg) {
        pngDataUrl = await svgTo2xPngDataUrl(liveSvg);
      }
    }

    const errorTitle =
      live.querySelector('.md-visual-error-title')?.textContent?.trim() ||
      cloned.querySelector('.md-visual-error-title')?.textContent?.trim() ||
      '';

    cloned.querySelectorAll('.md-visual-head, .md-visual-source').forEach((el) => el.remove());
    const stage = cloned.querySelector('.md-visual-stage') ?? cloned;

    if (pngDataUrl) {
      const img = doc.createElement('img');
      img.setAttribute('src', pngDataUrl);
      img.setAttribute('alt', `${kind} diagram`);
      img.setAttribute('style', 'display:block;max-width:100%;height:auto;margin:6px 0;background:#FFFFFF;');
      stage.replaceWith(img);
      if (cloned.tagName.toUpperCase() === 'DIV') {
        cloned.setAttribute('style', 'margin:8px 0;padding:8px;border:1px solid #D8DDE3;background:#FFFFFF;');
      }
    } else if (rawCode && errorTitle) {
      const errWrap = doc.createElement('div');
      errWrap.setAttribute('class', 'md-visual-error');
      errWrap.setAttribute('style', 'margin:8px 0;padding:10px 12px;border:1px solid #FCA5A5;background:#FEF2F2;');
      const errTitle = doc.createElement('p');
      errTitle.setAttribute('class', 'md-visual-error-title');
      errTitle.setAttribute('style', 'margin:0 0 6px;color:#B91C1C;font-weight:600;font-size:12px;');
      errTitle.textContent = errorTitle;
      const pre = doc.createElement('pre');
      pre.setAttribute('style', INLINE_STYLES.pre);
      const code = doc.createElement('code');
      code.textContent = rawCode;
      pre.appendChild(code);
      errWrap.appendChild(errTitle);
      errWrap.appendChild(pre);
      cloned.replaceWith(errWrap);
    } else if (rawCode) {
      const pre = doc.createElement('pre');
      pre.setAttribute('style', INLINE_STYLES.pre);
      const code = doc.createElement('code');
      code.textContent = rawCode;
      pre.appendChild(code);
      cloned.replaceWith(pre);
    } else {
      cloned.remove();
    }
  }
}

const LIVE_BLK_ATTR = 'data-cm-live-blk';
const LIVE_VIS_ATTR = 'data-cm-live-vis';
const BLOCK_LEVEL_SELECTOR = 'p, div, h1, h2, h3, h4, h5, h6, ul, ol, li, table, pre, blockquote';
const INLINE_ANCESTOR_TAGS = new Set(['STRONG', 'B', 'EM', 'I', 'CODE', 'DEL', 'S', 'STRIKE']);

function findRangeScopeRoot(range: Range, hostBoundary?: Element | null): ParentNode {
  if (hostBoundary) return hostBoundary;
  let cur: Node | null = range.commonAncestorContainer;
  while (cur) {
    if (cur.nodeType === 1) {
      const el = cur as Element;
      if (el.getAttribute('data-selectable-content') === 'true') {
        return el;
      }
    }
    cur = cur.parentNode;
  }
  const ancestor = range.commonAncestorContainer;
  return ancestor.nodeType === 1 ? (ancestor as Element) : ancestor.parentElement ?? document.body;
}

function collectEnclosingInlineTags(range: Range, scopeRoot: ParentNode): string[] {
  const tags: string[] = [];
  let cur: Node | null = range.commonAncestorContainer;
  if (cur.nodeType !== 1) {
    cur = cur.parentNode;
  }
  while (cur && cur !== scopeRoot && cur.nodeType === 1) {
    const el = cur as Element;
    if (el.getAttribute('data-selectable-content') === 'true') break;
    const tag = el.tagName.toUpperCase();
    if (INLINE_ANCESTOR_TAGS.has(tag)) {
      if (tag !== 'CODE' || el.parentElement?.tagName.toUpperCase() !== 'PRE') {
        tags.push(tag.toLowerCase());
      }
    }
    cur = cur.parentNode;
  }
  return tags;
}

function buildInlinedVisualWrapper(doc: Document, pngDataUrl: string, kind: string): HTMLDivElement {
  const wrap = doc.createElement('div');
  wrap.className = 'md-visual-inlined';
  wrap.setAttribute('style', 'margin:8px 0;padding:8px;border:1px solid #D8DDE3;background:#FFFFFF;');
  const img = doc.createElement('img');
  img.setAttribute('src', pngDataUrl);
  img.setAttribute('alt', `${kind || 'visual'} diagram`);
  img.setAttribute('style', 'display:block;max-width:100%;height:auto;margin:6px 0;background:#FFFFFF;');
  wrap.appendChild(img);
  return wrap;
}

async function rasterizeLiveVisualNode(el: Element): Promise<string | null> {
  if (el.tagName.toUpperCase() === 'CANVAS') {
    return canvasToOpaquePngDataUrl(el as HTMLCanvasElement);
  }
  return await svgTo2xPngDataUrl(el as SVGElement);
}

/**
 * Clones a live DOM Range into a DocumentFragment while materializing any intersecting
 * `<canvas>`/`<svg>` visuals as 2x PNG images and preserving enclosing inline ancestor styles.
 */
export async function materializeRangeFragment(
  range: Range,
  hostBoundary?: Element | null
): Promise<DocumentFragment> {
  const doc = range.startContainer.ownerDocument ?? document;
  const scopeRoot = findRangeScopeRoot(range, hostBoundary);

  const liveBlkMap = new Map<string, Element>();
  const liveVisMap = new Map<string, Element>();
  const stampedNodes: Element[] = [];

  let frag: DocumentFragment;
  try {
    let blkIdx = 0;
    for (const blk of Array.from(scopeRoot.querySelectorAll('.md-visual-block'))) {
      let intersects = false;
      try {
        intersects = range.intersectsNode(blk);
      } catch {
        intersects = false;
      }
      if (intersects) {
        const id = `b${blkIdx++}`;
        blk.setAttribute(LIVE_BLK_ATTR, id);
        liveBlkMap.set(id, blk);
        stampedNodes.push(blk);
      }
    }

    let visIdx = 0;
    for (const vis of Array.from(scopeRoot.querySelectorAll('.md-visual-stage canvas, .md-visual-stage svg'))) {
      let intersects = false;
      try {
        intersects = range.intersectsNode(vis);
      } catch {
        intersects = false;
      }
      if (intersects) {
        const id = `v${visIdx++}`;
        vis.setAttribute(LIVE_VIS_ATTR, id);
        liveVisMap.set(id, vis);
        stampedNodes.push(vis);
      }
    }

    frag = range.cloneContents();
  } finally {
    for (const node of stampedNodes) {
      node.removeAttribute(LIVE_BLK_ATTR);
      node.removeAttribute(LIVE_VIS_ATTR);
    }
  }

  // Materialize cloned .md-visual-block subtrees strictly for visuals actually selected inside frag.
  for (const clonedBlk of Array.from(frag.querySelectorAll('.md-visual-block'))) {
    const clonedVis = clonedBlk.querySelector(`canvas[${LIVE_VIS_ATTR}], svg[${LIVE_VIS_ATTR}], canvas, svg`);
    if (!clonedVis) {
      // Partial selection grazed only block chrome without including the chart canvas/SVG itself.
      clonedBlk.remove();
      continue;
    }

    const visID = clonedVis.getAttribute(LIVE_VIS_ATTR) || '';
    const blkID = clonedBlk.getAttribute(LIVE_BLK_ATTR) || '';
    const liveBlk = blkID ? liveBlkMap.get(blkID) : undefined;
    const liveVis =
      (visID ? liveVisMap.get(visID) : undefined) ||
      liveBlk?.querySelector('.md-visual-stage canvas, .md-visual-stage svg') ||
      undefined;

    const kind = clonedBlk.getAttribute('data-visual-kind') || liveBlk?.getAttribute('data-visual-kind') || 'visual';
    const rawCode = (liveBlk ? readVisualFallbackText(liveBlk) : '') || readVisualFallbackText(clonedBlk);
    const pngDataUrl = liveVis ? await rasterizeLiveVisualNode(liveVis) : null;

    if (pngDataUrl) {
      clonedBlk.replaceWith(buildInlinedVisualWrapper(doc, pngDataUrl, kind));
    } else if (rawCode) {
      const pre = doc.createElement('pre');
      pre.setAttribute('style', INLINE_STYLES.pre);
      const code = doc.createElement('code');
      code.textContent = rawCode;
      pre.appendChild(code);
      clonedBlk.replaceWith(pre);
    } else {
      clonedBlk.remove();
    }
  }

  // Materialize bare canvas/svg nodes when the range did not wrap the enclosing .md-visual-block.
  for (const bareVis of Array.from(frag.querySelectorAll(`canvas[${LIVE_VIS_ATTR}], svg[${LIVE_VIS_ATTR}]`))) {
    const visID = bareVis.getAttribute(LIVE_VIS_ATTR) || '';
    const liveVis = visID ? liveVisMap.get(visID) : undefined;
    const pngDataUrl = liveVis ? await rasterizeLiveVisualNode(liveVis) : null;
    if (pngDataUrl) {
      const img = doc.createElement('img');
      img.setAttribute('src', pngDataUrl);
      img.setAttribute('alt', 'diagram');
      img.setAttribute('style', 'display:block;max-width:100%;height:auto;margin:6px 0;background:#FFFFFF;');
      bareVis.replaceWith(img);
    } else {
      bareVis.remove();
    }
  }

  frag.querySelectorAll(`[${LIVE_BLK_ATTR}], [${LIVE_VIS_ATTR}]`).forEach((el) => {
    el.removeAttribute(LIVE_BLK_ATTR);
    el.removeAttribute(LIVE_VIS_ATTR);
  });

  // Preserve enclosing inline ancestor tags (e.g. <strong>, <em>) when range lies inside a single inline span.
  if (!frag.querySelector(BLOCK_LEVEL_SELECTOR) && (frag.textContent ?? '').length > 0) {
    const inlineTags = collectEnclosingInlineTags(range, scopeRoot);
    if (inlineTags.length > 0) {
      let currentNodes = Array.from(frag.childNodes);
      for (const tag of inlineTags) {
        const wrapper = doc.createElement(tag);
        for (const n of currentNodes) {
          wrapper.appendChild(n);
        }
        currentNodes = [wrapper];
      }
      const wrapped = doc.createDocumentFragment();
      for (const n of currentNodes) {
        wrapped.appendChild(n);
      }
      return wrapped;
    }
  }

  return frag;
}

export function extractMathTexInfo(el: Element): { tex: string; display: boolean } | null {
  const attrTex = el.getAttribute('data-math-tex')?.trim() || '';
  const annoTex = el.querySelector('annotation[encoding="application/x-tex"]')?.textContent?.trim() || '';
  const tex = attrTex || annoTex;
  const mathEl = el.querySelector('math');
  const display =
    el.getAttribute('data-math-display') === 'true' ||
    el.classList.contains('md-math-block') ||
    mathEl?.getAttribute('display') === 'block';
  if (tex) return { tex, display };
  const fallbackTxt = mathEl?.textContent?.trim() || el.querySelector('.katex-html')?.textContent?.trim() || '';
  if (!fallbackTxt) return null;
  return { tex: fallbackTxt, display };
}

export function normalizeMathForExport(root: ParentNode): void {
  const doc = getOwnerDocument(root);
  const candidates = Array.from(root.querySelectorAll('[data-math-tex], .md-math-block, .katex'));
  for (const node of candidates) {
    if (root instanceof Node && !root.contains(node)) continue;
    const ancestorMath = node.parentElement?.closest('[data-math-tex], .md-math-block');
    if (ancestorMath && ancestorMath !== node && (!(root instanceof Node) || root.contains(ancestorMath))) continue;

    const info = extractMathTexInfo(node);
    const mathEl = node.tagName.toUpperCase() === 'MATH' ? node : node.querySelector('math');
    const isDisplay =
      info?.display ??
      (node.getAttribute('data-math-display') === 'true' ||
        node.classList.contains('md-math-block') ||
        mathEl?.getAttribute('display') === 'block');
    const tex = info?.tex || '';

    const wrapper = doc.createElement(isDisplay ? 'div' : 'span');
    wrapper.className = isDisplay ? 'md-math-block' : 'md-math-inline';
    if (tex) {
      wrapper.setAttribute('data-math-tex', tex);
    }
    wrapper.setAttribute('data-math-display', isDisplay ? 'true' : 'false');
    if (isDisplay) {
      wrapper.setAttribute('style', 'margin:8px 0;text-align:center;overflow:visible;');
    }

    if (mathEl) {
      const cleanMath = mathEl.cloneNode(true) as Element;
      cleanMath.querySelectorAll('annotation, annotation-xml, .katex-html').forEach((el) => el.remove());
      cleanMath.setAttribute('xmlns', 'http://www.w3.org/1998/Math/MathML');
      cleanMath.setAttribute('display', isDisplay ? 'block' : 'inline');
      wrapper.appendChild(cleanMath);
    } else if (tex) {
      wrapper.textContent = formatTexForPlainText(tex);
    } else {
      continue;
    }

    node.replaceWith(wrapper);
  }
}

export function buildRichHTMLFragment(source: ParentNode): string {
  const sandbox = cloneSourceIntoSandbox(source);
  normalizeMathForExport(sandbox);

  sandbox.querySelectorAll('.md-code-head').forEach((head) => {
    head.setAttribute(
      'style',
      'font-family:Consolas,"Courier New",monospace;font-size:11px;font-weight:700;color:#57606A;background:#ECEFF2;padding:3px 8px;border:1px solid #D8DDE3;border-bottom:0;'
    );
  });
  sandbox.querySelectorAll('.md-code-block').forEach((blk) => {
    blk.setAttribute('style', 'margin:8px 0;border:1px solid #D8DDE3;background:#F6F7F8;overflow:visible;');
  });
  sandbox.querySelectorAll('.md-table-wrap, .md-visual-stage').forEach((wrap) => {
    wrap.setAttribute('style', 'overflow:visible;max-width:none;width:100%;');
  });

  for (const [tag, css] of Object.entries(INLINE_STYLES)) {
    sandbox.querySelectorAll(tag).forEach((el) => {
      if (tag === 'code' && el.parentElement?.tagName.toUpperCase() === 'PRE') {
        el.setAttribute('style', 'font-family:Consolas,"Courier New",monospace;background:transparent;border:0;padding:0;');
        return;
      }
      const existing = el.getAttribute('style') || '';
      el.setAttribute('style', existing ? `${css}${existing}` : css);
    });
  }

  const rawHtml = sandbox.innerHTML;
  if (typeof window !== 'undefined' && typeof DOMPurify?.sanitize === 'function') {
    return DOMPurify.sanitize(rawHtml, {
      USE_PROFILES: { html: true, mathMl: true, svg: true },
      ADD_ATTR: ['style', 'target', 'rel', 'alt', 'src', 'data-math-tex', 'data-math-display', 'display', 'xmlns'],
      ALLOWED_URI_REGEXP: /^(?:(?:https?|mailto):|data:image\/(?:png|jpeg|jpg|gif|webp);base64,)/i,
      FORBID_TAGS: [
        'script',
        'style',
        'iframe',
        'object',
        'embed',
        'form',
        'foreignObject',
        'animate',
        'animateMotion',
        'animateTransform',
        'set',
        'use',
        'feImage',
        'audio',
        'video',
      ],
      FORBID_ATTR: ['onerror', 'onload', 'onclick', 'onmouseover', 'onfocus', 'onblur', 'xlink:href'],
    });
  }
  return rawHtml;
}

function serializePlainNode(node: Node, insidePre = false): string {
  if (node.nodeType === 3) {
    const val = node.nodeValue ?? '';
    if (insidePre) return val;
    return val.replace(/[\r\n\t]+/g, ' ').replace(/[ ]{2,}/g, ' ');
  }
  if (node.nodeType !== 1) {
    let out = '';
    for (const child of Array.from(node.childNodes)) {
      out += serializePlainNode(child, insidePre);
    }
    return out;
  }

  const el = node as Element;
  const tag = el.tagName.toUpperCase();

  if (el.matches(CHROME_SELECTOR)) return '';

  if (el.hasAttribute('data-math-tex') || el.classList.contains('md-math-block') || el.classList.contains('katex')) {
    const info = extractMathTexInfo(el);
    if (info?.tex) {
      const formatted = formatTexForPlainText(info.tex) || info.tex;
      return info.display ? `\n\n${formatted}\n\n` : formatted;
    }
  }

  if (tag === 'BR') return '\n';
  if (tag === 'HR') return '\n────────────────────────\n';

  if (tag === 'TABLE') {
    const { rows, hasHeaderRow } = extractTableMatrix(el as HTMLTableElement);
    const aligned = formatAlignedPlainTable(rows, hasHeaderRow);
    return aligned ? `\n\n${aligned}\n\n` : '';
  }

  if (el.classList.contains('md-code-block')) {
    const lang = el.querySelector('.md-code-head span')?.textContent?.trim() || '';
    const codeText = (el.querySelector('pre code')?.textContent ?? el.querySelector('pre')?.textContent ?? '').replace(
      /\n+$/,
      ''
    );
    const label = lang && lang.toLowerCase() !== 'text' ? `[${lang}]\n` : '';
    return `\n\n${label}${codeText}\n\n`;
  }

  if (el.classList.contains('md-visual-block')) {
    const fallback = readVisualFallbackText(el);
    return fallback ? `\n\n${fallback}\n\n` : '';
  }

  if (tag === 'PRE') {
    const text = (el.textContent ?? '').replace(/\n+$/, '');
    return `\n\n${text}\n\n`;
  }

  if (tag === 'BLOCKQUOTE') {
    const inner = Array.from(el.childNodes)
      .map((c) => serializePlainNode(c, false))
      .join('')
      .trim();
    if (!inner) return '';
    const indented = inner
      .split('\n')
      .map((line) => (line.trim() === '' ? '' : `  ${line}`))
      .join('\n');
    return `\n\n${indented}\n\n`;
  }

  if (tag === 'UL' || tag === 'OL') {
    const ordered = tag === 'OL';
    let idx = Number.parseInt(el.getAttribute('start') || '1', 10) || 1;
    const itemLines: string[] = [];
    for (const child of Array.from(el.children)) {
      if (child.tagName.toUpperCase() !== 'LI') continue;
      const prefix = ordered ? `${idx++}. ` : '• ';
      const text = Array.from(child.childNodes)
        .map((c) => serializePlainNode(c, false))
        .join('')
        .replace(/^\n+|\n+$/g, '')
        .trim();
      if (text) {
        const subLines = text.split('\n').map((l, liIdx) => (liIdx === 0 ? `${prefix}${l}` : `  ${l}`));
        itemLines.push(subLines.join('\n'));
      }
    }
    return itemLines.length > 0 ? `\n\n${itemLines.join('\n')}\n\n` : '';
  }

  const childrenText = Array.from(el.childNodes)
    .map((c) => serializePlainNode(c, insidePre))
    .join('');

  if (tag === 'H1' || tag === 'H2' || tag === 'H3' || tag === 'H4' || tag === 'H5' || tag === 'H6') {
    const trimmed = childrenText.trim();
    return trimmed ? `\n\n${trimmed}\n\n` : '';
  }
  if (tag === 'P' || tag === 'DIV' || tag === 'SECTION' || tag === 'ARTICLE') {
    const trimmed = childrenText.replace(/^[ \t]+|[ \t]+$/g, '');
    return trimmed ? `\n\n${trimmed}\n\n` : '';
  }

  return childrenText;
}

export function domToPlainTextPreservingTables(source: ParentNode): string {
  const sandbox = cloneSourceIntoSandbox(source);
  const raw = serializePlainNode(sandbox, false);
  return raw
    .split('\n')
    .map((line) => line.replace(/[ \t]+$/g, ''))
    .join('\n')
    .replace(/\n{3,}/g, '\n\n')
    .trim();
}

async function writeTextSafe(text: string): Promise<void> {
  if (!navigator.clipboard?.writeText) return;
  await navigator.clipboard.writeText(text);
}

export async function copyRichHTML(source: ParentNode | null, fallbackMarkdown = ''): Promise<void> {
  if (!source) {
    await writeTextSafe(fallbackMarkdown);
    return;
  }
  const sandbox = cloneSourceIntoSandbox(source);
  await inlineVisualsAsPNG(sandbox, source);
  const html = buildRichHTMLFragment(sandbox);
  const plain = domToPlainTextPreservingTables(sandbox) || fallbackMarkdown;

  if (typeof ClipboardItem !== 'undefined' && navigator.clipboard?.write) {
    try {
      const item = new ClipboardItem({
        'text/html': new Blob([html], { type: 'text/html' }),
        'text/plain': new Blob([plain], { type: 'text/plain' }),
      });
      await navigator.clipboard.write([item]);
      return;
    } catch {
      // Fallback to plain text if ClipboardItem write fails in headless/restricted environment.
    }
  }
  await writeTextSafe(plain);
}

export async function copyPlainTextPreservingTables(source: ParentNode | null, fallbackMarkdown = ''): Promise<void> {
  if (!source) {
    await writeTextSafe(fallbackMarkdown);
    return;
  }
  const plain = domToPlainTextPreservingTables(source) || fallbackMarkdown;
  await writeTextSafe(plain);
}

export async function copyMarkdownRaw(rawMarkdown: string): Promise<void> {
  await writeTextSafe(rawMarkdown || '');
}
