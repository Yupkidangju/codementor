import MarkdownIt from 'markdown-it';
import DOMPurify from 'dompurify';
import katex from 'katex';
import hljs from 'highlight.js/lib/core';
import go from 'highlight.js/lib/languages/go';
import typescript from 'highlight.js/lib/languages/typescript';
import javascript from 'highlight.js/lib/languages/javascript';
import python from 'highlight.js/lib/languages/python';
import rust from 'highlight.js/lib/languages/rust';
import java from 'highlight.js/lib/languages/java';
import c from 'highlight.js/lib/languages/c';
import cpp from 'highlight.js/lib/languages/cpp';
import csharp from 'highlight.js/lib/languages/csharp';
import json from 'highlight.js/lib/languages/json';
import yaml from 'highlight.js/lib/languages/yaml';
import bash from 'highlight.js/lib/languages/bash';
import shell from 'highlight.js/lib/languages/shell';
import powershell from 'highlight.js/lib/languages/powershell';
import sql from 'highlight.js/lib/languages/sql';
import css from 'highlight.js/lib/languages/css';
import xml from 'highlight.js/lib/languages/xml';
import markdownLang from 'highlight.js/lib/languages/markdown';
import diff from 'highlight.js/lib/languages/diff';
import dockerfile from 'highlight.js/lib/languages/dockerfile';
import ini from 'highlight.js/lib/languages/ini';
import plaintext from 'highlight.js/lib/languages/plaintext';
import kotlin from 'highlight.js/lib/languages/kotlin';
import swift from 'highlight.js/lib/languages/swift';
import ruby from 'highlight.js/lib/languages/ruby';
import php from 'highlight.js/lib/languages/php';
import scss from 'highlight.js/lib/languages/scss';
import graphql from 'highlight.js/lib/languages/graphql';
import protobuf from 'highlight.js/lib/languages/protobuf';
import makefile from 'highlight.js/lib/languages/makefile';
import dos from 'highlight.js/lib/languages/dos';
import lua from 'highlight.js/lib/languages/lua';
import dart from 'highlight.js/lib/languages/dart';
import http from 'highlight.js/lib/languages/http';

export interface RenderOptions {
  streaming?: boolean;
}

hljs.registerLanguage('go', go);
hljs.registerLanguage('golang', go);
hljs.registerLanguage('typescript', typescript);
hljs.registerLanguage('ts', typescript);
hljs.registerLanguage('tsx', typescript);
hljs.registerLanguage('javascript', javascript);
hljs.registerLanguage('js', javascript);
hljs.registerLanguage('jsx', javascript);
hljs.registerLanguage('python', python);
hljs.registerLanguage('py', python);
hljs.registerLanguage('rust', rust);
hljs.registerLanguage('rs', rust);
hljs.registerLanguage('java', java);
hljs.registerLanguage('kotlin', kotlin);
hljs.registerLanguage('kt', kotlin);
hljs.registerLanguage('swift', swift);
hljs.registerLanguage('c', c);
hljs.registerLanguage('cpp', cpp);
hljs.registerLanguage('c++', cpp);
hljs.registerLanguage('csharp', csharp);
hljs.registerLanguage('cs', csharp);
hljs.registerLanguage('ruby', ruby);
hljs.registerLanguage('rb', ruby);
hljs.registerLanguage('php', php);
hljs.registerLanguage('json', json);
hljs.registerLanguage('yaml', yaml);
hljs.registerLanguage('yml', yaml);
hljs.registerLanguage('bash', bash);
hljs.registerLanguage('sh', bash);
hljs.registerLanguage('zsh', bash);
hljs.registerLanguage('shell', shell);
hljs.registerLanguage('powershell', powershell);
hljs.registerLanguage('ps1', powershell);
hljs.registerLanguage('dos', dos);
hljs.registerLanguage('bat', dos);
hljs.registerLanguage('cmd', dos);
hljs.registerLanguage('sql', sql);
hljs.registerLanguage('graphql', graphql);
hljs.registerLanguage('gql', graphql);
hljs.registerLanguage('protobuf', protobuf);
hljs.registerLanguage('proto', protobuf);
hljs.registerLanguage('css', css);
hljs.registerLanguage('scss', scss);
hljs.registerLanguage('xml', xml);
hljs.registerLanguage('html', xml);
hljs.registerLanguage('svelte', xml);
hljs.registerLanguage('vue', xml);
hljs.registerLanguage('markdown', markdownLang);
hljs.registerLanguage('md', markdownLang);
hljs.registerLanguage('diff', diff);
hljs.registerLanguage('dockerfile', dockerfile);
hljs.registerLanguage('makefile', makefile);
hljs.registerLanguage('make', makefile);
hljs.registerLanguage('ini', ini);
hljs.registerLanguage('toml', ini);
hljs.registerLanguage('lua', lua);
hljs.registerLanguage('dart', dart);
hljs.registerLanguage('http', http);
hljs.registerLanguage('plaintext', plaintext);
hljs.registerLanguage('text', plaintext);

function escapeHtml(raw: string): string {
  return raw
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}

function isSafeHref(rawUrl: string): boolean {
  const cleaned = rawUrl.replace(/[\u0000-\u0020]+/g, '').trim();
  if (!cleaned) return false;
  if (cleaned.startsWith('#')) return true;
  if (cleaned.startsWith('/') || cleaned.startsWith('\\')) return false;
  const schemeMatch = cleaned.match(/^([a-zA-Z][a-zA-Z0-9+.-]*):/);
  if (!schemeMatch) return false;
  const scheme = schemeMatch[1].toLowerCase();
  return scheme === 'http' || scheme === 'https' || scheme === 'mailto';
}

function renderKatexSafe(tex: string, displayMode: boolean): string {
  const escapedTex = escapeHtml(tex);
  try {
    const html = katex.renderToString(tex, {
      displayMode,
      throwOnError: false,
      strict: 'ignore',
      output: 'htmlAndMathml',
    });
    return displayMode
      ? `<div class="md-math-block" data-math-tex="${escapedTex}" data-math-display="true">${html}</div>`
      : `<span class="md-math-inline" data-math-tex="${escapedTex}" data-math-display="false">${html}</span>`;
  } catch {
    return displayMode
      ? `<pre class="md-visual-raw"><code>$$${escapeHtml(tex)}$$</code></pre>`
      : `<code class="md-inline-code">$${escapeHtml(tex)}$</code>`;
  }
}

const md = new MarkdownIt({
  html: false,
  linkify: true,
  breaks: true,
  typographer: false,
});

md.validateLink = isSafeHref;

// External links open outside the Wails frame safely.
const defaultLinkOpen =
  md.renderer.rules.link_open ??
  ((tokens, idx, options, _env, self) => self.renderToken(tokens, idx, options));

md.renderer.rules.link_open = (tokens, idx, options, env, self) => {
  const rawHref = tokens[idx].attrGet('href');
  const href = typeof rawHref === 'string' ? rawHref : '';
  if (/^https?:/i.test(href)) {
    tokens[idx].attrSet('target', '_blank');
    tokens[idx].attrSet('rel', 'noopener noreferrer');
  }
  return defaultLinkOpen(tokens, idx, options, env, self);
};

md.renderer.rules.code_inline = (tokens, idx) => {
  return `<code class="md-inline-code">${escapeHtml(tokens[idx].content)}</code>`;
};

md.renderer.rules.table_open = () =>
  '<div class="md-table-wrap"><div class="md-table-bar"><button type="button" class="md-vbtn" data-copy-action="table-tsv">TSV</button></div><table>';
md.renderer.rules.table_close = () => '</table></div>';

md.block.ruler.before('fence', 'math_block', (state, startLine, endLine, silent) => {
  const startPos = state.bMarks[startLine] + state.tShift[startLine];
  const maxPos = state.eMarks[startLine];
  if (state.sCount[startLine] - state.blkIndent >= 4) return false;
  if (startPos + 2 > maxPos) return false;

  const opener = state.src.slice(startPos, startPos + 2);
  if (opener !== '$$' && opener !== '\\[') return false;
  const closeDelim = opener === '$$' ? '$$' : '\\]';

  const firstRest = state.src.slice(startPos + 2, maxPos);
  const trimmedFirstRight = firstRest.trimEnd();
  if (trimmedFirstRight.endsWith(closeDelim)) {
    const closeIdx = firstRest.lastIndexOf(closeDelim);
    if (closeIdx >= 0 && firstRest.slice(closeIdx).trim() === closeDelim) {
      if (silent) return true;
      const token = state.push('math_block', 'math', 0);
      token.block = true;
      token.markup = opener;
      token.map = [startLine, startLine + 1];
      token.content = firstRest.slice(0, closeIdx).trim();
      state.line = startLine + 1;
      return true;
    }
  }

  if (silent) return true;

  const bodyLines: string[] = [];
  if (firstRest.trim() !== '') {
    bodyLines.push(firstRest);
  }

  let nextLine = startLine + 1;
  while (nextLine < endLine) {
    const lineStart = state.bMarks[nextLine] + state.tShift[nextLine];
    const lineMax = state.eMarks[nextLine];
    const rawLine = state.src.slice(lineStart, lineMax);
    const trimmedRight = rawLine.trimEnd();
    if (trimmedRight.endsWith(closeDelim)) {
      const closeIdx = rawLine.lastIndexOf(closeDelim);
      const before = rawLine.slice(0, closeIdx).trimEnd();
      if (before !== '') {
        bodyLines.push(before);
      }
      nextLine += 1;
      break;
    }
    bodyLines.push(rawLine);
    nextLine += 1;
  }

  const oldParent = state.parentType;
  const oldLineMax = state.lineMax;
  state.parentType = 'blockquote';
  state.lineMax = nextLine;

  const token = state.push('math_block', 'math', 0);
  token.block = true;
  token.markup = opener;
  token.map = [startLine, nextLine];
  token.content = bodyLines.join('\n').trim();

  state.parentType = oldParent;
  state.lineMax = oldLineMax;
  state.line = nextLine;
  return true;
});

md.inline.ruler.before('escape', 'math_inline', (state, silent) => {
  const pos = state.pos;
  const max = state.posMax;
  const src = state.src;
  if (pos >= max) return false;
  if (pos > 0 && src.charCodeAt(pos - 1) === 0x5c) return false;

  // Case 1: \( ... \)
  if (pos + 1 < max && src.charCodeAt(pos) === 0x5c && src.charCodeAt(pos + 1) === 0x28) {
    let cur = pos + 2;
    while (cur < max - 1) {
      if (src.charCodeAt(cur) === 0x5c) {
        if (src.charCodeAt(cur + 1) === 0x29) {
          const tex = src.slice(pos + 2, cur).trim();
          if (!tex) return false;
          if (!silent) {
            const tok = state.push('math_inline', 'math', 0);
            tok.markup = '\\(';
            tok.content = tex;
          }
          state.pos = cur + 2;
          return true;
        }
        cur += 2;
        continue;
      }
      cur += 1;
    }
    return false;
  }

  if (src.charCodeAt(pos) !== 0x24) return false;

  // Case 2: $$ ... $$ inline display math
  if (pos + 1 < max && src.charCodeAt(pos + 1) === 0x24) {
    let cur = pos + 2;
    while (cur < max - 1) {
      if (src.charCodeAt(cur) === 0x5c) {
        cur += 2;
        continue;
      }
      if (src.charCodeAt(cur) === 0x24 && src.charCodeAt(cur + 1) === 0x24) {
        const tex = src.slice(pos + 2, cur).trim();
        if (!tex) return false;
        if (!silent) {
          const tok = state.push('math_inline_display', 'math', 0);
          tok.markup = '$$';
          tok.content = tex;
        }
        state.pos = cur + 2;
        return true;
      }
      cur += 1;
    }
    return false;
  }

  // Case 3: $ ... $ single-line inline math with currency boundary guards
  const nextCh = pos + 1 < max ? src.charCodeAt(pos + 1) : 0;
  if (!nextCh || nextCh === 0x20 || nextCh === 0x09 || nextCh === 0x0a || nextCh === 0x24) {
    return false;
  }

  let cur = pos + 1;
  while (cur < max) {
    const ch = src.charCodeAt(cur);
    if (ch === 0x5c) {
      cur += 2;
      continue;
    }
    if (ch === 0x0a) return false;
    if (ch === 0x24) {
      if (cur + 1 < max && src.charCodeAt(cur + 1) === 0x24) return false;
      const prevCh = src.charCodeAt(cur - 1);
      if (prevCh === 0x20 || prevCh === 0x09) return false;
      const afterCh = cur + 1 < max ? src.charCodeAt(cur + 1) : 0;
      if (afterCh >= 0x30 && afterCh <= 0x39) return false;
      const tex = src.slice(pos + 1, cur).trim();
      if (!tex) return false;
      if (!silent) {
        const tok = state.push('math_inline', 'math', 0);
        tok.markup = '$';
        tok.content = tex;
      }
      state.pos = cur + 1;
      return true;
    }
    cur += 1;
  }
  return false;
});

md.renderer.rules.math_inline = (tokens, idx) => renderKatexSafe(tokens[idx].content, false);
md.renderer.rules.math_inline_display = (tokens, idx) => renderKatexSafe(tokens[idx].content, true);
md.renderer.rules.math_block = (tokens, idx) => renderKatexSafe(tokens[idx].content, true);

// Convert GFM checkbox prefixes [ ] / [x] inside list items into crisp visual Glyphs.
md.core.ruler.after('inline', 'task_list_glyphs', (state) => {
  const tokens = state.tokens;
  for (let i = 2; i < tokens.length; i += 1) {
    if (tokens[i].type !== 'inline') continue;
    if (tokens[i - 1].type !== 'paragraph_open') continue;
    if (tokens[i - 2].type !== 'list_item_open') continue;
    const children = tokens[i].children;
    if (!children || children.length === 0) continue;
    const first = children[0];
    if (first.type !== 'text') continue;
    if (/^\[ \]\s+/.test(first.content)) {
      first.content = first.content.replace(/^\[ \]\s+/, '☐ ');
    } else if (/^\[[xX]\]\s+/.test(first.content)) {
      first.content = first.content.replace(/^\[[xX]\]\s+/, '☑ ');
    }
  }
});

md.renderer.rules.fence = (tokens, idx, _options, env) => {
  const token = tokens[idx];
  const info = token.info ? token.info.trim() : '';
  const firstToken = info ? info.split(/\s+/)[0] : '';
  const lang = firstToken.toLowerCase();
  const displayLang = firstToken || 'text';
  const rawCode = token.content.replace(/\n$/, '');
  const encodedRaw = escapeHtml(rawCode);
  const renderEnv = (env ?? {}) as RenderOptions;

  if (lang === 'mermaid' || lang === 'chart' || lang === 'chartjs') {
    const visualKind = lang === 'mermaid' ? 'mermaid' : 'chart';
    const badgeLabel = visualKind === 'mermaid' ? 'MERMAID' : 'CHART.JS';

    if (renderEnv.streaming) {
      const waitLabel =
        visualKind === 'mermaid' ? '다이어그램 생성 중...' : '차트 생성 중...';
      return (
        `<div class="md-visual-block is-streaming" data-visual-kind="${visualKind}">` +
        `<div class="md-visual-head"><span class="mono">${badgeLabel} · ${waitLabel}</span>` +
        `<button type="button" class="md-code-copy" data-copy-action="code">복사</button></div>` +
        `<pre class="md-visual-raw"><code>${encodedRaw}</code></pre></div>`
      );
    }

    const loadingLabel =
      visualKind === 'mermaid' ? '다이어그램 렌더링 중...' : '차트 렌더링 중...';
    return (
      `<div class="md-visual-block" data-visual-kind="${visualKind}">` +
      `<div class="md-visual-head">` +
      `<span class="mono">${badgeLabel}</span>` +
      `<div class="md-visual-tools">` +
      `<button type="button" class="md-vbtn" data-visual-action="toggle">코드</button>` +
      `<button type="button" class="md-vbtn" data-visual-action="zoom">확대</button>` +
      `<button type="button" class="md-code-copy" data-copy-action="code">복사</button>` +
      `<button type="button" class="md-vbtn" data-export-block="visual">저장</button>` +
      `</div></div>` +
      `<div class="md-visual-stage"><div class="md-visual-loading mono">${loadingLabel}</div></div>` +
      `<pre class="md-visual-source md-visual-raw" hidden><code>${encodedRaw}</code></pre>` +
      `</div>`
    );
  }

  let highlighted = '';
  if (firstToken && hljs.getLanguage(lang)) {
    try {
      highlighted = hljs.highlight(rawCode, { language: lang, ignoreIllegals: true }).value;
    } catch {
      highlighted = escapeHtml(rawCode);
    }
  } else {
    highlighted = escapeHtml(rawCode);
  }

  const langClass = firstToken ? ` language-${escapeHtml(lang)}` : '';
  return (
    `<div class="md-code-block">` +
    `<div class="md-code-head"><span>${escapeHtml(displayLang)}</span>` +
    `<div class="md-visual-tools">` +
    `<button type="button" class="md-code-copy" data-copy-action="code">복사</button>` +
    `<button type="button" class="md-code-copy" data-export-block="code">저장</button>` +
    `</div></div>` +
    `<pre><code class="hljs${langClass}">${highlighted}</code></pre></div>`
  );
};

export function renderMarkdown(raw: string, opts?: RenderOptions): string {
  if (!raw) return '';
  const norm = raw.replace(/\r\n/g, '\n');
  const html = md.render(norm, { streaming: Boolean(opts?.streaming) });

  if (typeof window !== 'undefined' && typeof DOMPurify?.sanitize === 'function') {
    return DOMPurify.sanitize(html, {
      USE_PROFILES: { html: true, mathMl: true, svg: true },
      ADD_ATTR: [
        'target',
        'rel',
        'data-visual-kind',
        'data-visual-action',
        'data-copy-action',
        'data-export-block',
        'data-math-tex',
        'data-math-display',
      ],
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
        'image',
        'feImage',
        'audio',
        'video',
      ],
      FORBID_ATTR: ['onerror', 'onload', 'onclick', 'onmouseover', 'onfocus', 'xlink:href'],
    });
  }
  return html;
}
