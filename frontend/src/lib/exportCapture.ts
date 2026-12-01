import type { BlockKind, ExportBlock, ListItem, TextRun } from '../../bindings/codementor/internal/export/models.js';
import {
  CHROME_SELECTOR,
  buildRichHTMLFragment,
  cloneSourceIntoSandbox,
  domToPlainTextPreservingTables,
  extractTableMatrix,
  inlineVisualsAsPNG,
} from './clipboard.ts';

export type ExportFormat = 'docx' | 'pdf' | 'png' | 'jpg';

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

function sameRunStyle(a: TextRun, b: InlineRunStyle): boolean {
  return (
    Boolean(a.bold) === b.bold &&
    Boolean(a.italic) === b.italic &&
    Boolean(a.code) === b.code &&
    Boolean(a.strike) === b.strike
  );
}

function makeTextRun(text: string, style: InlineRunStyle): TextRun {
  const run: TextRun = { text };
  if (style.bold) run.bold = true;
  if (style.italic) run.italic = true;
  if (style.code) run.code = true;
  if (style.strike) run.strike = true;
  return run;
}

export function extractInlineRuns(root: ParentNode): TextRun[] {
  const raw: TextRun[] = [];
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
    if (el.classList.contains('katex')) {
      const tex = el.querySelector('annotation[encoding="application/x-tex"]')?.textContent?.trim();
      const katexText = tex || el.querySelector('.katex-html')?.textContent?.trim() || '';
      pushRaw(katexText, style);
      return;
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

  const out: TextRun[] = [];
  let prevEndedBoundary = true;
  for (const r of raw) {
    if (r.text === '\n') {
      if (out.length > 0) {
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
    last.text = last.text.replace(/[ \n]+$/, '');
    if (last.text === '') {
      out.pop();
    } else {
      break;
    }
  }
  return out;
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

    if (tag === 'UL' || tag === 'OL') {
      flushOrphans();
      const listItems: ListItem[] = [];
      collectListItems(el, 0, listItems, doc);
      if (listItems.length > 0) {
        out.push({
          kind: 'list' as BlockKind,
          ordered: tag === 'OL',
          items: listItems.map((it) => it.text ?? ''),
          itemRuns: listItems.map((it) => it.runs ?? [{ text: it.text ?? '' }]),
          listItems,
        });
      }
      continue;
    }

    if (tag === 'BLOCKQUOTE') {
      flushOrphans();
      const text = readCleanInlineText(el);
      if (text) {
        const runs = extractInlineRuns(el);
        out.push({
          kind: 'blockquote' as BlockKind,
          text,
          runs: runs.length > 0 ? runs : undefined,
        });
      }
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

export async function domToExportBlocks(source: ParentNode): Promise<ExportBlock[]> {
  const sandbox = cloneSourceIntoSandbox(source);
  await inlineVisualsAsPNG(sandbox, source);
  const blocks: ExportBlock[] = [];
  collectBlocksFromParent(sandbox, blocks);

  if (blocks.length === 0) {
    const plain = domToPlainTextPreservingTables(sandbox);
    if (plain) {
      blocks.push({ kind: 'paragraph' as BlockKind, text: plain });
    }
  }
  return blocks;
}

export async function buildPrintableHTML(source: ParentNode): Promise<string> {
  const sandbox = cloneSourceIntoSandbox(source);
  await inlineVisualsAsPNG(sandbox, source);
  return buildRichHTMLFragment(sandbox);
}

function renderBlocksCanvasFallback(
  blocks: ExportBlock[],
  fallbackText: string,
  format: 'png' | 'jpg'
): { dataUrl: string; width: number; height: number } {
  const lines: string[] = [];
  for (const b of blocks) {
    if (b.kind === 'table' && b.rows) {
      for (const r of b.rows) {
        lines.push((r ?? []).join('  |  '));
      }
      lines.push('');
    } else if (b.kind === 'list' && b.listItems && b.listItems.length > 0) {
      b.listItems.forEach((it, idx) => {
        const padDepth = '  '.repeat(Math.max(0, it.depth ?? 0));
        const marker = it.ordered ? `${it.index && it.index > 0 ? it.index : idx + 1}.` : (it.depth ?? 0) >= 1 ? '◦' : '•';
        lines.push(`${padDepth}${marker} ${it.text ?? ''}`);
      });
      lines.push('');
    } else if (b.kind === 'list' && b.items) {
      b.items.forEach((it, idx) => lines.push(`${b.ordered ? `${idx + 1}.` : '•'} ${it}`));
      lines.push('');
    } else if (b.text) {
      lines.push(...b.text.split('\n'), '');
    }
  }
  if (lines.length === 0 && fallbackText) {
    lines.push(...fallbackText.split('\n'));
  }
  const width = 680;
  const lineH = 22;
  const pad = 28;
  const height = Math.min(8192, Math.max(140, pad * 2 + lines.length * lineH));
  if (height * 2 > MAX_CAPTURE_HEIGHT_PX) {
    throw new Error('캡처 높이가 16,384 px 상한을 초과했습니다. 장문 전체는 PDF 또는 DOCX 저장을 이용해 주세요.');
  }
  const canvas = document.createElement('canvas');
  canvas.width = width * 2;
  canvas.height = height * 2;
  const ctx = canvas.getContext('2d');
  if (!ctx) {
    throw new Error('캔버스 컨텍스트를 생성하지 못했습니다.');
  }
  ctx.scale(2, 2);
  ctx.fillStyle = '#FFFFFF';
  ctx.fillRect(0, 0, width, height);
  ctx.fillStyle = '#111315';
  ctx.font = '13px "Malgun Gothic", "Segoe UI", sans-serif';
  let y = pad + 14;
  for (const line of lines) {
    if (y > height - pad) break;
    ctx.fillText(line.slice(0, 120), pad, y);
    y += lineH;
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
  format: 'png' | 'jpg'
): Promise<{ dataUrl: string; width: number; height: number }> {
  const sandbox = cloneSourceIntoSandbox(source);
  await inlineVisualsAsPNG(sandbox, source);
  const sanitizedHTML = buildRichHTMLFragment(sandbox);
  if (!sanitizedHTML.trim()) {
    throw new Error('캡처할 콘텐츠가 비어 있습니다.');
  }

  const targetWidth = 680;
  const host = document.createElement('div');
  host.style.cssText = [
    'position:fixed',
    'left:-99999px',
    'top:0',
    `width:${targetWidth}px`,
    'padding:24px 28px',
    'background:#FFFFFF',
    'color:#111315',
    'font-family:"Malgun Gothic","맑은 고딕","Segoe UI",sans-serif',
    'font-size:13px',
    'line-height:1.55',
    'word-break:break-word',
    'overflow-wrap:anywhere',
    'box-sizing:border-box',
  ].join(';');
  host.innerHTML = sanitizedHTML;
  document.body.appendChild(host);

  let measuredWidth = targetWidth;
  let measuredHeight = 160;
  let xhtmlString = '';
  try {
    // Allow embedded data:image/png visuals inside host to decode before measuring
    await waitForHostImagesDecoded(host);
    await new Promise((r) => setTimeout(r, 20));
    const rect = host.getBoundingClientRect();
    measuredWidth = Math.max(240, Math.round(rect.width || targetWidth));
    measuredHeight = Math.max(80, Math.round(Math.max(rect.height, host.scrollHeight) + 4));

    if (measuredHeight * 2 > MAX_CAPTURE_HEIGHT_PX) {
      throw new Error(
        `이미지 높이가 WebView2 최대 한도(${MAX_CAPTURE_HEIGHT_PX.toLocaleString('en-US')} px)를 초과합니다. 장문 전체는 PDF 또는 DOCX로 저장하세요.`
      );
    }

    const wrapper = document.createElement('div');
    wrapper.setAttribute('xmlns', 'http://www.w3.org/1999/xhtml');
    wrapper.setAttribute(
      'style',
      `width:${measuredWidth}px;padding:24px 28px;background:#FFFFFF;color:#111315;font-family:"Malgun Gothic","Segoe UI",sans-serif;font-size:13px;line-height:1.55;box-sizing:border-box;word-break:break-word;`
    );
    wrapper.innerHTML = sanitizedHTML;
    xhtmlString = new XMLSerializer().serializeToString(wrapper);
  } finally {
    host.remove();
  }

  try {
    const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="${measuredWidth}" height="${measuredHeight}"><foreignObject width="100%" height="100%">${xhtmlString}</foreignObject></svg>`;
    const svgDataUrl = `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`;
    const img = await new Promise<HTMLImageElement>((resolve, reject) => {
      const el = new Image();
      el.onload = () => resolve(el);
      el.onerror = () => reject(new Error('foreignObject SVG decode failed'));
      el.src = svgDataUrl;
    });

    const scale = 2;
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

  const blocks = await domToExportBlocks(source);
  const plain = domToPlainTextPreservingTables(source);
  return renderBlocksCanvasFallback(blocks, plain, format);
}

export function triggerIsolatedPrint(sanitizedHTML: string, title = ''): void {
  const stage = document.getElementById('codementor-print-stage');
  if (!stage) {
    window.print();
    return;
  }

  stage.innerHTML = '';
  if (title.trim()) {
    const h = document.createElement('div');
    h.style.cssText =
      'margin:0 0 12px;padding-bottom:6px;border-bottom:1px solid #D8DDE3;font-size:17px;font-weight:700;color:#111315;';
    h.textContent = title.trim();
    stage.appendChild(h);
  }
  const contentWrap = document.createElement('div');
  contentWrap.innerHTML = sanitizedHTML;
  stage.appendChild(contentWrap);

  const cleanup = () => {
    stage.innerHTML = '';
    window.removeEventListener('afterprint', cleanup);
  };
  window.addEventListener('afterprint', cleanup);
  setTimeout(cleanup, 15000);
  requestAnimationFrame(() => {
    window.print();
  });
}
