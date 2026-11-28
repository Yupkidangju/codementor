// Pure TypeScript XSS-safe Markdown renderer.
// Escapes all raw HTML entities BEFORE applying Markdown constructs.

function escapeHtml(raw: string): string {
  return raw
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}

function renderInline(escaped: string): string {
  const codes: string[] = [];
  let text = escaped.replace(/`([^`\n]+)`/g, (_m, code) => {
    const idx = codes.length;
    codes.push(`<code class="md-inline-code">${code}</code>`);
    return `\u0000CODE${idx}\u0000`;
  });

  text = text.replace(/\*\*([^*\n]+)\*\*/g, '<strong>$1</strong>');
  text = text.replace(/__([^_\n]+)__/g, '<strong>$1</strong>');
  text = text.replace(/\*([^*\n]+)\*/g, '<em>$1</em>');
  text = text.replace(/~~([^~\n]+)~~/g, '<del>$1</del>');

  return text.replace(/\u0000CODE(\d+)\u0000/g, (_m, idx) => codes[Number(idx)] ?? '');
}

function isTableSeparator(line: string): boolean {
  const trimmed = line.trim();
  if (!trimmed.includes('|')) return false;
  return /^\|?(\s*:?-{3,}:?\s*\|)+\s*:?-{3,}:?\s*\|?$/.test(trimmed);
}

function splitTableCells(line: string): string[] {
  const trimmed = line.trim().replace(/^\|/, '').replace(/\|$/, '');
  return trimmed.split('|').map((c) => c.trim());
}

function parseFenceStart(line: string): string | null {
  const m = line.match(/^\s*```(.*)$/);
  if (!m) return null;
  const info = m[1].trim();
  const token = info ? info.split(/\s+/)[0] : '';
  return token;
}

function isFenceEnd(line: string): boolean {
  return /^\s*```\s*$/.test(line);
}

export function renderMarkdown(raw: string): string {
  if (!raw) return '';
  const norm = raw.replace(/\r\n/g, '\n');
  const lines = norm.split('\n');
  const out: string[] = [];

  let i = 0;
  while (i < lines.length) {
    const line = lines[i];

    // Fenced code block ```info-string
    const fenceLang = parseFenceStart(line);
    if (fenceLang !== null) {
      const lang = escapeHtml(fenceLang || 'text');
      const codeLines: string[] = [];
      i++;
      while (i < lines.length && !isFenceEnd(lines[i])) {
        codeLines.push(lines[i]);
        i++;
      }
      if (i < lines.length) i++;
      const escapedCode = escapeHtml(codeLines.join('\n'));
      const encodedAttr = escapeHtml(codeLines.join('\n'));
      out.push(
        `<div class="md-code-block"><div class="md-code-head"><span>${lang}</span><button type="button" class="md-code-copy" data-copy-code="${encodedAttr}">복사</button></div><pre><code>${escapedCode}</code></pre></div>`
      );
      continue;
    }

    // Blank line
    if (line.trim() === '') {
      i++;
      continue;
    }

    // Horizontal rule
    if (/^\s*([-*_])\s*\1\s*\1[\s\-*_]*$/.test(line)) {
      out.push('<hr />');
      i++;
      continue;
    }

    // Headings #..####
    const headingMatch = line.match(/^(#{1,4})\s+(.+)$/);
    if (headingMatch) {
      const level = headingMatch[1].length;
      out.push(`<h${level}>${renderInline(escapeHtml(headingMatch[2].trim()))}</h${level}>`);
      i++;
      continue;
    }

    // Markdown table
    if (line.includes('|') && i + 1 < lines.length && isTableSeparator(lines[i + 1])) {
      const headers = splitTableCells(line);
      i += 2;
      const rows: string[][] = [];
      while (i < lines.length && lines[i].includes('|') && lines[i].trim() !== '') {
        rows.push(splitTableCells(lines[i]));
        i++;
      }
      const thHtml = headers.map((h) => `<th>${renderInline(escapeHtml(h))}</th>`).join('');
      const bodyHtml = rows
        .map(
          (r) =>
            `<tr>${headers
              .map((_h, idx) => `<td>${renderInline(escapeHtml(r[idx] ?? ''))}</td>`)
              .join('')}</tr>`
        )
        .join('');
      out.push(`<div class="md-table-wrap"><table><thead><tr>${thHtml}</tr></thead><tbody>${bodyHtml}</tbody></table></div>`);
      continue;
    }

    // Blockquote
    if (/^\s*>\s?/.test(line)) {
      const qLines: string[] = [];
      while (i < lines.length && /^\s*>\s?/.test(lines[i])) {
        qLines.push(lines[i].replace(/^\s*>\s?/, ''));
        i++;
      }
      out.push(`<blockquote>${qLines.map((q) => renderInline(escapeHtml(q))).join('<br />')}</blockquote>`);
      continue;
    }

    // Unordered list (supports - [ ] / - [x] tasks)
    if (/^\s*[-*+]\s+/.test(line)) {
      const items: string[] = [];
      while (i < lines.length && /^\s*[-*+]\s+/.test(lines[i])) {
        let itemText = lines[i].replace(/^\s*[-*+]\s+/, '');
        if (/^\[ \]\s*/.test(itemText)) {
          itemText = itemText.replace(/^\[ \]\s*/, '');
          items.push(`<li>☐ ${renderInline(escapeHtml(itemText))}</li>`);
        } else if (/^\[[xX]\]\s*/.test(itemText)) {
          itemText = itemText.replace(/^\[[xX]\]\s*/, '');
          items.push(`<li>☑ ${renderInline(escapeHtml(itemText))}</li>`);
        } else {
          items.push(`<li>${renderInline(escapeHtml(itemText))}</li>`);
        }
        i++;
      }
      out.push(`<ul>${items.join('')}</ul>`);
      continue;
    }

    // Ordered list
    if (/^\s*\d+\.\s+/.test(line)) {
      const items: string[] = [];
      while (i < lines.length && /^\s*\d+\.\s+/.test(lines[i])) {
        const itemText = lines[i].replace(/^\s*\d+\.\s+/, '');
        items.push(`<li>${renderInline(escapeHtml(itemText))}</li>`);
        i++;
      }
      out.push(`<ol>${items.join('')}</ol>`);
      continue;
    }

    // Paragraph (coalesce contiguous plain lines; guarantee forward progress on any unmatched delimiter)
    const pLines: string[] = [];
    while (
      i < lines.length &&
      lines[i].trim() !== '' &&
      parseFenceStart(lines[i]) === null &&
      !/^\s*([-*_])\s*\1\s*\1[\s\-*_]*$/.test(lines[i]) &&
      !/^(#{1,4})\s+/.test(lines[i]) &&
      !/^\s*>\s?/.test(lines[i]) &&
      !/^\s*[-*+]\s+/.test(lines[i]) &&
      !/^\s*\d+\.\s+/.test(lines[i]) &&
      !(lines[i].includes('|') && i + 1 < lines.length && isTableSeparator(lines[i + 1]))
    ) {
      pLines.push(lines[i]);
      i++;
    }
    if (pLines.length === 0 && i < lines.length) {
      pLines.push(lines[i]);
      i++;
    }
    out.push(`<p>${pLines.map((pl) => renderInline(escapeHtml(pl))).join('<br />')}</p>`);
  }

  return out.join('');
}
