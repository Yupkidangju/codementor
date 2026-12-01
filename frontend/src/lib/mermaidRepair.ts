/**
 * Pure text auto-repair for common LLM Mermaid flowchart/graph syntax errors.
 * Designed as a strict parse-failure fallback only: callers must try raw
 * mermaid.render() first and invoke repairMermaidForRender() only on failure.
 * Keeps no DOM/Mermaid dependency so node tests execute cleanly.
 */

const HOSTILE_LABEL_CHAR_RE = /[()[\]{}:/\\|;,<>&#@'"`.*?+=!~]/;
const BR_TAG_RE = /<br\s*\/?>/gi;
const FLOWCHART_HEADER_RE = /^(?:flowchart|graph)(?:\s+(?:TB|TD|BT|RL|LR))?\b(?:\s*;.*|\s*%%.*)?$/i;
const DIRECTIVE_SKIP_RE = /^(?:end|direction\b|style\b|classDef\b|class\b|linkStyle\b|click\b|accTitle\s*:|accDescr\s*(?::|\{))/i;
const NODE_ID_RE = /^[A-Za-z_][A-Za-z0-9_]*(?:-[A-Za-z0-9_]+)*/;
const STANDALONE_ARROW_RE = /^(?:<--+>|<-+\.+->|<===+>|o--+o|x--+x|--+[ox](?![A-Za-z0-9_-])|--+>|-{3,}|-\.+->|-\.+-|==+>|={3,}|~~~+)/;

interface ShapeSpec {
  open: string;
  closers: readonly string[];
  fallbackOpen?: string;
}

const SHAPE_SPECS: readonly ShapeSpec[] = [
  { open: '(((', closers: [')))'], fallbackOpen: '(' },
  { open: '((', closers: ['))'], fallbackOpen: '(' },
  { open: '([', closers: ['])'], fallbackOpen: '(' },
  { open: '[(', closers: [')]'], fallbackOpen: '[' },
  { open: '[[', closers: [']]'], fallbackOpen: '[' },
  { open: '{{', closers: ['}}'], fallbackOpen: '{' },
  { open: '[/', closers: ['/]', '\\]'], fallbackOpen: '[' },
  { open: '[\\', closers: ['\\]', '/]'], fallbackOpen: '[' },
  { open: '[', closers: [']'] },
  { open: '(', closers: [')'] },
  { open: '{', closers: ['}'] },
  { open: '>', closers: [']'] },
];

function isWordBoundaryBeforeNodeId(line: string, index: number): boolean {
  if (index <= 0) return true;
  const prev = line[index - 1];
  return !/[A-Za-z0-9_:]/.test(prev);
}

function findQuotedEnd(line: string, quoteStart: number): number {
  let i = quoteStart + 1;
  while (i < line.length) {
    if (line[i] === '\\' && i + 1 < line.length && line[i + 1] === '"') {
      i += 2;
      continue;
    }
    if (line[i] === '"') {
      return i;
    }
    i += 1;
  }
  return -1;
}

function isAlreadyQuotedLabel(trimmed: string): boolean {
  if (trimmed.length < 2 || !trimmed.startsWith('"') || !trimmed.endsWith('"')) {
    return false;
  }
  return findQuotedEnd(trimmed, 0) === trimmed.length - 1;
}

function needsLabelQuoting(trimmed: string): boolean {
  if (!trimmed || isAlreadyQuotedLabel(trimmed)) {
    return false;
  }
  return HOSTILE_LABEL_CHAR_RE.test(trimmed) || trimmed.includes('--') || trimmed.includes('\n');
}

function sanitizeLabel(trimmed: string): string {
  return trimmed
    .replace(BR_TAG_RE, '\n')
    .replace(/"/g, "'");
}

function formatLabel(rawInner: string): string {
  const trimmed = rawInner.trim();
  if (!needsLabelQuoting(trimmed)) {
    return rawInner;
  }
  return `"${sanitizeLabel(trimmed)}"`;
}

function splitTrailingComment(line: string): { body: string; comment: string } {
  let i = 0;
  while (i < line.length) {
    if (line[i] === '"') {
      const end = findQuotedEnd(line, i);
      i = end === -1 ? line.length : end + 1;
      continue;
    }
    if (line[i] === '%' && line[i + 1] === '%' && (i === 0 || /\s/.test(line[i - 1]))) {
      return { body: line.slice(0, i), comment: line.slice(i) };
    }
    i += 1;
  }
  return { body: line, comment: '' };
}

function detectDiagramDirective(lines: string[]): string | null {
  let i = 0;
  // Skip optional YAML frontmatter block (`---` ... `---`)
  while (i < lines.length && lines[i].trim() === '') i += 1;
  if (i < lines.length && lines[i].trim() === '---') {
    i += 1;
    while (i < lines.length && lines[i].trim() !== '---') {
      i += 1;
    }
    if (i < lines.length) i += 1;
  }
  while (i < lines.length) {
    const trimmed = lines[i].trim();
    if (trimmed !== '' && !trimmed.startsWith('%%')) {
      return trimmed;
    }
    i += 1;
  }
  return null;
}

function repairSubgraphLine(line: string): string {
  const { body, comment } = splitTrailingComment(line);
  const leadingMatch = /^(\s*)([\s\S]*?)(\s*)$/.exec(body);
  if (!leadingMatch) return line;
  const [, indent, core, trailingWs] = leadingMatch;
  const subMatch = /^subgraph\s+([\s\S]+)$/.exec(core);
  if (!subMatch) return line;

  const rest = subMatch[1].trim();
  if (!rest || isAlreadyQuotedLabel(rest)) {
    return line;
  }

  // Case 1: `subgraph id [Title]` or `subgraph id[Title]`
  const explicitMatch = /^([A-Za-z_][A-Za-z0-9_-]*)\s*\[([\s\S]+)\]$/.exec(rest);
  if (explicitMatch) {
    const [, sgId, inner] = explicitMatch;
    const trimmedInner = inner.trim();
    if (isAlreadyQuotedLabel(trimmedInner) || !needsLabelQuoting(trimmedInner)) {
      return line;
    }
    return `${indent}subgraph ${sgId}["${sanitizeLabel(trimmedInner)}"]${trailingWs}${comment}`;
  }

  // Case 2: bare `subgraph Unquoted Title (with): / chars`
  if (needsLabelQuoting(rest)) {
    return `${indent}subgraph "${sanitizeLabel(rest)}"${trailingWs}${comment}`;
  }
  return line;
}

function scanShapeEnd(
  line: string,
  innerStart: number,
  closers: readonly string[],
  respectQuotes: boolean
): { closeIdx: number; closeStr: string; sawUnclosedQuote: boolean } | null {
  let parenDepth = 0;
  let bracketDepth = 0;
  let braceDepth = 0;
  let k = innerStart;
  let sawUnclosedQuote = false;

  while (k < line.length) {
    if (respectQuotes && line[k] === '"') {
      const qEnd = findQuotedEnd(line, k);
      if (qEnd === -1) {
        sawUnclosedQuote = true;
        break;
      }
      k = qEnd + 1;
      continue;
    }

    if (parenDepth === 0 && bracketDepth === 0 && braceDepth === 0) {
      for (const closer of closers) {
        if (line.startsWith(closer, k)) {
          return { closeIdx: k, closeStr: closer, sawUnclosedQuote: false };
        }
      }
    }

    const ch = line[k];
    if (ch === '(') parenDepth += 1;
    else if (ch === ')') {
      parenDepth -= 1;
      if (parenDepth < 0) return null;
    } else if (ch === '[') bracketDepth += 1;
    else if (ch === ']') {
      bracketDepth -= 1;
      if (bracketDepth < 0) return null;
    } else if (ch === '{') braceDepth += 1;
    else if (ch === '}') {
      braceDepth -= 1;
      if (braceDepth < 0) return null;
    }
    k += 1;
  }

  if (sawUnclosedQuote) {
    return { closeIdx: -1, closeStr: '', sawUnclosedQuote: true };
  }
  return null;
}

function findShapeMatch(
  line: string,
  openPos: number
): { open: string; inner: string; close: string; endPos: number } | null {
  let spec = SHAPE_SPECS.find((s) => line.startsWith(s.open, openPos));
  while (spec) {
    const innerStart = openPos + spec.open.length;
    let scan = scanShapeEnd(line, innerStart, spec.closers, true);
    if (scan?.sawUnclosedQuote) {
      scan = scanShapeEnd(line, innerStart, spec.closers, false);
    }
    if (scan && scan.closeIdx !== -1) {
      return {
        open: spec.open,
        inner: line.slice(innerStart, scan.closeIdx),
        close: scan.closeStr,
        endPos: scan.closeIdx + scan.closeStr.length,
      };
    }
    if (!spec.fallbackOpen) {
      return null;
    }
    const fallbackOpen = spec.fallbackOpen;
    spec = SHAPE_SPECS.find((s) => s.open === fallbackOpen);
  }
  return null;
}

function tryMatchInlineEdgeLabel(
  line: string,
  start: number
): { rendered: string; endPos: number } | null {
  let opener = '';
  let closerRe: RegExp;

  if (line.startsWith('--', start) && !STANDALONE_ARROW_RE.test(line.slice(start))) {
    opener = '--';
    closerRe = /^(?:-{2,}>|-{2,}[ox](?![A-Za-z0-9_-])|-{3,})/;
  } else if (line.startsWith('-.', start) && !STANDALONE_ARROW_RE.test(line.slice(start))) {
    opener = '-.';
    closerRe = /^(?:\.-+>|-\.+>|\.-(?![A-Za-z0-9_])|-\.+-)/;
  } else if (line.startsWith('==', start) && !STANDALONE_ARROW_RE.test(line.slice(start))) {
    opener = '==';
    closerRe = /^(?:={2,}>|={3,})/;
  } else {
    return null;
  }

  let k = start + opener.length;
  while (k < line.length) {
    if (line[k] === '"') {
      const qEnd = findQuotedEnd(line, k);
      k = qEnd === -1 ? line.length : qEnd + 1;
      continue;
    }
    if (line[k] === '%' && line[k + 1] === '%' && /\s/.test(line[k - 1] ?? '')) {
      return null;
    }
    const closerMatch = closerRe.exec(line.slice(k));
    if (closerMatch) {
      const closer = closerMatch[0];
      const rawLabel = line.slice(start + opener.length, k);
      const trimmed = rawLabel.trim();
      if (!trimmed) return null;
      if (isAlreadyQuotedLabel(trimmed) || !needsLabelQuoting(trimmed)) {
        return {
          rendered: line.slice(start, k + closer.length),
          endPos: k + closer.length,
        };
      }
      return {
        rendered: `${opener} "${sanitizeLabel(trimmed)}" ${closer}`,
        endPos: k + closer.length,
      };
    }
    k += 1;
  }
  return null;
}

function findPipeClose(line: string, pipeStart: number): number {
  let k = pipeStart + 1;
  while (k < line.length) {
    if (line[k] === '"') {
      const qEnd = findQuotedEnd(line, k);
      if (qEnd !== -1) {
        k = qEnd + 1;
        continue;
      }
    }
    if (line[k] === '|') {
      return k;
    }
    k += 1;
  }
  return -1;
}

function findBalancedBraceEnd(line: string, braceStart: number): number {
  let depth = 0;
  let k = braceStart;
  while (k < line.length) {
    if (line[k] === '"') {
      const qEnd = findQuotedEnd(line, k);
      k = qEnd === -1 ? line.length : qEnd + 1;
      continue;
    }
    if (line[k] === '{') depth += 1;
    else if (line[k] === '}') {
      depth -= 1;
      if (depth === 0) return k + 1;
    }
    k += 1;
  }
  return -1;
}

function repairFlowchartStatementLine(line: string): string {
  const trimmed = line.trim();
  if (trimmed === '' || trimmed.startsWith('%%') || DIRECTIVE_SKIP_RE.test(trimmed)) {
    return line;
  }
  if (/^subgraph\b/.test(trimmed)) {
    return repairSubgraphLine(line);
  }

  let out = '';
  let i = 0;
  let justSawArrow = false;

  while (i < line.length) {
    const ch = line[i];

    // Preserve whitespace without clearing justSawArrow (`A --> |label| B`).
    if (ch === ' ' || ch === '\t') {
      out += ch;
      i += 1;
      continue;
    }

    // Inline comment ends the statement line.
    if (ch === '%' && line[i + 1] === '%') {
      out += line.slice(i);
      break;
    }

    // Preserve existing double-quoted string literals verbatim.
    if (ch === '"') {
      const qEnd = findQuotedEnd(line, i);
      if (qEnd === -1) {
        out += line.slice(i);
        break;
      }
      out += line.slice(i, qEnd + 1);
      i = qEnd + 1;
      justSawArrow = false;
      continue;
    }

    // Pipe edge label immediately following an arrow (`--> |label|`).
    if (justSawArrow && ch === '|') {
      const pipeEnd = findPipeClose(line, i);
      if (pipeEnd !== -1) {
        const inner = line.slice(i + 1, pipeEnd);
        out += `|${formatLabel(inner)}|`;
        i = pipeEnd + 1;
        justSawArrow = false;
        continue;
      }
    }

    // Inline edge label (`-- text -->`, `-. text .->`, `== text ==>`) checked before standalone arrows.
    if (!justSawArrow && (ch === '-' || ch === '=')) {
      const inlineMatch = tryMatchInlineEdgeLabel(line, i);
      if (inlineMatch) {
        out += inlineMatch.rendered;
        i = inlineMatch.endPos;
        justSawArrow = true;
        continue;
      }
    }

    // Standalone arrow token (`-->`, `---`, `<-->`, `-.->`, `==>`, `~~~`, ...).
    const arrowMatch = STANDALONE_ARROW_RE.exec(line.slice(i));
    if (arrowMatch) {
      out += arrowMatch[0];
      i += arrowMatch[0].length;
      justSawArrow = true;
      continue;
    }

    // Node ID + shape (`A[...]`, `B(...)`, `DB[(...)]`, `my-node[...]` ...).
    if (isWordBoundaryBeforeNodeId(line, i)) {
      const idMatch = NODE_ID_RE.exec(line.slice(i));
      if (idMatch) {
        const nodeId = idMatch[0];
        const afterId = i + nodeId.length;

        // Mermaid v11 extended node syntax `A@{ shape: ..., label: ... }` -> keep untouched.
        if (line.startsWith('@{', afterId)) {
          const extEnd = findBalancedBraceEnd(line, afterId + 1);
          if (extEnd !== -1) {
            out += line.slice(i, extEnd);
            i = extEnd;
            justSawArrow = false;
            continue;
          }
        }

        const shape = findShapeMatch(line, afterId);
        if (shape) {
          out += nodeId + shape.open + formatLabel(shape.inner) + shape.close;
          i = shape.endPos;
          justSawArrow = false;
          continue;
        }

        out += nodeId;
        i = afterId;
        justSawArrow = false;
        continue;
      }
    }

    out += ch;
    i += 1;
    justSawArrow = false;
  }

  return out;
}

/**
 * Repairs unquoted Mermaid flowchart/graph labels and typographic smart quotes.
 * Returns null if no changes are necessary.
 */
export function repairMermaidForRender(code: string): string | null {
  if (!code) return null;

  const normalized = code
    .replace(/^\uFEFF/, '')
    .replace(/\r\n?/g, '\n')
    .replace(/[\u201C\u201D]/g, '"')
    .replace(/[\u2018\u2019]/g, "'");

  const lines = normalized.split('\n');
  const directive = detectDiagramDirective(lines);
  if (!directive || !FLOWCHART_HEADER_RE.test(directive)) {
    return normalized === code ? null : normalized;
  }

  let directiveSkipped = false;
  let inFrontmatter = false;
  const repairedLines = lines.map((line) => {
    const trimmed = line.trim();
    if (!directiveSkipped) {
      if (trimmed === '---') {
        inFrontmatter = !inFrontmatter;
        return line;
      }
      if (inFrontmatter || trimmed === '' || trimmed.startsWith('%%')) {
        return line;
      }
      directiveSkipped = true;
      return line;
    }
    return repairFlowchartStatementLine(line);
  });

  const repaired = repairedLines.join('\n');
  return repaired === code ? null : repaired;
}
