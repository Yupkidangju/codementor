import type { BlockKind, ExportBlock, ListItem, TextRun } from '../../bindings/codementor/internal/export/models.js';
import {
  CHROME_SELECTOR,
  buildRichHTMLFragment,
  cloneSourceIntoSandbox,
  domToPlainTextPreservingTables,
  extractMathTexInfo,
  extractTableMatrix,
  inlineVisualsAsPNG,
  normalizeMathForExport,
} from './clipboard.ts';
import { formatTexForPlainText } from './mathFormat.ts';

export type ExportFormat = 'docx' | 'pdf' | 'png' | 'jpg';

export type ExportTextRun = TextRun & {
  mathTex?: string;
  mathDisplay?: boolean;
};

export const EXPORT_DOC_BASE_WIDTH_PX = 920;
export const EXPORT_DOC_MAX_WIDTH_PX = 1280;
export const MAX_CAPTURE_HEIGHT_PX = 16384;

export function suggestExportTitle(textOrRaw: string, fallback = 'codementor_export'): string {
  const firstLine = (textOrRaw || '')
    .replace(/\r/g, '')
    .split('\n')
    .map((l) => l.trim().replace(/^#+\s*/, ''))
    .find((l) => l.length > 0);
  if (!firstLine) return fallback;
  const cleaned = firstLine
    .replace(/[`*_~[\]()<>\\/:?"|]+/g, ' ')
    .replace(/\s+/g, '_')
    .replace(/^_+|_+$/g, '')
    .slice(0, 48);
  return cleaned || fallback;
}

function normalizeTitleForCompare(raw: string): string {
  return (raw || '')
    .replace(/[`*_~[\]()<>\\/:?"|]+/g, ' ')
    .replace(/\s+/g, ' ')
    .trim()
    .toLowerCase();
}

function findFirstMeaningfulElement(root: ParentNode): Element | null {
  for (const child of Array.from(root.childNodes)) {
    if (child.nodeType === 3) {
      if ((child.nodeValue ?? '').trim() !== '') return null;
      continue;
    }
    if (child.nodeType !== 1) continue;
    const el = child as Element;
    if (el.matches(CHROME_SELECTOR)) continue;
    return el;
  }
  return null;
}

/**
 * Derives the save filename stem and header title, omitting a redundant document header
 * when the exported body already starts with a matching Markdown heading (FIN-F017).
 */
export function resolveDisplayExportTitle(
  source: ParentNode | null | undefined,
  titleHint: string,
  fallback = 'codementor_export'
): { fileStem: string; displayTitle: string } {
  const fileStem = suggestExportTitle(titleHint, fallback);
  const firstLine = (titleHint || '')
    .replace(/\r/g, '')
    .split('\n')
    .map((l) => l.trim().replace(/^#+\s*/, ''))
    .find((l) => l.length > 0) || '';
  const defaultTitle =
    firstLine && firstLine.length <= 80 && !/[`*]/.test(firstLine)
      ? firstLine
      : fileStem.replace(/_/g, ' ');

  if (!source) {
    return { fileStem, displayTitle: defaultTitle };
  }

  const firstEl = findFirstMeaningfulElement(source);
  if (firstEl) {
    const tag = firstEl.tagName.toUpperCase();
    if (tag === 'H1' || tag === 'H2' || tag === 'H3') {
      const headingNorm = normalizeTitleForCompare(readCleanInlineText(firstEl));
      const hintNorm = normalizeTitleForCompare(firstLine);
      const stemNorm = normalizeTitleForCompare(fileStem.replace(/_/g, ' '));
      if (
        headingNorm &&
        (headingNorm === hintNorm ||
          headingNorm === stemNorm ||
          (stemNorm.length >= 16 && headingNorm.startsWith(stemNorm)))
      ) {
        return { fileStem, displayTitle: '' };
      }
    }
  }
  return { fileStem, displayTitle: defaultTitle };
}

function getOwnerDoc(node: ParentNode): Document {
  if ('ownerDocument' in node && node.ownerDocument) {
    return node.ownerDocument;
  }
  return document;
}

function readCleanInlineText(el: Element): string {
  const txt = domToPlainTextPreservingTables(el);
  if (txt) return txt;
  return (el.textContent ?? '').replace(/\s+/g, ' ').trim();
}

interface InlineRunStyle {
  bold: boolean;
  italic: boolean;
  code: boolean;
  strike: boolean;
}

function sameRunStyle(a: ExportTextRun, b: InlineRunStyle): boolean {
  return (
    !a.mathTex &&
    Boolean(a.bold) === b.bold &&
    Boolean(a.italic) === b.italic &&
    Boolean(a.code) === b.code &&
    Boolean(a.strike) === b.strike
  );
}

function makeTextRun(text: string, style: InlineRunStyle): ExportTextRun {
  const run: ExportTextRun = { text };
  if (style.bold) run.bold = true;
  if (style.italic) run.italic = true;
  if (style.code) run.code = true;
  if (style.strike) run.strike = true;
  return run;
}

export function extractInlineRuns(root: ParentNode): ExportTextRun[] {
  const raw: ExportTextRun[] = [];
  const baseStyle: InlineRunStyle = { bold: false, italic: false, code: false, strike: false };

  const pushRaw = (text: string, style: InlineRunStyle) => {
    if (!text) return;
    raw.push(makeTextRun(text, style));
  };

  const walk = (node: Node, style: InlineRunStyle) => {
    if (node.nodeType === 3) {
      const normalized = (node.nodeValue ?? '').replace(/[\r\n\t]+/g, ' ').replace(/[ ]{2,}/g, ' ');
      pushRaw(normalized, style);
      return;
    }
    if (node.nodeType !== 1) {
      for (const child of Array.from(node.childNodes)) {
        walk(child, style);
      }
      return;
    }
    const el = node as Element;
    const tag = el.tagName.toUpperCase();
    if (el.matches(CHROME_SELECTOR) || tag === 'IMG') {
      return;
    }
    if (el.hasAttribute('data-math-tex') || el.classList.contains('md-math-block') || el.classList.contains('katex')) {
      const info = extractMathTexInfo(el);
      if (info?.tex) {
        const readable = formatTexForPlainText(info.tex) || info.tex;
        raw.push({
          text: readable,
          mathTex: info.tex,
          mathDisplay: info.display || undefined,
        });
        return;
      }
    }
    if (tag === 'BR') {
      pushRaw('\n', baseStyle);
      return;
    }
    if (tag === 'P' && raw.length > 0 && raw[raw.length - 1].text !== '\n') {
      pushRaw('\n', baseStyle);
    }

    const nextStyle: InlineRunStyle = {
      bold: style.bold || tag === 'STRONG' || tag === 'B',
      italic: style.italic || tag === 'EM' || tag === 'I',
      code: style.code || tag === 'CODE',
      strike: style.strike || tag === 'DEL' || tag === 'S' || tag === 'STRIKE',
    };
    for (const child of Array.from(el.childNodes)) {
      walk(child, nextStyle);
    }
  };

  for (const child of Array.from(root.childNodes)) {
    walk(child, baseStyle);
  }

  const out: ExportTextRun[] = [];
  let prevEndedBoundary = true;
  for (const r of raw) {
    if (r.mathTex) {
      out.push(r);
      prevEndedBoundary = false;
      continue;
    }
    if (r.text === '\n') {
      if (out.length > 0 && !out[out.length - 1].mathTex) {
        out[out.length - 1].text = out[out.length - 1].text.replace(/[ ]+$/, '');
        if (out[out.length - 1].text === '') {
          out.pop();
        }
      }
      if (out.length > 0 && out[out.length - 1].text !== '\n') {
        out.push({ text: '\n' });
      }
      prevEndedBoundary = true;
      continue;
    }

    let text = r.text;
    if (prevEndedBoundary && text.startsWith(' ')) {
      text = text.slice(1);
    }
    if (!text) continue;
    prevEndedBoundary = text.endsWith(' ');

    const style: InlineRunStyle = {
      bold: Boolean(r.bold),
      italic: Boolean(r.italic),
      code: Boolean(r.code),
      strike: Boolean(r.strike),
    };
    const prev = out[out.length - 1];
    if (prev && prev.text !== '\n' && sameRunStyle(prev, style)) {
      prev.text += text;
    } else {
      out.push(makeTextRun(text, style));
    }
  }

  while (out.length > 0) {
    const last = out[out.length - 1];
    if (last.mathTex) break;
    last.text = last.text.replace(/[ \n]+$/, '');
    if (last.text === '') {
      out.pop();
    } else {
      break;
    }
  }
  return out;
}

const NESTED_COMPLEX_BLOCK_SELECTOR = 'img, table, pre, .md-code-block, .md-visual-block';

function collectChildLists(node: Element, outLists: Element[]): void {
  for (const child of Array.from(node.children)) {
    const tag = child.tagName.toUpperCase();
    if (tag === 'UL' || tag === 'OL') {
      outLists.push(child);
    } else {
      collectChildLists(child, outLists);
    }
  }
}

function collectListItems(listEl: Element, depth: number, outItems: ListItem[], doc: Document): void {
  const ordered = listEl.tagName.toUpperCase() === 'OL';
  let idx = Number.parseInt(listEl.getAttribute('start') || '1', 10) || 1;

  for (const child of Array.from(listEl.children)) {
    if (child.tagName.toUpperCase() !== 'LI') continue;

    const ownHolder = doc.createElement('div');
    for (const sub of Array.from(child.childNodes)) {
      if (sub.nodeType === 1) {
        const subTag = (sub as Element).tagName.toUpperCase();
        if (subTag === 'UL' || subTag === 'OL') continue;
      }
      ownHolder.appendChild(sub.cloneNode(true));
    }
    ownHolder.querySelectorAll('ul, ol').forEach((n) => n.remove());

    const ownText = readCleanInlineText(ownHolder);
    const ownRuns = extractInlineRuns(ownHolder);
    if (ownText || ownRuns.length > 0) {
      outItems.push({
        text: ownText,
        runs: ownRuns.length > 0 ? ownRuns : [{ text: ownText }],
        depth,
        ordered,
        index: ordered ? idx : 0,
      });
    }
    idx += 1;

    const nestedLists: Element[] = [];
    collectChildLists(child, nestedLists);
    for (const nl of nestedLists) {
      collectListItems(nl, depth + 1, outItems, doc);
    }
  }
}

function pushListBlock(items: ListItem[], orderedFallback: boolean, out: ExportBlock[]): void {
  if (items.length === 0) return;
  out.push({
    kind: 'list' as BlockKind,
    ordered: orderedFallback,
    items: items.map((it) => it.text ?? ''),
    itemRuns: items.map((it) => it.runs ?? [{ text: it.text ?? '' }]),
    listItems: items,
  });
}

function collectListFlow(
  listEl: Element,
  depth: number,
  pendingItems: ListItem[],
  out: ExportBlock[],
  doc: Document
): void {
  const ordered = listEl.tagName.toUpperCase() === 'OL';
  let idx = Number.parseInt(listEl.getAttribute('start') || '1', 10) || 1;

  const flushPending = () => {
    if (pendingItems.length > 0) {
      pushListBlock(pendingItems.splice(0, pendingItems.length), ordered, out);
    }
  };

  for (const child of Array.from(listEl.children)) {
    if (child.tagName.toUpperCase() !== 'LI') continue;

    let inlineBuf: Node[] = [];
    const flushInlineAsListItem = (isPrimary: boolean) => {
      if (inlineBuf.length === 0) return false;
      const holder = doc.createElement('div');
      for (const n of inlineBuf) {
        holder.appendChild(n.cloneNode(true));
      }
      inlineBuf = [];
      const ownText = readCleanInlineText(holder);
      const ownRuns = extractInlineRuns(holder);
      if (!ownText && ownRuns.length === 0) return false;
      pendingItems.push({
        text: ownText,
        runs: ownRuns.length > 0 ? ownRuns : [{ text: ownText }],
        depth,
        ordered: isPrimary ? ordered : false,
        index: isPrimary && ordered ? idx : 0,
      });
      return true;
    };

    let usedIdx = false;
    const visitLiNode = (node: Node) => {
      if (node.nodeType !== 1) {
        inlineBuf.push(node);
        return;
      }
      const subEl = node as Element;
      const subTag = subEl.tagName.toUpperCase();
      if (subEl.matches(CHROME_SELECTOR)) return;
      if (subTag === 'UL' || subTag === 'OL') {
        if (flushInlineAsListItem(!usedIdx)) usedIdx = true;
        collectListFlow(subEl, depth + 1, pendingItems, out, doc);
        return;
      }
      if (subEl.matches(NESTED_COMPLEX_BLOCK_SELECTOR)) {
        if (flushInlineAsListItem(!usedIdx)) usedIdx = true;
        flushPending();
        const nestedHolder = doc.createElement('div');
        nestedHolder.appendChild(subEl.cloneNode(true));
        collectBlocksFromParent(nestedHolder, out);
        usedIdx = true;
        return;
      }
      if (subEl.querySelector(NESTED_COMPLEX_BLOCK_SELECTOR) || subEl.querySelector('ul, ol')) {
        for (const grand of Array.from(subEl.childNodes)) {
          visitLiNode(grand);
        }
        return;
      }
      inlineBuf.push(node);
    };

    for (const sub of Array.from(child.childNodes)) {
      visitLiNode(sub);
    }
    if (flushInlineAsListItem(!usedIdx)) usedIdx = true;
    idx += 1;
  }
}

function collectBlockquoteFlow(bqEl: Element, out: ExportBlock[], doc: Document): void {
  if (!bqEl.querySelector(NESTED_COMPLEX_BLOCK_SELECTOR)) {
    const text = readCleanInlineText(bqEl);
    if (text) {
      const runs = extractInlineRuns(bqEl);
      out.push({
        kind: 'blockquote' as BlockKind,
        text,
        runs: runs.length > 0 ? runs : undefined,
      });
    }
    return;
  }

  let inlineBuf: Node[] = [];
  const flushQuote = () => {
    if (inlineBuf.length === 0) return;
    const holder = doc.createElement('div');
    for (const n of inlineBuf) {
      holder.appendChild(n.cloneNode(true));
    }
    inlineBuf = [];
    const text = readCleanInlineText(holder);
    if (text) {
      const runs = extractInlineRuns(holder);
      out.push({
        kind: 'blockquote' as BlockKind,
        text,
        runs: runs.length > 0 ? runs : undefined,
      });
    }
  };

  const visitQuoteNode = (node: Node) => {
    if (node.nodeType !== 1) {
      inlineBuf.push(node);
      return;
    }
    const subEl = node as Element;
    const subTag = subEl.tagName.toUpperCase();
    if (subEl.matches(CHROME_SELECTOR)) return;
    if (subEl.matches(NESTED_COMPLEX_BLOCK_SELECTOR)) {
      flushQuote();
      const nestedHolder = doc.createElement('div');
      nestedHolder.appendChild(subEl.cloneNode(true));
      collectBlocksFromParent(nestedHolder, out);
      return;
    }
    if ((subTag === 'UL' || subTag === 'OL') && subEl.querySelector(NESTED_COMPLEX_BLOCK_SELECTOR)) {
      flushQuote();
      const nestedHolder = doc.createElement('div');
      nestedHolder.appendChild(subEl.cloneNode(true));
      collectBlocksFromParent(nestedHolder, out);
      return;
    }
    if (subEl.querySelector(NESTED_COMPLEX_BLOCK_SELECTOR)) {
      for (const grand of Array.from(subEl.childNodes)) {
        visitQuoteNode(grand);
      }
      return;
    }
    inlineBuf.push(node);
  };

  for (const child of Array.from(bqEl.childNodes)) {
    visitQuoteNode(child);
  }
  flushQuote();
}

function collectBlocksFromParent(parent: ParentNode, out: ExportBlock[]): void {
  let orphanInline: Node[] = [];
  const doc = getOwnerDoc(parent);

  const flushOrphans = () => {
    if (orphanInline.length === 0) return;
    const holder = doc.createElement('div');
    for (const n of orphanInline) {
      holder.appendChild(n.cloneNode(true));
    }
    orphanInline = [];
    const text = domToPlainTextPreservingTables(holder);
    if (text) {
      const runs = extractInlineRuns(holder);
      out.push({
        kind: 'paragraph' as BlockKind,
        text,
        runs: runs.length > 0 ? runs : undefined,
      });
    }
  };

  for (const child of Array.from(parent.childNodes)) {
    if (child.nodeType === 3) {
      if ((child.nodeValue ?? '').trim() !== '') {
        orphanInline.push(child);
      }
      continue;
    }
    if (child.nodeType !== 1) continue;

    const el = child as Element;
    const tag = el.tagName.toUpperCase();

    if (el.matches(CHROME_SELECTOR)) {
      continue;
    }

    if (el.classList.contains('md-code-block')) {
      flushOrphans();
      const lang = el.querySelector('.md-code-head span')?.textContent?.trim() ?? '';
      const codeText = (el.querySelector('pre code')?.textContent ?? el.querySelector('pre')?.textContent ?? '').replace(
        /\n+$/,
        ''
      );
      if (codeText) {
        out.push({ kind: 'code' as BlockKind, language: lang, text: codeText });
      }
      continue;
    }

    if (tag === 'PRE') {
      flushOrphans();
      const codeText = (el.textContent ?? '').replace(/\n+$/, '');
      if (codeText) {
        out.push({ kind: 'code' as BlockKind, text: codeText });
      }
      continue;
    }

    if (tag === 'TABLE') {
      flushOrphans();
      const { rows, hasHeaderRow } = extractTableMatrix(el as HTMLTableElement);
      if (rows.length > 0) {
        out.push({ kind: 'table' as BlockKind, rows, hasHeader: hasHeaderRow });
      }
      continue;
    }

    if (tag === 'IMG') {
      flushOrphans();
      const src = el.getAttribute('src') || '';
      if (src.startsWith('data:image/png;base64,')) {
        out.push({
          kind: 'image_png' as BlockKind,
          pngDataBase64: src,
          alt: el.getAttribute('alt') || 'Diagram',
        });
      }
      continue;
    }

    if (tag === 'H1' || tag === 'H2' || tag === 'H3' || tag === 'H4' || tag === 'H5' || tag === 'H6') {
      flushOrphans();
      const level = Math.min(4, Math.max(1, Number.parseInt(tag.slice(1), 10) || 1));
      const text = readCleanInlineText(el);
      if (text) {
        out.push({ kind: 'heading' as BlockKind, level, text });
      }
      continue;
    }

    if (tag === 'UL' || tag === 'OL') {
      flushOrphans();
      if (!el.querySelector(NESTED_COMPLEX_BLOCK_SELECTOR)) {
        const listItems: ListItem[] = [];
        collectListItems(el, 0, listItems, doc);
        pushListBlock(listItems, tag === 'OL', out);
      } else {
        const pending: ListItem[] = [];
        collectListFlow(el, 0, pending, out, doc);
        pushListBlock(pending, tag === 'OL', out);
      }
      continue;
    }

    if (tag === 'BLOCKQUOTE') {
      flushOrphans();
      collectBlockquoteFlow(el, out, doc);
      continue;
    }

    if (tag === 'P') {
      flushOrphans();
      const imgs = Array.from(el.querySelectorAll('img')).filter((img) =>
        (img.getAttribute('src') || '').startsWith('data:image/png;base64,')
      );
      const text = readCleanInlineText(el);
      if (text) {
        const runs = extractInlineRuns(el);
        out.push({
          kind: 'paragraph' as BlockKind,
          text,
          runs: runs.length > 0 ? runs : undefined,
        });
      }
      for (const img of imgs) {
        out.push({
          kind: 'image_png' as BlockKind,
          pngDataBase64: img.getAttribute('src') || '',
          alt: img.getAttribute('alt') || 'Diagram',
        });
      }
      continue;
    }

    if (el.classList.contains('md-math-block') || (tag !== 'SPAN' && el.hasAttribute('data-math-tex'))) {
      flushOrphans();
      const info = extractMathTexInfo(el);
      if (info?.tex) {
        const readable = formatTexForPlainText(info.tex) || info.tex;
        const mathRun: ExportTextRun = {
          text: readable,
          mathTex: info.tex,
          mathDisplay: info.display || true,
        };
        out.push({
          kind: 'paragraph' as BlockKind,
          text: readable,
          runs: [mathRun],
        });
      }
      continue;
    }

    if (
      tag === 'DIV' ||
      tag === 'SECTION' ||
      tag === 'ARTICLE' ||
      tag === 'MAIN' ||
      tag === 'SPAN' && el.querySelector('table, pre, img, h1, h2, h3, h4, ul, ol, p, blockquote, .md-code-block')
    ) {
      flushOrphans();
      collectBlocksFromParent(el, out);
      continue;
    }

    orphanInline.push(child);
  }
  flushOrphans();
}

function collectBlocksFromPreparedRoot(preparedRoot: ParentNode): ExportBlock[] {
  const blocks: ExportBlock[] = [];
  collectBlocksFromParent(preparedRoot, blocks);

  if (blocks.length === 0) {
    const plain = domToPlainTextPreservingTables(preparedRoot);
    if (plain) {
      blocks.push({ kind: 'paragraph' as BlockKind, text: plain });
    }
  }
  return blocks;
}

export async function domToExportBlocks(source: ParentNode): Promise<ExportBlock[]> {
  const sandbox = cloneSourceIntoSandbox(source);
  normalizeMathForExport(sandbox);
  await inlineVisualsAsPNG(sandbox, source);
  return collectBlocksFromPreparedRoot(sandbox);
}

export async function buildPrintableHTML(source: ParentNode): Promise<string> {
  const sandbox = cloneSourceIntoSandbox(source);
  await inlineVisualsAsPNG(sandbox, source);
  return buildRichHTMLFragment(sandbox);
}

function escapeCaptureHTML(raw: string): string {
  return raw
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}

const FALLBACK_TITLE_FONT = '700 18px "Malgun Gothic", "Segoe UI", sans-serif';
const FALLBACK_H1_FONT = '700 17px "Malgun Gothic", "Segoe UI", sans-serif';
const FALLBACK_H2_FONT = '700 15px "Malgun Gothic", "Segoe UI", sans-serif';
const FALLBACK_H3_FONT = '700 14px "Malgun Gothic", "Segoe UI", sans-serif';
const FALLBACK_BODY_FONT = '13px "Malgun Gothic", "Segoe UI", sans-serif';
const FALLBACK_TABLE_HEAD_FONT = '600 12px "Malgun Gothic", "Segoe UI", sans-serif';
const FALLBACK_TABLE_CELL_FONT = '12px "Malgun Gothic", "Segoe UI", sans-serif';
const FALLBACK_CODE_FONT = '12px Consolas, "Cascadia Mono", monospace';

function wrapCanvasFallbackLines(ctx: CanvasRenderingContext2D, rawLines: string[], maxTextWidth: number): string[] {
  const out: string[] = [];
  const limit = Math.max(48, maxTextWidth);
  for (const raw of rawLines) {
    if (raw === '') {
      out.push('');
      continue;
    }
    let current = '';
    for (const ch of raw) {
      const candidate = current + ch;
      if (current !== '' && ctx.measureText(candidate).width > limit) {
        const lastSpace = current.lastIndexOf(' ');
        if (lastSpace > 0) {
          const tail = current.slice(lastSpace + 1);
          const nextWithTail = tail + ch;
          if (tail.length > 0 && ctx.measureText(nextWithTail).width <= limit) {
            out.push(current.slice(0, lastSpace));
            current = nextWithTail;
            continue;
          }
        }
        out.push(current);
        current = ch;
      } else {
        current = candidate;
      }
    }
    if (current !== '') {
      out.push(current);
    }
  }
  return out;
}

async function decodeRasterDataUrl(src: string, timeoutMs = 1500): Promise<HTMLImageElement | null> {
  if (typeof Image === 'undefined') return null;
  if (!src || !/^data:image\/(?:png|jpeg|jpg|gif|webp);base64,/i.test(src)) {
    return null;
  }
  return await new Promise<HTMLImageElement | null>((resolve) => {
    const el = new Image();
    let settled = false;
    const finish = (val: HTMLImageElement | null) => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      resolve(val);
    };
    const timer = setTimeout(() => finish(null), timeoutMs);
    el.onload = () => {
      const w = el.naturalWidth || el.width || 0;
      const h = el.naturalHeight || el.height || 0;
      finish(w > 0 && h > 0 ? el : null);
    };
    el.onerror = () => finish(null);
    el.src = src;
  });
}

type FallbackDrawItem =
  | { kind: 'text'; text: string; x: number; y: number; font: string; color: string }
  | { kind: 'rect'; x: number; y: number; w: number; h: number; fill: string; stroke?: string }
  | { kind: 'hr'; x1: number; x2: number; y: number; color: string }
  | { kind: 'image'; img: HTMLImageElement; x: number; y: number; w: number; h: number };

async function renderBlocksCanvasFallback(
  blocks: ExportBlock[],
  fallbackText: string,
  format: 'png' | 'jpg',
  title = ''
): Promise<{ dataUrl: string; width: number; height: number }> {
  const width = EXPORT_DOC_BASE_WIDTH_PX;
  const pad = 36;
  const contentWidth = width - pad * 2;
  const probeCanvas = document.createElement('canvas');
  const probeCtx = probeCanvas.getContext('2d');

  const wrapForFont = (rawLines: string[], font: string, x: number, rightPad = 0): string[] => {
    const avail = Math.max(60, width - pad - rightPad - x - 2);
    if (!probeCtx) {
      return rawLines;
    }
    probeCtx.font = font;
    return wrapCanvasFallbackLines(probeCtx, rawLines, avail);
  };

  const items: FallbackDrawItem[] = [];
  let y = pad + 18;

  const pushWrappedText = (
    rawLines: string[],
    font: string,
    x: number,
    lineHeight: number,
    color: string,
    rightPad = 0
  ) => {
    const wrapped = wrapForFont(rawLines, font, x, rightPad);
    for (const line of wrapped) {
      items.push({ kind: 'text', text: line, x, y, font, color });
      y += lineHeight;
    }
    return wrapped.length;
  };

  const trimmedTitle = title.trim();
  if (trimmedTitle) {
    pushWrappedText([trimmedTitle], FALLBACK_TITLE_FONT, pad, 26, '#111315');
    items.push({ kind: 'hr', x1: pad, x2: width - pad, y: y - 10, color: '#D8DDE3' });
    y += 12;
  }

  for (const b of blocks) {
    if (b.kind === 'heading') {
      const level = b.level ?? 1;
      const font = level <= 1 ? FALLBACK_H1_FONT : level === 2 ? FALLBACK_H2_FONT : FALLBACK_H3_FONT;
      const lh = level <= 1 ? 25 : 22;
      pushWrappedText((b.text || '').split('\n'), font, pad, lh, '#111315');
      y += 6;
      continue;
    }

    if (b.kind === 'blockquote') {
      const boxStart = y - 14;
      const count = pushWrappedText((b.text || '').split('\n'), FALLBACK_BODY_FONT, pad + 14, 21, '#475569', 10);
      if (count > 0) {
        items.unshift({ kind: 'rect', x: pad, y: boxStart, w: 3, h: count * 21 + 4, fill: '#0F4C81' });
      }
      y += 8;
      continue;
    }

    if (b.kind === 'code') {
      const boxTop = y - 13;
      const rawCodeLines = (b.text || '').split('\n');
      const wrappedCode = wrapForFont(rawCodeLines, FALLBACK_CODE_FONT, pad + 12, 12);
      const boxHeight = Math.max(24, wrappedCode.length * 18 + 12);
      items.push({ kind: 'rect', x: pad, y: boxTop, w: contentWidth, h: boxHeight, fill: '#F6F7F8', stroke: '#D8DDE3' });
      y += 2;
      for (const line of wrappedCode) {
        items.push({ kind: 'text', text: line, x: pad + 12, y, font: FALLBACK_CODE_FONT, color: '#1E293B' });
        y += 18;
      }
      y += 12;
      continue;
    }

    if (b.kind === 'table' && b.rows && b.rows.length > 0) {
      b.rows.forEach((row, rIdx) => {
        const font = rIdx === 0 && b.hasHeader ? FALLBACK_TABLE_HEAD_FONT : FALLBACK_TABLE_CELL_FONT;
        const rowLine = (row ?? []).join('  |  ');
        pushWrappedText([rowLine], font, pad, 20, '#111315');
        if (rIdx === 0 && b.hasHeader) {
          items.push({ kind: 'hr', x1: pad, x2: width - pad, y: y - 12, color: '#D8DDE3' });
          y += 2;
        }
      });
      y += 8;
      continue;
    }

    if (b.kind === 'list') {
      if (b.listItems && b.listItems.length > 0) {
        b.listItems.forEach((it, idx) => {
          const depth = Math.max(0, it.depth ?? 0);
          const x = pad + 8 + depth * 18;
          const marker = it.ordered ? `${it.index && it.index > 0 ? it.index : idx + 1}.` : depth >= 1 ? '◦' : '•';
          pushWrappedText([`${marker} ${it.text ?? ''}`], FALLBACK_BODY_FONT, x, 21, '#111315');
        });
      } else if (b.items && b.items.length > 0) {
        b.items.forEach((it, idx) => {
          const marker = b.ordered ? `${idx + 1}.` : '•';
          pushWrappedText([`${marker} ${it}`], FALLBACK_BODY_FONT, pad + 8, 21, '#111315');
        });
      }
      y += 8;
      continue;
    }

    if (b.kind === 'image_png') {
      const img = await decodeRasterDataUrl(b.pngDataBase64 || '');
      if (img) {
        const natW = img.naturalWidth || img.width;
        const natH = img.naturalHeight || img.height;
        const maxDrawW = contentWidth - 16;
        const dprGuess = natW > maxDrawW ? 2 : 1;
        const drawW = Math.min(maxDrawW, Math.max(1, Math.round(natW / dprGuess)));
        const drawH = Math.max(1, Math.round((drawW * natH) / natW));
        const imgTop = y - 10;
        items.push({
          kind: 'rect',
          x: pad,
          y: imgTop,
          w: contentWidth,
          h: drawH + 16,
          fill: '#FFFFFF',
          stroke: '#D8DDE3',
        });
        items.push({ kind: 'image', img, x: pad + 8, y: imgTop + 8, w: drawW, h: drawH });
        y = imgTop + drawH + 28;
      } else {
        pushWrappedText([`[이미지: ${b.alt || 'visual'}]`], FALLBACK_BODY_FONT, pad, 21, '#57606A');
        y += 6;
      }
      continue;
    }

    if (b.text) {
      pushWrappedText(b.text.split('\n'), FALLBACK_BODY_FONT, pad, 22, '#111315');
      y += 6;
    }
  }

  if (items.length === 0 && fallbackText) {
    pushWrappedText(fallbackText.split('\n'), FALLBACK_BODY_FONT, pad, 22, '#111315');
  }

  const height = Math.max(160, Math.ceil(y + pad));
  if (height > MAX_CAPTURE_HEIGHT_PX) {
    throw new Error(
      `이미지 높이가 WebView2 최대 한도(${MAX_CAPTURE_HEIGHT_PX.toLocaleString('en-US')} px)를 초과합니다. 장문 전체는 PDF 또는 DOCX로 저장하세요.`
    );
  }
  const scale = height * 2 <= MAX_CAPTURE_HEIGHT_PX ? 2 : 1;
  const canvas = document.createElement('canvas');
  canvas.width = width * scale;
  canvas.height = height * scale;
  const ctx = canvas.getContext('2d');
  if (!ctx) {
    throw new Error('캔버스 컨텍스트를 생성하지 못했습니다.');
  }
  ctx.scale(scale, scale);
  ctx.fillStyle = '#FFFFFF';
  ctx.fillRect(0, 0, width, height);

  for (const item of items) {
    if (item.kind === 'rect') {
      ctx.fillStyle = item.fill;
      ctx.fillRect(item.x, item.y, item.w, item.h);
      if (item.stroke && typeof ctx.strokeRect === 'function') {
        ctx.strokeStyle = item.stroke;
        ctx.lineWidth = 1;
        ctx.strokeRect(item.x, item.y, item.w, item.h);
      }
    } else if (item.kind === 'hr') {
      ctx.fillStyle = item.color;
      ctx.fillRect(item.x1, item.y, item.x2 - item.x1, 1);
    } else if (item.kind === 'image') {
      ctx.drawImage(item.img, item.x, item.y, item.w, item.h);
    } else {
      ctx.fillStyle = item.color;
      ctx.font = item.font;
      ctx.fillText(item.text, item.x, item.y);
    }
  }

  const mime = format === 'jpg' ? 'image/jpeg' : 'image/png';
  const quality = format === 'jpg' ? 0.92 : undefined;
  return {
    dataUrl: canvas.toDataURL(mime, quality),
    width,
    height,
  };
}

async function waitForHostImagesDecoded(host: HTMLElement): Promise<void> {
  const imgs = Array.from(host.querySelectorAll('img'));
  await Promise.all(
    imgs.map(async (img) => {
      if (!img.complete) {
        await new Promise<void>((resolve) => {
          const timer = setTimeout(resolve, 250);
          const done = () => {
            clearTimeout(timer);
            resolve();
          };
          img.addEventListener('load', done, { once: true });
          img.addEventListener('error', done, { once: true });
        });
      }
      if (typeof img.decode === 'function') {
        await img.decode().catch(() => {});
      }
    })
  );
}

export async function captureElementToDataURL(
  source: ParentNode,
  format: 'png' | 'jpg',
  title = ''
): Promise<{ dataUrl: string; width: number; height: number }> {
  const sandbox = cloneSourceIntoSandbox(source);
  await inlineVisualsAsPNG(sandbox, source);
  const sanitizedHTML = buildRichHTMLFragment(sandbox);
  if (!sanitizedHTML.trim()) {
    throw new Error('캡처할 콘텐츠가 비어 있습니다.');
  }

  const trimmedTitle = title.trim();
  const titleHeaderHTML = trimmedTitle
    ? `<div style="margin:0 0 14px;padding-bottom:8px;border-bottom:1px solid #D8DDE3;font-size:18px;font-weight:700;color:#111315;">${escapeCaptureHTML(trimmedTitle)}</div>`
    : '';
  const docHTML = `${titleHeaderHTML}${sanitizedHTML}`;

  const docStyleBase =
    'background:#FFFFFF;color:#111315;font-family:"Malgun Gothic","맑은 고딕","Segoe UI",sans-serif;font-size:13px;line-height:1.6;word-break:break-word;overflow-wrap:anywhere;box-sizing:border-box;padding:32px 36px;overflow:visible;';
  const shadowHost = document.createElement('div');
  shadowHost.style.cssText =
    'position:fixed;left:-99999px;top:0;width:auto;height:auto;pointer-events:none;opacity:0;z-index:-1;';
  document.body.appendChild(shadowHost);
  const hasShadow = typeof shadowHost.attachShadow === 'function';
  const measureRoot: ParentNode = hasShadow ? shadowHost.attachShadow({ mode: 'open' }) : shadowHost;
  const resetCss = hasShadow ? 'all:initial;display:block;' : '';
  const host = document.createElement('div');
  host.style.cssText = `${resetCss}width:${EXPORT_DOC_BASE_WIDTH_PX}px;${docStyleBase}`;
  host.innerHTML = docHTML;
  measureRoot.appendChild(host);

  let measuredWidth = EXPORT_DOC_BASE_WIDTH_PX;
  let measuredHeight = 160;
  let scale = 2;
  let xhtmlString = '';
  try {
    await waitForHostImagesDecoded(host);
    await new Promise((r) => setTimeout(r, 20));

    let neededWidth = Math.max(EXPORT_DOC_BASE_WIDTH_PX, Math.ceil(host.scrollWidth));
    for (const tbl of Array.from(host.querySelectorAll('table'))) {
      neededWidth = Math.max(neededWidth, Math.ceil(tbl.scrollWidth + 72));
    }
    for (const img of Array.from(host.querySelectorAll('img'))) {
      if (img.naturalWidth > 0) {
        neededWidth = Math.max(neededWidth, Math.ceil(img.naturalWidth / 2 + 96));
      }
    }
    measuredWidth = Math.min(EXPORT_DOC_MAX_WIDTH_PX, Math.max(EXPORT_DOC_BASE_WIDTH_PX, neededWidth));
    if (measuredWidth !== EXPORT_DOC_BASE_WIDTH_PX) {
      host.style.width = `${measuredWidth}px`;
      await new Promise((r) => setTimeout(r, 16));
    }

    const rect = host.getBoundingClientRect();
    measuredHeight = Math.max(120, Math.ceil(Math.max(rect.height, host.scrollHeight) + 16));
    if (measuredHeight > MAX_CAPTURE_HEIGHT_PX) {
      throw new Error(
        `이미지 높이가 WebView2 최대 한도(${MAX_CAPTURE_HEIGHT_PX.toLocaleString('en-US')} px)를 초과합니다. 장문 전체는 PDF 또는 DOCX로 저장하세요.`
      );
    }
    scale = measuredHeight * 2 <= MAX_CAPTURE_HEIGHT_PX ? 2 : 1;

    const wrapper = document.createElement('div');
    wrapper.setAttribute('xmlns', 'http://www.w3.org/1999/xhtml');
    wrapper.setAttribute('style', `width:${measuredWidth}px;${docStyleBase}`);
    wrapper.innerHTML = docHTML;
    wrapper.querySelectorAll('img').forEach((img) => {
      const cur = img.getAttribute('style') || '';
      if (!cur.includes('max-width')) {
        img.setAttribute('style', `${cur};max-width:100%;height:auto;`);
      }
    });
    xhtmlString = new XMLSerializer().serializeToString(wrapper);
  } finally {
    shadowHost.remove();
  }

  try {
    const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="${measuredWidth}" height="${measuredHeight}"><foreignObject width="100%" height="100%">${xhtmlString}</foreignObject></svg>`;
    const svgDataUrl = `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`;
    const img = await new Promise<HTMLImageElement>((resolve, reject) => {
      const el = new Image();
      const timer = setTimeout(() => reject(new Error('foreignObject SVG decode timeout')), 1500);
      el.onload = () => {
        clearTimeout(timer);
        resolve(el);
      };
      el.onerror = () => {
        clearTimeout(timer);
        reject(new Error('foreignObject SVG decode failed'));
      };
      el.src = svgDataUrl;
    });

    const canvas = document.createElement('canvas');
    canvas.width = measuredWidth * scale;
    canvas.height = measuredHeight * scale;
    const ctx = canvas.getContext('2d');
    if (!ctx) throw new Error('no 2d canvas context');

    ctx.fillStyle = '#FFFFFF';
    ctx.fillRect(0, 0, canvas.width, canvas.height);
    ctx.drawImage(img, 0, 0, canvas.width, canvas.height);

    const mime = format === 'jpg' ? 'image/jpeg' : 'image/png';
    const quality = format === 'jpg' ? 0.92 : undefined;
    const dataUrl = canvas.toDataURL(mime, quality);
    if (dataUrl && (dataUrl.startsWith('data:image/png;base64,') || dataUrl.startsWith('data:image/jpeg;base64,'))) {
      return { dataUrl, width: measuredWidth, height: measuredHeight };
    }
  } catch {
    // Fall back to pure-2D canvas text/table rendering if SVG foreignObject is tainted or unavailable
  }

  const blocks = collectBlocksFromPreparedRoot(sandbox);
  const plain = domToPlainTextPreservingTables(sandbox);
  return await renderBlocksCanvasFallback(blocks, plain, format, trimmedTitle);
}

export const PRINT_PAGE_STYLE_ID = 'codementor-print-page-style';

export function detectMaxTableColumnsInDOM(root: ParentNode): number {
  let maxCols = 0;
  for (const row of Array.from(root.querySelectorAll('table tr'))) {
    let cols = 0;
    for (const cell of Array.from(row.children)) {
      const tag = cell.tagName?.toUpperCase();
      if (tag === 'TH' || tag === 'TD') {
        cols += 1;
      }
    }
    if (cols > maxCols) {
      maxCols = cols;
    }
  }
  return maxCols;
}

export function triggerIsolatedPrint(sanitizedHTML: string, title = ''): void {
  const stage = document.getElementById('codementor-print-stage');
  if (!stage) {
    window.print();
    return;
  }

  document.getElementById(PRINT_PAGE_STYLE_ID)?.remove();
  stage.innerHTML = '';
  if (title.trim()) {
    const h = document.createElement('div');
    h.className = 'print-doc-title';
    h.style.cssText =
      'margin:0 0 12px;padding-bottom:6px;border-bottom:1px solid #D8DDE3;font-size:17px;font-weight:700;color:#111315;';
    h.textContent = title.trim();
    stage.appendChild(h);
  }
  const contentWrap = document.createElement('div');
  contentWrap.innerHTML = sanitizedHTML;
  contentWrap.querySelectorAll('.md-table-wrap, .md-visual-stage, .md-code-block').forEach((el) => {
    (el as HTMLElement).style.overflow = 'visible';
    (el as HTMLElement).style.maxWidth = 'none';
    (el as HTMLElement).style.width = '100%';
  });
  stage.appendChild(contentWrap);

  const isLandscape = detectMaxTableColumnsInDOM(contentWrap) >= 5;
  stage.classList.toggle('print-landscape', isLandscape);
  document.body?.classList.add('codementor-printing');

  const pageStyle = document.createElement('style');
  pageStyle.id = PRINT_PAGE_STYLE_ID;
  pageStyle.textContent = `@media print { @page { size: ${isLandscape ? 'A4 landscape' : 'A4 portrait'}; margin: ${isLandscape ? '14mm' : '16mm'}; } }`;
  document.head?.appendChild(pageStyle);

  let cleaned = false;
  let timerId: ReturnType<typeof setTimeout> | null = null;
  const cleanup = () => {
    if (cleaned) return;
    cleaned = true;
    if (timerId !== null) {
      clearTimeout(timerId);
      timerId = null;
    }
    pageStyle.remove();
    stage.classList.remove('print-landscape');
    document.body?.classList.remove('codementor-printing');
    stage.innerHTML = '';
    window.removeEventListener('afterprint', cleanup);
  };
  window.addEventListener('afterprint', cleanup);
  timerId = setTimeout(cleanup, 15000);
  requestAnimationFrame(() => {
    window.print();
  });
}
